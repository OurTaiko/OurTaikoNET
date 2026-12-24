package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/apidoc"
	"ourtaiko.dev/net/internal/netdb/netdbtest"
	"ourtaiko.dev/net/internal/presence"
)

// Presence is part of the site: the game reports with the token the sources take, the website
// with its session, and anyone asks who is online, each player showing to whom they chose.
func TestPlayersSeeWhoIsOnlineAndAreToldWhenAFriendArrives(t *testing.T) {
	pool, url := netdbtest.NewURL(t, "fanmade")
	ctx := context.Background()
	issuer, _ := accountCenter(t)
	sso, err := account.New(account.Config{Issuer: issuer, ServiceID: "net", ServiceKey: strings.Repeat("k", 64), ClientID: "net", ClientSecret: "secret", RedirectURL: "http://localhost/api/v1/auth/sso/callback", EncryptionKey: strings.Repeat("b", 64)})
	if err != nil {
		t.Fatal(err)
	}
	a, err := New(ctx, Config{DatabaseURL: url, Origin: "http://localhost", StorageDir: t.TempDir(), SSO: sso})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	// The site has stood long enough to tell news; the test moves its clock from there.
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	a.presence.Board = presence.NewBoard(now.Add(-presence.Settling))
	a.presence.Now = func() time.Time { return now }

	h := apidoc.Whole(t, a.Handler())
	me, friend, stranger := strings.Repeat("1", 32), strings.Repeat("2", 32), strings.Repeat("3", 32)
	cookies, csrf := map[string]string{}, map[string]string{}
	// send asks as who: "" a visitor, "game:<player>" the game, "web:<player>" the website.
	send := func(method, path, body, who string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = "net.ourtaiko.org"
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		if player, ok := strings.CutPrefix(who, "game:"); ok {
			r.Header.Set("Authorization", "Bearer "+gameTokenPrefix+player)
		} else if player, ok := strings.CutPrefix(who, "web:"); ok {
			r.AddCookie(&http.Cookie{Name: SessionCookie, Value: cookies[player]})
			r.Header.Set("X-CSRF-Token", csrf[player])
			r.Header.Set("Origin", "http://localhost")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, player := range []string{me, friend, stranger} {
		if cookies[player], _, err = a.Players.OpenSession(ctx, player, "tok:"+player, "refresh", time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		var answer struct {
			CSRFToken string `json:"csrfToken"`
		}
		if w := send("GET", "/api/v2/me", "", "web:"+player); json.Unmarshal(w.Body.Bytes(), &answer) != nil || answer.CSRFToken == "" {
			t.Fatal(w.Code, w.Body.String())
		}
		csrf[player] = answer.CSRFToken
	}
	const game, site, read = "/api/v2/game/presence", "/api/v2/me/presence", "/api/v2/presence"
	type shown struct {
		UserID, Client, Activity, Source, ChartID, Course, Mode string
		Online                                                  bool
		Since, LastSeenAt                                       *time.Time
	}
	// of is how viewer sees player.
	of := func(viewer, player string) shown {
		t.Helper()
		var answer struct{ Players []shown }
		w := send("GET", read+"?ids="+player, "", viewer)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &answer) != nil || len(answer.Players) != 1 || answer.Players[0].UserID != player {
			t.Fatal(w.Code, w.Body.String())
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("an answer that may be kept")
		}
		return answer.Players[0]
	}
	// arrivals are who a report's answer says came online.
	arrivals := func(w *httptest.ResponseRecorder) string {
		t.Helper()
		var answer struct {
			CameOnline []struct{ UserID, Nickname, Kind string }
			Interval   int
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &answer) != nil || answer.Interval != 30 {
			t.Fatal(w.Code, w.Body.String())
		}
		var out []string
		for _, p := range answer.CameOnline {
			out = append(out, p.UserID[:1]+":"+p.Kind+":"+p.Nickname)
		}
		return strings.Join(out, " ")
	}
	menu := `{"session":"seat-0001","activity":"menu"}`

	// Each report takes its own sign-in and no other; anyone may ask who is online.
	for _, ask := range [][3]string{{"PUT", game, ""}, {"PUT", game, "web:" + me}, {"PUT", site, ""}, {"PUT", site, "game:" + me}, {"DELETE", game + "?session=seat-0001", ""}, {"DELETE", site + "?session=seat-0001", "game:" + me}} {
		body := ""
		if ask[0] == "PUT" {
			body = menu
		}
		if w := send(ask[0], ask[1], body, ask[2]); w.Code != 401 || !strings.Contains(w.Body.String(), "UNAUTHORIZED") {
			t.Fatal(ask, w.Code, w.Body.String())
		}
	}
	if got := of("", me); got.Online || got.LastSeenAt != nil {
		t.Fatal("nobody has reported", got)
	}
	for body, problem := range map[string]string{
		`{"session":"short","activity":"menu"}`:                                 "PRESENCE_INVALID",
		`{"session":"seat-0001"}`:                                               "PRESENCE_INVALID",
		`{"session":"seat-0001","activity":"playing","chartId":"` + me + `"}`:   "PRESENCE_INVALID",
		`{"session":"seat-0001","activity":"playing","course":"oni"}`:           "PRESENCE_INVALID",
		`{"session":"seat-0001","activity":"playing","ttl":1201}`:               "PRESENCE_INVALID",
		`{"session":"seat-0001","activity":"menu","title":"a song of my disk"}`: "REQUEST_INVALID",
	} {
		if w := send("PUT", game, body, "game:"+me); w.Code != 400 || !strings.Contains(w.Body.String(), problem) {
			t.Fatal(body, w.Code, w.Body.String())
		}
	}
	for _, ids := range []string{"", "?ids=", "?ids=nobody", "?ids=" + strings.Repeat(me+",", 100) + me} {
		if w := send("GET", read+ids, "", ""); w.Code != 400 || !strings.Contains(w.Body.String(), "QUERY_INVALID") {
			t.Fatal(ids, w.Code, w.Body.String())
		}
	}

	// A play, as everyone sees it; the website open beside it does not change what shows.
	play := `{"session":"seat-0001","activity":"playing","source":"fanmade","chartId":"` + strings.Repeat("c", 32) + `","course":"Oni","mode":"single","ttl":300}`
	if got := arrivals(send("PUT", game, play, "game:"+me)); got != "" {
		t.Fatal(got)
	}
	if got := arrivals(send("PUT", site, `{"session":"tab-00001","activity":"viewing_chart","source":"official","chartId":"`+strings.Repeat("d", 32)+`"}`, "web:"+me)); got != "" {
		t.Fatal(got)
	}
	for _, viewer := range []string{"", "web:" + stranger, "web:" + me} {
		got := of(viewer, me)
		if !got.Online || got.Client != "game" || got.Activity != "playing" || got.Source != "fanmade" || got.ChartID != strings.Repeat("c", 32) || got.Course != "Oni" || got.Mode != "single" || got.Since == nil || !got.Since.Equal(now) || got.LastSeenAt != nil {
			t.Fatal(viewer, got)
		}
	}
	// A screen the site does not know, and an activity of the other client, show as being there.
	if got := arrivals(send("PUT", game, `{"session":"seat-0002","activity":"karaoke","source":"fanmade","chartId":"`+strings.Repeat("c", 32)+`"}`, "game:"+stranger)); got != "" {
		t.Fatal(got)
	}
	if got := of("", stranger); !got.Online || got.Activity != "menu" || got.ChartID != "" {
		t.Fatal(got)
	}
	var count presence.Summary
	if w := send("GET", read+"/summary", "", ""); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &count) != nil || count != (presence.Summary{Online: 2, Game: 2}) {
		t.Fatal(w.Code, w.Body.String())
	}

	// Several players at once, in the order asked; one who never came is as one who is away.
	var several struct{ Players []shown }
	if w := send("GET", read+"?ids="+friend+","+me, "", ""); json.Unmarshal(w.Body.Bytes(), &several) != nil || len(several.Players) != 2 || several.Players[0].UserID != friend || several.Players[0].Online || !several.Players[1].Online {
		t.Fatal(w.Body.String())
	}

	// Who shows to mutual followers shows to them alone, and to themselves.
	patch := func(player, body string) {
		t.Helper()
		if w := send("PATCH", "/api/v2/me/game-settings", body, "web:"+player); w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	follow := func(from, to string) {
		t.Helper()
		if w := send("PUT", "/api/v2/users/"+to+"/follow", "", "web:"+from); w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	patch(me, `{"presenceVisibility":"mutual"}`)
	follow(friend, me)
	for _, viewer := range []string{"", "web:" + stranger, "web:" + friend} {
		if got := of(viewer, me); got.Online || got.LastSeenAt != nil {
			t.Fatal("one follows, the other does not", viewer, got)
		}
	}
	follow(me, friend)
	if !of("web:"+friend, me).Online || !of("web:"+me, me).Online || of("web:"+stranger, me).Online {
		t.Fatal("they follow each other")
	}
	// Nor does a player show to someone they have blocked, whatever they chose.
	patch(me, `{"presenceVisibility":null}`)
	if _, err := pool.Exec(ctx, `INSERT INTO net.chat_blocks(user_id,blocked_id) VALUES($1,$2)`, me, stranger); err != nil {
		t.Fatal(err)
	}
	if of("web:"+stranger, me).Online || !of("web:"+friend, me).Online || !of("", me).Online {
		t.Fatal("blocked")
	}

	// A friend who comes online is told to each of the player's sessions once, by name; a
	// stranger is not.
	now = now.Add(20 * time.Second)
	if got := arrivals(send("PUT", site, `{"session":"tab-00002","activity":"browsing"}`, "web:"+friend)); got != "" {
		t.Fatal(got)
	}
	now = now.Add(10 * time.Second)
	if got := arrivals(send("PUT", game, play, "game:"+me)); got != "2:online:Player" {
		t.Fatal(got)
	}
	if got := arrivals(send("PUT", game, play, "game:"+me)); got != "" {
		t.Fatal("told twice", got)
	}
	if got := arrivals(send("PUT", game, menu, "game:"+stranger)); got != "" {
		t.Fatal("a stranger was told", got)
	}
	reported := now
	// The friend opens the game: news of its own. The player's tab, which has heard of neither,
	// is told the later of the two. With the news turned off, none.
	now = now.Add(10 * time.Second)
	send("PUT", game, `{"session":"seat-0003","activity":"song_select"}`, "game:"+friend)
	if got := arrivals(send("PUT", site, `{"session":"tab-00001","activity":"browsing"}`, "web:"+me)); got != "2:game:Player" {
		t.Fatal(got)
	}
	patch(me, `{"friendOnlineNotice":false}`)
	if got := arrivals(send("PUT", game, play, "game:"+me)); got != "" {
		t.Fatal("told with the news off", got)
	}

	// Leaving is at once, and leaves when the player was last seen; so does running out.
	if w := send("DELETE", game+"?session=seat-0003", "", "game:"+friend); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if got := of("", friend); !got.Online || got.Client != "web" {
		t.Fatal("the tab still stands", got)
	}
	if w := send("DELETE", site+"?session=tab-00002", "", "web:"+friend); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if got := of("", friend); got.Online || got.LastSeenAt == nil || !got.LastSeenAt.Equal(now) {
		t.Fatal(got)
	}
	now = now.Add(presence.TTL)
	a.presence.Sweep(ctx)
	if got := of("", stranger); got.Online || got.LastSeenAt == nil || !got.LastSeenAt.Equal(reported) {
		t.Fatal(got)
	}
	if got := of("", me); !got.Online {
		t.Fatal("a play stands for as long as it asked", got)
	}

	// Who shows to nobody is as one who is away, and nothing more is written of them.
	patch(me, `{"presenceVisibility":"nobody"}`)
	if got := of("web:"+friend, me); got.Online || got.LastSeenAt != nil {
		t.Fatal(got)
	}
	var seen time.Time
	if err := pool.QueryRow(ctx, `SELECT last_seen_at FROM net.player_presence WHERE user_id=$1`, me).Scan(&seen); err != nil {
		t.Fatal(err)
	}
	now = now.Add(presence.SaveEvery)
	send("PUT", game, play, "game:"+me)
	send("DELETE", game+"?session=seat-0001", "", "game:"+me)
	var after time.Time
	if err := pool.QueryRow(ctx, `SELECT last_seen_at FROM net.player_presence WHERE user_id=$1`, me).Scan(&after); err != nil || !after.Equal(seen) {
		t.Fatal(err, seen, after)
	}
	if w := send("GET", read+"/summary", "", ""); json.Unmarshal(w.Body.Bytes(), &count) != nil || count != (presence.Summary{}) {
		t.Fatal(w.Body.String())
	}

	// More reports in a minute than any client makes are refused.
	for i := 0; i < presence.MaxReports; i++ {
		if w := send("PUT", game, menu, "game:"+stranger); w.Code != 200 {
			t.Fatal(i, w.Code, w.Body.String())
		}
	}
	if w := send("PUT", game, menu, "game:"+stranger); w.Code != 429 || !strings.Contains(w.Body.String(), "RATE_LIMITED") {
		t.Fatal(w.Code, w.Body.String())
	}
}

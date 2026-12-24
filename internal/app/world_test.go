package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/apidoc"
	"ourtaiko.dev/net/internal/multiplay/roomsapi"
	"ourtaiko.dev/net/internal/netdb/netdbtest"
)

// cabinetHall stands in for cmd/world's admin address: one hall with one player in it. away has
// it answer nothing but 503; removed is the last body of POST /remove.
func cabinetHall(t *testing.T) (url string, away *atomic.Bool, removed *atomic.Value) {
	away, removed = &atomic.Bool{}, &atomic.Value{}
	removed.Store("")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"draining":false,"lobbies":[{"id":"main","name":"OurTaiko","capacity":30,"players":[{"userId":"a"}]}]}`)
	})
	mux.HandleFunc("POST /remove", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		removed.Store(string(body))
	})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if away.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	return s.URL, away, removed
}

// World mode is off unless configured; then the site tells the game where it is and how full its
// halls are, whether the program answers or not.
func TestTheGameIsToldWhereWorldModeIs(t *testing.T) {
	_, url := netdbtest.NewURL(t, "fanmade")
	hall, away, _ := cabinetHall(t)
	open := func(world World) (*App, error) {
		a, err := New(context.Background(), Config{DatabaseURL: url, Origin: "https://net.example", OtherOrigins: []string{"https://cn.example"}, StorageDir: t.TempDir(), World: world})
		if err == nil {
			t.Cleanup(a.Close)
		}
		return a, err
	}
	ask := func(a *App, host string) (int, string) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/v2/game/world", nil)
		r.Host = host
		apidoc.Whole(t, a.Handler()).ServeHTTP(w, r)
		if got := w.Header().Get("Cache-Control"); got != "no-store" {
			t.Fatalf("%d: cache control %q", w.Code, got)
		}
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	off, err := open(World{})
	if err != nil {
		t.Fatal(err)
	}
	if status, body := ask(off, "net.example"); status != 404 || !strings.Contains(body, `"code":"WORLD_UNAVAILABLE"`) || off.WorldAPIAddr() != "" {
		t.Fatalf("%d %s", status, body)
	}
	if _, err = open(World{InternalAddr: "127.0.0.1:0"}); err == nil {
		t.Fatal("on without knowing where the program answers")
	}

	on, err := open(World{InternalAddr: "127.0.0.1:0", AdminURL: hall})
	if err != nil {
		t.Fatal(err)
	}
	away.Store(true)
	if status, body := ask(on, "net.example"); status != 200 || body != `{"url":"https://net.example","protocol":1,"maxProtocol":1,"lobbies":[]}` {
		t.Fatalf("while the program is away: %d %s", status, body)
	}
	named, err := open(World{InternalAddr: "127.0.0.1:0", AdminURL: hall, PublicURL: "http://127.0.0.1:50064"})
	if err != nil {
		t.Fatal(err)
	}
	away.Store(false)
	const lobbies = `"lobbies":[{"id":"main","name":"OurTaiko","capacity":30,"online":1}]}`
	if status, body := ask(named, "cn.example"); status != 200 || body != `{"url":"http://127.0.0.1:50064","protocol":1,"maxProtocol":1,`+lobbies {
		t.Fatalf("%d %s", status, body)
	}
}

// Players block and report one another from the game, the website lists the same blocks, world
// mode is told of them, and the administrator reads the reports and takes a player out.
func TestPlayersBlockAndReportOneAnother(t *testing.T) {
	pool, url := netdbtest.NewURL(t, "fanmade")
	ctx := context.Background()
	issuer, _ := accountCenter(t)
	sso, err := account.New(account.Config{Issuer: issuer, ServiceID: "net", ServiceKey: strings.Repeat("k", 64), ClientID: "net", ClientSecret: "secret", RedirectURL: "http://localhost/api/v1/auth/sso/callback", EncryptionKey: strings.Repeat("b", 64)})
	if err != nil {
		t.Fatal(err)
	}
	hall, away, removed := cabinetHall(t)
	config := Config{DatabaseURL: url, Origin: "http://localhost", StorageDir: t.TempDir(), SSO: sso, World: World{InternalAddr: "127.0.0.1:0", AdminURL: hall}}
	a, err := New(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err = a.startWorld(); err != nil {
		t.Fatal(err)
	}
	h := apidoc.Whole(t, a.Handler())
	me, rude, admin, nobody := strings.Repeat("1", 32), strings.Repeat("2", 32), strings.Repeat("3", 32), strings.Repeat("4", 32)
	cookies, csrf := map[string]string{}, map[string]string{}
	// send asks as who: "" a visitor, "game:<player>" the game, "web:<player>" the website.
	send := func(method, path, body, who string) (int, string) {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v2"+path, strings.NewReader(body))
		r.Host = "localhost"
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
		return w.Code, w.Body.String()
	}
	want := func(status int, holds, method, path, body, who string) string {
		t.Helper()
		got, answer := send(method, path, body, who)
		if got != status || !strings.Contains(answer, holds) {
			t.Fatalf("%s %s as %q: %d %s, want %d %s", method, path, who, got, answer, status, holds)
		}
		return answer
	}
	for player, token := range map[string]string{me: "tok:", rude: "tok:", admin: "adm:"} {
		if cookies[player], _, err = a.Players.OpenSession(ctx, player, token+player, "refresh", time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		var answer struct {
			CSRFToken string `json:"csrfToken"`
		}
		if json.Unmarshal([]byte(want(200, "", "GET", "/me", "", "web:"+player)), &answer) != nil || answer.CSRFToken == "" {
			t.Fatal("no session")
		}
		csrf[player] = answer.CSRFToken
	}

	// Blocks: each side by its own sign-in, both lists the same one.
	want(401, "UNAUTHORIZED", "PUT", "/game/blocks/"+rude, "", "web:"+me)
	want(401, "UNAUTHORIZED", "GET", "/me/blocks", "", "game:"+me)
	want(200, `{"players":[]}`, "GET", "/game/blocks", "", "game:"+me)
	want(400, "BLOCK_SELF", "PUT", "/game/blocks/"+me, "", "game:"+me)
	want(404, "USER_NOT_FOUND", "PUT", "/game/blocks/"+nobody, "", "game:"+me)
	for range 2 {
		want(200, `"ok":true`, "PUT", "/game/blocks/"+rude, "", "game:"+me)
	}
	want(200, `{"players":[{"id":"`+rude+`"`, "GET", "/me/blocks", "", "web:"+me)
	// The other is not told, and the chats know it.
	want(200, `{"players":[]}`, "GET", "/me/blocks", "", "web:"+rude)
	want(200, `"canWrite":false`, "POST", "/chats", `{"userId":"`+me+`"}`, "web:"+rude)
	world := roomsapi.NewClient("http://" + a.WorldAPIAddr())
	apart := func(player string) string {
		t.Helper()
		asking, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		of, err := world.WorldBlocks(asking, player)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(of.Users, " ") + "|" + strings.Join(of.By, " ")
	}
	if apart(me) != rude+"|" || apart(rude) != "|"+me || apart(nobody) != "|" {
		t.Fatal(apart(me), apart(rude), apart(nobody))
	}
	want(200, `"ok":true`, "DELETE", "/me/blocks/"+rude, "", "web:"+me)
	if apart(me) != "|" {
		t.Fatal(apart(me))
	}

	// Reports: kept as the game sent them; made again, the one that waits is replaced.
	report := func(user, reason, detail, at string) string {
		return `{"userId":"` + user + `","reason":"` + reason + `","detail":"` + detail + `","context":` + at + `}`
	}
	const at = `{"place":"world","lobbyId":"main","cabinetId":2}`
	want(401, "UNAUTHORIZED", "POST", "/game/player-reports", report(rude, "behavior", "", at), "web:"+me)
	for _, bad := range []string{
		report(me, "behavior", "", at), report("x", "behavior", "", at), report(rude, "dislike", "", at),
		report(rude, "behavior", strings.Repeat("字", 501), at), report(rude, "behavior", "", `{"place":"moon"}`),
	} {
		want(400, "REPORT_INVALID", "POST", "/game/player-reports", bad, "game:"+me)
	}
	want(404, "USER_NOT_FOUND", "POST", "/game/player-reports", report(nobody, "behavior", "", at), "game:"+me)
	want(200, `"ok":true`, "POST", "/game/player-reports", report(rude, "name", "", at), "game:"+me)
	want(200, `"ok":true`, "POST", "/game/player-reports", report(rude, "behavior", " 挡在机台前 ", at), "game:"+me)

	const queue = "/admin/player-reports"
	want(401, "UNAUTHORIZED", "GET", queue, "", "")
	want(403, "FORBIDDEN", "GET", queue, "", "web:"+me)
	var page struct {
		Items []struct {
			ID             string
			Player         struct{ ID string }
			Reason, Detail string
			Context        struct{ CabinetID int }
			ResolvedBy     *struct{ ID string }
		}
		Total     int
		CanRemove bool
	}
	if err = json.Unmarshal([]byte(want(200, "", "GET", queue, "", "web:"+admin)), &page); err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || !page.CanRemove || len(page.Items) != 1 || page.Items[0].Player.ID != rude || page.Items[0].Reason != "behavior" || page.Items[0].Detail != "挡在机台前" || page.Items[0].Context.CabinetID != 2 {
		t.Fatalf("%+v", page)
	}
	id := page.Items[0].ID
	want(403, "FORBIDDEN", "POST", queue+"/"+id+"/resolve", "", "web:"+me)
	want(404, "REPORT_NOT_FOUND", "POST", queue+"/none/resolve", "", "web:"+admin)
	want(200, `"ok":true`, "POST", queue+"/"+id+"/resolve", "", "web:"+admin)
	want(200, `"items":[]`, "GET", queue, "", "web:"+admin)
	want(200, `"resolvedBy":{"id":"`+admin+`"`, "GET", queue+"?status=resolved", "", "web:"+admin)
	// One dealt with is history: the next is a report of its own.
	want(200, `"ok":true`, "POST", "/game/player-reports", report(rude, "behavior", "", at), "game:"+me)
	want(200, `"total":1`, "GET", queue, "", "web:"+admin)
	// So many players a day.
	if _, err = pool.Exec(ctx, `INSERT INTO net.users(id) SELECT lpad(n::text,32,'e') FROM generate_series(1,20) n`); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO net.player_reports(id,user_id,reporter_id,reason,context) SELECT 'r'||n,lpad(n::text,32,'e'),$1,'other','{}' FROM generate_series(1,20) n`, me); err != nil {
		t.Fatal(err)
	}
	want(429, "RATE_LIMITED", "POST", "/game/player-reports", report(admin, "other", "", at), "game:"+me)

	// Taking a player out.
	out := "/admin/players/" + rude + "/world-removal"
	want(403, "FORBIDDEN", "POST", out, `{"minutes":30}`, "web:"+me)
	want(400, "MINUTES_INVALID", "POST", out, `{"minutes":0}`, "web:"+admin)
	want(200, `"ok":true`, "POST", out, `{"minutes":30}`, "web:"+admin)
	if got := removed.Load(); got != `{"userId":"`+rude+`","minutes":30}` {
		t.Fatal(got)
	}
	away.Store(true)
	want(502, "WORLD_UNREACHABLE", "POST", out, `{"minutes":30}`, "web:"+admin)
}

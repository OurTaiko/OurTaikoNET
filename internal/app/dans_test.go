package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"ourtaiko.dev/net/internal/awards"
	"ourtaiko.dev/net/internal/comments"
	"ourtaiko.dev/net/internal/dans"
	"ourtaiko.dev/net/internal/notices"
	"ourtaiko.dev/net/internal/rewards/rules"
	"ourtaiko.dev/net/internal/web"
)

// danSite is the whole site with the players and charts the 段位 tests use. Each source has a
// chart A with an Oni and a Hard block and a chart B with an Oni block; a 良 is worth 1000.
type danSite struct {
	t        *testing.T
	app      *App
	h        http.Handler
	pool     *pgxpool.Pool
	sessions map[string]string
	requests int
	// host is the address asked, the site's own at first.
	host string
}

// The players: a maker, another player, a manager of each source and the site's administrator.
var danPlayers = map[string]string{
	"maker": strings.Repeat("a", 31) + "1", "player": strings.Repeat("a", 31) + "2",
	"fanmade": strings.Repeat("a", 31) + "3", "official": strings.Repeat("a", 31) + "4", "boss": strings.Repeat("a", 31) + "5",
}

var (
	fanA, fanB = strings.Repeat("f", 31) + "a", strings.Repeat("f", 31) + "b"
	offA, offB = strings.Repeat("d", 31) + "a", strings.Repeat("d", 31) + "b"
)

func newDanSite(t *testing.T) *danSite {
	a, h, pool := wholeSite(t)
	s := &danSite{t: t, app: a, h: h, pool: pool, sessions: map[string]string{}, host: "net.ourtaiko.org"}
	ctx := context.Background()
	for name, id := range danPlayers {
		token := "tok:" + id
		if name == "boss" {
			token = "adm:" + id
		}
		cookie, _, err := a.Players.OpenSession(ctx, id, token, "refresh", time.Now().Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		s.sessions[name] = cookie
	}
	for _, c := range []struct{ source, a, b string }{{"fanmade", fanA, fanB}, {"official", offA, offB}} {
		for i, id := range []string{c.a, c.b} {
			tja, ogg := web.Hash(id+"tja"), web.Hash(id+"ogg")
			s.exec(`INSERT INTO `+c.source+`.chart_resources(storage_key,original_filename,sha256,byte_size,extension) VALUES($1||'.tja','a.tja',$1,1,'tja'),($2||'.ogg','a.ogg',$2,1,'ogg')`, tja, ogg)
			s.exec(`INSERT INTO `+c.source+`.charts(id,owner_ids,title,title_translations,bpm,duration,demo_end,tja_file,audio_file)
 SELECT $1,ARRAY[$2::text],$3,'{"ja":"曲"}',120,60,10,(SELECT id FROM `+c.source+`.chart_resources WHERE sha256=$4),(SELECT id FROM `+c.source+`.chart_resources WHERE sha256=$5)`,
				id, danPlayers["maker"], c.source+" "+string(rune('A'+i)), tja, ogg)
			for level, course := range []string{"Oni", "Hard"} {
				if course == "Hard" && i == 1 {
					continue
				}
				s.exec(`INSERT INTO `+c.source+`.chart_difficulties(chart_id,course,side,level,content_hash,good_points,ok_points,long_hit_points,kiwami_threshold,scoring_version) VALUES($1,$2,'single',$3,$4,1000,500,100,1000000,1)`,
					id, course, 9-level, "v2:"+web.Hash(id+course))
			}
		}
	}
	for name, group := range map[string]string{"fanmade": "FANMADE_MANAGER", "official": "OFFICIAL_MANAGER"} {
		s.do("boss", "PUT", "/api/v2/admin/users/"+danPlayers[name]+"/groups", `{"groups":["`+group+`"]}`, 200, nil)
	}
	return s
}

func (s *danSite) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatal(err)
	}
}

func (s *danSite) scan(sql string, args []any, into ...any) {
	s.t.Helper()
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(into...); err != nil {
		s.t.Fatal(sql, err)
	}
}

func (s *danSite) request(method, path, body string, header http.Header) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = s.host
	r.Header = header
	// A client address per request keeps the per-address write limits out of the way.
	s.requests++
	r.RemoteAddr = fmt.Sprintf("10.9.%d.%d:1234", s.requests/250, s.requests%250+1)
	if body != "" {
		header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, r)
	return w
}

func (s *danSite) expect(w *httptest.ResponseRecorder, what string, status int, out any) string {
	s.t.Helper()
	if w.Code != status {
		s.t.Fatalf("%s: want %d, got %d %s", what, status, w.Code, w.Body.String())
	}
	if out != nil {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			s.t.Fatal(what, err, w.Body.String())
		}
	}
	var problem struct{ Code string }
	json.Unmarshal(w.Body.Bytes(), &problem)
	return problem.Code
}

// do sends a request of the website, "" being a guest, and gives the code of a refusal.
func (s *danSite) do(user, method, path, body string, status int, out any) string {
	s.t.Helper()
	return s.expect(s.request(method, path, body, s.website(user, method)), user+" "+method+" "+path, status, out)
}

// website is the header of a request of the website by user.
func (s *danSite) website(user, method string) http.Header {
	s.t.Helper()
	header := http.Header{"Origin": {"http://localhost"}}
	if user != "" {
		cookie := &http.Cookie{Name: SessionCookie, Value: s.sessions[user]}
		header.Set("Cookie", cookie.String())
		if method != "GET" {
			var me struct{ CSRFToken string }
			s.expect(s.request("GET", "/api/v2/me", "", http.Header{"Cookie": {cookie.String()}}), "me", 200, &me)
			header.Set("X-CSRF-Token", me.CSRFToken)
		}
	}
	return header
}

func (s *danSite) refused(user, method, path, body string, status int, code string) {
	s.t.Helper()
	if got := s.do(user, method, path, body, status, nil); got != code {
		s.t.Fatalf("%s %s %s: %s, want %s", user, method, path, got, code)
	}
}

// game sends a request of a game signed in as user, "" being nobody.
func (s *danSite) game(user, method, path, key, body string, status int, out any) string {
	s.t.Helper()
	header := http.Header{}
	if user != "" {
		header.Set("Authorization", "Bearer "+gameTokenPrefix+danPlayers[user])
	}
	if key != "" {
		header.Set("Idempotency-Key", key)
	}
	return s.expect(s.request(method, path, body, header), user+" "+method+" "+path+" "+key, status, out)
}

// danSong is a song as the website sends it.
func danSong(source, chart, course string) string {
	return fmt.Sprintf(`{"source":%q,"chartId":%q,"course":%q,"side":"single"}`, source, chart, course)
}

const danExams = `[{"type":"gauge","range":"more","value":[100]}]`

// danBody is a course as the website sends it; rank 0 is none.
func danBody(name string, rank int, songs ...string) string {
	rewards := `{}`
	if rank != 0 {
		rewards = fmt.Sprintf(`{"dan":%d}`, rank)
	}
	return fmt.Sprintf(`{"title":{"ja":%q},"color":3,"songs":[%s],"exams":%s,"rewards":%s}`, name, strings.Join(songs, ","), danExams, rewards)
}

func (s *danSite) course(user, body string) dans.Course {
	s.t.Helper()
	var c dans.Course
	s.do(user, "POST", "/api/v2/dans", body, 201, &c)
	return c
}

func (s *danSite) read(user, id string) dans.Course {
	s.t.Helper()
	var c dans.Course
	s.do(user, "GET", "/api/v2/dans/"+id, "", 200, &c)
	return c
}

func packBody(formal, published bool, released string, courses ...string) string {
	if courses == nil {
		courses = []string{}
	}
	ids, _ := json.Marshal(courses)
	return fmt.Sprintf(`{"title":{"ja":"包"},"description":{},"formal":%t,"published":%t,"releasedOn":%q,"dans":%s}`, formal, published, released, ids)
}

func (s *danSite) pack(user, body string) dans.Pack {
	s.t.Helper()
	var p dans.Pack
	s.do(user, "POST", "/api/v2/dan-packs", body, 201, &p)
	return p
}

// noPack takes the pack the migration made out of the way of the packs of a test.
func (s *danSite) noPack() {
	s.exec(`DELETE FROM net.dan_packs`)
}

// What a maker sends is checked as the game needs it; a code is one course's in the whole site;
// which chart a hidden song is, is told to its maker and the managers; a player has so many
// courses outside the formal packs.
func TestDanCourses(t *testing.T) {
	s := newDanSite(t)
	a, b := danSong("fanmade", fanA, "Oni"), danSong("fanmade", fanB, "Oni")
	course := `{"title":{"ja":"十段","en":" 10th Dan "},"color":3,"songs":[` + a + `,` + strings.Replace(b, `}`, `,"hidden":true}`, 1) + `],
 "exams":[{"type":"gauge","range":"more","value":[100]},{"type":"bad","range":"less","value":[[10,5],null]}],"rewards":{"dan":20}}`
	s.do("", "POST", "/api/v2/dans", course, 401, nil)
	for change, code := range map[[2]string]string{
		{`"range":"more","value":[100]`, `"range":"more","value":[[100],null]`}: "DAN_EXAMS_INVALID",
		{`"value":[[10,5],null]`, `"value":[[0],null]`}:                         "DAN_EXAMS_INVALID",
		{`"value":[[10,5],null]`, `"value":[[10]]`}:                             "DAN_EXAMS_INVALID",
		{`"type":"bad"`, `"type":"misses"`}:                                     "DAN_EXAMS_INVALID",
		{`"dan":20`, `"dan":25`}:                                                "DAN_REWARDS_INVALID",
		{`"dan":20`, `"dan":5`}:                                                 "DAN_REWARDS_INVALID",
		{`"ja":"十段","en":" 10th Dan "`, `"fr":"x"`}:                             "DAN_INVALID",
		{`"source":"fanmade"`, `"source":"other"`}:                              "DAN_INVALID",
		{`"side":"single"`, `"side":"p3"`}:                                      "DAN_SIDE_REQUIRED",
		{`"side":"single"`, `"side":"p2"`}:                                      "DAN_SONG_NOT_FOUND",
		{`"source":"fanmade"`, `"source":"official"`}:                           "DAN_SONG_NOT_FOUND",
		{`"color":3`, `"color":3,"code":"ab-12"`}:                               "DAN_CODE_INVALID",
	} {
		s.refused("maker", "POST", "/api/v2/dans", strings.Replace(course, change[0], change[1], 1), 422, code)
	}
	created := s.course("maker", course)
	if created.Formal || created.Locked || created.Official || created.FixedAt != nil || created.Title["en"] != "10th Dan" || created.OwnerID != danPlayers["maker"] || len(created.Packs) != 0 ||
		len(created.Songs) != 2 || created.Songs[0].Chart != (dans.SongChart{Source: "fanmade", ID: fanA, Course: "Oni", Side: "single"}) || created.Songs[0].Level != 9 || !created.Songs[0].Available || created.Songs[1].Title != "fanmade B" {
		t.Fatalf("created %+v", created)
	}
	for _, viewer := range []string{"", "player", "maker", "official", "boss"} {
		var listed struct{ Dans []dans.Course }
		s.do(viewer, "GET", "/api/v2/dans", "", 200, &listed)
		whole := viewer != "" && viewer != "player"
		for _, c := range append(listed.Dans, s.read(viewer, created.ID)) {
			hidden := c.Songs[1]
			if c.Songs[0].Chart.ID != fanA || hidden.Level != 9 || hidden.Chart.Source != "fanmade" || whole != (hidden.Chart.ID == fanB && hidden.TitleTranslations["ja"] == "曲") || !whole && hidden.Title != "" {
				t.Fatalf("%q sees %+v", viewer, c.Songs)
			}
		}
	}
	// A code: chosen in any case, kept when sent empty, free again once the course has another,
	// kept by a deleted course, and one in the whole site.
	code := func(code string) string {
		return strings.Replace(course, `"color":3`, `"color":3,"code":"`+code+`"`, 1)
	}
	coded := s.course("maker", code(" ab12cd "))
	if coded.Code != "AB12CD" {
		t.Fatal(coded.Code)
	}
	official := strings.NewReplacer("fanmade", "official", fanA, offA, fanB, offB)
	s.refused("player", "POST", "/api/v2/dans", official.Replace(code("ab12cd")), 409, "DAN_CODE_TAKEN")
	s.do("maker", "PUT", "/api/v2/dans/"+coded.ID, code("zz9999"), 200, &coded)
	s.do("maker", "PUT", "/api/v2/dans/"+coded.ID, course, 200, &coded)
	if coded.Code != "ZZ9999" {
		t.Fatal("kept code", coded.Code)
	}
	s.refused("maker", "PUT", "/api/v2/dans/"+coded.ID, code(created.Code), 409, "DAN_CODE_TAKEN")
	s.refused("player", "PUT", "/api/v2/dans/"+coded.ID, course, 403, "FORBIDDEN")
	s.do("player", "POST", "/api/v2/dans", official.Replace(code("AB12CD")), 201, nil)
	s.refused("player", "DELETE", "/api/v2/dans/"+coded.ID, "", 403, "FORBIDDEN")
	s.do("maker", "DELETE", "/api/v2/dans/"+coded.ID, "", 200, nil)
	s.refused("maker", "POST", "/api/v2/dans", code("ZZ9999"), 409, "DAN_CODE_TAKEN")
	s.refused("", "GET", "/api/v2/dans/"+coded.ID, "", 404, "DAN_NOT_FOUND")
	s.refused("", "GET", "/api/v2/dans/999", "", 404, "DAN_NOT_FOUND")

	// The game finds any course it can play whole by its code, hidden songs told.
	var byCode dans.Course
	s.game("", "GET", "/api/v2/game/dans/"+strings.ToLower(created.Code), "", "", 200, &byCode)
	if byCode.ID != created.ID || byCode.Songs[1].Chart.ID != fanB {
		t.Fatalf("by code %+v", byCode)
	}
	for _, none := range []string{"ZZ9999", "QQQQQQ", "zz"} {
		s.game("", "GET", "/api/v2/game/dans/"+none, "", "", 404, nil)
	}

	// At most twenty courses that no formal pack holds; one that enters it, draft or not, frees
	// its place.
	s.exec(`DELETE FROM net.dan_courses`)
	first := s.course("maker", danBody("0", 12, a))
	for range 19 {
		s.course("maker", danBody("n", 0, a))
	}
	s.refused("maker", "POST", "/api/v2/dans", danBody("n", 0, a), 409, "DAN_LIMIT_REACHED")
	s.pack("boss", packBody(true, false, "2026-12-26", first.ID))
	s.course("maker", danBody("n", 0, a))
	s.refused("maker", "POST", "/api/v2/dans", danBody("n", 0, a), 409, "DAN_LIMIT_REACHED")
}

// Songs of both sources mix only once the site says so; a course that mixes already stays as it is.
func TestDanSourcesMixOnlyWhenTheSiteSaysSo(t *testing.T) {
	s := newDanSite(t)
	mixed := danBody("混", 0, danSong("fanmade", fanA, "Oni"), danSong("official", offA, "Oni"))
	var listed struct {
		MixedSources bool `json:"mixedSources"`
	}
	s.do("", "GET", "/api/v2/dans", "", 200, &listed)
	if listed.MixedSources {
		t.Fatal("on by default")
	}
	s.refused("maker", "POST", "/api/v2/dans", mixed, 422, "DAN_SOURCES_MIXED")
	one := s.course("maker", danBody("一", 0, danSong("fanmade", fanA, "Oni")))
	s.refused("maker", "PUT", "/api/v2/dans/"+one.ID, mixed, 422, "DAN_SOURCES_MIXED")
	s.do("maker", "POST", "/api/v2/dans/"+one.ID+"/fix", "", 200, nil)
	s.refused("maker", "POST", "/api/v2/dans/"+one.ID+"/changes", `{"songs":[`+danSong("fanmade", fanA, "Oni")+`,`+danSong("official", offA, "Oni")+`],"exams":`+danExams+`,"request":"x"}`, 422, "DAN_SOURCES_MIXED")

	s.app.Players.Dans().MixedSources = true
	s.do("", "GET", "/api/v2/dans", "", 200, &listed)
	both := s.course("maker", mixed)
	if !listed.MixedSources || both.Songs[0].Chart.Source != "fanmade" || both.Songs[1].Chart.Source != "official" || !both.Songs[1].Available {
		t.Fatal(listed, both)
	}
	s.app.Players.Dans().MixedSources = false
	s.do("maker", "PUT", "/api/v2/dans/"+both.ID, strings.Replace(mixed, "Oni", "Hard", 1), 200, &both)
	if both.Songs[0].Chart.Course != "Hard" {
		t.Fatal(both.Songs)
	}
	// A game that asks one source at a time never sees it.
	for _, source := range []string{"fanmade", "official"} {
		s.game("", "GET", "/api/v2/sources/"+source+"/game/dans/"+both.Code, "", "", 404, nil)
		s.do("", "GET", "/api/v2/sources/"+source+"/dans/"+both.ID, "", 404, nil)
	}
	s.game("", "GET", "/api/v2/game/dans/"+both.Code, "", "", 200, nil)
}

// A course's maker fixes it; its songs and conditions then change only by a request a manager
// approves, and only a fixed course's attempts made since it was fixed meet a dan_clear rule.
func TestFixedDanCourses(t *testing.T) {
	s := newDanSite(t)
	ctx := context.Background()
	a, b := danSong("official", offA, "Oni"), danSong("official", offB, "Oni")
	two, other := []string{a, b}, []string{danSong("official", offA, "Hard"), b}
	dan := s.course("maker", danBody("十段", 0, two...))
	path := "/api/v2/dans/" + dan.ID
	s.exec(`INSERT INTO net.titles(id,name,style,visibility) VALUES('passed','Passed','wood','public')`)
	s.exec(`INSERT INTO net.reward_rules(item,title_id,kind,dan_id,clear) VALUES('title','passed','dan_clear',$1,4)`, dan.ID)
	holds := func(user string) (held bool) {
		t.Helper()
		s.scan(`SELECT EXISTS(SELECT 1 FROM net.user_titles WHERE user_id=$1 AND title_id='passed')`, []any{danPlayers[user]}, &held)
		return
	}
	attempts := 0
	attempt := func(user string, verdict int) {
		t.Helper()
		attempts++
		s.game(user, "POST", "/api/v2/game/dan-results", fmt.Sprintf("attempt-%04d", attempts), fmt.Sprintf(`{"courseId":%q,"verdict":%d,"scores":[]}`, dan.ID, verdict), 200, nil)
	}
	backfill := func() int {
		t.Helper()
		rows, err := s.pool.Query(ctx, `SELECT `+rules.Columns+` FROM net.reward_rules r WHERE r.dan_id=$1`, dan.ID)
		if err != nil {
			t.Fatal(err)
		}
		rule, err := pgx.CollectExactlyOneRow(rows, func(row pgx.CollectableRow) (rules.Rule, error) { return rules.Scan(row) })
		if err != nil {
			t.Fatal(err)
		}
		n, err := rules.Backfill(ctx, s.pool, rule)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	ask := func(songs []string, request string) string {
		return `{"songs":[` + strings.Join(songs, ",") + `],"exams":` + danExams + `,"request":"` + request + `"}`
	}

	// Not fixed: a gold pass meets no rule, and the maker changes the songs freely.
	attempt("player", 6)
	if holds("player") {
		t.Fatal("a course that is not fixed gave its title")
	}
	s.do("maker", "PUT", path, danBody("十段", 0, other...), 200, nil)
	s.do("maker", "POST", path+"/changes", ask(two, "x"), 409, nil)
	s.do("maker", "PUT", path, danBody("十段", 0, two...), 200, nil)

	// Only its maker or a manager fixes it. The attempt before does not count, those since do: a
	// red pass is not the gold the rule asks for.
	s.refused("player", "POST", path+"/fix", "", 403, "FORBIDDEN")
	s.do("maker", "POST", path+"/fix", "", 200, &dan)
	if dan.FixedAt == nil {
		t.Fatal(dan)
	}
	before := *dan.FixedAt
	s.do("maker", "POST", path+"/fix", "", 409, nil)
	if n := backfill(); n != 0 {
		t.Fatal("an attempt before the course was fixed", n)
	}
	attempt("fanmade", 3)
	if holds("fanmade") {
		t.Fatal("a red pass met a gold rule")
	}
	attempt("fanmade", 4)
	if !holds("fanmade") {
		t.Fatal("a gold pass of a fixed course gave nothing")
	}

	// Its name, colour and hidden songs change; its songs and conditions do not.
	s.refused("maker", "PUT", path, danBody("十段", 0, other...), 409, "DAN_FIXED")
	s.refused("maker", "PUT", path, strings.Replace(danBody("十段", 0, two...), `"value":[100]`, `"value":[90]`, 1), 409, "DAN_FIXED")
	s.do("maker", "PUT", path, danBody("十段・改", 0, a, strings.Replace(b, `}`, `,"hidden":true}`, 1)), 200, &dan)
	if dan.Title["ja"] != "十段・改" || !dan.Songs[1].Hidden || dan.FixedAt == nil {
		t.Fatal(dan)
	}

	// A change is asked for, with a reason; one waits at a time, and it must change something.
	s.do("player", "POST", path+"/changes", ask(other, "x"), 403, nil)
	s.do("maker", "POST", path+"/changes", ask(other, " "), 422, nil)
	s.do("maker", "POST", path+"/changes", ask(two, "same"), 422, nil)
	var change dans.Change
	s.do("maker", "POST", path+"/changes", ask(other, "太难了"), 201, &change)
	if change.Status != "pending" || len(change.Songs) != 2 || change.Songs[0].Chart.Course != "Hard" || change.Songs[0].Level != 8 || !change.Songs[0].Valid {
		t.Fatal(change)
	}
	s.do("maker", "POST", path+"/changes", ask(other, "again"), 409, nil)
	var mine struct{ Changes []dans.Change }
	s.do("player", "GET", path+"/changes", "", 403, nil)
	if s.do("maker", "GET", path+"/changes", "", 200, &mine); len(mine.Changes) != 1 {
		t.Fatal(mine)
	}
	// The managers of either source see the queue and decide; a returned request needs a reply,
	// and the maker is told.
	var queue struct{ Changes []dans.ChangeReview }
	s.do("maker", "GET", "/api/v2/dan-changes", "", 403, nil)
	if s.do("fanmade", "GET", "/api/v2/dan-changes", "", 200, &queue); len(queue.Changes) != 1 || queue.Changes[0].Course.ID != dan.ID || queue.Changes[0].Course.Songs[0].Chart.Course != "Oni" {
		t.Fatal(queue)
	}
	decide := func(user, body string, status int) {
		t.Helper()
		s.do(user, "POST", "/api/v2/dan-changes/"+change.ID+"/decision", body, status, &change)
	}
	s.do("official", "POST", "/api/v2/dan-changes/"+change.ID+"/decision", `{"approve":false}`, 422, nil)
	if decide("official", `{"approve":false,"reply":"再想想"}`, 200); change.Status != "returned" || change.Reply != "再想想" {
		t.Fatal(change)
	}
	var inbox notices.NotificationPage
	if s.do("maker", "GET", "/api/v2/me/notifications", "", 200, &inbox); len(inbox.Items) != 1 || inbox.Items[0].Kind != "dan_change_result" || inbox.Items[0].Dan == nil || inbox.Items[0].Dan.ID != dan.ID {
		t.Fatalf("the maker is told: %+v", inbox)
	}
	s.do("official", "POST", "/api/v2/dan-changes/"+change.ID+"/decision", `{"approve":true}`, 404, nil)
	s.do("maker", "POST", path+"/changes", ask(other, "again"), 201, &change)
	if s.do("maker", "DELETE", path+"/changes/"+change.ID, "", 200, &change); change.Status != "withdrawn" {
		t.Fatal(change)
	}
	// Approved: the course takes the songs, stays fixed from when it was, and the attempts before
	// still count.
	s.do("maker", "POST", path+"/changes", ask(other, "again"), 201, &change)
	if decide("boss", `{"approve":true}`, 200); change.Status != "approved" {
		t.Fatal(change)
	}
	if dan = s.read("maker", dan.ID); dan.Songs[0].Chart.Course != "Hard" || dan.Songs[1].Hidden || dan.FixedAt == nil || !dan.FixedAt.Equal(before) {
		t.Fatal(dan)
	}
	s.exec(`DELETE FROM net.user_titles`)
	s.exec(`DELETE FROM net.awards WHERE service='rule'`)
	if n := backfill(); n != 1 || !holds("fanmade") {
		t.Fatal("an attempt at the songs before an approved change counts", n)
	}

	// A manager undoes the fixing: the course leaves its packs, the rule gives nothing, and the
	// maker changes it freely.
	pack := s.pack("fanmade", packBody(false, true, "2026-01-01", dan.ID))
	s.do("maker", "DELETE", path+"/fix", "", 403, nil)
	if s.do("official", "DELETE", path+"/fix", "", 200, &dan); dan.FixedAt != nil || len(dan.Packs) != 0 {
		t.Fatal(dan)
	}
	if s.do("", "GET", "/api/v2/dan-packs/"+pack.ID, "", 200, &pack); len(pack.Dans) != 0 {
		t.Fatal(pack)
	}
	attempt("player", 6)
	if holds("player") {
		t.Fatal("a course no longer fixed gave its title")
	}
	s.do("maker", "PUT", path, danBody("十段", 0, two...), 200, nil)
}

// Who manages which packs, and what may go into them.
func TestDanPacks(t *testing.T) {
	s := newDanSite(t)
	s.noPack()
	oni := danSong("fanmade", fanA, "Oni")
	loose, ninth, tenth, tenth2 := s.course("maker", danBody("散", 0, oni)), s.course("maker", danBody("九段", 19, oni)), s.course("player", danBody("十段", 20, oni)), s.course("player", danBody("十段二", 20, danSong("official", offA, "Oni")))
	const packs = "/api/v2/dan-packs"
	ordinary := func(ids ...string) string { return packBody(false, true, "2026-01-01", ids...) }
	formal := func(ids ...string) string { return packBody(true, true, "2026-06-01", ids...) }

	// Ordinary packs are the managers' of either source and the administrator's.
	s.do("", "POST", packs, ordinary(), 401, nil)
	s.refused("maker", "POST", packs, ordinary(), 403, "FORBIDDEN")
	s.refused("fanmade", "POST", packs, ordinary(loose.ID), 422, "DAN_PACK_NOT_FIXED")
	s.do("maker", "POST", "/api/v2/dans/"+loose.ID+"/fix", "", 200, nil)
	one := s.pack("fanmade", ordinary(loose.ID))
	s.do("official", "PUT", packs+"/"+one.ID, ordinary(loose.ID), 200, &one)
	s.do("boss", "PUT", packs+"/"+one.ID, ordinary(loose.ID), 200, &one)
	if c := s.read("", loose.ID); one.ReleasedOn != "2026-01-01" || len(one.Dans) != 1 || c.Formal || c.Locked || len(c.Packs) != 1 || c.Packs[0].ID != one.ID || c.Packs[0].Formal {
		t.Fatal(one, c)
	}
	// An ordinary pack locks nothing.
	s.do("maker", "PUT", "/api/v2/dans/"+loose.ID, danBody("散・改", 0, oni), 200, nil)

	// Formal ones are the administrator's alone: to make, to change, and to turn one into another.
	for _, manager := range []string{"fanmade", "official"} {
		s.refused(manager, "POST", packs, formal(), 403, "FORBIDDEN")
		s.refused(manager, "PUT", packs+"/"+one.ID, formal(), 403, "FORBIDDEN")
	}
	s.refused("boss", "POST", packs, formal(loose.ID), 422, "DAN_PACK_RANK_REQUIRED")
	s.refused("boss", "POST", packs, formal(tenth.ID, tenth2.ID), 422, "DAN_PACK_RANK_TAKEN")
	year := s.pack("boss", formal(ninth.ID, tenth.ID))
	if len(year.Dans) != 2 || year.Dans[0].ID != ninth.ID || year.Dans[0].FixedAt == nil || !year.Dans[1].Formal || !year.Dans[1].Locked || !year.Dans[1].Official {
		t.Fatalf("a formal pack fixes its courses: %+v", year)
	}
	s.refused("official", "PUT", packs+"/"+year.ID, formal(ninth.ID), 403, "FORBIDDEN")
	s.refused("official", "PUT", packs+"/"+year.ID, ordinary(ninth.ID), 403, "FORBIDDEN")
	s.refused("official", "DELETE", packs+"/"+year.ID, "", 403, "FORBIDDEN")

	// The whole of a pack is checked.
	many := make([]string, 31)
	for i := range many {
		many[i] = fmt.Sprintf("%032x", i)
	}
	for _, bad := range []string{
		strings.Replace(ordinary(), `{"ja":"包"}`, `{}`, 1), strings.Replace(ordinary(), `包`, strings.Repeat("包", 41), 1),
		strings.Replace(ordinary(), `"description":{}`, `"description":{"ja":"`+strings.Repeat("包", 201)+`"}`, 1),
		strings.Replace(ordinary(), "2026-01-01", "2026-13-01", 1), ordinary(loose.ID, loose.ID), ordinary(web.NewID()), ordinary(many...),
	} {
		s.refused("fanmade", "POST", packs, bad, 422, "DAN_PACK_INVALID")
	}
	s.refused("", "GET", packs+"/"+web.NewID(), "", 404, "DAN_PACK_NOT_FOUND")
	s.refused("boss", "PUT", packs+"/"+web.NewID(), ordinary(), 404, "DAN_PACK_NOT_FOUND")

	// Several formal packs at once, sharing a course and each with a tenth of its own; the latest
	// comes first. What is not published only managers see, and the game does not.
	draft := s.pack("boss", packBody(true, false, "2027-06-01", ninth.ID, tenth2.ID))
	order := func(list []dans.Pack) string {
		ids := []string{}
		for _, p := range list {
			ids = append(ids, map[string]string{one.ID: "one", year.ID: "year", draft.ID: "draft"}[p.ID])
		}
		return strings.Join(ids, " ")
	}
	var listed struct{ Packs []dans.Pack }
	for viewer, want := range map[string]string{"": "year one", "player": "year one", "fanmade": "draft year one", "boss": "draft year one"} {
		if s.do(viewer, "GET", packs, "", 200, &listed); order(listed.Packs) != want {
			t.Fatalf("%q sees %s", viewer, order(listed.Packs))
		}
	}
	s.refused("", "GET", packs+"/"+draft.ID, "", 404, "DAN_PACK_NOT_FOUND")
	s.do("official", "GET", packs+"/"+draft.ID, "", 200, nil)
	var game struct {
		DanVersion int
		Packs      []dans.Pack
	}
	if s.game("", "GET", "/api/v2/game/dans", "", "", 200, &game); game.DanVersion != 2 || order(game.Packs) != "year one" || !game.Packs[0].Formal || game.Packs[0].Dans[1].ID != tenth.ID {
		t.Fatalf("game: %+v", game)
	}
	s.do("boss", "PUT", packs+"/"+draft.ID, packBody(true, true, "2027-06-01", ninth.ID, tenth2.ID), 200, nil)
	if s.game("", "GET", "/api/v2/game/dans", "", "", 200, &game); order(game.Packs) != "draft year one" {
		t.Fatal(order(game.Packs))
	}
	if c := s.read("", ninth.ID); len(c.Packs) != 2 || c.Packs[0].ID != draft.ID {
		t.Fatal(c.Packs)
	}

	// A course is locked until the last formal pack it is in lets it go; deleting a pack keeps
	// its courses.
	s.do("boss", "DELETE", packs+"/"+year.ID, "", 200, nil)
	if c := s.read("", tenth.ID); c.Locked || c.FixedAt == nil || !s.read("", ninth.ID).Locked {
		t.Fatal(c)
	}
	s.do("boss", "PUT", packs+"/"+draft.ID, packBody(false, true, "2027-06-01", ninth.ID, tenth2.ID), 200, nil)
	if c := s.read("", ninth.ID); c.Locked || c.Formal || c.FixedAt == nil {
		t.Fatal(c)
	}
	// It is an ordinary pack now, which the managers may delete.
	s.do("official", "DELETE", packs+"/"+draft.ID, "", 200, nil)
}

// A course in a formal pack, published or not, is nobody's to change but the site
// administrator's, who keeps it one its packs may hold.
func TestLockedDanCourses(t *testing.T) {
	for _, published := range []bool{false, true} {
		t.Run(fmt.Sprintf("published=%t", published), func(t *testing.T) {
			s := newDanSite(t)
			oni, hard := danSong("fanmade", fanA, "Oni"), danSong("fanmade", fanA, "Hard")
			dan, ninth := s.course("maker", danBody("十段", 20, oni)), s.course("maker", danBody("九段", 19, oni))
			path := "/api/v2/dans/" + dan.ID
			change := `{"songs":[` + hard + `],"exams":` + danExams + `,"request":"x"}`
			s.do("maker", "POST", path+"/fix", "", 200, nil)
			var asked dans.Change
			s.do("maker", "POST", path+"/changes", change, 201, &asked)
			pack := s.pack("boss", packBody(true, published, "2026-06-01", dan.ID, ninth.ID))
			if c := s.read("", dan.ID); !c.Locked || c.Formal != published || c.Official != published {
				t.Fatal(c)
			}
			// The request that was waiting is withdrawn.
			var changes struct{ Changes []dans.Change }
			if s.do("maker", "GET", path+"/changes", "", 200, &changes); len(changes.Changes) != 1 || changes.Changes[0].Status != "withdrawn" {
				t.Fatal(changes)
			}
			for _, user := range []string{"maker", "fanmade", "official"} {
				s.refused(user, "PUT", path, danBody("改", 20, oni), 409, "DAN_LOCKED")
				s.refused(user, "POST", path+"/changes", change, 409, "DAN_LOCKED")
				s.refused(user, "POST", path+"/fix", "", 409, "DAN_LOCKED")
				s.refused(user, "DELETE", path, "", 409, "DAN_LOCKED")
			}
			s.refused("fanmade", "DELETE", path+"/fix", "", 409, "DAN_LOCKED")
			s.refused("player", "PUT", path, danBody("改", 20, oni), 403, "FORBIDDEN")

			// The administrator changes all of it, its songs too, but not into what the pack cannot hold.
			var c dans.Course
			if s.do("boss", "PUT", path, danBody("改", 21, hard), 200, &c); c.Title["ja"] != "改" || c.Songs[0].Chart.Course != "Hard" || !c.Locked || c.FixedAt == nil {
				t.Fatal(c)
			}
			s.refused("boss", "PUT", path, danBody("改", 19, hard), 422, "DAN_PACK_RANK_TAKEN")
			s.refused("boss", "PUT", path, danBody("改", 0, hard), 422, "DAN_PACK_RANK_REQUIRED")

			// Out of the pack it is its maker's again, and still fixed.
			s.do("boss", "PUT", "/api/v2/dan-packs/"+pack.ID, packBody(true, published, "2026-06-01", ninth.ID), 200, nil)
			s.refused("maker", "PUT", path, danBody("改", 21, oni), 409, "DAN_FIXED")
			s.do("maker", "PUT", path, danBody("还", 0, hard), 200, &c)
			if c.Title["ja"] != "还" || c.Locked || c.FixedAt == nil {
				t.Fatal(c)
			}
			// Deleted by the administrator, a locked course leaves its pack.
			s.do("boss", "DELETE", "/api/v2/dans/"+ninth.ID, "", 200, nil)
			if s.do("boss", "GET", "/api/v2/dan-packs/"+pack.ID, "", 200, &pack); len(pack.Dans) != 0 {
				t.Fatal(pack)
			}
		})
	}
}

// The song of a locked course goes on with its chart as it is changed, and the administrator is
// told; any other course's is no longer valid. A chart taken off the list comes back as it was.
func TestDanSongsFollowTheirCharts(t *testing.T) {
	s := newDanSite(t)
	oni, b := danSong("official", offA, "Oni"), danSong("official", offB, "Oni")
	formal, draft, ordinary := s.course("maker", danBody("十段", 20, oni, b)), s.course("maker", danBody("九段", 19, oni, b)), s.course("maker", danBody("散", 0, oni, b))
	pack := s.pack("boss", packBody(true, true, "2026-06-01", formal.ID))
	s.pack("boss", packBody(true, false, "2026-06-01", draft.ID))
	path := "/api/v2/dans/" + formal.ID
	state := func(id string) string {
		t.Helper()
		out := []string{}
		for _, song := range s.read("boss", id).Songs {
			out = append(out, fmt.Sprintf("%t/%t/%t", song.Valid, song.Available, song.ChangedAt != nil))
		}
		return strings.Join(out, " ")
	}
	same := func(what string, want map[string]string) {
		t.Helper()
		for id, w := range want {
			if got := state(id); got != w {
				t.Fatalf("%s: %s, want %s", what, got, w)
			}
		}
	}
	const fine, changed, invalid = "true/true/false true/true/false", "true/true/true true/true/false", "false/false/false true/true/false"
	same("at first", map[string]string{formal.ID: fine, draft.ID: fine, ordinary.ID: fine})

	s.exec(`UPDATE official.chart_difficulties SET content_hash='v2:'||repeat('9',64) WHERE chart_id=$1 AND course='Oni'`, offA)
	same("changed", map[string]string{formal.ID: changed, draft.ID: changed, ordinary.ID: invalid})
	for _, viewer := range []string{"", "maker", "official"} {
		if song := s.read(viewer, formal.ID).Songs[0]; song.ChangedAt != nil || !song.Available {
			t.Fatalf("%q sees %+v", viewer, song)
		}
	}
	for c, status := range map[*dans.Course]int{&formal: 200, &ordinary: 404} {
		s.game("", "GET", "/api/v2/game/dans/"+c.Code, "", "", status, nil)
		s.game("", "GET", "/api/v2/sources/official/game/dans/"+c.Code, "", "", status, nil)
	}
	var inbox notices.NotificationPage
	if s.do("boss", "GET", "/api/v2/me/notifications", "", 200, &inbox); len(inbox.Items) != 2 || inbox.Items[0].Kind != "dan_chart_changed" || inbox.Items[0].Dan == nil {
		t.Fatalf("the administrator is told: %+v", inbox)
	}

	// They may turn that off, and the change is marked all the same.
	s.do("boss", "PUT", "/api/v2/me/notification-settings", `{"dan_chart_changed":false}`, 200, nil)
	s.exec(`DELETE FROM net.notifications`)
	s.exec(`UPDATE official.chart_difficulties SET content_hash='v2:'||repeat('7',64) WHERE chart_id=$1 AND course='Oni'`, offA)
	same("changed unsaid", map[string]string{formal.ID: changed})
	if s.do("boss", "GET", "/api/v2/me/notifications", "", 200, &inbox); len(inbox.Items) != 0 {
		t.Fatalf("told of what they turned off: %+v", inbox)
	}

	// Saving the course or its pack does not say the change was looked at; saying so does, and
	// only of what had changed by then.
	s.do("boss", "PUT", path, danBody("十段", 20, oni, b), 200, nil)
	s.do("boss", "PUT", "/api/v2/dan-packs/"+pack.ID, packBody(true, true, "2026-06-01", formal.ID), 200, nil)
	same("saved", map[string]string{formal.ID: changed})
	at := s.read("boss", formal.ID).Songs[0].ChangedAt
	seen := func(until time.Time) string { return `{"until":"` + until.Format(time.RFC3339Nano) + `"}` }
	s.refused("official", "POST", path+"/chart-changes/seen", seen(*at), 403, "FORBIDDEN")
	s.do("boss", "POST", path+"/chart-changes/seen", seen(at.Add(-time.Second)), 200, nil)
	same("seen too early", map[string]string{formal.ID: changed})
	s.do("boss", "POST", path+"/chart-changes/seen", seen(*at), 200, nil)
	same("seen", map[string]string{formal.ID: fine})

	// Off the list the chart cannot be played, and nothing has changed; back on it, it can.
	s.exec(`UPDATE official.charts SET status='hidden' WHERE id=$1`, offB)
	same("unpublished", map[string]string{formal.ID: "true/true/false true/false/false", ordinary.ID: "false/false/false true/false/false"})
	s.game("", "GET", "/api/v2/game/dans/"+formal.Code, "", "", 404, nil)
	s.refused("boss", "POST", "/api/v2/dan-packs", packBody(true, true, "2026-06-01", s.unplayable(b).ID), 422, "DAN_PACK_NOT_PLAYABLE")
	// The courses the pack has already are not asked again.
	s.do("boss", "PUT", "/api/v2/dan-packs/"+pack.ID, packBody(true, true, "2026-06-02", formal.ID), 200, nil)
	s.exec(`UPDATE official.charts SET status='published' WHERE id=$1`, offB)
	same("published again", map[string]string{formal.ID: fine, ordinary.ID: invalid})

	// The maker of the other picks the block again.
	s.do("maker", "PUT", "/api/v2/dans/"+ordinary.ID, danBody("散", 0, oni, b), 200, nil)
	same("picked again", map[string]string{ordinary.ID: fine})
	// A course that is let go keeps the chart as it is then.
	s.do("boss", "DELETE", "/api/v2/dan-packs/"+pack.ID, "", 200, nil)
	same("let go", map[string]string{formal.ID: fine})
	s.exec(`UPDATE official.chart_difficulties SET content_hash='v2:'||repeat('8',64) WHERE chart_id=$1 AND course='Oni'`, offA)
	same("changed since", map[string]string{formal.ID: invalid})
}

// unplayable is a ranked course whose only song, just now off the list, was on it.
func (s *danSite) unplayable(song string) dans.Course {
	s.t.Helper()
	s.exec(`UPDATE official.charts SET status='published' WHERE id=$1`, offB)
	c := s.course("maker", danBody("达人", 24, song))
	s.exec(`UPDATE official.charts SET status='hidden' WHERE id=$1`, offB)
	return c
}

// waiting waits until n statements of the site's database wait for a lock.
func (s *danSite) waiting(n int) {
	s.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		var now int
		s.scan(`SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'`, nil, &now)
		if now == n {
			return
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("%d statements wait for a lock, not %d", now, n)
		}
	}
}

// A course is let go by its last formal pack while a chart of it changes: whichever is first, both
// are saved, and the song is good only if the course was still locked when its block changed. The
// two are held at a lock of the test's own, each until the other has come as far as it can, so they
// meet in the same way every time: in the middle of the letting go, which has the course's row and
// is about to settle its songs; and before both, the letting go first in the line for the row.
func TestAChartChangesWhileItsDanIsLetGo(t *testing.T) {
	s := newDanSite(t)
	ctx := context.Background()
	const held = `SELECT 1 FROM net.dan_courses WHERE id=$1 FOR UPDATE`
	const song = `SELECT 1 FROM net.dan_course_songs WHERE course_id=$1 FOR UPDATE`
	n := 0
	for _, how := range []struct {
		name string
		// request lets the course go of its pack.
		request func(course, pack string) (method, path, body string)
	}{
		{"saving the pack", func(_, pack string) (string, string, string) {
			return "PUT", "/api/v2/dan-packs/" + pack, packBody(true, true, "2026-06-01")
		}},
		{"deleting the pack", func(_, pack string) (string, string, string) { return "DELETE", "/api/v2/dan-packs/" + pack, "" }},
		{"no longer fixed", func(course, _ string) (string, string, string) {
			return "DELETE", "/api/v2/dans/" + course + "/fix", ""
		}},
		{"deleting the course", func(course, _ string) (string, string, string) { return "DELETE", "/api/v2/dans/" + course, "" }},
	} {
		for at, lock := range map[string]string{"in the middle": song, "before both": held} {
			t.Run(how.name+", "+at, func(t *testing.T) {
				n++
				c := s.course("maker", danBody("十段", 20, danSong("official", offA, "Oni")))
				pack := s.pack("boss", packBody(true, true, "2026-06-01", c.ID))
				method, path, body := how.request(c.ID, pack.ID)
				header := s.website("boss", method)

				gate, err := s.pool.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer gate.Rollback(ctx)
				if _, err = gate.Exec(ctx, lock, c.ID); err != nil {
					t.Fatal(err)
				}
				letGo, changed := make(chan *httptest.ResponseRecorder, 1), make(chan error, 1)
				go func() { letGo <- s.request(method, path, body, header) }()
				s.waiting(1)
				go func() {
					_, err := s.pool.Exec(ctx, `UPDATE official.chart_difficulties SET content_hash='v2:'||$2 WHERE chart_id=$1 AND course='Oni'`, offA, web.Hash(fmt.Sprint("content", n)))
					changed <- err
				}()
				s.waiting(2)
				if err = gate.Rollback(ctx); err != nil {
					t.Fatal(err)
				}
				if err = <-changed; err != nil {
					t.Fatal("the chart's change:", err)
				}
				s.expect(<-letGo, how.name, 200, nil)
				var valid, locked bool
				s.scan(`SELECT s.valid,net.dan_is_locked(s.course_id) FROM net.dan_course_songs s WHERE s.course_id=$1`, []any{c.ID}, &valid, &locked)
				if valid || locked {
					t.Fatalf("let go, then changed: valid %t, locked %t", valid, locked)
				}
			})
		}
	}
}

func (s *danSite) block(source, chart string) (id int64) {
	s.t.Helper()
	s.scan(`SELECT id FROM `+source+`.chart_difficulties WHERE chart_id=$1 AND course='Oni'`, []any{chart}, &id)
	return
}

type danReply struct {
	Attempt dans.Attempt
	Scores  []*struct {
		ID           string
		DifficultyID int64 `json:"difficultyId"`
		Score        int
	}
	Profile *struct {
		Granted struct {
			Dan *struct {
				Index, Verdict int
				Upgraded       bool
			}
		}
	}
	ProfileRejected string
}

func (r danReply) badge() string {
	if r.Profile == nil {
		return "nothing"
	}
	if d := r.Profile.Granted.Dan; d != nil {
		return fmt.Sprintf("%d:%d", d.Index, d.Verdict)
	}
	return "none"
}

func (s *danSite) attempts(user string) (n int) {
	s.t.Helper()
	s.scan(`SELECT count(*) FROM net.dan_attempts WHERE user_id=$1`, []any{danPlayers[user]}, &n)
	return
}

// Passing a course gives its badge while a formal pack that is published has it: any of several,
// the better pass kept. A pack still being made locks its courses and gives nothing, and a game
// from before the packs lists only what is formal.
func TestFormalDanCoursesGiveBadges(t *testing.T) {
	s := newDanSite(t)
	s.noPack()
	oni := danSong("fanmade", fanA, "Oni")
	dan, dan2, plain := s.course("maker", danBody("十段", 20, oni)), s.course("maker", danBody("十段二", 20, danSong("official", offA, "Oni"))), s.course("maker", danBody("散", 20, oni))
	s.do("maker", "POST", "/api/v2/dans/"+plain.ID+"/fix", "", 200, nil)
	s.pack("fanmade", packBody(false, true, "2026-01-01", plain.ID))
	pack := s.pack("boss", packBody(true, false, "2026-06-01", dan.ID))
	n := 0
	attempt := func(c dans.Course, verdict int) string {
		t.Helper()
		n++
		var r danReply
		s.game("player", "POST", "/api/v2/game/dan-results", fmt.Sprintf("attempt-%04d", n), fmt.Sprintf(`{"courseId":%q,"verdict":%d,"scores":[null]}`, c.ID, verdict), 200, &r)
		return r.badge()
	}
	old := func(source string) string {
		t.Helper()
		var list struct {
			Dans       []dans.Course
			DanVersion int
		}
		s.game("", "GET", "/api/v2/sources/"+source+"/game/dans", "", "", 200, &list)
		out := []string{}
		for _, c := range list.Dans {
			if !c.Official || list.DanVersion != 1 {
				t.Fatal(list)
			}
			out = append(out, c.Title["ja"])
		}
		return strings.Join(out, " ")
	}
	for c, want := range map[*dans.Course]string{&plain: "none", &dan: "none"} {
		if got := attempt(*c, 2); got != want {
			t.Fatal(c.Title, got)
		}
	}
	if got := old("fanmade"); got != "" || !s.read("", dan.ID).Locked {
		t.Fatal("a pack being made", got)
	}
	s.do("boss", "PUT", "/api/v2/dan-packs/"+pack.ID, packBody(true, true, "2026-06-01", dan.ID), 200, nil)
	if got := attempt(dan, 2); got != "20:2" || old("fanmade") != "十段" || old("official") != "" {
		t.Fatal("published", got, old("fanmade"), old("official"))
	}
	if got := attempt(dan, 0); got != "none" {
		t.Fatal("failed", got)
	}
	if got := attempt(plain, 5); got != "none" {
		t.Fatal("an ordinary course", got)
	}
	// Another formal pack has a tenth of its own: the same badge.
	s.pack("boss", packBody(true, true, "2027-06-01", dan2.ID))
	if got := attempt(dan2, 5); got != "20:5" || old("official") != "十段二" {
		t.Fatal("a second pack", got)
	}
	var verdict, badges int
	s.scan(`SELECT max(verdict),count(*) FROM net.user_dans WHERE user_id=$1`, []any{danPlayers["player"]}, &verdict, &badges)
	if verdict != 5 || badges != 1 {
		t.Fatal(verdict, badges)
	}
	// Let go, the course gives no more; the badge stays.
	s.do("boss", "PUT", "/api/v2/dan-packs/"+pack.ID, packBody(true, true, "2026-06-01"), 200, nil)
	if got := attempt(dan, 6); got != "none" || old("fanmade") != "" {
		t.Fatal("let go", got)
	}
	s.scan(`SELECT verdict,1 FROM net.user_dans WHERE user_id=$1`, []any{danPlayers["player"]}, &verdict, &badges)
	if verdict != 5 {
		t.Fatal(verdict)
	}
}

// An attempt at a course of both sources keeps each score in its own source's table, once however
// often it is sent.
func TestDanScoresGoToTheirSources(t *testing.T) {
	s := newDanSite(t)
	s.app.Players.Dans().MixedSources = true
	c := s.course("maker", danBody("混", 0, danSong("fanmade", fanA, "Oni"), danSong("official", offA, "Oni"), danSong("fanmade", fanB, "Oni")))
	fan, off, fan2 := s.block("fanmade", fanA), s.block("official", offA), s.block("fanmade", fanB)
	score := func(source string, block int64, good int, extra string) string {
		return fmt.Sprintf(`{"source":%q,"difficultyId":%d,"good":%d,"ok":0,"bad":0,"score":1,"drumroll":0,"max_combo":%d%s}`, source, block, good, good, extra)
	}
	body := func(scores ...string) string {
		return `{"courseId":"` + c.ID + `","verdict":4,"scores":[` + strings.Join(scores, ",") + `]}`
	}
	whole := body(score("fanmade", fan, 5, `,"chartHash":"v2:`+web.Hash(fanA+"Oni")+`","audioHash":"`+web.Hash(fanA+"ogg")+`"`), score("official", off, 6, ""), score("fanmade", fan2, 7, ""))
	counts := func() (fanmade, official int) {
		t.Helper()
		s.scan(`SELECT (SELECT count(*) FROM fanmade.scores),(SELECT count(*) FROM official.scores)`, nil, &fanmade, &official)
		return
	}
	var first, again danReply
	s.game("player", "POST", "/api/v2/game/dan-results", "mixed-key-0001", whole, 200, &first)
	if len(first.Scores) != 3 || first.Scores[0].Score != 5000 || first.Scores[1].Score != 6000 || first.Scores[1].DifficultyID != off || first.Scores[2].Score != 7000 {
		t.Fatalf("%+v", first)
	}
	for i, source := range []string{"fanmade", "official", "fanmade"} {
		var user, key string
		s.scan(`SELECT user_id,idempotency_key FROM `+source+`.scores WHERE id=$1 AND is_latest`, []any{first.Scores[i].ID}, &user, &key)
		if user != danPlayers["player"] || key != web.Hash(fmt.Sprintf("dan-score:mixed-key-0001:%d", i)) || *first.Attempt.ScoreIDs[i] != first.Scores[i].ID {
			t.Fatal(i, user, key)
		}
	}
	s.game("player", "POST", "/api/v2/game/dan-results", "mixed-key-0001", whole, 200, &again)
	if f, o := counts(); f != 2 || o != 1 || s.attempts("player") != 1 || again.Attempt.ID != first.Attempt.ID || again.Scores[1].ID != first.Scores[1].ID {
		t.Fatal("sent again", f, o, again)
	}
	if code := s.game("player", "POST", "/api/v2/game/dan-results", "mixed-key-0001", strings.Replace(whole, `"good":6`, `"good":4`, 1), 409, nil); code != "IDEMPOTENCY_CONFLICT" {
		t.Fatal(code)
	}
	// One that is no score, or says no source, refuses the attempt whole; one played on other
	// files is left out of it.
	for _, bad := range []string{score("fanmade", fan, 5, ""), strings.Replace(score("official", off, 6, ""), `"good":6`, `"good":-1`, 1), strings.Replace(score("official", off, 6, ""), `"source":"official",`, ``, 1), score("other", off, 6, "")} {
		if bad == score("fanmade", fan, 5, "") {
			continue
		}
		if code := s.game("player", "POST", "/api/v2/game/dan-results", "mixed-key-0002", body(score("fanmade", fan, 5, ""), bad), 422, nil); code != "SCORE_INVALID" {
			t.Fatal(bad, code)
		}
	}
	for _, bad := range []string{`{"courseId":"` + c.ID + `","verdict":4}`, strings.Replace(whole, `"verdict":4`, `"verdict":7`, 1), body("null", "null", "null", "null"), strings.Replace(whole, c.ID, "999", 1)} {
		s.game("player", "POST", "/api/v2/game/dan-results", "mixed-key-0002", bad, 422, nil)
	}
	s.game("player", "POST", "/api/v2/game/dan-results", "mixed-key-0002", strings.Replace(whole, c.ID, web.NewID(), 1), 404, nil)
	s.game("", "POST", "/api/v2/game/dan-results", "mixed-key-0002", whole, 401, nil)
	if code := s.game("player", "POST", "/api/v2/game/dan-results", "", whole, 400, nil); code != "IDEMPOTENCY_KEY_INVALID" {
		t.Fatal(code)
	}
	if f, o := counts(); f != 2 || o != 1 || s.attempts("player") != 1 {
		t.Fatal("a refused attempt left something", f, o)
	}
	s.game("player", "POST", "/api/v2/game/dan-results", "mixed-key-0002", body(score("fanmade", fan, 5, ""), score("official", off, 6, `,"chartHash":"v2:stale"`), "null"), 200, &again)
	if again.Scores[0] == nil || again.Scores[1] != nil || again.Scores[2] != nil || again.Attempt.ScoreIDs[1] != nil || again.Attempt.SongsPlayed != 3 {
		t.Fatal(again)
	}
}

// What an attempt earns is recorded in the attempt's own transaction: when it cannot be, nothing
// is kept and the game's retry starts from nothing. One that will never earn anything is kept and
// the game told to stop.
func TestDanAttemptAndItsAwardAreSavedTogether(t *testing.T) {
	s := newDanSite(t)
	c := s.course("maker", danBody("十段", 20, danSong("fanmade", fanA, "Oni")))
	s.pack("boss", packBody(true, true, "2026-06-01", c.ID))
	body := fmt.Sprintf(`{"courseId":%q,"verdict":1,"scores":[{"source":"fanmade","difficultyId":%d,"good":5,"ok":0,"bad":0,"score":1,"drumroll":0,"max_combo":5}]}`, c.ID, s.block("fanmade", fanA))
	kept := func() (n int) {
		t.Helper()
		s.scan(`SELECT count(*) FROM fanmade.scores`, nil, &n)
		return n + 10*s.attempts("player")
	}
	service := s.app.Players.Dans()
	award := service.Award
	asked := 0
	fail := errors.New("the award could not be written")
	service.Award = func(ctx context.Context, tx pgx.Tx, request awards.Request) (json.RawMessage, error) {
		asked++
		return nil, fail
	}
	s.game("player", "POST", "/api/v2/game/dan-results", "award-key-0001", body, 503, nil)
	if asked != 1 || kept() != 0 {
		t.Fatal("a failed award", asked, kept())
	}
	service.Award = award
	var r danReply
	s.game("player", "POST", "/api/v2/game/dan-results", "award-key-0001", body, 200, &r)
	if r.badge() != "20:1" || kept() != 11 {
		t.Fatal(r, kept())
	}
	service.Award = func(context.Context, pgx.Tx, awards.Request) (json.RawMessage, error) {
		asked++
		return nil, &awards.Rejection{Status: 422, Code: "AWARD_INVALID"}
	}
	// Answered from what is kept, nobody asked.
	if s.game("player", "POST", "/api/v2/game/dan-results", "award-key-0001", body, 200, &r); r.badge() != "20:1" || asked != 1 {
		t.Fatal(r, asked)
	}
	r = danReply{}
	s.game("player", "POST", "/api/v2/game/dan-results", "award-key-0002", body, 200, &r)
	if r.Profile != nil || r.ProfileRejected != "AWARD_INVALID" || kept() != 22 {
		t.Fatal(r, kept())
	}
}

// The addresses released games ask, source by source and by the old sites' names, go on
// answering as before with what belongs to one source, and take results of courses made since.
func TestReleasedGamesKeepTheirDanCourses(t *testing.T) {
	s := newDanSite(t)
	s.noPack()
	fan, off := s.course("maker", danBody("自制十段", 20, danSong("fanmade", fanA, "Oni"), danSong("fanmade", fanB, "Oni"))), s.course("maker", danBody("官方十段", 20, danSong("official", offA, "Oni")))
	s.pack("boss", packBody(true, true, "2026-06-01", fan.ID))
	s.pack("boss", packBody(true, true, "2026-06-01", off.ID))
	keys := func(raw json.RawMessage) []string {
		t.Helper()
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err, string(raw))
		}
		out := []string{}
		for k := range fields {
			out = append(out, k)
		}
		slices.Sort(out)
		return out
	}
	for _, at := range []struct {
		host, base string
		want       dans.Course
		other      dans.Course
	}{
		{"net.ourtaiko.org", "/api/v2/sources/fanmade", fan, off}, {"net.ourtaiko.org", "/api/v2/sources/official", off, fan},
		{"net.ourtaiko.org", "/api/v1/sources/fanmade", fan, off}, {"net.ourtaiko.org", "/api/v1/sources/official", off, fan},
		{"fanmade.ourtaiko.org", "/api/v1", fan, off}, {"database.ourtaiko.org", "/api/v1", off, fan},
	} {
		s.host = at.host
		var list struct {
			Dans       []json.RawMessage
			DanVersion int
		}
		s.game("", "GET", at.base+"/game/dans", "", "", 200, &list)
		if list.DanVersion != 1 || len(list.Dans) != 1 {
			t.Fatal(at.base, list)
		}
		// Every field a released game reads is there.
		got := keys(list.Dans[0])
		for _, field := range []string{"format", "id", "title", "color", "code", "songs", "exams", "rewards", "owner", "ownerId", "official", "createdAt", "updatedAt"} {
			if !slices.Contains(got, field) {
				t.Fatal(at.base, "misses", field, got)
			}
		}
		var c dans.Course
		json.Unmarshal(list.Dans[0], &c)
		if c.ID != at.want.ID || !c.Official || c.Songs[0].Chart.ID != at.want.Songs[0].Chart.ID || c.Songs[0].Chart.Course != "Oni" || c.Songs[0].Chart.Side != "single" || !c.Songs[0].Available || !c.Songs[0].Valid || *rank(c) != 20 {
			t.Fatalf("%s %+v", at.base, c)
		}
		s.game("", "GET", at.base+"/game/dans/"+at.want.Code, "", "", 200, &c)
		s.game("", "GET", at.base+"/game/dans/"+at.other.Code, "", "", 404, nil)
		var catalog struct{ DanVersion, DanResultsVersion int }
		if s.game("", "GET", at.base+"/game/catalog", "", "", 200, &catalog); catalog.DanVersion != 1 || catalog.DanResultsVersion != 1 {
			t.Fatal(at.base, catalog)
		}
	}
	s.host = "net.ourtaiko.org"
	// Both sources in one answer.
	for _, version := range []string{"v1", "v2"} {
		var both struct {
			Sources []struct {
				ID   string
				Dans struct{ Dans []dans.Course }
			}
		}
		s.game("", "GET", "/api/"+version+"/game/sources?parts=catalog,dans", "", "", 200, &both)
		if len(both.Sources) != 2 || len(both.Sources[0].Dans.Dans) != 1 || both.Sources[0].Dans.Dans[0].ID != fan.ID || len(both.Sources[1].Dans.Dans) != 1 || both.Sources[1].Dans.Dans[0].ID != off.ID {
			t.Fatalf("%s: %+v", version, both)
		}
	}

	// An attempt through a source's own address: with its scores, retried there and then at the
	// site's address by a game updated since; and without, the scores sent on their own.
	a, b := s.block("fanmade", fanA), s.block("fanmade", fanB)
	score := func(source string, block int64) string {
		return fmt.Sprintf(`{%s"difficultyId":%d,"good":5,"ok":0,"bad":0,"score":9,"drumroll":0,"max_combo":5}`, source, block)
	}
	body := func(source string) string {
		return `{"courseId":"` + fan.ID + `","verdict":2,"scores":[` + score(source, a) + `,` + score(source, b) + `]}`
	}
	var first, again danReply
	s.game("player", "POST", "/api/v1/sources/fanmade/game/dan-results", "old-key-0001", body(""), 200, &first)
	if first.badge() != "20:2" || len(first.Scores) != 2 || first.Scores[0].Score != 5000 || first.Scores[1].Score != 5000 {
		t.Fatalf("%+v", first)
	}
	s.game("player", "POST", "/api/v2/sources/fanmade/game/dan-results", "old-key-0001", body(""), 200, &again)
	s.game("player", "POST", "/api/v2/game/dan-results", "old-key-0001", body(`"source":"fanmade",`), 200, &again)
	if again.Attempt.ID != first.Attempt.ID || again.Scores[1].ID != first.Scores[1].ID || s.attempts("player") != 1 {
		t.Fatal("another attempt", again)
	}
	// Moved back: attempts are minutes apart in play.
	age := func() {
		s.exec(`UPDATE net.dan_attempts SET submitted_at=submitted_at-interval '10 minutes'`)
		s.exec(`UPDATE fanmade.scores SET submitted_at=submitted_at-interval '10 minutes'`)
	}
	age()
	var alone struct{ ID string }
	s.game("player", "POST", "/api/v1/sources/fanmade/game/scores", "alone-key-0000001", score("", a), 201, &alone)
	without := `{"courseId":"` + fan.ID + `","verdict":1,"songsPlayed":2}`
	attempt := func(want ...string) {
		t.Helper()
		w := s.request("POST", "/api/v1/sources/fanmade/game/dan-attempts", without, http.Header{"Authorization": {"Bearer " + gameTokenPrefix + danPlayers["player"]}, "Idempotency-Key": {"old-key-0002"}})
		var r danReply
		s.expect(w, "dan-attempts", 200, &r)
		if w.Header().Get("Deprecation") != "@1794268800" || !strings.Contains(w.Header().Get("Link"), "/game/dan-results") || len(r.Attempt.ScoreIDs) != 2 {
			t.Fatal(w.Header(), r)
		}
		for i, id := range want {
			if got := r.Attempt.ScoreIDs[i]; (got == nil) != (id == "") || got != nil && *got != id {
				t.Fatal("the scores around the attempt", i, w.Body.String(), want)
			}
		}
	}
	attempt(alone.ID, "")
	firstScore := alone.ID
	s.game("player", "POST", "/api/v1/sources/fanmade/game/scores", "alone-key-0000002", score("", b), 201, &alone)
	attempt(firstScore, alone.ID)
	// Each address takes its own form.
	s.game("player", "POST", "/api/v1/sources/fanmade/game/dan-attempts", "old-key-0003", body(""), 422, nil)
	s.game("player", "POST", "/api/v1/sources/fanmade/game/dan-results", "old-key-0003", without, 422, nil)
	s.game("player", "POST", "/api/v1/sources/fanmade/game/dan-results", "old-key-0003", body(`"source":"fanmade",`), 400, nil)
}

func rank(c dans.Course) *int {
	var r dans.Rewards
	json.Unmarshal(c.Rewards, &r)
	return r.Dan
}

// An attempt a source kept before the courses were the site's, with the digest as it was worked
// out then, is the same one when the game that had no answer sends it again.
func TestAnAttemptFromBeforeIsKnownAgain(t *testing.T) {
	s := newDanSite(t)
	c := s.course("maker", danBody("十段", 0, danSong("fanmade", fanA, "Oni")))
	block := s.block("fanmade", fanA)
	hash := "v2:" + web.Hash(fanA+"Oni")
	sent := fmt.Sprintf(`{"courseId":%q,"verdict":3,"scores":[{"difficultyId":%d,"good":5,"ok":1,"bad":0,"score":9,"drumroll":2,"max_combo":6,"chartHash":%q},null]}`, c.ID, block, hash)
	// What the release before kept: the hash of the course, the verdict and the count of songs,
	// then of that and the scores as Go wrote them, the game's own score left out.
	kept := fmt.Sprintf(`[{"difficultyId":%d,"good":5,"ok":1,"bad":0,"drumroll":2,"max_combo":6,"chartHash":%q},null]`, block, hash)
	digest := web.Hash(web.Hash(c.ID+"|3|2") + "|" + kept)
	// What it earned is as the site records it; the attempt it was taken from goes.
	s.game("player", "POST", "/api/v2/game/dan-results", "any-key-0001", `{"courseId":"`+c.ID+`","verdict":3,"scores":[null]}`, 200, nil)
	s.exec(`INSERT INTO net.dan_attempts(id,course_id,user_id,idempotency_key,payload_digest,verdict,songs_played,granted)
 SELECT v.id,course_id,user_id,v.key,v.digest,verdict,v.songs,granted FROM net.dan_attempts,
 (VALUES(repeat('7',32),'from-before-0001',$1,ARRAY[NULL,NULL]::text[]),(repeat('8',32),'from-before-0002',$2,ARRAY[NULL]::text[])) v(id,key,digest,songs)`,
		digest, web.Hash(c.ID+"|3|1"))
	s.exec(`DELETE FROM net.dan_attempts WHERE idempotency_key='any-key-0001'`)
	var r danReply
	s.game("player", "POST", "/api/v2/sources/fanmade/game/dan-results", "from-before-0001", sent, 200, &r)
	if r.Attempt.ID != strings.Repeat("7", 32) {
		t.Fatal(r)
	}
	s.game("player", "POST", "/api/v2/game/dan-results", "from-before-0001", strings.Replace(sent, `{"difficultyId"`, `{"source":"fanmade","difficultyId"`, 1), 200, &r)
	if r.Attempt.ID != strings.Repeat("7", 32) {
		t.Fatal(r)
	}
	s.game("player", "POST", "/api/v1/sources/fanmade/game/dan-attempts", "from-before-0002", `{"courseId":"`+c.ID+`","verdict":3,"songsPlayed":1}`, 200, &r)
	if r.Attempt.ID != strings.Repeat("8", 32) || s.attempts("player") != 2 {
		t.Fatal(r)
	}
	s.game("player", "POST", "/api/v1/sources/fanmade/game/dan-results", "from-before-0001", strings.Replace(sent, `"good":5`, `"good":4`, 1), 409, nil)
}

// A course takes votes and comments, whose maker is told on the site's own notices; a deleted
// course takes them with it.
func TestDanInteractions(t *testing.T) {
	s := newDanSite(t)
	dan := s.course("maker", danBody("初段", 0, danSong("fanmade", fanA, "Oni")))
	path := "/api/v2/dans/" + dan.ID
	s.do("", "PUT", path+"/vote", `{"value":1}`, 401, nil)
	s.do("player", "PUT", "/api/v2/dans/abc/vote", `{"value":1}`, 404, nil)
	s.do("player", "PUT", path+"/vote", `{"value":1}`, 200, nil)
	s.do("player", "PUT", path+"/vote", `{"value":1}`, 200, nil)
	s.do("official", "PUT", path+"/vote", `{"value":-1}`, 200, nil)
	if c := s.read("official", dan.ID); c.Score != 1 || c.Upvotes != 1 || c.Downvotes != 1 || c.MyVote != -1 {
		t.Fatalf("tally: %+v", c)
	}
	s.do("official", "PUT", path+"/vote", `{"value":0}`, 200, nil)
	if c := s.read("", dan.ID); c.Score != 1 || c.Downvotes != 0 || c.MyVote != 0 {
		t.Fatalf("withdrawn: %+v", c)
	}
	var top, reply comments.Comment
	s.do("player", "POST", path+"/comments", `{"body":"良い段位"}`, 201, &top)
	s.do("official", "POST", path+"/comments", `{"body":"同感","parentId":"`+top.ID+`"}`, 201, &reply)
	if top.DanID != dan.ID || reply.Depth != 1 || s.read("", dan.ID).CommentCount != 2 {
		t.Fatal(top, reply)
	}
	var page comments.Page
	if s.do("", "GET", path+"/comments", "", 200, &page); page.Total != 1 || page.CommentCount != 2 || len(page.Items[0].Replies) != 1 {
		t.Fatalf("%+v", page)
	}
	var thread struct{ Item comments.Comment }
	if s.do("", "GET", "/api/v2/comments/"+reply.ID, "", 200, &thread); thread.Item.DanTitle["ja"] != "初段" {
		t.Fatalf("%+v", thread)
	}
	var history struct{ Items []comments.Comment }
	if s.do("", "GET", "/api/v2/users/"+danPlayers["official"]+"/comments", "", 200, &history); len(history.Items) != 1 || history.Items[0].DanID != dan.ID {
		t.Fatalf("%+v", history)
	}
	s.do("maker", "PUT", "/api/v2/comments/"+top.ID+"/vote", `{"value":1}`, 200, nil)
	kinds := func(user string) string {
		t.Helper()
		var inbox notices.NotificationPage
		s.do(user, "GET", "/api/v2/me/notifications", "", 200, &inbox)
		out := []string{}
		for _, n := range inbox.Items {
			if n.Dan == nil || n.Dan.ID != dan.ID {
				t.Fatalf("%+v", n)
			}
			out = append(out, n.Kind)
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	if got := kinds("maker"); got != "dan_comment" {
		t.Fatal(got)
	}
	if got := kinds("player"); got != "comment_reply" {
		t.Fatal(got)
	}
	// The managers of either source remove a comment.
	s.do("maker", "DELETE", "/api/v2/comments/"+reply.ID, "", 403, nil)
	s.do("fanmade", "DELETE", "/api/v2/comments/"+reply.ID, "", 200, nil)
	s.do("maker", "DELETE", path, "", 200, nil)
	s.do("", "GET", path+"/comments", "", 404, nil)
	s.do("", "GET", "/api/v2/comments/"+top.ID, "", 404, nil)
	if got := kinds("maker"); got != "" {
		t.Fatal("notices of a deleted course", got)
	}
	if s.do("", "GET", "/api/v2/users/"+danPlayers["player"]+"/comments", "", 200, &history); len(history.Items) != 0 {
		t.Fatal(history)
	}
}

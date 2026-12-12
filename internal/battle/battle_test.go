package battle

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ourtaiko.dev/net/internal/netdb/netdbtest"
	"ourtaiko.dev/net/internal/web"
)

const (
	alice = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	bob   = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// A state the game might save, as it is answered back: the fields in State's order.
const first = `{"stage":3,"bond":12,"exp":4500,"bestPower":88000,"bossHp":0,"stones":7,"moves":4,"orbs":30,"orbRewards":1,"beaten":40,"skills":[1,0,5],"seenStories":["prologue","chat_3_1"]}`

// with is first with one field's value replaced ("" removes the field).
func with(t *testing.T, field, value string) string {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(first), &m); err != nil {
		t.Fatal(err)
	}
	if value == "" {
		delete(m, field)
	} else {
		m[field] = json.RawMessage(value)
	}
	text, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// The series the game plays first, and another.
const (
	enso   = "/api/game/battle/enso_battle"
	little = "/api/game/battle/little"
)

func TestProgressIsKeptPerPlayerAndSeriesAndWrittenFromItsRevision(t *testing.T) {
	pool := netdbtest.NewShared(t)
	if _, err := pool.Exec(context.Background(), `INSERT INTO net.users(id) VALUES ($1),($2)`, alice, bob); err != nil {
		t.Fatal(err)
	}
	// Auth is the site's: here, a header names the player.
	auth := func(r *http.Request, write bool) (string, error) {
		user := r.Header.Get("Player")
		if user == "" {
			return "", web.NewProblem(401, "UNAUTHORIZED", "请先登录")
		}
		return user, nil
	}
	mux := http.NewServeMux()
	Store{DB: pool}.Routes(mux, auth)
	sendTo := func(method, path, user, body string, headers ...string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		if user != "" {
			r.Header.Set("Player", user)
		}
		for i := 0; i+1 < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	send := func(method, user, body string, headers ...string) *httptest.ResponseRecorder {
		t.Helper()
		return sendTo(method, enso, user, body, headers...)
	}
	answer := func(w *httptest.ResponseRecorder) string { return strings.TrimSpace(w.Body.String()) }
	put := func(user string, revision int, state string) *httptest.ResponseRecorder {
		t.Helper()
		return send("PUT", user, `{"revision":`+jsonInt(revision)+`,"state":`+state+`}`)
	}

	// Nobody signed in.
	for _, method := range []string{"GET", "PUT"} {
		body := ""
		if method == "PUT" {
			body = `{"revision":0,"state":` + first + `}`
		}
		if w := send(method, "", body); w.Code != 401 || !strings.Contains(w.Body.String(), `"code":"UNAUTHORIZED"`) {
			t.Fatal(method, "guest", w.Code, w.Body.String())
		}
	}

	// Nothing kept yet.
	if w := send("GET", alice, ""); w.Code != 200 || answer(w) != `{"revision":0,"state":null}` || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("first read", w.Code, w.Body.String(), w.Header())
	}

	// The first write is made from revision 0; what was written is read back.
	if w := put(alice, 0, first); w.Code != 200 || answer(w) != `{"revision":1}` {
		t.Fatal("first write", w.Code, w.Body.String())
	}
	if w := send("GET", alice, ""); w.Code != 200 || answer(w) != `{"revision":1,"state":`+first+`}` {
		t.Fatal("read back", w.Code, w.Body.String())
	}
	second := strings.Replace(first, `"stage":3`, `"stage":4`, 1)
	if w := put(alice, 1, second); w.Code != 200 || answer(w) != `{"revision":2}` {
		t.Fatal("second write", w.Code, w.Body.String())
	}

	// A write from a revision that is not the one kept is refused with what is kept: another
	// device's from before the second write, a first write again, one from a revision to come.
	for _, from := range []int{1, 0, 3} {
		w := put(alice, from, with(t, "stage", "9"))
		var conflict struct {
			Code     string
			Revision int
			State    json.RawMessage
		}
		if err := json.Unmarshal(w.Body.Bytes(), &conflict); err != nil {
			t.Fatal(err)
		}
		if w.Code != 409 || conflict.Code != "BATTLE_CONFLICT" || conflict.Revision != 2 || string(conflict.State) != second {
			t.Fatal("conflict from", from, w.Code, w.Body.String())
		}
	}
	if w := send("GET", alice, ""); answer(w) != `{"revision":2,"state":`+second+`}` {
		t.Fatal("after the conflicts", w.Body.String())
	}

	// Another player's progress is their own. With nothing kept, only revision 0 is written from.
	if w := send("GET", bob, ""); answer(w) != `{"revision":0,"state":null}` {
		t.Fatal("bob", w.Body.String())
	}
	if w := put(bob, 1, first); w.Code != 409 || !strings.Contains(w.Body.String(), `"revision":0`) || !strings.Contains(w.Body.String(), `"state":null`) {
		t.Fatal("bob from 1", w.Code, w.Body.String())
	}
	// seenStories may be left out.
	bare := with(t, "seenStories", "")
	if w := put(bob, 0, bare); w.Code != 200 || answer(w) != `{"revision":1}` {
		t.Fatal("bob", w.Code, w.Body.String())
	}
	if w := send("GET", bob, ""); answer(w) != `{"revision":1,"state":`+strings.Replace(first, `,"seenStories":["prologue","chat_3_1"]`, "", 1)+`}` {
		t.Fatal("bob read back", w.Body.String())
	}

	// A page in a browser that got hold of a token sends an Origin; the game does not.
	if w := send("PUT", alice, `{"revision":2,"state":`+first+`}`, "Origin", "https://elsewhere.example"); w.Code != 403 || !strings.Contains(w.Body.String(), "ORIGIN_INVALID") {
		t.Fatal("origin", w.Code, w.Body.String())
	}
	if w := send("PUT", alice, `{"revision":2,"state":`+first+`}`, "Content-Type", "text/plain"); w.Code != 415 {
		t.Fatal("content type", w.Code, w.Body.String())
	}

	// What is out of shape or range is refused, and nothing is written.
	stories := make([]string, MaxSeenStories+1)
	for i := range stories {
		stories[i] = `"s` + jsonInt(i) + `"`
	}
	tooMany := "[" + strings.Join(stories, ",") + "]"
	atMost := "[" + strings.Join(stories[:MaxSeenStories], ",") + "]"
	for name, tc := range map[string]struct{ body, code string }{
		"not JSON":               {`{"revision":2,"state":`, "REQUEST_INVALID"},
		"an unknown field":       {`{"revision":2,"state":` + first + `,"extra":1}`, "REQUEST_INVALID"},
		"an unknown state key":   {`{"revision":2,"state":` + with(t, "level", "1") + `}`, "REQUEST_INVALID"},
		"a string for a count":   {`{"revision":2,"state":` + with(t, "exp", `"4500"`) + `}`, "REQUEST_INVALID"},
		"a fraction":             {`{"revision":2,"state":` + with(t, "exp", `1.5`) + `}`, "REQUEST_INVALID"},
		"no revision":            {`{"state":` + first + `}`, "BATTLE_INVALID"},
		"a negative revision":    {`{"revision":-1,"state":` + first + `}`, "BATTLE_INVALID"},
		"no state":               {`{"revision":2}`, "BATTLE_INVALID"},
		"a null state":           {`{"revision":2,"state":null}`, "BATTLE_INVALID"},
		"no stage":               {`{"revision":2,"state":` + with(t, "stage", "") + `}`, "BATTLE_INVALID"},
		"stage 0":                {`{"revision":2,"state":` + with(t, "stage", "0") + `}`, "BATTLE_INVALID"},
		"stage 100":              {`{"revision":2,"state":` + with(t, "stage", "100") + `}`, "BATTLE_INVALID"},
		"bond 0":                 {`{"revision":2,"state":` + with(t, "bond", "0") + `}`, "BATTLE_INVALID"},
		"bond 1000":              {`{"revision":2,"state":` + with(t, "bond", "1000") + `}`, "BATTLE_INVALID"},
		"exp -1":                 {`{"revision":2,"state":` + with(t, "exp", "-1") + `}`, "BATTLE_INVALID"},
		"exp too large":          {`{"revision":2,"state":` + with(t, "exp", "2147483648") + `}`, "BATTLE_INVALID"},
		"bestPower -1":           {`{"revision":2,"state":` + with(t, "bestPower", "-1") + `}`, "BATTLE_INVALID"},
		"bossHp -1":              {`{"revision":2,"state":` + with(t, "bossHp", "-1") + `}`, "BATTLE_INVALID"},
		"stones -1":              {`{"revision":2,"state":` + with(t, "stones", "-1") + `}`, "BATTLE_INVALID"},
		"orbs -1":                {`{"revision":2,"state":` + with(t, "orbs", "-1") + `}`, "BATTLE_INVALID"},
		"moves 0":                {`{"revision":2,"state":` + with(t, "moves", "0") + `}`, "BATTLE_INVALID"},
		"moves 11":               {`{"revision":2,"state":` + with(t, "moves", "11") + `}`, "BATTLE_INVALID"},
		"orbRewards -1":          {`{"revision":2,"state":` + with(t, "orbRewards", "-1") + `}`, "BATTLE_INVALID"},
		"orbRewards 10":          {`{"revision":2,"state":` + with(t, "orbRewards", "10") + `}`, "BATTLE_INVALID"},
		"beaten -1":              {`{"revision":2,"state":` + with(t, "beaten", "-1") + `}`, "BATTLE_INVALID"},
		"beaten too large":       {`{"revision":2,"state":` + with(t, "beaten", "2147483648") + `}`, "BATTLE_INVALID"},
		"no skills":              {`{"revision":2,"state":` + with(t, "skills", "") + `}`, "BATTLE_INVALID"},
		"two skills":             {`{"revision":2,"state":` + with(t, "skills", "[1,2]") + `}`, "BATTLE_INVALID"},
		"four skills":            {`{"revision":2,"state":` + with(t, "skills", "[1,2,3,4]") + `}`, "BATTLE_INVALID"},
		"skill 12":               {`{"revision":2,"state":` + with(t, "skills", "[1,12,0]") + `}`, "BATTLE_INVALID"},
		"skill -1":               {`{"revision":2,"state":` + with(t, "skills", "[-1,0,0]") + `}`, "BATTLE_INVALID"},
		"a null skill":           {`{"revision":2,"state":` + with(t, "skills", "[1,null,0]") + `}`, "BATTLE_INVALID"},
		"too many stories":       {`{"revision":2,"state":` + with(t, "seenStories", tooMany) + `}`, "BATTLE_INVALID"},
		"a story id in capitals": {`{"revision":2,"state":` + with(t, "seenStories", `["Prologue"]`) + `}`, "BATTLE_INVALID"},
		"an empty story id":      {`{"revision":2,"state":` + with(t, "seenStories", `[""]`) + `}`, "BATTLE_INVALID"},
		"a story id too long":    {`{"revision":2,"state":` + with(t, "seenStories", `["`+strings.Repeat("a", 65)+`"]`) + `}`, "BATTLE_INVALID"},
	} {
		if w := send("PUT", alice, tc.body); w.Code != 400 || !strings.Contains(w.Body.String(), `"code":"`+tc.code+`"`) {
			t.Fatal(name, w.Code, w.Body.String())
		}
	}
	// A body over MaxBody is too large, whatever it holds.
	if w := send("PUT", alice, `{"revision":2,`+strings.Repeat(" ", MaxBody)+`"state":`+first+`}`); w.Code != 413 || !strings.Contains(w.Body.String(), `"code":"REQUEST_TOO_LARGE"`) {
		t.Fatal("too long", w.Code, w.Body.String())
	}
	if w := send("GET", alice, ""); answer(w) != `{"revision":2,"state":`+second+`}` {
		t.Fatal("after the refusals", w.Body.String())
	}

	// The ends of the ranges are in them: wider than the first series' own, for any series.
	edge := `{"stage":99,"bond":999,"exp":2147483647,"bestPower":0,"bossHp":0,"stones":0,"moves":10,"orbs":0,"orbRewards":9,"beaten":2147483647,"skills":[11,0,11],"seenStories":` + atMost + `}`
	if w := put(alice, 2, edge); w.Code != 200 || answer(w) != `{"revision":3}` {
		t.Fatal("edges", w.Code, w.Body.String())
	}
	if w := put(alice, 3, with(t, "seenStories", "[]")); w.Code != 200 || answer(w) != `{"revision":4}` {
		t.Fatal("no stories", w.Code, w.Body.String())
	}

	// Each series is kept apart: another series starts from nothing and is written from its own
	// revisions, and leaves the first as it was.
	if w := sendTo("GET", little, alice, ""); w.Code != 200 || answer(w) != `{"revision":0,"state":null}` {
		t.Fatal("little, first read", w.Code, w.Body.String())
	}
	if w := sendTo("PUT", little, alice, `{"revision":4,"state":`+first+`}`); w.Code != 409 || !strings.Contains(w.Body.String(), `"revision":0`) {
		t.Fatal("little from the first series' revision", w.Code, w.Body.String())
	}
	if w := sendTo("PUT", little, alice, `{"revision":0,"state":`+second+`}`); w.Code != 200 || answer(w) != `{"revision":1}` {
		t.Fatal("little, first write", w.Code, w.Body.String())
	}
	if w := sendTo("GET", little, alice, ""); answer(w) != `{"revision":1,"state":`+second+`}` {
		t.Fatal("little, read back", w.Body.String())
	}
	if w := send("GET", alice, ""); !strings.HasPrefix(answer(w), `{"revision":4,"state":{"stage":3,`) {
		t.Fatal("the first series after little's write", w.Body.String())
	}
	if w := sendTo("GET", little, bob, ""); answer(w) != `{"revision":0,"state":null}` {
		t.Fatal("bob in little", w.Body.String())
	}
}

// A series is named by 1 to 32 of a-z, 0-9 and _; any other name is no save at all, read or
// written, signed in or not.
func TestASeriesThatCannotBeIsNotFound(t *testing.T) {
	pool := netdbtest.NewShared(t)
	if _, err := pool.Exec(context.Background(), `INSERT INTO net.users(id) VALUES ($1)`, alice); err != nil {
		t.Fatal(err)
	}
	auth := func(r *http.Request, write bool) (string, error) {
		user := r.Header.Get("Player")
		if user == "" {
			return "", web.NewProblem(401, "UNAUTHORIZED", "请先登录")
		}
		return user, nil
	}
	mux := http.NewServeMux()
	Store{DB: pool}.Routes(mux, auth)
	for _, series := range []string{"Enso", "enso-battle", "enso.battle", "%E6%BC%94", strings.Repeat("a", 33)} {
		for _, user := range []string{alice, ""} {
			for _, method := range []string{"GET", "PUT"} {
				body := ""
				if method == "PUT" {
					body = `{"revision":0,"state":` + first + `}`
				}
				r := httptest.NewRequest(method, "/api/game/battle/"+series, strings.NewReader(body))
				r.Header.Set("Content-Type", "application/json")
				if user != "" {
					r.Header.Set("Player", user)
				}
				w := httptest.NewRecorder()
				mux.ServeHTTP(w, r)
				if w.Code != 404 || !strings.Contains(w.Body.String(), `"code":"NOT_FOUND"`) {
					t.Fatal(series, user, method, w.Code, w.Body.String())
				}
			}
		}
	}
	// The longest name is one.
	r := httptest.NewRequest("GET", "/api/game/battle/"+strings.Repeat("a", 32), nil)
	r.Header.Set("Player", alice)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal("32 letters", w.Code, w.Body.String())
	}
	var kept int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM net.battle_progress`).Scan(&kept); err != nil || kept != 0 {
		t.Fatal("kept", kept, err)
	}
}

// Saved is told of a save that was kept, before the answer, and of nothing else: not a write
// refused for its revision, nor one out of shape.
func TestSavedIsToldOfAKeptSave(t *testing.T) {
	pool := netdbtest.NewShared(t)
	if _, err := pool.Exec(context.Background(), `INSERT INTO net.users(id) VALUES ($1)`, alice); err != nil {
		t.Fatal(err)
	}
	auth := func(r *http.Request, write bool) (string, error) { return alice, nil }
	var told []string
	answered := false
	mux := http.NewServeMux()
	Store{DB: pool, Saved: func(ctx context.Context, user, series string) {
		if answered {
			t.Error("told after the answer")
		}
		told = append(told, user+" "+series)
	}}.Routes(mux, auth)
	put := func(path, body string) int {
		t.Helper()
		answered = false
		r := httptest.NewRequest("PUT", path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := &watched{ResponseRecorder: httptest.NewRecorder(), answered: &answered}
		mux.ServeHTTP(w, r)
		return w.Code
	}
	if code := put(enso, `{"revision":0,"state":`+first+`}`); code != 200 {
		t.Fatal(code)
	}
	if code := put(little, `{"revision":0,"state":`+first+`}`); code != 200 {
		t.Fatal(code)
	}
	if code := put(enso, `{"revision":0,"state":`+first+`}`); code != 409 {
		t.Fatal("conflict", code)
	}
	if code := put(enso, `{"revision":1,"state":`+with(t, "stage", "0")+`}`); code != 400 {
		t.Fatal("invalid", code)
	}
	if code := put(enso, `{"revision":1}`); code != 400 {
		t.Fatal("no state", code)
	}
	if want := []string{alice + " enso_battle", alice + " little"}; strings.Join(told, ",") != strings.Join(want, ",") {
		t.Fatal(told)
	}
}

// watched is a recorder that marks when an answer starts.
type watched struct {
	*httptest.ResponseRecorder
	answered *bool
}

func (w *watched) WriteHeader(status int) {
	*w.answered = true
	w.ResponseRecorder.WriteHeader(status)
}

func (w *watched) Write(b []byte) (int, error) {
	*w.answered = true
	return w.ResponseRecorder.Write(b)
}

func jsonInt(n int) string {
	text, _ := json.Marshal(n)
	return string(text)
}

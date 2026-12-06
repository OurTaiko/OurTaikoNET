package battle

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ourtaiko.dev/net/internal/netdb/netdbtest"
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

func TestProgressIsKeptPerPlayerAndWrittenFromItsRevision(t *testing.T) {
	pool := netdbtest.NewShared(t)
	if _, err := pool.Exec(context.Background(), `INSERT INTO net.users(id) VALUES ($1),($2)`, alice, bob); err != nil {
		t.Fatal(err)
	}
	// Auth is the site's: here, a header names the player.
	auth := func(w http.ResponseWriter, r *http.Request, write bool) (string, bool) {
		user := r.Header.Get("Player")
		if user == "" {
			answers.Problem(w, 401, "UNAUTHORIZED", "请先登录")
		}
		return user, user != ""
	}
	mux := http.NewServeMux()
	Store{DB: pool}.Routes(mux, "/api/game/battle", auth)
	send := func(method, user, body string, headers ...string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/api/game/battle", strings.NewReader(body))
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
		"too long":               {`{"revision":2,` + strings.Repeat(" ", MaxBody) + `"state":` + first + `}`, "REQUEST_INVALID"},
		"no revision":            {`{"state":` + first + `}`, "BATTLE_INVALID"},
		"a negative revision":    {`{"revision":-1,"state":` + first + `}`, "BATTLE_INVALID"},
		"no state":               {`{"revision":2}`, "BATTLE_INVALID"},
		"a null state":           {`{"revision":2,"state":null}`, "BATTLE_INVALID"},
		"no stage":               {`{"revision":2,"state":` + with(t, "stage", "") + `}`, "BATTLE_INVALID"},
		"stage 0":                {`{"revision":2,"state":` + with(t, "stage", "0") + `}`, "BATTLE_INVALID"},
		"stage 12":               {`{"revision":2,"state":` + with(t, "stage", "12") + `}`, "BATTLE_INVALID"},
		"bond 0":                 {`{"revision":2,"state":` + with(t, "bond", "0") + `}`, "BATTLE_INVALID"},
		"bond 66":                {`{"revision":2,"state":` + with(t, "bond", "66") + `}`, "BATTLE_INVALID"},
		"exp -1":                 {`{"revision":2,"state":` + with(t, "exp", "-1") + `}`, "BATTLE_INVALID"},
		"exp too large":          {`{"revision":2,"state":` + with(t, "exp", "2147483648") + `}`, "BATTLE_INVALID"},
		"bestPower -1":           {`{"revision":2,"state":` + with(t, "bestPower", "-1") + `}`, "BATTLE_INVALID"},
		"bossHp -1":              {`{"revision":2,"state":` + with(t, "bossHp", "-1") + `}`, "BATTLE_INVALID"},
		"stones -1":              {`{"revision":2,"state":` + with(t, "stones", "-1") + `}`, "BATTLE_INVALID"},
		"orbs -1":                {`{"revision":2,"state":` + with(t, "orbs", "-1") + `}`, "BATTLE_INVALID"},
		"moves 0":                {`{"revision":2,"state":` + with(t, "moves", "0") + `}`, "BATTLE_INVALID"},
		"moves 10":               {`{"revision":2,"state":` + with(t, "moves", "10") + `}`, "BATTLE_INVALID"},
		"orbRewards 3":           {`{"revision":2,"state":` + with(t, "orbRewards", "3") + `}`, "BATTLE_INVALID"},
		"beaten -1":              {`{"revision":2,"state":` + with(t, "beaten", "-1") + `}`, "BATTLE_INVALID"},
		"beaten 4096":            {`{"revision":2,"state":` + with(t, "beaten", "4096") + `}`, "BATTLE_INVALID"},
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
	if w := send("GET", alice, ""); answer(w) != `{"revision":2,"state":`+second+`}` {
		t.Fatal("after the refusals", w.Body.String())
	}

	// The ends of the ranges are in them.
	edge := `{"stage":11,"bond":65,"exp":2147483647,"bestPower":0,"bossHp":0,"stones":0,"moves":9,"orbs":0,"orbRewards":2,"beaten":4095,"skills":[11,0,11],"seenStories":` + atMost + `}`
	if w := put(alice, 2, edge); w.Code != 200 || answer(w) != `{"revision":3}` {
		t.Fatal("edges", w.Code, w.Body.String())
	}
	if w := put(alice, 3, with(t, "seenStories", "[]")); w.Code != 200 || answer(w) != `{"revision":4}` {
		t.Fatal("no stories", w.Code, w.Body.String())
	}
}

func jsonInt(n int) string {
	text, _ := json.Marshal(n)
	return string(text)
}

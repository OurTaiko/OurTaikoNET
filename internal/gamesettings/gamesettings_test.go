package gamesettings

import (
	"context"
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

// Options a player might set, as they are answered back: the fields in PlayOptions' order.
const options = `{"speed":15,"doron":false,"abekobe":true,"random":"kimagure","neiro":2}`

func TestAPlayerSetsAndClearsTheirSettingsOneByOne(t *testing.T) {
	pool := netdbtest.NewShared(t)
	if _, err := pool.Exec(context.Background(), `INSERT INTO net.users(id) VALUES ($1),($2)`, alice, bob); err != nil {
		t.Fatal(err)
	}
	// Auth is the site's: here, a header names the player, and a write needs another.
	auth := func(r *http.Request, write bool) (string, error) {
		user := r.Header.Get("Player")
		if user == "" {
			return "", web.NewProblem(401, "UNAUTHORIZED", "请先登录")
		}
		if write && r.Header.Get("May-Write") == "" {
			return "", web.NewProblem(403, "CSRF_INVALID", "请求无效")
		}
		return user, nil
	}
	mux := http.NewServeMux()
	store := Store{DB: pool}
	store.Routes(mux, true, auth)
	store.Routes(mux, false, auth)
	send := func(method, path, user, body string, headers ...string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		if user != "" {
			r.Header.Set("Player", user)
			r.Header.Set("May-Write", "yes")
		}
		for i := 0; i+1 < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	answer := func(w *httptest.ResponseRecorder) string { return strings.TrimSpace(w.Body.String()) }
	// What the game and the website read of a player's settings is the same.
	kept := func(user, want string) {
		t.Helper()
		for _, path := range []string{GamePath, SitePath} {
			if w := send("GET", path, user, ""); w.Code != 200 || answer(w) != `{"settings":`+want+`}` || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal(path, w.Code, w.Body.String(), w.Header())
			}
		}
	}

	// Nobody signed in.
	for _, ask := range [][2]string{{"GET", GamePath}, {"GET", SitePath}, {"PATCH", SitePath}} {
		body := ""
		if ask[0] == "PATCH" {
			body = `{"scoreTableCourses":"oni"}`
		}
		if w := send(ask[0], ask[1], "", body); w.Code != 401 || !strings.Contains(w.Body.String(), `"code":"UNAUTHORIZED"`) {
			t.Fatal(ask, "guest", w.Code, w.Body.String())
		}
	}
	// The game has no route to change them, and a request that may not write changes nothing.
	if w := send("PATCH", GamePath, alice, `{"scoreTableCourses":"oni"}`); w.Code != 404 && w.Code != 405 {
		t.Fatal("the game's write", w.Code, w.Body.String())
	}
	if w := send("PATCH", SitePath, alice, `{"scoreTableCourses":"oni"}`, "May-Write", ""); w.Code != 403 {
		t.Fatal("a write that may not", w.Code, w.Body.String())
	}

	// Nothing set yet: everything follows the device. A change of nothing keeps nothing.
	kept(alice, `{}`)
	if w := send("PATCH", SitePath, alice, `{}`); w.Code != 200 || answer(w) != `{"settings":{}}` {
		t.Fatal("an empty change", w.Code, w.Body.String())
	}
	var rows int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM net.game_settings`).Scan(&rows); err != nil || rows != 0 {
		t.Fatal("rows after an empty change:", rows, err)
	}

	// One setting is set; the other still follows the device.
	if w := send("PATCH", SitePath, alice, `{"scoreTableCourses":"ura"}`); w.Code != 200 || answer(w) != `{"settings":{"scoreTableCourses":"ura"}}` {
		t.Fatal("the first change", w.Code, w.Body.String())
	}
	kept(alice, `{"scoreTableCourses":"ura"}`)
	// A change that names the other leaves the first as it is.
	both := `{"scoreTableCourses":"ura","playOptions":` + options + `}`
	if w := send("PATCH", SitePath, alice, `{"playOptions":`+options+`}`); w.Code != 200 || answer(w) != `{"settings":`+both+`}` {
		t.Fatal("the second change", w.Code, w.Body.String())
	}
	kept(alice, both)
	// One is set again and the other cleared in one change; a cleared setting is not named.
	if w := send("PATCH", SitePath, alice, `{"scoreTableCourses":null,"playOptions":{"speed":40,"doron":true,"abekobe":false,"random":"none","neiro":-1}}`); w.Code != 200 ||
		answer(w) != `{"settings":{"playOptions":{"speed":40,"doron":true,"abekobe":false,"random":"none","neiro":-1}}}` {
		t.Fatal("set and clear", w.Code, w.Body.String())
	}
	// Clearing what is not set is no error, and clearing the last leaves nothing set.
	if w := send("PATCH", SitePath, alice, `{"scoreTableCourses":null,"playOptions":null}`); w.Code != 200 || answer(w) != `{"settings":{}}` {
		t.Fatal("clear all", w.Code, w.Body.String())
	}
	kept(alice, `{}`)

	// Another player's settings are their own, also when their first change only clears.
	if w := send("PATCH", SitePath, bob, `{"playOptions":null}`); w.Code != 200 || answer(w) != `{"settings":{}}` {
		t.Fatal("bob clears", w.Code, w.Body.String())
	}
	if w := send("PATCH", SitePath, bob, `{"scoreTableCourses":"oni_ura"}`); w.Code != 200 {
		t.Fatal("bob", w.Code, w.Body.String())
	}
	kept(bob, `{"scoreTableCourses":"oni_ura"}`)
	kept(alice, `{}`)

	// What the play screen shows is set one setting at a time; off is a value of its own, kept
	// as it is, not a setting cleared.
	if w := send("PATCH", SitePath, alice, `{"timingDisplay":"ok","judgeCounter":false}`); w.Code != 200 ||
		answer(w) != `{"settings":{"timingDisplay":"ok","judgeCounter":false}}` {
		t.Fatal("the play screen", w.Code, w.Body.String())
	}
	if w := send("PATCH", SitePath, alice, `{"timingDisplay":"off","practiceTimingReview":false}`); w.Code != 200 ||
		answer(w) != `{"settings":{"timingDisplay":"off","judgeCounter":false,"practiceTimingReview":false}}` {
		t.Fatal("the play screen again", w.Code, w.Body.String())
	}
	kept(alice, `{"timingDisplay":"off","judgeCounter":false,"practiceTimingReview":false}`)
	if w := send("PATCH", SitePath, alice, `{"judgeCounter":true,"timingDisplay":null,"practiceTimingReview":null}`); w.Code != 200 ||
		answer(w) != `{"settings":{"judgeCounter":true}}` {
		t.Fatal("the play screen cleared", w.Code, w.Body.String())
	}
	if w := send("PATCH", SitePath, alice, `{"judgeCounter":null}`); w.Code != 200 || answer(w) != `{"settings":{}}` {
		t.Fatal("the play screen all cleared", w.Code, w.Body.String())
	}
	kept(alice, `{}`)

	// What the score table counts is a setting of its own beside the courses it counts on: it is
	// kept, and cleared, without touching them.
	if w := send("PATCH", SitePath, alice, `{"scoreTableCourses":"hard","scoreTableScope":"all"}`); w.Code != 200 ||
		answer(w) != `{"settings":{"scoreTableCourses":"hard","scoreTableScope":"all"}}` {
		t.Fatal("the score table's scope", w.Code, w.Body.String())
	}
	if w := send("PATCH", SitePath, alice, `{"scoreTableScope":"folder"}`); w.Code != 200 ||
		answer(w) != `{"settings":{"scoreTableCourses":"hard","scoreTableScope":"folder"}}` {
		t.Fatal("the score table's scope again", w.Code, w.Body.String())
	}
	kept(alice, `{"scoreTableCourses":"hard","scoreTableScope":"folder"}`)
	if w := send("PATCH", SitePath, alice, `{"scoreTableScope":null}`); w.Code != 200 || answer(w) != `{"settings":{"scoreTableCourses":"hard"}}` {
		t.Fatal("the score table's scope cleared", w.Code, w.Body.String())
	}
	if w := send("PATCH", SitePath, alice, `{"scoreTableCourses":null}`); w.Code != 200 || answer(w) != `{"settings":{}}` {
		t.Fatal("the score table all cleared", w.Code, w.Body.String())
	}
	kept(alice, `{}`)

	// The three languages are set each by itself: following the interface, the original and none
	// are values of their own, not a setting cleared.
	if w := send("PATCH", SitePath, alice, `{"interfaceLanguage":"zh","songLanguage":"origin","songSecondLanguage":"off"}`); w.Code != 200 ||
		answer(w) != `{"settings":{"interfaceLanguage":"zh","songLanguage":"origin","songSecondLanguage":"off"}}` {
		t.Fatal("the languages", w.Code, w.Body.String())
	}
	if w := send("PATCH", SitePath, alice, `{"interfaceLanguage":null,"songLanguage":"interface","songSecondLanguage":"ja"}`); w.Code != 200 ||
		answer(w) != `{"settings":{"songLanguage":"interface","songSecondLanguage":"ja"}}` {
		t.Fatal("the languages again", w.Code, w.Body.String())
	}
	kept(alice, `{"songLanguage":"interface","songSecondLanguage":"ja"}`)
	if w := send("PATCH", SitePath, alice, `{"songLanguage":null,"songSecondLanguage":null}`); w.Code != 200 || answer(w) != `{"settings":{}}` {
		t.Fatal("the languages cleared", w.Code, w.Body.String())
	}

	// What is out of shape or range is refused, and nothing is changed.
	with := func(field, value string) string {
		return `{"playOptions":` + strings.Replace(options, field, value, 1) + `}`
	}
	for name, tc := range map[string]struct{ body, code string }{
		"not JSON":                      {`{"scoreTableCourses":`, "REQUEST_INVALID"},
		"not an object":                 {`["oni"]`, "REQUEST_INVALID"},
		"null":                          {`null`, "REQUEST_INVALID"},
		"an unknown setting":            {`{"scoreTableCourses":"oni","autoOffset":true}`, "REQUEST_INVALID"},
		"auto as a setting":             {`{"auto":true}`, "REQUEST_INVALID"},
		"unknown courses":               {`{"scoreTableCourses":"edit"}`, "GAME_SETTINGS_INVALID"},
		"courses by number":             {`{"scoreTableCourses":4}`, "GAME_SETTINGS_INVALID"},
		"courses in capitals":           {`{"scoreTableCourses":"Oni"}`, "GAME_SETTINGS_INVALID"},
		"options not an object":         {`{"playOptions":10}`, "GAME_SETTINGS_INVALID"},
		"options without a part":        {`{"playOptions":{"speed":10,"doron":false,"abekobe":false,"random":"none"}}`, "GAME_SETTINGS_INVALID"},
		"auto among the options":        {with(`"speed":15`, `"speed":15,"auto":true`), "GAME_SETTINGS_INVALID"},
		"speed 0":                       {with(`"speed":15`, `"speed":0`), "GAME_SETTINGS_INVALID"},
		"speed 41":                      {with(`"speed":15`, `"speed":41`), "GAME_SETTINGS_INVALID"},
		"a fraction of speed":           {with(`"speed":15`, `"speed":1.5`), "GAME_SETTINGS_INVALID"},
		"a null option":                 {with(`"doron":false`, `"doron":null`), "GAME_SETTINGS_INVALID"},
		"a string for a switch":         {with(`"abekobe":true`, `"abekobe":"yes"`), "GAME_SETTINGS_INVALID"},
		"an unknown random":             {with(`"random":"kimagure"`, `"random":"off"`), "GAME_SETTINGS_INVALID"},
		"neiro -2":                      {with(`"neiro":2`, `"neiro":-2`), "GAME_SETTINGS_INVALID"},
		"neiro 100":                     {with(`"neiro":2`, `"neiro":100`), "GAME_SETTINGS_INVALID"},
		"an unknown scope":              {`{"scoreTableScope":"genre"}`, "GAME_SETTINGS_INVALID"},
		"scope in capitals":             {`{"scoreTableScope":"All"}`, "GAME_SETTINGS_INVALID"},
		"scope as a switch":             {`{"scoreTableScope":true}`, "GAME_SETTINGS_INVALID"},
		"an unknown display":            {`{"timingDisplay":"good"}`, "GAME_SETTINGS_INVALID"},
		"display in capitals":           {`{"timingDisplay":"OK"}`, "GAME_SETTINGS_INVALID"},
		"display by number":             {`{"timingDisplay":1}`, "GAME_SETTINGS_INVALID"},
		"a counter as a string":         {`{"judgeCounter":"true"}`, "GAME_SETTINGS_INVALID"},
		"a counter as a number":         {`{"judgeCounter":1}`, "GAME_SETTINGS_INVALID"},
		"a review as an object":         {`{"practiceTimingReview":{}}`, "GAME_SETTINGS_INVALID"},
		"a visibility there is none of": {`{"presenceVisibility":"friends"}`, "GAME_SETTINGS_INVALID"},
		"the news as a word":            {`{"friendOnlineNotice":"off"}`, "GAME_SETTINGS_INVALID"},
		"an interface in Korean":        {`{"interfaceLanguage":"ko"}`, "GAME_SETTINGS_INVALID"},
		"an interface as the original":  {`{"interfaceLanguage":"origin"}`, "GAME_SETTINGS_INVALID"},
		"no language for songs":         {`{"songLanguage":"off"}`, "GAME_SETTINGS_INVALID"},
		"a language by its locale":      {`{"songSecondLanguage":"zh-Hans"}`, "GAME_SETTINGS_INVALID"},
		// A good setting beside a bad one is not kept either.
		"one good, one bad": {`{"scoreTableCourses":"easy","playOptions":{}}`, "GAME_SETTINGS_INVALID"},
	} {
		if w := send("PATCH", SitePath, bob, tc.body); w.Code != 400 || !strings.Contains(w.Body.String(), `"code":"`+tc.code+`"`) {
			t.Fatal(name, w.Code, w.Body.String())
		}
	}
	if w := send("PATCH", SitePath, bob, `{"scoreTableCourses":"oni"}`, "Content-Type", "text/plain"); w.Code != 415 {
		t.Fatal("content type", w.Code, w.Body.String())
	}
	if w := send("PATCH", SitePath, bob, `{"scoreTableCourses":"oni" `+strings.Repeat(" ", MaxBody)+`}`); w.Code != 413 {
		t.Fatal("a body too large", w.Code, w.Body.String())
	}
	kept(bob, `{"scoreTableCourses":"oni_ura"}`)
}

package story

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/api/mount"
	"ourtaiko.dev/net/internal/netdb/netdbtest"
)

const aliceToken = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
const bobToken = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

func testPacks() fstest.MapFS {
	return fstest.MapFS{
		"catalog.json": {Data: []byte(`{"stories":[
			{"id":"first","title":{"ja":"はじまり","en":"The Beginning"}},
			{"id":"second","title":{"en":"On the Road"}},
			{"id":"mac_only","title":{"en":"Mac only"}}]}`)},
		"first/osx.bundle":      {Data: []byte("first for osx")},
		"first/windows.bundle":  {Data: []byte("first for windows")},
		"second/osx.bundle":     {Data: []byte("second for osx")},
		"second/windows.bundle": {Data: []byte("second for windows")},
		"mac_only/osx.bundle":   {Data: []byte("only here")},
	}
}

// Every story the server ships is built for at least one platform, and a bundle on disk
// belongs to a story of the catalog.
func TestTheShippedCatalogLoads(t *testing.T) {
	catalog, err := Load(Packs())
	if err != nil {
		t.Fatal(err)
	}
	for _, story := range catalog.stories {
		if len(story.bundles) == 0 {
			t.Errorf("%s has no bundle", story.ID)
		}
		if story.Title["en"] == "" && story.Title["ja"] == "" {
			t.Errorf("%s lacks a title", story.ID)
		}
	}
	folders, err := fs.ReadDir(Packs(), ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range folders {
		if folder.IsDir() && catalog.byID[folder.Name()] == nil {
			t.Errorf("packs/%s is not in the catalog", folder.Name())
		}
	}
}

func TestACatalogWithARepeatedOrBadIdIsRefused(t *testing.T) {
	for _, text := range []string{
		`{"stories":[{"id":"a","title":{}},{"id":"a","title":{}}]}`,
		`{"stories":[{"id":"../a","title":{}}]}`,
		`{"stories":[{"id":"a","name":"x"}]}`,
	} {
		if _, err := Load(fstest.MapFS{"catalog.json": {Data: []byte(text)}}); err == nil {
			t.Errorf("accepted %s", text)
		}
	}
}

func TestStories(t *testing.T) {
	catalog, err := Load(testPacks())
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{DB: netdbtest.NewShared(t), Catalog: catalog, Identity: func(ctx context.Context, token string) (string, error) {
		switch token {
		case aliceToken:
			return "alice", nil
		case bobToken:
			return "bob", nil
		}
		return "", pgx.ErrNoRows
	}}
	// The game asks through a version of the API (package mount).
	handler := mount.Mount("v1", s.Handler())
	call := func(token, method, path, body string, out any) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(path, w.Code, w.Body.String(), err)
			}
		}
		return w
	}

	// Only a signed-in game is told anything.
	for _, token := range []string{"", "short", strings.Repeat("c", 64)} {
		if w := call(token, "GET", "/api/v1/game/story?platform=osx", "", nil); w.Code != 401 || !strings.Contains(w.Body.String(), `"code":"UNAUTHORIZED"`) {
			t.Fatal("guest list", token, w.Code, w.Body.String())
		}
		if w := call(token, "POST", "/api/v1/game/story/seen", `{"ids":["first"]}`, nil); w.Code != 401 {
			t.Fatal("guest seen", token, w.Code)
		}
	}
	if w := call(aliceToken, "GET", "/api/v1/game/story", "", nil); w.Code != 400 {
		t.Fatal("no platform", w.Code)
	}
	if w := call(aliceToken, "GET", "/api/v1/game/story?platform=amiga", "", nil); w.Code != 400 || !strings.Contains(w.Body.String(), "PLATFORM_INVALID") {
		t.Fatal("unknown platform", w.Code, w.Body.String())
	}

	// Everything the platform has is due at first, in the catalog's order.
	var list listing
	if w := call(aliceToken, "GET", "/api/v1/game/story?platform=osx", "", &list); w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(w.Code, w.Header())
	}
	if strings.Join(list.Due, ",") != "first,second,mac_only" || len(list.Stories) != 3 || list.Stories[0].Title["ja"] != "はじまり" || list.Stories[0].Seen {
		t.Fatalf("%+v", list)
	}
	// A story the platform has no bundle for is listed without one and is not due.
	list = listing{}
	call(aliceToken, "GET", "/api/v1/game/story?platform=windows", "", &list)
	if strings.Join(list.Due, ",") != "first,second" || list.Stories[2].Bundle != nil || list.Stories[0].Bundle == nil {
		t.Fatalf("%+v", list)
	}
	windows := list.Stories[0].Bundle
	if windows.Size != len("first for windows") || len(windows.Hash) != 32 || windows.URL != "/api/v1/game/story/bundles/first/windows/"+windows.Hash {
		t.Fatalf("%+v", windows)
	}

	// The bundle is served as is, to be kept for good; another hash is another file.
	w := call("", "GET", windows.URL, "", nil)
	if w.Code != 200 || w.Body.String() != "first for windows" || w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" || w.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatal(w.Code, w.Body.String(), w.Header())
	}
	for _, path := range []string{
		"/api/v1/game/story/bundles/first/windows/" + strings.Repeat("0", 32),
		"/api/v1/game/story/bundles/first/ios/" + windows.Hash,
		"/api/v1/game/story/bundles/nothing/windows/" + windows.Hash,
		"/api/v1/game/story/elsewhere",
	} {
		if w := call("", "GET", path, "", nil); w.Code != 404 {
			t.Error(path, w.Code)
		}
	}

	// Watched stories are no longer due, for the player who watched them only.
	var seen struct{ Seen []string }
	if w := call(aliceToken, "POST", "/api/v1/game/story/seen", `{"ids":["second"]}`, &seen); w.Code != 200 || strings.Join(seen.Seen, ",") != "second" {
		t.Fatal(w.Code, w.Body.String())
	}
	// Again, and with another: nothing breaks, and the answer is in the catalog's order.
	seen.Seen = nil
	if w := call(aliceToken, "POST", "/api/v1/game/story/seen", `{"ids":["second","first"]}`, &seen); w.Code != 200 || strings.Join(seen.Seen, ",") != "first,second" {
		t.Fatal(w.Code, w.Body.String())
	}
	list = listing{}
	call(aliceToken, "GET", "/api/v1/game/story?platform=osx", "", &list)
	if strings.Join(list.Due, ",") != "mac_only" || !list.Stories[0].Seen || !list.Stories[1].Seen || list.Stories[2].Seen {
		t.Fatalf("%+v", list)
	}
	list = listing{}
	call(bobToken, "GET", "/api/v1/game/story?platform=osx", "", &list)
	if strings.Join(list.Due, ",") != "first,second,mac_only" {
		t.Fatalf("bob: %+v", list)
	}

	// What is not a story of the catalog is refused whole.
	for body, want := range map[string]int{
		`{"ids":["first","nothing"]}`: 422,
		`{"ids":[]}`:                  422,
		`{"id":"first"}`:              400,
	} {
		if w := call(bobToken, "POST", "/api/v1/game/story/seen", body, nil); w.Code != want {
			t.Error(body, w.Code)
		}
	}
	list = listing{}
	call(bobToken, "GET", "/api/v1/game/story?platform=osx", "", &list)
	if len(list.Due) != 3 {
		t.Fatalf("bob after refused marks: %+v", list)
	}

	// A page in a browser cannot mark with a token it got hold of.
	r := httptest.NewRequest("POST", "/api/v1/game/story/seen", strings.NewReader(`{"ids":["first"]}`))
	r.Header.Set("Authorization", "Bearer "+bobToken)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "https://elsewhere.example")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, r)
	if rec.Code != http.StatusForbidden {
		t.Fatal("with an Origin", rec.Code)
	}
}

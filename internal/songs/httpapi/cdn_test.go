package httpapi

import (
	"context"
	"encoding/json"
	"mime"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"ourtaiko.dev/net/internal/apidoc"

	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/kit/objectstore"
	"ourtaiko.dev/net/internal/songs/teststore"
)

func TestCDNAvatarAllowlist(t *testing.T) {
	c := &account.Client{Config: account.Config{Issuer: "https://sso.example", AvatarBaseURL: "https://cdn.example/sso/avatars"}}
	id, digest := strings.Repeat("a", 32), strings.Repeat("b", 32)
	for _, base := range []string{"https://sso.example/avatars", "https://cdn.example/sso/avatars"} {
		valid := base + "/" + id + "/" + digest + ".webp"
		if got := c.AvatarURL(User{ID: id, AvatarURL: valid}); got != valid {
			t.Fatal(got)
		}
		for _, bad := range []string{valid + "?x=1", valid + "#x", strings.Replace(valid, id, strings.Repeat("c", 32), 1), strings.Replace(valid, ".example", ".example.evil", 1), base + "/" + id + "/../" + digest + ".webp"} {
			if got := c.AvatarURL(User{ID: id, AvatarURL: bad}); got != "" {
				t.Fatalf("accepted %s", bad)
			}
		}
	}
}
func TestCDNRedirectFilename(t *testing.T) {
	remote := &objectstore.S3{}
	if err := remote.SetPublicBaseURL("https://cdn.example/fanmade"); err != nil {
		t.Fatal(err)
	}
	s := New(nil, Config{Objects: remote})
	w := httptest.NewRecorder()
	s.serveObject(w, httptest.NewRequest("GET", "/tja", nil), "objects/abc/song.tja", "日本語の曲.tja", "abc", "application/octet-stream", "attachment")
	target, err := url.Parse(w.Header().Get("Location"))
	if err != nil || w.Code != 302 {
		t.Fatal(w.Result(), err)
	}
	disposition, params, err := mime.ParseMediaType(target.Query().Get("response-content-disposition"))
	if err != nil || disposition != "attachment" || params["filename"] != "日本語の曲.tja" {
		t.Fatal(params, err)
	}
}
func TestCDNResourcesAndRoutes(t *testing.T) {
	pool := testDB(t, Fanmade)
	remote := teststore.New(t)
	if err := remote.SetPublicBaseURL("https://cdn.example/fanmade"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO test_sso_users(id,username,password_hash) VALUES('owner','cdnowner','unused');
 INSERT INTO charts(id,owner_ids,title,bpm,duration,tja_file,audio_file,cover_file) VALUES('cdn-song',ARRAY['owner'],'CDN',120,100,
 test_file('objects/song/tja','song.tja',repeat('a',64),12),test_file('objects/song/audio','audio.ogg',repeat('b',64),20),
 test_file('covers/song/cover.webp','cover.webp',repeat('d',64),14));`); err != nil {
		t.Fatal(err)
	}
	app := New(pool, Config{Objects: remote})
	handler := apidoc.Source(t, app.Handler())
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/charts/cdn-song/resources", nil))
	var payload struct {
		Resources map[string]struct {
			Path string `json:"path"`
		} `json:"resources"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &payload) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	if len(payload.Resources) != 3 || strings.Contains(w.Body.String(), "Url") || strings.Contains(w.Body.String(), "urlsExpire") {
		t.Fatal(w.Body.String())
	}
	// Files under the distribution root, in the bucket's prefix: no address, no signature.
	for kind, want := range map[string]string{"tja": "fanmade/test/objects/song/tja", "audio": "fanmade/test/objects/song/audio", "cover": "fanmade/test/covers/song/cover.webp"} {
		if payload.Resources[kind].Path != want {
			t.Fatal(kind, payload.Resources[kind])
		}
	}
	for _, method := range []string{"GET", "HEAD"} {
		for _, path := range []string{"audio", "tja"} {
			w = httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(method, "/api/charts/cdn-song/"+path, nil))
			// A redirect by chart ID is never cached: a replaced or removed chart is asked about again.
			if w.Code != 302 || !strings.HasPrefix(w.Header().Get("Location"), "https://cdn.example/fanmade/") || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
			}
		}
	}
	// A cover is given as its file under the distribution root, whatever its key; no API route
	// reads it.
	if _, err := pool.Exec(ctx, `INSERT INTO charts(id,owner_ids,title,bpm,duration,tja_file,audio_file,cover_file) VALUES('cdn-hashed',ARRAY['owner'],'CDN',120,100,
 test_file('objects/hashed/tja','song.tja',repeat('a',64),12),test_file('objects/hashed/audio','audio.ogg',repeat('b',64),20),
 test_file(repeat('e',64)||'.webp','cover.webp',repeat('e',64),14));`); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"cdn-song": "fanmade/test/covers/song/cover.webp", "cdn-hashed": "fanmade/test/" + strings.Repeat("e", 64) + ".webp"} {
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/charts/"+id+"?by=id", nil))
		var detail Chart
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &detail) != nil || detail.SongCoverPath != want {
			t.Fatalf("%s: %d songCoverPath %q", id, w.Code, detail.SongCoverPath)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE charts SET status='deleted' WHERE id='cdn-song'`); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"audio", "tja", "download", "resources"} {
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/charts/cdn-song/"+path, nil))
		if w.Code != 404 {
			t.Fatalf("removed %s: %d", path, w.Code)
		}
	}
}

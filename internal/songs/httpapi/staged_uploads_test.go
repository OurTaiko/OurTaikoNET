package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ourtaiko.dev/net/internal/apidoc"

	"ourtaiko.dev/net/internal/kit/tja"
	"ourtaiko.dev/net/internal/kit/video"
	"ourtaiko.dev/net/internal/web"
)

// A chart's files are staged one request each and then submitted by their IDs.
func TestStagedUploads(t *testing.T) {
	pool := testDB(t, Fanmade)
	ctx := context.Background()
	players := map[string]string{"owner": "89b6ef3a5cb57b6e04f74711d15a8a5f", "other": "1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f"}
	cookies := map[string]string{"owner": strings.Repeat("a", 64), "other": strings.Repeat("b", 64)}
	for name, id := range players {
		if _, err := pool.Exec(ctx, `INSERT INTO test_sso_users(id,username,password_hash) VALUES($1,$2,'unused')`, id, name); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO test_sessions(token_hash,user_id,csrf_token,expires_at) VALUES($1,$2,'csrf',now()+interval '1 day')`, web.Hash(cookies[name]), id); err != nil {
			t.Fatal(err)
		}
	}
	app := testServer(t, pool, Config{Origin: "http://localhost", Storage: t.TempDir()})
	audio, err := os.ReadFile("../../kit/audio/testdata/vorbis.ogg")
	if err != nil {
		t.Fatal(err)
	}
	type part struct {
		field, name string
		data        []byte
	}
	send := func(player, method, path, key string, parts ...part) *httptest.ResponseRecorder {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		for _, p := range parts {
			if p.name == "" {
				_ = form.WriteField(p.field, string(p.data))
				continue
			}
			out, _ := form.CreateFormFile(p.field, p.name)
			_, _ = out.Write(p.data)
		}
		_ = form.Close()
		r := httptest.NewRequest(method, path, &body)
		r.Header.Set("Content-Type", form.FormDataContentType())
		r.Header.Set("Origin", "http://localhost")
		r.Header.Set("X-CSRF-Token", "csrf")
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
			r.Header.Set("Prefer", "respond-async")
		}
		r.AddCookie(&http.Cookie{Name: "ourtaiko_session", Value: cookies[player]})
		w := httptest.NewRecorder()
		apidoc.Source(t, app.Handler()).ServeHTTP(w, r)
		return w
	}
	stage := func(p part) string {
		t.Helper()
		w := send("owner", "POST", "/api/uploads", "", p)
		var staged struct{ ID, Field, Name string }
		if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &staged) != nil || staged.Field != p.field || staged.Name != p.name || !stagedIDPattern.MatchString(staged.ID) {
			t.Fatal(w.Code, w.Body.String())
		}
		return staged.ID
	}
	submit := func(player, key string, ids map[string]string, extra ...part) *httptest.ResponseRecorder {
		data, _ := json.Marshal(ids)
		return send(player, "POST", "/api/charts", key, append(extra, part{"stagedFiles", "", data})...)
	}
	expect := func(w *httptest.ResponseRecorder, status int, code string) {
		t.Helper()
		if w.Code != status || !strings.Contains(w.Body.String(), code) {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	published := func(key string) string {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			var chart *string
			var raw []byte
			if pool.QueryRow(ctx, `SELECT chart_id,data FROM notifications WHERE recipient_id=$1 AND kind='upload_result' AND dedupe_key=$2`, players["owner"], "upload:"+key).Scan(&chart, &raw) == nil {
				if chart == nil || !strings.Contains(string(raw), `"published"`) {
					t.Fatal(string(raw))
				}
				return *chart
			}
		}
		t.Fatal("no upload notice")
		return ""
	}
	staged := func() int {
		entries, _ := os.ReadDir(app.stagedUserDir(players["owner"]))
		return len(entries)
	}
	chart := func(title string) part {
		return part{"tja", "chart.tja", []byte("TITLE:" + title + "\nBPM:120\nWAVE:vorbis.ogg\nCOURSE:Oni\nLEVEL:5\n#START\n1000,\n#END\n")}
	}
	sound := part{"audio", "vorbis.ogg", audio}

	// Staging checks each file as a submission would, and takes one file at a time.
	expect(send("owner", "POST", "/api/uploads", "", part{"audio", "sound.wav", audio}), 400, "UPLOAD_FILES_INVALID")
	expect(send("owner", "POST", "/api/uploads", "", part{"lyrics", "a.txt", []byte("x")}), 400, "UPLOAD_FILES_INVALID")
	expect(send("owner", "POST", "/api/uploads", "", chart("A"), sound), 400, "UPLOAD_FILES_INVALID")
	expect(send("", "POST", "/api/uploads", "", chart("A")), 401, "")
	if staged() != 0 {
		t.Fatal("refused staging left files")
	}

	// A refused submission leaves its staged files, so a corrected one can name them again.
	tjaID, audioID := stage(part{"tja", "chart.tja", []byte("broken")}), stage(sound)
	key := web.NewID()
	expect(submit("owner", key, map[string]string{"tja": tjaID, "audio": audioID}), 422, "TJA_")
	expect(submit("owner", key, map[string]string{"tja": audioID}), 400, "UPLOAD_FILES_INVALID")
	// A submission carries no file itself: every one is staged first.
	expect(send("owner", "POST", "/api/charts", key, chart("A"), sound), 400, "/api/uploads")
	expect(submit("owner", key, map[string]string{"audio": audioID}, chart("A")), 400, "/api/uploads")
	expect(submit("owner", key, map[string]string{"lyrics": tjaID}), 400, "UPLOAD_FILES_INVALID")
	// Another player's IDs name nothing of theirs.
	expect(submit("other", key, map[string]string{"tja": stage(chart("A")), "audio": audioID}), 409, "STAGED_FILE_MISSING")
	tjaID = stage(chart("Staged"))
	if w := submit("owner", key, map[string]string{"tja": tjaID, "audio": audioID}); w.Code != 202 {
		t.Fatal(w.Code, w.Body.String())
	}
	id := published(key)
	if c, err := app.chart(ctx, id); err != nil || c.Title != "Staged" || c.AudioHash == "" {
		t.Fatalf("%+v %v", c, err)
	}
	// The accepted submission used its files up; sent again, it has to stage them anew, and is
	// then answered from its receipt.
	expect(submit("owner", key, map[string]string{"tja": tjaID, "audio": audioID}), 409, "STAGED_FILE_MISSING")
	if w := submit("owner", key, map[string]string{"tja": stage(chart("Staged")), "audio": stage(sound)}); w.Code != 200 || !strings.Contains(w.Body.String(), id) {
		t.Fatal(w.Code, w.Body.String())
	}

	// A file may be staged up to the limit of its own field: audio is allowed more than a movie.
	stage(part{"audio", "large.ogg", make([]byte, video.MaxBytes+1<<20)})
	expect(send("owner", "POST", "/api/uploads", "", part{"movie", "large.mp4", make([]byte, video.MaxBytes+1)}), 413, "FILE_TOO_LARGE")
	expect(send("owner", "POST", "/api/uploads", "", part{"audio", "large.ogg", make([]byte, tja.MaxAudio+1)}), 413, "FILE_TOO_LARGE")

	// Files left over expire.
	old := stage(chart("Old"))
	past := time.Now().Add(-stagedUploadTTL)
	if err = os.Chtimes(filepath.Join(app.stagedUserDir(players["owner"]), old, stagedMetaFile), past, past); err != nil {
		t.Fatal(err)
	}
	expect(submit("owner", web.NewID(), map[string]string{"tja": old, "audio": stage(sound)}), 409, "STAGED_FILE_MISSING")
	// A player keeps at most maxStagedUploads: the oldest makes way for a new one.
	first := stage(chart("First"))
	for range maxStagedUploads {
		time.Sleep(5 * time.Millisecond)
		stage(chart("Later"))
	}
	if staged() > maxStagedUploads {
		t.Fatal("staged files over the limit:", staged())
	}
	expect(submit("owner", web.NewID(), map[string]string{"tja": first}), 409, "STAGED_FILE_MISSING")
}

// On the official source files are staged by its managers, and by the owners of its charts, who may
// replace their files.
func TestStagingOnTheOfficialSource(t *testing.T) {
	w := interactionWorldOf(t, Official)
	stage := func(user string) (int, string) {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		out, _ := form.CreateFormFile("tja", "chart.tja")
		_, _ = out.Write([]byte("TITLE:A\n"))
		_ = form.Close()
		r := httptest.NewRequest("POST", "/api/uploads", &body)
		r.Header.Set("Content-Type", form.FormDataContentType())
		r.Header.Set("Origin", "http://localhost")
		r.Header.Set("X-CSRF-Token", "csrf")
		r.AddCookie(&http.Cookie{Name: w.c.cookie, Value: w.c.tokens[user]})
		rec := httptest.NewRecorder()
		w.c.handler.ServeHTTP(rec, r)
		return rec.Code, rec.Body.String()
	}
	for user, want := range map[string]int{"admin": 201, "owner": 201, "alice": 403} {
		if code, body := stage(user); code != want {
			t.Fatal(user, code, body)
		}
	}
}

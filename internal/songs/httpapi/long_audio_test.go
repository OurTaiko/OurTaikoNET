package httpapi

import (
	"bytes"
	"context"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ourtaiko.dev/net/internal/web"
)

// A song of any length is published on both sources, with a preview from anywhere in it.
func TestLongAudioUpload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "long.ogg")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "anullsrc=r=8000:cl=mono", "-t", "1300", "-c:a", "libvorbis", path).CombinedOutput(); err != nil {
		t.Skip("ffmpeg with libvorbis is needed:", err, string(out))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for name, source := range map[string]*Source{"fanmade": Fanmade, "official": Official} {
		t.Run(name, func(t *testing.T) {
			pool := testDB(t, source)
			ctx := context.Background()
			user, cookie := "89b6ef3a5cb57b6e04f74711d15a8a5f", strings.Repeat("a", 64)
			if _, err := pool.Exec(ctx, `INSERT INTO test_sso_users(id,username,password_hash,is_admin) VALUES($1,'owner','unused',true)`, user); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, `INSERT INTO test_sessions(token_hash,user_id,csrf_token,expires_at) VALUES($1,$2,'csrf',now()+interval '1 day')`, web.Hash(cookie), user); err != nil {
				t.Fatal(err)
			}
			app := testServer(t, pool, Config{Source: source, Origin: "http://localhost", Storage: t.TempDir()})
			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			tf, _ := form.CreateFormFile("tja", "chart.tja")
			_, _ = tf.Write([]byte("TITLE:Long\nBPM:120\nWAVE:long.ogg\nDEMOSTART:1250\nCOURSE:Oni\nLEVEL:5\n#START\n1000,\n#END\n"))
			af, _ := form.CreateFormFile("audio", "long.ogg")
			_, _ = af.Write(data)
			_ = form.Close()
			r := httptest.NewRequest("POST", "/api/charts", &body)
			r.Header.Set("Content-Type", form.FormDataContentType())
			r.Header.Set("Origin", "http://localhost")
			r.Header.Set("X-CSRF-Token", "csrf")
			r.Header.Set("Idempotency-Key", web.NewID())
			r.AddCookie(&http.Cookie{Name: source.SessionCookie, Value: cookie})
			w := httptest.NewRecorder()
			asWebsite(app.Handler()).ServeHTTP(w, r)
			if w.Code != 201 {
				t.Fatal(w.Code, w.Body.String())
			}
			var duration, start, end float64
			if err := pool.QueryRow(ctx, `SELECT duration,demo_start,demo_end FROM charts`).Scan(&duration, &start, &end); err != nil {
				t.Fatal(err)
			}
			if math.Abs(duration-1300) > 1 || start != 1250 || end != 1265 {
				t.Fatal(duration, start, end)
			}
		})
	}
}

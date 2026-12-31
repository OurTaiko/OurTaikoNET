package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"ourtaiko.dev/net/internal/apidoc"
	"ourtaiko.dev/net/internal/kit/audio"
	"ourtaiko.dev/net/internal/kit/chartoffset"
	"ourtaiko.dev/net/internal/web"
)

// The manifest says what the audio measures as soon as an upload is answered, and the backfill
// measures what has no measurement or one of another version.
func TestMeasurements(t *testing.T) {
	ctx := context.Background()
	pool := testDB(t, Fanmade)
	cookie := strings.Repeat("a", 64)
	if _, err := pool.Exec(ctx, `INSERT INTO test_sso_users(id,username,password_hash) VALUES('89b6ef3a5cb57b6e04f74711d15a8a5f','tester','unused')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO test_sessions(token_hash,user_id,csrf_token,expires_at) VALUES($1,'89b6ef3a5cb57b6e04f74711d15a8a5f','csrf',now()+interval '1 day')`, web.Hash(cookie)); err != nil {
		t.Fatal(err)
	}
	app := testServer(t, pool, Config{Origin: "http://localhost", Storage: t.TempDir()})
	handler := asWebsite(apidoc.Source(t, app.Handler()))
	call := func(r *http.Request, want int, answer any) {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want || json.Unmarshal(w.Body.Bytes(), answer) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	for _, name := range []string{"vorbis.ogg", "cbr.mp3"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("../../kit/audio/testdata/" + name)
			if err != nil {
				t.Fatal(err)
			}
			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			tf, _ := form.CreateFormFile("tja", "chart.tja")
			fmt.Fprintf(tf, "TITLE:Audio Test\nBPM:120\nWAVE:%s\nCOURSE:Oni\nLEVEL:5\n#START\n1000,\n#END\n", name)
			af, _ := form.CreateFormFile("audio", name)
			af.Write(data)
			form.Close()
			r := httptest.NewRequest("POST", "/api/charts", &body)
			r.Header.Set("Content-Type", form.FormDataContentType())
			r.Header.Set("Origin", "http://localhost")
			r.Header.Set("X-CSRF-Token", "csrf")
			r.Header.Set("Idempotency-Key", web.NewID())
			r.AddCookie(&http.Cookie{Name: "ourtaiko_session", Value: cookie})
			var chart Chart
			call(r, 201, &chart)

			manifest := func() (m getChartResourcesResponse) {
				t.Helper()
				call(httptest.NewRequest("GET", "/api/charts/"+chart.ID+"/resources", nil), 200, &m)
				return
			}
			first := manifest()
			// Half a second of a sine at about a tenth of full scale.
			if l := first.AudioLevel; l == nil || l.MeterVersion != audio.MeterVersion || l.Peak < 0.05 || l.Peak > 0.2 || l.Loudness == nil || *l.Loudness < -30 || *l.Loudness > -10 {
				t.Fatalf("level %+v", l)
			}
			if o := first.MeasuredOffset; o == nil || o.AnalyzerVersion != chartoffset.Version || o.Confidence != string(chartoffset.Unreliable) {
				t.Fatalf("offset %+v", o)
			}

			// Before the backfill a chart without measurements has none, and is served.
			if _, err = pool.Exec(ctx, `DELETE FROM audio_levels`); err != nil {
				t.Fatal(err)
			}
			if _, err = pool.Exec(ctx, `UPDATE chart_offsets SET analyzer_version=0,confidence='high',delta_ms=99`); err != nil {
				t.Fatal(err)
			}
			if m := manifest(); m.AudioLevel != nil || m.MeasuredOffset == nil || m.MeasuredOffset.AnalyzerVersion != 0 || m.Resources.Audio == nil {
				t.Fatalf("unmeasured %+v", m)
			}
			if err = app.BackfillMeasurements(ctx); err != nil {
				t.Fatal(err)
			}
			again := manifest()
			if again.AudioLevel == nil || *again.AudioLevel.Loudness != *first.AudioLevel.Loudness || again.AudioLevel.Peak != first.AudioLevel.Peak {
				t.Fatalf("level %+v, want %+v", again.AudioLevel, first.AudioLevel)
			}
			if again.MeasuredOffset.AnalyzerVersion != chartoffset.Version || again.MeasuredOffset.Confidence != first.MeasuredOffset.Confidence {
				t.Fatalf("offset %+v, want %+v", again.MeasuredOffset, first.MeasuredOffset)
			}
			if left, err := app.unmeasured(ctx, ""); err != nil || len(left) != 0 {
				t.Fatal("still unmeasured", left, err)
			}
		})
	}
	// What one chart's files cannot be read for does not keep the others from being measured.
	if _, err := pool.Exec(ctx, `DELETE FROM chart_offsets`); err != nil {
		t.Fatal(err)
	}
	var key string
	if err := pool.QueryRow(ctx, `SELECT r.storage_key FROM charts c JOIN chart_resources r ON r.id=c.audio_file ORDER BY c.created_at DESC LIMIT 1`).Scan(&key); err != nil {
		t.Fatal(err)
	}
	if err := app.Config.Objects.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if err := app.BackfillMeasurements(ctx); err != nil {
		t.Fatal(err)
	}
	if left, err := app.unmeasured(ctx, ""); err != nil || len(left) != 1 || left[0].audio.key != key {
		t.Fatal("want only the one without its audio", left, err)
	}
}

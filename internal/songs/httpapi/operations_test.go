package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"ourtaiko.dev/net/internal/apidoc"
	"ourtaiko.dev/net/internal/kit/tja"
	"ourtaiko.dev/net/internal/kit/video"
)

// GET /api/upload-rules is a typed operation: served on the source's mux beside its other
// routes, answered as the document generated from it says, with no database.
func TestUploadRules(t *testing.T) {
	h := apidoc.Source(t, New(nil, Config{}).Handler())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/upload-rules", nil))
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var got getUploadRulesResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ValidationVersion != tja.Version || got.MaxTjaBytes != tja.MaxTJA || got.MovieOutput.Extension != "."+video.Extension || got.MovieOutput.Audio {
		t.Fatalf("%+v", got)
	}
	if w.Header().Get("X-Request-ID") == "" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("the source's headers are missing: %v", w.Header())
	}
}

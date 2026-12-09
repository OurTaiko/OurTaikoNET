package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"ourtaiko.dev/net/internal/kit/tja"
	"ourtaiko.dev/net/internal/web"
)

// The lyric file sent is the one LYRICS (or LYRICFILE) names, which the TJA must declare; it
// is stored as UTF-8 under its content with the format's extension, the stored TJA's LYRICS
// names it so, and the resource list, the lyrics route and the package carry it. A
// replacement still declaring LYRICS keeps the stored file; one without drops it.
func TestChartLyricsFollowTheirHeader(t *testing.T) {
	bothSources(t, testChartLyricsFollowTheirHeader)
}

func testChartLyricsFollowTheirHeader(t *testing.T, w interactionWorld) {
	if !tja.Available() {
		t.Skip("tjaparser not found: set TJAPARSER_BIN or put it on PATH")
	}
	s := w.s
	ctx := context.Background()
	audio, err := os.ReadFile("../../kit/audio/testdata/vorbis.ogg")
	if err != nil {
		t.Fatal(err)
	}
	type part struct {
		field, name string
		data        []byte
	}
	send := func(method, path string, parts ...part) *httptest.ResponseRecorder {
		t.Helper()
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
		r.Header.Set("Idempotency-Key", web.NewID())
		r.RemoteAddr = fmt.Sprintf("10.8.%d.1:1234", w.c.n.Add(1)&255)
		r.AddCookie(&http.Cookie{Name: w.c.cookie, Value: w.c.tokens["admin"]})
		rec := httptest.NewRecorder()
		w.c.handler.ServeHTTP(rec, r)
		return rec
	}
	upload := func(want int, parts ...part) Chart {
		t.Helper()
		rec := send("POST", "/api/charts", parts...)
		if rec.Code != want {
			t.Fatalf("status %d want %d: %s", rec.Code, want, rec.Body.String())
		}
		var c Chart
		_ = json.Unmarshal(rec.Body.Bytes(), &c)
		return c
	}
	refused := func(code, wantCode string, parts ...part) {
		t.Helper()
		rec := send("POST", "/api/charts", parts...)
		if rec.Code < 400 || !strings.Contains(rec.Body.String(), `"`+wantCode+`"`) {
			t.Fatalf("%s: %d %s", code, rec.Code, rec.Body.String())
		}
	}
	chart := func(title, headers string) part {
		return part{"tja", "chart.tja", []byte("TITLE:" + title + "\nBPM:120\n" + headers + "WAVE:music.ogg\nCOURSE:Oni\nLEVEL:5\n#START\n1000,\n#END\n")}
	}
	sound := part{"audio", "music.ogg", audio}
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		w.c.handler.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec
	}
	stored := func(id string) string {
		t.Helper()
		var key string
		if err := s.DB.QueryRow(ctx, `SELECT r.storage_key FROM charts c JOIN chart_resources r ON r.id=c.tja_file WHERE c.id=$1`, id).Scan(&key); err != nil {
			t.Fatal(err)
		}
		f, err := s.Config.Objects.Open(ctx, key)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		data, _ := io.ReadAll(f)
		return string(data)
	}
	declares := func(id, want string) {
		t.Helper()
		if text := stored(id); !strings.Contains(text, want) {
			t.Fatalf("stored TJA of %s lacks %q:\n%s", id, want, text)
		}
	}

	text := "[00:01.00]かなうた\n[00:03.00]<00:03.00>ど<00:03.50>ん\n"
	bom := append([]byte{0xEF, 0xBB, 0xBF}, text...)

	// The file is matched by its name, which LYRICS may give as a path, and kept without its BOM.
	sung := upload(201, chart("A", "LYRICS:lyrics\\Song.lrc\n"), sound, part{"lyrics", "Song.lrc", bom})
	if sung.LyricsHash != web.Hash(text) || sung.LyricsFormat != "lrc" || sung.LyricsSize != int64(len(text)) {
		t.Fatalf("lyrics not saved as text: %q %q %d", sung.LyricsHash, sung.LyricsFormat, sung.LyricsSize)
	}
	declares(sung.ID, "\nLYRICS:"+sung.LyricsHash+".lrc\n")
	if rec := get("/api/charts/" + sung.ID + "/lyrics"); rec.Code == 200 {
		if rec.Body.String() != text || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") {
			t.Fatalf("lyrics route: %q %s", rec.Body.String(), rec.Header().Get("Content-Type"))
		}
	} else if rec.Code != 302 || !strings.Contains(rec.Header().Get("Location"), sung.LyricsHash+".lrc") {
		t.Fatalf("lyrics route: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	var listed struct {
		Resources map[string]resourceLink `json:"resources"`
	}
	_ = json.Unmarshal(get("/api/charts/"+sung.ID+"/resources").Body.Bytes(), &listed)
	if l := listed.Resources["lyrics"]; !strings.HasSuffix(l.Path, sung.LyricsHash+".lrc") || l.SHA256 != sung.LyricsHash || l.Size != sung.LyricsSize || l.Format != "lrc" {
		t.Fatalf("resources lyrics: %+v", listed.Resources)
	}
	rec := get("/api/charts/" + sung.ID + "/download")
	archive, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatalf("package: %d %v", rec.Code, err)
	}
	packed := false
	for _, f := range archive.File {
		if f.Name == sung.LyricsHash+".lrc" {
			r, _ := f.Open()
			data, _ := io.ReadAll(r)
			packed = string(data) == text
		}
	}
	if !packed {
		t.Fatal("the package lacks the lyric file under the name its TJA gives")
	}

	// OpenTaiko's LYRICFILE names it too; the stored TJA then names it with LYRICS alone.
	vtt := "WEBVTT\n\n00:01.000 --> 00:02.000\n歌\n"
	subtitled := upload(201, chart("B", "LYRICFILE:Song.vtt\n"), sound, part{"lyrics", "Song.vtt", []byte(vtt)})
	declares(subtitled.ID, "\nLYRICFILE:\n")
	if names := tja.LyricFiles([]byte(stored(subtitled.ID))); len(names) != 1 || names[0] != subtitled.LyricsHash+".vtt" {
		t.Fatalf("stored LYRICFILE chart names %q", names)
	}

	refused("undeclared", "UPLOAD_FILES_INVALID", chart("C", ""), sound, part{"lyrics", "a.lrc", []byte(text)})
	refused("mismatched", "TJA_LYRICS_MISMATCH", chart("C", "LYRICS:a.lrc\n"), sound, part{"lyrics", "b.lrc", []byte(text)})
	refused("several", "TJA_LYRICS_MULTIPLE", chart("C", "LYRICS:a.lrc,b.lrc\n"), sound, part{"lyrics", "a.lrc", []byte(text)})
	refused("Shift-JIS", "LYRICS_INVALID", chart("C", "LYRICS:a.lrc\n"), sound, part{"lyrics", "a.lrc", []byte{'[', 0x82, 0xa0, ']'}})
	refused("not lyrics", "UPLOAD_FILES_INVALID", chart("C", "LYRICS:a.txt\n"), sound, part{"lyrics", "a.txt", []byte(text)})

	// Declared without a file: published without lyrics.
	silent := upload(201, chart("D", "LYRICS:a.lrc\n"), sound)
	if silent.LyricsHash != "" {
		t.Fatal("unexpected lyrics")
	}
	declares(silent.ID, "\nLYRICS:\n")
	if rec := get("/api/charts/" + silent.ID + "/lyrics"); rec.Code != 404 {
		t.Fatalf("lyrics served for a chart without: %d", rec.Code)
	}

	// A replacement still declaring LYRICS keeps the stored file; a new one replaces it; one
	// without LYRICS drops it.
	confirm := part{"confirmReset", "", []byte("true")}
	if rec := send("PUT", "/api/charts/"+sung.ID+"/files", chart("A2", "LYRICS:renamed.ass\n"), confirm); rec.Code != 200 {
		t.Fatalf("replacement keeping the lyrics: %d %s", rec.Code, rec.Body.String())
	}
	declares(sung.ID, "\nLYRICS:"+sung.LyricsHash+".lrc\n")
	ass := "[Script Info]\nPlayResY: 1080\n"
	rec = send("PUT", "/api/charts/"+sung.ID+"/files", chart("A3", "LYRICS:new.ass\n"), confirm, part{"lyrics", "new.ass", []byte(ass)})
	var changed Chart
	_ = json.Unmarshal(rec.Body.Bytes(), &changed)
	if rec.Code != 200 || changed.LyricsHash != web.Hash(ass) || changed.LyricsFormat != "ass" {
		t.Fatalf("replacement with new lyrics: %d %s", rec.Code, rec.Body.String())
	}
	declares(sung.ID, "\nLYRICS:"+changed.LyricsHash+".ass\n")
	var kept int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM chart_resources WHERE storage_key=$1`, sung.LyricsHash+".lrc").Scan(&kept); err != nil || kept != 0 {
		t.Fatalf("the replaced lyric file is kept: %d %v", kept, err)
	}
	rec = send("PUT", "/api/charts/"+sung.ID+"/files", chart("A4", ""), confirm)
	var dropped Chart
	_ = json.Unmarshal(rec.Body.Bytes(), &dropped)
	if rec.Code != 200 || dropped.LyricsHash != "" || strings.Contains(stored(sung.ID), "LYRICS") {
		t.Fatalf("replacement dropping the lyrics: %d %s", rec.Code, rec.Body.String())
	}
}

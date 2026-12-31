package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"ourtaiko.dev/net/internal/apidoc"

	"ourtaiko.dev/net/internal/songs/teststore"
	"ourtaiko.dev/net/internal/web"

	"ourtaiko.dev/net/internal/kit/cover"
)

func TestCoverLifecycle(t *testing.T) {
	t.Run("jpg-png", func(t *testing.T) { testCoverLifecycle(t, false, false) })
	t.Run("s3", func(t *testing.T) { testCoverLifecycle(t, false, true) })
	t.Run("webp", func(t *testing.T) { testCoverLifecycle(t, true, false) })
}

func testCoverLifecycle(t *testing.T, useWebP, remote bool) {
	// testDB creates a database of the test's own, dropped in t.Cleanup.
	pool := testDB(t, Fanmade)
	ctx := context.Background()
	var name string
	if err := pool.QueryRow(ctx, `SELECT current_database()`).Scan(&name); err != nil || !strings.HasPrefix(name, "otn_test_") {
		t.Fatalf("refuse non-isolated test database: %q %v", name, err)
	}
	_, err := pool.Exec(ctx, `INSERT INTO test_sso_users(id,username,password_hash,is_admin) VALUES(repeat('1',32),'owner','unused',false),(repeat('2',32),'other','unused',false),(repeat('3',32),'admin','unused',true)`)
	if err != nil {
		t.Fatal(err)
	}
	cookies := map[string]string{}
	for index, id := range []string{"owner", "other", "admin"} {
		cookies[id] = web.NewID() + web.NewID()
		if _, err = pool.Exec(ctx, `INSERT INTO test_sessions(token_hash,user_id,csrf_token,expires_at) VALUES($1,$2,'csrf',now()+interval '1 day')`, web.Hash(cookies[id]), strings.Repeat(string(rune('1'+index)), 32)); err != nil {
			t.Fatal(err)
		}
	}
	cfg := Config{Origin: "http://localhost", Storage: t.TempDir()}
	if remote {
		cfg.Objects = teststore.New(t)
	}
	app := testServer(t, pool, cfg)
	handler := asWebsite(apidoc.Source(t, app.Handler()))
	type part struct {
		field, name string
		data        []byte
	}
	send := func(method, path, user, csrf, key string, parts ...part) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		for _, p := range parts {
			if p.name == "" {
				_ = form.WriteField(p.field, string(p.data))
			} else {
				out, e := form.CreateFormFile(p.field, p.name)
				if e != nil {
					t.Fatal(e)
				}
				_, _ = out.Write(p.data)
			}
		}
		_ = form.Close()
		r := httptest.NewRequest(method, path, &body)
		r.Header.Set("Origin", "http://localhost")
		r.Header.Set("Content-Type", form.FormDataContentType())
		r.Header.Set("X-CSRF-Token", csrf)
		r.Header.Set("Idempotency-Key", key)
		if user != "" {
			r.AddCookie(&http.Cookie{Name: "ourtaiko_session", Value: cookies[user]})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	status := func(w *httptest.ResponseRecorder, want int) {
		t.Helper()
		if w.Code != want {
			t.Fatalf("status %d want %d: %s", w.Code, want, w.Body.String())
		}
	}
	decode := func(w *httptest.ResponseRecorder) Chart {
		t.Helper()
		var c Chart
		if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	count := func(query string) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, query).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	picture := func(jpg bool, c color.NRGBA) []byte {
		img := image.NewNRGBA(image.Rect(0, 0, 40, 30))
		for y := 0; y < 30; y++ {
			for x := 0; x < 40; x++ {
				img.SetNRGBA(x, y, c)
			}
		}
		var b bytes.Buffer
		if jpg {
			_ = jpeg.Encode(&b, img, nil)
		} else {
			_ = png.Encode(&b, img)
		}
		return b.Bytes()
	}
	pngImage := picture(false, color.NRGBA{R: 255, A: 180})
	jpgImage := picture(true, color.NRGBA{B: 255, A: 255})
	audio, err := os.ReadFile("../../kit/audio/testdata/vorbis.ogg")
	if err != nil {
		t.Fatal(err)
	}
	parts := []part{{"tja", "chart.tja", []byte("TITLE:Cover test\nBPM:120\nWAVE:music.ogg\nCOURSE:Oni\nLEVEL:5\n#START\n1000,\n#END\n")}, {"audio", "music.ogg", audio}, {"cover", "cover.png", pngImage}}
	if useWebP {
		data, err := cover.Encode(ctx, "cover.png", pngImage)
		if err != nil {
			t.Fatal(err)
		}
		parts[2] = part{"cover", "cover.webp", data}
	}
	key := web.NewID()
	w := send("POST", "/api/charts", "owner", "csrf", key, parts...)
	status(w, 201)
	original := decode(w)
	if original.CoverHash == "" {
		t.Fatal("upload response missing cover hash")
	}
	path := "/api/charts/" + original.ID + "/cover"
	get := func(url, etag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", url, nil)
		r.Header.Set("If-None-Match", etag)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	// Covers are read from the bucket only: there is no API route to read one.
	status(get(path, ""), 404)
	initialBytes := storedCover(t, app, "charts", original.ID)
	if len(initialBytes) < 12 || string(initialBytes[8:12]) != "WEBP" {
		t.Fatal("not WebP")
	}
	if web.Hash(string(initialBytes)) != original.CoverHash {
		t.Fatal("incorrect hash")
	}
	var firstID string
	if err = pool.QueryRow(ctx, `SELECT r.storage_key FROM charts c JOIN chart_resources r ON r.id=c.cover_file WHERE c.id=$1`, original.ID).Scan(&firstID); err != nil {
		t.Fatal(err)
	}
	status(send("POST", "/api/charts", "owner", "csrf", key, parts...), 200)
	if count(`SELECT count(*) FROM chart_resources WHERE extension='webp'`) != 1 || count(`SELECT count(*) FROM chart_resources WHERE extension='tja' OR original_filename='music.ogg'`) != 2 {
		t.Fatal("retry duplicated records")
	}
	changed := append([]part(nil), parts...)
	changed[2] = part{"cover", "new.jpg", jpgImage}
	if useWebP {
		data, err := cover.Encode(ctx, "new.jpg", jpgImage)
		if err != nil {
			t.Fatal(err)
		}
		changed[2] = part{"cover", "new.WEBP", data}
	}
	status(send("POST", "/api/charts", "owner", "csrf", key, changed...), 409)
	for _, tc := range []struct {
		user, csrf string
		status     int
	}{{"", "csrf", 401}, {"owner", "wrong", 403}, {"other", "csrf", 403}, {"admin", "wrong", 403}} {
		status(send("PUT", path, tc.user, tc.csrf, "", changed[2]), tc.status)
	}
	for _, tc := range []struct {
		p      part
		status int
	}{{part{"cover", "bad.webp", []byte("bad")}, 422}, {part{"cover", "bad.png", []byte("bad")}, 422}, {part{"cover", "file.svg", pngImage}, 400}, {part{"cover", "huge.png", make([]byte, cover.MaxBytes+1)}, 413}} {
		status(send("PUT", path, "owner", "csrf", "", tc.p), tc.status)
	}
	status(send("PUT", path, "owner", "csrf", "", changed[2], changed[2]), 400)
	status(send("PUT", path, "owner", "csrf", "", changed[2], part{"unexpected", "", []byte("value")}), 400)
	if !bytes.Equal(storedCover(t, app, "charts", original.ID), initialBytes) {
		t.Fatal("validation changed cover")
	}
	// This trigger exists only inside the temporary schema. Force failure after
	// the new file is stored to prove that the previous cover stays referenced.
	_, err = pool.Exec(ctx, `CREATE FUNCTION reject_cover() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test write failure'; END $$; CREATE TRIGGER reject_cover BEFORE UPDATE OF cover_file ON charts FOR EACH ROW EXECUTE FUNCTION reject_cover()`)
	if err != nil {
		t.Fatal(err)
	}
	status(send("PUT", path, "owner", "csrf", "", changed[2]), 503)
	if !bytes.Equal(storedCover(t, app, "charts", original.ID), initialBytes) {
		t.Fatal("transaction lost old cover")
	}
	if _, err = pool.Exec(ctx, `DROP TRIGGER reject_cover ON charts; DROP FUNCTION reject_cover()`); err != nil {
		t.Fatal(err)
	}
	w = send("PUT", path, "admin", "csrf", "", changed[2])
	status(w, 200)
	var result struct {
		CoverHash string `json:"coverHash"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &result)
	if result.CoverHash == "" || result.CoverHash == original.CoverHash {
		t.Fatal("hash unchanged")
	}
	var secondID string
	if err = pool.QueryRow(ctx, `SELECT r.storage_key FROM charts c JOIN chart_resources r ON r.id=c.cover_file WHERE c.id=$1`, original.ID).Scan(&secondID); err != nil {
		t.Fatal(err)
	}
	if firstID == secondID || count(`SELECT count(*) FROM chart_resources WHERE extension='webp'`) != 1 {
		t.Fatal("old cover row retained")
	}
	if bytes.Equal(storedCover(t, app, "charts", original.ID), initialBytes) {
		t.Fatal("serving old cover")
	}
	detail := decode(get("/api/charts/"+original.ID+"?by=id", ""))
	if detail.CoverHash != result.CoverHash || detail.ID != original.ID || detail.OwnerID != original.OwnerID || detail.AudioHash != original.AudioHash || detail.TJAHash != original.TJAHash {
		t.Fatal("changed chart resources")
	}
	// Revoking the role also removes access for an existing administrator session.
	if _, err = pool.Exec(ctx, `UPDATE test_sso_users SET is_admin=false WHERE id=repeat('3',32)`); err != nil {
		t.Fatal(err)
	}
	status(send("PUT", path, "admin", "csrf", "", parts[2]), 403)
	if web.Hash(string(storedCover(t, app, "charts", original.ID))) != result.CoverHash {
		t.Fatal("revoked administrator changed cover")
	}
	w = get("/api/charts", "")
	status(w, 200)
	if !strings.Contains(w.Body.String(), result.CoverHash) {
		t.Fatal("list missing cover")
	}
	// The game's list names the cover as the website's does.
	w = get("/api/game/catalog", "")
	status(w, 200)
	if !strings.Contains(w.Body.String(), result.CoverHash) {
		t.Fatal("game list missing cover")
	}
	replacement := []part{parts[0], {"confirmReset", "", []byte("true")}}
	w = send("PUT", "/api/charts/"+original.ID+"/files", "owner", "csrf", web.NewID(), replacement...)
	status(w, 200)
	if decode(w).CoverHash != result.CoverHash {
		t.Fatal("file replacement lost cover")
	}
	if count(`SELECT count(*) FROM chart_resources WHERE extension='tja' OR original_filename='music.ogg'`) != 2 || count(`SELECT count(*) FROM chart_resources WHERE extension='webp'`) != 1 {
		t.Fatal("unexpected file records")
	}
	// A file update may explicitly replace the cover, while omission above preserves it.
	if _, err = pool.Exec(ctx, `UPDATE test_sso_users SET is_admin=true WHERE id=repeat('3',32)`); err != nil {
		t.Fatal(err)
	}
	updatePath := "/api/charts/" + original.ID + "/files"
	updateKey := web.NewID()
	withCover := append(append([]part(nil), replacement...), parts[2])
	w = send("PUT", updatePath, "admin", "csrf", updateKey, withCover...)
	status(w, 200)
	if decode(w).CoverHash != original.CoverHash {
		t.Fatal("file replacement did not save selected cover")
	}
	status(send("PUT", updatePath, "admin", "csrf", updateKey, withCover...), 200)
	withCover[len(withCover)-1] = changed[2]
	status(send("PUT", updatePath, "admin", "csrf", updateKey, withCover...), 409)
	status(send("PUT", updatePath, "admin", "csrf", updateKey, replacement...), 409)
	if web.Hash(string(storedCover(t, app, "charts", original.ID))) != original.CoverHash {
		t.Fatal("conflicting retry changed cover")
	}
	status(send("DELETE", "/api/charts/"+original.ID, "owner", "csrf", ""), 200)
	status(send("PUT", path, "owner", "csrf", "", changed[2]), 404)
	// The deleted song keeps its cover, with its other files; the rest of the test is of
	// others, so it goes for good here.
	if web.Hash(string(storedCover(t, app, "charts", original.ID))) != original.CoverHash {
		t.Fatal("deleted song lost its cover")
	}
	purge(t, app, original.ID)
	w = send("POST", "/api/charts", "owner", "csrf", web.NewID(), parts[:2]...)
	status(w, 201)
	if decode(w).CoverHash != "" {
		t.Fatal("unexpected cover")
	}
	status(get("/api/charts/"+decode(w).ID+"/cover", ""), 404)
	// Two simultaneous owner changes must leave exactly one complete cover.
	optionalID := decode(w).ID
	if _, err = pool.Exec(ctx, `UPDATE charts SET owner_ids=array_append(owner_ids,repeat('2',32)) WHERE id=$1`, optionalID); err != nil {
		t.Fatal(err)
	}
	status(send("PUT", "/api/charts/"+optionalID+"/cover", "other", "csrf", "", parts[2]), 200)
	responses := make(chan *httptest.ResponseRecorder, 2)
	for _, image := range []part{parts[2], changed[2]} {
		go func(image part) {
			responses <- send("PUT", "/api/charts/"+optionalID+"/cover", "owner", "csrf", "", image)
		}(image)
	}
	for range 2 {
		status(<-responses, 200)
	}
	if count(`SELECT count(*) FROM chart_resources WHERE extension='webp'`) != 1 {
		t.Fatal("concurrent replacement retained multiple images")
	}
	var storedHash string
	if err := pool.QueryRow(ctx, `SELECT r.sha256 FROM charts c JOIN chart_resources r ON r.id=c.cover_file WHERE c.id=$1`, optionalID).Scan(&storedHash); err != nil || storedHash != web.Hash(string(storedCover(t, app, "charts", optionalID))) {
		t.Fatal("concurrent replacement corrupted cover", err)
	}
	status(send("DELETE", "/api/charts/"+optionalID, "owner", "csrf", ""), 200)
	purge(t, app, optionalID)
	invalid := append([]part(nil), parts...)
	invalid[0] = part{"tja", "broken.tja", []byte("not a chart")}
	status(send("POST", "/api/charts", "owner", "csrf", web.NewID(), invalid...), 422)
	if count(`SELECT count(*) FROM charts`) != 0 || count(`SELECT count(*) FROM chart_resources WHERE extension='webp'`) != 0 {
		t.Fatal("invalid upload persisted data")
	}
}

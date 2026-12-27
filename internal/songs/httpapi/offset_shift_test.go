package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"ourtaiko.dev/net/internal/kit/constants"
	"ourtaiko.dev/net/internal/kit/tja"
	"ourtaiko.dev/net/internal/web"
)

// A replacement that changes nothing of a block but OFFSET keeps the block's scores and moves
// their recordings with the notes; a block that plays differently is retired as before. The
// stored charts learn their hash without OFFSET from the backfill, which changes neither
// their scores nor their update_at.
func TestOffsetOnlyReplacementKeepsScores(t *testing.T) {
	if !tja.Available() {
		t.Skip("tjaparser not found: set TJAPARSER_BIN or put it on PATH")
	}
	w := interactionWorldOf(t, Official)
	s := w.s
	ctx := context.Background()
	chart := func(offset, oni string) string {
		return "TITLE:Original\nBPM:120\nOFFSET:" + offset + "\nWAVE:a.ogg\nCOURSE:Hard\nLEVEL:5\n#START\n1000,\n#END\nCOURSE:Oni\nLEVEL:8\n#START\n" + oni + ",\n#END\n"
	}
	source := []byte(chart("-1.5", "1100"))
	sum := sha256.Sum256(source)
	digest := hex.EncodeToString(sum[:])
	if err := os.WriteFile(filepath.Join(s.Config.Storage, digest+".tja"), source, 0o600); err != nil {
		t.Fatal(err)
	}
	var tjaID, audioID int64
	err := s.DB.QueryRow(ctx, `INSERT INTO chart_resources(storage_key,original_filename,sha256,byte_size,extension) VALUES($1,'a.tja',$2,$3,'tja') RETURNING id`,
		digest+".tja", digest, len(source)).Scan(&tjaID)
	if err == nil {
		err = s.DB.QueryRow(ctx, `INSERT INTO chart_resources(storage_key,original_filename,sha256,byte_size,extension) VALUES($1,'a.ogg',$2,1,'ogg') RETURNING id`,
			digest+".ogg", digest).Scan(&audioID)
	}
	if err == nil {
		_, err = s.DB.Exec(ctx, `UPDATE charts SET title='Original',tja_file=$2,audio_file=$3,duration=10,offset_seconds=-1.5,title_translations='{"origin":"Original"}',subtitle_translations='{}' WHERE id=$1`, w.song, tjaID, audioID)
	}
	if err != nil {
		t.Fatal(err)
	}
	meta, issue := tja.Parse(source, "")
	if issue != nil {
		t.Fatal(issue)
	}
	for _, d := range meta.Difficulties {
		if d.HashWithoutOffset == "" || d.OffsetUS == nil || *d.OffsetUS != -1500000 || d.HashWithoutOffset == d.Hash {
			t.Fatalf("the block's OFFSET and hash without it were not read: %+v", d)
		}
	}
	tx, err := s.DB.Begin(ctx)
	if err == nil {
		err = setDifficulties(ctx, tx, w.song, meta.Difficulties)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		t.Fatal(err)
	}
	slot := func(course string) (id int64) {
		t.Helper()
		if err := s.DB.QueryRow(ctx, `SELECT id FROM chart_difficulties WHERE chart_id=$1 AND course=$2`, w.song, course).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return
	}
	hard, oni := slot("Hard"), slot("Oni")
	const recording = `{"version":1,"audio_offset_ms":7,"visual_offset_ms":-3,"inputs":[[1000,1],[1500.5,2],[1500.5,0],[-20.25,3]]}`
	play := func(id string, block int64, latest bool, replay any) {
		t.Helper()
		if _, err := s.DB.Exec(ctx, `INSERT INTO scores(id,user_id,difficulty_id,good,ok,bad,score,drumroll,max_combo,payload_digest,is_latest,replay_data)
 VALUES($1,$2,$3,1,0,0,1000,0,1,repeat('a',64),$4,$5::jsonb)`, id, testUsers["alice"].ID, block, latest, replay); err != nil {
			t.Fatal(err)
		}
	}
	play("hardplay", hard, true, recording)
	play("hardbare", hard, true, nil)
	play("hardolder", hard, false, recording)
	play("oniplay", oni, true, recording)
	course := web.NewID()
	if _, err := s.DB.Exec(ctx, `INSERT INTO dan_courses(id,owner_id,title,exams,code) VALUES($1,$2,'{"ja":"初段"}','[]','DAN001')`, course, testUsers["alice"].ID); err == nil {
		_, err = s.DB.Exec(ctx, `INSERT INTO dan_course_songs(course_id,position,source,chart_id,course,side) VALUES($1,0,$3,$2,'Hard','single'),($1,1,$3,$2,'Oni','single')`, course, w.song, s.source().schema())
	}
	if err != nil {
		t.Fatal(err)
	}

	type played struct {
		latest bool
		inputs string
	}
	state := func(id string) (v played) {
		t.Helper()
		var inputs *string
		if err := s.DB.QueryRow(ctx, `SELECT is_latest,(replay_data->'inputs')::text FROM scores WHERE id=$1`, id).Scan(&v.latest, &inputs); err != nil {
			t.Fatal(err)
		}
		if inputs != nil {
			v.inputs = *inputs
		}
		return
	}
	valid := func(course string) (v bool) {
		t.Helper()
		if err := s.DB.QueryRow(ctx, `SELECT valid FROM dan_course_songs WHERE chart_id=$1 AND course=$2`, w.song, course).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return
	}
	reset := func() (v bool) {
		t.Helper()
		if err := s.DB.QueryRow(ctx, `SELECT scores_reset FROM chart_versions WHERE chart_id=$1 ORDER BY version DESC LIMIT 1`, w.song).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return
	}
	send := func(method, path, chart string) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		part, _ := form.CreateFormFile("tja", "new.tja")
		part.Write([]byte(chart))
		form.WriteField("confirmReset", "true")
		form.Close()
		r := httptest.NewRequest(method, path, &body)
		r.Header.Set("Content-Type", form.FormDataContentType())
		r.Header.Set("Origin", "http://localhost")
		r.Header.Set("X-CSRF-Token", "csrf")
		r.Header.Set("Idempotency-Key", web.NewID())
		r.RemoteAddr = fmt.Sprintf("10.9.%d.1:1234", w.c.n.Add(1)&255)
		r.AddCookie(&http.Cookie{Name: w.c.cookie, Value: w.c.tokens["owner"]})
		rec := httptest.NewRecorder()
		w.c.handler.ServeHTTP(rec, r)
		return rec
	}
	path := w.chart(w.song) + "/files"
	preview := func(chart string) string {
		t.Helper()
		rec := send("POST", path+"/preview", chart)
		var v struct{ Blocks []replacementBlock }
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
			t.Fatal(rec.Code, rec.Body.String())
		}
		return fmt.Sprint(v.Blocks)
	}
	replace := func(chart string) {
		t.Helper()
		if rec := send("PUT", path, chart); rec.Code != 200 {
			t.Fatal(rec.Code, rec.Body.String())
		}
	}
	const original = `[[1000, 1], [1500.5, 2], [1500.5, 0], [-20.25, 3]]`

	// OFFSET −1.5 → −1.25 puts every note a quarter of a second earlier; Oni also plays other notes.
	moved := chart("-1.25", "1110")
	if got, want := preview(moved), fmt.Sprint([]replacementBlock{{"Hard", "single", "shifted", 2}, {"Oni", "single", "changed", 1}}); got != want {
		t.Fatalf("preview %s, want %s", got, want)
	}
	if state("hardplay").inputs != original {
		t.Fatal("the preview moved a recording", state("hardplay"))
	}
	replace(moved)
	const earlier = `[[750, 1], [1250.5, 2], [1250.5, 0], [-270.25, 3]]`
	if got := state("hardplay"); !got.latest || got.inputs != earlier {
		t.Fatalf("the moved block's play: %+v, want the latest with %s", got, earlier)
	}
	if got := state("hardbare"); !got.latest || got.inputs != "" {
		t.Fatalf("the moved block's play without a recording: %+v", got)
	}
	if got := state("hardolder"); got.latest || got.inputs != original {
		t.Fatalf("a play of content replaced before was touched: %+v", got)
	}
	if got := state("oniplay"); got.latest || got.inputs != original {
		t.Fatalf("the changed block's play: %+v, want retired as it was", got)
	}
	if !valid("Hard") || valid("Oni") {
		t.Fatal("段位 songs: the moved block must stay valid and the changed one not", valid("Hard"), valid("Oni"))
	}
	if !reset() {
		t.Fatal("the version that retired Oni's play does not say so")
	}
	var rest string
	if err := s.DB.QueryRow(ctx, `SELECT (replay_data - 'inputs')::text FROM scores WHERE id='hardplay'`).Scan(&rest); err != nil || rest != `{"version": 1, "audio_offset_ms": 7, "visual_offset_ms": -3}` {
		t.Fatal("the rest of the recording changed", rest, err)
	}
	var offset int64
	var stored float64
	if err := s.DB.QueryRow(ctx, `SELECT d.offset_us,c.offset_seconds FROM chart_difficulties d JOIN charts c ON c.id=d.chart_id WHERE d.id=$1`, hard).Scan(&offset, &stored); err != nil || offset != -1250000 || stored != -1.25 {
		t.Fatal("the new OFFSET was not stored", offset, stored, err)
	}
	// The recording is still one the API gives and the game reads.
	var answer struct {
		Score  Score
		Replay json.RawMessage
	}
	if code := w.c.do("", "GET", "/api/scores/hardplay/replay", "", &answer); code != 200 || !answer.Score.IsLatest ||
		string(normalizeScoreReplay(answer.Replay)) == "" {
		t.Fatal("the moved recording is not served as a valid one", code, string(answer.Replay))
	}

	// OFFSET alone, by half a millisecond the other way: nothing is retired, and it is no reset.
	back := chart("-1.2505", "1110")
	if got, want := preview(back), fmt.Sprint([]replacementBlock{{"Hard", "single", "shifted", 2}, {"Oni", "single", "shifted", 0}}); got != want {
		t.Fatalf("preview %s, want %s", got, want)
	}
	replace(back)
	if got, want := state("hardplay"), `[[750.5, 1], [1251, 2], [1251, 0], [-269.75, 3]]`; !got.latest || got.inputs != want {
		t.Fatalf("the play after the second move: %+v, want %s", got, want)
	}
	if got := state("oniplay"); got.latest || got.inputs != original {
		t.Fatalf("a retired play was touched by a later move: %+v", got)
	}
	if reset() {
		t.Fatal("a change of OFFSET alone is recorded as a reset of scores")
	}
	// The same file again changes nothing.
	if got, want := preview(back), fmt.Sprint([]replacementBlock{{"Hard", "single", "same", 2}, {"Oni", "single", "same", 0}}); got != want {
		t.Fatalf("preview %s, want %s", got, want)
	}

	// A writer that knows nothing of the two columns (the release before them, a statement by
	// hand) changes the content hash alone: that is other content, and the row forgets what it
	// said of the old one rather than take the new for the old one moved.
	play("onilater", oni, true, recording)
	var oniHash string
	if err := s.DB.QueryRow(ctx, `SELECT content_hash FROM chart_difficulties WHERE id=$1`, oni).Scan(&oniHash); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(ctx, `UPDATE chart_difficulties SET content_hash='v2:'||repeat('9',64) WHERE id=$1`, oni); err != nil {
		t.Fatal(err)
	}
	var forgotten bool
	if err := s.DB.QueryRow(ctx, `SELECT hash_without_offset IS NULL AND offset_us IS NULL FROM chart_difficulties WHERE id=$1`, oni).Scan(&forgotten); err != nil || !forgotten {
		t.Fatal("the row kept the replaced content's hash without OFFSET", forgotten, err)
	}
	if got := state("onilater"); got.latest || got.inputs != original || valid("Oni") {
		t.Fatalf("a content hash changed alone did not retire: %+v", got)
	}
	if !state("hardplay").latest {
		t.Fatal("the other block's play was retired with it")
	}
	if _, err := s.DB.Exec(ctx, `UPDATE chart_difficulties SET content_hash=$2 WHERE id=$1`, oni, oniHash); err != nil {
		t.Fatal(err)
	}

	// A chart stored before the columns has neither: the backfill reads them from its file,
	// without a word to its scores or its update_at; until then a new OFFSET retires.
	if _, err := s.DB.Exec(ctx, `UPDATE chart_difficulties SET hash_without_offset=NULL,offset_us=NULL WHERE chart_id=$1`, w.song); err != nil {
		t.Fatal(err)
	}
	if got, want := preview(moved), fmt.Sprint([]replacementBlock{{"Hard", "single", "changed", 2}, {"Oni", "single", "changed", 0}}); got != want {
		t.Fatalf("preview of a chart not read yet %s, want %s", got, want)
	}
	updated := func() (at string) {
		t.Helper()
		if err := s.DB.QueryRow(ctx, `SELECT update_at::text FROM charts WHERE id=$1`, w.song).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return
	}
	before := updated()
	var prefix string
	if err := s.DB.QueryRow(ctx, `SELECT split_part(content_hash,':',1)||':' FROM chart_difficulties WHERE id=$1`, hard).Scan(&prefix); err != nil {
		t.Fatal(err)
	}
	if err := s.backfillContentHashes(ctx, prefix, constants.Version); err != nil {
		t.Fatal(err)
	}
	var filled int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM chart_difficulties WHERE chart_id=$1 AND hash_without_offset IS NOT NULL AND offset_us=-1250500`, w.song).Scan(&filled); err != nil || filled != 2 {
		t.Fatal("the backfill did not fill both blocks", filled, err)
	}
	if after := updated(); after != before || !state("hardplay").latest {
		t.Fatal("the backfill touched the chart or its scores", before, after, state("hardplay"))
	}
	if got, want := preview(moved), fmt.Sprint([]replacementBlock{{"Hard", "single", "shifted", 2}, {"Oni", "single", "shifted", 0}}); got != want {
		t.Fatalf("preview after the backfill %s, want %s", got, want)
	}
}

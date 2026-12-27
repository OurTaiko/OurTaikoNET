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
	"os/exec"
	"path/filepath"
	"testing"

	"ourtaiko.dev/net/internal/kit/tja"
	"ourtaiko.dev/net/internal/web"
)

func TestReplacedFilesStayForRecordings(t *testing.T) {
	if !tja.Available() {
		t.Skip("tjaparser not found: set TJAPARSER_BIN or put it on PATH")
	}
	bothSources(t, testReplacedFilesStayForRecordings)
}

// A recording keeps the files it was made on, whatever becomes of the chart, and is given
// with them as it was made. The files go when the last recording made on them does.
func testReplacedFilesStayForRecordings(t *testing.T, w interactionWorld) {
	s, ctx := w.s, context.Background()
	chart := func(offset, oni string) []byte {
		return []byte("TITLE:Song\nBPM:120\nOFFSET:" + offset + "\nWAVE:a.ogg\nCOURSE:Hard\nLEVEL:5\n#START\n1000,\n#END\nCOURSE:Oni\nLEVEL:8\n#START\n" + oni + ",\n#END\n")
	}
	sound := func(frequency int) []byte {
		t.Helper()
		path := filepath.Join(t.TempDir(), "a.ogg")
		if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=%d:duration=5", frequency), "-c:a", "libvorbis", path).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	// replace sends new files and says which the chart then has.
	replace := func(source, audio []byte) (tjaHash, audioHash string) {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		part, _ := form.CreateFormFile("tja", "new.tja")
		part.Write(source)
		if audio != nil {
			part, _ = form.CreateFormFile("audio", "a.ogg")
			part.Write(audio)
		}
		form.WriteField("confirmReset", "true")
		form.Close()
		r := httptest.NewRequest("PUT", w.chart(w.song)+"/files", &body)
		r.Header.Set("Content-Type", form.FormDataContentType())
		r.Header.Set("Origin", "http://localhost")
		r.Header.Set("X-CSRF-Token", "csrf")
		r.Header.Set("Idempotency-Key", web.NewID())
		r.RemoteAddr = fmt.Sprintf("10.9.%d.1:1234", w.c.n.Add(1)&255)
		r.AddCookie(&http.Cookie{Name: w.c.cookie, Value: w.c.tokens["owner"]})
		rec := httptest.NewRecorder()
		w.c.handler.ServeHTTP(rec, r)
		if rec.Code != 200 {
			t.Fatal(rec.Code, rec.Body.String())
		}
		if err := s.DB.QueryRow(ctx, `SELECT tf.sha256,af.sha256 FROM charts c JOIN chart_resources tf ON tf.id=c.tja_file JOIN chart_resources af ON af.id=c.audio_file WHERE c.id=$1`,
			w.song).Scan(&tjaHash, &audioHash); err != nil {
			t.Fatal(err)
		}
		return
	}
	play := func(id, course string, latest bool, replay any) {
		t.Helper()
		if _, err := s.DB.Exec(ctx, `INSERT INTO scores(id,user_id,difficulty_id,good,ok,bad,score,drumroll,max_combo,payload_digest,is_latest,replay_data)
 SELECT $1,$2,id,1,0,0,1000,0,1,repeat('a',64),$5,$6::jsonb FROM chart_difficulties WHERE chart_id=$3 AND course=$4`, id, testUsers["alice"].ID, w.song, course, latest, replay); err != nil {
			t.Fatal(err)
		}
	}
	type files struct {
		TJA, Audio struct{ Path, SHA256 string }
	}
	// given is a play as the API gives it with its recording, which must be as it was made and
	// whose files must be there to fetch.
	given := func(id string) (latest, playable bool, tjaHash, audioHash string) {
		t.Helper()
		var v struct {
			Score  Score
			Replay struct{ Inputs json.RawMessage }
			Files  *files
		}
		if code := w.c.do("", "GET", "/api/scores/"+id+"/replay", "", &v); code != 200 {
			t.Fatal(id, code)
		}
		if string(v.Replay.Inputs) != "[[1000,1]]" {
			t.Fatalf("%s: the recording changed: %s", id, v.Replay.Inputs)
		}
		if v.Files == nil {
			return v.Score.IsLatest, v.Score.ReplayPlayable, "", ""
		}
		for hash, path := range map[string]string{v.Files.TJA.SHA256: v.Files.TJA.Path, v.Files.Audio.SHA256: v.Files.Audio.Path} {
			key := filepath.Base(path)
			if s.filePath(key) != path {
				t.Fatalf("%s is not a path of the source's files", path)
			}
			data, err := os.ReadFile(filepath.Join(s.Config.Storage, key))
			if err != nil || web.Hash(string(data)) != hash {
				t.Fatalf("%s: the file %s is not there: %v", id, path, err)
			}
		}
		return v.Score.IsLatest, v.Score.ReplayPlayable, v.Files.TJA.SHA256, v.Files.Audio.SHA256
	}
	expect := func(id string, latest, playable bool, tjaHash, audioHash string) {
		t.Helper()
		if l, p, tf, af := given(id); l != latest || p != playable || tf != tjaHash || af != audioHash {
			t.Fatalf("%s: latest %v, playable %v, on %s and %s; want %v, %v, %s and %s", id, l, p, tf, af, latest, playable, tjaHash, audioHash)
		}
	}
	stored := func(name string) bool {
		_, err := os.Stat(filepath.Join(s.Config.Storage, name))
		return err == nil
	}

	const recording = `{"version":1,"audio_offset_ms":0,"visual_offset_ms":0,"inputs":[[1000,1]]}`
	sound1, sound2 := sound(440), sound(660)
	tja1, audio1 := replace(chart("-1", "1100"), sound1)
	play("hard", "Hard", true, recording)
	play("oni", "Oni", true, recording)
	play("onibare", "Oni", true, nil)
	play("older", "Oni", false, recording) // retired before files were kept
	expect("hard", true, true, tja1, audio1)
	expect("oni", true, true, tja1, audio1)
	expect("older", false, false, "", "")

	// Oni plays other notes and Hard stays as it is. The two of a play by two, one on each, are
	// still shown over the same files, as they were played.
	tja2, _ := replace(chart("-1", "1110"), nil)
	s.cleanupReplacedFiles()
	expect("hard", true, true, tja1, audio1)
	expect("oni", false, true, tja1, audio1)
	expect("older", false, false, "", "")
	play("later", "Oni", true, recording)

	// OFFSET alone is a change like any other: every block's plays are retired as they were made.
	tja3, _ := replace(chart("-1.5", "1110"), nil)
	s.cleanupReplacedFiles()
	expect("hard", false, true, tja1, audio1)
	expect("oni", false, true, tja1, audio1)
	expect("later", false, true, tja2, audio1)
	play("moved", "Hard", true, recording)

	// So is new audio.
	tja4, audio2 := replace(chart("-1.5", "1110"), sound2)
	s.cleanupReplacedFiles()
	if audio2 == audio1 || tja4 == tja3 {
		t.Fatal("the audio was not replaced")
	}
	expect("later", false, true, tja2, audio1)
	expect("moved", false, true, tja3, audio1)

	// The lists say it too.
	var list struct{ Items []UserScore }
	if code := w.c.do("", "GET", "/api/users/"+testUsers["alice"].ID+"/scores?view=all", "", &list); code != 200 {
		t.Fatal(code)
	}
	playable := map[string]bool{}
	for _, item := range list.Items {
		playable[item.ID] = item.ReplayPlayable
	}
	if want := map[string]bool{"hard": true, "oni": true, "later": true, "moved": true, "onibare": false, "older": false}; fmt.Sprint(playable) != fmt.Sprint(want) {
		t.Fatalf("playable in the list: %v, want %v", playable, want)
	}

	// The files go with the last recording that needs them.
	remove := func(id string) {
		t.Helper()
		if _, err := s.DB.Exec(ctx, `DELETE FROM scores WHERE id=$1`, id); err != nil {
			t.Fatal(err)
		}
		s.cleanupReplacedFiles()
	}
	remove("later")
	if stored(tja2+".tja") || !stored(tja1+".tja") || !stored(audio1+".ogg") {
		t.Fatal("after the later play went:", stored(tja1+".tja"), stored(tja2+".tja"), stored(audio1+".ogg"))
	}
	remove("moved")
	remove("oni")
	expect("hard", false, true, tja1, audio1)
	remove("hard")
	if stored(tja1+".tja") || stored(audio1+".ogg") || stored(tja3+".tja") || !stored(tja4+".tja") || !stored(audio2+".ogg") {
		t.Fatal("the replaced files must go and the chart's stay")
	}
}

// The database keeps the rule: a play that comes in with a recording names its chart's files, both
// or none, and only for a recording.
func TestRecordingNamesItsFiles(t *testing.T) {
	bothSources(t, func(t *testing.T, w interactionWorld) {
		ctx := context.Background()
		block := w.slot(t, w.song, "Oni")
		var file int64
		if err := w.s.DB.QueryRow(ctx, `INSERT INTO chart_resources(storage_key,original_filename,sha256,byte_size,extension) VALUES(repeat('c',64)||'.tja','a.tja',repeat('c',64),1,'tja') RETURNING id`).Scan(&file); err != nil {
			t.Fatal(err)
		}
		if _, err := w.s.DB.Exec(ctx, `UPDATE charts SET tja_file=$2,audio_file=$2,duration=10 WHERE id=$1`, w.song, file); err != nil {
			t.Fatal(err)
		}
		play := func(latest bool, replay json.RawMessage) (id string, named bool) {
			t.Helper()
			id = web.NewID()
			if err := w.s.DB.QueryRow(ctx, `INSERT INTO scores(id,user_id,difficulty_id,good,ok,bad,score,drumroll,max_combo,payload_digest,is_latest,replay_data)
 VALUES($1,$2,$3,1,0,0,1000,0,1,repeat('a',64),$4,$5) RETURNING replay_tja_file IS NOT NULL AND replay_audio_file IS NOT NULL`, id, testUsers["alice"].ID, block, latest, replay).Scan(&named); err != nil {
				t.Fatal(err)
			}
			return
		}
		recorded, named := play(true, json.RawMessage(`{}`))
		if !named {
			t.Fatal("a play with a recording names no files")
		}
		bare, named := play(true, nil)
		if named {
			t.Fatal("a play without a recording names files")
		}
		if _, named = play(false, json.RawMessage(`{}`)); named {
			t.Fatal("a play of other files names the chart's")
		}
		if _, err := w.s.DB.Exec(ctx, `UPDATE scores SET replay_audio_file=NULL WHERE id=$1`, recorded); err == nil {
			t.Fatal("a play may name a TJA alone")
		}
		if _, err := w.s.DB.Exec(ctx, `UPDATE scores SET replay_tja_file=$2,replay_audio_file=$2 WHERE id=$1`, bare, file); err == nil {
			t.Fatal("a play may name files without a recording")
		}
	})
}

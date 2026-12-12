package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"ourtaiko.dev/net/internal/apidoc"

	"ourtaiko.dev/net/internal/web"
)

const testReplayV2 = `{"version":2,"audio_offset_ms":-20,"visual_offset_ms":10,"inputs":[[-15.5,0],[1234.5,1]],"options":{"speed":25,"inverse":true,"display":false,"random":2,"flipped":[0,3,7]}}`
const testReplay = `{"version":1,"audio_offset_ms":-20,"visual_offset_ms":10,"inputs":[[-15.5,0],[1234.5,1],[1234.5,2],[1200,3]]}`

func TestNormalizeScoreReplay(t *testing.T) {
	for _, raw := range []string{testReplay, strings.Replace(testReplay, `[-15.5,0],[1234.5,1],[1234.5,2],[1200,3]`, "", 1)} {
		if normalized := normalizeScoreReplay(json.RawMessage(raw)); string(normalized) != raw {
			t.Fatalf("lost event order, simultaneous inputs, offsets or empty recording: %s", normalized)
		}
	}
	// Version 2 adds the play options; key order and spacing are canonicalized.
	if normalized := normalizeScoreReplay(json.RawMessage(testReplayV2)); string(normalized) != testReplayV2 {
		t.Fatalf("lost the play options: %s", normalized)
	}
	spaced := strings.Replace(strings.Replace(testReplayV2, `"flipped":[0,3,7]`, `"flipped": [0, 3, 7]`, 1), `"speed":25,"inverse":true`, `"inverse":true,"speed":25`, 1)
	if normalized := normalizeScoreReplay(json.RawMessage(spaced)); string(normalized) != testReplayV2 {
		t.Fatalf("options were not canonicalized: %s", normalized)
	}
	for name, raw := range map[string]string{
		"options on version 1": strings.Replace(testReplayV2, `"version":2`, `"version":1`, 1),
		"version 3":            strings.Replace(testReplayV2, `"version":2`, `"version":3`, 1),
		"speed range":          strings.Replace(testReplayV2, `"speed":25`, `"speed":41`, 1),
		"missing inverse":      strings.Replace(testReplayV2, `"inverse":true,`, "", 1),
		"random range":         strings.Replace(testReplayV2, `"random":2`, `"random":3`, 1),
		"null flipped":         strings.Replace(testReplayV2, `"flipped":[0,3,7]`, `"flipped":null`, 1),
		"unordered flipped":    strings.Replace(testReplayV2, `"flipped":[0,3,7]`, `"flipped":[3,3]`, 1),
		"negative flipped":     strings.Replace(testReplayV2, `"flipped":[0,3,7]`, `"flipped":[-1]`, 1),
		"unknown option":       strings.Replace(testReplayV2, `"random":2`, `"random":2,"neiro":1`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if normalizeScoreReplay(json.RawMessage(raw)) != nil {
				t.Fatal("invalid recording must normalize to SQL NULL")
			}
		})
	}
	for name, raw := range map[string]string{
		"absent": "", "null": "null", "array": "[]", "string": `"invalid recording"`,
		"malformed": "{", "missing version": `{"inputs":[]}`,
		"future version":    strings.Replace(testReplay, `"version":1`, `"version":2`, 1),
		"missing audio":     strings.Replace(testReplay, `"audio_offset_ms":-20,`, "", 1),
		"null visual":       strings.Replace(testReplay, `"visual_offset_ms":10`, `"visual_offset_ms":null`, 1),
		"fractional offset": strings.Replace(testReplay, `"visual_offset_ms":10`, `"visual_offset_ms":1.5`, 1),
		"overflow offset":   strings.Replace(testReplay, `"visual_offset_ms":10`, `"visual_offset_ms":2147483648`, 1),
		"missing inputs":    `{"version":1,"audio_offset_ms":0,"visual_offset_ms":0}`,
		"null inputs":       `{"version":1,"audio_offset_ms":0,"visual_offset_ms":0,"inputs":null}`,
		"object inputs":     `{"version":1,"audio_offset_ms":0,"visual_offset_ms":0,"inputs":{"100":1}}`,
		"null event":        strings.Replace(testReplay, `[-15.5,0]`, `null`, 1),
		"short event":       strings.Replace(testReplay, `[-15.5,0]`, `[1]`, 1),
		"long event":        strings.Replace(testReplay, `[-15.5,0]`, `[1,2,3]`, 1),
		"null time":         strings.Replace(testReplay, `[-15.5,0]`, `[null,0]`, 1),
		"string time":       strings.Replace(testReplay, `[-15.5,0]`, `["10",0]`, 1),
		"time overflow":     strings.Replace(testReplay, `[-15.5,0]`, `[1e999,0]`, 1),
		"time range":        strings.Replace(testReplay, `[-15.5,0]`, `[86400001,0]`, 1),
		"null key":          strings.Replace(testReplay, `[-15.5,0]`, `[1,null]`, 1),
		"fractional key":    strings.Replace(testReplay, `[-15.5,0]`, `[1,1.5]`, 1),
		"negative key":      strings.Replace(testReplay, `[-15.5,0]`, `[1,-1]`, 1),
		"key range":         strings.Replace(testReplay, `[-15.5,0]`, `[1,4]`, 1),
		"unknown field":     strings.TrimSuffix(testReplay, "}") + `,"unsupported":true}`,
		"too large":         `"` + strings.Repeat("x", maxReplayBytes) + `"`,
		"too many events":   `{"version":1,"audio_offset_ms":0,"visual_offset_ms":0,"inputs":[` + strings.Repeat(`[0,1],`, maxReplayInputs) + `[0,1]]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if normalizeScoreReplay(json.RawMessage(raw)) != nil {
				t.Fatal("invalid recording must normalize to SQL NULL")
			}
		})
	}
}

func TestScoreReplayCompatibility(t *testing.T) {
	pool := testDB(t, Fanmade)
	ctx := context.Background()
	const user = "89b6ef3a5cb57b6e04f74711d15a8a5f"
	const song = "11111111111111111111111111111111"
	const token = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	const origin = "http://localhost:5173"
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `INSERT INTO test_sso_users(id,username,password_hash) VALUES($1,'replaytest','unused');`, user)
	if err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO charts(id,owner_ids,title,bpm,duration,tja_file,audio_file) VALUES('11111111111111111111111111111111',ARRAY['89b6ef3a5cb57b6e04f74711d15a8a5f'],'Recording fixture',120,10,test_file('tja','test.tja',repeat('a',64),1),test_file('ogg','test.ogg',repeat('b',64),1));
 INSERT INTO chart_difficulties(chart_id,course,side,level,maker,good_points,ok_points,long_hit_points,kiwami_threshold,scoring_version) SELECT chart_id,course,'single',level,maker,1000,500,100,1000000,1 FROM (VALUES ('11111111111111111111111111111111','Oni',5,'')) v(chart_id,course,level,maker);`)
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var slot int64
	if err = pool.QueryRow(ctx, `SELECT test_slot($1,'Oni')`, song).Scan(&slot); err != nil {
		t.Fatal(err)
	}
	// What a released game sends. Its score is not the site's: the site's is 10 良 at 1000 (the
	// block's scoring), and the request digests without the game's.
	base := fmt.Sprintf(`{"difficultyId":%d,"good":10,"ok":0,"bad":0,"score":12345,"drumroll":0,"max_combo":10}`, slot)
	digested := strings.Replace(base, `,"score":12345`, "", 1)
	app := testServer(t, pool, Config{Origin: origin})
	_, err = pool.Exec(ctx, `INSERT INTO test_sessions(token_hash,user_id,csrf_token,expires_at) VALUES($1,$2,'',now()+interval '1 day')`, web.Hash("game:"+token), user)
	if err != nil {
		t.Fatal(err)
	}
	cookie := seedWebSession(t, app, user)
	server := httptest.NewServer(apidoc.Source(t, app.Handler()))
	defer server.Close()
	call := func(path, body, key string, want int) Score {
		t.Helper()
		req, err := http.NewRequest("POST", server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		if strings.Contains(path, "/game/") {
			req.Header.Set("Authorization", "Bearer "+token)
		} else {
			req.Header.Set("Origin", origin)
			req.Header.Set("X-CSRF-Token", "csrf")
			req.AddCookie(&http.Cookie{Name: "ourtaiko_session", Value: cookie})
		}
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, _ := io.ReadAll(response.Body)
		if response.StatusCode != want {
			t.Fatalf("want %d got %d: %s", want, response.StatusCode, data)
		}
		var score Score
		// The receipt has the site's score, not the game's.
		if want < 300 && (json.Unmarshal(data, &score) != nil || score.ID == "" || score.Score != 10000) {
			t.Fatal("bad score receipt")
		}
		if strings.Contains(string(data), "replay_data") {
			t.Fatal("recording must not inflate score receipts")
		}
		return score
	}
	attach := func(raw string) string { return strings.TrimSuffix(base, "}") + `,"replay_data":` + raw + "}" }
	for index, path := range []string{"/api/game/scores", "/api/scores"} {
		key := fmt.Sprintf("recording-legacy-%04d", index)
		legacy := call(path, base, key, 201)
		var digest string
		var isNull bool
		if err := pool.QueryRow(ctx, `SELECT replay_data IS NULL,payload_digest FROM scores WHERE id=$1`, legacy.ID).Scan(&isNull, &digest); err != nil || !isNull || digest != web.Hash(digested) {
			t.Fatalf("legacy payload/digest changed: null=%v err=%v", isNull, err)
		}
		// A retry after upgrading the server must match an old request exactly.
		if retry := call(path, base, key, 200); retry.ID != legacy.ID || retry.ClearStatus != 0 {
			t.Fatal("duplicated legacy score")
		}
		if retry := call(path, strings.TrimSuffix(base, "}")+`,"ClearStatus":0}`, key, 200); retry.ID != legacy.ID || retry.ClearStatus != 0 {
			t.Fatal("explicit zero broke legacy idempotency")
		}
		for _, raw := range []string{"null", `"broken"`, `{}`, strings.Replace(testReplay, `[-15.5,0]`, `[1,9]`, 1)} {
			if retry := call(path, attach(raw), key, 200); retry.ID != legacy.ID {
				t.Fatal("invalid replay broke legacy idempotency")
			}
			bad := call(path, attach(raw), "", 201)
			if err := pool.QueryRow(ctx, `SELECT replay_data IS NULL FROM scores WHERE id=$1`, bad.ID).Scan(&isNull); err != nil || !isNull {
				t.Fatal("invalid replay was not SQL NULL", err)
			}
		}
		validKey := fmt.Sprintf("recording-valid-%04d", index)
		valid := call(path, attach(testReplay), validKey, 201)
		var equal bool
		if err := pool.QueryRow(ctx, `SELECT replay_data=$2::jsonb FROM scores WHERE id=$1`, valid.ID, testReplay).Scan(&equal); err != nil || !equal {
			t.Fatal("recording lost events or delay settings", err)
		}
		if retry := call(path, attach(strings.Replace(testReplay, "1234.5", "1234.500", -1)), validKey, 200); retry.ID != valid.ID {
			t.Fatal("canonical retry duplicated score")
		}
		call(path, attach(strings.Replace(testReplay, `"audio_offset_ms":-20`, `"audio_offset_ms":-21`, 1)), validKey, 409)
		call(path, attach(strings.Replace(testReplay, `[1234.5,2]`, `[1234.5,3]`, 1)), validKey, 409)
	}
	// The recording is read back with its play, by anyone; a play without one has none.
	get := func(path string, want int) map[string]json.RawMessage {
		t.Helper()
		response, err := server.Client().Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, _ := io.ReadAll(response.Body)
		if response.StatusCode != want {
			t.Fatalf("%s: want %d got %d: %s", path, want, response.StatusCode, data)
		}
		var body map[string]json.RawMessage
		json.Unmarshal(data, &body)
		return body
	}
	withOptions := call("/api/game/scores", attach(testReplayV2), "recording-v2-0001", 201)
	if !withOptions.HasReplay {
		t.Fatal("the receipt must say the recording was kept")
	}
	read := get("/api/scores/"+withOptions.ID+"/replay", 200)
	var readScore Score
	if !sameJSON(read["replay"], []byte(testReplayV2)) || json.Unmarshal(read["score"], &readScore) != nil || readScore.ID != withOptions.ID || !readScore.HasReplay || readScore.Course != "Oni" || len(read["nickname"]) == 0 {
		t.Fatalf("recording read back wrong: %s", read)
	}
	without := call("/api/game/scores", base, "recording-none-0001", 201)
	if without.HasReplay {
		t.Fatal("a score without a recording must say so")
	}
	get("/api/scores/"+without.ID+"/replay", 404)
	get("/api/scores/ffffffffffffffffffffffffffffffff/replay", 404)
	var board struct {
		Items []struct {
			ID        string `json:"id"`
			HasReplay bool   `json:"hasReplay"`
		} `json:"items"`
	}
	if json.Unmarshal(mustJSON(t, get("/api/charts/"+song+"/leaderboard", 200)), &board) != nil || len(board.Items) != 1 {
		t.Fatalf("leaderboard: %+v", board)
	}
	var plays struct {
		Items []struct {
			ID        string `json:"id"`
			HasReplay bool   `json:"hasReplay"`
		} `json:"items"`
	}
	if json.Unmarshal(mustJSON(t, get("/api/users/"+user+"/scores?view=all", 200)), &plays) != nil || len(plays.Items) == 0 {
		t.Fatalf("user scores: %+v", plays)
	}
	kept := map[string]bool{}
	for _, play := range plays.Items {
		kept[play.ID] = play.HasReplay
	}
	if !kept[withOptions.ID] || kept[without.ID] {
		t.Fatalf("the score list must mark the plays with a recording: %v", kept)
	}
	// The public replay list: every kept recording on the chart's current files, newest first,
	// with the song's title and the player's nickname.
	type listing struct {
		Items []struct {
			ID        string `json:"id"`
			SongID    string `json:"songId"`
			Course    string `json:"course"`
			Title     string `json:"title"`
			Level     int    `json:"level"`
			Nickname  string `json:"nickname"`
			HasReplay bool   `json:"hasReplay"`
			IsLatest  bool   `json:"isLatest"`
		} `json:"items"`
		Total    int    `json:"total"`
		Page     int    `json:"page"`
		PageSize int    `json:"pageSize"`
		Sort     string `json:"sort"`
	}
	list := func(path string) listing {
		t.Helper()
		var v listing
		if err := json.Unmarshal(mustJSON(t, get(path, 200)), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	replays := list("/api/replays")
	listed := map[string]bool{}
	for _, item := range replays.Items {
		listed[item.ID] = true
		if !item.HasReplay || !item.IsLatest || item.SongID != song || item.Title != "Recording fixture" || item.Course != "Oni" || item.Level != 5 || item.Nickname == "" {
			t.Fatalf("replay listing: %+v", item)
		}
	}
	if !listed[withOptions.ID] || listed[without.ID] || replays.Total != len(replays.Items) || replays.Sort != "recent" || replays.PageSize != 20 || replays.Items[0].ID != withOptions.ID {
		t.Fatalf("replay list: %+v", replays)
	}
	if v := list("/api/replays?course=Easy"); len(v.Items) != 0 || v.Total != 0 {
		t.Fatalf("course filter: %+v", v)
	}
	if v := list("/api/replays?sort=score&page=99"); len(v.Items) != 0 || v.Total != replays.Total || v.Page != 99 {
		t.Fatalf("past the last page: %+v", v)
	}
	// categoryId narrows to the songs of one category (Game here).
	if _, err := pool.Exec(ctx, `UPDATE charts SET category_flags=$2 WHERE id=$1`, song, 1); err != nil {
		t.Fatal(err)
	}
	if v := list("/api/replays?categoryId=game"); v.Total != replays.Total || len(v.Items) == 0 || v.Items[0].ID != withOptions.ID {
		t.Fatalf("category filter: %+v", v)
	}
	if v := list("/api/replays?categoryId=pop&course=Oni"); v.Total != 0 || len(v.Items) != 0 {
		t.Fatalf("another category: %+v", v)
	}
	for _, bad := range []string{"?sort=level", "?page=0", "?course=oni", "?categoryId=nope"} {
		get("/api/replays"+bad, 400)
	}
	// A play of replaced files is not listed: it no longer matches the chart.
	if _, err := pool.Exec(ctx, `UPDATE scores SET is_latest=false WHERE id=$1`, withOptions.ID); err != nil {
		t.Fatal(err)
	}
	for _, item := range list("/api/replays").Items {
		if item.ID == withOptions.ID {
			t.Fatal("a play of replaced files must not be listed")
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE scores SET is_latest=true WHERE id=$1`, withOptions.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE charts SET status='hidden' WHERE id=$1`, song); err != nil {
		t.Fatal(err)
	}
	get("/api/scores/"+withOptions.ID+"/replay", 404)
	if v := list("/api/replays"); v.Total != 0 {
		t.Fatalf("a hidden chart's plays must not be listed: %+v", v)
	}
	if _, err := pool.Exec(ctx, `UPDATE charts SET status='published' WHERE id=$1`, song); err != nil {
		t.Fatal(err)
	}
	// Requests larger than the old 8 KB cap are valid. Bound attachment size
	// independently so an oversized recording still saves the basic score.
	large := `{"version":1,"audio_offset_ms":0,"visual_offset_ms":0,"inputs":[` + strings.Repeat(`[1234.5,1],`, 5000) + `[1234.5,2]]}`
	score := call("/api/game/scores", attach(large), "", 201)
	var length int
	if err := pool.QueryRow(ctx, `SELECT jsonb_array_length(replay_data->'inputs') FROM scores WHERE id=$1`, score.ID).Scan(&length); err != nil || length != 5001 {
		t.Fatal("large recording was lost", err)
	}
	oversized := call("/api/game/scores", attach(`"`+strings.Repeat("x", maxReplayBytes)+`"`), "", 201)
	var isNull bool
	if err := pool.QueryRow(ctx, `SELECT replay_data IS NULL FROM scores WHERE id=$1`, oversized.ID).Scan(&isNull); err != nil || !isNull {
		t.Fatal("oversized attachment must become NULL", err)
	}
	call("/api/game/scores", attach(`"`+strings.Repeat("x", maxScoreRequestBytes)+`"`), "", 413)
	call("/api/game/scores", strings.TrimSuffix(base, "}")+`,"replay_data":{`, "", 400)
	for _, path := range []string{"/api/game/catalog", "/api/game/scores"} {
		req, _ := http.NewRequest("GET", server.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != 200 || strings.Contains(string(data), "replay_data") || path == "/api/game/catalog" && !strings.Contains(string(data), `"scoreReplayVersion":1`) {
			t.Fatal("capability/score compatibility failed", path)
		}
	}
}

func mustJSON(t *testing.T, body map[string]json.RawMessage) []byte {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// jsonb does not keep key order.
func sameJSON(a, b []byte) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}

const testReplayV1 = `{"version":1,"audio_offset_ms":-20,"visual_offset_ms":10,"inputs":[[-15.5,0],[1234.5,1]]}`
const officialTestReplayV2 = `{"version":2,"audio_offset_ms":-20,"visual_offset_ms":10,"inputs":[[-15.5,0],[1234.5,1]],"options":{"speed":25,"inverse":true,"display":false,"random":2,"flipped":[0,3,7]}}`

// A recording of version 2 carries the play options; version 1 has none.
func TestNormalizeScoreReplayOptions(t *testing.T) {
	for _, raw := range []string{testReplayV1, officialTestReplayV2} {
		if normalized := normalizeScoreReplay(json.RawMessage(raw)); string(normalized) != raw {
			t.Fatalf("recording changed: %s", normalized)
		}
	}
	for name, raw := range map[string]string{
		"version 2 without options": strings.Replace(testReplayV1, `"version":1`, `"version":2`, 1),
		"options on version 1":      strings.Replace(officialTestReplayV2, `"version":2`, `"version":1`, 1),
		"version 3":                 strings.Replace(officialTestReplayV2, `"version":2`, `"version":3`, 1),
		"speed range":               strings.Replace(officialTestReplayV2, `"speed":25`, `"speed":0`, 1),
		"random range":              strings.Replace(officialTestReplayV2, `"random":2`, `"random":3`, 1),
		"missing display":           strings.Replace(officialTestReplayV2, `"display":false,`, "", 1),
		"unordered flipped":         strings.Replace(officialTestReplayV2, `[0,3,7]`, `[3,0]`, 1),
		"unknown option":            strings.Replace(officialTestReplayV2, `"random":2`, `"random":2,"neiro":1`, 1),
	} {
		if normalizeScoreReplay(json.RawMessage(raw)) != nil {
			t.Fatal(name, "must normalize to SQL NULL")
		}
	}
}

// Scores say whether their recording was kept, and it is read back with the play by anyone.
func TestScoreReplayIsReadBack(t *testing.T) {
	w := interactionWorldOf(t, Official)
	c, s := w.c, w.s
	ctx := context.Background()
	if _, err := s.DB.Exec(ctx, `UPDATE charts SET status='published' WHERE id=$1`, w.song); err != nil {
		t.Fatal(err)
	}
	var oni int64
	if err := s.DB.QueryRow(ctx, `INSERT INTO chart_difficulties(chart_id,course,side,level,good_points,ok_points,long_hit_points,kiwami_threshold,scoring_version)
 VALUES($1,'Oni','single',5,1000,500,100,1000000,1) RETURNING id`, w.song).Scan(&oni); err != nil {
		t.Fatal(err)
	}
	game := New(s.DB, Config{Source: Official, Storage: t.TempDir(), Origin: "http://localhost", DevUserID: testUsers["alice"].ID})
	handler, token := apidoc.Source(t, game.Handler()), game.devGameToken()
	post := func(key string, score int, extra string) Score {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/game/scores", strings.NewReader(fmt.Sprintf(`{"difficultyId":%d,"good":5,"ok":1,"bad":0,"score":%d,"drumroll":2,"max_combo":6%s}`, oni, score, extra)))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Idempotency-Key", key)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		var v Score
		if rec.Code != 201 || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
			t.Fatal(rec.Code, rec.Body.String())
		}
		return v
	}
	kept := post("replay-read-kept-00001", 6000, `,"replay_data":`+officialTestReplayV2)
	plain := post("replay-read-plain-0001", 5000, "")
	if !kept.HasReplay || plain.HasReplay {
		t.Fatal("receipts must say whether the recording was kept", kept.HasReplay, plain.HasReplay)
	}
	var read struct {
		Score    Score           `json:"score"`
		Nickname string          `json:"nickname"`
		Replay   json.RawMessage `json:"replay"`
	}
	var want, got any
	if code := c.do("", "GET", "/api/scores/"+kept.ID+"/replay", "", &read); code != 200 || read.Score.ID != kept.ID || !read.Score.HasReplay || read.Score.Course != "Oni" ||
		json.Unmarshal(read.Replay, &got) != nil || json.Unmarshal([]byte(officialTestReplayV2), &want) != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(code, read.Score, string(read.Replay))
	}
	if code := c.do("", "GET", "/api/scores/"+plain.ID+"/replay", "", nil); code != 404 {
		t.Fatal("a play without a recording has none", code)
	}
	var board struct {
		Items []Score `json:"items"`
	}
	if code := c.do("", "GET", "/api/charts/"+w.song+"/leaderboard", "", &board); code != 200 || len(board.Items) != 1 || board.Items[0].ID != kept.ID || !board.Items[0].HasReplay {
		t.Fatal(code, board)
	}
	var plays struct {
		Items []Score `json:"items"`
	}
	if code := c.do("", "GET", "/api/users/"+testUsers["alice"].ID+"/scores?view=all", "", &plays); code != 200 || len(plays.Items) != 2 {
		t.Fatal(code, plays)
	}
	for _, play := range plays.Items {
		if play.HasReplay != (play.ID == kept.ID) {
			t.Fatal("the score list must mark the plays with a recording", play.ID, play.HasReplay)
		}
	}
	// The public replay list: kept recordings on the chart's current files, with the song's
	// title and the player's nickname.
	type listing struct {
		Items []struct {
			Score
			Title    string `json:"title"`
			Level    int    `json:"level"`
			Nickname string `json:"nickname"`
		} `json:"items"`
		Total    int    `json:"total"`
		Page     int    `json:"page"`
		PageSize int    `json:"pageSize"`
		Sort     string `json:"sort"`
	}
	var list listing
	if code := c.do("", "GET", "/api/replays", "", &list); code != 200 || list.Total != 1 || len(list.Items) != 1 || list.Items[0].ID != kept.ID ||
		list.Items[0].SongID != w.song || list.Items[0].Course != "Oni" || list.Items[0].Level != 5 || list.Items[0].Title == "" || list.Items[0].Nickname == "" || list.Sort != "recent" || list.PageSize != 20 {
		t.Fatal(code, list)
	}
	var empty listing
	if code := c.do("", "GET", "/api/replays?course=Easy", "", &empty); code != 200 || empty.Total != 0 || len(empty.Items) != 0 {
		t.Fatal("course filter", code, empty)
	}
	empty = listing{}
	if code := c.do("", "GET", "/api/replays?sort=score&page=9", "", &empty); code != 200 || empty.Total != 1 || len(empty.Items) != 0 || empty.Page != 9 {
		t.Fatal("past the last page", code, empty)
	}
	// categoryId narrows to the songs of one category (Game here).
	if _, err := s.DB.Exec(ctx, `UPDATE charts SET category_flags=$2 WHERE id=$1`, w.song, 4); err != nil {
		t.Fatal(err)
	}
	var inCategory listing
	if code := c.do("", "GET", "/api/replays?categoryId=game", "", &inCategory); code != 200 || inCategory.Total != 1 || inCategory.Items[0].ID != kept.ID {
		t.Fatal("category filter", code, inCategory)
	}
	empty = listing{}
	if code := c.do("", "GET", "/api/replays?categoryId=pop&course=Oni", "", &empty); code != 200 || empty.Total != 0 {
		t.Fatal("another category", code, empty)
	}
	for _, bad := range []string{"?sort=level", "?page=0", "?course=oni", "?categoryId=nope"} {
		if code := c.do("", "GET", "/api/replays"+bad, "", nil); code != 400 {
			t.Fatal(bad, code)
		}
	}
	if _, err := s.DB.Exec(ctx, `UPDATE scores SET is_latest=false WHERE id=$1`, kept.ID); err != nil {
		t.Fatal(err)
	}
	empty = listing{}
	if code := c.do("", "GET", "/api/replays", "", &empty); code != 200 || empty.Total != 0 {
		t.Fatal("a play of replaced files must not be listed", code, empty)
	}
	if _, err := s.DB.Exec(ctx, `UPDATE scores SET is_latest=true WHERE id=$1`, kept.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(ctx, `UPDATE charts SET status='hidden' WHERE id=$1`, w.song); err != nil {
		t.Fatal(err)
	}
	if code := c.do("", "GET", "/api/scores/"+kept.ID+"/replay", "", nil); code != 404 {
		t.Fatal("an unpublished chart's recordings are not read", code)
	}
	empty = listing{}
	if code := c.do("", "GET", "/api/replays", "", &empty); code != 200 || empty.Total != 0 {
		t.Fatal("a hidden chart's plays must not be listed", code, empty)
	}
}

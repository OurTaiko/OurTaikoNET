package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"ourtaiko.dev/net/internal/apidoc"

	"ourtaiko.dev/net/internal/web"
)

func TestSubmitScore(t *testing.T) {
	pool := testDB(t, Fanmade)
	ctx := context.Background()
	const song = "11111111111111111111111111111111"
	const origin = "http://127.0.0.1:5173"
	const csrf = "test-csrf"
	const cookie = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const cookie2 = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	_, err := pool.Exec(ctx, `INSERT INTO test_sso_users(id,username,password_hash) VALUES('89b6ef3a5cb57b6e04f74711d15a8a5f','tester','unused'),('d1ee9badde8bb6f733b2315472711632','tester2','unused');`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO test_sessions(token_hash,user_id,csrf_token,expires_at) VALUES($1,'89b6ef3a5cb57b6e04f74711d15a8a5f',$3,now()+interval '1 day'),($2,'d1ee9badde8bb6f733b2315472711632',$3,now()+interval '1 day')`, web.Hash(cookie), web.Hash(cookie2), csrf)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `INSERT INTO charts(id,owner_ids,title,bpm,duration,tja_file,audio_file) VALUES('11111111111111111111111111111111',ARRAY['89b6ef3a5cb57b6e04f74711d15a8a5f'],'Test',120,10,test_file('tja','test.tja',repeat('a',64),1),test_file('ogg','test.ogg',repeat('b',64),1));
 SELECT test_slot('11111111111111111111111111111111','Oni'),test_slot('11111111111111111111111111111111','Easy'),test_slot('11111111111111111111111111111111','Edit');`)
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var oni, edit int64
	if err = pool.QueryRow(ctx, `SELECT test_slot($1,'Oni'),test_slot($1,'Edit')`, song).Scan(&oni, &edit); err != nil {
		t.Fatal(err)
	}
	slot := fmt.Sprintf(`"difficultyId":%d`, oni)
	handler := apidoc.Source(t, testServer(t, pool, Config{Origin: origin}).Handler())
	nativeToken := strings.Repeat("c", 64)
	if _, err = pool.Exec(ctx, `INSERT INTO test_sessions(token_hash,user_id,csrf_token,expires_at) VALUES($1,'89b6ef3a5cb57b6e04f74711d15a8a5f','',now()+interval '1 day')`, web.Hash("game:"+nativeToken)); err != nil {
		t.Fatal(err)
	}
	native := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+nativeToken)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", "game-integration-score-1")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	gameBody := `{` + slot + `,"good":5,"ok":1,"bad":0,"score":6000,"drumroll":2,"max_combo":6}`
	if w := native("POST", "/api/game/scores", gameBody); w.Code != 201 || !strings.Contains(w.Body.String(), `"max_combo":6`) {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := native("POST", "/api/game/scores", gameBody); w.Code != 200 || !strings.Contains(w.Body.String(), `"max_combo":6`) {
		t.Fatal(w.Code, w.Body.String())
	}
	// Receipts stored before a field was removed hashed it; retries compare the score itself.
	oldBody := strings.Replace(gameBody, slot, `"versionId":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",`+slot, 1)
	if _, err := pool.Exec(ctx, `UPDATE scores SET payload_digest=$1 WHERE idempotency_key='game-integration-score-1'`, web.Hash(oldBody)); err != nil {
		t.Fatal(err)
	}
	if w := native("POST", "/api/game/scores", gameBody); w.Code != 200 || strings.Contains(w.Body.String(), "versionId") {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := native("POST", "/api/game/scores", oldBody); w.Code != 400 {
		t.Fatal("removed field accepted", w.Code, w.Body.String())
	}
	if w := native("GET", "/api/game/catalog", ""); w.Code != 200 || strings.Contains(w.Body.String(), "songIdOnly") || strings.Contains(w.Body.String(), "versionId") {
		t.Fatal(w.Code, w.Body.String())
	}
	// The score list carries the account's scores without the catalog.
	if w := native("GET", "/api/game/scores", ""); w.Code != 200 || strings.Contains(w.Body.String(), "versionId") || strings.Contains(w.Body.String(), `"charts"`) || !strings.Contains(w.Body.String(), `"good":5`) || !strings.Contains(w.Body.String(), `"max_combo":6`) {
		t.Fatal(w.Code, w.Body.String())
	}
	// Existing personal scores must never leak through the catalog,
	// including when a browser session cookie accompanies the request.
	for _, browserCookie := range []string{"", cookie, cookie2} {
		r := httptest.NewRequest("GET", "/api/game/catalog", nil)
		if browserCookie != "" {
			r.AddCookie(&http.Cookie{Name: "ourtaiko_session", Value: browserCookie})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != 200 || strings.Contains(w.Body.String(), `"user"`) || strings.Contains(w.Body.String(), `"scores"`) {
			t.Fatal("guest received personal data", w.Code, w.Body.String())
		}
	}
	if w := native("POST", "/api/game/scores", strings.Replace(gameBody, `"max_combo":6`, `"max_combo":5`, 1)); w.Code != 409 || !strings.Contains(w.Body.String(), "IDEMPOTENCY_CONFLICT") {
		t.Fatal(w.Code, w.Body.String())
	}
	// Leave the existing count assertions isolated from this native submission.
	if _, err = pool.Exec(ctx, `DELETE FROM scores WHERE idempotency_key='game-integration-score-1'`); err != nil {
		t.Fatal(err)
	}

	for _, raw := range []string{"", "null", "0", "1", "2", "3"} {
		body := gameBody
		status := 0
		if raw != "" {
			body = strings.TrimSuffix(body, "}") + `,"ClearStatus":` + raw + `}`
			if raw != "null" {
				if err := json.Unmarshal([]byte(raw), &status); err != nil {
					t.Fatal(err)
				}
			}
		}
		field := fmt.Sprintf(`"ClearStatus":%d`, status)
		w := native("POST", "/api/game/scores", body)
		if w.Code != 201 || !strings.Contains(w.Body.String(), field) {
			t.Fatal("clear status receipt", w.Code, w.Body.String())
		}
		var first Score
		if err := json.Unmarshal(w.Body.Bytes(), &first); err != nil {
			t.Fatal(err)
		}
		var stored int
		if err := pool.QueryRow(ctx, `SELECT clear_status FROM scores WHERE id=$1`, first.ID).Scan(&stored); err != nil || stored != status {
			t.Fatal("clear status not persisted", stored, err)
		}
		if retry := native("POST", "/api/game/scores", body); retry.Code != 200 || !strings.Contains(retry.Body.String(), first.ID) || !strings.Contains(retry.Body.String(), field) {
			t.Fatal("clear status retry failed", retry.Code, retry.Body.String())
		}
		changed := strings.TrimSuffix(gameBody, "}") + fmt.Sprintf(`,"ClearStatus":%d}`, (status+1)%4)
		if conflict := native("POST", "/api/game/scores", changed); conflict.Code != 409 {
			t.Fatal("clear status must participate in idempotency", conflict.Code, conflict.Body.String())
		}
		for _, path := range []string{"/api/game/scores", "/api/charts/" + song + "/leaderboard"} {
			if w := native("GET", path, ""); w.Code != 200 || !strings.Contains(w.Body.String(), first.ID) || !strings.Contains(w.Body.String(), field) {
				t.Fatal("clear status missing from query", path, w.Code, w.Body.String())
			}
		}
		if _, err := pool.Exec(ctx, `DELETE FROM scores WHERE id=$1`, first.ID); err != nil {
			t.Fatal(err)
		}
	}

	body := `{` + slot + `,"good":300,"ok":10,"bad":2,"score":900000,"drumroll":50,"max_combo":250,"ClearStatus":1}`
	var requestCount atomic.Uint32
	call := func(body, key, token string, headers map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/scores", strings.NewReader(body))
		// This validation suite exceeds the per-IP minute budget. Model separate
		// clients while keeping the real limiter enabled in the handler.
		r.RemoteAddr = fmt.Sprintf("192.0.2.%d:1234", requestCount.Add(1))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", csrf)
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		if token != "" {
			r.AddCookie(&http.Cookie{Name: "ourtaiko_session", Value: token})
		}
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	assertStatus := func(w *httptest.ResponseRecorder, status int, code string) {
		t.Helper()
		if w.Code != status {
			t.Fatalf("want %d got %d: %s", status, w.Code, w.Body.String())
		}
		if code != "" {
			var result struct{ Code string }
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.Code != code {
				t.Fatalf("want %s: %s", code, w.Body.String())
			}
		}
	}
	for _, tc := range []struct {
		name, body, key, token string
		headers                map[string]string
		status                 int
		code                   string
	}{
		{"anonymous", body, "", "", nil, 401, "UNAUTHORIZED"},
		{"csrf", body, "", cookie, map[string]string{"X-CSRF-Token": ""}, 403, "CSRF_INVALID"},
		{"origin", body, "", cookie, map[string]string{"Origin": "https://invalid.example"}, 403, "ORIGIN_INVALID"},
		{"media", body, "", cookie, map[string]string{"Content-Type": "text/plain"}, 415, "CONTENT_TYPE_INVALID"},
		{"negative", strings.Replace(body, `"good":300`, `"good":-1`, 1), "", cookie, nil, 422, "SCORE_INVALID"},
		{"clear negative", strings.Replace(body, `"ClearStatus":1`, `"ClearStatus":-1`, 1), "", cookie, nil, 422, "SCORE_INVALID"},
		{"clear range", strings.Replace(body, `"ClearStatus":1`, `"ClearStatus":4`, 1), "", cookie, nil, 422, "SCORE_INVALID"},
		{"clear fraction", strings.Replace(body, `"ClearStatus":1`, `"ClearStatus":1.5`, 1), "", cookie, nil, 400, "REQUEST_INVALID"},
		{"clear string", strings.Replace(body, `"ClearStatus":1`, `"ClearStatus":"1"`, 1), "", cookie, nil, 400, "REQUEST_INVALID"},
		{"clear boolean", strings.Replace(body, `"ClearStatus":1`, `"ClearStatus":true`, 1), "", cookie, nil, 400, "REQUEST_INVALID"},
		{"missing", strings.Replace(body, `"good":300,`, "", 1), "", cookie, nil, 422, "SCORE_INVALID"},
		{"null", strings.Replace(body, `"ok":10`, `"ok":null`, 1), "", cookie, nil, 422, "SCORE_INVALID"},
		{"fraction", strings.Replace(body, `"bad":2`, `"bad":2.5`, 1), "", cookie, nil, 400, "REQUEST_INVALID"},
		{"count range", strings.Replace(body, `"drumroll":50`, `"drumroll":2147483648`, 1), "", cookie, nil, 422, "SCORE_INVALID"},
		{"combo missing", strings.Replace(body, `,"max_combo":250`, "", 1), "", cookie, nil, 422, "SCORE_INVALID"},
		{"combo null", strings.Replace(body, `"max_combo":250`, `"max_combo":null`, 1), "", cookie, nil, 422, "SCORE_INVALID"},
		{"combo negative", strings.Replace(body, `"max_combo":250`, `"max_combo":-1`, 1), "", cookie, nil, 422, "SCORE_INVALID"},
		{"combo range", strings.Replace(body, `"max_combo":250`, `"max_combo":2147483648`, 1), "", cookie, nil, 422, "SCORE_INVALID"},
		{"combo fraction", strings.Replace(body, `"max_combo":250`, `"max_combo":1.5`, 1), "", cookie, nil, 400, "REQUEST_INVALID"},
		{"combo string", strings.Replace(body, `"max_combo":250`, `"max_combo":"250"`, 1), "", cookie, nil, 400, "REQUEST_INVALID"},
		{"overflow", strings.Replace(body, `"good":300`, `"good":999999999999999999999`, 1), "", cookie, nil, 400, "REQUEST_INVALID"},
		{"spoof user", strings.TrimSuffix(body, "}") + `,"userId":"d1ee9badde8bb6f733b2315472711632"}`, "", cookie, nil, 400, "REQUEST_INVALID"},
		{"trailing", body + " {}", "", cookie, nil, 400, "REQUEST_INVALID"},
		{"null body", "null", "", cookie, nil, 422, "SCORE_INVALID"},
		{"no block", strings.Replace(body, slot, `"difficultyId":0`, 1), "", cookie, nil, 422, "SCORE_INVALID"},
		{"block name", strings.Replace(body, slot, `"difficultyId":"Oni"`, 1), "", cookie, nil, 400, "REQUEST_INVALID"},
		{"retired form", strings.Replace(body, slot, `"songId":"`+song+`","difficulty":"Oni"`, 1), "", cookie, nil, 400, "REQUEST_INVALID"},
		{"missing block", strings.Replace(body, slot, `"difficultyId":987654321`, 1), "", cookie, nil, 404, "DIFFICULTY_NOT_FOUND"},
		{"invalid key", body, "short", cookie, nil, 400, "IDEMPOTENCY_KEY_INVALID"},
	} {
		t.Run(tc.name, func(t *testing.T) { assertStatus(call(tc.body, tc.key, tc.token, tc.headers), tc.status, tc.code) })
	}
	var count int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM scores`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("rejections inserted scores: %d %v", count, err)
	}
	const key = "score-request-0001"
	w := call(body, key, cookie, nil)
	assertStatus(w, 201, "")
	var first Score
	if err = json.Unmarshal(w.Body.Bytes(), &first); err != nil {
		t.Fatal(err)
	}
	if first.ClearStatus != 1 || !strings.Contains(w.Body.String(), `"ClearStatus":1`) {
		t.Fatal("browser upload lost clear status", w.Body.String())
	}
	if first.SongID != song || first.DifficultyID != oni || first.Course != "Oni" || first.Side != "single" || !first.IsLatest {
		t.Fatalf("bad block: %+v", first)
	}
	// The score is the site's, from the counts and the block's scoring (300 良 at 1000, 10 可 at
	// 500, 50 drumroll hits at 100), not the 900000 the request says; it ranks under 白粋.
	if first.UserID != "89b6ef3a5cb57b6e04f74711d15a8a5f" || first.Good != 300 || first.OK != 10 || first.Bad != 2 || first.Score != 310000 || first.Drumroll != 50 || first.MaxCombo != 250 || first.SubmittedAt.IsZero() ||
		first.ScoreRank == nil || *first.ScoreRank != 0 {
		t.Fatalf("bad receipt: %+v", first)
	}
	stored, err := readScore(pool.QueryRow(ctx, scoreSelect+` WHERE sc.id=$1`, first.ID))
	// Drivers may use time.Local for a UTC database timestamp; compare the same zone.
	stored.SubmittedAt = stored.SubmittedAt.UTC()
	first.SubmittedAt = first.SubmittedAt.UTC()
	if err != nil || stored.ScoreRank == nil || *stored.ScoreRank != *first.ScoreRank {
		t.Fatalf("stored receipt mismatch: %+v %v", stored, err)
	}
	stored.ScoreRank, first.ScoreRank = nil, nil
	if stored != first {
		t.Fatalf("stored receipt mismatch: %+v", stored)
	}
	w = call(body, key, cookie, nil)
	assertStatus(w, 200, "")
	var replay Score
	json.Unmarshal(w.Body.Bytes(), &replay)
	if replay.ID != first.ID || replay.MaxCombo != 250 {
		t.Fatal("retry inserted a new score")
	}
	// The request's score is not used, so it is not part of the request: another one, one out of
	// any range, or none at all is the same request.
	for _, other := range []string{`"score":900001,`, `"score":9007199254740992,`, ""} {
		w = call(strings.Replace(body, `"score":900000,`, other, 1), key, cookie, nil)
		assertStatus(w, 200, "")
		if json.Unmarshal(w.Body.Bytes(), &replay); replay.ID != first.ID || replay.Score != 310000 {
			t.Fatal("the request's score was used", other, w.Body.String())
		}
	}
	assertStatus(call(strings.Replace(body, `"max_combo":250`, `"max_combo":249`, 1), key, cookie, nil), 409, "IDEMPOTENCY_CONFLICT")
	assertStatus(call(body, key, cookie2, nil), 201, "")
	assertStatus(call(body, "", cookie, nil), 201, "")
	assertStatus(call(body, "", cookie, nil), 201, "")
	zero := fmt.Sprintf(`{"difficultyId":%d,"good":0,"ok":0,"bad":0,"score":0,"drumroll":0,"max_combo":0,"ClearStatus":1}`, edit)
	w = call(zero, "", cookie, nil)
	assertStatus(w, 201, "")
	var zeroScore Score
	json.Unmarshal(w.Body.Bytes(), &zeroScore)
	if zeroScore.Course != "Edit" || zeroScore.Score != 0 || zeroScore.Good != 0 || zeroScore.MaxCombo != 0 {
		t.Fatalf("zero: %+v", zeroScore)
	}
	// Concurrent retries must produce one persistent record and one receipt ID.
	var wg sync.WaitGroup
	responses := make(chan *httptest.ResponseRecorder, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); responses <- call(body, "score-concurrent-0001", cookie, nil) }()
	}
	wg.Wait()
	close(responses)
	created := 0
	ids := map[string]bool{}
	for r := range responses {
		if r.Code == 201 {
			created++
		} else {
			assertStatus(r, 200, "")
		}
		var v Score
		json.Unmarshal(r.Body.Bytes(), &v)
		ids[v.ID] = true
	}
	if created != 1 || len(ids) != 1 {
		t.Fatalf("concurrency: %d created %d IDs", created, len(ids))
	}
	// A receipt survives a rename and retries still return it after unpublishing.
	if _, err = pool.Exec(ctx, `UPDATE charts SET title='Renamed' WHERE id=$1`, song); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE charts SET status='deleted' WHERE id=$1`, song); err != nil {
		t.Fatal(err)
	}
	assertStatus(call(body, "", cookie, nil), 404, "CHART_NOT_FOUND")
	assertStatus(call(body, key, cookie, nil), 200, "")
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM scores`).Scan(&count); err != nil || count != 6 {
		t.Fatalf("unexpected persisted plays: %d %v", count, err)
	}
	if _, err = pool.Exec(ctx, `UPDATE scores SET max_combo=-1 WHERE id=$1`, first.ID); err == nil {
		t.Fatal("database accepted negative maximum combo")
	}
	// Even SQL writes cannot attach a score to a block that does not exist.
	if _, err = pool.Exec(ctx, `UPDATE scores SET difficulty_id=987654321 WHERE id=$1`, first.ID); err == nil {
		t.Fatal("database accepted a missing block")
	}
}

// adlib ([良, 可] of the Ad-Libs hit) and mines are optional: stored when sent, zero when
// not, and a zero value digests as if it were left out, so retries of older requests still match.
func TestScorePlayCounts(t *testing.T) { bothSources(t, testScorePlayCounts) }

func testScorePlayCounts(t *testing.T, w interactionWorld) {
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
	// The game signs in with a game token; a local server without an account center has one for DEV_USER_ID.
	game := New(s.DB, Config{Source: s.source(), Storage: t.TempDir(), Origin: "http://localhost", DevUserID: testUsers["alice"].ID})
	handler, token := apidoc.Source(t, game.Handler()), game.devGameToken()
	n := 0
	send := func(method, path, key, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		n++
		r.RemoteAddr = fmt.Sprintf("10.9.0.%d:1234", n)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		return rec
	}
	post := func(key, extra string) *httptest.ResponseRecorder {
		t.Helper()
		return send("POST", "/api/game/scores", key, fmt.Sprintf(`{"difficultyId":%d,"good":5,"ok":1,"bad":0,"score":6000,"drumroll":2,"max_combo":6%s}`, oni, extra))
	}
	read := func(rec *httptest.ResponseRecorder) Score {
		t.Helper()
		var v Score
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Fatal(err, rec.Body.String())
		}
		return v
	}

	if rec := post("play-counts-plain-0001", ""); rec.Code != 201 || read(rec).AdLib != [2]int64{0, 0} || read(rec).Mines != 0 || !strings.Contains(rec.Body.String(), `"adlib":[0,0]`) {
		t.Fatal(rec.Code, rec.Body.String())
	}
	if rec := post("play-counts-sent-00001", `,"adlib":[3,1],"mines":2`); rec.Code != 201 || read(rec).AdLib != [2]int64{3, 1} || read(rec).Mines != 2 {
		t.Fatal(rec.Code, rec.Body.String())
	}
	// The same request again is the stored score; another count under that key conflicts.
	if rec := post("play-counts-sent-00001", `,"adlib":[3,1],"mines":2`); rec.Code != 200 || read(rec).Mines != 2 {
		t.Fatal(rec.Code, rec.Body.String())
	}
	if rec := post("play-counts-sent-00001", `,"adlib":[3,1],"mines":1`); rec.Code != 409 {
		t.Fatal(rec.Code, rec.Body.String())
	}
	// Zeros are the same request as none.
	if rec := post("play-counts-plain-0001", `,"adlib":[0,0],"mines":0`); rec.Code != 200 {
		t.Fatal(rec.Code, rec.Body.String())
	}
	// A receipt stored without them is matched by a retry without them (the column defaults).
	if _, err := s.DB.Exec(ctx, `UPDATE scores SET payload_digest=$1 WHERE idempotency_key='play-counts-plain-0001'`, web.Hash("an older request")); err != nil {
		t.Fatal(err)
	}
	if rec := post("play-counts-plain-0001", ""); rec.Code != 200 {
		t.Fatal(rec.Code, rec.Body.String())
	}
	for _, extra := range []string{`,"adlib":[1]`, `,"adlib":[1,2,3]`, `,"adlib":[-1,0]`, `,"mines":-1`, `,"adlib":[1,2147483648]`} {
		if rec := post("play-counts-bad-000001", extra); rec.Code != 422 {
			t.Fatal(extra, rec.Code, rec.Body.String())
		}
	}
	if rec := post("play-counts-bad-000001", `,"adlib":"3,1"`); rec.Code != 400 {
		t.Fatal(rec.Code, rec.Body.String())
	}
	var adlib []int64
	var mines int64
	if err := s.DB.QueryRow(ctx, `SELECT adlib,mines FROM scores WHERE idempotency_key='play-counts-sent-00001'`).Scan(&adlib, &mines); err != nil || len(adlib) != 2 || adlib[0] != 3 || adlib[1] != 1 || mines != 2 {
		t.Fatal(err, adlib, mines)
	}
	// The player's list and the leaderboard carry them too.
	var list struct{ Scores []Score }
	rec := send("GET", "/api/game/scores", "", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err, rec.Body.String())
	}
	if code := rec.Code; code != 200 || len(list.Scores) != 2 || list.Scores[1].AdLib != [2]int64{3, 1} || list.Scores[1].Mines != 2 {
		t.Fatal(code, list)
	}
	// The leaderboard has the player's best play: the one with the Ad-Libs, which the site's
	// score counts (5+3 良 at 1000, 1+1 可 at 500, 2 drumroll hits at 100).
	var board getChartLeaderboardResponse
	if code := c.do("", "GET", w.chart(w.song)+"/leaderboard", "", &board); code != 200 || len(board.Items) != 1 || board.Items[0].AdLib != [2]int64{3, 1} || board.Items[0].Mines != 2 || board.Items[0].Score.Score != 9200 {
		t.Fatal(code, board)
	}
}

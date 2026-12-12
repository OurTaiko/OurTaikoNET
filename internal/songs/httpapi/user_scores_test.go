package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"

	"ourtaiko.dev/net/internal/apidoc"
)

func TestUserScores(t *testing.T) {
	pool := testDB(t, Fanmade)
	ctx := context.Background()
	const player = "0000000000000000000000000000abcd"
	const other = "0000000000000000000000000000beef"
	_, err := pool.Exec(ctx, `BEGIN;
 INSERT INTO test_sso_users(id,username,password_hash) VALUES('0000000000000000000000000000abcd','player','unused'),('0000000000000000000000000000beef','other','unused');
 INSERT INTO charts(id,owner_ids,title,title_translations,bpm,duration,tja_file,audio_file,status) VALUES
  ('11111111111111111111111111111111',ARRAY['0000000000000000000000000000abcd'],'Alpha','{"ja":"アルファ"}',120,10,test_file('tja','tja',repeat('a',64),1),test_file('audio','audio',repeat('a',64),1),'published'),
  ('22222222222222222222222222222222',ARRAY['0000000000000000000000000000abcd'],'Beta','{}',120,10,test_file('tja','tja',repeat('a',64),1),test_file('audio','audio',repeat('a',64),1),'published'),
  ('33333333333333333333333333333333',ARRAY['0000000000000000000000000000abcd'],'Hidden','{}',120,10,test_file('tja','tja',repeat('a',64),1),test_file('audio','audio',repeat('a',64),1),'hidden');
 SELECT test_slot('11111111111111111111111111111111',c) FROM unnest(ARRAY['Oni','Hard']) c;
 SELECT test_slot('22222222222222222222222222222222','Oni');
 SELECT test_slot('33333333333333333333333333333333','Oni');
 UPDATE chart_difficulties SET level=CASE WHEN chart_id LIKE '2%' THEN 9 WHEN course='Oni' THEN 8 ELSE 5 END;
 COMMIT;`)
	if err != nil {
		t.Fatal(err)
	}
	// A play of good 良 and nothing else: the site scores it good × 1000 (test_slot's scoring).
	add := func(id, user, chart, course string, good int64, clear int, latest bool, date string) {
		t.Helper()
		_, err := pool.Exec(ctx, `INSERT INTO scores(id,user_id,difficulty_id,good,ok,bad,drumroll,max_combo,payload_digest,clear_status,is_latest,submitted_at)
 VALUES($1,$2,test_slot($3,$4),$5,0,0,0,$5,repeat('a',64),$6,$7,$8::timestamptz)`, id, user, chart, course, good, clear, latest, date)
		if err != nil {
			t.Fatal(err)
		}
	}
	const alpha, beta, hidden = "11111111111111111111111111111111", "22222222222222222222222222222222", "33333333333333333333333333333333"
	add("a1", player, alpha, "Oni", 900, 1, true, "2026-01-01T00:00:00Z")
	add("a2", player, alpha, "Oni", 950, 0, true, "2026-01-02T00:00:00Z")
	add("a3", player, alpha, "Oni", 990, 3, false, "2025-12-01T00:00:00Z")
	add("h1", player, alpha, "Hard", 500, 0, false, "2025-11-01T00:00:00Z")
	add("b1", player, beta, "Oni", 700, 2, true, "2026-01-03T00:00:00Z")
	add("x1", player, hidden, "Oni", 999, 3, true, "2026-01-04T00:00:00Z")
	add("o1", other, alpha, "Oni", 100, 0, true, "2026-01-05T00:00:00Z")
	handler := apidoc.Source(t, testServer(t, pool, Config{}).Handler())
	type page struct {
		Items    []UserScore
		Total    int
		Page     int
		PageSize int
		View     string
		Sort     string
	}
	get := func(query string, status int) page {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/users/"+player+"/scores"+query, nil))
		if w.Code != status {
			t.Fatalf("%s: %d %s", query, w.Code, w.Body.String())
		}
		var v page
		if status == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
				t.Fatal(err)
			}
		}
		return v
	}
	ids := func(p page) []string {
		out := []string{}
		for _, item := range p.Items {
			out = append(out, item.ID)
		}
		return out
	}
	same := func(got, want []string) bool {
		if len(got) != len(want) {
			return false
		}
		for i := range got {
			if got[i] != want[i] {
				return false
			}
		}
		return true
	}

	// Best per block, highest level first: a replaced file's play counts only while the block
	// has no current one; the clear status is the best of the same plays.
	best := get("", 200)
	if best.View != "best" || best.Sort != "level" || best.Total != 3 || best.PageSize != 50 || !same(ids(best), []string{"b1", "a2", "h1"}) {
		t.Fatalf("best view %+v", best)
	}
	alphaOni := best.Items[1]
	if alphaOni.Score.Score != 950000 || *alphaOni.BestClearStatus != 1 || *alphaOni.PlayCount != 2 || alphaOni.Title != "Alpha" || alphaOni.Level != 8 || string(alphaOni.TitleTranslations) != `{"ja":"アルファ"}` {
		t.Fatalf("best Alpha Oni %+v %s", alphaOni, alphaOni.TitleTranslations)
	}
	if hard := best.Items[2]; hard.IsLatest || *hard.PlayCount != 1 || hard.Course != "Hard" || hard.SongID != alpha {
		t.Fatalf("an old play stands while the block has no current one %+v", hard)
	}
	if !same(ids(get("?sort=score", 200)), []string{"a2", "b1", "h1"}) {
		t.Fatal("best by score")
	}
	if !same(ids(get("?course=Hard", 200)), []string{"h1"}) {
		t.Fatal("one course")
	}

	// Every play, newest first; hidden charts and other players are left out.
	all := get("?view=all", 200)
	if all.Sort != "recent" || all.Total != 5 || !same(ids(all), []string{"b1", "a2", "a1", "a3", "h1"}) || all.Items[0].BestClearStatus != nil || all.Items[0].PlayCount != nil {
		t.Fatalf("all view %+v", all)
	}
	if late := get("?page=2", 200); len(late.Items) != 0 || late.Total != 3 || late.Page != 2 {
		t.Fatalf("past the last page %+v", late)
	}
	for _, query := range []string{"?view=x", "?sort=x", "?course=Ura", "?page=0", "?page=x"} {
		get(query, 400)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/users/NOT-AN-ID/scores", nil))
	if w.Code != 404 {
		t.Fatal("invalid id", w.Code)
	}
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/users/0000000000000000000000000000ffff/scores", nil))
	if w.Code != 200 || w.Body.String() == "" {
		t.Fatal("a player without scores has an empty list", w.Code)
	}
}

func TestScoreDetail(t *testing.T) {
	pool := testDB(t, Fanmade)
	ctx := context.Background()
	const chart, hidden = "11111111111111111111111111111111", "33333333333333333333333333333333"
	users := []string{}
	for i := 1; i <= 6; i++ {
		users = append(users, fmt.Sprintf("%032x", 0xa0+i))
	}
	_, err := pool.Exec(ctx, `INSERT INTO test_sso_users(id,username,password_hash,nickname) SELECT u,'user'||n,'unused','Player '||n FROM unnest($1::text[]) WITH ORDINALITY AS x(u,n)`, users)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO charts(id,owner_ids,title,subtitle,title_translations,bpm,duration,tja_file,audio_file,cover_file,status) VALUES
  ('11111111111111111111111111111111',ARRAY[$1],'Alpha','--Sub','{"ja":"アルファ"}',120,10,test_file('tja','tja',repeat('a',64),1),test_file('audio','audio',repeat('a',64),1),test_file('cover.webp','cover.webp',repeat('c',64),1),'published'),
  ('33333333333333333333333333333333',ARRAY[$1],'Hidden','','{}',120,10,test_file('tja','tja',repeat('a',64),1),test_file('audio','audio',repeat('a',64),1),NULL,'hidden')`, users[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `SELECT test_slot('11111111111111111111111111111111','Oni',8),test_slot('33333333333333333333333333333333','Oni')`); err != nil {
		t.Fatal(err)
	}
	add := func(id, user, song string, good int64, latest bool, date, replay string) {
		t.Helper()
		var recording any
		if replay != "" {
			recording = replay
		}
		_, err := pool.Exec(ctx, `INSERT INTO scores(id,user_id,difficulty_id,good,ok,bad,drumroll,max_combo,payload_digest,clear_status,is_latest,submitted_at,replay_data)
 VALUES($1,$2,test_slot($3,'Oni'),$4,0,0,0,$4,repeat('a',64),1,$5,$6::timestamptz,$7::jsonb)`, id, user, song, good, latest, date, recording)
		if err != nil {
			t.Fatal(err)
		}
	}
	// Six players' best plays: 990, 950, 950 (later), 900, 800, 700.
	add("p1", users[0], chart, 990, true, "2026-01-01T00:00:00Z", "")
	add("p2", users[1], chart, 950, true, "2026-01-02T00:00:00Z", testReplayV2)
	add("p3", users[2], chart, 950, true, "2026-01-03T00:00:00Z", testReplay)
	add("p4", users[3], chart, 900, true, "2026-01-04T00:00:00Z", "")
	add("p5", users[4], chart, 800, true, "2026-01-05T00:00:00Z", "")
	add("p6", users[5], chart, 700, true, "2026-01-06T00:00:00Z", "")
	// The fourth player's other plays: a lower one, and one of replaced files.
	add("p4low", users[3], chart, 600, true, "2026-01-07T00:00:00Z", "")
	add("p4old", users[3], chart, 999, false, "2025-12-01T00:00:00Z", "")
	add("h1", users[0], hidden, 999, true, "2026-01-08T00:00:00Z", "")
	handler := apidoc.Source(t, testServer(t, pool, Config{}).Handler())
	get := func(id string, status int) getScoreResponse {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/scores/"+id, nil))
		if w.Code != status {
			t.Fatalf("%s: %d %s", id, w.Code, w.Body.String())
		}
		var v getScoreResponse
		if status == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
				t.Fatal(err)
			}
		}
		return v
	}
	around := func(v getScoreResponse) string {
		out := ""
		for _, n := range v.Neighbors {
			out += fmt.Sprintf("%s#%d ", n.ID, n.Rank)
		}
		return out
	}

	// A best play: its rank, the rows around it, the song and the player.
	v := get("p4", 200)
	if v.Rank == nil || *v.Rank != 4 || v.Players != 6 || !v.PersonalBest || *v.BestScoreID != "p4" || v.PlayCount != 3 {
		t.Fatalf("best play %+v", v)
	}
	if around(v) != "p2#2 p3#2 p4#4 p5#5 p6#6 " {
		t.Fatal("neighbours", around(v))
	}
	if v.Neighbors[0].Nickname != "Player 2" || v.Player.ID != users[3] || v.Player.Nickname != "Player 4" {
		t.Fatalf("names %+v %+v", v.Neighbors[0], v.Player)
	}
	if v.Chart.ID != chart || v.Chart.Title != "Alpha" || v.Chart.Subtitle != "--Sub" || string(v.Chart.TitleTranslations) != `{"ja":"アルファ"}` || v.Chart.Level != 8 || v.Chart.SongCoverPath == "" {
		t.Fatalf("chart %+v", v.Chart)
	}
	if v.Score.Score != 900000 || v.Score.Course != "Oni" || v.Score.ScoreRank == nil || *v.Score.ScoreRank != 5 || string(v.Options) != "null" {
		t.Fatalf("score %+v %s", v.Score, v.Options)
	}
	// The first has nobody above; a tie shares its rank.
	if first := get("p1", 200); *first.Rank != 1 || around(first) != "p1#1 p2#2 p3#2 " {
		t.Fatal("first", around(first))
	}
	tied := get("p3", 200)
	if *tied.Rank != 2 || around(tied) != "p1#1 p2#2 p3#2 p4#4 p5#5 " {
		t.Fatal("tie", around(tied))
	}
	// The play options of a version 2 recording, without the flipped notes; version 1 has none.
	var options map[string]any
	if err := json.Unmarshal(get("p2", 200).Options, &options); err != nil || len(options) != 4 || options["speed"] != float64(25) || options["inverse"] != true || options["random"] != float64(2) {
		t.Fatalf("options %v %v", options, err)
	}
	if string(tied.Options) != "null" || !tied.Score.HasReplay {
		t.Fatalf("version 1 %s", tied.Options)
	}
	// A play that is not the player's best, and one of replaced files, are on no leaderboard.
	for _, id := range []string{"p4low", "p4old"} {
		if v := get(id, 200); v.Rank != nil || v.PersonalBest || *v.BestScoreID != "p4" || len(v.Neighbors) != 0 || v.Players != 6 || v.PlayCount != 3 {
			t.Fatalf("%s %+v", id, v)
		}
	}
	// A play on a hidden chart, and no play at all.
	get("h1", 404)
	get("nothing", 404)

	// The player's plays of the one block, for the play's page.
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", fmt.Sprintf("/api/users/%s/scores?view=all&difficultyId=%d", users[3], v.Score.DifficultyID), nil))
	var list struct{ Items []UserScore }
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || w.Code != 200 || len(list.Items) != 3 || list.Items[0].ID != "p4low" || list.Items[1].ScoreRank == nil || *list.Items[1].ScoreRank != 5 {
		t.Fatalf("block plays %d %s", w.Code, w.Body.String())
	}
	for _, query := range []string{"difficultyId=0", "difficultyId=x"} {
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/users/"+users[3]+"/scores?"+query, nil))
		if w.Code != 400 {
			t.Fatal(query, w.Code)
		}
	}
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/users/"+users[3]+"/scores?difficultyId=999999", nil))
	if w.Code != 200 {
		t.Fatal("a block without plays", w.Code)
	}
}

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"ourtaiko.dev/net/internal/songs/teststore"
	"ourtaiko.dev/net/internal/web"
)

// Deleting a chart only marks it: nobody finds the chart or its scores any more, and nothing of
// it is lost, so that setting its status back brings it back as it was.
func TestDeletedChartIsKeptAndRestored(t *testing.T) { bothSources(t, testDeletedChartIsKept) }

func testDeletedChartIsKept(t *testing.T, w interactionWorld) {
	c, s, ctx := w.c, w.s, context.Background()
	store := teststore.New(t)
	s.Config.Objects = store
	owner, alice, bob := testUsers["owner"].ID, testUsers["alice"].ID, testUsers["bob"].ID
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := s.DB.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	digest := strings.Repeat("b", 64)
	keys := []string{digest + ".tja", digest + ".ogg"}
	for _, key := range keys {
		teststore.Seed(t, store, key, []byte("test file data"))
	}
	exec(`UPDATE charts SET nijiiro_id=77,duration=10,tja_file=test_file($2,'a.tja',$4,14),audio_file=test_file($3,'a.ogg',$4,14) WHERE id=$1`, w.song, keys[0], keys[1], digest)
	// What the chart had before is not the deletion's to clean up.
	s.cleanupReplacedFiles()
	block := w.slot(t, w.song, "Oni")
	for i, user := range []string{owner, alice} {
		exec(`INSERT INTO scores(id,user_id,difficulty_id,good,ok,bad,score,drumroll,max_combo,payload_digest) VALUES($1,$2,$3,1,0,0,1000,0,1,repeat('a',64))`, fmt.Sprintf("play%d", i), user, block)
	}
	exec(`INSERT INTO chart_votes(chart_id,user_id,value) VALUES($1,$2,1)`, w.song, alice)
	playlist := web.NewID()
	exec(`INSERT INTO playlists(id,owner_id,name,is_public) VALUES($2,$1,'List',true)`, bob, playlist)
	exec(`INSERT INTO playlist_items(playlist_id,chart_id,position) VALUES($2,$1,0)`, w.song, playlist)

	// Everything the database holds of the chart, but when it was last touched.
	held := func() (v string) {
		t.Helper()
		if e := s.DB.QueryRow(ctx, `SELECT jsonb_build_object(
 'chart',(SELECT to_jsonb(c)-'status'-'update_at' FROM charts c WHERE id=$1),
 'blocks',(SELECT jsonb_agg(to_jsonb(d) ORDER BY d.id) FROM chart_difficulties d WHERE chart_id=$1),
 'scores',(SELECT jsonb_agg(to_jsonb(sc) ORDER BY sc.id) FROM scores sc),
 'votes',(SELECT jsonb_agg(to_jsonb(v)) FROM chart_votes v),'stats',(SELECT jsonb_agg(to_jsonb(v) ORDER BY chart_id) FROM chart_stats v),
 'items',(SELECT jsonb_agg(to_jsonb(v)) FROM playlist_items v),
 'files',(SELECT jsonb_agg(to_jsonb(v) ORDER BY id) FROM chart_resources v),
 'retired',(SELECT count(*) FROM retired_files))::text`, w.song).Scan(&v); e != nil {
			t.Fatal(e)
		}
		return
	}
	// What anyone is shown of it: the chart, its board, the plays on it, the list it is in.
	shown := func() string {
		t.Helper()
		resetRateLimit(s)
		answer := map[string]any{}
		for _, path := range []string{w.chart(w.song), w.chart(w.song) + "/leaderboard", w.chart(w.song) + "/comments", "/api/scores/play1"} {
			answer[path] = c.do("", "GET", path, "", nil)
		}
		var all struct{ Total int }
		c.do("", "GET", "/api/charts", "", &all)
		var plays struct{ Items []json.RawMessage }
		c.do("", "GET", "/api/users/"+alice+"/scores", "", &plays)
		var list Playlist
		c.do("", "GET", "/api/playlists/"+playlist, "", &list)
		answer["charts"], answer["plays"], answer["listed"] = all.Total, len(plays.Items), list.ChartCount
		text, _ := json.Marshal(answer)
		return string(text)
	}

	before, seen := held(), shown()
	for user, want := range map[string]int{"": 401, "alice": 403} {
		if code := c.do(user, "DELETE", w.chart(w.song), `{}`, nil); code != want {
			t.Fatal("delete by", user, code)
		}
	}
	if held() != before || shown() != seen {
		t.Fatal("a refused deletion changed something")
	}
	var at, touched time.Time
	if e := s.DB.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&at); e != nil {
		t.Fatal(e)
	}
	// A manager of the source may delete a chart that is not theirs; its owner is tried below.
	if code := c.do("admin", "DELETE", w.chart(w.song), `{}`, nil); code != 200 {
		t.Fatal("manager delete", code)
	}
	if code := c.do("admin", "DELETE", w.chart(w.song), `{}`, nil); code != 404 {
		t.Fatal("repeated delete", code)
	}
	s.cleanupReplacedFiles()
	var status string
	if e := s.DB.QueryRow(ctx, `SELECT status,update_at FROM charts WHERE id=$1`, w.song).Scan(&status, &touched); e != nil || status != "deleted" || touched.Before(at) {
		t.Fatal(status, touched, e)
	}
	if now := held(); now != before {
		t.Fatalf("deleting lost something:\n%s\n%s", before, now)
	}
	for _, key := range keys {
		f, e := store.Open(ctx, key)
		if e != nil {
			t.Fatal("file not kept", key, e)
		}
		f.Close()
	}
	want, _ := json.Marshal(map[string]any{w.chart(w.song): 404, w.chart(w.song) + "/leaderboard": 404, w.chart(w.song) + "/comments": 404, "/api/scores/play1": 404, "charts": 1, "plays": 0, "listed": 0})
	if now := shown(); now != string(want) {
		t.Fatalf("a deleted chart is shown: %s", now)
	}
	// Its place in the list is not counted when another chart is added.
	var added struct{ ItemCount int }
	if code := c.do("bob", "PUT", "/api/playlists/"+playlist+"/items/"+w.other, `{}`, &added); code != 201 || added.ItemCount != 1 {
		t.Fatal(code, added)
	}
	exec(`DELETE FROM playlist_items WHERE chart_id=$1`, w.other)

	// Its Nijiiro ID is free, and while another chart has it the deleted one cannot come back.
	other := w.other
	if taken, e := s.nijiiroTaken(ctx, new(int32(77)), other); e != nil || taken {
		t.Fatal(taken, e)
	}
	exec(`UPDATE charts SET nijiiro_id=77 WHERE id=$1`, other)
	const restore = `UPDATE charts SET status='published' WHERE id=$1 AND status='deleted'`
	if _, e := s.DB.Exec(ctx, restore, w.song); !nijiiroConflict(e) {
		t.Fatal(e)
	}
	exec(`UPDATE charts SET nijiiro_id=NULL WHERE id=$1`, other)
	exec(restore, w.song)
	if now := held(); now != before {
		t.Fatalf("restored otherwise:\n%s\n%s", before, now)
	}
	if now := shown(); now != seen {
		t.Fatalf("restored chart is shown otherwise:\n%s\n%s", seen, now)
	}
	if code := c.do("owner", "DELETE", w.chart(w.song), `{}`, nil); code != 200 {
		t.Fatal("owner delete", code)
	}
}

// An upload sent again after its chart was deleted is told so, and makes no second chart.
func TestUploadReceiptOfDeletedChart(t *testing.T) {
	w := interactionWorldOf(t, Fanmade)
	key := web.NewID()
	if r := sendEntry(t, w.c, "POST", "/api/charts", "Once", "", key); r.Code != 201 {
		t.Fatal(r.Code, r.Body.String())
	}
	var id string
	if e := w.s.DB.QueryRow(context.Background(), `SELECT id FROM charts WHERE title='Once'`).Scan(&id); e != nil {
		t.Fatal(e)
	}
	if code := w.c.do("alice", "DELETE", w.chart(id), `{}`, nil); code != 200 {
		t.Fatal(code)
	}
	if r := sendEntry(t, w.c, "POST", "/api/charts", "Once", "", key); r.Code != 409 || !bytes.Contains(r.Body.Bytes(), []byte("CHART_REMOVED")) {
		t.Fatal(r.Code, r.Body.String())
	}
}

// purge takes a chart out of the database for good, as nothing in the server does, and its files
// with it.
func purge(t *testing.T, s *Server, id string) {
	t.Helper()
	if _, e := s.DB.Exec(context.Background(), `DELETE FROM charts WHERE id=$1`, id); e != nil {
		t.Fatal(e)
	}
	s.cleanupReplacedFiles()
}

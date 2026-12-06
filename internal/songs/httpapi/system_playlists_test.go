package httpapi

import (
	"context"
	"testing"

	"ourtaiko.dev/net/internal/web"
)

// The system playlists on the official source: Liked Songs is the viewer's own and
// does not exist for a guest; Recently Acclaimed lists recent charts with an upvote.
func TestSystemPlaylists(t *testing.T) {
	w := interactionWorldOf(t, Official)
	c, ctx := w.c, context.Background()
	// System playlists list charts of the game catalog only: with a TJA and a category.
	var tja, audio int64
	digest := web.NewID() + web.NewID()
	err := w.s.DB.QueryRow(ctx, `INSERT INTO chart_resources(storage_key,original_filename,sha256,byte_size,extension) VALUES($1||'.tja','a.tja',$1,1,'tja') RETURNING id`, digest).Scan(&tja)
	if err == nil {
		err = w.s.DB.QueryRow(ctx, `INSERT INTO chart_resources(storage_key,original_filename,sha256,byte_size,extension) VALUES($1||'.ogg','a.ogg',$1,1,'ogg') RETURNING id`, digest).Scan(&audio)
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.DB.Exec(ctx, `UPDATE charts SET tja_file=$1,audio_file=$2,duration=10,category_flags=1`, tja, audio); err != nil {
		t.Fatal(err)
	}
	if code := c.do("alice", "PUT", w.chart(w.song)+"/vote", `{"value":1}`, nil); code != 200 {
		t.Fatal("vote", code)
	}
	charts := func(user, id string) []string {
		t.Helper()
		var p Playlist
		if code := c.do(user, "GET", "/api/playlists/"+id, "", &p); code != 200 || !p.System {
			t.Fatal(id, user, code)
		}
		ids := []string{}
		for _, chart := range p.Charts {
			ids = append(ids, chart.ID)
		}
		return ids
	}
	if code := c.do("", "GET", "/api/playlists/liked", "", nil); code != 401 {
		t.Fatal("guest Liked Songs", code)
	}
	if got := charts("alice", "liked"); len(got) != 1 || got[0] != w.song {
		t.Fatal("alice's Liked Songs", got)
	}
	if got := charts("bob", "liked"); len(got) != 0 {
		t.Fatal("bob's Liked Songs", got)
	}
	if got := charts("", "acclaimed"); len(got) != 1 || got[0] != w.song {
		t.Fatal("Recently Acclaimed", got)
	}
	// A 何意味 neither takes a song off Recently Acclaimed nor puts one on it.
	for _, chart := range []string{w.song, w.other} {
		if code := c.do("bob", "PUT", w.chart(chart)+"/vote", `{"value":-1}`, nil); code != 200 {
			t.Fatal("vote", code)
		}
	}
	if got := charts("", "acclaimed"); len(got) != 1 || got[0] != w.song {
		t.Fatal("Recently Acclaimed after a 何意味", got)
	}
	// Popular This Week ranks by players: two of them come before one who played three times.
	play := func(id, user, chart string) {
		t.Helper()
		if _, err := w.s.DB.Exec(ctx, `INSERT INTO net.scores(source,id,user_id,good,ok,bad,score,drumroll,max_combo,payload_digest,difficulty_id,clear_status)
 VALUES('official',$1,$2,1,0,0,900000,0,1,repeat('d',64),$3,1)`, id, testUsers[user].ID, w.slot(t, chart, "Oni")); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"p1", "p2", "p3"} {
		play(id, "alice", w.other)
	}
	play("p4", "alice", w.song)
	play("p5", "bob", w.song)
	if got := charts("", "popular"); len(got) != 2 || got[0] != w.song || got[1] != w.other {
		t.Fatal("Popular This Week", got)
	}
	listed := func(user string) map[string]bool {
		t.Helper()
		var list struct{ Items []Playlist }
		if code := c.do(user, "GET", "/api/playlists/system", "", &list); code != 200 {
			t.Fatal(code)
		}
		ids := map[string]bool{}
		for _, p := range list.Items {
			ids[p.ID] = true
		}
		return ids
	}
	if guest := listed(""); guest["liked"] || !guest["acclaimed"] || !guest["daily"] {
		t.Fatal("guest's system playlists", guest)
	}
	if alice := listed("alice"); !alice["liked"] || !alice["acclaimed"] {
		t.Fatal("alice's system playlists", alice)
	}
}

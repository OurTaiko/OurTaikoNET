package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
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

// By Makers You Follow is the viewer's own: the newest twenty charts of the players they follow,
// by when each was published, on either source. It does not exist for a guest, and is listed for
// nobody it has no songs for.
func TestFollowingPlaylist(t *testing.T) {
	bothSources(t, func(t *testing.T, w interactionWorld) {
		c, ctx := w.c, t.Context()
		owner, alice, bob := testUsers["owner"].ID, testUsers["alice"].ID, testUsers["bob"].ID
		exec := func(sql string, args ...any) {
			t.Helper()
			if _, err := w.s.DB.Exec(ctx, sql, args...); err != nil {
				t.Fatal(err)
			}
		}
		// The official world's charts have no files; only a chart with a TJA and a category is listed.
		exec(`WITH tja AS (INSERT INTO chart_resources(storage_key,original_filename,sha256,byte_size,extension) VALUES(repeat('b',64)||'.tja','a.tja',repeat('b',64),1,'tja') RETURNING id),
 audio AS (INSERT INTO chart_resources(storage_key,original_filename,sha256,byte_size,extension) VALUES(repeat('b',64)||'.ogg','a.ogg',repeat('b',64),1,'ogg') RETURNING id)
 UPDATE charts SET tja_file=(SELECT id FROM tja),audio_file=(SELECT id FROM audio),duration=10,category_flags=1`)
		songs := func(user string) string {
			t.Helper()
			var p Playlist
			if code := c.do(user, "GET", "/api/playlists/following", "", &p); code != 200 || !p.System || p.Public {
				t.Fatalf("%s: %d %+v", user, code, p)
			}
			return playlistIDs(p.Charts)
		}
		listed := func(user string) bool {
			t.Helper()
			var list struct{ Items []Playlist }
			if code := c.do(user, "GET", "/api/playlists/system", "", &list); code != 200 {
				t.Fatal(code)
			}
			return slices.ContainsFunc(list.Items, func(p Playlist) bool { return p.ID == "following" })
		}
		expect := func(what, got string, want ...string) {
			t.Helper()
			if got != strings.Join(want, ",") {
				t.Fatalf("%s: %s, not %v", what, got, want)
			}
		}

		if code := c.do("", "GET", "/api/playlists/following", "", nil); code != 401 {
			t.Fatal("a guest's", code)
		}
		expect("alice follows nobody", songs("alice"))
		if listed("") || listed("alice") {
			t.Fatal("listed without songs")
		}

		exec(`INSERT INTO net.follows(follower_id,followee_id) VALUES($1,$2)`, alice, owner)
		expect("the owner's, newest first", songs("alice"), w.other, w.song)
		expect("bob still follows nobody", songs("bob"))
		if !listed("alice") || listed("bob") || listed("") {
			t.Fatal("listed for the wrong viewer")
		}
		// The game's folders carry it for the account alone.
		tx, err := w.s.DB.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		folders, err := w.s.gamePlaylists(ctx, tx, &User{ID: alice})
		if err != nil {
			t.Fatal(err)
		}
		own := personalGamePlaylists(folders)
		if len(own) != 1 || own[0].ID != "following" || own[0].Title != "By Makers You Follow" || own[0].TitleTranslations["zh"] != "关注谱师的新作" || own[0].Kind != "system" || own[0].Genre == "" {
			t.Fatalf("alice's folders: %+v", own)
		}

		// Someone else's chart is not in it until a player she follows is one of its owners.
		const bobs = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		w.addChart(t, bobs, "Bob's")
		exec(`UPDATE charts SET owner_ids=ARRAY[$1::text],category_flags=1,published_at=now()-interval '1 day' WHERE id=$2`, bob, bobs)
		expect("a chart of someone she does not follow", songs("alice"), w.other, w.song)
		exec(`UPDATE charts SET owner_ids=ARRAY[$1::text,$2::text] WHERE id=$3`, bob, owner, bobs)
		expect("a chart the owner had a part in", songs("alice"), w.other, bobs, w.song)
		// Following both owners lists it once.
		exec(`INSERT INTO net.follows(follower_id,followee_id) VALUES($1,$2)`, alice, bob)
		expect("both owners followed", songs("alice"), w.other, bobs, w.song)
		// A chart taken off show leaves it.
		exec(`UPDATE charts SET status='hidden' WHERE id=$1`, w.other)
		expect("a hidden chart", songs("alice"), bobs, w.song)

		// Twenty at most, the newest ones.
		want := []string{}
		for i := range 21 {
			id := fmt.Sprintf("%032x", i+1)
			w.addChart(t, id, "More")
			exec(`UPDATE charts SET category_flags=1,published_at=now()-make_interval(mins=>$2) WHERE id=$1`, id, i+1)
			want = append(want, id)
		}
		expect("the newest twenty", songs("alice"), want[:20]...)

		exec(`DELETE FROM net.follows WHERE follower_id=$1`, alice)
		expect("alice stopped following", songs("alice"))
	})
}

// websiteWords reads a language file of the website, by its path in web/src.
func websiteWords(t *testing.T, path string, words any) {
	t.Helper()
	data, err := os.ReadFile("../../../web/src/" + path)
	if err == nil {
		err = json.Unmarshal(data, words)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// The game and the website call a system playlist the same in every language of the website.
func TestSystemPlaylistNamesAreTheWebsites(t *testing.T) {
	website := map[string]map[string]string{}
	for language, file := range map[string]string{"en": "en", "ja": "ja", "ko": "ko", "zh": "zh-Hans"} {
		var words struct {
			Playlists struct {
				System map[string]struct{ Name string }
			}
		}
		websiteWords(t, "kit/locales/"+file+".json", &words)
		for id, playlist := range words.Playlists.System {
			if website[id] == nil {
				website[id] = map[string]string{}
			}
			website[id][language] = playlist.Name
		}
	}
	if len(website) != len(systemPlaylists) {
		t.Errorf("the website names %d system playlists, the server has %d", len(website), len(systemPlaylists))
	}
	for _, p := range systemPlaylists {
		if !maps.Equal(p.names, website[p.id]) {
			t.Errorf("%s: %v, the website's %v", p.id, p.names, website[p.id])
		}
	}
}

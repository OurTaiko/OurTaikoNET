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

	"github.com/jackc/pgx/v5/pgxpool"
	"ourtaiko.dev/net/internal/apidoc"
	"ourtaiko.dev/net/internal/web"
)

const (
	matchSong  = "11111111111111111111111111111111"
	otherSong  = "22222222222222222222222222222222"
	matchAlice = "000000000000000000000000000000a1"
	matchBob   = "000000000000000000000000000000b2"
	matchCarol = "000000000000000000000000000000c3"
)

// matchGame is the game of three signed-in players on a server with two songs, the first of
// them with two blocks. It keeps every answer it was given.
type matchGame struct {
	t        *testing.T
	pool     *pgxpool.Pool
	handler  http.Handler
	oni      int64
	easy     int64
	other    int64
	requests atomic.Int64
	mu       sync.Mutex
	answers  []string
}

func newMatchGame(t *testing.T, src *Source) *matchGame {
	t.Helper()
	pool := testDB(t, src)
	ctx := context.Background()
	for id, name := range map[string]string{matchAlice: "Alice", matchBob: "Bob", matchCarol: "Carol"} {
		if _, err := pool.Exec(ctx, `INSERT INTO test_sso_users(id,username,password_hash) VALUES($1,$2,'unused')`, id, name); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO test_sessions(token_hash,user_id,csrf_token,expires_at) VALUES($1,$2,'',now()+interval '1 day')`, web.Hash("game:"+matchToken(id)), id); err != nil {
			t.Fatal(err)
		}
	}
	tja, audio := strings.Repeat("a", 64), strings.Repeat("b", 64)
	if _, err := pool.Exec(ctx, `INSERT INTO charts(id,owner_ids,title,bpm,duration,demo_end,tja_file,audio_file)
 SELECT id,ARRAY[$1],'Song',120,60,10,test_file($2||'.tja','a.tja',$2,1),test_file($3||'.ogg','a.ogg',$3,1) FROM unnest($4::text[]) id`, matchAlice, tja, audio, []string{matchSong, otherSong}); err != nil {
		t.Fatal(err)
	}
	g := &matchGame{t: t, pool: pool, handler: apidoc.Source(t, testServer(t, pool, Config{Source: src}).Handler())}
	if err := pool.QueryRow(ctx, `SELECT test_slot($1,'Oni',9),test_slot($1,'Easy',2),test_slot($2,'Oni',7)`, matchSong, otherSong).Scan(&g.oni, &g.easy, &g.other); err != nil {
		t.Fatal(err)
	}
	return g
}

func matchToken(user string) string { return user + user }

func (g *matchGame) call(user, method, path, key, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	n := g.requests.Add(1)
	r.RemoteAddr = fmt.Sprintf("10.0.%d.%d:1", n>>8&255, n&255)
	if user != "" {
		r.Header.Set("Authorization", "Bearer "+matchToken(user))
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	w := httptest.NewRecorder()
	g.handler.ServeHTTP(w, r)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.answers = append(g.answers, w.Body.String())
	return w
}

// submit sends a play of good 良; match is the field's JSON, "" for a request without it.
func (g *matchGame) submit(user string, block int64, good int, key, match string) (*httptest.ResponseRecorder, Score) {
	body := fmt.Sprintf(`{"difficultyId":%d,"good":%d,"ok":0,"bad":0,"drumroll":0,"max_combo":%d`, block, good, good)
	if match != "" {
		body += `,"match":` + match
	}
	w := g.call(user, "POST", "/api/game/scores", key, body+"}")
	var v Score
	if w.Code < 300 {
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			g.t.Error(err)
		}
	}
	return w, v
}

// play is a new play, which is always kept; linked says whether it was put in its match.
func (g *matchGame) play(user string, block int64, match string, linked bool) Score {
	g.t.Helper()
	w, v := g.submit(user, block, 5, "", match)
	if w.Code != 201 || v.TwoPlayer != linked {
		g.t.Fatalf("%s with %s: %d, linked %v; want %v: %s", user, match, w.Code, v.TwoPlayer, linked, w.Body)
	}
	return v
}

func (g *matchGame) detail(id string) getScoreResponse {
	g.t.Helper()
	w := g.call("", "GET", "/api/scores/"+id, "", "")
	var v getScoreResponse
	if w.Code != 200 {
		g.t.Fatal(w.Code, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		g.t.Fatal(err)
	}
	return v
}

// beside checks that the play's page names partner's score as the other one; "" for none.
func (g *matchGame) beside(id string, seat int, partner string) getScoreResponse {
	g.t.Helper()
	v := g.detail(id)
	if v.Seat == nil || *v.Seat != seat || !v.Score.TwoPlayer {
		g.t.Fatalf("%s sits at %v, not %d", id, v.Seat, seat)
	}
	if partner == "" && v.Partner != nil || partner != "" && (v.Partner == nil || v.Partner.Score.ID != partner || v.Partner.Seat != 3-seat) {
		g.t.Fatalf("%s is beside %+v, not %q", id, v.Partner, partner)
	}
	return v
}

func matchOf(n, seat int) string { return fmt.Sprintf(`{"id":"%032x","seat":%d}`, n, seat) }

func remoteMatchOf(n, seat int) string {
	return fmt.Sprintf(`{"id":"%032x","seat":%d,"remote":true}`, n, seat)
}

func TestTwoPlayerScores(t *testing.T) {
	for _, src := range []*Source{Fanmade, Official} {
		t.Run(src.schema(), func(t *testing.T) {
			g := newMatchGame(t, src)
			// The game sends a match only to a server whose catalog says so.
			if w := g.call("", "GET", "/api/game/catalog", "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"scoreMatchVersion":1`) {
				t.Fatal(w.Code, w.Body)
			}

			// The first score waits for the other; then each names the other. The two may play
			// different blocks of the song.
			alice := g.play(matchAlice, g.oni, matchOf(0xabcdef, 1), true)
			g.beside(alice.ID, 1, "")
			bob := g.play(matchBob, g.easy, matchOf(0xabcdef, 2), true)
			page := g.beside(alice.ID, 1, bob.ID)
			g.beside(bob.ID, 2, alice.ID)
			if p := page.Partner; p.Player.ID != matchBob || p.Player.Nickname != "Bob" || p.Level != 2 || p.Score.Course != "Easy" || p.Score.Good != 5 || !p.Score.IsLatest || p.Score.HasReplay || !p.Score.TwoPlayer {
				t.Fatalf("partner %+v", p)
			}
			// The seats may arrive in the other order.
			second := g.play(matchBob, g.oni, matchOf(2, 2), true)
			first := g.play(matchAlice, g.oni, matchOf(2, 1), true)
			g.beside(first.ID, 1, second.ID)
			g.beside(second.ID, 2, first.ID)

			// A play alone has neither, and answers so.
			single := g.play(matchAlice, g.oni, "", false)
			if v := g.detail(single.ID); v.Seat != nil || v.Partner != nil || v.Score.TwoPlayer {
				t.Fatalf("alone %+v", v)
			}
			// When the partner's files are replaced its score stays, no longer the latest; when it
			// is gone, the play is still a two-player one.
			ctx := context.Background()
			if _, err := g.pool.Exec(ctx, `UPDATE scores SET is_latest=false WHERE id=$1`, bob.ID); err != nil {
				t.Fatal(err)
			}
			if v := g.beside(alice.ID, 1, bob.ID); v.Partner.Score.IsLatest {
				t.Fatal("the partner's score is of replaced files")
			}
			if _, err := g.pool.Exec(ctx, `DELETE FROM scores WHERE id=$1`, second.ID); err != nil {
				t.Fatal(err)
			}
			g.beside(first.ID, 1, "")

			// The match's ID is what lets a score join it: no answer gives it, of any route that
			// answers plays.
			for _, path := range []string{"/api/game/scores", "/api/charts/" + matchSong + "/leaderboard", "/api/replays",
				"/api/users/" + matchAlice + "/scores", "/api/users/" + matchAlice + "/scores?view=all"} {
				if w := g.call(matchAlice, "GET", path, "", ""); w.Code != 200 || path != "/api/replays" && !strings.Contains(w.Body.String(), `"twoPlayer":true`) {
					t.Fatal(path, w.Code, w.Body)
				}
			}
			g.keepsMatches("abcdef", fmt.Sprintf("%032x", 2))
		})
	}
}

// keepsMatches checks that no answer so far gave a match's ID.
func (g *matchGame) keepsMatches(ids ...string) {
	g.t.Helper()
	for _, answer := range g.answers {
		for _, id := range append(ids, "match_id") {
			if strings.Contains(strings.ToLower(answer), id) {
				g.t.Fatal("an answer gives a match's ID:", answer)
			}
		}
	}
}

// Two players on a machine each: as two on one, and said to be so wherever a play is given.
func TestRemoteScores(t *testing.T) {
	for _, src := range []*Source{Fanmade, Official} {
		t.Run(src.schema(), func(t *testing.T) {
			g := newMatchGame(t, src)
			// A game from before this one still finds the version it knows.
			if w := g.call("", "GET", "/api/game/catalog", "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"scoreMatchVersion":1`) || !strings.Contains(w.Body.String(), `"remoteScoreMatchVersion":1`) {
				t.Fatal(w.Code, w.Body)
			}
			play := func(user string, block int64, match string, remote bool) Score {
				t.Helper()
				v := g.play(user, block, match, true)
				if v.Remote != remote {
					t.Fatalf("%s with %s: remote %v", user, match, v.Remote)
				}
				return v
			}
			// beside also says of what kind the play is, on both its scores.
			beside := func(id string, seat int, partner string, remote bool) {
				t.Helper()
				if v := g.beside(id, seat, partner); v.Score.Remote != remote || v.Partner != nil && v.Partner.Score.Remote != remote {
					t.Fatalf("%s is remote %v, its partner %+v; want %v", id, v.Score.Remote, v.Partner, remote)
				}
			}

			// One of the two is enough to know that it was a remote play.
			alice := play(matchAlice, g.oni, remoteMatchOf(0xabcdef, 1), true)
			beside(alice.ID, 1, "", true)
			bob := play(matchBob, g.easy, remoteMatchOf(0xabcdef, 2), true)
			beside(alice.ID, 1, bob.ID, true)
			beside(bob.ID, 2, alice.ID, true)
			// The seats may arrive in the other order.
			second := play(matchBob, g.oni, remoteMatchOf(0xabcde2, 2), true)
			first := play(matchAlice, g.oni, remoteMatchOf(0xabcde2, 1), true)
			beside(first.ID, 1, second.ID, true)
			beside(second.ID, 2, first.ID, true)
			// One machine, by a game that does not know of remote plays and by one that says so.
			here := play(matchAlice, g.oni, matchOf(0xabcde3, 1), false)
			there := play(matchBob, g.oni, fmt.Sprintf(`{"id":"%032x","seat":2,"remote":false}`, 0xabcde3), false)
			beside(here.ID, 1, there.ID, false)
			beside(there.ID, 2, here.ID, false)
			alone := g.play(matchAlice, g.oni, "", false)

			// The rules of what fits are the same, and the two are of the same kind.
			g.play(matchCarol, g.oni, remoteMatchOf(0xabcde2, 1), false) // the seat is taken
			waiting := play(matchAlice, g.oni, remoteMatchOf(0xabcde4, 1), true)
			for _, v := range []Score{
				g.play(matchBob, g.oni, matchOf(0xabcde4, 2), false),          // on one machine
				g.play(matchBob, g.other, remoteMatchOf(0xabcde4, 2), false),  // another song
				g.play(matchAlice, g.easy, remoteMatchOf(0xabcde4, 2), false), // the same player
			} {
				if v.Remote {
					t.Fatalf("a score of no match is remote: %+v", v)
				}
			}
			beside(waiting.ID, 1, "", true)
			play(matchAlice, g.oni, matchOf(0xabcde5, 1), false)
			g.play(matchBob, g.oni, remoteMatchOf(0xabcde5, 2), false) // on two machines

			// Every list says it.
			want := map[string]bool{alice.ID: true, first.ID: true, waiting.ID: true, here.ID: false, alone.ID: false}
			for _, path := range []string{"/api/game/scores", "/api/users/" + matchAlice + "/scores?view=all"} {
				w := g.call(matchAlice, "GET", path, "", "")
				var list struct {
					Items  []Score `json:"items"`
					Scores []Score `json:"scores"`
				}
				if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil {
					t.Fatal(path, w.Code, w.Body)
				}
				found := 0
				for _, v := range append(list.Items, list.Scores...) {
					if remote, asked := want[v.ID]; asked {
						found++
						if v.Remote != remote {
							t.Fatalf("%s: %+v", path, v)
						}
					}
				}
				if found != len(want) {
					t.Fatalf("%s gives %d of the %d plays", path, found, len(want))
				}
			}
			g.keepsMatches("abcde")
		})
	}
}

// A match that is not one, or that the score does not fit, is dropped: never the score.
func TestScoreMatchNeverRefusesAScore(t *testing.T) {
	g := newMatchGame(t, Fanmade)
	id := fmt.Sprintf("%032x", 1)
	for _, match := range []string{
		`null`, `"` + id + `"`, `7`, `true`, `[]`, `{}`,
		`{"id":"` + id + `"}`, `{"seat":1}`, `{"id":null,"seat":1}`, `{"id":7,"seat":1}`,
		`{"id":"` + id + `","seat":"1"}`, `{"id":"` + id + `","seat":1.5}`, `{"id":"` + id + `","seat":0}`, `{"id":"` + id + `","seat":3}`, `{"id":"` + id + `","seat":null}`,
		`{"id":"` + id + `","seat":99999999999999999999}`,
		`{"id":"` + id[1:] + `","seat":1}`, `{"id":"` + id + `0","seat":1}`, `{"id":"` + strings.Repeat("A", 32) + `","seat":1}`, `{"id":"` + strings.Repeat("g", 32) + `","seat":1}`, `{"id":"` + id + `\n","seat":1}`,
		`{"id":"` + id + `","seat":1,"players":2}`,
		`{"id":"` + id + `","seat":1,"remote":"true"}`, `{"id":"` + id + `","seat":1,"remote":1}`, `{"id":"` + id + `","seat":1,"remote":null}`, `{"id":"` + id + `","seat":1,"remote":{}}`,
		`{"id":"` + id + `","remote":true}`, `{"seat":1,"remote":true}`,
	} {
		g.play(matchAlice, g.oni, match, false)
	}
	// A body that is not JSON is still refused, and so is any field beside match.
	if w, _ := g.submit(matchAlice, g.oni, 5, "", `{"id":`); w.Code != 400 {
		t.Fatal(w.Code, w.Body)
	}
	if w, _ := g.submit(matchAlice, g.oni, 5, "", matchOf(1, 1)+`,"seat":1`); w.Code != 400 {
		t.Fatal(w.Code, w.Body)
	}

	alice := g.play(matchAlice, g.oni, matchOf(1, 1), true)
	g.play(matchBob, g.other, matchOf(1, 2), false)  // another song
	g.play(matchBob, g.oni, matchOf(1, 1), false)    // the seat is taken
	g.play(matchAlice, g.easy, matchOf(1, 2), false) // the same player
	g.beside(alice.ID, 1, "")
	bob := g.play(matchBob, g.oni, matchOf(1, 2), true)
	g.play(matchCarol, g.oni, matchOf(1, 1), false) // a third
	g.play(matchCarol, g.oni, matchOf(1, 2), false)
	g.beside(alice.ID, 1, bob.ID)

	// The database keeps a seat to one score, and the two columns together, whoever writes.
	ctx := context.Background()
	for _, set := range []string{
		`match_id=(SELECT match_id FROM scores WHERE id='` + bob.ID + `'),match_seat=2`,
		`match_id=repeat('0',32)`, `match_seat=1`, `match_id=repeat('0',32),match_seat=3`, `match_id='x',match_seat=1`,
		`match_remote=true`, `match_remote=NULL`, `match_id=repeat('0',32),match_seat=1,match_remote=NULL`,
	} {
		if _, err := g.pool.Exec(ctx, `UPDATE scores SET `+set+` WHERE id=(SELECT id FROM scores WHERE match_id IS NULL LIMIT 1)`); err == nil {
			t.Fatal("the database accepted", set)
		}
	}
	// The release before remote plays writes the two columns it knows, beside this one's schema.
	var older string
	if err := g.pool.QueryRow(ctx, `UPDATE scores SET match_id=repeat('0',32),match_seat=1 WHERE id=(SELECT id FROM scores WHERE match_id IS NULL AND user_id=$1 LIMIT 1) RETURNING id`, matchAlice).Scan(&older); err != nil {
		t.Fatal(err)
	}
	if v := g.beside(older, 1, ""); v.Score.Remote {
		t.Fatal("a play on one machine is remote")
	}

	// A 段位 attempt's scores take none.
	body := fmt.Sprintf(`{"courseId":"%032x","verdict":0,"scores":[{"difficultyId":%d,"good":1,"ok":0,"bad":0,"drumroll":0,"max_combo":1,"match":%s}]}`, 9, g.oni, matchOf(3, 1))
	if w := g.call(matchAlice, "POST", "/api/game/dan-results", "dan-attempt-0001", body); w.Code != 400 || !strings.Contains(w.Body.String(), "REQUEST_INVALID") {
		t.Fatal(w.Code, w.Body)
	}
}

// The match is no part of the score a key names: a request is retried with or without it.
func TestScoreMatchRetries(t *testing.T) {
	g := newMatchGame(t, Fanmade)
	retry := func(user, key, match string, want Score, linked bool) {
		t.Helper()
		w, v := g.submit(user, g.oni, 5, key, match)
		if w.Code != 200 || v.ID != want.ID || v.TwoPlayer != linked {
			t.Fatalf("retry with %q: %d, linked %v, want %v: %s", match, w.Code, v.TwoPlayer, linked, w.Body)
		}
	}
	// Kept with its match, sent again without, with the same and with others: nothing changes.
	w, alice := g.submit(matchAlice, g.oni, 5, "match-retry-alice-1", matchOf(1, 1))
	if w.Code != 201 || !alice.TwoPlayer {
		t.Fatal(w.Code, w.Body)
	}
	for _, match := range []string{"", matchOf(1, 1), matchOf(1, 2), matchOf(7, 1), `"no match"`} {
		retry(matchAlice, "match-retry-alice-1", match, alice, true)
	}
	g.beside(alice.ID, 1, "")
	if w, _ = g.submit(matchAlice, g.oni, 6, "match-retry-alice-1", matchOf(1, 1)); w.Code != 409 {
		t.Fatal("another score under the key", w.Code, w.Body)
	}

	// Kept without a match, a retry that names one links it, by the rules of a new score.
	w, bob := g.submit(matchBob, g.oni, 5, "match-retry-bob-01", "")
	if w.Code != 201 || bob.TwoPlayer {
		t.Fatal(w.Code, w.Body)
	}
	carol := g.play(matchCarol, g.other, matchOf(2, 1), true)
	retry(matchBob, "match-retry-bob-01", `7`, bob, false)
	retry(matchBob, "match-retry-bob-01", matchOf(1, 1), bob, false) // Alice's seat
	retry(matchBob, "match-retry-bob-01", matchOf(2, 2), bob, false) // Carol's song
	retry(matchBob, "match-retry-bob-01", matchOf(1, 2), bob, true)
	retry(matchBob, "match-retry-bob-01", "", bob, true)
	g.beside(alice.ID, 1, bob.ID)
	g.beside(bob.ID, 2, alice.ID)
	g.beside(carol.ID, 1, "")
	// The same player's other score, and a third player's, do not fit in on a retry either.
	for user, key := range map[string]string{matchAlice: "match-retry-alice-2", matchCarol: "match-retry-carol-1"} {
		_, late := g.submit(user, g.oni, 5, key, "")
		retry(user, key, matchOf(1, 1), late, false)
		retry(user, key, matchOf(1, 2), late, false)
	}
	_, own := g.submit(matchAlice, g.oni, 5, "match-retry-alice-3", "")
	g.play(matchAlice, g.oni, matchOf(4, 1), true)
	retry(matchAlice, "match-retry-alice-3", matchOf(4, 2), own, false)

	// So does one of two machines; and a play kept as one kind does not become the other.
	_, far := g.submit(matchAlice, g.oni, 5, "match-retry-alice-4", "")
	retry(matchAlice, "match-retry-alice-4", `{"id":"`+fmt.Sprintf("%032x", 5)+`","seat":1,"remote":"yes"}`, far, false)
	retry(matchAlice, "match-retry-alice-4", remoteMatchOf(5, 1), far, true)
	retry(matchAlice, "match-retry-alice-4", matchOf(5, 1), far, true)
	_, late := g.submit(matchBob, g.oni, 5, "match-retry-bob-02", "")
	retry(matchBob, "match-retry-bob-02", matchOf(5, 2), late, false)
	retry(matchBob, "match-retry-bob-02", remoteMatchOf(5, 2), late, true)
	retry(matchBob, "match-retry-bob-01", remoteMatchOf(1, 2), bob, true)
	if a, b := g.beside(far.ID, 1, late.ID), g.beside(bob.ID, 2, alice.ID); !a.Score.Remote || !a.Partner.Score.Remote || b.Score.Remote || b.Partner.Score.Remote {
		t.Fatalf("remote %+v, on one machine %+v", a.Score, b.Score)
	}

	// The digest is the score's alone.
	var digests int
	if err := g.pool.QueryRow(context.Background(), `SELECT count(DISTINCT payload_digest) FROM scores WHERE id=ANY($1)`, []string{alice.ID, bob.ID}).Scan(&digests); err != nil || digests != 1 {
		t.Fatal("the match is in the digest", digests, err)
	}
}

// Scores of one match that arrive at once see each other: two that fit are both linked, and of
// those that do not fit together one is.
func TestScoreMatchTogether(t *testing.T) {
	g := newMatchGame(t, Fanmade)
	type sent struct {
		user   string
		block  int64
		seat   int
		remote bool
	}
	together := func(match int, plays ...sent) []Score {
		t.Helper()
		start, kept := make(chan struct{}), make([]Score, len(plays))
		var wg sync.WaitGroup
		for i, p := range plays {
			wg.Add(1)
			go func() {
				defer wg.Done()
				says := matchOf(match, p.seat)
				if p.remote {
					says = remoteMatchOf(match, p.seat)
				}
				<-start
				w, v := g.submit(p.user, p.block, 5, fmt.Sprintf("match-together-%d-%d", match, i), says)
				if w.Code != 201 {
					t.Errorf("match %d: %d %s", match, w.Code, w.Body)
				}
				kept[i] = v
			}()
		}
		close(start)
		wg.Wait()
		if t.Failed() {
			t.FailNow()
		}
		return kept
	}
	linked := func(scores []Score) (n int) {
		for _, v := range scores {
			if v.TwoPlayer {
				n++
			}
		}
		return n
	}
	for i := range 10 {
		pair := together(100+i, sent{matchAlice, g.oni, 1, i%2 == 1}, sent{matchBob, g.easy, 2, i%2 == 1})
		if linked(pair) != 2 {
			t.Fatalf("round %d: %d of the pair linked", i, linked(pair))
		}
		g.beside(pair[0].ID, 1, pair[1].ID)
		g.beside(pair[1].ID, 2, pair[0].ID)
		for name, plays := range map[string][]sent{
			"one seat":   {{matchAlice, g.oni, 1, false}, {matchBob, g.oni, 1, false}},
			"two songs":  {{matchAlice, g.oni, 1, false}, {matchBob, g.other, 2, false}},
			"one player": {{matchAlice, g.oni, 1, false}, {matchAlice, g.oni, 2, false}},
			"mixed":      {{matchAlice, g.oni, 1, false}, {matchBob, g.oni, 2, true}},
		} {
			if n := linked(together(1000+100*i+len(name)*10, plays...)); n != 1 {
				t.Fatalf("round %d, %s: %d linked", i, name, n)
			}
		}
		if n := linked(together(5000+i, sent{matchAlice, g.oni, 1, true}, sent{matchBob, g.oni, 2, true}, sent{matchCarol, g.oni, 1, true})); n != 2 {
			t.Fatalf("round %d: %d of three linked", i, n)
		}
	}
}

func TestTwoPlayerFilter(t *testing.T) {
	g := newMatchGame(t, Fanmade)
	list := func(query string) (ids []string, total int) {
		t.Helper()
		w := g.call("", "GET", "/api/users/"+matchAlice+"/scores"+query, "", "")
		var page listUserScoresResponse
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil {
			t.Fatal(query, w.Code, w.Body)
		}
		for _, item := range page.Items {
			ids = append(ids, item.ID)
		}
		return ids, page.Total
	}
	expect := func(query string, want ...string) {
		t.Helper()
		if ids, total := list(query); total != len(want) || strings.Join(ids, " ") != strings.Join(want, " ") {
			t.Fatalf("%s: %v of %d, want %v", query, ids, total, want)
		}
	}
	_, alone := g.submit(matchAlice, g.oni, 9, "", "")
	_, easy := g.submit(matchAlice, g.easy, 3, "", "")
	// On two machines it is a two-player play as on one.
	_, pair := g.submit(matchAlice, g.oni, 5, "", remoteMatchOf(1, 1))
	expect("?view=all", pair.ID, easy.ID, alone.ID)
	expect("?view=all&twoPlayer=true", pair.ID)
	expect("?view=all&twoPlayer=false", easy.ID, alone.ID)
	// The best view gives the best of the plays that are left, as with a course.
	expect("", alone.ID, easy.ID)
	expect("?twoPlayer=true", pair.ID)
	expect("?twoPlayer=false", alone.ID, easy.ID)
	expect(fmt.Sprintf("?twoPlayer=true&difficultyId=%d", g.easy))
	if ids, total := list("?view=all&twoPlayer=false&page=2"); len(ids) != 0 || total != 2 {
		t.Fatal("past the last page", ids, total)
	}
	if w := g.call("", "GET", "/api/users/"+matchAlice+"/scores?twoPlayer=1", "", ""); w.Code != 400 || !strings.Contains(w.Body.String(), "QUERY_INVALID") {
		t.Fatal(w.Code, w.Body)
	}
}

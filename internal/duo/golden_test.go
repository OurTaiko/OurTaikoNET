package duo

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	pb "ourtaiko.dev/net/internal/duo/duopb"
)

// What the service Duo says, message for message, in whole rooms. Games already released go by
// it: a change of testdata/*.golden is a change of what they are told.

var update = flag.Bool("update", false, "write testdata/*.golden anew")

// tape writes down what the players of a world do and everything each stream is sent for it.
type tape struct {
	*world
	out   bytes.Buffer
	users []*user
	// heard is how much of each connection is on the tape already, streams their names, and
	// ended those whose end is there.
	heard   map[*fakeConn]int
	streams map[*fakeConn]string
	ended   map[*fakeConn]bool
}

func newTape(t *testing.T) *tape {
	t.Helper()
	w := newWorld(t)
	w.m.deps.Hex = func(n int) string { w.ids++; return fmt.Sprintf("%0*x", 2*n, w.ids) }
	return &tape{world: w, heard: map[*fakeConn]int{}, streams: map[*fakeConn]string{}, ended: map[*fakeConn]bool{}}
}

func line(m proto.Message) string {
	raw, err := protojson.Marshal(m)
	if err != nil {
		panic(err)
	}
	// protojson puts spaces in at random.
	var out bytes.Buffer
	if err = json.Compact(&out, raw); err != nil {
		panic(err)
	}
	return out.String()
}

// listen writes down what a player's connection has been sent since.
func (r *tape) listen(u *user) {
	c := u.conn
	name, known := r.streams[c]
	if !known {
		name = fmt.Sprintf("%d.%d", u.n, len(r.streams)+1)
		r.streams[c] = name
	}
	for _, m := range c.messages[r.heard[c]:] {
		fmt.Fprintf(&r.out, "%s < %s\n", name, line(m))
	}
	r.heard[c] = len(c.messages)
	if c.closed != nil && !r.ended[c] {
		fmt.Fprintf(&r.out, "%s < closed %s\n", name, line(c.closed))
		r.ended[c] = true
	}
}

func (r *tape) hear() {
	for _, u := range r.users {
		r.listen(u)
	}
}

func (r *tape) did(format string, args ...any) { fmt.Fprintf(&r.out, "\n"+format+"\n", args...) }

func (r *tape) joins(n int, join *pb.Join) *user {
	r.t.Helper()
	r.did("%d joins %s", n, line(join))
	conn := &fakeConn{}
	place, err := r.m.Join(account(n), join, conn)
	if err != nil {
		fmt.Fprintf(&r.out, "refused: %v\n", err)
		r.hear()
		return nil
	}
	u := &user{r.world, n, place, conn}
	r.users = append(r.users, u)
	r.hear()
	return u
}

// resumes brings a player back on a stream of their own; the old one is listened to still.
func (r *tape) resumes(u *user, match string, have uint32) *user {
	r.t.Helper()
	token := each(u.conn, (*pb.ServerMessage).GetWelcome)[0].ResumeToken
	return r.joins(u.n, &pb.Join{Target: &pb.Join_Resume{Resume: &pb.Resume{Token: token, MatchId: match, HaveBatch: have}}})
}

func (r *tape) says(u *user, kinds ...any) {
	for _, kind := range kinds {
		r.did("%d says %s", u.n, line(message(kind)))
		if err := u.try(kind); err != nil {
			fmt.Fprintf(&r.out, "refused: %v\n", err)
		}
		r.hear()
	}
}

func (r *tape) drops(u *user) {
	r.did("%d's line is lost", u.n)
	u.drop()
	r.hear()
}

func (r *tape) waits(d time.Duration) {
	r.did("%s later", d)
	r.advance(d)
	r.hear()
}

func (r *tape) drains(on bool) {
	r.did("draining: %v", on)
	r.m.Drain(on)
	r.hear()
}

func (r *tape) round(u *user) int32 { return u.room().Round }

// loads takes two in SELECT to STARTING.
func (r *tape) loads(a, b, chooser *user) (round int32, match string) {
	r.says(chooser, pick(r.round(a), songA))
	round = r.round(a)
	r.says(a, readied(round))
	r.says(b, readied(round))
	r.says(a, preparedFor(round))
	r.says(b, preparedFor(round))
	r.says(b, loadedFor(round))
	r.says(a, loadedFor(round))
	return round, a.room().MatchId
}

func (r *tape) starts(a, b, chooser *user) (match string) {
	round, match := r.loads(a, b, chooser)
	r.says(b, &pb.StartAnswer{Round: round, MatchId: match, Ok: true})
	r.says(a, &pb.StartAnswer{Round: round, MatchId: match, Ok: true})
	return match
}

func TestWhatTheGamesAreTold(t *testing.T) {
	for name, play := range map[string]func(r *tape){
		// Two songs one after another, all as it should be, and then goodbye.
		"two-songs": func(r *tape) {
			a := r.joins(1, private())
			b := r.joins(2, byCode(a.room().Code))
			r.says(b, pick(1, songA))
			r.says(a, &pb.PickSong{Round: 1, Source: "fanmade", ChartId: "none"}, pick(1, songB), &pb.UnpickSong{Round: 2})
			match := r.starts(a, b, a)
			for n := uint32(1); n <= 3; n++ {
				r.says(a, batch(match, n))
				r.says(b, batch(match, n))
			}
			r.says(a, batch(match, 5), batch(match, 2), finished(match, 4), batch(match, 4))
			r.says(b, finished(match, 3))
			r.says(a, &pb.Again{Round: r.round(a), Ready: true})
			r.says(b, &pb.Again{Round: r.round(a), Ready: true})
			match = r.starts(a, b, b)
			r.says(b, batch(match, 1), finished(match, 1))
			r.says(a, batch(match, 1), finished(match, 1), finished(match, 1))
			r.says(b, &pb.Leave{})
		},
		// Lines lost in every phase, and taken up again.
		"lost-lines": func(r *tape) {
			a := r.joins(1, private())
			r.drops(a)
			a = r.resumes(a, "", 0)
			b := r.joins(2, byCode(a.room().Code))
			r.drops(b)
			b = r.resumes(b, "", 0)
			r.says(a, pick(1, songA))
			r.says(a, readied(2))
			r.drops(a)
			r.says(b, readied(2))
			a = r.resumes(a, "", 0)
			r.says(a, preparedFor(2))
			r.says(b, preparedFor(2), loadedFor(2))
			r.drops(b)
			r.says(a, loadedFor(2))
			b = r.resumes(b, "", 0)
			match := a.room().MatchId
			r.drops(a)
			r.says(b, &pb.StartAnswer{Round: 2, MatchId: match, Ok: true}, batch(match, 1))
			a = r.resumes(a, "", 0)
			r.says(a, &pb.StartAnswer{Round: 2, MatchId: match, Ok: true}, batch(match, 1))
			r.drops(a)
			r.says(b, batch(match, 2), batch(match, 3))
			r.waits(14 * time.Second)
			a = r.resumes(a, match, 1)
			r.says(b, finished(match, 3))
			// The old stream seems open still.
			a = r.resumes(a, match, 2)
			r.says(a, batch(match, 2), finished(match, 2))
			r.drops(b)
			b = r.resumes(b, match, 1)
			r.says(b, finished(match, 3))
			r.drops(b)
			r.says(a, &pb.Again{Round: 2, Ready: true}, &pb.Leave{})
			b = r.resumes(b, match, 2)
			r.says(b, &pb.Again{Round: 2, Ready: true})
		},
		// Whoever stays plays on; nobody comes back after too long.
		"left-in-the-middle": func(r *tape) {
			a := r.joins(1, private())
			b := r.joins(2, byCode(a.room().Code))
			match := r.starts(a, b, a)
			r.says(a, batch(match, 1))
			r.says(b, batch(match, 1), &pb.AbandonPlay{MatchId: match})
			r.says(a, batch(match, 2), finished(match, 2))
			r.says(a, &pb.Again{Round: r.round(a), Ready: true})
			r.says(b, &pb.Again{Round: r.round(a), Ready: true})
			match = r.starts(a, b, a)
			r.says(b, batch(match, 1), &pb.Leave{})
			r.says(a, batch(match, 1), finished(match, 1), &pb.Again{Round: r.round(a), Ready: true})

			a, b = r.joins(1, quick()), r.joins(2, quick())
			match = r.starts(a, b, a)
			r.says(a, finished(match, 0), &pb.Leave{})
			r.says(b, finished(match, 0), &pb.Leave{})

			a, b = r.joins(1, quick()), r.joins(2, quick())
			r.starts(a, b, a)
			r.drops(b)
			r.waits(15 * time.Second)
			r.resumes(b, "", 0)
			r.waits(DefaultTimings.MaxPlay)

			// Before the play it ends the room for both.
			a, b = r.joins(1, quick()), r.joins(2, quick())
			r.loads(a, b, a)
			r.says(a, &pb.Leave{})
		},
		// Rounds that fall back to SETUP before they are played.
		"void-starts": func(r *tape) {
			a := r.joins(1, private())
			b := r.joins(2, byCode(a.room().Code))
			round, match := r.loads(a, b, a)
			r.says(a, &pb.StartAnswer{Round: round, MatchId: match, Ok: true}, batch(match, 1))
			r.says(b, &pb.StartAnswer{Round: round, MatchId: match})
			r.says(a, batch(match, 2))
			again := func() (int32, string) {
				round := r.round(a)
				for _, u := range []*user{a, b} {
					r.says(u, &pb.SetSetup{Round: round, Ready: true})
				}
				for _, u := range []*user{a, b} {
					r.says(u, preparedFor(round))
				}
				for _, u := range []*user{a, b} {
					r.says(u, loadedFor(round))
				}
				return round, a.room().MatchId
			}
			round, match = again()
			r.says(b, &pb.StartAnswer{Round: round, MatchId: match, Ok: true})
			r.waits(DefaultTimings.StartAnswer)
			_, match = again()
			r.says(a, &pb.AbandonPlay{MatchId: match})
			round = r.round(a)
			r.says(a, readied(round))
			r.says(b, readied(round), &pb.Prepared{Round: round, Error: "404"})
			round = r.round(a)
			r.says(a, readied(round))
			r.says(b, readied(round), preparedFor(round))
			r.says(a, &pb.Prepared{Round: round, Ok: true, AudioHash: "another"})
			round = r.round(a)
			r.says(a, readied(round), &pb.SetSetup{Round: round}, readied(round))
			r.says(b, readied(round), loadedFor(round), preparedFor(round))
			r.says(a, preparedFor(round), &pb.Loaded{Round: round, Ok: true, Digest_1P: "one"}, loadedFor(round))
			r.says(b, &pb.Loaded{Round: round, Ok: true, Digest_1P: "one", Digest_2P: "three"})
			round = r.round(a)
			r.says(a, readied(round))
			r.says(b, readied(round), preparedFor(round))
			r.waits(DefaultTimings.Loading)
			r.waits(DefaultTimings.Idle)
		},
		// Players who go to others, come back as if for the first time, or are turned away.
		"other-partners": func(r *tape) {
			a := r.joins(1, private())
			code := byCode(a.room().Code)
			r.joins(1, code)
			r.joins(3, byCode("99999"))
			b := r.joins(2, code)
			r.joins(3, code)
			r.says(b, &pb.Leave{})
			a = r.joins(1, private())
			code = byCode(a.room().Code)
			c := r.joins(3, code)
			r.starts(a, c, a)
			r.drops(c)
			c = r.joins(3, code)
			r.says(c, private())
			// Both took a quick match while the other was away: they are brought together.
			a = r.joins(1, quick())
			r.drops(a)
			b = r.joins(2, quick())
			a = r.resumes(a, "", 0)
			a = r.joins(1, quick())
			r.says(b, pick(1, songA), readied(2))
			b = r.joins(2, quick())
			other := quick()
			other.Rules = 2
			r.joins(3, other)
			r.joins(4, &pb.Join{Protocol: 1, Rules: 1})
			r.joins(4, &pb.Join{Protocol: 9, Rules: 1, Target: quick().Target})
			r.waits(DefaultTimings.Idle)
		},
		"draining": func(r *tape) {
			a := r.joins(1, private())
			b := r.joins(2, byCode(a.room().Code))
			r.joins(3, quick())
			match := r.starts(a, b, a)
			r.drains(true)
			r.joins(4, quick())
			r.says(a, finished(match, 0))
			r.says(b, finished(match, 0), &pb.Again{Round: 2, Ready: true})
			r.says(a, &pb.Again{Round: 2, Ready: true})
			r.drains(false)
			r.says(b, pick(2, songA))
			r.drains(true)
			r.says(a, readied(3))
			r.says(b, readied(3), &pb.UnpickSong{Round: 3}, pick(3, songA))
			r.did("the server stops")
			r.m.Close()
			r.hear()
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newTape(t)
			play(r)
			fmt.Fprintf(&r.out, "\nleft: %d rooms, %d places, %d timers\n", len(r.m.rooms), len(r.m.places), len(r.clock.timers))
			file := filepath.Join("testdata", name+".golden")
			if *update {
				if err := os.WriteFile(file, r.out.Bytes(), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			got, old := strings.Split(r.out.String(), "\n"), strings.Split(string(want), "\n")
			for i := range got {
				if i >= len(old) || got[i] != old[i] {
					t.Fatalf("%s:%d: the games were told\n%s\nand are told now\n%s", file, i+1, strings.Join(old[min(i, len(old)):min(i+1, len(old))], ""), got[i])
				}
			}
			if len(got) != len(old) {
				t.Fatalf("%s goes on after line %d", file, len(got))
			}
		})
	}
}

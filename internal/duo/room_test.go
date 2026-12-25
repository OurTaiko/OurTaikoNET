package duo

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	pb "ourtaiko.dev/net/internal/duo/duopb"
	"ourtaiko.dev/net/internal/multiplay"
)

/* ---------- finding one another ---------- */

func TestARoomNumberBringsTwoTogether(t *testing.T) {
	w := newWorld(t)
	a := w.join(1, private())
	a.phase(pb.Phase_WAITING)
	code := a.room().Code
	if len(code) != 5 || a.welcome().Seat != pb.Seat_SEAT_1P || a.welcome().ReconnectMs != 15000 {
		t.Fatalf("room %q, welcome %v", code, a.welcome())
	}
	w.refusedJoin(2, byCode("99999"), "ROOM_NOT_FOUND")
	w.refusedJoin(2, byCode(""), "ROOM_NOT_FOUND")
	w.refusedJoin(1, byCode(code), "SAME_ACCOUNT")
	other := byCode(code)
	other.Rules = 2
	w.refusedJoin(2, other, "RULES_MISMATCH")

	b := w.join(2, byCode(code))
	if r := a.room(); r.Phase != pb.Phase_SELECT || r.Chooser != pb.Seat_SEAT_1P || len(r.Members) != 2 || b.welcome().Seat != pb.Seat_SEAT_2P {
		t.Fatalf("the pair: %v; %v", r, b.welcome())
	}
	w.refusedJoin(3, byCode(code), "ROOM_FULL")
}

func TestAJoinThatCannotBeIsRefused(t *testing.T) {
	w := newWorld(t)
	old := private()
	old.Protocol = Protocol + 1
	w.refusedJoin(1, old, "UPDATE_REQUIRED")
	old = private()
	old.Rules = 0
	w.refusedJoin(1, old, "PROTOCOL_ERROR")
	w.refusedJoin(1, &pb.Join{Protocol: 1, Rules: 1}, "PROTOCOL_ERROR")
	w.refusedJoin(1, &pb.Join{Target: &pb.Join_Resume{Resume: &pb.Resume{Token: "none"}}}, "RESUME_REFUSED")
	if len(w.m.rooms) != 0 {
		t.Fatal("a refused join left a room")
	}
}

func TestQuickMatchPairsTheSameRulesAndAnotherAccountTheOldestFirst(t *testing.T) {
	w := newWorld(t)
	other := quick()
	other.Rules = 2
	odd := w.join(1, other)
	first, second := w.join(2, quick()), w.join(3, quick())
	// The one who waited longest gets the newcomer; two who both wait were paired already.
	if first.room().Phase != pb.Phase_SELECT || second.welcome().Seat != pb.Seat_SEAT_2P || first.room().Code != "" {
		t.Fatalf("%v", first.room())
	}
	odd.phase(pb.Phase_WAITING)

	// The same account does not play itself: it waits anew, and the old stream is told.
	fourth := w.join(4, quick())
	again := w.join(4, quick())
	fourth.closedWith("REPLACED")
	again.phase(pb.Phase_WAITING)

	// Who has dropped is passed over while the place is kept.
	again.drop()
	fifth := w.join(5, quick())
	fifth.phase(pb.Phase_WAITING)
	w.join(6, quick())
	fifth.phase(pb.Phase_SELECT)
}

// Whoever's word comes first decides: a cancel before the pairing leaves nobody to pair with,
// and one after it leaves the room, whose other player is told.
func TestCancellingAtTheMomentOfPairing(t *testing.T) {
	w := newWorld(t)
	a := w.join(1, quick())
	a.say(&pb.Leave{})
	a.closedWith("LEFT")
	b := w.join(2, quick())
	b.phase(pb.Phase_WAITING)

	c := w.join(3, quick())
	b.say(&pb.Leave{})
	b.phase(pb.Phase_SELECT)
	b.closedWith("LEFT")
	c.closedWith("PARTNER_LEFT")
	if len(w.m.rooms)+len(w.m.places)+len(w.m.tokens)+len(w.m.queue)+len(w.clock.timers) != 0 {
		t.Fatalf("something is left: %+v", w.m)
	}
}

func TestARoomNobodyUsesIsClosed(t *testing.T) {
	w := newWorld(t)
	a := w.join(1, private())
	w.advance(DefaultTimings.Idle - time.Second)
	b := w.join(2, byCode(a.room().Code))
	w.advance(DefaultTimings.Idle - time.Second)
	a.phase(pb.Phase_SELECT)
	a.say(pick(1, songA))
	w.advance(DefaultTimings.Idle - time.Second)
	b.phase(pb.Phase_SETUP)
	w.advance(time.Second)
	a.closedWith("IDLE")
	b.closedWith("IDLE")
	w.refusedJoin(3, byCode(a.room().Code), "ROOM_NOT_FOUND")
}

func TestNoMoreRoomsThanTheServerHolds(t *testing.T) {
	w := newWorld(t)
	for range MaxRooms {
		w.m.rooms[&Room{}] = struct{}{}
	}
	if _, err := w.m.Join(account(1), quick(), &fakeConn{}); !errors.Is(err, ErrServerFull) {
		t.Fatalf("got %v", err)
	}
}

/* ---------- the song and who picks it ---------- */

func TestTheChooserPicksAndTakesBack(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	b.say(pick(1, songA))
	b.phase(pb.Phase_SELECT)
	if !slices.Equal(b.conn.notices(), []string{"NOT_CHOOSER"}) || len(a.conn.notices()) != 0 {
		t.Fatalf("notices %v and %v", b.conn.notices(), a.conn.notices())
	}
	a.say(&pb.PickSong{Round: 1, Source: "fanmade", ChartId: "none"})
	a.phase(pb.Phase_SELECT)
	w.catalog.err = errors.New("the site is down")
	a.say(pick(1, songA))
	w.catalog.err = nil
	if !slices.Equal(a.conn.notices(), []string{"SONG_UNAVAILABLE", "SONG_UNAVAILABLE"}) {
		t.Fatalf("notices %v", a.conn.notices())
	}
	w.refused(a.try(&pb.PickSong{Round: 1}), "PROTOCOL_ERROR")

	a.say(pick(1, songA))
	if r := b.room(); r.Phase != pb.Phase_SETUP || r.Round != 2 || r.Song.Title != "Alpha" || string(r.Song.ChartJson) != string(songA.ChartJSON) {
		t.Fatalf("%v", r)
	}
	b.say(readied(2))
	a.say(&pb.UnpickSong{Round: 2})
	if r := b.room(); r.Phase != pb.Phase_SELECT || r.Round != 2 || r.Song != nil || b.me().Ready || b.me().Setup != nil {
		t.Fatalf("after taking the song back: %v", r)
	}
	// Every song locked in is a new round, the same song too.
	a.say(pick(2, songA))
	if r := b.room(); r.Phase != pb.Phase_SETUP || r.Round != 3 {
		t.Fatalf("%v", r)
	}
}

func TestAPickStillBeingLookedUpGivesWayToWhatCameAfterIt(t *testing.T) {
	w := newWorld(t)
	a, _ := w.pair()
	w.hold = true
	a.say(pick(1, songA))
	a.say(pick(1, songB))
	w.settle()
	if r := a.room(); r.Song.GetTitle() != "Beta" || r.Round != 2 {
		t.Fatalf("%v", r)
	}
	a.say(&pb.UnpickSong{Round: 2})
	a.say(pick(2, songA))
	a.say(&pb.UnpickSong{Round: 2})
	w.settle()
	a.phase(pb.Phase_SELECT)
	// The room may be gone by the time the answer comes.
	a.say(pick(2, songA))
	a.say(&pb.Leave{})
	w.settle()
}

// slowSongs answers only when the question is taken back.
type slowSongs struct{ asked chan string }

func (c slowSongs) Get(ctx context.Context, source, chartID string) (*multiplay.Song, error) {
	c.asked <- chartID
	<-ctx.Done()
	return nil, ctx.Err()
}

// A pick replaced or taken back is not waited for, and a room asks one question at a time.
func TestOnlyTheLastPickIsLookedUp(t *testing.T) {
	w := newWorld(t)
	a, _ := w.pair()
	songs := slowSongs{make(chan string, 10)}
	w.m.deps.Catalog = songs
	running := make(chan struct{}, 10)
	w.m.deps.Go = func(f func()) {
		running <- struct{}{}
		go func() { f(); <-running }()
	}
	a.say(pick(1, songA))
	if id := <-songs.asked; id != songA.ChartID {
		t.Fatal(id)
	}
	a.say(pick(1, songA))
	a.say(pick(1, songB))
	if id := <-songs.asked; id != songB.ChartID || len(running) != 1 {
		t.Fatalf("%s, %d questions at once", id, len(running))
	}
	idle := func(after string) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); len(running) > 0; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("still looking up after %s", after)
			}
		}
	}
	a.say(&pb.UnpickSong{Round: 1})
	idle("the pick was taken back")
	a.say(pick(1, songA))
	<-songs.asked
	a.say(&pb.Leave{})
	idle("the room closed")
	if len(songs.asked) != 0 {
		t.Fatal("asked more often than picked")
	}
}

func TestOnlyASongBothFinishedPassesTheTurn(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	turn := func(want pb.Seat, completed int32) {
		t.Helper()
		if r := a.room(); r.Chooser != want || r.Completed != completed {
			t.Fatalf("it is %v's turn after %d songs, want %v after %d", r.Chooser, r.Completed, want, completed)
		}
	}
	again := func() {
		t.Helper()
		round := a.room().Round
		a.say(&pb.Again{Round: round, Ready: true})
		a.phase(pb.Phase_RESULT)
		b.say(&pb.Again{Round: round, Ready: true})
		a.phase(pb.Phase_SELECT)
	}
	seen := map[string]bool{}
	for i, next := range []pb.Seat{pb.Seat_SEAT_2P, pb.Seat_SEAT_1P, pb.Seat_SEAT_2P} {
		match := w.playing(a, b)
		if seen[match] {
			t.Fatal("a match id was used twice")
		}
		seen[match] = true
		a.say(finished(match, 0))
		b.say(finished(match, 0))
		a.phase(pb.Phase_RESULT)
		turn(next, int32(i+1))
		again()
		if r := a.room(); r.Chooser != next || r.MatchId != "" || r.Song != nil || a.me().Finished || a.me().Again || a.me().Setup != nil {
			t.Fatalf("the next song begins with %v", r)
		}
	}
	// A failed load, a lost start and a play one gave up leave the turn where it is.
	round := w.ready(a, b)
	a.say(&pb.Prepared{Round: round})
	turn(pb.Seat_SEAT_2P, 3)
	b.say(&pb.UnpickSong{Round: round + 1})
	match := w.playing(a, b)
	a.say(finished(match, 0))
	b.say(&pb.AbandonPlay{MatchId: match})
	a.phase(pb.Phase_RESULT)
	turn(pb.Seat_SEAT_2P, 3)
	again()
	match = w.playing(a, b)
	a.say(&pb.AbandonPlay{MatchId: match})
	b.say(&pb.AbandonPlay{MatchId: match})
	turn(pb.Seat_SEAT_2P, 3)
	again()
}

/* ---------- getting ready ---------- */

func TestReadyMayBeTakenBackAndStandsWithTheLastSetup(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	a.say(pick(1, songA))
	w.refused(a.try(&pb.SetSetup{Round: 2, Ready: true}), "PROTOCOL_ERROR")
	for _, bad := range []*pb.Setup{{}, {Course: "Ura", Side: "single", ChartHash: "h"}, {Course: "Oni", Side: "p3", ChartHash: "h"}, {Course: "Oni", Side: "p1"}} {
		w.refused(a.try(&pb.SetSetup{Round: 2, Setup: bad}), "PROTOCOL_ERROR")
	}
	a.say(readied(2))
	a.say(&pb.SetSetup{Round: 2, Ready: false})
	b.say(readied(2))
	a.phase(pb.Phase_SETUP)
	if a.me().Ready || a.me().Setup.GetCourse() != "Oni" {
		t.Fatalf("%v", a.me())
	}
	a.say(&pb.SetSetup{Round: 2, Setup: setup("Hard"), Ready: true})
	a.phase(pb.Phase_LOADING)
	a.say(&pb.SetSetup{Round: 2, Setup: setup("Easy")})
	a.phase(pb.Phase_LOADING)
	if a.me().Setup.Course != "Hard" {
		t.Fatal("a setup changed after both were ready")
	}
}

// What says nothing new is not sent to everyone, and what the server does not know is not kept.
func TestTheRoomSaysOnlyWhatIsNewAndKnown(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	a.say(pick(1, songA))
	junk := protowire.AppendBytes(protowire.AppendTag(nil, 99, protowire.BytesType), make([]byte, 1000))
	odd := &pb.SetSetup{Round: 2, Setup: setup("Oni")}
	odd.Setup.ProtoReflect().SetUnknown(junk)
	a.say(odd)
	snapshots := func() int { return len(each(b.conn, (*pb.ServerMessage).GetRoom)) }
	n := snapshots()
	a.say(odd)
	a.say(&pb.SetSetup{Round: 2, Setup: setup("Oni")})
	a.say(&pb.SetSetup{Round: 2})
	if snapshots() != n {
		t.Fatalf("%d snapshots of nothing", snapshots()-n)
	}
	a.say(readied(2))
	b.say(readied(2))
	prepared, loaded, end := preparedFor(2), loadedFor(2), finished("", 0)
	prepared.Error = "kept by nobody"
	for _, m := range []proto.Message{prepared, loaded, end, end.Stats} {
		m.ProtoReflect().SetUnknown(junk)
	}
	a.say(prepared)
	b.say(preparedFor(2))
	a.say(loaded)
	b.say(loadedFor(2))
	match := a.room().MatchId
	for _, u := range []*user{a, b} {
		u.say(&pb.StartAnswer{Round: 2, MatchId: match, Ok: true})
	}
	end.MatchId = match
	a.say(end)
	b.say(finished(match, 0))
	self := a.place.self
	for _, m := range []proto.Message{self.setup, self.prepared, self.loaded, self.play.finish} {
		if proto.Size(m) > 500 {
			t.Errorf("%T holds %d bytes", m, proto.Size(m))
		}
	}
	for _, m := range b.conn.messages {
		if proto.Size(m) > 1000 {
			t.Errorf("the partner was sent %d bytes", proto.Size(m))
		}
	}
	a.say(&pb.Again{Round: 2, Ready: true})
	n = snapshots()
	a.say(&pb.Again{Round: 2, Ready: true})
	if snapshots() != n {
		t.Fatal("a wish said twice was sent twice")
	}
}

func TestLoadingPassesOnWhatEachPreparedAndComparesSeatBySeat(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	round := w.ready(a, b)
	w.refused(a.try(loadedFor(round)), "PROTOCOL_ERROR")
	a.say(preparedFor(round))
	if m := b.room().Members[0]; !m.Prepared || !slices.Equal(m.Flipped, []int32{1, 4}) {
		t.Fatalf("the partner sees %v", m)
	}
	b.say(preparedFor(round))
	a.say(loadedFor(round))
	// The same two digests the wrong way round are not the same charts.
	crossed := loadedFor(round)
	crossed.Digest_1P, crossed.Digest_2P = crossed.Digest_2P, crossed.Digest_1P
	b.say(crossed)
	if r := a.room(); r.Phase != pb.Phase_SETUP || r.Round != round+1 || a.me().Ready || a.me().Prepared || a.me().Loaded || a.me().Setup == nil {
		t.Fatalf("%v", r)
	}
	if !slices.Equal(a.conn.notices(), []string{"CHART_MISMATCH"}) || !slices.Equal(b.conn.notices(), []string{"CHART_MISMATCH"}) {
		t.Fatalf("notices %v and %v", a.conn.notices(), b.conn.notices())
	}
}

func TestWhatEndsALoading(t *testing.T) {
	for _, test := range []struct {
		name, code string
		seat       pb.Seat
		do         func(w *world, a, b *user, round int32)
	}{
		{"other audio", "AUDIO_MISMATCH", 0, func(w *world, a, b *user, round int32) {
			a.say(preparedFor(round))
			b.say(&pb.Prepared{Round: round, Ok: true, AudioHash: "another"})
		}},
		// "*" agrees with everything on a development server only.
		{"any audio", "AUDIO_MISMATCH", 0, func(w *world, a, b *user, round int32) {
			a.say(preparedFor(round))
			b.say(&pb.Prepared{Round: round, Ok: true, AudioHash: "*"})
		}},
		{"no download", "LOAD_FAILED", pb.Seat_SEAT_2P, func(w *world, a, b *user, round int32) {
			b.say(&pb.Prepared{Round: round, Error: "404"})
		}},
		{"no chart", "LOAD_FAILED", pb.Seat_SEAT_1P, func(w *world, a, b *user, round int32) {
			a.say(preparedFor(round))
			b.say(preparedFor(round))
			a.say(&pb.Loaded{Round: round})
		}},
		{"too slow", "LOAD_TIMEOUT", pb.Seat_SEAT_2P, func(w *world, a, b *user, round int32) {
			a.say(preparedFor(round))
			b.say(preparedFor(round))
			a.say(loadedFor(round))
			w.advance(DefaultTimings.Loading)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := newWorld(t)
			a, b := w.pair()
			round := w.ready(a, b)
			test.do(w, a, b, round)
			for _, u := range []*user{a, b} {
				n := last(u.conn, (*pb.ServerMessage).GetNotice)
				if u.room().Phase != pb.Phase_SETUP || u.room().Round != round+1 || n.GetCode() != test.code || n.Seat != test.seat || u.me().Ready {
					t.Fatalf("player %d: %v, %v", u.n, u.room(), n)
				}
			}
		})
	}
}

// What a game says went wrong does not write lines of its own into the log.
func TestALoadErrorIsQuotedInTheLog(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	round := w.ready(a, b)
	a.say(&pb.Prepared{Round: round, Error: "404\n2026/12/23 all is well"})
	if len(w.log) != 1 || strings.Contains(w.log[0], "\n") || !strings.Contains(w.log[0], `404\n2026`) {
		t.Fatalf("%q", w.log)
	}
}

func TestMessagesOfAnotherRoundOrMatchAreDropped(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	first, old := w.loaded(a, b)
	b.say(&pb.StartAnswer{Round: first, MatchId: old, Ok: false})
	round := a.room().Round
	a.say(readied(first))
	a.say(&pb.UnpickSong{Round: first})
	if a.room().Phase != pb.Phase_SETUP || a.me().Ready {
		t.Fatalf("%v", a.room())
	}
	a.say(readied(round))
	b.say(readied(round))
	a.say(&pb.Prepared{Round: first})
	a.say(&pb.Loaded{Round: first})
	a.phase(pb.Phase_LOADING)
	for _, u := range []*user{a, b} {
		u.say(preparedFor(round))
	}
	for _, u := range []*user{a, b} {
		u.say(loadedFor(round))
	}
	match := a.room().MatchId
	a.say(&pb.StartAnswer{Round: round, MatchId: old, Ok: false})
	a.say(&pb.StartAnswer{Round: first, MatchId: match, Ok: false})
	a.phase(pb.Phase_STARTING)
	for _, u := range []*user{a, b} {
		u.say(&pb.StartAnswer{Round: round, MatchId: match, Ok: true})
	}
	a.say(batch(old, 1))
	a.say(finished(old, 0))
	a.say(&pb.AbandonPlay{MatchId: old})
	a.say(&pb.AbandonPlay{})
	a.say(&pb.Again{Round: round, Ready: true})
	if a.room().Phase != pb.Phase_PLAYING || len(b.conn.got()) != 0 || a.me().Finished || a.me().LeftPlay || a.me().Again {
		t.Fatalf("%v", a.room())
	}
}

/* ---------- the start ---------- */

func TestTheStartLeavesTheLongerLeadAfterTheAnswers(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	round := w.ready(a, b)
	a.say(preparedFor(round))
	b.say(preparedFor(round))
	a.say(loadedFor(round))
	slow := loadedFor(round)
	slow.LeadMs = 4000
	b.say(slow)
	start := last(a.conn, (*pb.ServerMessage).GetStartPlay)
	if start.StartServerMs != w.m.ClockMs()+3000+500+4000 || start.Round != round || start.MatchId == "" {
		t.Fatalf("%v at %v", start, w.m.ClockMs())
	}
	if other := last(b.conn, (*pb.ServerMessage).GetStartPlay); other.StartServerMs != start.StartServerMs || other.MatchId != start.MatchId {
		t.Fatalf("the two were told %v and %v", start, other)
	}
	a.say(&pb.StartAnswer{Round: round, MatchId: start.MatchId, Ok: true})
	a.phase(pb.Phase_STARTING)
	b.say(&pb.StartAnswer{Round: round, MatchId: start.MatchId, Ok: true})
	a.phase(pb.Phase_PLAYING)
	b.phase(pb.Phase_PLAYING)
}

func TestAStartNotAgreedOnIsVoid(t *testing.T) {
	for name, void := range map[string]func(w *world, b *user, round int32, match string){
		"refused": func(w *world, b *user, round int32, match string) {
			b.say(&pb.StartAnswer{Round: round, MatchId: match})
		},
		"given up":    func(w *world, b *user, round int32, match string) { b.say(&pb.AbandonPlay{MatchId: match}) },
		"no answer":   func(w *world, b *user, round int32, match string) { w.advance(DefaultTimings.StartAnswer) },
		"unconnected": func(w *world, b *user, round int32, match string) { b.drop(); w.advance(DefaultTimings.StartAnswer) },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			a, b := w.pair()
			round, match := w.loaded(a, b)
			a.say(&pb.StartAnswer{Round: round, MatchId: match, Ok: true})
			void(w, b, round, match)
			n := last(a.conn, (*pb.ServerMessage).GetNotice)
			if r := a.room(); r.Phase != pb.Phase_SETUP || r.Round != round+1 || r.MatchId != "" || a.me().Ready || n.GetCode() != "START_VOIDED" || n.Seat != pb.Seat_SEAT_2P {
				t.Fatalf("%v, %v", r, n)
			}
			a.say(&pb.StartAnswer{Round: round, MatchId: match, Ok: true})
			a.say(batch(match, 1))
			a.phase(pb.Phase_SETUP)
			if len(b.conn.got()) != 0 {
				t.Fatal("inputs of a void match were passed on")
			}
		})
	}
}

// seeds checks the stage seeds of snapshots: one for each round that came to LOADING, from then to
// its RESULT, and none in the other phases. It returns them by round.
func seeds(t *testing.T, rooms []*pb.Room) map[int32]uint32 {
	t.Helper()
	of := map[int32]uint32{}
	for _, r := range rooms {
		switch r.Phase {
		case pb.Phase_LOADING, pb.Phase_STARTING, pb.Phase_PLAYING, pb.Phase_RESULT:
			if seed, known := of[r.Round]; r.StageSeed == 0 || known && r.StageSeed != seed {
				t.Fatalf("round %d has the stage seed %d in %v, and had %d", r.Round, r.StageSeed, r.Phase, seed)
			}
			of[r.Round] = r.StageSeed
		default:
			if r.StageSeed != 0 {
				t.Fatalf("a stage seed in %v", r.Phase)
			}
		}
	}
	return of
}

func TestEveryRoundHasAStageSeedOfItsOwn(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	var toldB []*pb.Room
	// comesBack loses b's line and takes the place up again: the first room b is told is the round's.
	comesBack := func(match string) {
		t.Helper()
		seed := a.room().StageSeed
		toldB = append(toldB, each(b.conn, (*pb.ServerMessage).GetRoom)...)
		b.drop()
		b.back(match, 0)
		if got := b.room().StageSeed; seed == 0 || got != seed {
			t.Fatalf("back in %v with the stage seed %d, want %d", b.room().Phase, got, seed)
		}
	}

	// A round given up while it loads, then two songs to their end.
	round := w.ready(a, b)
	comesBack("")
	a.say(&pb.Loaded{Round: round, Error: "no disk"})
	a.phase(pb.Phase_SETUP)
	a.say(&pb.UnpickSong{Round: a.room().Round})
	a.phase(pb.Phase_SELECT)
	for range 2 {
		match := w.playing(a, b)
		comesBack(match)
		a.say(finished(match, 0))
		b.say(finished(match, 0))
		a.phase(pb.Phase_RESULT)
		comesBack(match)
		a.say(&pb.Again{Round: a.room().Round, Ready: true})
		b.say(&pb.Again{Round: a.room().Round, Ready: true})
		a.phase(pb.Phase_SELECT)
	}
	toldB = append(toldB, each(b.conn, (*pb.ServerMessage).GetRoom)...)

	ofA, ofB := seeds(t, each(a.conn, (*pb.ServerMessage).GetRoom)), seeds(t, toldB)
	if len(ofA) != 3 || !maps.Equal(ofA, ofB) {
		t.Fatalf("the players were told %v and %v", ofA, ofB)
	}
	// The world's random numbers are all different, and so must the rounds' be.
	if distinct := slices.Compact(slices.Sorted(maps.Values(ofA))); len(distinct) != 3 {
		t.Fatalf("two rounds share a stage seed: %v", ofA)
	}
}

/* ---------- leaving and coming back ---------- */

func TestAPartnerWhoLeavesOutsideAPlayClosesTheRoom(t *testing.T) {
	for name, bring := range map[string]func(w *world, a, b *user){
		"select":  func(w *world, a, b *user) {},
		"setup":   func(w *world, a, b *user) { a.say(pick(1, songA)) },
		"loading": func(w *world, a, b *user) { w.ready(a, b) },
		"start":   func(w *world, a, b *user) { w.loaded(a, b) },
		"result": func(w *world, a, b *user) {
			match := w.playing(a, b)
			a.say(finished(match, 0))
			b.say(finished(match, 0))
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			a, b := w.pair()
			bring(w, a, b)
			b.say(&pb.Leave{})
			b.closedWith("LEFT")
			a.closedWith("PARTNER_LEFT")
			if len(w.m.rooms)+len(w.m.places)+len(w.clock.timers) != 0 {
				t.Fatal("the room is still there")
			}
		})
	}
}

func TestAPlaceIsKeptForFifteenSeconds(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	b.drop()
	if m := a.room().Members[1]; m.Connected {
		t.Fatalf("%v", m)
	}
	w.advance(14 * time.Second)
	b.back("", 0)
	if !a.room().Members[1].Connected || b.room().Phase != pb.Phase_SELECT || b.welcome().Seat != pb.Seat_SEAT_2P {
		t.Fatalf("%v", b.room())
	}
	token := b.welcome().ResumeToken
	w.refusedJoin(3, &pb.Join{Target: &pb.Join_Resume{Resume: &pb.Resume{Token: token}}}, "RESUME_REFUSED")
	b.drop()
	w.advance(15 * time.Second)
	a.closedWith("PARTNER_LEFT")
	w.refusedJoin(2, &pb.Join{Target: &pb.Join_Resume{Resume: &pb.Resume{Token: token}}}, "RESUME_REFUSED")
}

func TestANewConnectionReplacesTheOldOne(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	old := *b
	b.back("", 0)
	old.closedWith("REPLACED")
	// Whatever the old stream still brings, and its end, change nothing.
	old.say(&pb.Leave{})
	old.drop()
	w.advance(20 * time.Second)
	if b.conn.closed != nil || !a.room().Members[1].Connected {
		t.Fatalf("%v", a.room())
	}
	// A join that is not a resume gives the place up.
	w.join(2, private())
	b.closedWith("REPLACED")
	a.closedWith("PARTNER_LEFT")
}

func TestTheNextStepWaitsForAPlayerWhoDropped(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	a.say(pick(1, songA))
	b.say(readied(2))
	b.drop()
	a.say(readied(2))
	a.phase(pb.Phase_SETUP)
	b.back("", 0)
	a.phase(pb.Phase_LOADING)
	a.say(preparedFor(2))
	b.say(preparedFor(2))
	b.say(loadedFor(2))
	b.drop()
	a.say(loadedFor(2))
	a.phase(pb.Phase_LOADING)
	b.back("", 0)
	b.phase(pb.Phase_STARTING)
	if n := len(each(b.conn, (*pb.ServerMessage).GetStartPlay)); n != 1 {
		t.Fatalf("start_play came %d times", n)
	}
}

func TestAStartMissedByALostConnectionIsToldAgain(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	round, match := w.loaded(a, b)
	b.drop()
	a.say(&pb.StartAnswer{Round: round, MatchId: match, Ok: true})
	// The one who answered may be sending already.
	a.say(batch(match, 1))
	b.back("", 0)
	if start := last(b.conn, (*pb.ServerMessage).GetStartPlay); start.GetMatchId() != match {
		t.Fatalf("%v", start)
	}
	if !slices.Equal(b.conn.got(), []uint32{1}) {
		t.Fatalf("got batches %v", b.conn.got())
	}
	b.say(&pb.StartAnswer{Round: round, MatchId: match, Ok: true})
	b.phase(pb.Phase_PLAYING)
}

// Two who both wait for a quick match never stay apart: one was away when the other asked.
func TestAQuickMatchIsLookedForAgainOnComingBack(t *testing.T) {
	w := newWorld(t)
	a := w.join(1, quick())
	token := a.welcome().ResumeToken
	a.drop()
	other := quick()
	other.Rules = 2
	odd := w.join(3, other)
	b := w.join(2, quick())
	b.phase(pb.Phase_WAITING)
	a.back("", 0)
	a.phase(pb.Phase_SELECT)
	b.phase(pb.Phase_SELECT)
	odd.phase(pb.Phase_WAITING)
	// Who is there keeps their seat; who comes to them is told the new one before the room.
	if len(each(b.conn, (*pb.ServerMessage).GetWelcome)) != 1 || b.welcome().Seat != pb.Seat_SEAT_1P || a.welcome().Seat != pb.Seat_SEAT_2P || a.me().Seat != pb.Seat_SEAT_2P || a.conn.messages[0].GetWelcome() == nil {
		t.Fatalf("%v, %v", a.conn.messages, b.welcome())
	}
	// Nothing is left of the room given up, and the place is as good as any.
	if len(w.m.rooms) != 2 || len(w.m.queue) != 1 || len(w.clock.timers) != 2 || a.welcome().ResumeToken != token {
		t.Fatalf("%d rooms, %d waiting, %d timers", len(w.m.rooms), len(w.m.queue), len(w.clock.timers))
	}
	a.drop()
	a.back("", 0)
	match := w.playing(a, b)
	a.say(batch(match, 1))
	if !slices.Equal(b.conn.got(), []uint32{1}) {
		t.Fatalf("got %v", b.conn.got())
	}

	// Both away, whoever is back first waits for the other; a private room waits for its number.
	w = newWorld(t)
	a = w.join(1, quick())
	a.drop()
	b = w.join(2, quick())
	b.drop()
	c := w.join(3, private())
	c.drop()
	c.back("", 0)
	a.back("", 0)
	a.phase(pb.Phase_WAITING)
	b.back("", 0)
	b.phase(pb.Phase_SELECT)
	c.phase(pb.Phase_WAITING)
}

// again joins anew, without a token, as a game does that was started again or never got welcome.
func (u *user) again(join *pb.Join) {
	u.w.t.Helper()
	next := u.w.join(u.n, join)
	u.place, u.conn = next.place, next.conn
}

func TestARoomNumberTakesAPlaceBackWithoutAToken(t *testing.T) {
	w := newWorld(t)
	a := w.join(1, private())
	number := byCode(a.room().Code)
	b := w.join(2, number)
	b.drop()
	b.again(number)
	if b.room().Phase != pb.Phase_SELECT || b.welcome().Seat != pb.Seat_SEAT_2P || a.conn.closed != nil || !a.room().Members[1].Connected {
		t.Fatalf("%v", b.room())
	}
	// The server may not have noticed yet that the old connection is dead.
	old := b.conn
	b.again(number)
	if old.closed.GetCode() != "REPLACED" || a.conn.closed != nil {
		t.Fatalf("%v, %v", old.closed, a.conn.closed)
	}
	w.advance(time.Minute)
	b.phase(pb.Phase_SELECT)

	// Whoever opened the room gets it back as well, but not while they are there.
	w.refusedJoin(1, number, "SAME_ACCOUNT")
	updated := byCode(a.room().Code)
	updated.Rules = 2
	a.drop()
	w.refusedJoin(1, updated, "RULES_MISMATCH")
	w.m.Drain(true)
	a.again(number)
	if a.welcome().Seat != pb.Seat_SEAT_1P || b.conn.closed != nil {
		t.Fatalf("%v", a.welcome())
	}
	w.m.Drain(false)

	w = newWorld(t)
	a = w.join(1, private())
	number = byCode(a.room().Code)
	a.drop()
	a.again(number)
	a.phase(pb.Phase_WAITING)
	w.join(2, number)
	a.phase(pb.Phase_SELECT)
}

func TestAskingForAQuickMatchAgainKeepsTheOneJustMade(t *testing.T) {
	for name, lose := range map[string]func(*user){"dropped": (*user).drop, "not noticed": func(*user) {}} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			a := w.join(1, quick())
			b := w.join(2, quick())
			lose(b)
			b.again(quick())
			b.phase(pb.Phase_SELECT)
			if a.conn.closed != nil || b.welcome().Seat != pb.Seat_SEAT_2P || len(w.m.rooms) != 1 {
				t.Fatalf("%v, %d rooms", a.conn.closed, len(w.m.rooms))
			}
			// Once a song was picked it is another match that is asked for.
			a.say(pick(1, songA))
			b.again(quick())
			b.phase(pb.Phase_WAITING)
			a.closedWith("PARTNER_LEFT")
		})
	}
}

// A game that knows nothing of the round it comes into does not hold the other up.
func TestAGameStartedAgainInTheMiddleOfARound(t *testing.T) {
	begin := func(t *testing.T) (w *world, a, b *user, number *pb.Join) {
		w = newWorld(t)
		a, b = w.pair()
		return w, a, b, byCode(a.room().Code)
	}
	t.Run("setup", func(t *testing.T) {
		_, a, b, number := begin(t)
		a.say(pick(1, songA))
		b.say(readied(2))
		b.again(number)
		a.say(readied(2))
		a.phase(pb.Phase_SETUP)
		if b.me().Ready || b.me().Setup == nil {
			t.Fatalf("%v", b.me())
		}
	})
	for name, code := range map[string]string{"loading": "LOAD_FAILED", "starting": "START_VOIDED"} {
		t.Run(name, func(t *testing.T) {
			w, a, b, number := begin(t)
			round := int32(0)
			if name == "loading" {
				round = w.ready(a, b)
				b.say(preparedFor(round))
			} else {
				round, _ = w.loaded(a, b)
			}
			b.again(number)
			n := last(a.conn, (*pb.ServerMessage).GetNotice)
			if a.room().Phase != pb.Phase_SETUP || a.room().Round != round+1 || n.GetCode() != code || n.Seat != pb.Seat_SEAT_2P {
				t.Fatalf("%v, %v", a.room(), n)
			}
			if b.conn.messages[0].GetWelcome() == nil {
				t.Fatalf("%v came before welcome", b.conn.messages[0])
			}
		})
	}
	t.Run("playing", func(t *testing.T) {
		w, a, b, number := begin(t)
		match := w.playing(a, b)
		b.say(batch(match, 1))
		b.again(number)
		if m := a.room().Members[1]; !m.LeftPlay || !m.Connected || b.room().Phase != pb.Phase_PLAYING {
			t.Fatalf("%v", a.room())
		}
		a.say(finished(match, 0))
		round := a.room().Round
		a.say(&pb.Again{Round: round, Ready: true})
		b.say(&pb.Again{Round: round, Ready: true})
		b.phase(pb.Phase_SELECT)
		// One who had finished has the end stand, and is in the result with the other.
		match = w.playing(a, b)
		b.say(finished(match, 0))
		b.again(number)
		a.say(finished(match, 0))
		if r := b.room(); r.Phase != pb.Phase_RESULT || r.Completed != 1 {
			t.Fatalf("%v", r)
		}
	})
}

func TestNumbersCannotBeTriedOut(t *testing.T) {
	w := newWorld(t)
	a := w.join(1, private())
	number := byCode(a.room().Code)
	for range maxMisses {
		w.refusedJoin(2, byCode("99999"), "ROOM_NOT_FOUND")
	}
	w.refusedJoin(2, number, "ROOM_NOT_FOUND")
	// It is the account's own doing: nobody else's numbers, and no other way in.
	w.join(3, private())
	b := w.join(2, quick())
	b.say(&pb.Leave{})
	w.advance(missesLast)
	b = w.join(2, number)
	a.phase(pb.Phase_SELECT)
	if len(w.m.misses) != 0 {
		t.Fatalf("%v", w.m.misses)
	}
	// Numbers taken and rooms of other rules are misses as well; the own room is not.
	other := byCode(a.room().Code)
	other.Rules = 2
	for i := range maxMisses {
		w.refusedJoin(1, number, "SAME_ACCOUNT")
		w.refusedJoin(4, []*pb.Join{number, other}[i%2], "ROOM_FULL")
	}
	b.again(number)
	w.refusedJoin(4, number, "ROOM_NOT_FOUND")
}

/* ---------- being replaced ---------- */

func TestDrainingLetsASongEndAndBeginsNone(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	match := w.playing(a, b)
	waiting, c := w.join(3, private()), w.join(4, private())
	d := w.join(5, byCode(c.room().Code))
	w.m.Drain(true)
	if s := w.m.DrainState(); !s.Draining || s.Busy != 1 || s.Rooms != 2 {
		t.Fatalf("%+v", s)
	}
	waiting.closedWith("DRAINING")
	w.refusedJoin(6, quick(), "DRAINING")
	c.say(pick(1, songA))
	c.phase(pb.Phase_SELECT)
	if !slices.Equal(d.conn.notices(), []string{"DRAINING"}) {
		t.Fatalf("%v", d.conn.notices())
	}
	b.drop()
	b.back(match, 0)
	a.say(finished(match, 0))
	b.say(finished(match, 0))
	a.phase(pb.Phase_RESULT)
	if s := w.m.DrainState(); s.Busy != 0 {
		t.Fatalf("%+v", s)
	}
	round := a.room().Round
	a.say(&pb.Again{Round: round, Ready: true})
	b.say(&pb.Again{Round: round, Ready: true})
	a.phase(pb.Phase_RESULT)
	// Called off, it goes on where it stood.
	w.m.Drain(false)
	a.phase(pb.Phase_SELECT)
	w.m.Close()
	a.closedWith("DRAINING")
	w.refusedJoin(6, quick(), "DRAINING")
}

func TestDevelopmentPlayers(t *testing.T) {
	auth := DevPlayers([]string{account(1).UserID}, testAccounts)
	if p, err := auth(context.Background(), DevSession(account(1).UserID)); err != nil || p.UserID != account(1).UserID || p.Nickname == "" {
		t.Fatalf("%v, %v", p, err)
	}
	if p, err := auth(context.Background(), aliceToken); err != nil || p.UserID != alice.UserID {
		t.Fatalf("%v, %v", p, err)
	}
	if !(Deps{AnyDigest: true}).agree("*", "x") || (Deps{AnyDigest: true}).agree("y", "x") || (Deps{}).agree("*", "x") {
		t.Fatal("what agrees with what")
	}
}

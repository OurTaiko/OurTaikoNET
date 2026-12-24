package world

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	duopb "ourtaiko.dev/net/internal/duo/duopb"
	pb "ourtaiko.dev/net/internal/world/worldpb"
)

func TestAdvance(t *testing.T) {
	inf := math.Inf(1)
	for _, c := range []struct {
		name    string
		lanes   []lane
		sync    float64
		release []int
		next    float64
		back    []bool
	}{
		{"one seat goes as far as it has come", []lane{{progress: []float64{100, 200}}}, -inf, []int{2}, 200, []bool{false}},
		{"nothing before both have said something", []lane{{progress: []float64{100}}, {}}, -inf, []int{0, 0}, -inf, []bool{false, false}},
		{"the slower one holds the other back", []lane{{progress: []float64{100, 200, 300}, released: 1}, {progress: []float64{90, 210}, released: 1}}, 90, []int{2, 2}, 200, []bool{false, false}},
		{"whole batches only", []lane{{progress: []float64{100, 200}, released: 1}, {progress: []float64{100, 150}, released: 1}}, 100, []int{1, 2}, 100, []bool{false, false}},
		{"a stalled one holds nobody back", []lane{{progress: []float64{100, 200}, released: 1}, {progress: []float64{100}, released: 1, stalled: true}}, 100, []int{2, 1}, 200, []bool{false, false}},
		{"what comes of a stalled one waits until it has caught up", []lane{{progress: []float64{200}, released: 1}, {progress: []float64{100, 150}, released: 1, stalled: true}}, 200, []int{1, 1}, 200, []bool{false, false}},
		{"then it goes out in one piece", []lane{{progress: []float64{200, 260}, released: 1}, {progress: []float64{100, 150, 250}, released: 1, stalled: true}}, 200, []int{1, 3}, 200, []bool{false, true}},
		{"caught up between two of the other's batches", []lane{{progress: []float64{205}, released: 1}, {progress: []float64{100, 199, 210}, released: 1, stalled: true}}, 205, []int{1, 1}, 205, []bool{false, false}},
		{"a stalled one without news stays so", []lane{{progress: []float64{100, 100}, released: 1, stalled: true}}, 100, []int{1}, 100, []bool{false}},
		{"alone and back", []lane{{progress: []float64{100, 120}, released: 1, stalled: true}}, 100, []int{2}, 120, []bool{true}},
		{"who has finished holds nobody back", []lane{{progress: []float64{100, 500}, released: 1, done: true, end: 510}, {progress: []float64{100, 200}, released: 1}}, 100, []int{1, 2}, 100, []bool{false, false}},
		{"and is through when the other gets there", []lane{{progress: []float64{100, 500}, released: 1, done: true, end: 510}, {progress: []float64{100, 505}, released: 1}}, 100, []int{2, 2}, 505, []bool{false, false}},
		{"the end of the song", []lane{{progress: []float64{500}, done: true, end: 510}, {progress: []float64{400}, done: true, end: 400}}, 100, []int{1, 1}, 510, []bool{false, false}},
		{"a stalled one that left with batches kept back", []lane{{progress: []float64{300}, released: 1}, {progress: []float64{100, 150}, released: 1, stalled: true, done: true, end: 150}}, 300, []int{1, 2}, 300, []bool{false, true}},
		{"nobody counts", []lane{{progress: []float64{100}, released: 1, stalled: true}, {stalled: true}}, 100, []int{1, 0}, 100, []bool{false, false}},
	} {
		release, next, back := advance(c.lanes, c.sync)
		if !slices.Equal(release, c.release) || next != c.next || !slices.Equal(back, c.back) {
			t.Errorf("%s: %v %v %v, want %v %v %v", c.name, release, next, back, c.release, c.next, c.back)
		}
	}
}

/* ---------- plays as they are watched ---------- */

type fakeWatch struct {
	events []*pb.WatchEvent
	ended  error
	over   bool
}

func (c *fakeWatch) Send(e *pb.WatchEvent) { c.events = append(c.events, e) }
func (c *fakeWatch) CatchUp(u *catchUp) {
	for more := true; more; {
		var e *pb.WatchEvent
		e, more = u.next()
		c.events = append(c.events, e)
	}
}
func (c *fakeWatch) End(err error) { c.ended, c.over = err, true }

// watch has a player watch a cabinet from now on.
func (u *guest) watch(subscribe *pb.Subscribe) (*watcher, *fakeWatch) {
	u.a.t.Helper()
	conn := &fakeWatch{}
	var w *watcher
	u.a.h.loop.post(func() {
		p := u.a.h.byID[u.id]
		w = newWatcher(p, conn)
		p.watch = w
	})
	u.a.settle()
	w.Handle(&pb.WatchRequest{Kind: &pb.WatchRequest_Subscribe{Subscribe: subscribe}})
	u.a.settle()
	return w, conn
}

// view is what somebody who watches makes of the events: it checks the invariants of WatchFrame as
// they come.
type view struct {
	matchID string
	sync    float64
	states  map[int]pb.SeatStatus_State
	batches map[int][]*duopb.InputBatch
	begun   int
	refused string
	stats   []*pb.SeatStats
	ended   bool
}

func newView() *view { return &view{states: map[int]pb.SeatStatus_State{}} }

// see takes an event. sent is every batch the seats have sent, by which it is known what a
// frame left out.
func (v *view) see(e *pb.WatchEvent, sent map[int][]*duopb.InputBatch) error {
	switch k := e.Kind.(type) {
	case *pb.WatchEvent_Begin:
		if k.Begin.Room.MatchId != v.matchID {
			*v = view{matchID: k.Begin.Room.MatchId, sync: math.Inf(-1), states: map[int]pb.SeatStatus_State{}, batches: map[int][]*duopb.InputBatch{}, begun: v.begun}
		}
		for _, m := range k.Begin.Room.Members {
			v.states[int(m.Seat)-1] = pb.SeatStatus_LIVE
		}
		v.begun++
	case *pb.WatchEvent_Seat:
		v.states[int(k.Seat.Seat)-1] = k.Seat.State
	case *pb.WatchEvent_Refused:
		v.refused = k.Refused.Code
	case *pb.WatchEvent_End:
		v.stats, v.ended = k.End.Stats, true
	case *pb.WatchEvent_Frame:
		f := k.Frame
		if f.MatchId != v.matchID {
			return fmt.Errorf("a frame of match %q in %q", f.MatchId, v.matchID)
		}
		if f.SyncMs < v.sync || math.IsInf(f.SyncMs, 0) {
			return fmt.Errorf("sync_ms went from %v to %v", v.sync, f.SyncMs)
		}
		v.sync = f.SyncMs
		for _, b := range f.Batches {
			seat := int(b.Seat) - 1
			if int(b.Batch.Batch) != len(v.batches[seat])+1 {
				return fmt.Errorf("batch %d of seat %d after %d", b.Batch.Batch, seat, len(v.batches[seat]))
			}
			v.batches[seat] = append(v.batches[seat], b.Batch)
		}
		for seat, state := range v.states {
			if state != pb.SeatStatus_LIVE || sent == nil {
				continue
			}
			for _, b := range sent[seat][min(len(v.batches[seat]), len(sent[seat])):] {
				for _, ms := range b.TimesMs {
					if ms < v.sync {
						return fmt.Errorf("sync_ms is %v and the strike of seat %d at %v is not here", v.sync, seat, ms)
					}
				}
			}
		}
	}
	return nil
}

func (v *view) seeAll(t *testing.T, c *fakeWatch, sent map[int][]*duopb.InputBatch) {
	t.Helper()
	for _, e := range c.events {
		if err := v.see(e, sent); err != nil {
			t.Fatal(err)
		}
	}
	c.events = nil
}

// duet is a cabinet at which two play, and a third in the hall.
func duet(t *testing.T) (a *arena, table *fakeTable, eve *guest) {
	a = newArena(t)
	us := a.enter("ann", "bob", "eve")
	us[0].sit(1, true)
	table = a.table(1)
	table.join("ann")
	us[1].takeSeat(1)
	table.join("bob")
	return a, table, us[2]
}

func TestSeatThatStallsAndComesBack(t *testing.T) {
	a, table, eve := duet(t)
	_, conn := eve.watch(&pb.Subscribe{CabinetId: 1})
	table.start()
	v := newView()
	at := func(ms int) { a.wait(a.epoch.Add(millisecond(ms)).Sub(a.now)) }
	start := int(a.ClockMs())
	at(start + 100)
	table.batch(0, 100, 50)
	table.batch(1, 100, 60)
	at(start + 200)
	table.batch(0, 200)
	v.seeAll(t, conn, nil)
	if v.sync != 100 || v.begun != 1 {
		t.Fatal(v.sync, v.begun)
	}
	for ms := 300; ms <= 2000; ms += 100 {
		at(start + ms)
		table.batch(0, float64(ms))
	}
	v.seeAll(t, conn, nil)
	if v.sync != 100 || v.states[1] != pb.SeatStatus_LIVE {
		t.Fatal("the others go on before 2 s are over", v.sync)
	}
	at(start + 2100)
	v.seeAll(t, conn, nil)
	if v.sync != 2000 || v.states[1] != pb.SeatStatus_STALLED || a.h.metrics.stalls != 1 {
		t.Fatal(v.sync, v.states)
	}
	// Bob is back: what he missed is kept until it reaches what was shown without him.
	table.batch(1, 1500, 1400)
	v.seeAll(t, conn, nil)
	if len(v.batches[1]) != 1 {
		t.Fatal("late batches came one by one")
	}
	at(start + 2200)
	table.batch(0, 2100)
	table.batch(1, 2200, 2050)
	v.seeAll(t, conn, nil)
	if v.sync != 2100 || v.states[1] != pb.SeatStatus_STALLED {
		// Ann has shown 2100, and Bob's promise is 2200: with Ann's next batch he counts.
		t.Fatal(v.sync, v.states)
	}
	table.batch(0, 2200)
	v.seeAll(t, conn, nil)
	if v.sync != 2200 || v.states[1] != pb.SeatStatus_LIVE || len(v.batches[1]) != 3 {
		t.Fatal(v.sync, v.states)
	}
	table.finish("ann", "bob")
	v.seeAll(t, conn, nil)
	if !v.ended || v.sync != 2200 || v.states[0] != pb.SeatStatus_FINISHED || len(v.stats) != 2 {
		t.Fatal(v)
	}
}

func TestWatchingFromTheMiddle(t *testing.T) {
	a, table, eve := duet(t)
	table.start()
	sent := map[int][]*duopb.InputBatch{}
	for n := 1; n <= 700; n++ {
		a.wait(millisecond(33))
		sent[0] = append(sent[0], table.batch(0, float64(n*33), float64(n*33-10)))
		if n%3 == 0 && n < 650 {
			sent[1] = append(sent[1], table.batch(1, float64(n*33), float64(n*33-90), float64(n*33-5)))
		}
	}
	w, conn := eve.watch(&pb.Subscribe{CabinetId: 1})
	frames := len(conn.events)
	v := newView()
	v.seeAll(t, conn, sent)
	if frames < 4 || v.sync != 648*33 || len(v.batches[1]) != 216 || len(v.batches[0]) != 648 {
		t.Fatal(frames, v.sync, len(v.batches[0]), len(v.batches[1]))
	}
	if a.cab(1).message().Watchers != 1 {
		t.Fatal("not counted")
	}
	// The stream breaks, and a new one says what it holds.
	w.Disconnected()
	sent[1] = append(sent[1], table.batch(1, 23000))
	_, conn = eve.watch(&pb.Subscribe{CabinetId: 1, MatchId: v.matchID, Have: []uint32{648, 216}})
	v.seeAll(t, conn, sent)
	if v.begun != 2 || len(v.batches[1]) != 217 {
		t.Fatal(v.begun, len(v.batches[1]))
	}
	// One who left it at the very end still gets the rest.
	table.finish("ann", "bob")
	_, conn = eve.watch(&pb.Subscribe{CabinetId: 1, MatchId: v.matchID, Have: []uint32{uint32(len(v.batches[0])), 217}})
	v.seeAll(t, conn, sent)
	if !v.ended || len(v.batches[0]) != 700 {
		t.Fatal(v.ended, len(v.batches[0]))
	}
	// Who asks only now has nothing to see.
	if _, conn = eve.watch(&pb.Subscribe{CabinetId: 1}); len(conn.events) != 0 {
		t.Fatal(conn.events)
	}
}

// A stream made anew names a match the cabinet has no more: it is told that it is over.
func TestWatchingAgainAfterTheEnd(t *testing.T) {
	a, table, eve := duet(t)
	subscribe := &pb.Subscribe{CabinetId: 1, MatchId: "match-1", Have: []uint32{1, 0}}
	table.start()
	table.batch(0, 100)
	over := func(conn *fakeWatch) {
		t.Helper()
		if len(conn.events) == 0 {
			t.Fatal("told nothing")
		}
		if end := conn.events[0].GetEnd(); end.GetMatchId() != "match-1" || end.CabinetId != 1 || len(end.Stats) != 0 {
			t.Fatal(conn.events[0])
		}
	}
	table.finish("ann", "bob")
	table.again("ann", "bob")
	table.start()
	_, conn := eve.watch(subscribe)
	over(conn)
	if len(conn.events) != 2 || conn.events[1].GetBegin().GetRoom().GetMatchId() != "match-2" {
		t.Fatal("not told of the one that is on", conn.events)
	}
	table.Close("IDLE", "")
	a.wantState(1, idle)
	_, conn = eve.watch(subscribe)
	over(conn)
	if len(conn.events) != 1 {
		t.Fatal(conn.events)
	}
	if _, conn = eve.watch(&pb.Subscribe{CabinetId: 1}); len(conn.events) != 0 {
		t.Fatal(conn.events)
	}
}

// Saying again what one watches costs the watcher a few bytes and must not cost the server the play
// each time.
func TestSubscribingAgainAndAgain(t *testing.T) {
	a, table, eve := duet(t)
	w, conn := eve.watch(&pb.Subscribe{CabinetId: 1})
	table.start()
	for ms := 100; ms <= 2000; ms += 100 {
		a.wait(millisecond(100))
		table.batch(0, float64(ms))
		table.batch(1, float64(ms))
	}
	begun := func() (n int) {
		for _, e := range conn.events {
			if e.GetBegin() != nil {
				n++
			}
		}
		return n
	}
	subscribe := func(s *pb.Subscribe) {
		w.Handle(&pb.WatchRequest{Kind: &pb.WatchRequest_Subscribe{Subscribe: s}})
		a.settle()
	}
	for range 20 {
		subscribe(&pb.Subscribe{CabinetId: 1})
	}
	if begun() != 1 {
		t.Fatal("the play was sent", begun(), "times")
	}
	// With what one holds, or after an Unsubscribe, it is sent: at once, but not without end.
	for i := range 50 {
		if i%2 == 0 {
			w.Handle(&pb.WatchRequest{Kind: &pb.WatchRequest_Unsubscribe{Unsubscribe: &pb.Unsubscribe{CabinetId: 1}}})
			subscribe(&pb.Subscribe{CabinetId: 1})
		} else {
			subscribe(&pb.Subscribe{CabinetId: 1, MatchId: "match-1", Have: []uint32{1, 1}})
		}
		if i == 0 && begun() != 2 {
			t.Fatal("not sent at once")
		}
	}
	// Once as it began, and five times when asked for.
	if n := begun(); n != 1+showBurst {
		t.Fatal("the play was sent", n, "times")
	}
	// The last is answered, and nothing of the play is missing in what comes from then on.
	before := begun()
	table.batch(0, 2100)
	a.wait(5 * time.Second)
	table.batch(0, 7000, 6950)
	if begun() != before+1 {
		t.Fatal("the last one was sent", begun()-before, "times")
	}
	have := [2]uint32{1, 1}
	i := slices.IndexFunc(conn.events, func(e *pb.WatchEvent) bool { return e.GetBegin() != nil })
	for j, e := range conn.events {
		if e.GetBegin() != nil {
			i = j
		}
	}
	for _, e := range conn.events[i:] {
		for _, b := range e.GetFrame().GetBatches() {
			if have[b.Seat-1]++; have[b.Seat-1] != b.Batch.Batch {
				t.Fatal("batch", b.Batch.Batch, "of", b.Seat, "after", have[b.Seat-1]-1)
			}
		}
	}
	if have != [2]uint32{22, 20} || a.cab(1).message().Watchers != 1 {
		t.Fatal(have)
	}
}

// A stream opened anew, and leaving the hall and coming back, does not get a player more.
func TestOpeningTheStreamAgainAndAgain(t *testing.T) {
	a, table, eve := duet(t)
	table.start()
	begun := 0
	open := func() *fakeWatch {
		if w := a.h.byID["eve"].watch; w != nil {
			w.Disconnected()
		}
		_, conn := eve.watch(&pb.Subscribe{CabinetId: 1, MatchId: "match-1"})
		begun += len(conn.events)
		return conn
	}
	for range showBurst {
		open()
	}
	if begun != showBurst {
		t.Fatal("a line that breaks again and again waits", begun)
	}
	for range 10 {
		open()
	}
	eve.say(&pb.ClientMessage{Kind: &pb.ClientMessage_Leave{Leave: &pb.Leave{}}})
	eve = a.enter("eve")[0]
	conn := open()
	if begun != showBurst {
		t.Fatal("the play was sent", begun, "times")
	}
	a.wait(showEvery - time.Millisecond)
	if len(conn.events) != 0 {
		t.Fatal("sent too early")
	}
	a.wait(time.Millisecond)
	if len(conn.events) == 0 || conn.events[0].GetBegin() == nil {
		t.Fatal(conn.events)
	}
	// Somebody else is sent it at once, and so is she after a while.
	if _, conn := a.enter("dan")[0].watch(&pb.Subscribe{CabinetId: 1}); len(conn.events) == 0 {
		t.Fatal("dan waits for what eve did")
	}
	a.wait(showBurst * showEvery)
	if len(open().events) == 0 || len(a.h.shown) != 1 {
		t.Fatal(a.h.shown)
	}
}

// A play that is sent late is judged by its own rules, not by those of who sits there by then.
func TestLatePlayWhosePlayersAreGone(t *testing.T) {
	a, table, eve := duet(t)
	table.start()
	w, conn := eve.watch(&pb.Subscribe{CabinetId: 1})
	for range showBurst {
		w.Handle(&pb.WatchRequest{Kind: &pb.WatchRequest_Subscribe{Subscribe: &pb.Subscribe{CabinetId: 1, MatchId: "match-1"}}})
	}
	a.settle()
	conn.events = nil
	table.Remove("ann", "LEFT", "")
	table.Remove("bob", "LEFT", "")
	a.settle()
	if a.cab(1).table != nil || len(conn.events) != 0 {
		t.Fatal(conn.events)
	}
	a.wait(showEvery)
	v := newView()
	v.seeAll(t, conn, nil)
	if v.refused != "" || v.matchID != "match-1" || !v.ended || a.cab(1).message().Watchers != 1 {
		t.Fatal(v.refused, conn.events)
	}
}

// What a player says of a time that has not come is taken for as far as the song is.
func TestNobodyIsAheadOfTheSong(t *testing.T) {
	a := newArena(t)
	us := a.enter("ann", "eve")
	us[0].sit(1, false)
	table := a.table(1)
	table.join("ann")
	_, conn := us[1].watch(&pb.Subscribe{CabinetId: 1})
	table.start()
	v := newView()
	a.wait(time.Second)
	table.batch(0, 80_000_000, 900)
	v.seeAll(t, conn, nil)
	if v.sync != 1000 || len(v.batches[0]) != 1 {
		t.Fatal(v.sync)
	}
	a.wait(time.Second)
	m := table.member("ann")
	m.Finished = true
	table.observer.Finished("match-1", 0, &duopb.FinishPlay{MatchId: "match-1", LastBatch: 1, FinalMs: 86_000_000, Stats: &duopb.PlayStats{}})
	a.settle()
	v.seeAll(t, conn, nil)
	if v.sync != 2000 || !v.ended {
		t.Fatal(v.sync, v.ended)
	}
}

func TestPlayThatIsLeft(t *testing.T) {
	a, table, eve := duet(t)
	_, conn := eve.watch(&pb.Subscribe{CabinetId: 1})
	table.start()
	a.wait(500 * time.Millisecond)
	table.batch(0, 500)
	table.batch(1, 400)
	table.Remove("bob", "", "")
	a.settle()
	v := newView()
	v.seeAll(t, conn, nil)
	if v.sync != 500 || v.states[1] != pb.SeatStatus_LEFT || v.ended {
		t.Fatal(v)
	}
	table.Remove("ann", "LEFT", "")
	a.settle()
	v.seeAll(t, conn, nil)
	if !v.ended || len(v.stats) != 0 {
		t.Fatal(v)
	}
}

func TestWatchingIsRefused(t *testing.T) {
	a := newArena(t)
	us := a.enter("ann")
	old := a.connect("old", &pb.Enter{Rules: 2})
	refused := func(w *watcher, conn *fakeWatch, cabinet uint32) string {
		conn.events = nil
		w.Handle(&pb.WatchRequest{Kind: &pb.WatchRequest_Subscribe{Subscribe: &pb.Subscribe{CabinetId: cabinet}}})
		a.settle()
		v := newView()
		v.seeAll(t, conn, nil)
		return v.refused
	}
	w, conn := old.watch(&pb.Subscribe{CabinetId: 1})
	for cabinet, want := range map[uint32]string{7: "NO_SUCH_CABINET"} {
		if got := refused(w, conn, cabinet); got != want {
			t.Fatal(got)
		}
	}
	refused(w, conn, 2)
	refused(w, conn, 3)
	if got := refused(w, conn, 4); got != "TOO_MANY_CABINETS" {
		t.Fatal(got)
	}
	us[0].sit(1, false)
	a.table(1).join("ann")
	conn.events = nil
	a.table(1).start()
	v := newView()
	v.seeAll(t, conn, nil)
	if v.refused != "RULES_MISMATCH" || v.begun != 0 || len(a.cab(1).watchers) != 0 {
		t.Fatal("told of a play of other rules")
	}
	old.say(&pb.ClientMessage{Kind: &pb.ClientMessage_Leave{Leave: &pb.Leave{}}})
	if !conn.over || conn.ended != errNotInHall {
		t.Fatal("watches from outside the hall")
	}
}

// Two seats whose lines hang, bunch and break as they like, and two who watch, one of them from
// somewhere in the middle: nothing is shown before it is here, nothing goes back, and in the
// end everybody has everything.
func TestInvariantsOverRandomPlays(t *testing.T) {
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 7))
		a, table, eve := duet(t)
		_, first := eve.watch(&pb.Subscribe{CabinetId: 1})
		table.start()
		late := a.enter("fay")[0]
		var second *fakeWatch
		start := a.ClockMs()
		sent := map[int][]*duopb.InputBatch{}
		views := []*view{newView(), newView()}
		hung, over := [2]int{}, [2]bool{}
		done := [2]float64{}
		joinAt := r.IntN(300)
		for tick := 0; !over[0] || !over[1]; tick++ {
			a.wait(millisecond(20))
			now := a.ClockMs() - start
			for seat := range 2 {
				if over[seat] {
					continue
				}
				if hung[seat] > 0 {
					hung[seat]--
					continue
				}
				if r.IntN(150) == 0 {
					hung[seat] = r.IntN(200)
				}
				// One batch, or after a hung line several at once.
				for done[seat] < now-90 || r.IntN(4) == 0 {
					progress := min(now, done[seat]+90+r.Float64()*40)
					var strikes []float64
					for range r.IntN(4) {
						// In no order, but none before what was promised.
						strikes = append(strikes, done[seat]+r.Float64()*200)
					}
					for i := range strikes {
						strikes[i] = max(strikes[i], done[seat])
					}
					sent[seat] = append(sent[seat], table.batch(seat, progress, strikes...))
					done[seat] = progress
				}
				if now > 8000 {
					over[seat] = true
					who := []string{"ann", "bob"}[seat]
					if r.IntN(4) == 0 {
						table.Remove(who, "", "")
						a.settle()
					} else {
						table.finish(who)
					}
				}
			}
			if tick == joinAt {
				_, second = late.watch(&pb.Subscribe{CabinetId: 1})
			}
			views[0].seeAll(t, first, sent)
			if second != nil {
				views[1].seeAll(t, second, sent)
			}
		}
		for i, v := range views {
			if !v.ended {
				t.Fatalf("seed %d: view %d has no end", seed, i)
			}
			for seat := range 2 {
				if !slices.Equal(v.batches[seat], sent[seat]) {
					t.Fatalf("seed %d: view %d has %d batches of seat %d, of %d", seed, i, len(v.batches[seat]), seat, len(sent[seat]))
				}
			}
		}
	}
}

func millisecond(n int) time.Duration { return time.Duration(n) * time.Millisecond }

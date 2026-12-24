package duo

import (
	"math"
	"slices"
	"testing"
	"time"

	pb "ourtaiko.dev/net/internal/duo/duopb"
)

func acked(u *user) uint32 { return last(u.conn, (*pb.ServerMessage).GetInputAck).GetBatch() }

func TestInputsArePassedOnAtOnceInOrderAndOnce(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	match := w.playing(a, b)
	a.say(batch(match, 1))
	if !slices.Equal(b.conn.got(), []uint32{1}) || acked(a) != 1 {
		t.Fatalf("got %v, acknowledged %d", b.conn.got(), acked(a))
	}
	// 3 before 2 is not taken, and the answer says where to go on; what came already changes
	// nothing but is acknowledged.
	a.say(batch(match, 3))
	if acked(a) != 1 {
		t.Fatalf("acknowledged %d over a gap", acked(a))
	}
	for _, n := range []uint32{2, 2, 1, 3, 3} {
		a.say(batch(match, n))
	}
	if !slices.Equal(b.conn.got(), []uint32{1, 2, 3}) || acked(a) != 3 {
		t.Fatalf("got %v, acknowledged %d", b.conn.got(), acked(a))
	}
	got := last(b.conn, (*pb.ServerMessage).GetInputs)
	if got.TimesMs[0] != 300 || got.Types[0] != 3 || got.MatchId != match {
		t.Fatalf("%v", got)
	}
	// Each drum is numbered by itself.
	b.say(batch(match, 1))
	if !slices.Equal(a.conn.got(), []uint32{1}) {
		t.Fatalf("got %v", a.conn.got())
	}
}

func TestProgressNeverGoesBack(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	match := w.playing(a, b)
	for i, progress := range []float64{-1500, 200, 100, 250} {
		a.say(&pb.InputBatch{MatchId: match, Batch: uint32(i + 1), ProgressMs: progress})
	}
	var seen []float64
	for _, m := range each(b.conn, (*pb.ServerMessage).GetInputs) {
		seen = append(seen, m.ProgressMs)
	}
	if !slices.Equal(seen, []float64{-1500, 200, 200, 250}) {
		t.Fatalf("%v", seen)
	}
}

func TestInputsNoGameSendsAreRefused(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	match := w.playing(a, b)
	many := make([]float64, maxBatchInputs+1)
	for name, bad := range map[string]*pb.InputBatch{
		"no number":     {MatchId: match},
		"uneven":        {MatchId: match, Batch: 1, TimesMs: []float64{1}, Types: []byte{1, 2}},
		"too many":      {MatchId: match, Batch: 1, TimesMs: many, Types: make([]byte, len(many))},
		"no type":       {MatchId: match, Batch: 1, TimesMs: []float64{1}, Types: []byte{4}},
		"no time":       {MatchId: match, Batch: 1, TimesMs: []float64{math.NaN()}, Types: []byte{1}},
		"no progress":   {MatchId: match, Batch: 1, ProgressMs: math.Inf(1)},
		"far away time": {MatchId: match, Batch: 1, ProgressMs: 1e12},
	} {
		if err := a.try(bad); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	for _, bad := range []*pb.FinishPlay{{MatchId: match}, {MatchId: match, FinalMs: math.NaN(), Stats: &pb.PlayStats{}}, {MatchId: match, Stats: &pb.PlayStats{Gauge: math.NaN()}}} {
		w.refused(a.try(bad), "PROTOCOL_ERROR")
	}
	// No more than a whole play may hold.
	full := &pb.InputBatch{MatchId: match, TimesMs: many[:maxBatchInputs], Types: make([]byte, maxBatchInputs)}
	for n := 1; n <= maxInputs/maxBatchInputs; n++ {
		full.Batch = uint32(n)
		a.say(full)
	}
	full.Batch++
	w.refused(a.try(full), "PROTOCOL_ERROR")
	self := a.place.self
	self.play = play{recording: recording{ends: make([]uint32, maxBatches), progress: make([]float64, maxBatches)}}
	w.refused(a.try(batch(match, maxBatches+1)), "PROTOCOL_ERROR")
}

func TestTheEndWaitsForTheLastBatch(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	match := w.playing(a, b)
	acks := func() int { return len(each(a.conn, (*pb.ServerMessage).GetFinishAck)) }
	ends := func() int { return len(each(b.conn, (*pb.ServerMessage).GetPartnerFinish)) }
	a.say(batch(match, 1))
	a.say(finished(match, 3))
	a.say(batch(match, 2))
	if acks() != 0 || ends() != 0 || a.me().Finished {
		t.Fatal("finished before the last batch came")
	}
	a.say(batch(match, 3))
	end := last(b.conn, (*pb.ServerMessage).GetPartnerFinish)
	if acks() != 1 || ends() != 1 || end.LastBatch != 3 || end.Stats.Score != 3000 || end.FinalMs != 9000 || !a.me().Finished {
		t.Fatalf("%d acknowledgements, end %v", acks(), end)
	}
	// Said again it is acknowledged again, and the partner hears it once.
	a.say(finished(match, 3))
	if acks() != 2 || ends() != 1 {
		t.Fatalf("%d acknowledgements, %d ends", acks(), ends())
	}
	// Nothing comes after the end.
	a.say(batch(match, 4))
	if acked(a) != 3 || len(b.conn.got()) != 3 {
		t.Fatalf("acknowledged %d", acked(a))
	}
	a.phase(pb.Phase_PLAYING)
	w.refused(b.try(&pb.FinishPlay{MatchId: match, LastBatch: 0, Stats: nil}), "PROTOCOL_ERROR")
	b.say(finished(match, 0))
	b.phase(pb.Phase_RESULT)
	// The last word may be asked for again in RESULT.
	a.say(finished(match, 3))
	if acks() != 3 {
		t.Fatalf("%d acknowledgements", acks())
	}
}

func TestBothAreGivenWhatTheyMissed(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	match := w.playing(a, b)
	a.say(batch(match, 1))
	b.say(batch(match, 1))
	b.drop()
	a.say(batch(match, 2))
	a.say(batch(match, 3))
	b.back(match, 1)
	if !slices.Equal(b.conn.got(), []uint32{2, 3}) || b.welcome().AckedBatch != 1 || b.room().Phase != pb.Phase_PLAYING {
		t.Fatalf("got %v, welcome %v", b.conn.got(), b.welcome())
	}
	// In what order it is told: who they are, what they missed, the room.
	if m := b.conn.messages; m[0].GetWelcome() == nil || m[1].GetInputs() == nil || m[len(m)-1].GetRoom() == nil {
		t.Fatalf("%v", m)
	}
	b.say(batch(match, 2))
	if !slices.Equal(a.conn.got(), []uint32{1, 2}) {
		t.Fatalf("got %v", a.conn.got())
	}
	// Both gone at once.
	a.drop()
	b.drop()
	a.back(match, 0)
	b.back(match, 99)
	if !slices.Equal(a.conn.got(), []uint32{1, 2}) || len(b.conn.got()) != 0 || a.welcome().AckedBatch != 3 {
		t.Fatalf("got %v and %v", a.conn.got(), b.conn.got())
	}
	// A match that is over is not replayed to somebody who names it.
	b.drop()
	b.back("another", 0)
	if len(b.conn.got()) != 0 || b.welcome().AckedBatch != 0 {
		t.Fatalf("got %v", b.conn.got())
	}
}

func TestALineLostAtTheSongsEnd(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	match := w.playing(a, b)
	a.say(batch(match, 1))
	b.say(batch(match, 1))
	b.say(finished(match, 1))
	// a's last batch and end are lost with the line; b waits.
	a.drop()
	b.phase(pb.Phase_PLAYING)
	w.advance(14 * time.Second)
	a.back(match, 0)
	if !slices.Equal(a.conn.got(), []uint32{1}) || last(a.conn, (*pb.ServerMessage).GetPartnerFinish) == nil || a.welcome().AckedBatch != 1 {
		t.Fatalf("%v", a.conn.messages)
	}
	a.say(batch(match, 2))
	a.say(finished(match, 2))
	b.phase(pb.Phase_RESULT)
	if r := b.room(); r.Completed != 1 || r.Chooser != pb.Seat_SEAT_2P {
		t.Fatalf("%v", r)
	}
	// The acknowledgement was lost, and the room is in RESULT already.
	a.drop()
	a.back(match, 1)
	a.say(finished(match, 2))
	if last(a.conn, (*pb.ServerMessage).GetFinishAck) == nil || a.room().Phase != pb.Phase_RESULT {
		t.Fatalf("%v", a.conn.messages)
	}
}

func TestWhoStaysPlaysOnAndSeesTheResult(t *testing.T) {
	for name, gone := range map[string]func(w *world, b *user){
		"left": func(w *world, b *user) { b.say(&pb.Leave{}) },
		"away": func(w *world, b *user) { b.drop(); w.advance(15 * time.Second) },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			a, b := w.pair()
			match := w.playing(a, b)
			b.say(batch(match, 1))
			token := b.welcome().ResumeToken
			gone(w, b)
			if m := a.room().Members[1]; a.room().Phase != pb.Phase_PLAYING || !m.LeftPlay || m.Connected {
				t.Fatalf("%v", a.room())
			}
			w.refusedJoin(2, &pb.Join{Target: &pb.Join_Resume{Resume: &pb.Resume{Token: token}}}, "RESUME_REFUSED")
			// The account may play elsewhere meanwhile.
			w.join(2, private())
			a.say(batch(match, 1))
			a.say(finished(match, 1))
			if r := a.room(); r.Phase != pb.Phase_RESULT || r.Completed != 0 || r.Chooser != pb.Seat_SEAT_1P {
				t.Fatalf("%v", r)
			}
			a.say(&pb.Again{Round: a.room().Round, Ready: true})
			a.closedWith("PARTNER_LEFT")
		})
	}
}

func TestOneFinishesAndTheOtherThenLeaves(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	match := w.playing(a, b)
	a.say(finished(match, 0))
	b.say(&pb.Leave{})
	a.phase(pb.Phase_RESULT)
	if a.conn.closed != nil || !a.room().Members[1].LeftPlay {
		t.Fatalf("%v", a.room())
	}
	a.say(&pb.Leave{})
	a.closedWith("LEFT")

	// The one who finished may be the one who goes: the end stands, and the song counts.
	a, b = w.pair()
	match = w.playing(a, b)
	a.say(finished(match, 0))
	a.say(&pb.Leave{})
	b.phase(pb.Phase_PLAYING)
	if m := b.room().Members[0]; !m.Finished || m.LeftPlay || m.Connected {
		t.Fatalf("%v", m)
	}
	b.say(finished(match, 0))
	if r := b.room(); r.Phase != pb.Phase_RESULT || r.Completed != 1 {
		t.Fatalf("%v", r)
	}
}

// Who leaves the result while the other's line is down does not take the play's end with them.
func TestTheResultWaitsForAPlayerWhoDropped(t *testing.T) {
	begin := func(t *testing.T) (w *world, a, b *user, match string) {
		w = newWorld(t)
		a, b = w.pair()
		match = w.playing(a, b)
		a.say(batch(match, 1))
		b.say(batch(match, 1))
		b.say(finished(match, 1))
		b.drop()
		a.say(batch(match, 2))
		a.say(finished(match, 2))
		a.phase(pb.Phase_RESULT)
		a.say(&pb.Again{Round: a.room().Round, Ready: true})
		a.say(&pb.Leave{})
		a.closedWith("LEFT")
		return w, a, b, match
	}
	t.Run("and comes back", func(t *testing.T) {
		w, _, b, match := begin(t)
		b.back(match, 1)
		if end := last(b.conn, (*pb.ServerMessage).GetPartnerFinish); !slices.Equal(b.conn.got(), []uint32{2}) || end.GetLastBatch() != 2 {
			t.Fatalf("got %v and %v", b.conn.got(), end)
		}
		if r := b.room(); r.Phase != pb.Phase_RESULT || !r.Members[0].Finished || r.Members[0].Connected {
			t.Fatalf("%v", r)
		}
		w.join(1, private())
		b.say(&pb.Again{Round: b.room().Round, Ready: true})
		b.closedWith("PARTNER_LEFT")
	})
	t.Run("and does not", func(t *testing.T) {
		w, _, _, _ := begin(t)
		w.advance(DefaultTimings.ReconnectGrace)
		if len(w.m.rooms)+len(w.m.places)+len(w.m.tokens)+len(w.clock.timers) != 0 {
			t.Fatalf("something is left: %+v", w.m)
		}
	})
}

func TestGivingUpStaysInTheRoom(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	match := w.playing(a, b)
	b.say(&pb.AbandonPlay{MatchId: match})
	if m := a.room().Members[1]; !m.LeftPlay || !m.Connected || a.room().Phase != pb.Phase_PLAYING {
		t.Fatalf("%v", a.room())
	}
	// Who gave up is sent nothing more, and nothing more of theirs is taken.
	a.say(batch(match, 1))
	b.say(batch(match, 1))
	b.say(finished(match, 1))
	if len(b.conn.got())+len(a.conn.got()) != 0 || b.me().Finished {
		t.Fatalf("%v", b.room())
	}
	a.say(finished(match, 1))
	a.phase(pb.Phase_RESULT)
	round := a.room().Round
	b.say(&pb.Again{Round: round, Ready: true})
	a.say(&pb.Again{Round: round, Ready: true})
	a.phase(pb.Phase_SELECT)

	// Both gone without an end, one of them for good: nothing is left to show.
	match = w.playing(a, b)
	b.say(&pb.Leave{})
	a.say(&pb.AbandonPlay{MatchId: match})
	a.closedWith("PARTNER_LEFT")
}

func TestNoPlayLastsForEver(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	match := w.playing(a, b)
	a.say(finished(match, 0))
	w.advance(DefaultTimings.MaxPlay)
	a.phase(pb.Phase_RESULT)
	if !b.me().LeftPlay || a.me().LeftPlay || !a.me().Finished {
		t.Fatalf("%v", a.room())
	}
}

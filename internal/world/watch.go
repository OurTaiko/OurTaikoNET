package world

import (
	"slices"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	duopb "ourtaiko.dev/net/internal/duo/duopb"
	pb "ourtaiko.dev/net/internal/world/worldpb"
)

// WatchConn is one player's Watch stream as the hall sees it. Its methods return at once.
type WatchConn interface {
	Send(*pb.WatchEvent)
	// CatchUp queues what a play has had so far.
	CatchUp(*catchUp)
	// End ends the stream with a status.
	End(err error)
}

var (
	errNotInHall = status.Error(codes.FailedPrecondition, "NOT_IN_HALL")
	errReplaced  = status.Error(codes.Aborted, "REPLACED")
)

/* ---------- who watches ---------- */

// watcher is a player's Watch stream. They have one at a time.
type watcher struct {
	h    *Hall
	p    *person
	conn WatchConn
	// cabinets are those subscribed to.
	cabinets []*cabinet
	// late are the plays the player asked for too often (Hall.mayShow): nothing of one is told until
	// its time has come and it is sent so far.
	late map[*cabinet]*latePlay
}

type latePlay struct {
	play  *play
	timer *timer
}

func newWatcher(p *person, conn WatchConn) *watcher {
	return &watcher{h: p.h, p: p, conn: conn, late: map[*cabinet]*latePlay{}}
}

// inTime forgets the play that is late at a cabinet, if any.
func (w *watcher) inTime(c *cabinet) {
	if late := w.late[c]; late != nil {
		late.timer.cancel()
		delete(w.late, c)
	}
}

// showKey is an account that is sent plays so far at a cabinet, on however many streams.
type showKey struct {
	userID string
	c      *cabinet
}

// mayShow says how long an account has to wait until it may be sent a play so far at a cabinet, and
// counts it when that is nothing: showBurst times in a row, then once in showEvery.
func (h *Hall) mayShow(key showKey) (wait time.Duration) {
	now := h.now()
	// shown is when all of showBurst are there again.
	for k, full := range h.shown {
		if !now.Before(full) {
			delete(h.shown, k)
		}
	}
	full, ok := h.shown[key]
	if !ok {
		full = now
	}
	full = full.Add(showEvery)
	if wait = full.Sub(now) - showBurst*showEvery; wait > 0 {
		return wait
	}
	h.shown[key] = full
	return 0
}

// Watch is a stream that watches cabinets, of an account that has a place in the hall.
func (h *Hall) Watch(userID string, conn WatchConn) (w *watcher, err error) {
	if !h.call(func() {
		p := h.byID[userID]
		if p == nil {
			err = errNotInHall
			return
		}
		if p.watch != nil {
			h.endWatch(p.watch, errReplaced)
		}
		w = newWatcher(p, conn)
		p.watch = w
	}) {
		err = errNotInHall
	}
	return w, err
}

// Handle is one message of the stream. ClockPing is not for the hall: the server answers it.
func (w *watcher) Handle(request *pb.WatchRequest) {
	w.h.post(func() {
		if w.p.watch != w {
			return
		}
		switch m := request.GetKind().(type) {
		case *pb.WatchRequest_Subscribe:
			w.subscribe(m.Subscribe)
		case *pb.WatchRequest_Unsubscribe:
			if c, err := w.h.cabinet(m.Unsubscribe.GetCabinetId()); err == nil {
				w.unsubscribe(c)
			}
		}
	})
}

// Disconnected is called when the stream ended.
func (w *watcher) Disconnected() { w.h.post(func() { w.h.endWatch(w, nil) }) }

func (h *Hall) endWatch(w *watcher, err error) {
	if w.p.watch != w {
		return
	}
	w.p.watch = nil
	for len(w.cabinets) > 0 {
		w.unsubscribe(w.cabinets[0])
	}
	w.conn.End(err)
}

func (w *watcher) refuse(cabinet uint32, code, message string) {
	w.conn.Send(&pb.WatchEvent{Kind: &pb.WatchEvent_Refused{Refused: &pb.WatchRefused{CabinetId: cabinet, Code: code, Message: message}}})
}

func (w *watcher) subscribe(m *pb.Subscribe) {
	c, err := w.h.cabinet(m.GetCabinetId())
	if err != nil {
		w.refuse(m.GetCabinetId(), err.Code, err.Message)
		return
	}
	already := slices.Contains(w.cabinets, c)
	if !already {
		if len(w.cabinets) >= w.h.set().WatchCabinets {
			w.refuse(c.id(), "TOO_MANY_CABINETS", "No more cabinets can be watched at once")
			return
		}
		w.cabinets = append(w.cabinets, c)
		c.watchers, c.recounted = append(c.watchers, w), true
	}
	p := c.play
	if p != nil && m.GetMatchId() == p.matchID {
		w.show(p, m.GetHave())
		return
	}
	if m.GetMatchId() != "" {
		// The rest of it is gone, and so are its results: only that it is over can be told.
		if late := w.late[c]; late != nil && late.play.matchID == m.GetMatchId() {
			w.inTime(c)
		}
		w.conn.Send(&pb.WatchEvent{Kind: &pb.WatchEvent_End{End: &pb.WatchEnd{CabinetId: c.id(), MatchId: m.GetMatchId()}}})
	}
	// Who watched already has been told of what is played now.
	if p != nil && !p.over && !already {
		w.show(p, nil)
	}
}

// show sends a play so far, at once or as soon as the player may be sent another.
func (w *watcher) show(p *play, have []uint32) {
	w.inTime(p.c)
	if wait := w.h.mayShow(showKey{w.p.UserID, p.c}); wait > 0 {
		w.late[p.c] = &latePlay{p, w.h.after(wait, func() { w.show(p, have) })}
		return
	}
	p.show(w, have)
}

func (w *watcher) unsubscribe(c *cabinet) {
	if !slices.Contains(w.cabinets, c) {
		return
	}
	w.inTime(c)
	w.cabinets = slices.DeleteFunc(w.cabinets, func(x *cabinet) bool { return x == c })
	c.watchers, c.recounted = slices.DeleteFunc(slices.Clone(c.watchers), func(x *watcher) bool { return x == w }), true
}

/* ---------- what is watched ---------- */

// play is a song as its watchers are told of it: the batches of every seat, which go out together
// up to the sync point (advance).
type play struct {
	c       *cabinet
	matchID string
	startMs float64
	begin   *pb.WatchEvent
	// seats are those who play, 1P first.
	seats []*playSeat
	// sync is how far the play may be shown; nothing until something of every seat is out.
	sync float64
	// over: everything has been sent, WatchEnd too.
	over bool
}

type playSeat struct {
	seat int
	lane
	batches []*duopb.InputBatch
	// ended is FINISHED or LEFT once the last batch is out.
	ended  pb.SeatStatus_State
	finish *duopb.FinishPlay
	// newsAt is when the seat last got further, on the tables' clock; timer runs while the watchers
	// have everything of it.
	newsAt float64
	timer  *timer
}

func newPlay(c *cabinet, room *duopb.Room, startMs float64, digests [2]string) *play {
	p := &play{c: c, matchID: room.MatchId, startMs: startMs, sync: nothing}
	p.begin = &pb.WatchEvent{Kind: &pb.WatchEvent_Begin{Begin: &pb.WatchBegin{
		CabinetId: c.id(), Room: room, StartServerMs: startMs, DelayMs: millis(c.h.set().WatchDelay), Rules: c.rules,
		Digest_1P: digests[0], Digest_2P: digests[1],
	}}}
	for _, m := range room.Members {
		// Nobody has anything to say before the song begins.
		p.seats = append(p.seats, &playSeat{seat: int(m.Seat) - 1, newsAt: max(startMs, c.h.deps.Tables.ClockMs())})
	}
	for _, w := range c.watchers {
		w.inTime(c)
		p.show(w, nil)
	}
	p.step()
	return p
}

// show tells one who begins to watch, or comes back, of the play so far. have is how many batches
// of 1P and of 2P they hold.
func (p *play) show(w *watcher, have []uint32) {
	// The cabinet may have other players by now, or none.
	if w.p.rules != p.begin.GetBegin().Rules {
		w.refuse(p.c.id(), errRulesMismatch.Code, errRulesMismatch.Message)
		w.unsubscribe(p.c)
		return
	}
	w.conn.Send(p.begin)
	u := &catchUp{cabinet: p.c.id(), matchID: p.matchID, sync: p.sync}
	for _, s := range p.seats {
		if s.stalled && s.ended == 0 {
			w.conn.Send(p.status(s, pb.SeatStatus_STALLED))
		}
		held := 0
		if s.seat < len(have) {
			held = min(int(have[s.seat]), s.released)
		}
		u.seats = append(u.seats, catchUpSeat{seat: s.seat, batches: s.batches[held:s.released], covered: max(s.covered(held), nothing)})
	}
	if p.sync > nothing || slices.ContainsFunc(u.seats, func(s catchUpSeat) bool { return len(s.batches) > 0 }) {
		w.conn.CatchUp(u)
	}
	for _, s := range p.seats {
		if s.ended != 0 {
			w.conn.Send(p.status(s, s.ended))
		}
	}
	if p.over {
		w.conn.Send(p.end())
	}
}

func (p *play) tell(event *pb.WatchEvent) {
	for _, w := range p.c.watchers {
		if w.late[p.c] == nil {
			w.conn.Send(event)
		}
	}
}

func (p *play) status(s *playSeat, state pb.SeatStatus_State) *pb.WatchEvent {
	return &pb.WatchEvent{Kind: &pb.WatchEvent_Seat{Seat: &pb.SeatStatus{CabinetId: p.c.id(), MatchId: p.matchID, Seat: pbSeat(s.seat), State: state}}}
}

func (p *play) end() *pb.WatchEvent {
	return &pb.WatchEvent{Kind: &pb.WatchEvent_End{End: &pb.WatchEnd{CabinetId: p.c.id(), MatchId: p.matchID, Stats: p.stats()}}}
}

// stats are the counts of the seats that finished.
func (p *play) stats() (stats []*pb.SeatStats) {
	for _, s := range p.seats {
		if s.finish != nil {
			stats = append(stats, &pb.SeatStats{Seat: pbSeat(s.seat), Stats: s.finish.Stats})
		}
	}
	return stats
}

// of is a seat that still plays, nil when there is none such.
func (p *play) of(seat int) *playSeat {
	for _, s := range p.seats {
		if s.seat == seat && !s.done {
			return s
		}
	}
	return nil
}

// elapsed is the song's time now. Nobody has played further, whatever their game says: the sync point
// promises that nothing before it is missing, which nobody can of a time that has not come.
func (p *play) elapsed() float64 { return p.c.h.deps.Tables.ClockMs() - p.startMs }

func (p *play) batch(seat int, b *duopb.InputBatch) {
	s := p.of(seat)
	if s == nil {
		return
	}
	progress := max(min(b.ProgressMs, p.elapsed()), s.mark())
	if progress > s.mark() {
		s.newsAt = p.c.h.deps.Tables.ClockMs()
		s.timer.cancel()
		s.timer = nil
	}
	s.batches, s.progress = append(s.batches, b), append(s.progress, progress)
	p.step()
}

func (p *play) finished(seat int, finish *duopb.FinishPlay) {
	if s := p.of(seat); s != nil {
		s.finish = finish
		p.close(s, max(min(finish.FinalMs, p.elapsed()), s.mark()))
		p.step()
	}
}

func (p *play) leftBy(seat int) {
	if s := p.of(seat); s != nil {
		p.close(s, s.mark())
		p.step()
	}
}

func (p *play) close(s *playSeat, end float64) {
	s.done, s.end = true, end
	s.timer.cancel()
	s.timer = nil
}

// stop is the end of the play for whoever has not finished.
func (p *play) stop() {
	for _, s := range p.seats {
		if !s.done {
			p.close(s, s.mark())
		}
	}
	p.step()
}

// step sends what may be shown now.
func (p *play) step() {
	if p.over {
		return
	}
	h := p.c.h
	lanes := make([]lane, len(p.seats))
	for i, s := range p.seats {
		lanes[i] = s.lane
	}
	release, sync, back := advance(lanes, p.sync)
	var batches []*pb.SeatBatch
	for i, s := range p.seats {
		for _, b := range s.batches[s.released:release[i]] {
			batches = append(batches, &pb.SeatBatch{Seat: pbSeat(s.seat), Batch: b})
		}
		s.released = release[i]
	}
	if len(batches) > 0 || sync > p.sync {
		p.sync = sync
		if sync > nothing {
			h.metrics.watchLag.add(p.elapsed() - sync)
		}
		p.tell(&pb.WatchEvent{Kind: &pb.WatchEvent_Frame{Frame: &pb.WatchFrame{CabinetId: p.c.id(), MatchId: p.matchID, SyncMs: sync, Batches: batches}}})
	}
	over := true
	for i, s := range p.seats {
		if back[i] {
			s.stalled = false
			if !s.done {
				p.tell(p.status(s, pb.SeatStatus_LIVE))
			}
		}
		if s.done && s.ended == 0 && s.released == len(s.batches) {
			s.ended = pb.SeatStatus_LEFT
			if s.finish != nil {
				s.ended = pb.SeatStatus_FINISHED
			}
			p.tell(p.status(s, s.ended))
		}
		over = over && s.ended != 0
		if !s.done && !s.stalled && s.timer == nil && s.released == len(s.batches) {
			wait := time.Duration((s.newsAt - h.deps.Tables.ClockMs()) * float64(time.Millisecond))
			s.timer = h.after(wait+h.set().Stall, func() { p.stalled(s) })
		}
	}
	if over {
		p.over = true
		p.tell(p.end())
	}
}

// stalled is a seat that has sent nothing new for too long after all it had sent was shown: the
// others wait for it no longer.
func (p *play) stalled(s *playSeat) {
	s.timer = nil
	s.lane.stalled = true
	p.c.h.metrics.stalls++
	p.tell(p.status(s, pb.SeatStatus_STALLED))
	p.step()
}

/* ---------- catching up ---------- */

const (
	// nothing is a chart time before everything: the sync_ms of frames that cover nothing yet.
	nothing = -86_400_000
	// The most batches in one frame of catching up.
	catchUpBatches = 256
)

// catchUp is what a play had when somebody began to watch, made into frames as they are written:
// the batches are the play's own, which only grows, so that waiting to be sent they take no
// memory. Only the stream's writer touches it.
type catchUp struct {
	cabinet uint32
	matchID string
	sync    float64
	seats   []catchUpSeat
}

type catchUpSeat struct {
	seat int
	// batches are still to be sent; covered is how far what was sent goes.
	batches []*duopb.InputBatch
	covered float64
}

// next is the next frame, and whether another comes after it. The batches go in the order of their
// progress, so that each frame's sync_ms holds for what has been sent by then.
func (u *catchUp) next() (event *pb.WatchEvent, more bool) {
	frame := &pb.WatchFrame{CabinetId: u.cabinet, MatchId: u.matchID, CatchingUp: true}
	for len(frame.Batches) < catchUpBatches {
		var first *catchUpSeat
		for i := range u.seats {
			if s := &u.seats[i]; len(s.batches) > 0 && (first == nil || s.batches[0].ProgressMs < first.batches[0].ProgressMs) {
				first = s
			}
		}
		if first == nil {
			break
		}
		frame.Batches = append(frame.Batches, &pb.SeatBatch{Seat: pbSeat(first.seat), Batch: first.batches[0]})
		first.covered, first.batches = first.batches[0].ProgressMs, first.batches[1:]
	}
	frame.SyncMs = u.sync
	for _, s := range u.seats {
		if len(s.batches) > 0 {
			frame.SyncMs, more = min(frame.SyncMs, s.covered), true
		}
	}
	return &pb.WatchEvent{Kind: &pb.WatchEvent_Frame{Frame: frame}}, more
}

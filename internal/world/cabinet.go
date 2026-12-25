package world

import (
	"slices"
	"time"

	duopb "ourtaiko.dev/net/internal/duo/duopb"
	"ourtaiko.dev/net/internal/multiplay"
	pb "ourtaiko.dev/net/internal/world/worldpb"
)

// cabinet is one drum cabinet. Its table (duo.Table) keeps the phases of a song; the cabinet adds
// who may sit down, how long each state lasts, and whose turn it is.
type cabinet struct {
	h     *Hall
	index int
	rev   uint64
	state pb.CabinetState
	// since is when the state began. deadline is when it ends by itself, zero when it does not;
	// timer runs where it is the cabinet that ends it, and not its table.
	since    time.Time
	deadline time.Time
	timer    *timer

	queue []*entry
	// queued is since when anybody queues.
	queued time.Time
	offer  *offer

	seats [2]*seat
	// open: 1P waits for a second player.
	open     bool
	table    Table
	listener *listener
	// room is the table's last snapshot, nil until somebody has come.
	room *duopb.Room
	// rules are those of the players at the table.
	rules int32
	// songs is how many this turn has had. told: the players know that it was the last.
	songs int
	told  bool
	// step is what the deadline of CHOOSING or RESULT is for, and chooseBy when a song must have
	// begun at the latest, zero until choosing begins.
	step     roomStep
	chooseBy time.Time

	// play is the last one of the table's.
	play *play
	// watchers are who subscribed, in the order they did.
	watchers []*watcher

	// changed: everybody is to be told, and recounted: of how many watch, which can wait longer;
	// toldAt is when they last were.
	changed, recounted bool
	toldAt             time.Time
}

// seat is a place at a cabinet that was given to somebody.
type seat struct {
	p *person
	// joined: their Seat stream has come. Until then timer runs, to the time `until`.
	joined bool
	until  time.Time
	timer  *timer
}

// roomStep is what of a room a time limit is for: it begins anew when any of it changes.
type roomStep struct {
	phase   duopb.Phase
	round   int32
	chooser duopb.Seat
	players int
}

func (c *cabinet) id() uint32 { return uint32(c.index + 1) }

func (h *Hall) cabinet(id uint32) (*cabinet, *multiplay.Error) {
	if id < 1 || int(id) > len(h.cabinets) {
		return nil, refuse("NO_SUCH_CABINET", "There is no such cabinet")
	}
	return h.cabinets[id-1], nil
}

func (c *cabinet) message() *pb.Cabinet {
	m := &pb.Cabinet{
		Id: c.id(), Rev: c.rev, State: c.state, ServerTimeMs: c.h.now().UnixMilli(),
		SongsThisTurn: uint32(c.songs), Rules: c.rules, Watchers: uint32(len(c.watchers)),
	}
	if !c.deadline.IsZero() {
		m.DeadlineMs = c.deadline.UnixMilli()
	}
	for _, e := range c.queue {
		m.Queue = append(m.Queue, e.message())
	}
	if len(c.queue) > 0 {
		m.SongsPerTurn = uint32(c.h.set().SongsPerTurn)
	}
	switch c.state {
	case pb.CabinetState_WAITING_2P, pb.CabinetState_CHOOSING, pb.CabinetState_PLAYING, pb.CabinetState_RESULT:
		m.Room = forTheHall(c.room)
	}
	if c.state == pb.CabinetState_PLAYING && c.room.Phase == duopb.Phase_PLAYING && c.play != nil {
		m.StartServerMs, m.WatchDelayMs = c.play.startMs, millis(c.h.set().WatchDelay)
	}
	if c.state == pb.CabinetState_RESULT && c.play != nil {
		m.Stats = c.play.stats()
	}
	return m
}

// forTheHall is a room as everybody is told of it: without the notes ランダム flipped, however many a
// player's game says they are, and with the chart's description, by far the largest part of what is
// left, only while the song is loaded, for who is going to watch. A play itself comes with both
// (WatchBegin). What else a player sends of it (Member.setup) is of a bounded size.
func forTheHall(r *duopb.Room) *duopb.Room {
	told := &duopb.Room{
		Code: r.Code, Phase: r.Phase, Round: r.Round, DeadlineMs: r.DeadlineMs, ServerTimeMs: r.ServerTimeMs, Chooser: r.Chooser,
		Song: r.Song, MatchId: r.MatchId, Completed: r.Completed, StageSeed: r.StageSeed,
	}
	if s := r.Song; s != nil && r.Phase != duopb.Phase_LOADING && r.Phase != duopb.Phase_STARTING {
		told.Song = &duopb.Song{Source: s.Source, ChartId: s.ChartId, Title: s.Title, Subtitle: s.Subtitle}
	}
	for _, m := range r.Members {
		told.Members = append(told.Members, &duopb.Member{
			Seat: m.Seat, UserId: m.UserId, Nickname: m.Nickname, AvatarUrl: m.AvatarUrl, Connected: m.Connected,
			Setup: m.Setup, Ready: m.Ready, Prepared: m.Prepared, Loaded: m.Loaded,
			Finished: m.Finished, LeftPlay: m.LeftPlay, Again: m.Again,
		})
	}
	return told
}

/* ---------- states ---------- */

func (c *cabinet) enter(state pb.CabinetState) {
	c.changed = true
	if c.state == state {
		return
	}
	now := c.h.now()
	c.h.metrics.inState(c.state, now.Sub(c.since))
	c.state, c.since = state, now
	c.timer.cancel()
	c.deadline = time.Time{}
}

// until sets when the cabinet ends the state.
func (c *cabinet) until(deadline time.Time) {
	if c.deadline.Equal(deadline) && c.timer != nil && !c.timer.dead {
		return
	}
	c.timer.cancel()
	c.changed, c.deadline = true, deadline
	c.timer = c.h.after(deadline.Sub(c.h.now()), c.expired)
}

// consider goes over what follows from the queue, the seats and draining for the state the cabinet
// is in: who is to be asked, how long 1P may wait, whether the turn is over. It is called whenever
// one of them changed.
func (c *cabinet) consider() {
	h := c.h
	if len(c.queue) == 0 {
		c.queued = time.Time{}
	} else if c.queued.IsZero() {
		c.queued = h.now()
	}
	if c.offer != nil && !c.offer.stands() {
		c.offer.end()
	}
	switch {
	case c.table == nil && len(c.queue) == 0:
		c.enter(pb.CabinetState_IDLE)
	case c.table == nil:
		c.enter(pb.CabinetState_HANDOVER)
		if c.offer == nil && !h.draining {
			c.ask(pb.Offer_TURN, nil)
		}
	case c.state == pb.CabinetState_WAITING_2P:
		deadline := c.since.Add(h.set().Wait)
		if len(c.queue) > 0 {
			from := c.queued
			if from.Before(c.since) {
				from = c.since
			}
			if queued := from.Add(h.set().WaitQueued); queued.Before(deadline) {
				deadline = queued
			}
		}
		c.until(deadline)
		if c.seats[1] == nil && c.offer == nil && len(c.queue) > 0 && !h.draining {
			head, host := c.queue[0], c.seats[0].p
			if len(head.people) == 1 && !head.declined && head.people[0].rules == c.rules && !keptApart(head.people[0], host) {
				c.ask(pb.Offer_SECOND_SEAT, host)
			}
		}
	case c.state == pb.CabinetState_RESULT && c.turnOver() && !c.told:
		c.told = true
		for _, s := range c.seats {
			if s != nil {
				s.p.tell(noticeOf(errTurnOver))
			}
		}
	}
}

// expired ends a state whose time is over.
func (c *cabinet) expired() {
	room := c.room
	switch c.state {
	case pb.CabinetState_WAITING_2P:
		// A second player who was given the seat by now is waited for as long as they may take.
		if c.seats[1] == nil {
			c.table.Begin()
		}
	case pb.CabinetState_CHOOSING:
		// Whoever stays has all the time again.
		c.chooseBy = time.Time{}
		if !c.unseatIdle(func(m *duopb.Member) bool {
			return room.Phase == duopb.Phase_SELECT && m.Seat == room.Chooser || room.Phase == duopb.Phase_SETUP && !m.Ready
		}) {
			// Everybody is ready, and one of them has lost the connection or the server drains.
			c.until(c.h.now().Add(c.h.set().Setup))
		}
	case pb.CabinetState_RESULT:
		if c.turnOver() {
			c.clear(errTurnOver.Code, errTurnOver.Message, false)
			return
		}
		if !c.unseatIdle(func(m *duopb.Member) bool { return !m.Again }) {
			// Everybody wants another song, and one of them has lost the connection or the server drains.
			c.until(c.h.now().Add(c.h.set().Result))
		}
	}
}

// unseatIdle takes the seats of the players a state has waited for in vain, and says whether there were
// any. The room may still show one who has left.
func (c *cabinet) unseatIdle(waited func(*duopb.Member) bool) (found bool) {
	for _, m := range c.room.Members {
		if i := int(m.Seat) - 1; waited(m) && c.seats[i] != nil {
			c.unseat(i, "IDLE", "Nothing happened in time", true)
			found = true
		}
	}
	return found
}

var errTurnOver = refuse("TURN_OVER", "Others wait, and the songs of this turn are played")

// turnOver: others wait, and this turn has had its songs.
func (c *cabinet) turnOver() bool {
	return len(c.queue) > 0 && c.songs >= c.h.set().SongsPerTurn
}

/* ---------- seats ---------- */

func (h *Hall) maySit(p *person) *multiplay.Error {
	switch {
	case h.draining:
		return errDraining
	case p.cab != nil:
		return refuse("ALREADY_SEATED", "The player sits at a cabinet")
	}
	return nil
}

// sit gives 1P of a cabinet nobody has or waits for.
func (h *Hall) sit(p *person, id uint32, open bool) *multiplay.Error {
	c, err := h.cabinet(id)
	if err == nil {
		err = h.maySit(p)
	}
	switch {
	case err != nil:
		return err
	case len(c.queue) > 0:
		return refuse("QUEUE_FIRST", "Others wait for this cabinet")
	case c.state != pb.CabinetState_IDLE:
		return refuse("CABINET_BUSY", "Somebody sits at this cabinet")
	}
	c.open = open
	c.give(0, p)
	return nil
}

// takeSeat gives 2P of a cabinet whose 1P waits for somebody.
func (h *Hall) takeSeat(p *person, id uint32) *multiplay.Error {
	c, err := h.cabinet(id)
	if err == nil {
		err = h.maySit(p)
	}
	switch {
	case err != nil:
		return err
	case c.state != pb.CabinetState_WAITING_2P || c.seats[1] != nil:
		return errNotOpen
	case len(c.queue) > 0 && !slices.Equal(c.queue[0].people, []*person{p}):
		return refuse("QUEUE_FIRST", "Others wait for this cabinet")
	case p.rules != c.rules:
		return errRulesMismatch
	}
	return c.give(1, p)
}

var errNotOpen = refuse("NOT_OPEN", "Nobody waits for a second player here")

func (c *cabinet) ticket(seat int, ticket string) *pb.ServerMessage {
	return &pb.ServerMessage{Kind: &pb.ServerMessage_SeatTicket{SeatTicket: &pb.SeatTicket{CabinetId: c.id(), Seat: pbSeat(seat), Ticket: ticket, Open: c.open}}}
}

// give seats a player: they leave every queue, stand at the drum, and get the ticket their Seat
// stream comes with. 2P is refused to who is to be kept apart from 1P, and once the table has begun
// without them.
func (c *cabinet) give(i int, p *person) *multiplay.Error {
	h := c.h
	if host := c.seats[0]; host != nil && keptApart(p, host.p) {
		return errBlocked
	}
	if c.table == nil {
		c.rules, c.listener = p.rules, &listener{c}
		c.table = h.deps.Tables.Open(c.rules, c.listener)
	}
	ticket := c.table.Invite(p.UserID, i)
	if ticket == "" && c.seats[0] != nil {
		return errNotOpen
	}
	s := &seat{p: p, until: h.now().Add(h.set().Join)}
	c.seats[i], p.cab, p.seat = s, c, i
	s.timer = h.after(h.set().Join, func() { c.unseat(i, "SEAT_TIMEOUT", "The seat was not taken in time", true) })
	if c.state != pb.CabinetState_WAITING_2P {
		c.enter(pb.CabinetState_SEATED)
		c.deadline = s.until
	}
	h.put(p, h.plan.seat(c.index, i))
	p.tell(c.ticket(i, ticket))
	h.endInvitesOf(p, refuse("PARTY_UNAVAILABLE", "The other player sat down at a cabinet"))
	h.dequeue(p)
	c.consider()
	return nil
}

// release takes a seat back; the player stands a step behind it.
func (c *cabinet) release(i int, code string, lost bool) {
	s := c.seats[i]
	c.seats[i], c.changed = nil, true
	s.timer.cancel()
	s.p.cab = nil
	c.h.put(s.p, c.h.plan.behind(c.index, i))
	if lost {
		s.p.tell(notice("SEAT_LOST", code))
	}
	if s.p.overdue {
		c.h.gone(s.p, "", "")
	}
}

// unseat ends a player's time at the cabinet; whoever is left goes on alone. lost: it was not the
// player who asked for it.
func (c *cabinet) unseat(i int, code, message string, lost bool) {
	if c.seats[i] == nil {
		return
	}
	c.table.Remove(c.seats[i].p.UserID, code, message)
	c.release(i, code, lost)
	if c.seats == [2]*seat{} {
		c.vacate(code, message)
		return
	}
	if i == 0 && c.state == pb.CabinetState_WAITING_2P {
		// The second player has the seat and has not come yet. They begin alone when they do.
		c.open = false
		c.enter(pb.CabinetState_SEATED)
		c.deadline = c.seats[1].until
	}
	c.settle()
	c.consider()
}

// clear takes the seats back.
func (c *cabinet) clear(code, message string, lost bool) {
	for i, s := range c.seats {
		if s != nil {
			c.release(i, code, lost)
		}
	}
	c.vacate(code, message)
}

// vacate gives the cabinet, at which nobody sits any more, to whoever is next.
func (c *cabinet) vacate(code, message string) {
	c.table.Close(code, message)
	if c.play != nil {
		c.play.stop()
		c.play = nil
	}
	c.table, c.listener, c.room, c.rules = nil, nil, nil, 0
	c.open, c.songs, c.step, c.chooseBy = false, 0, roomStep{}, time.Time{}
	for _, e := range c.queue {
		e.declined = false
	}
	c.consider()
}

/* ---------- what the table says ---------- */

// roomed is the table's room after something in it changed.
func (c *cabinet) roomed(room *duopb.Room) {
	c.room, c.changed = room, true
	for _, m := range room.Members {
		s := c.seats[m.Seat-1]
		switch {
		case !m.Connected:
		case s == nil || s.p.UserID != m.UserId:
			// They came with a ticket at the moment their time was over.
			c.table.Remove(m.UserId, "SEAT_TIMEOUT", "The seat was not taken in time")
		case !s.joined:
			s.joined = true
			s.timer.cancel()
		}
	}
	set := c.h.set()
	switch room.Phase {
	case duopb.Phase_WAITING:
		c.settle()
	case duopb.Phase_SELECT, duopb.Phase_SETUP:
		if c.state == pb.CabinetState_RESULT && c.turnOver() {
			c.clear(errTurnOver.Code, errTurnOver.Message, false)
			return
		}
		c.enter(pb.CabinetState_CHOOSING)
		if c.chooseBy.IsZero() {
			c.chooseBy = c.h.now().Add(set.Choosing)
		}
		if room.Phase == duopb.Phase_SELECT {
			c.limit(set.Pick)
		} else {
			c.limit(set.Setup)
		}
	case duopb.Phase_LOADING, duopb.Phase_STARTING, duopb.Phase_PLAYING:
		c.enter(pb.CabinetState_PLAYING)
		c.step = roomStep{}
		// The table ends these itself.
		c.deadline = time.UnixMilli(room.DeadlineMs)
	case duopb.Phase_RESULT:
		if c.state != pb.CabinetState_RESULT {
			c.enter(pb.CabinetState_RESULT)
			c.songs++
			c.told, c.chooseBy = false, time.Time{}
			if c.play != nil {
				c.play.stop()
			}
		}
		c.limit(set.Result)
	}
	c.consider()
}

// limit gives a step of the room its time, once.
func (c *cabinet) limit(d time.Duration) {
	step := roomStep{phase: c.room.Phase, round: c.room.Round, chooser: c.room.Chooser}
	for _, s := range c.seats {
		if s != nil {
			step.players++
		}
	}
	if step == c.step {
		return
	}
	c.step = step
	deadline := c.h.now().Add(d)
	if !c.chooseBy.IsZero() && c.chooseBy.Before(deadline) {
		deadline = c.chooseBy
	}
	c.until(deadline)
}

// settle goes on once everybody who was given a seat has come: one waits for a second player or
// begins alone; two begin by themselves.
func (c *cabinet) settle() {
	if c.room.GetPhase() != duopb.Phase_WAITING {
		return
	}
	joined := 0
	for _, s := range c.seats {
		if s != nil && !s.joined {
			return
		}
		if s != nil {
			joined++
		}
	}
	switch {
	case joined != 1:
	case c.open:
		c.enter(pb.CabinetState_WAITING_2P)
	default:
		c.table.Begin()
	}
}

// started is the start of a song that everybody agreed to.
func (c *cabinet) started(room *duopb.Room, startMs float64, digests [2]string) {
	c.play = newPlay(c, room, startMs, digests)
	c.changed = true
}

// goneFrom is a player who left the table by themselves, or was away too long.
func (c *cabinet) goneFrom(userID string, i int, code string) {
	if s := c.seats[i]; s == nil || s.p.UserID != userID {
		return
	}
	if code == "" {
		c.unseat(i, "DROPPED", "The connection was lost for too long", true)
	} else {
		c.unseat(i, code, "Left the cabinet", code != "LEFT")
	}
}

// emptied: the table is closed, and with it the seats of who had not come yet.
func (c *cabinet) emptied() { c.clear("SEAT_TIMEOUT", "The table is closed", true) }

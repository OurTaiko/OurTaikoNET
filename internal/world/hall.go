package world

import (
	"time"

	duopb "ourtaiko.dev/net/internal/duo/duopb"
	"ourtaiko.dev/net/internal/multiplay"
	pb "ourtaiko.dev/net/internal/world/worldpb"
)

// recountEvery is how often everybody is told at most that a cabinet has more watchers or fewer,
// and nothing else about it: people come and go in front of one all the time.
const recountEvery = time.Second

// Hall is one hall: who is in it, its cabinets, and the plays that are watched. Everything in it
// belongs to its loop; what is called from outside posts to it.
type Hall struct {
	deps Deps
	plan Plan
	loop *loop

	// people are in the order they came.
	people  []*person
	byID    map[string]*person
	byToken map[string]*person
	// removed are the accounts a moderator took out, and until when.
	removed map[string]time.Time
	// invited is when one of two last asked the other to queue as two, for inviteAgain.
	invited map[[2]string]time.Time
	// shown is of who was sent plays so far a while ago (mayShow).
	shown    map[showKey]time.Time
	cabinets []*cabinet
	invites  []*invite
	// lastID is the last number given to an offer or an invitation.
	lastID uint64
	// lastNumber is the last number given to a player.
	lastNumber uint32
	// draining: the server is about to be replaced. What is played goes on, nobody sits down.
	draining bool

	// What the others are to be told of at the end of this step (flush).
	changed []*person
	left    []string
	// ticked is when moves were last taken; tick is the next time, set while there is something to
	// tell then.
	ticked time.Time
	tick   *timer

	metrics metrics
}

// NewHall makes an empty hall. Run makes it live.
func NewHall(plan Plan, deps Deps) *Hall {
	h := &Hall{deps: deps.withDefaults(), plan: plan, loop: newLoop(), byID: map[string]*person{}, byToken: map[string]*person{}, removed: map[string]time.Time{}, invited: map[[2]string]time.Time{}, shown: map[showKey]time.Time{}}
	h.metrics.init()
	for i := range plan.Cabinets {
		h.cabinets = append(h.cabinets, &cabinet{h: h, index: i, rev: 1, state: pb.CabinetState_IDLE, since: h.now()})
	}
	return h
}

// Run runs the hall's loop until Close.
func (h *Hall) Run() { h.loop.run() }

func (h *Hall) now() time.Time { return h.deps.Now() }
func (h *Hall) set() Settings  { return h.deps.Settings }

// post has the loop do f and then tell everybody what changed.
func (h *Hall) post(f func()) bool { return h.loop.post(func() { f(); h.flush() }) }

// call is post and waits until it is done; false when the hall is closed.
func (h *Hall) call(f func()) bool { return h.loop.call(func() { f(); h.flush() }) }

// Conn is one player's Connect stream as the hall sees it. Its methods return at once.
type Conn interface {
	// Send queues a message.
	Send(*pb.ServerMessage)
	// Moved queues where people are now. Only the newest of each is kept while it waits.
	Moved(positions []*pb.Position, serverMs float64)
	// Close sends `closed` and ends the stream. Nothing is sent after it.
	Close(code, message string)
}

// Drain makes the hall ready for the server to be replaced (on), or takes that back (off).
func (h *Hall) Drain(on bool) {
	h.call(func() {
		if h.draining == on {
			return
		}
		h.draining = on
		notice := notice("DRAIN_ENDED", "The server stays: cabinets are given again")
		if on {
			notice = noticeOf(errDraining)
			for len(h.invites) > 0 {
				h.endInvite(h.invites[0], errDraining)
			}
		}
		h.tellAll(notice, nil)
		for _, c := range h.cabinets {
			c.consider()
		}
	})
}

var errDraining = refuse("DRAINING", "The server is about to restart: nobody sits down now")

// Close sends everybody away (DRAINING) and ends the loop.
func (h *Hall) Close() {
	h.call(func() {
		h.draining = true
		for len(h.people) > 0 {
			h.gone(h.people[0], "DRAINING", "The server is restarting")
		}
	})
	h.loop.end()
}

// Remove takes an account out of the hall and keeps it out for a while.
func (h *Hall) Remove(userID string, during time.Duration) {
	h.call(func() {
		now := h.now()
		for id, until := range h.removed {
			if !now.Before(until) {
				delete(h.removed, id)
			}
		}
		h.removed[userID] = now.Add(during)
		if p := h.byID[userID]; p != nil {
			h.gone(p, errRemoved.Code, errRemoved.Message)
		}
	})
}

var errRemoved = refuse("REMOVED", "A moderator took this account out of the hall")

// Has says whether an account has a place in the hall.
func (h *Hall) Has(userID string) (here bool) {
	h.call(func() { here = h.byID[userID] != nil })
	return here
}

/* ---------- telling ---------- */

func notice(code, message string) *pb.ServerMessage {
	return &pb.ServerMessage{Kind: &pb.ServerMessage_Notice{Notice: &pb.Notice{Code: code, Message: message}}}
}

func noticeOf(err *multiplay.Error) *pb.ServerMessage { return notice(err.Code, err.Message) }

// tellAll sends a message to everybody who is connected, except one.
func (h *Hall) tellAll(m *pb.ServerMessage, except *person) {
	for _, p := range h.people {
		if p != except {
			p.tell(m)
		}
	}
}

// flush tells everybody what the step before it changed: who came, changed and went at once, a
// cabinet at most once in PositionInterval, since the options of a play can change with every key.
func (h *Hall) flush() {
	if len(h.changed)+len(h.left) > 0 {
		roster := &pb.Roster{Left: h.left}
		for _, p := range h.changed {
			p.changed = false
			if h.byID[p.UserID] == p {
				roster.Changed = append(roster.Changed, p.message())
			}
		}
		h.changed, h.left = nil, nil
		h.tellAll(&pb.ServerMessage{Kind: &pb.ServerMessage_Roster{Roster: roster}}, nil)
	}
	now := h.now()
	for _, c := range h.cabinets {
		if !c.changed && !c.recounted {
			continue
		}
		wait := h.set().PositionInterval
		if !c.changed {
			wait = max(wait, recountEvery)
		}
		if now.Sub(c.toldAt) < wait {
			h.arm()
			continue
		}
		c.changed, c.recounted, c.toldAt = false, false, now
		c.rev++
		h.tellAll(&pb.ServerMessage{Kind: &pb.ServerMessage_Cabinet{Cabinet: c.message()}}, nil)
	}
}

// arm has the hall look again at who moved and what changed, PositionInterval after the last time.
func (h *Hall) arm() {
	if h.tick != nil {
		return
	}
	h.tick = h.after(h.set().PositionInterval-h.now().Sub(h.ticked), func() {
		h.tick, h.ticked = nil, h.now()
		h.takeMoves()
	})
}

func (h *Hall) nextID() uint64 {
	h.lastID++
	return h.lastID
}

func (h *Hall) lobby() *pb.Lobby {
	p := h.plan
	return &pb.Lobby{
		Id: p.ID, Name: p.Name, Scene: p.Scene, Capacity: uint32(h.set().Capacity),
		MinX: float32(p.MinX), MaxX: float32(p.MaxX), MinZ: float32(p.MinZ), MaxZ: float32(p.MaxZ),
		SpawnX: float32(p.Spawn.X), SpawnZ: float32(p.Spawn.Z), SpawnYaw: float32(p.Spawn.Yaw),
	}
}

// listener is what a cabinet's table talks to. A table is heard only as long as it is the
// cabinet's.
type listener struct{ c *cabinet }

func (l *listener) hear(f func(c *cabinet)) {
	l.c.h.post(func() {
		if l.c.listener == l {
			f(l.c)
		}
	})
}

func (l *listener) Room(room *duopb.Room) { l.hear(func(c *cabinet) { c.roomed(room) }) }

func (l *listener) Started(room *duopb.Room, startServerMs float64, digests [2]string) {
	l.hear(func(c *cabinet) { c.started(room, startServerMs, digests) })
}

func (l *listener) Batch(matchID string, seat int, batch *duopb.InputBatch) {
	l.played(matchID, func(p *play) { p.batch(seat, batch) })
}

func (l *listener) Seat(matchID string, seat int, connected, left bool) {
	if left {
		l.played(matchID, func(p *play) { p.leftBy(seat) })
	}
}

func (l *listener) Finished(matchID string, seat int, finish *duopb.FinishPlay) {
	l.played(matchID, func(p *play) { p.finished(seat, finish) })
}

func (l *listener) played(matchID string, f func(p *play)) {
	l.hear(func(c *cabinet) {
		if c.play != nil && c.play.matchID == matchID {
			f(c.play)
		}
	})
}

func (l *listener) Gone(userID string, seat int, code string) {
	l.hear(func(c *cabinet) { c.goneFrom(userID, seat, code) })
}

func (l *listener) Emptied() { l.hear((*cabinet).emptied) }

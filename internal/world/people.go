package world

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sync"
	"time"

	"ourtaiko.dev/net/internal/multiplay"
	pb "ourtaiko.dev/net/internal/world/worldpb"
)

// person is one account's place in the hall.
type person struct {
	multiplay.Player
	h     *Hall
	rules int32
	// number is what positions call them.
	number uint32
	// token takes the place back after a lost connection.
	token string
	// conn is nil while the connection is lost: awayTimer runs then, and queueTimer while a place
	// in a queue is kept. overdue: the time is over, and only the seat keeps them.
	conn                  Conn
	awayTimer, queueTimer *timer
	overdue               bool

	at   Pose
	gait pb.Gait
	// wish is the newest move, taken at the next tick. reach is how far the player may go at once,
	// as of reachAt.
	wish    *pb.Move
	reach   float64
	reachAt time.Time

	// The cabinet the player sits at, if any.
	cab   *cabinet
	seat  int
	entry *entry
	watch *watcher
	// apart are the accounts to keep apart from this one.
	apart map[string]bool
	// asking: the site is asked for them. askAgain: they have changed since.
	asking, askAgain bool
	// emotedAt is when the player last made a gesture.
	emotedAt time.Time
	// changed: the player is in Hall.changed.
	changed bool
}

func (p *person) tell(m *pb.ServerMessage) {
	if p.conn != nil {
		p.conn.Send(m)
	}
}

func (p *person) message() *pb.Player {
	m := &pb.Player{
		UserId: p.UserID, Nickname: p.Nickname, AvatarUrl: p.AvatarURL,
		X: float32(p.at.X), Z: float32(p.at.Z), Yaw: float32(p.at.Yaw), Gait: p.gait,
		Away: p.conn == nil, Rules: p.rules, Number: p.number,
	}
	if p.cab != nil {
		m.CabinetId, m.Seat = p.cab.id(), pbSeat(p.seat)
	}
	return m
}

// touch has everybody told of the player anew.
func (p *person) touch() {
	if !p.changed {
		p.changed = true
		p.h.changed = append(p.h.changed, p)
	}
}

func keptApart(a, b *person) bool { return a.apart[b.UserID] || b.apart[a.UserID] }

// Guest is one Connect stream's way to the hall. Its methods post to the loop.
type Guest struct {
	h      *Hall
	player multiplay.Player
	conn   Conn
	// self is nil until the player is in. Only the loop touches it.
	self *person

	// move is the newest one the loop has not taken yet.
	mu   sync.Mutex
	move *pb.Move
}

// Guest is a stream of a player, whose first message must be `enter`.
func (h *Hall) Guest(player multiplay.Player, conn Conn) *Guest {
	return &Guest{h: h, player: player, conn: conn}
}

// Handle is one message of the player. ClockPing is not for the hall: the server answers it.
func (g *Guest) Handle(message *pb.ClientMessage) {
	if move := message.GetMove(); move != nil {
		// However many come, one step of the loop at a time has to do with them.
		g.mu.Lock()
		waiting := g.move != nil
		g.move = move
		g.mu.Unlock()
		if !waiting {
			g.h.post(g.moved)
		}
		return
	}
	g.h.post(func() { g.handle(message) })
}

// Disconnected is called when the stream ended, however it did.
func (g *Guest) Disconnected() { g.h.post(func() { g.h.disconnected(g) }) }

// there says whether the stream is still the player's.
func (g *Guest) there() bool { return g.self != nil && g.self.conn == g.conn }

func (g *Guest) moved() {
	g.mu.Lock()
	move := g.move
	g.move = nil
	g.mu.Unlock()
	if !g.there() || g.self.cab != nil {
		return
	}
	for _, v := range []float32{move.GetX(), move.GetZ(), move.GetYaw()} {
		if f := float64(v); math.IsNaN(f) || math.IsInf(f, 0) {
			g.conn.Close("PROTOCOL_ERROR", "a move is to no place")
			return
		}
	}
	g.self.wish = move
	g.h.arm()
}

func (g *Guest) handle(message *pb.ClientMessage) {
	h := g.h
	if enter := message.GetEnter(); enter != nil && g.self == nil {
		if err := h.enter(g, enter); err != nil {
			g.conn.Close(err.Code, err.Message)
		}
		return
	}
	if !g.there() {
		return
	}
	p := g.self
	var err *multiplay.Error
	switch m := message.GetKind().(type) {
	case *pb.ClientMessage_Emote:
		if id := m.Emote.GetId(); id >= 1 && id <= emotes && h.now().Sub(p.emotedAt) >= emoteAgain {
			p.emotedAt = h.now()
			h.tellAll(&pb.ServerMessage{Kind: &pb.ServerMessage_Emote{Emote: &pb.EmoteShown{UserId: p.UserID, Id: id}}}, nil)
		}
	case *pb.ClientMessage_Sit:
		err = h.sit(p, m.Sit.GetCabinetId(), m.Sit.GetOpen())
	case *pb.ClientMessage_TakeSeat:
		err = h.takeSeat(p, m.TakeSeat.GetCabinetId())
	case *pb.ClientMessage_Enqueue:
		err = h.enqueue(p, m.Enqueue.GetCabinetId(), m.Enqueue.GetPartyUserId())
	case *pb.ClientMessage_Dequeue:
		h.endInvitesOf(p, nil)
		h.dequeue(p)
	case *pb.ClientMessage_OfferAnswer:
		h.answerOffer(p, m.OfferAnswer.GetOfferId(), m.OfferAnswer.GetAccept(), m.OfferAnswer.GetOpen())
	case *pb.ClientMessage_PartyAnswer:
		h.answerInvite(p, m.PartyAnswer.GetInviteId(), m.PartyAnswer.GetAccept())
	case *pb.ClientMessage_Stand:
		if p.cab != nil {
			p.cab.unseat(p.seat, "LEFT", "Left the cabinet", false)
		}
	case *pb.ClientMessage_BlocksChanged:
		h.readApart(p)
	case *pb.ClientMessage_Leave:
		h.gone(p, "LEFT", "Left the hall")
	case *pb.ClientMessage_Enter:
		g.conn.Close("PROTOCOL_ERROR", "enter is a stream's first message only")
	default:
		g.conn.Close("PROTOCOL_ERROR", "unknown message")
	}
	if err != nil {
		p.tell(noticeOf(err))
	}
}

/* ---------- coming and going ---------- */

func (h *Hall) enter(g *Guest, enter *pb.Enter) *multiplay.Error {
	if until, ok := h.removed[g.player.UserID]; ok && h.now().Before(until) {
		return errRemoved
	}
	if enter.GetProtocol() < MinProtocol || enter.GetProtocol() > Protocol {
		return refuse("UPDATE_REQUIRED", fmt.Sprintf("This server speaks versions %d to %d of the protocol, not %d", MinProtocol, Protocol, enter.GetProtocol()))
	}
	if enter.GetRules() < 1 {
		return refuse("PROTOCOL_ERROR", "enter says no version of the rules")
	}
	if id := enter.GetLobbyId(); id != "" && id != h.plan.ID {
		return refuse("PROTOCOL_ERROR", "there is no such hall")
	}
	old := h.byID[g.player.UserID]
	if old != nil && old.rules == enter.GetRules() {
		// A game that was started again has no token. Its player still has their seat.
		if resumed := old.token == enter.GetResumeToken(); resumed || old.cab != nil {
			h.comeBack(old, g, resumed)
			return nil
		}
	}
	if h.draining {
		return refuse("DRAINING", "The server is about to restart; try again in a moment")
	}
	if old == nil && len(h.people) >= h.set().Capacity {
		h.metrics.full++
		return refuse("LOBBY_FULL", "The hall is full")
	}
	if old != nil {
		h.gone(old, "REPLACED", "This account came in again from elsewhere")
	}
	// The player finds themselves in `welcome`; the others are told by themselves.
	h.flush()
	h.lastNumber++
	p := &person{Player: g.player, h: h, rules: enter.GetRules(), number: h.lastNumber, token: h.deps.Hex(32), conn: g.conn, at: h.plan.arrival(h.people), gait: pb.Gait_STANDING, reach: firstStep, reachAt: h.now()}
	g.self = p
	h.tellAll(&pb.ServerMessage{Kind: &pb.ServerMessage_Roster{Roster: &pb.Roster{Changed: []*pb.Player{p.message()}}}}, nil)
	h.people = append(h.people, p)
	h.byID[p.UserID], h.byToken[p.token] = p, p
	h.metrics.entered++
	h.welcome(p, false)
	h.readApart(p)
	return nil
}

func (h *Hall) welcome(p *person, resumed bool) {
	w := &pb.Welcome{UserId: p.UserID, ResumeToken: p.token, Protocol: Protocol, Lobby: h.lobby(), Limits: h.set().limits(), Resumed: resumed}
	for _, other := range h.people {
		w.Players = append(w.Players, other.message())
	}
	for _, c := range h.cabinets {
		w.Cabinets = append(w.Cabinets, c.message())
	}
	p.tell(&pb.ServerMessage{Kind: &pb.ServerMessage_Welcome{Welcome: w}})
}

// comeBack puts a player who has their place on a new connection, and says again what they may
// have missed. A game that resumes its session knows of the seat it sits at, and goes back to its
// table by itself; one that does not gets another ticket.
func (h *Hall) comeBack(p *person, g *Guest, resumed bool) {
	if p.conn != nil {
		p.conn.Close("REPLACED", "This account came in again from elsewhere")
	}
	p.awayTimer.cancel()
	p.queueTimer.cancel()
	p.Player, p.conn, p.overdue, g.self = g.player, g.conn, false, p
	h.metrics.resumed++
	h.flush()
	h.welcome(p, resumed)
	p.touch()
	if c := p.cab; c != nil && !(resumed && c.seats[p.seat].joined) {
		if ticket := c.table.Invite(p.UserID, p.seat); ticket != "" {
			p.tell(c.ticket(p.seat, ticket))
		}
	}
	if e := p.entry; e != nil {
		e.c.changed = true
		if e.c.offer != nil && slices.Contains(e.c.offer.asked, p) {
			p.tell(e.c.offer.message(p))
		}
	}
	h.readApart(p)
}

// disconnected keeps the place of a player whose stream ended without `leave`.
func (h *Hall) disconnected(g *Guest) {
	if !g.there() {
		return
	}
	p := g.self
	p.conn, p.wish, p.gait = nil, nil, pb.Gait_STANDING
	p.touch()
	h.endInvitesOf(p, refuse("PARTY_UNAVAILABLE", "The other player's connection is lost"))
	if p.entry != nil {
		p.entry.c.changed = true
		p.queueTimer = h.after(h.set().QueueGrace, func() { h.dequeue(p) })
	}
	p.awayTimer = h.after(h.set().Reconnect, func() {
		// Who still plays has only lost sight of the hall.
		if p.cab != nil {
			p.overdue = true
			return
		}
		h.gone(p, "", "")
	})
}

// gone ends a player's place for good, and their streams.
func (h *Hall) gone(p *person, code, message string) {
	if h.byID[p.UserID] != p {
		return
	}
	delete(h.byID, p.UserID)
	delete(h.byToken, p.token)
	h.people = slices.DeleteFunc(h.people, func(q *person) bool { return q == p })
	h.left = append(h.left, p.UserID)
	p.awayTimer.cancel()
	p.queueTimer.cancel()
	h.endInvitesOf(p, refuse("PARTY_UNAVAILABLE", "The other player left the hall"))
	h.dequeue(p)
	if p.watch != nil {
		h.endWatch(p.watch, errNotInHall)
	}
	if p.cab != nil {
		p.cab.unseat(p.seat, "LEFT", "Left the hall", false)
	}
	if p.conn != nil {
		p.conn.Close(code, message)
		p.conn = nil
	}
}

// readApart asks the site whom to keep apart from a player, one question at a time: what changes
// before the answer is here is asked for after it, so that the last answer is the newest. While it is
// not known, or the site does not answer, what was known before stands.
func (h *Hall) readApart(p *person) {
	if p.asking {
		p.askAgain = true
		return
	}
	p.asking = true
	h.deps.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), siteTimeout)
		defer cancel()
		ids, err := h.deps.Apart(ctx, p.UserID)
		if err != nil {
			h.deps.Logf("world: whom to keep apart from a player: %v", err)
		}
		h.post(func() {
			p.asking = false
			if h.byID[p.UserID] != p {
				return
			}
			if err == nil {
				p.apart = make(map[string]bool, len(ids))
				for _, id := range ids {
					p.apart[id] = true
				}
				h.partKept(p)
			}
			if p.askAgain {
				p.askAgain = false
				h.readApart(p)
			}
		})
	})
}

/* ---------- moving ---------- */

// put has the server say where a player is.
func (h *Hall) put(p *person, at Pose) {
	p.at, p.gait, p.wish = at, pb.Gait_STANDING, nil
	p.reach, p.reachAt = firstStep, h.now()
	p.touch()
	h.placed(p)
}

func (h *Hall) placed(p *person) {
	p.tell(&pb.ServerMessage{Kind: &pb.ServerMessage_Placed{Placed: &pb.Placed{X: float32(p.at.X), Z: float32(p.at.Z), Yaw: float32(p.at.Yaw)}}})
}

// takeMoves takes the newest move of everybody who moved and tells the others.
func (h *Hall) takeMoves() {
	var moved []*pb.Position
	for _, p := range h.people {
		if p.wish == nil {
			continue
		}
		move := p.wish
		p.wish = nil
		if !p.step(move) {
			h.metrics.takenBack++
			h.placed(p)
			continue
		}
		moved = append(moved, &pb.Position{Player: p.number, X: float32(p.at.X), Z: float32(p.at.Z), Yaw: float32(p.at.Yaw), Gait: p.gait})
	}
	if len(moved) == 0 {
		return
	}
	serverMs := h.deps.Tables.ClockMs()
	for _, p := range h.people {
		if p.conn != nil {
			p.conn.Moved(others(moved, p.number), serverMs)
		}
	}
}

// others is positions without one player's; the slice itself when it is not there.
func others(positions []*pb.Position, player uint32) []*pb.Position {
	i := slices.IndexFunc(positions, func(m *pb.Position) bool { return m.Player == player })
	if i < 0 {
		return positions
	}
	return slices.Concat(positions[:i], positions[i+1:])
}

// step moves the player there if they can have got there since; the floor's edge holds them.
func (p *person) step(move *pb.Move) bool {
	now, plan := p.h.now(), p.h.plan
	p.reach = min(p.reach+maxSpeed*now.Sub(p.reachAt).Seconds(), maxSpeed*stepSlack.Seconds())
	p.reachAt = now
	x, z := float64(move.GetX()), float64(move.GetZ())
	if x < plan.MinX-edge || x > plan.MaxX+edge || z < plan.MinZ-edge || z > plan.MaxZ+edge {
		return false
	}
	x, z = min(max(x, plan.MinX), plan.MaxX), min(max(z, plan.MinZ), plan.MaxZ)
	way := math.Hypot(x-p.at.X, z-p.at.Z)
	if way > p.reach {
		return false
	}
	p.reach -= way
	p.at = Pose{x, z, math.Mod(float64(move.GetYaw()), 360)}
	p.gait = pb.Gait_STANDING
	if g := move.GetGait(); g == pb.Gait_WALKING || g == pb.Gait_RUNNING {
		p.gait = g
	}
	return true
}

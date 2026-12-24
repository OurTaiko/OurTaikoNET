package duo

import (
	"context"
	"fmt"
	"sync"
	"time"

	pb "ourtaiko.dev/net/internal/duo/duopb"
	"ourtaiko.dev/net/internal/multiplay"
)

// Manager is all rooms of this server process. Its mutex guards itself and every room.
type Manager struct {
	mu   sync.Mutex
	deps Deps
	// epoch is where the clock of ClockPong and StartPlay begins.
	epoch time.Time
	// rooms are all that are open, pairs' and tables'.
	rooms map[*Room]struct{}
	// places are every player's, by account and by resume token. A player has one at a time.
	places map[string]*member
	tokens map[string]*member
	// pairing is how two players find one another (Join), tickets how one finds their seat at a
	// table (Sit).
	pairing
	tickets map[string]*ticket
	// dirty are the rooms that changed since the mutex was taken; unlock sends each one
	// snapshot.
	dirty  []*Room
	closed bool
	// draining: the server is about to be replaced. Plays under way go on, players who dropped
	// come back; nobody else comes in and no song begins (Drain).
	draining bool
	// ctx ends when the manager closes: questions to the catalog stop waiting.
	ctx    context.Context
	cancel context.CancelFunc
}

// NewManager makes a manager with no rooms. The catalog must be given.
func NewManager(deps Deps) *Manager {
	m := &Manager{deps: deps.withDefaults(), rooms: map[*Room]struct{}{}, places: map[string]*member{}, tokens: map[string]*member{}, pairing: pairing{codes: map[string]*Room{}, misses: map[string]int{}}, tickets: map[string]*ticket{}}
	m.epoch = m.deps.Now()
	m.ctx, m.cancel = context.WithCancel(context.Background())
	return m
}

// ClockMs is the server's monotonic clock, in ms. It takes no lock.
func (m *Manager) ClockMs() float64 {
	return float64(m.deps.Now().Sub(m.epoch)) / float64(time.Millisecond)
}

// unlock ends an operation: each room that changed sends its members, and whoever watches it,
// one snapshot, however many changes the operation made, and the mutex is released.
func (m *Manager) unlock() {
	for _, r := range m.dirty {
		r.dirty = false
		if !r.closed {
			room := r.snapshot()
			r.broadcast(&pb.ServerMessage{Kind: &pb.ServerMessage_Room{Room: room}})
			r.observer.Room(room)
		}
	}
	m.dirty = m.dirty[:0]
	m.mu.Unlock()
}

// timer is a pending call of Deps.AfterFunc. dead is set, under the mutex, once it fired or
// was cancelled: a timer whose function was already waiting for the mutex when it was
// cancelled does nothing.
type timer struct {
	stop func()
	dead bool
}

// after calls f, with the mutex held, d from now. The mutex must be held.
func (m *Manager) after(d time.Duration, f func()) *timer {
	t := &timer{}
	t.stop = m.deps.AfterFunc(d, func() {
		m.mu.Lock()
		defer m.unlock()
		if t.dead {
			return
		}
		t.dead = true
		f()
	})
	return t
}

// cancel stops a timer; nil and finished timers are fine. The mutex must be held.
func (t *timer) cancel() {
	if t != nil && !t.dead {
		t.dead = true
		t.stop()
	}
}

// Place is a player's place in a room, as their connection asks things of it. Its methods take
// the manager's mutex. An error is a message no correct client sends; what a room will not do
// for a correct one it says with a notice, and what is about another round or match it drops.
type Place struct {
	m    *Manager
	self *member
	conn Conn
}

// newRoom opens a room of the host's in which nobody is yet.
func (m *Manager) newRoom(host host, observer Observer, protocol, rules int32) *Room {
	r := &Room{m: m, host: host, observer: observer, phase: pb.Phase_WAITING, round: 1, protocol: protocol, rules: rules}
	m.rooms[r] = struct{}{}
	return r
}

// newMember is a player about to be given a seat. An account has one place: the one it has is
// given up.
func (m *Manager) newMember(player multiplay.Player, conn Conn) *member {
	if old := m.places[player.UserID]; old != nil {
		old.room.leave(old, "REPLACED", "This account came in again from elsewhere")
	}
	self := &member{Player: player, token: m.deps.Hex(32), conn: conn}
	m.places[player.UserID], m.tokens[self.token] = self, self
	return self
}

// checkVersions refuses a first message of a game this server cannot serve.
func checkVersions(join *pb.Join) error {
	if join.GetProtocol() < MinProtocol || join.GetProtocol() > Protocol {
		return refuse("UPDATE_REQUIRED", fmt.Sprintf("This server speaks versions %d to %d of the protocol, not %d", MinProtocol, Protocol, join.GetProtocol()))
	}
	if join.GetRules() < 1 {
		return broken("join says no version of the rules")
	}
	return nil
}

func errDraining() error {
	return refuse("DRAINING", "The server is about to restart; try again in a moment")
}

// resume gives a player who dropped their place back.
func (m *Manager) resume(player multiplay.Player, resume *pb.Resume, conn Conn) (*Place, error) {
	self := m.tokens[resume.GetToken()]
	if self == nil || self.UserID != player.UserID {
		return nil, refuse("RESUME_REFUSED", "The place is gone")
	}
	if !m.pairAnew(self, player, conn) {
		self.room.comeBack(self, player, resume, conn)
	}
	return &Place{m, self, conn}, nil
}

// forget ends a player's place.
func (m *Manager) forget(self *member) {
	if m.places[self.UserID] == self {
		delete(m.places, self.UserID)
	}
	delete(m.tokens, self.token)
}

// Drain makes the server ready to be replaced (on), or takes that back (off).
func (m *Manager) Drain(on bool) {
	m.mu.Lock()
	defer m.unlock()
	if m.draining == on {
		return
	}
	m.draining = on
	for r := range m.rooms {
		switch {
		case !on:
			// Two who were ready when it began need not say so again.
			r.maybeLoad()
			r.maybeSelect()
		case r.phase == pb.Phase_WAITING:
			// Nobody can come any more.
			r.close("DRAINING", "The server is about to restart; try again in a moment")
		case !r.busy():
			r.notice(nil, "DRAINING", "The server is about to restart: no song begins now", -1)
		}
	}
}

// DrainState says whether the server is draining and how many songs are being played, or
// loaded to be.
func (m *Manager) DrainState() multiplay.DrainState {
	m.mu.Lock()
	defer m.mu.Unlock()
	state := multiplay.DrainState{Draining: m.draining, Rooms: len(m.rooms)}
	for r := range m.rooms {
		if r.busy() {
			state.Busy++
		}
	}
	return state
}

// Close closes every room (its players are told DRAINING) and refuses new ones.
func (m *Manager) Close() {
	m.mu.Lock()
	defer m.unlock()
	m.closed = true
	m.cancel()
	for r := range m.rooms {
		r.close("DRAINING", "The server is restarting")
	}
}

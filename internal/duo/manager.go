package duo

import (
	"context"
	"errors"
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
	rooms map[*Room]struct{}
	// codes are the private rooms that wait for somebody, by number.
	codes map[string]*Room
	// queue are the rooms of quick matches that wait for somebody, the oldest first.
	queue []*Room
	// places are every player's, by account and by resume token. A player has one at a time.
	places map[string]*member
	tokens map[string]*member
	// misses is how many room numbers an account has tried of late that let it in nowhere.
	misses map[string]int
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
	m := &Manager{deps: deps.withDefaults(), rooms: map[*Room]struct{}{}, codes: map[string]*Room{}, places: map[string]*member{}, tokens: map[string]*member{}, misses: map[string]int{}}
	m.epoch = m.deps.Now()
	m.ctx, m.cancel = context.WithCancel(context.Background())
	return m
}

// ClockMs is the server's monotonic clock, in ms. It takes no lock.
func (m *Manager) ClockMs() float64 {
	return float64(m.deps.Now().Sub(m.epoch)) / float64(time.Millisecond)
}

// unlock ends an operation: each room that changed sends its members one snapshot, however
// many changes the operation made, and the mutex is released.
func (m *Manager) unlock() {
	for _, r := range m.dirty {
		r.dirty = false
		if !r.closed {
			r.broadcast(&pb.ServerMessage{Kind: &pb.ServerMessage_Room{Room: r.snapshot()}})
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

// Join answers a stream's first message: it gives the player a place, or the place they
// dropped from back, and sends `welcome`; the room's snapshot follows. A *multiplay.Error is
// what the stream is closed with; ErrServerFull has no code of its own.
//
// An account has one place. Taking another gives the first up, and its connection is closed
// (REPLACED); a join that is refused leaves it as it is, and one that asks for the place the
// player still has gives it back (stillIn).
func (m *Manager) Join(player multiplay.Player, join *pb.Join, conn Conn) (*Place, error) {
	m.mu.Lock()
	defer m.unlock()
	if resume := join.GetResume(); resume != nil {
		self, err := m.resume(player, resume, conn)
		if err != nil {
			return nil, err
		}
		return &Place{m, self, conn}, nil
	}
	if self := m.stillIn(player.UserID, join); self != nil {
		self.room.rejoin(self, player, conn)
		return &Place{m, self, conn}, nil
	}
	if m.closed || m.draining {
		return nil, refuse("DRAINING", "The server is about to restart; try again in a moment")
	}
	if join.GetProtocol() < MinProtocol || join.GetProtocol() > Protocol {
		return nil, refuse("UPDATE_REQUIRED", fmt.Sprintf("This server speaks versions %d to %d of the protocol, not %d", MinProtocol, Protocol, join.GetProtocol()))
	}
	if join.GetRules() < 1 {
		return nil, broken("join says no version of the rules")
	}
	var room *Room
	switch target := join.GetTarget().(type) {
	case *pb.Join_RoomCode:
		var err error
		if room, err = m.byNumber(player.UserID, target.RoomCode, join); err != nil {
			return nil, err
		}
	case *pb.Join_QuickMatch:
		room = m.waitingFor(player.UserID, join.GetProtocol(), join.GetRules())
	case *pb.Join_CreatePrivate:
	default:
		return nil, broken("join names no room")
	}
	if room == nil && len(m.rooms) >= MaxRooms {
		return nil, ErrServerFull
	}
	if old := m.places[player.UserID]; old != nil {
		old.room.leave(old, "REPLACED", "This account came in again from elsewhere")
	}
	if room == nil {
		room = &Room{m: m, phase: pb.Phase_WAITING, round: 1, protocol: join.GetProtocol(), rules: join.GetRules()}
		if join.GetQuickMatch() != nil {
			m.queue = append(m.queue, room)
		} else {
			code, err := m.freeCode()
			if err != nil {
				return nil, err
			}
			room.code = code
			m.codes[code] = room
		}
		m.rooms[room] = struct{}{}
	}
	self := room.enter(player, conn)
	m.places[player.UserID], m.tokens[self.token] = self, self
	conn.Send(room.welcome(self, 0))
	return &Place{m, self, conn}, nil
}

// ErrServerFull: no room is left. It has no code in the protocol; the stream ends with a gRPC
// status.
var ErrServerFull = errors.New("no room is left")

// stillIn is the place a player who joins without a resume has in the very room they ask for,
// nil when that is not so: their game does not know of it, or it would resume. By the room's
// number that is any time; a quick match names no room, and means the last one only as long as
// nothing has happened in it.
func (m *Manager) stillIn(userID string, join *pb.Join) *member {
	self := m.places[userID]
	if self == nil || self.room.protocol != join.GetProtocol() || self.room.rules != join.GetRules() {
		return nil
	}
	switch target := join.GetTarget().(type) {
	case *pb.Join_RoomCode:
		// Who opened the room and is there is a second game of the same account: SAME_ACCOUNT.
		if target.RoomCode != "" && target.RoomCode == self.room.code && (self.seat == 1 || !connected(self)) {
			return self
		}
	case *pb.Join_QuickMatch:
		// Also while the old connection still seems open: it may be dead, and the partner is
		// not to lose theirs over it.
		if self.room.code == "" && self.room.phase == pb.Phase_SELECT && self.room.round == 1 {
			return self
		}
	}
	return nil
}

// waitingFor is the room of a quick match that a player goes into, the oldest one: nil when
// they have to wait themselves. A player who has dropped may not come back, so whoever is
// there goes first.
func (m *Manager) waitingFor(userID string, protocol, rules int32) *Room {
	for _, r := range m.queue {
		if waiting := r.members[0]; waiting.UserID != userID && connected(waiting) && r.protocol == protocol && r.rules == rules {
			return r
		}
	}
	return nil
}

// byNumber is the private room a player may enter by its number. Numbers are few enough to try
// them all, so an account that misses maxMisses times is told of no room for the rest of
// missesLast.
func (m *Manager) byNumber(userID, code string, join *pb.Join) (*Room, error) {
	room, own := m.codes[code], false
	if self := m.places[userID]; self != nil && code != "" && self.room.code == code {
		room, own = self.room, true
	}
	if !own && m.misses[userID] >= maxMisses {
		return nil, refuse("ROOM_NOT_FOUND", "Too many numbers were tried; try again in a minute")
	}
	var err error
	switch {
	case room == nil:
		err = m.noSuchRoom(code)
	case room.rules != join.GetRules() || room.protocol != join.GetProtocol():
		err = refuse("RULES_MISMATCH", "The two games are of versions that cannot play together")
	case own:
		err = refuse("SAME_ACCOUNT", "This account opened the room; another must join it")
	default:
		return room, nil
	}
	if own {
		return nil, err
	}
	if m.misses[userID]++; m.misses[userID] == 1 {
		m.after(missesLast, func() { delete(m.misses, userID) })
	}
	return nil, err
}

// noSuchRoom is why no room waits under the number: it is taken, or there is none.
func (m *Manager) noSuchRoom(code string) error {
	if code != "" {
		for r := range m.rooms {
			if r.code == code {
				return refuse("ROOM_FULL", "Two players are in the room already")
			}
		}
	}
	return refuse("ROOM_NOT_FOUND", "No room with this number is waiting")
}

// freeCode is a number no open room has, waiting or not.
func (m *Manager) freeCode() (string, error) {
	taken := make(map[string]bool, len(m.rooms))
	for r := range m.rooms {
		taken[r.code] = true
	}
	for range 100 {
		if code := fmt.Sprintf("%05d", 10000+m.deps.Intn(90000)); !taken[code] {
			return code, nil
		}
	}
	return "", ErrServerFull
}

// notWaiting takes a room out of what new players are put into.
func (m *Manager) notWaiting(room *Room) {
	if m.codes[room.code] == room {
		delete(m.codes, room.code)
	}
	for i, r := range m.queue {
		if r == room {
			m.queue = append(m.queue[:i:i], m.queue[i+1:]...)
			return
		}
	}
}

func (m *Manager) resume(player multiplay.Player, resume *pb.Resume, conn Conn) (*member, error) {
	self := m.tokens[resume.GetToken()]
	if self == nil || self.UserID != player.UserID {
		return nil, refuse("RESUME_REFUSED", "The place is gone")
	}
	self.room.comeBack(self, player, resume, conn)
	return self, nil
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

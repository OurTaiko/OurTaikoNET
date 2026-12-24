package duo

import (
	"errors"
	"fmt"
	"slices"
	"time"

	pb "ourtaiko.dev/net/internal/duo/duopb"
	"ourtaiko.dev/net/internal/multiplay"
)

// How the two players of remote two-player play find one another: by a room's number, or by a
// quick match. Their rooms are for two: one who is alone waits (WAITING), and when either goes
// for good the room ends.

const (
	// An account may try this many room numbers in vain in this time.
	maxMisses  = 10
	missesLast = time.Minute
)

// pairing is who waits for a partner, as the Manager keeps it.
type pairing struct {
	// codes are the private rooms that wait for somebody, by number.
	codes map[string]*Room
	// queue are the rooms of quick matches that wait for somebody, the oldest first.
	queue []*Room
	// misses is how many room numbers an account has tried of late that let it in nowhere.
	misses map[string]int
}

// Join answers a stream's first message in remote two-player play: it gives the player a place,
// or the place they dropped from back, and sends `welcome`; the room's snapshot follows. A
// *multiplay.Error is what the stream is closed with; ErrServerFull has no code of its own.
//
// An account has one place. Taking another gives the first up, and its connection is closed
// (REPLACED); a join that is refused leaves it as it is, and one that asks for the place the
// player still has gives it back (stillIn).
func (m *Manager) Join(player multiplay.Player, join *pb.Join, conn Conn) (*Place, error) {
	m.mu.Lock()
	defer m.unlock()
	if resume := join.GetResume(); resume != nil {
		return m.resume(player, resume, conn)
	}
	if self := m.stillIn(player.UserID, join); self != nil {
		self.room.rejoin(self, player, conn)
		return &Place{m, self, conn}, nil
	}
	if m.closed || m.draining {
		return nil, errDraining()
	}
	if err := checkVersions(join); err != nil {
		return nil, err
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
	if room == nil {
		var err error
		if room, err = m.openPair(join); err != nil {
			return nil, err
		}
	}
	self := m.newMember(player, conn)
	m.pair(room, self)
	conn.Send(room.welcome(self, 0))
	return &Place{m, self, conn}, nil
}

// openPair opens the room a player asks for, which waits for another.
func (m *Manager) openPair(join *pb.Join) (*Room, error) {
	if join.GetQuickMatch() != nil {
		room := m.newRoom(pairs{}, unobserved{}, join.GetProtocol(), join.GetRules())
		m.queue = append(m.queue, room)
		return room, nil
	}
	code, err := m.freeCode()
	if err != nil {
		return nil, err
	}
	room := m.newRoom(pairs{}, unobserved{}, join.GetProtocol(), join.GetRules())
	room.code = code
	m.codes[code] = room
	return room, nil
}

// pair gives a player the next seat of a room; with the second it waits no longer.
func (m *Manager) pair(room *Room, self *member) {
	if room.members[0] == nil {
		room.sit(self, 0)
		return
	}
	room.sit(self, 1)
	m.notWaiting(room)
}

// pairAnew brings a player who comes back to the WAITING of a quick match together with
// whoever asked for one while they were away and waits in a room of their own. It says whether
// there was somebody.
func (m *Manager) pairAnew(self *member, player multiplay.Player, conn Conn) bool {
	old := self.room
	if !slices.Contains(m.queue, old) {
		return false
	}
	room := m.waitingFor(self.UserID, old.protocol, old.rules)
	if room == nil {
		return false
	}
	old.reconnect(self, player, conn)
	old.dissolve()
	m.pair(room, self)
	conn.Send(room.welcome(self, 0))
	return true
}

// pairs is the host of the rooms two players found one another in.
type pairs struct{}

// playOver: the two take turns with the songs both finished.
func (pairs) playOver(r *Room, completed bool) {
	if completed {
		r.chooser = 1 - r.chooser
		return
	}
	for _, p := range r.members {
		if p.gone && r.other(p).play.finish == nil {
			// Nobody finished, and one of them is not even here.
			r.close("PARTNER_LEFT", "The other player left the room")
			return
		}
	}
}

// partnerLeft closes the room, unless the one who stays has dropped from its RESULT and may
// still be owed the play's end.
func (pairs) partnerLeft(r *Room, stays *member) {
	if r.phase != pb.Phase_RESULT || connected(stays) {
		r.close("PARTNER_LEFT", "The other player left the room")
	}
}

// awaits nobody: a room waits for whoever comes, but only as long as somebody is there.
func (pairs) awaits(*member) bool { return false }

func (pairs) dissolved(r *Room) { r.m.notWaiting(r) }

// ErrServerFull: no room is left. It has no code in the protocol; the stream ends with a gRPC
// status.
var ErrServerFull = errors.New("no room is left")

// stillIn is the place a player who joins without a resume has in the very room they ask for,
// nil when that is not so: their game does not know of it, or it would resume. By the room's
// number that is any time; a quick match names no room, and means the last one only as long as
// nothing has happened in it.
func (m *Manager) stillIn(userID string, join *pb.Join) *member {
	self := m.places[userID]
	if self == nil || self.room.host != (pairs{}) || self.room.protocol != join.GetProtocol() || self.room.rules != join.GetRules() {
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

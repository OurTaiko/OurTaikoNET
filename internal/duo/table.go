package duo

import (
	"time"

	pb "ourtaiko.dev/net/internal/duo/duopb"
	"ourtaiko.dev/net/internal/multiplay"
)

// TicketLife is how long a ticket (Table.Invite) is good.
const TicketLife = 30 * time.Second

// tableNotes bounds the indexes of the notes flipped at a table, in the chart's whole list of notes:
// of every branch, with the drum rolls and balloons, and so more than the dons and kas of one route.
// The room does not know the chart's own number (multiplay.Song has none). All who watch the table
// are sent the flipped notes; a pair's room, which only two are told of, takes any index, as before.
const tableNotes = maxFlipped

// TableConfig is what a table is opened with.
type TableConfig struct {
	// What the games that sit down must speak (Join.protocol and Join.rules).
	Protocol, Rules int32
	// Observer is told what happens at the table; nil when nobody watches.
	Observer Observer
}

// Table is a room whose seats somebody else gives, such as a drum cabinet in a hall: it has no
// number and nobody is paired into it. One player is enough. With two the turn to pick passes
// to the other after each song both finished; when one goes for good the other plays the song
// that is on to its end, or picks the next one alone.
//
// A table is open from OpenTable until its last player has gone, or Close, or nobody has done
// anything for Timings.Idle, also when nobody ever came. One whose first player goes while
// another's ticket is still good waits for that other. Its methods take the manager's mutex, and
// do nothing once it is closed.
type Table struct {
	m    *Manager
	room *Room
	// tickets are the last ones given out, by seat, as long as they are good.
	tickets [2]*ticket
}

// ticket lets one account sit down.
type ticket struct {
	code   string
	table  *Table
	userID string
	seat   int
	expiry *timer
	// used: its player has sat down with it. It still takes them back to the seat, in case they
	// never heard so, but gives them no seat again that they have left.
	used bool
}

// OpenTable opens a table at which nobody sits yet. Tables count towards DrainState.Rooms. How
// many are open is for the caller to limit.
func (m *Manager) OpenTable(cfg TableConfig) *Table {
	m.mu.Lock()
	defer m.unlock()
	observer := cfg.Observer
	if observer == nil {
		observer = unobserved{}
	}
	t := &Table{m: m}
	t.room = m.newRoom(t, observer, cfg.Protocol, cfg.Rules)
	t.room.maxNotes = tableNotes
	t.room.closeIdle()
	if m.closed {
		t.room.close("DRAINING", "The server is restarting")
	}
	return t
}

// Invite gives out a ticket (Join.seat_ticket) for a seat, 0 for 1P or 1 for 2P: good for
// TicketLife, in place of the seat's and the player's last one here. A game that comes with it
// again takes the seat up anew, as long as the player has it. Empty when the
// player cannot have the seat: another sits there, or the table waits for nobody any more. A
// player whose seat it is already gets a ticket at any time; with it a game that was started
// again comes back, as one that joins without a token does (duo.proto).
func (t *Table) Invite(userID string, seat int) string {
	t.m.mu.Lock()
	defer t.m.unlock()
	if t.room.closed || !t.mayTake(userID, seat) {
		return ""
	}
	t.uninvite(userID)
	t.void(seat)
	k := &ticket{code: t.m.deps.Hex(32), table: t, userID: userID, seat: seat}
	k.expiry = t.m.after(TicketLife, func() { t.void(seat) })
	t.tickets[seat], t.m.tickets[k.code] = k, k
	return k.code
}

// mayTake says whether the seat is the player's, or free for them.
func (t *Table) mayTake(userID string, seat int) bool {
	if there := t.room.members[seat]; there != nil {
		return there.UserID == userID && !there.gone
	}
	other := t.room.members[1-seat]
	return t.room.phase == pb.Phase_WAITING && (other == nil || other.UserID != userID)
}

// Begin has the table wait for nobody else: whoever sits there goes on to SELECT, and a ticket
// for the free seat is good no more. With both seats taken it begins by itself. Nothing happens
// while nobody sits there.
func (t *Table) Begin() {
	t.m.mu.Lock()
	defer t.m.unlock()
	r := t.room
	if r.closed || r.phase != pb.Phase_WAITING || r.members == [2]*member{} {
		return
	}
	r.selectSong()
}

// Remove takes a player's place, and their ticket: their stream, if any, is closed with the code.
func (t *Table) Remove(userID, code, message string) {
	t.m.mu.Lock()
	defer t.m.unlock()
	t.uninvite(userID)
	for p := range t.room.seated() {
		if p.UserID == userID {
			t.room.leave(p, code, message)
			return
		}
	}
}

// Close closes the table: the streams of whoever sits there are closed with the code.
func (t *Table) Close(code, message string) {
	t.m.mu.Lock()
	defer t.m.unlock()
	t.room.close(code, message)
}

// uninvite takes the ticket back that a player has.
func (t *Table) uninvite(userID string) {
	for seat, k := range t.tickets {
		if k != nil && k.userID == userID {
			t.void(seat)
		}
	}
}

// void takes a seat's ticket back.
func (t *Table) void(seat int) {
	if k := t.tickets[seat]; k != nil {
		k.expiry.cancel()
		delete(t.m.tickets, k.code)
		t.tickets[seat] = nil
	}
}

// playOver: whoever is here picks next, the two in turn after the songs both finished.
func (t *Table) playOver(r *Room, completed bool) {
	chooser := r.members[r.chooser]
	if next := r.other(chooser); next != nil && !next.gone && (completed || chooser.gone) {
		r.chooser = next.seat
	}
}

// partnerLeft: the one who stays goes on alone, from RESULT when they like.
func (t *Table) partnerLeft(r *Room, stays *member) {
	if r.phase == pb.Phase_RESULT {
		r.chooser = stays.seat
		return
	}
	r.selectSong()
}

func (t *Table) awaits(gone *member) bool {
	t.uninvite(gone.UserID)
	k := t.tickets[1-gone.seat]
	return t.room.phase == pb.Phase_WAITING && k != nil && !k.used
}

func (t *Table) dissolved(r *Room) {
	for seat := range t.tickets {
		t.void(seat)
	}
	r.observer.Emptied()
}

// Sit answers a stream's first message where the seats are tables': it is Join with a ticket
// (Table.Invite) in place of a room, and `resume` as there. A ticket that is unknown, out of
// date, another account's or of a seat its player has left is ROOM_NOT_FOUND.
func (m *Manager) Sit(player multiplay.Player, join *pb.Join, conn Conn) (*Place, error) {
	m.mu.Lock()
	defer m.unlock()
	if resume := join.GetResume(); resume != nil {
		return m.resume(player, resume, conn)
	}
	if _, ok := join.GetTarget().(*pb.Join_SeatTicket); !ok {
		return nil, broken("join names no seat")
	}
	k := m.tickets[join.GetSeatTicket()]
	if k != nil && (k.userID != player.UserID || !k.table.mayTake(k.userID, k.seat)) {
		k = nil
	}
	// Whoever has the seat already is let back to it also while the server drains, as in Join.
	var self *member
	if k != nil {
		self = k.table.room.members[k.seat]
		if k.used && self == nil {
			k = nil
		}
	}
	if self == nil && (m.closed || m.draining) {
		return nil, errDraining()
	}
	if err := checkVersions(join); err != nil {
		return nil, err
	}
	if k == nil {
		return nil, refuse("ROOM_NOT_FOUND", "The ticket is not good any more")
	}
	room := k.table.room
	if room.protocol != join.GetProtocol() || room.rules != join.GetRules() {
		return nil, refuse("RULES_MISMATCH", "The table is played by other rules")
	}
	k.used = true
	if self != nil {
		room.rejoin(self, player, conn)
		return &Place{m, self, conn}, nil
	}
	self = m.newMember(player, conn)
	room.sit(self, k.seat)
	conn.Send(room.welcome(self, 0))
	return &Place{m, self, conn}, nil
}

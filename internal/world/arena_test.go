package world

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"ourtaiko.dev/net/internal/duo"
	duopb "ourtaiko.dev/net/internal/duo/duopb"
	"ourtaiko.dev/net/internal/multiplay"
	pb "ourtaiko.dev/net/internal/world/worldpb"
)

// What the tests of the hall are built from: a clock the test moves, tables that do what the test
// says (fakeTable), streams that keep what they were sent, and a hall on all of them (arena). The
// loop does not run by itself: settle runs what is posted. server_test.go has the real tables.

type fakeTimer struct {
	when time.Time
	f    func()
}

type fakeClock struct {
	now    time.Time
	timers []*fakeTimer
}

func (c *fakeClock) AfterFunc(d time.Duration, f func()) func() {
	t := &fakeTimer{c.now.Add(d), f}
	c.timers = append(c.timers, t)
	return func() { c.timers = slices.DeleteFunc(c.timers, func(x *fakeTimer) bool { return x == t }) }
}

type arena struct {
	t *testing.T
	*fakeClock
	epoch  time.Time
	h      *Hall
	tables []*fakeTable
	// apart is what the site says of whom to keep apart.
	apart map[string][]string
	ids   int

	settling bool
	// manager is that of realTables, and later what it asks of the site, which settle answers.
	manager *duo.Manager
	later   []func()
}

func newArena(t *testing.T, change ...func(*Settings)) *arena {
	t.Helper()
	start := time.Unix(1_800_000_000, 0)
	a := &arena{t: t, fakeClock: &fakeClock{now: start}, epoch: start, apart: map[string][]string{}}
	settings := DefaultSettings
	for _, f := range change {
		f(&settings)
	}
	a.h = NewHall(Arcade, Deps{
		Settings: settings, Tables: a, Now: func() time.Time { return a.now }, AfterFunc: a.AfterFunc,
		Go: func(f func()) { f() }, Logf: t.Logf,
		Apart: func(ctx context.Context, userID string) ([]string, error) { return a.apart[userID], nil },
	})
	return a
}

func (a *arena) ClockMs() float64 {
	return float64(a.now.Sub(a.epoch)) / float64(time.Millisecond)
}

// settle runs the loop until nothing is left to do, unless it is the loop that calls it, by way of a
// table.
func (a *arena) settle() {
	if a.settling {
		return
	}
	a.settling = true
	defer func() { a.settling = false }()
	for {
		for a.h.loop.step() {
		}
		if len(a.later) == 0 {
			return
		}
		answer := a.later[0]
		a.later = a.later[1:]
		answer()
	}
}

// wait moves the clock, with every timer due on the way.
func (a *arena) wait(d time.Duration) {
	a.settle()
	until := a.now.Add(d)
	for {
		slices.SortStableFunc(a.timers, func(x, y *fakeTimer) int { return x.when.Compare(y.when) })
		if len(a.timers) == 0 || a.timers[0].when.After(until) {
			break
		}
		t := a.timers[0]
		a.timers = a.timers[1:]
		a.now = t.when
		t.f()
		a.settle()
	}
	a.now = until
}

func (a *arena) cab(id int) *cabinet { return a.h.cabinets[id-1] }

func (a *arena) wantState(id int, want pb.CabinetState) {
	a.t.Helper()
	a.settle()
	if got := a.cab(id).state; got != want {
		a.t.Fatalf("cabinet %d is %v, not %v", id, got, want)
	}
}

// table is the one of a cabinet.
func (a *arena) table(id int) *fakeTable {
	a.t.Helper()
	a.settle()
	t, _ := a.cab(id).table.(*fakeTable)
	if t == nil {
		a.t.Fatalf("cabinet %d has no table", id)
	}
	return t
}

// drain is Hall.Drain, which waits for the loop, which a test runs itself.
func (a *arena) drain(on bool) { a.meanwhile(func() { a.h.Drain(on) }) }

// meanwhile runs f, which waits for the loop.
func (a *arena) meanwhile(f func()) {
	done := make(chan struct{})
	go func() { f(); close(done) }()
	for {
		select {
		case <-done:
			return
		default:
			a.settle()
		}
	}
}

/* ---------- the real tables, on the arena's clock ---------- */

// realTables has the hall, in which nobody is yet, play at the tables of internal/duo.
func (a *arena) realTables() {
	deps := a.h.deps
	a.manager = duo.NewManager(duo.Deps{
		Catalog: oneSong{}, Timings: DefaultTables, Now: deps.Now, AfterFunc: a.AfterFunc,
		Go: func(f func()) { a.later = append(a.later, f) }, Logf: func(string, ...any) {},
	})
	deps.Tables = cabinetTables{a.manager}
	a.h = NewHall(Arcade, deps)
}

// seatConn is a Seat stream that keeps what it was told last.
type seatConn struct {
	room   *duopb.Room
	token  string
	start  *duopb.StartPlay
	closed string
}

func (c *seatConn) Send(m *duopb.ServerMessage) {
	switch k := m.Kind.(type) {
	case *duopb.ServerMessage_Room:
		c.room = k.Room
	case *duopb.ServerMessage_Welcome:
		c.token = k.Welcome.ResumeToken
	case *duopb.ServerMessage_StartPlay:
		c.start = k.StartPlay
	}
}
func (c *seatConn) Replay(duo.Recording, uint32) {}
func (c *seatConn) Close(code, _ string)         { c.closed = code }

// sitDown is a player's Seat stream coming with the last ticket they got.
func (a *arena) sitDown(u *guest) *seatConn {
	a.t.Helper()
	ticket := u.news().ticket
	if ticket == nil {
		a.t.Fatalf("%s has no ticket", u.id)
	}
	c := &seatConn{}
	if _, err := a.join(u.id, ticket.Ticket, c); err != nil {
		a.t.Fatalf("%s could not sit down: %v", u.id, err)
	}
	return c
}

// join is a player's Seat stream coming with a ticket.
func (a *arena) join(id, ticket string, c *seatConn) (*duo.Place, error) {
	place, err := a.manager.Sit(player(id), &duopb.Join{Protocol: duo.Protocol, Rules: 1, Target: &duopb.Join_SeatTicket{SeatTicket: ticket}}, c)
	a.settle()
	return place, err
}

/* ---------- players ---------- */

type fakeConn struct {
	messages []*pb.ServerMessage
	moved    []*pb.Position
	frames   int
	closed   *pb.Closed
}

func (c *fakeConn) Send(m *pb.ServerMessage) {
	if c.closed == nil {
		c.messages = append(c.messages, proto.Clone(m).(*pb.ServerMessage))
	}
}
func (c *fakeConn) Moved(p []*pb.Position, _ float64) {
	if len(p) > 0 {
		c.moved = append(c.moved, p...)
		c.frames++
	}
}
func (c *fakeConn) Close(code, message string) {
	if c.closed == nil {
		c.closed = &pb.Closed{Code: code, Message: message}
	}
}

// guest is a player and their stream.
type guest struct {
	a    *arena
	id   string
	g    *Guest
	conn *fakeConn
	// seen is how many messages news has given.
	seen int
}

func (a *arena) connect(id string, enter *pb.Enter) *guest {
	a.t.Helper()
	u := &guest{a: a, id: id, conn: &fakeConn{}}
	u.g = a.h.Guest(multiplay.Player{UserID: id, Nickname: strings.ToUpper(id)}, u.conn)
	enter.Protocol = Protocol
	if enter.Rules == 0 {
		enter.Rules = 1
	}
	u.say(&pb.ClientMessage{Kind: &pb.ClientMessage_Enter{Enter: enter}})
	return u
}

// enter brings players into the hall.
func (a *arena) enter(ids ...string) (guests []*guest) {
	a.t.Helper()
	for _, id := range ids {
		u := a.connect(id, &pb.Enter{})
		if u.conn.closed != nil {
			a.t.Fatalf("%s was refused: %v", id, u.conn.closed)
		}
		u.news()
		guests = append(guests, u)
	}
	return guests
}

func (u *guest) say(m *pb.ClientMessage) { u.g.Handle(m); u.a.settle() }

func (u *guest) sit(cabinet uint32, open bool) {
	u.say(&pb.ClientMessage{Kind: &pb.ClientMessage_Sit{Sit: &pb.Sit{CabinetId: cabinet, Open: open}}})
}
func (u *guest) takeSeat(cabinet uint32) {
	u.say(&pb.ClientMessage{Kind: &pb.ClientMessage_TakeSeat{TakeSeat: &pb.TakeSeat{CabinetId: cabinet}}})
}
func (u *guest) queue(cabinet uint32, party ...string) {
	u.say(&pb.ClientMessage{Kind: &pb.ClientMessage_Enqueue{Enqueue: &pb.Enqueue{CabinetId: cabinet, PartyUserId: strings.Join(party, "")}}})
}
func (u *guest) dequeue() {
	u.say(&pb.ClientMessage{Kind: &pb.ClientMessage_Dequeue{Dequeue: &pb.Dequeue{}}})
}
func (u *guest) stand() {
	u.say(&pb.ClientMessage{Kind: &pb.ClientMessage_Stand{Stand: &pb.Stand{}}})
}
func (u *guest) answer(o *pb.Offer, accept bool) {
	u.a.t.Helper()
	if o == nil {
		u.a.t.Fatalf("%s was not asked", u.id)
	}
	u.say(&pb.ClientMessage{Kind: &pb.ClientMessage_OfferAnswer{OfferAnswer: &pb.OfferAnswer{OfferId: o.Id, Accept: accept}}})
}
func (u *guest) move(x, z float64) {
	u.say(&pb.ClientMessage{Kind: &pb.ClientMessage_Move{Move: &pb.Move{X: float32(x), Z: float32(z), Gait: pb.Gait_RUNNING}}})
}
func (u *guest) drop() { u.g.Disconnected(); u.a.settle() }

// news is what a player was sent since the last time.
type news struct {
	notices []string
	offer   *pb.Offer
	ended   []uint64
	ticket  *pb.SeatTicket
	invite  *pb.PartyInvite
	placed  *pb.Placed
	welcome *pb.Welcome
	roster  []*pb.Roster
	emotes  []*pb.EmoteShown
}

func (u *guest) news() (n news) {
	u.a.settle()
	for _, m := range u.conn.messages[u.seen:] {
		switch k := m.Kind.(type) {
		case *pb.ServerMessage_Notice:
			n.notices = append(n.notices, k.Notice.Code)
			if k.Notice.Code == "SEAT_LOST" {
				n.notices[len(n.notices)-1] += " " + k.Notice.Message
			}
		case *pb.ServerMessage_Offer:
			n.offer = k.Offer
		case *pb.ServerMessage_OfferEnded:
			n.ended = append(n.ended, k.OfferEnded.Id)
		case *pb.ServerMessage_SeatTicket:
			n.ticket = k.SeatTicket
		case *pb.ServerMessage_PartyInvite:
			n.invite = k.PartyInvite
		case *pb.ServerMessage_Placed:
			n.placed = k.Placed
		case *pb.ServerMessage_Welcome:
			n.welcome = k.Welcome
		case *pb.ServerMessage_Roster:
			n.roster = append(n.roster, k.Roster)
		case *pb.ServerMessage_Emote:
			n.emotes = append(n.emotes, k.Emote)
		}
	}
	u.seen = len(u.conn.messages)
	return n
}

// told checks which notices a player got since the last time.
func (u *guest) told(want ...string) {
	u.a.t.Helper()
	if got := u.news().notices; !slices.Equal(got, want) {
		u.a.t.Fatalf("%s was told %q, not %q", u.id, got, want)
	}
}

/* ---------- tables ---------- */

// fakeTable does what duo.Table promises of who sits there, and has its songs told by the test.
type fakeTable struct {
	a        *arena
	observer duo.Observer
	invited  [2]string
	room     *duopb.Room
	closed   string
	matches  int
	sent     [2]uint32
}

func (a *arena) Open(rules int32, observer duo.Observer) Table {
	t := &fakeTable{a: a, observer: observer, room: &duopb.Room{Phase: duopb.Phase_WAITING, Round: 1, Chooser: 1}}
	a.tables = append(a.tables, t)
	return t
}

func (t *fakeTable) member(user string) *duopb.Member {
	for _, m := range t.room.Members {
		if m.UserId == user {
			return m
		}
	}
	return nil
}

func (t *fakeTable) snapshot() {
	if t.closed == "" {
		t.observer.Room(proto.Clone(t.room).(*duopb.Room))
	}
}

func (t *fakeTable) Invite(user string, seat int) string {
	if t.closed != "" || t.member(user) == nil && t.room.Phase != duopb.Phase_WAITING {
		return ""
	}
	t.a.ids++
	t.invited[seat] = user
	return fmt.Sprintf("ticket-%d", t.a.ids)
}

func (t *fakeTable) Begin() {
	if t.closed == "" && t.room.Phase == duopb.Phase_WAITING && len(t.room.Members) > 0 {
		t.phase(duopb.Phase_SELECT)
	}
}

func (t *fakeTable) Remove(user, code, _ string) {
	for i := range t.invited {
		if t.invited[i] == user {
			t.invited[i] = ""
		}
	}
	m := t.member(user)
	if m == nil || t.closed != "" {
		return
	}
	playing := t.room.Phase == duopb.Phase_PLAYING || t.room.Phase == duopb.Phase_RESULT
	m.Connected = false
	t.observer.Gone(user, int(m.Seat)-1, code)
	if playing && !m.Finished {
		m.LeftPlay = true
		t.observer.Seat(t.room.MatchId, int(m.Seat)-1, false, true)
	}
	others := slices.DeleteFunc(slices.Clone(t.room.Members), func(x *duopb.Member) bool { return x == m || !x.Connected })
	if len(others) == 0 {
		t.closed = code
		t.observer.Emptied()
		return
	}
	if playing {
		others[0].Again = false
		t.over()
		t.snapshot()
		return
	}
	t.room.Members = others
	t.phase(duopb.Phase_SELECT)
}

func (t *fakeTable) Close(code, _ string) {
	if t.closed != "" {
		return
	}
	for _, m := range t.room.Members {
		if m.Connected {
			t.observer.Gone(m.UserId, int(m.Seat)-1, code)
		}
	}
	t.closed = code
	t.observer.Emptied()
}

// join is players' Seat streams coming with their tickets.
func (t *fakeTable) join(users ...string) {
	t.a.t.Helper()
	for _, user := range users {
		seat := slices.Index(t.invited[:], user)
		if seat < 0 {
			t.a.t.Fatalf("%s has no ticket", user)
		}
		t.invited[seat] = ""
		t.room.Members = append(t.room.Members, &duopb.Member{Seat: pbSeat(seat), UserId: user, Connected: true})
		if len(t.room.Members) == 2 {
			t.room.Phase = duopb.Phase_SELECT
		}
		t.snapshot()
	}
	t.a.settle()
}

func (t *fakeTable) phase(p duopb.Phase) {
	t.room.Phase = p
	switch p {
	case duopb.Phase_SELECT, duopb.Phase_SETUP:
		t.room.StageSeed = 0
	case duopb.Phase_LOADING:
		t.room.StageSeed = uint32(t.room.Round) * 100
	}
	if p == duopb.Phase_SELECT {
		t.room.Members = slices.DeleteFunc(t.room.Members, func(m *duopb.Member) bool { return !m.Connected })
		t.room.Chooser = t.room.Members[0].Seat
		t.room.Song = nil
	}
	if p == duopb.Phase_SETUP {
		t.room.Round++
		t.room.Song = &duopb.Song{Source: "fanmade", ChartId: "x", ChartJson: []byte("{}")}
	}
	for _, m := range t.room.Members {
		m.Ready, m.Again, m.Finished, m.LeftPlay = false, false, false, false
	}
	t.snapshot()
	t.a.settle()
}

// start plays a song from now on.
func (t *fakeTable) start() {
	if t.room.Phase == duopb.Phase_SELECT || t.room.Phase == duopb.Phase_RESULT {
		t.phase(duopb.Phase_SETUP)
	}
	t.phase(duopb.Phase_LOADING)
	t.matches++
	t.room.MatchId, t.sent = fmt.Sprintf("match-%d", t.matches), [2]uint32{}
	t.room.Phase = duopb.Phase_PLAYING
	t.observer.Started(proto.Clone(t.room).(*duopb.Room), t.a.ClockMs(), [2]string{"d1", "d2"})
	t.snapshot()
	t.a.settle()
}

func (t *fakeTable) batch(seat int, progress float64, strikes ...float64) *duopb.InputBatch {
	t.sent[seat]++
	b := &duopb.InputBatch{MatchId: t.room.MatchId, Batch: t.sent[seat], ProgressMs: progress, TimesMs: strikes, Types: make([]byte, len(strikes))}
	t.observer.Batch(t.room.MatchId, seat, b)
	t.a.settle()
	return b
}

func (t *fakeTable) finish(users ...string) {
	for _, user := range users {
		m := t.member(user)
		m.Finished = true
		t.observer.Finished(t.room.MatchId, int(m.Seat)-1, &duopb.FinishPlay{MatchId: t.room.MatchId, LastBatch: t.sent[m.Seat-1], FinalMs: 1000, Stats: &duopb.PlayStats{Score: 7}})
		t.over()
		t.snapshot()
	}
	t.a.settle()
}

func (t *fakeTable) over() {
	for _, m := range t.room.Members {
		if !m.Finished && !m.LeftPlay {
			return
		}
	}
	t.room.Phase = duopb.Phase_RESULT
}

// again is players who want another song.
func (t *fakeTable) again(users ...string) {
	for _, user := range users {
		t.member(user).Again = true
	}
	for _, m := range t.room.Members {
		if m.Connected && !m.Again {
			t.snapshot()
			t.a.settle()
			return
		}
	}
	t.phase(duopb.Phase_SELECT)
}

func player(id string) multiplay.Player { return multiplay.Player{UserID: id} }

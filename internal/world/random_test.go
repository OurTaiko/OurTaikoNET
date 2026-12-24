package world

import (
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"ourtaiko.dev/net/internal/duo"
	duopb "ourtaiko.dev/net/internal/duo/duopb"
	pb "ourtaiko.dev/net/internal/world/worldpb"
)

// Six players do at random whatever a client may do, at two cabinets with the real tables, on a clock
// the test moves. After every step the hall is as it must be (crowd.check) and nobody who watches has
// been told what WatchFrame rules out (visitor.see). In the end all fall silent, and everything has
// to come to its end by itself. RANDOM_SEEDS is how many times, each with a seed of its own; a
// failure names the seed.
func TestAnythingPlayersDo(t *testing.T) {
	seeds := uint64(150)
	if n, err := strconv.ParseUint(os.Getenv("RANDOM_SEEDS"), 10, 64); err == nil {
		seeds = n
	}
	for seed := range seeds {
		newCrowd(t, seed).play()
	}
}

type crowd struct {
	*arena
	r       *rand.Rand
	seed    uint64
	players []*visitor
	done    []string
	// ruled are the rules of the last play at each cabinet.
	ruled map[uint32]int32
}

// visitor is one of them, with whichever of their streams are open.
type visitor struct {
	*crowd
	id string
	// hall is the Connect stream; what the last welcome, ticket, offer and invitation were.
	hall   *guest
	rules  int32
	token  string
	ticket string
	// used is the ticket they sat down with last.
	used   string
	offer  *pb.Offer
	invite *pb.PartyInvite

	seat      *seatConn
	place     *duo.Place
	seatToken string
	// Of the match: how many batches were sent, and whether the play is over.
	match  string
	sent   uint32
	played bool

	watch    *watcher
	conn     *fakeWatch
	watching []uint32
	seen     map[string]*seenPlay
}

// seenPlay is what a watcher holds of a play.
type seenPlay struct {
	begun bool
	sync  float64
	have  [2]uint32
	// asked is what they said they had when they last asked for it.
	asked [2]uint32
}

func newCrowd(t *testing.T, seed uint64) *crowd {
	c := &crowd{arena: newArena(t), r: rand.New(rand.NewPCG(seed, 99)), seed: seed, ruled: map[uint32]int32{}}
	c.realTables()
	c.h.deps.Logf = func(string, ...any) {}
	for i := range 6 {
		c.players = append(c.players, &visitor{crowd: c, id: fmt.Sprintf("p%d", i), seen: map[string]*seenPlay{}})
	}
	return c
}

func (c *crowd) once(in int) bool { return c.r.IntN(in) == 0 }

func (c *crowd) note(format string, args ...any) {
	c.done = append(c.done, c.now.Format("04:05.000 ")+fmt.Sprintf(format, args...))
}

func (c *crowd) fail(format string, args ...any) {
	c.t.Helper()
	c.t.Fatalf("seed %d: %s, after\n%s", c.seed, fmt.Sprintf(format, args...), strings.Join(c.done[max(0, len(c.done)-60):], "\n"))
}

func (c *crowd) play() {
	c.t.Helper()
	draining := false
	drain := func(on bool) {
		c.note("drain %v", on)
		draining = on
		c.drain(on)
		c.manager.Drain(on)
		c.round()
	}
	for range 800 {
		c.players[c.r.IntN(len(c.players))].roam()
		c.round()
		for _, p := range c.players {
			if !c.once(3) {
				p.drum()
				c.round()
			}
		}
		if c.once(200) {
			drain(!draining)
		}
		pause := time.Duration(c.r.IntN(1500)) * time.Millisecond
		if c.once(40) {
			pause = time.Duration(c.r.IntN(70)) * time.Second
		}
		c.wait(pause)
		c.round()
	}
	drain(false)
	for range 80 {
		c.wait(30 * time.Second)
		c.round()
	}
	for _, cab := range c.h.cabinets {
		if cab.state != pb.CabinetState_IDLE {
			c.fail("cabinet %d stays %v", cab.id(), cab.state)
		}
	}
	// Neither a ticket nor a place is kept: both would have a timer.
	if rooms := c.manager.DrainState().Rooms; rooms+len(c.timers) != 0 {
		c.fail("%d tables and %d timers are left", rooms, len(c.timers))
	}
}

// round lets everybody hear what the last step came to, and looks at the hall.
func (c *crowd) round() {
	c.t.Helper()
	c.settle()
	for _, p := range c.players {
		p.hear()
	}
	c.settle()
	c.check()
}

// check is what holds of a hall after every step.
func (c *crowd) check() {
	c.t.Helper()
	runs := func(t *timer) bool { return t != nil && !t.dead }
	seats := 0
	for _, cab := range c.h.cabinets {
		id := cab.id()
		if cab.play != nil {
			c.ruled[id] = cab.play.begin.GetBegin().Rules
		}
		if (cab.table == nil) != (cab.seats == [2]*seat{}) {
			c.fail("cabinet %d has the table %v and the seats %v", id, cab.table, cab.seats)
		}
		offer := cab.offer
		switch {
		case offer != nil && (offer.entry != cab.queue[0] || !runs(offer.timer) || len(offer.asked) == 0 || c.h.draining),
			offer != nil && offer.what == pb.Offer_TURN && cab.table != nil,
			offer != nil && offer.what == pb.Offer_SECOND_SEAT && (cab.seats[0] == nil || cab.seats[0].p != offer.host || cab.seats[1] != nil || keptApart(offer.asked[0], offer.host)):
			c.fail("cabinet %d asks what is not to be asked: %+v", id, offer)
		case offer == nil && cab.table == nil && len(cab.queue) > 0 && !c.h.draining:
			c.fail("cabinet %d is free and nobody of its queue is asked", id)
		}
		switch cab.state {
		case pb.CabinetState_IDLE:
			if cab.table != nil || len(cab.queue) > 0 {
				c.fail("cabinet %d is idle with players", id)
			}
		case pb.CabinetState_WAITING_2P:
			if cab.seats[0] == nil || cab.seats[1] == nil && !runs(cab.timer) {
				c.fail("cabinet %d waits for a second player without a first or without an end", id)
			}
		case pb.CabinetState_CHOOSING, pb.CabinetState_RESULT:
			if !runs(cab.timer) {
				c.fail("cabinet %d is %v without an end", id, cab.state)
			}
		}
		for i, s := range cab.seats {
			if s == nil {
				continue
			}
			seats++
			if s.p.cab != cab || s.p.seat != i {
				c.fail("%s does not know of their seat at %d", s.p.UserID, id)
			}
			there := slices.ContainsFunc(cab.room.GetMembers(), func(m *duopb.Member) bool { return m.UserId == s.p.UserID })
			if s.joined != there || !s.joined && !runs(s.timer) {
				c.fail("cabinet %d keeps a seat for %s: come %v, at the table %v", id, s.p.UserID, s.joined, there)
			}
		}
		for _, m := range cab.room.GetMembers() {
			if s := cab.seats[m.Seat-1]; m.Connected && (s == nil || s.p.UserID != m.UserId) {
				c.fail("%s plays at cabinet %d without a seat", m.UserId, id)
			}
		}
		for _, m := range cab.message().GetRoom().GetMembers() {
			if len(m.Flipped) > 0 {
				c.fail("everybody is told of flipped notes")
			}
		}
		for _, e := range cab.queue {
			for _, p := range e.people {
				if p.entry != e || p.cab != nil || c.h.byID[p.UserID] != p {
					c.fail("%s is in a queue they are not in", p.UserID)
				}
			}
			if len(e.people) == 0 || len(e.people) == 2 && keptApart(e.people[0], e.people[1]) {
				c.fail("cabinet %d has an entry of %d in its queue that is none", id, len(e.people))
			}
		}
	}
	for _, p := range c.h.people {
		if p.cab != nil {
			seats--
		}
		if p.entry != nil && !slices.Contains(p.entry.c.queue, p.entry) {
			c.fail("%s has a place in no queue", p.UserID)
		}
		if p.conn == nil && !p.overdue && !runs(p.awayTimer) {
			c.fail("%s is away for ever", p.UserID)
		}
	}
	if seats != 0 {
		c.fail("players sit where there is no seat of theirs")
	}
}

// hear takes what a player's streams were sent.
func (v *visitor) hear() {
	v.t.Helper()
	if v.hall != nil {
		n := v.hall.news()
		if n.welcome != nil {
			v.token = n.welcome.ResumeToken
		}
		if n.ticket != nil {
			v.ticket = n.ticket.Ticket
		}
		if n.offer != nil {
			v.offer = n.offer
		}
		if n.invite != nil {
			v.invite = n.invite
		}
		if v.hall.conn.closed != nil {
			v.hall.drop()
			v.hall = nil
		}
	}
	if v.seat != nil && v.seat.closed != "" {
		v.place.Disconnected()
		v.seat, v.place = nil, nil
	}
	if v.conn != nil {
		for _, e := range v.conn.events {
			v.see(e)
		}
		v.conn.events = nil
		if v.conn.over {
			v.watch, v.conn = nil, nil
		}
	}
}

func (v *visitor) see(e *pb.WatchEvent) {
	v.t.Helper()
	of := func(match string) *seenPlay {
		if v.seen[match] == nil {
			v.seen[match] = &seenPlay{sync: nothing}
		}
		return v.seen[match]
	}
	if b := e.GetBegin(); b != nil {
		play := of(b.Room.MatchId)
		play.begun, play.have = true, play.asked
	}
	if r := e.GetRefused(); r.GetCode() == errRulesMismatch.Code {
		v.watching = slices.DeleteFunc(v.watching, func(cabinet uint32) bool { return cabinet == r.CabinetId })
		rules := v.ruled[r.CabinetId]
		if play := v.cab(int(r.CabinetId)).play; play != nil {
			rules = play.begin.GetBegin().Rules
		}
		if v.watch.p.rules == rules {
			v.fail("%s is refused a play by their own rules", v.id)
		}
	}
	f := e.GetFrame()
	if f == nil {
		return
	}
	play := of(f.MatchId)
	if !play.begun {
		v.fail("%s is told how a play goes that has not begun", v.id)
	}
	for _, b := range f.Batches {
		if play.have[b.Seat-1]++; b.Batch.Batch != play.have[b.Seat-1] {
			v.fail("%s is sent batch %d of %v after %d", v.id, b.Batch.Batch, b.Seat, play.have[b.Seat-1]-1)
		}
	}
	// Only what is caught up on may be behind what was shown before.
	if f.SyncMs < play.sync && !f.CatchingUp {
		v.fail("%s is taken back from %v to %v", v.id, play.sync, f.SyncMs)
	}
	play.sync = max(play.sync, f.SyncMs)
	for _, cab := range v.h.cabinets {
		if cab.play != nil && cab.play.matchID == f.MatchId && f.SyncMs > cab.play.elapsed() {
			v.fail("%s is shown a play up to %v, %v before it is there", v.id, f.SyncMs, f.SyncMs-cab.play.elapsed())
		}
	}
}

// roam is something a player does in the hall, or as one who watches.
func (v *visitor) roam() {
	if v.hall == nil {
		if v.once(3) {
			token := []string{"", v.token}[v.r.IntN(2)]
			v.rules = 1
			if v.once(15) {
				v.rules = 2
			}
			v.note("%s enters, resumes %v, rules %d", v.id, token != "", v.rules)
			v.hall = v.connect(v.id, &pb.Enter{ResumeToken: token, Rules: v.rules})
		}
		return
	}
	cabinet, other := uint32(1+v.r.IntN(2)), v.players[v.r.IntN(len(v.players))].id
	switch v.r.IntN(22) {
	case 0:
		v.note("%s's line is cut", v.id)
		v.hall.drop()
		v.hall = nil
	case 1:
		if v.once(3) {
			v.note("%s leaves", v.id)
			v.hall.say(&pb.ClientMessage{Kind: &pb.ClientMessage_Leave{Leave: &pb.Leave{}}})
		}
	case 2, 3:
		open := v.once(2)
		v.note("%s sits at %d, open %v", v.id, cabinet, open)
		v.hall.sit(cabinet, open)
	case 4, 5:
		v.note("%s takes the seat at %d", v.id, cabinet)
		v.hall.takeSeat(cabinet)
	case 6, 7:
		v.note("%s queues at %d", v.id, cabinet)
		v.hall.queue(cabinet)
	case 8:
		v.note("%s queues at %d with %s", v.id, cabinet, other)
		v.hall.queue(cabinet, other)
	case 9:
		v.note("%s leaves the queue", v.id)
		v.hall.dequeue()
	case 10, 11, 12, 13:
		if v.offer != nil {
			accept, open := !v.once(3), v.once(2)
			v.note("%s answers %v: %v, open %v", v.id, v.offer.What, accept, open)
			v.hall.say(&pb.ClientMessage{Kind: &pb.ClientMessage_OfferAnswer{OfferAnswer: &pb.OfferAnswer{OfferId: v.offer.Id, Accept: accept, Open: open}}})
		}
	case 14, 15:
		if v.invite != nil {
			accept := !v.once(3)
			v.note("%s answers %s: %v", v.id, v.invite.FromUserId, accept)
			v.hall.say(&pb.ClientMessage{Kind: &pb.ClientMessage_PartyAnswer{PartyAnswer: &pb.PartyAnswer{InviteId: v.invite.Id, Accept: accept}}})
		}
	case 16:
		if v.once(3) {
			v.note("%s stands up", v.id)
			v.hall.stand()
		}
	case 17:
		if v.once(2) {
			v.apart[v.id] = nil
			if v.once(2) {
				v.apart[v.id] = []string{other}
			}
			v.note("%s has blocked %v", v.id, v.apart[v.id])
			v.hall.say(&pb.ClientMessage{Kind: &pb.ClientMessage_BlocksChanged{BlocksChanged: &pb.BlocksChanged{}}})
		}
	default:
		v.look(cabinet)
	}
}

// look is something a player does who watches, or is about to.
func (v *visitor) look(cabinet uint32) {
	if v.watch == nil {
		conn := &fakeWatch{}
		var w *watcher
		var err error
		v.meanwhile(func() { w, err = v.h.Watch(v.id, conn) })
		if err != nil {
			return
		}
		v.watch, v.conn, v.watching = w, conn, nil
	}
	if v.once(6) {
		v.note("%s's Watch is cut", v.id)
		v.watch.Disconnected()
		return
	}
	subscribe := &pb.Subscribe{CabinetId: cabinet}
	if on := v.cab(int(cabinet)).play; on != nil && v.seen[on.matchID] != nil {
		if watching := slices.Contains(v.watching, cabinet); !watching || v.once(2) {
			play := v.seen[on.matchID]
			play.asked = play.have
			subscribe.MatchId, subscribe.Have = on.matchID, slices.Clone(play.asked[:])
		}
	}
	v.note("%s subscribes to %v", v.id, subscribe)
	v.watching = append(v.watching, cabinet)
	times := 1
	if v.once(4) {
		times += v.r.IntN(2 * showBurst)
	}
	for range times {
		v.watch.Handle(&pb.WatchRequest{Kind: &pb.WatchRequest_Subscribe{Subscribe: subscribe}})
	}
}

// comes opens the Seat stream, with the last ticket or as one who was cut off.
func (v *visitor) comes() {
	newest := false
	join := &duopb.Join{Protocol: duo.Protocol, Rules: v.rules}
	switch {
	case v.seatToken != "" && v.once(2):
		join.Target = &duopb.Join_Resume{Resume: &duopb.Resume{Token: v.seatToken, MatchId: v.match, HaveBatch: 0}}
	case v.ticket != "" && v.once(2):
		join.Target = &duopb.Join_SeatTicket{SeatTicket: v.ticket}
		v.used, v.ticket, newest = v.ticket, "", true
	case v.used != "" && v.once(4):
		join.Target = &duopb.Join_SeatTicket{SeatTicket: v.used}
	default:
		return
	}
	conn := &seatConn{}
	place, err := v.manager.Sit(player(v.id), join, conn)
	v.note("%s comes to the drum with a %T: %v", v.id, join.Target, err)
	v.seatToken = conn.token
	if p := v.h.byID[v.id]; err != nil && newest && p != nil && p.cab != nil && !p.cab.seats[p.seat].joined && !v.h.draining {
		v.fail("%s has a seat at cabinet %d and may not take it", v.id, p.cab.id())
	}
	if err != nil {
		v.used = ""
	} else {
		v.place, v.seat = place, conn
	}
}

// drum is something a player does at the drum.
func (v *visitor) drum() {
	if v.seat == nil {
		v.comes()
		return
	}
	say := func(m *duopb.ClientMessage) {
		if err := v.place.Handle(m); err != nil {
			v.fail("%s sent what no client does: %v", v.id, err)
		}
	}
	switch {
	case v.once(60):
		v.note("%s's Seat is cut", v.id)
		v.place.Disconnected()
		v.seat, v.place = nil, nil
		return
	case v.once(150):
		v.note("%s leaves the drum", v.id)
		say(&duopb.ClientMessage{Kind: &duopb.ClientMessage_Leave{Leave: &duopb.Leave{}}})
		return
	case v.seat.room == nil:
		return
	}
	room := v.seat.room
	switch room.Phase {
	case duopb.Phase_SELECT:
		if v.once(3) {
			say(&duopb.ClientMessage{Kind: &duopb.ClientMessage_PickSong{PickSong: &duopb.PickSong{Round: room.Round, Source: alpha.Source, ChartId: alpha.ChartID}}})
		}
	case duopb.Phase_SETUP:
		if v.once(20) {
			say(&duopb.ClientMessage{Kind: &duopb.ClientMessage_UnpickSong{UnpickSong: &duopb.UnpickSong{Round: room.Round}}})
		} else if v.once(2) {
			setup := &duopb.Setup{Course: "Oni", Side: "single", DifficultyId: 1, ChartHash: "x", Level: 8, Speed: 10}
			say(&duopb.ClientMessage{Kind: &duopb.ClientMessage_SetSetup{SetSetup: &duopb.SetSetup{Round: room.Round, Setup: setup, Ready: true}}})
		}
	case duopb.Phase_LOADING:
		if slices.ContainsFunc(room.Members, func(m *duopb.Member) bool { return !m.Prepared }) {
			say(&duopb.ClientMessage{Kind: &duopb.ClientMessage_Prepared{Prepared: &duopb.Prepared{Round: room.Round, Ok: !v.once(20), AudioHash: "s", Flipped: []int32{0, 3}}}})
		} else {
			say(&duopb.ClientMessage{Kind: &duopb.ClientMessage_Loaded{Loaded: &duopb.Loaded{Round: room.Round, Ok: !v.once(20), Digest_1P: "one", Digest_2P: "two", LeadMs: 500}}})
		}
	case duopb.Phase_STARTING:
		if v.seat.start != nil {
			say(&duopb.ClientMessage{Kind: &duopb.ClientMessage_StartAnswer{StartAnswer: &duopb.StartAnswer{Round: room.Round, MatchId: v.seat.start.MatchId, Ok: !v.once(20)}}})
		}
	case duopb.Phase_PLAYING:
		v.strike(room.MatchId, say)
	case duopb.Phase_RESULT:
		if v.once(4) {
			say(&duopb.ClientMessage{Kind: &duopb.ClientMessage_Again{Again: &duopb.Again{Round: room.Round, Ready: !v.once(5)}}})
		}
	}
}

// strike is a player who plays a song of twenty seconds. Sometimes they are ahead of it.
func (v *visitor) strike(match string, say func(*duopb.ClientMessage)) {
	const length = 20_000
	if match != v.match {
		v.match, v.sent, v.played = match, 0, false
	}
	switch {
	case v.played, v.once(25):
		return
	case v.seat.start == nil || v.once(80):
		// Who has not been told of the start came back with a game started again.
		v.note("%s gives up", v.id)
		v.played = true
		say(&duopb.ClientMessage{Kind: &duopb.ClientMessage_Abandon{Abandon: &duopb.AbandonPlay{MatchId: match}}})
		return
	}
	at := v.ClockMs() - v.seat.start.StartServerMs
	if v.once(50) {
		at += 5000
	}
	if at > length {
		v.note("%s finishes", v.id)
		v.played = true
		say(&duopb.ClientMessage{Kind: &duopb.ClientMessage_Finish{Finish: &duopb.FinishPlay{MatchId: match, LastBatch: v.sent, FinalMs: length, Stats: &duopb.PlayStats{}}}})
		return
	}
	for range 1 + v.r.IntN(3) {
		v.sent++
		say(&duopb.ClientMessage{Kind: &duopb.ClientMessage_Inputs{Inputs: &duopb.InputBatch{MatchId: match, Batch: v.sent, ProgressMs: at - v.r.Float64()*50}}})
	}
}

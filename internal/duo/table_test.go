package duo

import (
	"fmt"
	"maps"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
	pb "ourtaiko.dev/net/internal/duo/duopb"
)

// watcher writes down what the observer of a table is told, a word for each thing.
type watcher struct {
	seen  []string
	rooms []*pb.Room
	// started are the rooms of Started.
	started []*pb.Room
}

func (o *watcher) add(format string, args ...any) {
	o.seen = append(o.seen, fmt.Sprintf(format, args...))
}

func (o *watcher) Room(room *pb.Room) { o.rooms = append(o.rooms, room) }
func (o *watcher) Started(room *pb.Room, startServerMs float64, digests [2]string) {
	o.started = append(o.started, room)
	o.add("started %v %v %q", room.Phase, startServerMs, digests)
}
func (o *watcher) Batch(matchID string, seat int, b *pb.InputBatch) {
	o.add("batch %d.%d to %v", seat, b.Batch, b.ProgressMs)
}
func (o *watcher) Seat(matchID string, seat int, connected, left bool) {
	o.add("seat %d connected=%v left=%v", seat, connected, left)
}
func (o *watcher) Finished(matchID string, seat int, finish *pb.FinishPlay) {
	o.add("finished %d %d", seat, finish.Stats.Score)
}
func (o *watcher) Gone(userID string, seat int, code string) {
	o.add("gone %s %d %s", userID[:1], seat, code)
}
func (o *watcher) Emptied() { o.add("emptied") }

// told checks what the observer was told since the last time.
func (o *watcher) told(t *testing.T, want ...string) {
	t.Helper()
	if !slices.Equal(o.seen, want) {
		t.Fatalf("the observer was told\n%s\nwant\n%s", strings.Join(o.seen, "\n"), strings.Join(want, "\n"))
	}
	o.seen = nil
}

func (w *world) table() (*Table, *watcher) {
	o := &watcher{}
	return w.m.OpenTable(TableConfig{Protocol: 1, Rules: 1, Observer: o}), o
}

func withTicket(ticket string) *pb.Join {
	return &pb.Join{Target: &pb.Join_SeatTicket{SeatTicket: ticket}, Protocol: 1, Rules: 1}
}

// sits brings player n to a seat of the table.
func (w *world) sits(table *Table, n, seat int) *user {
	w.t.Helper()
	conn := &fakeConn{}
	place, err := w.m.Sit(account(n), withTicket(table.Invite(account(n).UserID, seat)), conn)
	if err != nil {
		w.t.Fatalf("player %d could not sit down: %v", n, err)
	}
	return &user{w, n, place, conn}
}

func (w *world) refusedSeat(n int, join *pb.Join, code string) {
	w.t.Helper()
	_, err := w.m.Sit(account(n), join, &fakeConn{})
	w.refused(err, code)
}

// plays takes whoever sits at a table from SELECT to PLAYING. Each gives the digest of the
// seats taken only.
func (w *world) plays(users ...*user) (match string) {
	w.t.Helper()
	for _, u := range users {
		if u.room().Chooser == u.welcome().Seat {
			u.say(pick(u.room().Round, songA))
			break
		}
	}
	round := users[0].room().Round
	for _, u := range users {
		u.say(readied(round))
	}
	for _, u := range users {
		u.say(preparedFor(round))
	}
	for _, u := range users {
		loaded := loadedFor(round)
		if len(users) == 1 && u.welcome().Seat == pb.Seat_SEAT_1P {
			loaded.Digest_2P = ""
		} else if len(users) == 1 {
			loaded.Digest_1P = ""
		}
		u.say(loaded)
	}
	match = users[0].room().MatchId
	for _, u := range users {
		u.say(&pb.StartAnswer{Round: round, MatchId: match, Ok: true})
	}
	users[0].phase(pb.Phase_PLAYING)
	return match
}

func TestOnePlayerPlaysAloneAtATable(t *testing.T) {
	for seat, digests := range []string{`["one" ""]`, `["" "two"]`} {
		t.Run(fmt.Sprintf("%dP", seat+1), func(t *testing.T) {
			w := newWorld(t)
			table, o := w.table()
			a := w.sits(table, 1, seat)
			a.phase(pb.Phase_WAITING)
			table.Begin()
			me := pb.Seat(seat + 1)
			if r := a.room(); r.Phase != pb.Phase_SELECT || r.Chooser != me || r.Code != "" || len(r.Members) != 1 || a.welcome().Seat != me {
				t.Fatalf("%v", r)
			}
			o.told(t)
			for song := range int32(2) {
				start := w.m.ClockMs() + 5000
				match := w.plays(a)
				a.say(batch(match, 1))
				a.say(batch(match, 2))
				a.say(&pb.InputBatch{MatchId: match, Batch: 3, ProgressMs: 150})
				a.say(finished(match, 3))
				if r := a.room(); r.Phase != pb.Phase_RESULT || r.Completed != song+1 || r.Chooser != me {
					t.Fatalf("%v", r)
				}
				o.told(t, fmt.Sprintf("started PLAYING %v %s", start, digests), fmt.Sprintf("batch %d.1 to 100", seat), fmt.Sprintf("batch %d.2 to 200", seat),
					fmt.Sprintf("batch %d.3 to 200", seat), fmt.Sprintf("finished %d 3000", seat))
				a.say(&pb.Again{Round: a.room().Round, Ready: true})
				a.phase(pb.Phase_SELECT)
			}
			if len(a.conn.got()) != 0 || last(a.conn, (*pb.ServerMessage).GetPartnerFinish) != nil {
				t.Fatal("somebody else's play was passed on")
			}
			// What the observer sees is what the seats see.
			if sent := each(a.conn, (*pb.ServerMessage).GetRoom); len(sent) != len(o.rooms) {
				t.Fatalf("%d snapshots were sent, %d told", len(sent), len(o.rooms))
			}
			a.say(&pb.Leave{})
			a.closedWith("LEFT")
			o.told(t, fmt.Sprintf("gone 1 %d LEFT", seat), "emptied")
			if len(w.m.rooms)+len(w.m.places)+len(w.m.tokens)+len(w.m.tickets)+len(w.clock.timers) != 0 {
				t.Fatalf("something is left: %+v", w.m)
			}
		})
	}
}

func TestTheRoundOfOnePlayerFallsBackAsAPairs(t *testing.T) {
	w := newWorld(t)
	table, o := w.table()
	a := w.sits(table, 1, 1)
	table.Begin()
	a.say(pick(1, songA))
	a.say(readied(2))
	a.say(preparedFor(2))
	bad := loadedFor(2)
	bad.Digest_2P = ""
	w.refused(a.try(bad), "PROTOCOL_ERROR")
	w.advance(DefaultTimings.Loading)
	a.say(readied(3))
	a.say(preparedFor(3))
	a.say(loadedFor(3))
	a.phase(pb.Phase_STARTING)
	w.advance(DefaultTimings.StartAnswer)
	for i, n := range each(a.conn, (*pb.ServerMessage).GetNotice) {
		if n.Code != []string{"LOAD_TIMEOUT", "START_VOIDED"}[i] || n.Seat != pb.Seat_SEAT_2P {
			t.Fatalf("%v", n)
		}
	}
	a.phase(pb.Phase_SETUP)
	// Nobody agreed on a start: there was no match.
	o.told(t)
}

// Who watches a table draws the stage its players do.
func TestTheObserverIsToldTheStageSeed(t *testing.T) {
	w := newWorld(t)
	table, o := w.table()
	a, b := w.sits(table, 1, 0), w.sits(table, 2, 1)
	match := w.plays(a, b)
	a.say(finished(match, 0))
	b.say(finished(match, 0))
	want := seeds(t, each(a.conn, (*pb.ServerMessage).GetRoom))
	if got := seeds(t, append(o.rooms, o.started...)); len(want) != 1 || len(o.started) != 1 || !maps.Equal(got, want) {
		t.Fatalf("the observer was told %v, the players %v", got, want)
	}
}

func TestTwoAtATableTakeTurns(t *testing.T) {
	w := newWorld(t)
	table, o := w.table()
	// Whoever comes first may be 2P.
	b := w.sits(table, 2, 1)
	b.phase(pb.Phase_WAITING)
	a := w.sits(table, 1, 0)
	if r := b.room(); r.Phase != pb.Phase_SELECT || r.Chooser != pb.Seat_SEAT_1P || len(r.Members) != 2 {
		t.Fatalf("%v", r)
	}
	round, match := w.loaded(a, b)
	start := w.m.ClockMs() + 5000
	a.say(&pb.StartAnswer{Round: round, MatchId: match, Ok: true})
	a.say(batch(match, 1))
	o.told(t)
	// What came before the start was agreed on is told after it.
	b.say(&pb.StartAnswer{Round: round, MatchId: match, Ok: true})
	b.say(batch(match, 1))
	b.drop()
	b.back(match, 1)
	b.say(finished(match, 1))
	a.say(finished(match, 1))
	o.told(t, fmt.Sprintf(`started PLAYING %v ["one" "two"]`, start), "batch 0.1 to 100", "batch 1.1 to 100",
		"seat 1 connected=false left=false", "seat 1 connected=true left=false", "finished 1 1000", "finished 0 1000")
	if r := a.room(); r.Completed != 1 || r.Chooser != pb.Seat_SEAT_2P || !slices.Equal(a.conn.got(), []uint32{1}) || last(a.conn, (*pb.ServerMessage).GetPartnerFinish) == nil {
		t.Fatalf("%v", r)
	}
	a.say(&pb.Again{Round: round, Ready: true})
	a.phase(pb.Phase_RESULT)
	b.say(&pb.Again{Round: round, Ready: true})
	a.phase(pb.Phase_SELECT)
	table.Close("TURN_OVER", "")
	a.closedWith("TURN_OVER")
	b.closedWith("TURN_OVER")
	o.told(t, "gone 1 0 TURN_OVER", "gone 2 1 TURN_OVER", "emptied")
	table.Close("TURN_OVER", "")
	table.Remove(a.welcome().UserId, "", "")
	table.Begin()
	if table.Invite(account(1).UserID, 0) != "" {
		t.Fatal("a closed table invites")
	}
	o.told(t)
}

// Before a play, whoever stays picks a song alone, whichever seat they have.
func TestWhoStaysAtATableGoesOnAlone(t *testing.T) {
	for name, bring := range map[string]func(w *world, a, b *user){
		"select": func(w *world, a, b *user) {},
		"setup":  func(w *world, a, b *user) { a.say(pick(1, songA)) },
		"loading": func(w *world, a, b *user) {
			round := w.ready(a, b)
			a.say(preparedFor(round))
			b.say(preparedFor(round))
			b.say(loadedFor(round))
		},
		"start": func(w *world, a, b *user) {
			round, match := w.loaded(a, b)
			b.say(&pb.StartAnswer{Round: round, MatchId: match, Ok: true})
		},
	} {
		for goes := range 2 {
			t.Run(fmt.Sprintf("%s without %dP", name, goes+1), func(t *testing.T) {
				w := newWorld(t)
				table, o := w.table()
				users := []*user{w.sits(table, 1, 0), w.sits(table, 2, 1)}
				bring(w, users[0], users[1])
				stays := users[1-goes]
				users[goes].drop()
				w.advance(DefaultTimings.ReconnectGrace)
				o.told(t, fmt.Sprintf("gone %d %d ", goes+1, goes))
				if r := stays.room(); stays.conn.closed != nil || r.Phase != pb.Phase_SELECT || len(r.Members) != 1 || r.Chooser != stays.welcome().Seat || r.Song != nil || stays.me().Setup != nil {
					t.Fatalf("%v", r)
				}
				match := w.plays(stays)
				stays.say(finished(match, 0))
				if r := stays.room(); r.Phase != pb.Phase_RESULT || r.Completed != 1 {
					t.Fatalf("%v", r)
				}
			})
		}
	}
}

// A pick still being looked up is the picker's: it goes with them, and stays with them.
func TestAPickGoesWithItsPicker(t *testing.T) {
	for goes, want := range []pb.Phase{pb.Phase_SELECT, pb.Phase_SETUP} {
		w := newWorld(t)
		table, _ := w.table()
		users := []*user{w.sits(table, 1, 0), w.sits(table, 2, 1)}
		w.hold = true
		users[0].say(pick(1, songA))
		users[goes].say(&pb.Leave{})
		w.settle()
		users[1-goes].phase(want)
	}
}

func TestWhoStaysAtATablePlaysToTheEndAndOn(t *testing.T) {
	for goes := range 2 {
		for name, finishes := range map[string]bool{"finished": true, "not finished": false} {
			t.Run(fmt.Sprintf("%dP goes, %s", goes+1, name), func(t *testing.T) {
				w := newWorld(t)
				table, o := w.table()
				users := []*user{w.sits(table, 1, 0), w.sits(table, 2, 1)}
				goer, stays := users[goes], users[1-goes]
				match := w.plays(users...)
				if finishes {
					goer.say(finished(match, 0))
				}
				o.seen = nil
				goer.say(&pb.Leave{})
				o.told(t, fmt.Sprintf("gone %d %d LEFT", goes+1, goes), fmt.Sprintf("seat %d connected=false left=%v", goes, !finishes))
				stays.phase(pb.Phase_PLAYING)
				stays.say(batch(match, 1))
				stays.say(finished(match, 1))
				completed := int32(0)
				if finishes {
					completed = 1
				}
				// The result shows both, and it is the turn of the one who is here.
				if r := stays.room(); r.Phase != pb.Phase_RESULT || r.Completed != completed || len(r.Members) != 2 || r.Chooser != stays.welcome().Seat {
					t.Fatalf("%v", r)
				}
				stays.say(&pb.Again{Round: stays.room().Round, Ready: true})
				// Alone, in the seat they had.
				if r := stays.room(); r.Phase != pb.Phase_SELECT || len(r.Members) != 1 || r.Members[0].Seat != pb.Seat(2-goes) || r.Members[0].UserId != account(2-goes).UserID || r.Chooser != r.Members[0].Seat {
					t.Fatalf("%v", r)
				}
				w.plays(stays)
			})
		}
	}
}

func TestATableAfterAPlayBothGaveUpOrAResultOneLeaves(t *testing.T) {
	w := newWorld(t)
	table, _ := w.table()
	a, b := w.sits(table, 1, 0), w.sits(table, 2, 1)
	match := w.plays(a, b)
	a.say(&pb.Leave{})
	b.say(&pb.AbandonPlay{MatchId: match})
	b.phase(pb.Phase_RESULT)
	b.say(&pb.Leave{})
	if len(w.m.rooms) != 0 {
		t.Fatal("the table is still open")
	}

	table, _ = w.table()
	a, b = w.sits(table, 1, 0), w.sits(table, 2, 1)
	match = w.plays(a, b)
	b.say(finished(match, 0))
	a.say(finished(match, 0))
	a.say(&pb.Again{Round: a.room().Round, Ready: true})
	b.say(&pb.Leave{})
	if r := a.room(); r.Phase != pb.Phase_RESULT || a.me().Again || r.Chooser != pb.Seat_SEAT_1P || a.conn.closed != nil {
		t.Fatalf("%v", r)
	}
	a.say(&pb.Again{Round: a.room().Round, Ready: true})
	a.phase(pb.Phase_SELECT)
}

func TestATicketIsForOneAccountAndThirtySeconds(t *testing.T) {
	w := newWorld(t)
	table, _ := w.table()
	invite := func(n, seat int) string { return table.Invite(account(n).UserID, seat) }
	ticket := invite(1, 0)
	w.refusedSeat(2, withTicket(ticket), "ROOM_NOT_FOUND")
	w.refusedSeat(1, withTicket(""), "ROOM_NOT_FOUND")
	other := withTicket(ticket)
	other.Rules = 2
	w.refusedSeat(1, other, "RULES_MISMATCH")
	other = withTicket(ticket)
	other.Protocol = Protocol + 1
	w.refusedSeat(1, other, "UPDATE_REQUIRED")
	w.advance(TicketLife)
	w.refusedSeat(1, withTicket(ticket), "ROOM_NOT_FOUND")

	// A seat has one ticket, and so has a player.
	first := invite(1, 0)
	second := invite(2, 0)
	w.refusedSeat(1, withTicket(first), "ROOM_NOT_FOUND")
	third := invite(2, 1)
	w.refusedSeat(2, withTicket(second), "ROOM_NOT_FOUND")
	w.advance(TicketLife - time.Second)
	b := &user{w: w, n: 2, conn: &fakeConn{}}
	var err error
	if b.place, err = w.m.Sit(account(2), withTicket(third), b.conn); err != nil {
		t.Fatal(err)
	}
	w.advance(time.Second)
	w.refusedSeat(2, withTicket(third), "ROOM_NOT_FOUND")

	// Neither a seat that is taken nor a second one is to be had, nor any once it began.
	late := invite(1, 0)
	if late == "" || invite(1, 1) != "" || invite(2, 0) != "" {
		t.Fatal("who is invited where")
	}
	table.Begin()
	w.refusedSeat(1, withTicket(late), "ROOM_NOT_FOUND")
	if invite(1, 0) != "" {
		t.Fatal("invited to a table that waits for nobody")
	}
	b.phase(pb.Phase_SELECT)
}

func TestOnlyTicketsOpenSeatsAndOnlyTheirService(t *testing.T) {
	w := newWorld(t)
	table, _ := w.table()
	for _, join := range []*pb.Join{quick(), private(), byCode("10001"), {Protocol: 1, Rules: 1}} {
		w.refusedSeat(1, join, "PROTOCOL_ERROR")
	}
	// Remote two-player play knows no tickets, be they good.
	w.refusedJoin(1, withTicket("none"), "PROTOCOL_ERROR")
	w.refusedJoin(1, withTicket(table.Invite(account(1).UserID, 0)), "PROTOCOL_ERROR")
	if len(w.m.rooms) != 1 || len(w.m.places) != 0 {
		t.Fatal("a refused join left something")
	}
}

func TestComingBackToATable(t *testing.T) {
	w := newWorld(t)
	table, _ := w.table()
	a := w.sits(table, 1, 0)
	resume := func(match string, have uint32) {
		t.Helper()
		conn := &fakeConn{}
		place, err := w.m.Sit(account(1), &pb.Join{Target: &pb.Join_Resume{Resume: &pb.Resume{Token: a.welcome().ResumeToken, MatchId: match, HaveBatch: have}}}, conn)
		if err != nil {
			t.Fatal(err)
		}
		a.place, a.conn = place, conn
	}
	// One who comes back to a table that waits is not paired with a stranger.
	a.drop()
	w.join(3, quick())
	resume("", 0)
	a.phase(pb.Phase_WAITING)
	table.Begin()
	match := w.plays(a)
	a.say(batch(match, 1))
	a.drop()
	w.advance(14 * time.Second)
	resume(match, 0)
	if a.welcome().AckedBatch != 1 || a.room().Phase != pb.Phase_PLAYING || len(a.conn.got()) != 0 {
		t.Fatalf("%v", a.conn.messages)
	}

	// A game started again has no token: with a ticket for its own seat it is let back, also
	// while the server drains, and has left the play.
	ticket := table.Invite(account(1).UserID, 0)
	w.m.Drain(true)
	a.drop()
	a.conn = &fakeConn{}
	var err error
	if a.place, err = w.m.Sit(account(1), withTicket(ticket), a.conn); err != nil {
		t.Fatal(err)
	}
	if !a.me().LeftPlay || a.room().Phase != pb.Phase_RESULT || a.welcome().Seat != pb.Seat_SEAT_1P {
		t.Fatalf("%v", a.room())
	}

	// A ticket for a place that has been left since is good for nothing.
	ticket = table.Invite(account(1).UserID, 0)
	a.say(&pb.Leave{})
	w.refusedSeat(1, withTicket(ticket), "DRAINING")
}

// The answer to a ticket is lost on the way, and the game tries again with the one it has.
func TestATicketIsGoodAgainForItsOwnSeat(t *testing.T) {
	w := newWorld(t)
	table, o := w.table()
	again := func(ticket string) *user {
		t.Helper()
		u := &user{w: w, n: 1, conn: &fakeConn{}}
		var err error
		if u.place, err = w.m.Sit(account(1), withTicket(ticket), u.conn); err != nil {
			t.Fatal(err)
		}
		if u.welcome().Seat != pb.Seat_SEAT_1P || u.room().Members[0].UserId != account(1).UserID {
			t.Fatalf("%v %v", u.welcome(), u.room())
		}
		return u
	}
	ticket := table.Invite(account(1).UserID, 0)
	a := again(ticket)
	b := again(ticket)
	a.closedWith("REPLACED")
	// The stream that broke is found out about only now.
	a.place.Disconnected()
	if !b.me().Connected {
		t.Fatal("the new stream went with the old one")
	}
	b.place.Disconnected()
	b = again(ticket)
	o.told(t)
	w.refusedSeat(2, withTicket(ticket), "ROOM_NOT_FOUND")
	other := withTicket(ticket)
	other.Rules = 2
	w.refusedSeat(1, other, "RULES_MISMATCH")

	// Not once there is a newer one, nor when the time is over, nor for a seat they have left.
	newer := table.Invite(account(1).UserID, 0)
	w.refusedSeat(1, withTicket(ticket), "ROOM_NOT_FOUND")
	b = again(newer)
	w.advance(TicketLife)
	w.refusedSeat(1, withTicket(newer), "ROOM_NOT_FOUND")

	newer = table.Invite(account(1).UserID, 0)
	again(newer)
	kept := table.Invite(account(2).UserID, 1)
	table.Remove(account(1).UserID, "", "")
	w.refusedSeat(1, withTicket(newer), "ROOM_NOT_FOUND")
	if _, err := w.m.Sit(account(2), withTicket(kept), &fakeConn{}); err != nil {
		t.Fatal(err)
	}

	// Two who have both come leave no ticket the table would wait for.
	last, seen := w.table()
	one, two := w.sits(last, 1, 0), w.sits(last, 2, 1)
	one.say(&pb.Leave{})
	two.say(&pb.Leave{})
	seen.told(t, "gone 1 0 LEFT", "gone 2 1 LEFT", "emptied")
}

// The first of two who were invited leaves before the other has come: the table waits for the other.
func TestATableWaitsForWhoIsInvited(t *testing.T) {
	for goes := range 2 {
		w := newWorld(t)
		table, o := w.table()
		goer, ticket := w.sits(table, 1, goes), table.Invite(account(2).UserID, 1-goes)
		goer.say(&pb.Leave{})
		goer.closedWith("LEFT")
		o.told(t, fmt.Sprintf("gone 1 %d LEFT", goes))
		if room := o.rooms[len(o.rooms)-1]; room.Phase != pb.Phase_WAITING || len(room.Members) != 0 {
			t.Fatalf("%v", room)
		}
		b := &user{w, 2, nil, &fakeConn{}}
		var err error
		if b.place, err = w.m.Sit(account(2), withTicket(ticket), b.conn); err != nil {
			t.Fatal(err)
		}
		b.phase(pb.Phase_WAITING)
		table.Begin()
		w.plays(b)
		b.say(&pb.Leave{})
		o.seen = o.seen[len(o.seen)-1:]
		o.told(t, "emptied")
	}

	// A ticket of one's own keeps nothing open, and is good for nothing after.
	w := newWorld(t)
	table, o := w.table()
	a := w.sits(table, 1, 0)
	table.Invite(account(1).UserID, 0)
	a.say(&pb.Leave{})
	o.told(t, "gone 1 0 LEFT", "emptied")
	if len(w.m.rooms)+len(w.m.tickets)+len(w.clock.timers) != 0 {
		t.Fatal("something is left")
	}
}

// Everybody who watches a table is sent the flipped notes, so that how many there are is bounded by
// what charts have. A pair's room goes on taking what it took.
func TestFlippedNotesAtATable(t *testing.T) {
	flips := func(last int32) *pb.Prepared {
		p := preparedFor(2)
		p.Flipped = []int32{1, last}
		return p
	}
	w := newWorld(t)
	table, _ := w.table()
	a := w.sits(table, 1, 0)
	table.Begin()
	a.say(pick(1, songA))
	a.say(readied(2))
	a.phase(pb.Phase_LOADING)
	w.refused(a.try(flips(1<<20)), "PROTOCOL_ERROR")
	w.refused(a.try(flips(maxFlipped)), "PROTOCOL_ERROR")
	all := preparedFor(2)
	all.Flipped = make([]int32, maxFlipped)
	for i := range all.Flipped {
		all.Flipped[i] = int32(i)
	}
	if size := proto.Size(&pb.ClientMessage{Kind: &pb.ClientMessage_Prepared{Prepared: all}}); size > maxMessageBytes {
		t.Fatal("the most that may be flipped is more than a message holds:", size)
	}
	a.say(all)
	if len(a.me().Flipped) != maxFlipped {
		t.Fatal(len(a.me().Flipped))
	}

	c, d := newWorld(t).pair()
	c.w.ready(c, d)
	c.say(flips(1 << 20))
	if len(c.me().Flipped) != 2 {
		t.Fatalf("%v", c.me())
	}
}

func TestATableIsRemovedFromClosedAndDrained(t *testing.T) {
	w := newWorld(t)
	table, o := w.table()
	a, b := w.sits(table, 1, 0), w.sits(table, 2, 1)
	table.Remove(account(1).UserID, "TOO_SLOW", "")
	a.closedWith("TOO_SLOW")
	b.phase(pb.Phase_SELECT)
	table.Remove(account(1).UserID, "TOO_SLOW", "")
	o.told(t, "gone 1 0 TOO_SLOW")

	// An invitation is taken back with the player it was for.
	waits, waiting := w.table()
	ticket := waits.Invite(account(3).UserID, 0)
	waits.Begin()
	waits.Remove(account(3).UserID, "", "")
	w.refusedSeat(3, withTicket(ticket), "ROOM_NOT_FOUND")
	ticket = waits.Invite(account(3).UserID, 0)

	// Sitting down elsewhere gives the seat up.
	third, _ := w.table()
	b2 := w.sits(third, 2, 0)
	b.closedWith("REPLACED")
	o.told(t, "gone 2 1 REPLACED", "emptied")

	third.Begin()
	match := w.plays(b2)
	if s := w.m.DrainState(); s.Rooms != 2 || s.Busy != 1 {
		t.Fatalf("%+v", s)
	}
	w.m.Drain(true)
	waiting.told(t, "emptied")
	w.refusedSeat(3, withTicket(ticket), "DRAINING")
	if s := w.m.DrainState(); !s.Draining || s.Rooms != 1 || s.Busy != 1 {
		t.Fatalf("%+v", s)
	}
	b2.say(finished(match, 0))
	b2.say(&pb.Again{Round: b2.room().Round, Ready: true})
	b2.phase(pb.Phase_RESULT)
	if s := w.m.DrainState(); s.Busy != 0 {
		t.Fatalf("%+v", s)
	}
	w.m.Close()
	b2.closedWith("DRAINING")
	closed, last := w.table()
	last.told(t, "emptied")
	if closed.Invite(account(1).UserID, 0) != "" || len(w.m.rooms)+len(w.m.tickets)+len(w.clock.timers) != 0 {
		t.Fatal("a table is open after the end")
	}
}

// How many there may be is not the rooms' to say (MaxRooms is of pairs).
func TestTablesNobodyUsesAreClosed(t *testing.T) {
	w := newWorld(t)
	for range MaxRooms + 1 {
		w.m.OpenTable(TableConfig{Protocol: 1, Rules: 1})
	}
	table, o := w.table()
	w.advance(DefaultTimings.Idle)
	o.told(t, "emptied")
	if len(w.m.rooms) != 0 || table.Invite(account(1).UserID, 0) != "" {
		t.Fatalf("%d tables are open", len(w.m.rooms))
	}
}

// seats is a service of another program whose streams come to tables, as World.Seat.
type seats struct {
	pb.UnimplementedDuoServer
	streams *Streams
}

func (s seats) Connect(stream pb.Duo_ConnectServer) error {
	player, err := SignIn(stream.Context(), testAccounts, func(string, ...any) {})
	if err != nil {
		return err
	}
	return s.streams.Serve(stream, player)
}

func TestATableOverLinesThatBreak(t *testing.T) {
	m := NewManager(Deps{Catalog: &twoSongs{}, Logf: func(string, ...any) {}})
	streams := NewStreams(m, m.Sit, StreamConfig{})
	server := grpc.NewServer(ServerOptions()...)
	pb.RegisterDuoServer(server, seats{streams: streams})
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve(l)
	t.Cleanup(server.Stop)
	addr := l.Addr().String()

	stranger := dial(t, addr, bobToken)
	stranger.say(quick())
	stranger.closedWith("PROTOCOL_ERROR")

	table := m.OpenTable(TableConfig{Protocol: 1, Rules: 1})
	a := dial(t, addr, aliceToken)
	a.say(withTicket(table.Invite(alice.UserID, 1)))
	token := a.welcome().ResumeToken
	a.phase(pb.Phase_WAITING)
	table.Begin()
	a.phase(pb.Phase_SELECT)
	a.say(pick(1, songA))
	a.phase(pb.Phase_SETUP)
	a.say(readied(2), preparedFor(2), &pb.Loaded{Round: 2, Ok: true, Digest_2P: "two"})
	match := a.next("start_play", func(m *pb.ServerMessage) bool { return m.GetStartPlay() != nil }).GetStartPlay().MatchId
	a.say(&pb.StartAnswer{Round: 2, MatchId: match, Ok: true}, batch(match, 1))
	a.next("the batch taken", func(m *pb.ServerMessage) bool { return m.GetInputAck().GetBatch() == 1 })
	a.cancel()
	a = dial(t, addr, aliceToken)
	a.say(resume(token, match, 0))
	if w := a.welcome(); w.AckedBatch != 1 || w.Seat != pb.Seat_SEAT_2P {
		t.Fatalf("%v", w)
	}
	a.say(batch(match, 2), finished(match, 2))
	a.phase(pb.Phase_RESULT)
	early := dial(t, addr, bobToken)
	streams.Stop()
	m.Close()
	a.closedWith("DRAINING")
	if err := early.finished(); err == nil {
		t.Fatal("a stream without a place outlived the server")
	}
}

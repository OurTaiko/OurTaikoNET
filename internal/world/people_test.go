package world

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	duopb "ourtaiko.dev/net/internal/duo/duopb"
	pb "ourtaiko.dev/net/internal/world/worldpb"
)

func TestEnteringTheHall(t *testing.T) {
	a := newArena(t, func(s *Settings) { s.Capacity = 2 })
	ann := a.connect("ann", &pb.Enter{})
	w := ann.news().welcome
	if w == nil || w.UserId != "ann" || w.Resumed || w.ResumeToken == "" || len(w.Players) != 1 || len(w.Cabinets) != 4 || w.Cabinets[3].Id != 4 {
		t.Fatal(w)
	}
	if l := w.Lobby; l.Id != "arcade-1" || l.SpawnZ != -4.8 || l.MaxX != 8.6 || l.MinZ != -5.6 || l.Capacity != 2 {
		t.Fatal(l)
	}
	if l := w.Limits; l.WalkSpeed != 2.5 || l.RunSpeed != 4.5 || l.MaxSpeed != 6.75 || l.ReconnectMs != 60000 || l.QueueGraceMs != 30000 || l.OfferMs != 20000 || l.SongsPerTurn != 2 || l.QueueLength != 10 || l.WatchDelayMs != 1000 || l.WatchCabinets != 3 || l.PositionIntervalMs != 100 {
		t.Fatal(l)
	}
	bob := a.connect("bob", &pb.Enter{LobbyId: "arcade-1"})
	if n := ann.news(); len(n.roster) != 1 || n.roster[0].Changed[0].UserId != "bob" {
		t.Fatal(n.roster)
	}
	if n := bob.news(); len(n.roster) != 0 || len(n.welcome.Players) != 2 {
		t.Fatal(n)
	}
	for want, enter := range map[string]*pb.Enter{"LOBBY_FULL": {}, "PROTOCOL_ERROR": {LobbyId: "nowhere"}} {
		if c := a.connect("cat", enter).conn.closed; c == nil || c.Code != want {
			t.Fatal(want, c)
		}
	}
	tooNew := &guest{a: a, conn: &fakeConn{}}
	tooNew.g = a.h.Guest(player("cat"), tooNew.conn)
	tooNew.say(&pb.ClientMessage{Kind: &pb.ClientMessage_Enter{Enter: &pb.Enter{Protocol: Protocol + 1, Rules: 1}}})
	if tooNew.conn.closed.GetCode() != "UPDATE_REQUIRED" {
		t.Fatal(tooNew.conn.closed)
	}
	// The same account from elsewhere, also into a hall that is full.
	again := a.connect("ann", &pb.Enter{})
	if ann.conn.closed.GetCode() != "REPLACED" || again.conn.closed != nil || again.news().welcome.Resumed {
		t.Fatal(ann.conn.closed, again.conn.closed)
	}
	// The old stream has nothing to say any more.
	ann.drop()
	if again.g.self.conn == nil {
		t.Fatal("the new stream was taken for the old one")
	}
	again.say(&pb.ClientMessage{Kind: &pb.ClientMessage_Leave{Leave: &pb.Leave{}}})
	if again.conn.closed.GetCode() != "LEFT" || len(a.h.people) != 1 {
		t.Fatal(again.conn.closed)
	}
}

func TestComingBack(t *testing.T) {
	a := newArena(t)
	us := a.enter("ann", "bob")
	ann, bob := us[0], us[1]
	ann.news()
	a.wait(time.Second)
	ann.move(2, -2)
	a.wait(time.Second)
	token := ann.g.self.token
	ann.drop()
	if n := bob.news(); len(n.roster) != 1 || !n.roster[0].Changed[0].Away || n.roster[0].Changed[0].X != 2 {
		t.Fatal(n.roster)
	}
	a.wait(59 * time.Second)
	ann = a.connect("ann", &pb.Enter{ResumeToken: token})
	w := ann.news().welcome
	i := slices.IndexFunc(w.Players, func(p *pb.Player) bool { return p.UserId == "ann" })
	if !w.Resumed || w.Players[i].X != 2 || w.Players[i].Z != -2 || w.Players[i].Away {
		t.Fatal(w)
	}
	ann.drop()
	bob.news()
	a.wait(time.Minute)
	if n := bob.news(); len(n.roster) != 1 || !slices.Equal(n.roster[0].Left, []string{"ann"}) {
		t.Fatal(n.roster)
	}
	if ann = a.connect("ann", &pb.Enter{ResumeToken: token}); ann.news().welcome.Resumed {
		t.Fatal("a token of a place that is gone")
	}
}

// Who plays without a line to the hall keeps their seat, and goes with it.
func TestPlayingWithoutTheHall(t *testing.T) {
	a := newArena(t)
	ann := a.enter("ann")[0]
	ann.sit(1, false)
	table := a.table(1)
	first := ann.news().ticket.Ticket
	token := ann.g.self.token
	// The ticket may have been lost with the line.
	ann.drop()
	ann = a.connect("ann", &pb.Enter{ResumeToken: token})
	if n := ann.news(); n.ticket == nil || n.ticket.Ticket == first {
		t.Fatal("no new ticket", n.ticket)
	}
	table.join("ann")
	table.start()
	ann.drop()
	ann = a.connect("ann", &pb.Enter{ResumeToken: token})
	if ann.news().ticket != nil {
		t.Fatal("a game that knows its seat goes back to it by itself")
	}
	// One that was started again does not know it.
	ann.drop()
	ann = a.connect("ann", &pb.Enter{})
	if n := ann.news(); n.welcome.Resumed || n.ticket == nil || a.cab(1).table != Table(table) {
		t.Fatal("the seat was not given again", n.ticket)
	}
	ann.drop()
	a.wait(5 * time.Minute)
	a.wantState(1, playing)
	table.finish("ann")
	a.wait(30 * time.Second)
	a.wantState(1, idle)
	if len(a.h.people) != 0 {
		t.Fatal("still in the hall")
	}
}

func TestMoving(t *testing.T) {
	a := newArena(t)
	us := a.enter("ann", "bob")
	ann, bob := us[0], us[1]
	at := func(x, z float64) {
		t.Helper()
		if p := ann.g.self.at; float32(p.X) != float32(x) || float32(p.Z) != float32(z) {
			t.Fatalf("ann is at %v, not %v %v", p, x, z)
		}
	}
	a.wait(time.Second)
	// However many moves come, the hall is told ten times a second, and the last one counts.
	for i := range 100 {
		ann.move(0, -4.8+float64(i+1)*0.01)
		a.wait(10 * time.Millisecond)
	}
	a.wait(100 * time.Millisecond)
	if n := bob.conn.frames; n < 9 || n > 12 {
		t.Fatal(n, "frames in a second")
	}
	if p := bob.conn.moved[len(bob.conn.moved)-1]; p.Player != ann.g.self.number || p.Gait != pb.Gait_RUNNING || p.Z != float32(-3.8) {
		t.Fatal(p)
	}
	if len(ann.conn.moved) != 0 {
		t.Fatal("told of herself")
	}
	ann.news()
	z := ann.g.self.at.Z
	// A line that hung for two seconds: a step as long as she can have run meanwhile.
	a.wait(2 * time.Second)
	ann.move(8, z)
	a.wait(100 * time.Millisecond)
	at(8, z)
	// Farther than anybody runs in the time.
	ann.move(-8, z)
	a.wait(100 * time.Millisecond)
	at(8, z)
	if n := ann.news(); n.placed == nil || n.placed.X != 8 {
		t.Fatal("not taken back", n.placed)
	}
	a.wait(10 * time.Second)
	ann.move(9, z)
	a.wait(100 * time.Millisecond)
	at(8, z)
	if a.h.metrics.takenBack != 2 {
		t.Fatal(a.h.metrics.takenBack)
	}
	// At a cabinet the server says where she stands.
	ann.sit(2, false)
	ann.move(0, 0)
	a.wait(time.Second)
	at(-1.3-0.483, 4.594)
}

// However slowly a player reads, whoever a position is of was told of before, by the number the
// position has, and a number is nobody else's afterwards.
func TestRosterComesBeforePositions(t *testing.T) {
	a := newArena(t)
	r := rand.New(rand.NewPCG(1, 2))
	conn := newHallConn(a.ClockMs)
	reader := a.h.Guest(player("reader"), conn)
	reader.Handle(&pb.ClientMessage{Kind: &pb.ClientMessage_Enter{Enter: &pb.Enter{Protocol: Protocol, Rules: 1}}})
	a.settle()
	known, moved := map[uint32]string{}, 0
	learn := func(players []*pb.Player) {
		for _, p := range players {
			if who, ok := known[p.Number]; p.Number == 0 || ok && who != p.UserId {
				t.Fatalf("%s has the number %d, which was %s's", p.UserId, p.Number, who)
			}
			known[p.Number] = p.UserId
		}
	}
	guests := make([]*guest, 5)
	for range 2000 {
		i := r.IntN(len(guests))
		id := string(rune('a' + i))
		switch g := guests[i]; {
		case g == nil:
			guests[i] = a.connect(id, &pb.Enter{})
		case r.IntN(10) == 0:
			g.say(&pb.ClientMessage{Kind: &pb.ClientMessage_Leave{Leave: &pb.Leave{}}})
			guests[i] = nil
		case r.IntN(10) == 0:
			number, token := g.g.self.number, g.g.self.token
			g.drop()
			guests[i] = a.connect(id, &pb.Enter{ResumeToken: token})
			if guests[i].g.self.number != number {
				t.Fatal("another number after a lost connection")
			}
		default:
			at := g.g.self.at
			g.move(at.X+r.Float64()*0.1-0.05, at.Z)
		}
		a.wait(time.Duration(r.IntN(60)) * time.Millisecond)
		// One message now and then, or all that waits.
		for n := []int{0, 0, 1, 100}[r.IntN(4)]; n > 0; n-- {
			m, ok := conn.take()
			if !ok {
				break
			}
			learn(m.GetWelcome().GetPlayers())
			learn(m.GetRoster().GetChanged())
			for _, p := range m.GetPositions().GetMoved() {
				if moved++; known[p.Player] == "" {
					t.Fatal("a position of nobody known: ", p)
				}
			}
		}
	}
	if moved < 100 || len(known) < 20 {
		t.Fatal(moved, len(known))
	}
}

func TestEmotes(t *testing.T) {
	a := newArena(t)
	us := a.enter("ann", "bob")
	for _, id := range []uint32{1, 6, 7, 0} {
		us[0].say(&pb.ClientMessage{Kind: &pb.ClientMessage_Emote{Emote: &pb.Emote{Id: id}}})
	}
	if n := us[1].news(); len(n.emotes) != 1 || n.emotes[0].Id != 1 || n.emotes[0].UserId != "ann" {
		t.Fatal("more than one a second", n.emotes)
	}
	a.wait(time.Second)
	us[0].say(&pb.ClientMessage{Kind: &pb.ClientMessage_Emote{Emote: &pb.Emote{Id: 7}}})
	us[0].say(&pb.ClientMessage{Kind: &pb.ClientMessage_Emote{Emote: &pb.Emote{Id: 6}}})
	if n := us[1].news(); len(n.emotes) != 1 || n.emotes[0].Id != 6 {
		t.Fatal(n.emotes)
	}
}

// The site is asked about a player one question at a time, and once more when their blocks changed
// meanwhile: an older answer never comes after a newer one.
func TestBlocksAreReadInOrder(t *testing.T) {
	a := newArena(t)
	var asked []func()
	a.h.deps.Go = func(f func()) { asked = append(asked, f) }
	ann := a.enter("ann")[0]
	for range 5 {
		ann.say(&pb.ClientMessage{Kind: &pb.ClientMessage_BlocksChanged{BlocksChanged: &pb.BlocksChanged{}}})
	}
	if len(asked) != 1 {
		t.Fatal(len(asked), "questions at once")
	}
	asked[0]()
	a.settle()
	if len(asked) != 2 {
		t.Fatal(len(asked)-1, "questions after the change")
	}
	a.apart["ann"] = []string{"bob"}
	asked[1]()
	a.settle()
	if !ann.g.self.apart["bob"] || len(asked) != 2 {
		t.Fatal(ann.g.self.apart, len(asked))
	}
	// One that fails does not stop the next.
	fails := a.h.deps.Apart
	a.h.deps.Apart = func(context.Context, string) ([]string, error) { return nil, errors.New("no site") }
	change := &pb.ClientMessage{Kind: &pb.ClientMessage_BlocksChanged{BlocksChanged: &pb.BlocksChanged{}}}
	ann.say(change)
	asked[2]()
	a.settle()
	a.h.deps.Apart = fails
	a.apart["ann"] = nil
	ann.say(change)
	asked[3]()
	a.settle()
	if ann.g.self.apart["bob"] {
		t.Fatal("not read again")
	}
}

// Nobody comes in where somebody stands.
func TestComingInBesideOthers(t *testing.T) {
	a := newArena(t)
	crowded := func() (n int) {
		for i, p := range a.h.people {
			if p.at.X < a.h.plan.MinX || p.at.X > a.h.plan.MaxX || p.at.Z < a.h.plan.MinZ || p.at.Z > a.h.plan.MaxZ {
				t.Fatal(p.at)
			}
			for _, q := range a.h.people[:i] {
				if math.Hypot(p.at.X-q.at.X, p.at.Z-q.at.Z) < 0.8 {
					n++
				}
			}
		}
		return n
	}
	first := a.connect("ann", &pb.Enter{})
	if p := first.news().welcome.Players[0]; p.X != 0 || p.Z != -4.8 {
		t.Fatal(p)
	}
	second := a.connect("bob", &pb.Enter{})
	if p := second.news().welcome.Players[1]; p.UserId != "bob" || p.X != 0.9 || p.Z != -4.8 || p.Yaw != 0 {
		t.Fatal(p)
	}
	// Who goes on leaves the place to the next.
	a.wait(time.Second)
	first.move(0, -2)
	a.wait(100 * time.Millisecond)
	if p := a.enter("cat")[0].g.self.at; p != a.h.plan.Spawn {
		t.Fatal(p)
	}
	for i := len(a.h.people); i < a.h.set().Capacity; i++ {
		a.enter(fmt.Sprint("p", i))
	}
	if n := crowded(); n != 0 {
		t.Fatal(n, "stand too near one another in a full hall")
	}
	// Where no place is free it is still one of them.
	full := newArena(t, func(s *Settings) { s.Capacity = 40 })
	for i := range 40 {
		full.enter(fmt.Sprint("p", i))
	}
	a = full
	if n := crowded(); n != 5 {
		t.Fatal(n, "share a place, not the five there is none for")
	}
}

func TestRemovedIsKeptOut(t *testing.T) {
	a := newArena(t)
	go a.h.Run()
	in := func(id string) *fakeConn {
		conn := &fakeConn{}
		a.h.Guest(player(id), conn).Handle(&pb.ClientMessage{Kind: &pb.ClientMessage_Enter{Enter: &pb.Enter{Protocol: Protocol, Rules: 1}}})
		// Has waits for the loop, which has let them in or not by then.
		a.h.Has(id)
		return conn
	}
	ann := in("ann")
	a.h.Remove("ann", 10*time.Minute)
	a.h.Remove("bob", 10*time.Minute)
	if a.h.Has("ann") || ann.closed.GetCode() != "REMOVED" {
		t.Fatal(ann.closed)
	}
	for _, id := range []string{"ann", "bob"} {
		if c := in(id); c.closed.GetCode() != "REMOVED" {
			t.Fatal(id, c.closed)
		}
	}
	a.h.call(func() { a.now = a.now.Add(10 * time.Minute) })
	if c := in("ann"); c.closed != nil {
		t.Fatal(c.closed)
	}
	a.h.Close()
	if a.h.Has("ann") {
		t.Fatal("the hall is closed")
	}
}

func TestDraining(t *testing.T) {
	a := newArena(t)
	us := a.enter("ann", "bob", "cat")
	ann, bob, cat := us[0], us[1], us[2]
	ann.sit(1, false)
	table := a.table(1)
	table.join("ann")
	table.start()
	bob.queue(1)
	a.drain(true)
	cat.told("DRAINING")
	cat.sit(2, false)
	cat.queue(1)
	cat.told("DRAINING", "DRAINING")
	if c := a.connect("dan", &pb.Enter{}).conn.closed; c.GetCode() != "DRAINING" {
		t.Fatal(c)
	}
	token := cat.g.self.token
	cat.drop()
	if cat = a.connect("cat", &pb.Enter{ResumeToken: token}); cat.conn.closed != nil {
		t.Fatal("who is in may come back", cat.conn.closed)
	}
	table.finish("ann")
	ann.stand()
	a.wantState(1, handover)
	if bob.news().offer != nil {
		t.Fatal("asked while draining")
	}
	a.drain(false)
	bob.answer(bob.news().offer, true)
	a.wantState(1, seated)
}

func TestCabinetIsToldTenTimesASecondAtMost(t *testing.T) {
	a := newArena(t)
	us := a.enter("ann", "bob")
	us[0].sit(1, false)
	table := a.table(1)
	table.join("ann")
	table.phase(duopb.Phase_SETUP)
	a.wait(time.Second)
	count := func() (n int, last *pb.Cabinet) {
		for _, m := range us[1].conn.messages {
			if c := m.GetCabinet(); c != nil {
				if last != nil && c.Id == last.Id && c.Rev <= last.Rev {
					t.Fatal("rev does not grow")
				}
				n, last = n+1, c
			}
		}
		return n, last
	}
	before, _ := count()
	for i := range 100 {
		table.member("ann").Prepared = i%2 == 0
		table.snapshot()
		a.wait(10 * time.Millisecond)
	}
	a.wait(time.Second)
	after, last := count()
	if after == before || after-before > 12 || len(last.Room.Song.ChartJson) != 0 {
		t.Fatal(after-before, last)
	}
	// Who comes to watch and goes again is counted once a second.
	w, _ := us[1].watch(&pb.Subscribe{CabinetId: 1})
	for range 10 {
		a.wait(100 * time.Millisecond)
		w.Handle(&pb.WatchRequest{Kind: &pb.WatchRequest_Unsubscribe{Unsubscribe: &pb.Unsubscribe{CabinetId: 1}}})
		w.Handle(&pb.WatchRequest{Kind: &pb.WatchRequest_Subscribe{Subscribe: &pb.Subscribe{CabinetId: 1}}})
	}
	a.wait(time.Second)
	if recounted, last := count(); recounted-after > 3 || last.Watchers != 1 {
		t.Fatal(recounted-after, last)
	}
}

/* ---------- what waits to be written ---------- */

func TestOutbox(t *testing.T) {
	c := newHallConn(func() float64 { return 42 })
	take := func() *pb.ServerMessage {
		m, _ := c.take()
		return m
	}
	pos := func(player uint32, x float32) *pb.Position { return &pb.Position{Player: player, X: x} }
	c.Moved([]*pb.Position{pos(1, 1), pos(2, 1), pos(3, 1)}, 1)
	c.Moved([]*pb.Position{pos(1, 2), pos(3, 2)}, 2)
	c.Send(&pb.ServerMessage{Kind: &pb.ServerMessage_Roster{Roster: &pb.Roster{Changed: []*pb.Player{{UserId: "c", Number: 3}}}}})
	c.Send(notice("ONE", ""))
	c.answer(7)
	if m := take().GetClock(); m.GetId() != 7 || m.ServerMs != 42 {
		t.Fatal("the clock comes first", m)
	}
	if take().GetRoster() == nil || take().GetNotice() == nil {
		t.Fatal("the queue comes next")
	}
	got := map[uint32]float32{}
	for _, p := range take().GetPositions().Moved {
		got[p.Player] = p.X
	}
	if fmt.Sprint(got) != "map[1:2 2:1]" {
		t.Fatal(got)
	}
	if m, ok := c.take(); ok {
		t.Fatal(m)
	}

	big := &pb.ServerMessage{Kind: &pb.ServerMessage_Notice{Notice: &pb.Notice{Message: string(make([]byte, 1<<20))}}}
	for range 4 {
		c.Send(big)
	}
	select {
	case <-c.done:
	default:
		t.Fatalf("four messages of %d bytes wait", proto.Size(big))
	}
	if c.why() != errSlow {
		t.Fatal(c.why())
	}
}

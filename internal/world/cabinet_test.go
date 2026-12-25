package world

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"ourtaiko.dev/net/internal/duo"
	duopb "ourtaiko.dev/net/internal/duo/duopb"
	pb "ourtaiko.dev/net/internal/world/worldpb"
)

const (
	idle     = pb.CabinetState_IDLE
	seated   = pb.CabinetState_SEATED
	waiting  = pb.CabinetState_WAITING_2P
	choosing = pb.CabinetState_CHOOSING
	playing  = pb.CabinetState_PLAYING
	result   = pb.CabinetState_RESULT
	handover = pb.CabinetState_HANDOVER
)

/* ---------- the states, exit by exit ---------- */

func TestSeatedEndsWithTheStreamOrTheTime(t *testing.T) {
	a := newArena(t)
	u := a.enter("ann")[0]
	u.sit(1, false)
	a.wantState(1, seated)
	n := u.news()
	if n.ticket == nil || n.ticket.Seat != duopb.Seat_SEAT_1P || n.ticket.CabinetId != 1 {
		t.Fatal("no ticket", n)
	}
	if n.placed == nil || n.placed.X != float32(-3.9-0.483) || n.placed.Z != 4.594 || n.placed.Yaw != 10 {
		t.Fatal("1P stands at", n.placed)
	}
	a.wait(10 * time.Second)
	a.wantState(1, idle)
	n = u.news()
	if !slices.Equal(n.notices, []string{"SEAT_LOST SEAT_TIMEOUT"}) || n.placed == nil || n.placed.X != float32(-3.9-0.483) || n.placed.Z != 3.4 {
		t.Fatal(n.notices, n.placed)
	}

	u.sit(1, false)
	a.table(1).join("ann")
	a.wantState(1, choosing)
	u.stand()
	u.sit(1, true)
	a.table(1).join("ann")
	a.wantState(1, waiting)
}

func TestWaitingFor2PEnds(t *testing.T) {
	wait := func(t *testing.T) (*arena, *guest, *guest) {
		a := newArena(t)
		us := a.enter("ann", "bob")
		us[0].sit(1, true)
		a.table(1).join("ann")
		a.wantState(1, waiting)
		return a, us[0], us[1]
	}
	t.Run("alone after ten minutes", func(t *testing.T) {
		a, _, _ := wait(t)
		a.wait(10*time.Minute - time.Second)
		a.wantState(1, waiting)
		a.wait(time.Second)
		a.wantState(1, choosing)
	})
	t.Run("a second player", func(t *testing.T) {
		a, _, bob := wait(t)
		bob.takeSeat(1)
		a.wantState(1, waiting)
		if n := bob.news(); n.ticket == nil || n.ticket.Seat != duopb.Seat_SEAT_2P || n.placed.Yaw != -10 {
			t.Fatal(n.ticket, n.placed)
		}
		a.table(1).join("bob")
		a.wantState(1, choosing)
	})
	t.Run("a second player who never comes", func(t *testing.T) {
		a, _, bob := wait(t)
		a.wait(10*time.Minute - 5*time.Second)
		bob.takeSeat(1)
		bob.news()
		// The time is over while they are on their way; it is their stream's time that counts.
		a.wait(9 * time.Second)
		a.wantState(1, waiting)
		a.wait(time.Second)
		bob.told("SEAT_LOST SEAT_TIMEOUT")
		a.wantState(1, choosing)
	})
	t.Run("1P leaves", func(t *testing.T) {
		a, ann, _ := wait(t)
		ann.stand()
		a.wantState(1, idle)
		if a.tables[0].closed == "" {
			t.Fatal("the table is still open")
		}
	})
}

func TestChoosingEnds(t *testing.T) {
	two := func(t *testing.T) (*arena, []*guest, *fakeTable) {
		a := newArena(t)
		us := a.enter("ann", "bob")
		us[0].sit(1, true)
		a.table(1).join("ann")
		us[1].takeSeat(1)
		a.table(1).join("bob")
		us[0].news()
		us[1].news()
		return a, us, a.table(1)
	}
	t.Run("no song picked", func(t *testing.T) {
		a, us, _ := two(t)
		a.wait(90 * time.Second)
		us[0].told("SEAT_LOST IDLE")
		us[1].told()
		a.wantState(1, choosing)
		// The one who stays has the whole time.
		a.wait(89 * time.Second)
		a.wantState(1, choosing)
		a.wait(time.Second)
		us[1].told("SEAT_LOST IDLE")
		a.wantState(1, idle)
	})
	t.Run("not ready", func(t *testing.T) {
		a, us, table := two(t)
		table.phase(duopb.Phase_SETUP)
		table.member("ann").Ready = true
		table.snapshot()
		a.wait(60 * time.Second)
		us[0].told()
		us[1].told("SEAT_LOST IDLE")
		a.wantState(1, choosing)
	})
	t.Run("taking songs back for ever", func(t *testing.T) {
		a, us, table := two(t)
		for range 10 {
			a.wait(29 * time.Second)
			table.phase(duopb.Phase_SETUP)
			a.wait(time.Second)
			if a.cab(1).table != nil {
				table.phase(duopb.Phase_SELECT)
			}
		}
		a.wait(time.Second)
		us[0].told("SEAT_LOST IDLE")
	})
	t.Run("a song begins", func(t *testing.T) {
		a, _, table := two(t)
		table.start()
		a.wantState(1, playing)
		a.wait(10 * time.Minute)
		a.wantState(1, playing)
	})
}

func TestPlayingAndResultEnd(t *testing.T) {
	play := func(t *testing.T) (*arena, *guest, *fakeTable) {
		a := newArena(t)
		u := a.enter("ann")[0]
		u.sit(1, false)
		table := a.table(1)
		table.join("ann")
		table.start()
		a.wantState(1, playing)
		u.news()
		return a, u, table
	}
	t.Run("given up", func(t *testing.T) {
		a, u, _ := play(t)
		u.stand()
		a.wantState(1, idle)
	})
	t.Run("dropped for too long", func(t *testing.T) {
		a, u, table := play(t)
		table.Remove("ann", "", "")
		a.wantState(1, idle)
		u.told("SEAT_LOST DROPPED")
	})
	t.Run("another song", func(t *testing.T) {
		a, _, table := play(t)
		table.finish("ann")
		a.wantState(1, result)
		if m := a.cab(1).message(); m.SongsThisTurn != 1 || m.SongsPerTurn != 0 || len(m.Stats) != 1 || m.Stats[0].Stats.Score != 7 {
			t.Fatal(m)
		}
		table.again("ann")
		a.wantState(1, choosing)
	})
	t.Run("nothing asked for", func(t *testing.T) {
		a, u, table := play(t)
		table.finish("ann")
		a.wait(30 * time.Second)
		a.wantState(1, idle)
		u.told("SEAT_LOST IDLE")
	})
	t.Run("the table closes", func(t *testing.T) {
		a, u, table := play(t)
		table.Close("IDLE", "")
		a.wantState(1, idle)
		u.told("SEAT_LOST IDLE")
	})
}

func TestResultOfTwo(t *testing.T) {
	a := newArena(t)
	us := a.enter("ann", "bob")
	us[0].sit(1, true)
	table := a.table(1)
	table.join("ann")
	us[1].takeSeat(1)
	table.join("bob")
	table.start()
	table.finish("ann", "bob")
	us[0].news()
	us[1].news()
	table.again("ann")
	a.wantState(1, result)
	a.wait(30 * time.Second)
	us[0].told()
	us[1].told("SEAT_LOST IDLE")
	// Ann goes on alone, in a time of her own.
	a.wantState(1, result)
	table.again("ann")
	a.wantState(1, choosing)
	if a.cab(1).songs != 1 {
		t.Fatal("the turn was counted anew")
	}
}

func TestHandoverEnds(t *testing.T) {
	a := newArena(t)
	us := a.enter("ann", "bob", "cat", "dan")
	us[0].sit(1, false)
	a.table(1).join("ann")
	for _, u := range us[1:] {
		u.queue(1)
	}
	us[0].stand()
	a.wantState(1, handover)
	first := us[1].news().offer
	if first == nil || first.What != pb.Offer_TURN || first.AnswerMs != 20000 || us[2].news().offer != nil {
		t.Fatal("the head and nobody else is asked", first)
	}
	a.wait(20 * time.Second)
	if n := us[1].news(); !slices.Contains(n.ended, first.Id) || us[1].g.self.entry != nil || !slices.Equal(n.notices, []string{"TURN_MISSED"}) {
		t.Fatal("who does not answer is out", n)
	}
	us[2].answer(us[2].news().offer, false)
	us[2].told()
	us[3].answer(us[3].news().offer, true)
	a.wantState(1, seated)
	if us[3].news().ticket == nil {
		t.Fatal("no ticket")
	}
	us[3].stand()
	a.wantState(1, idle)
	if m := &a.h.metrics; m.offered != 3 || m.unanswered != 1 || m.queueWait.count != 1 {
		t.Fatal(m.offered, m.unanswered, m.queueWait.count)
	}
}

func TestWhoMaySit(t *testing.T) {
	a := newArena(t)
	us := a.enter("ann", "bob", "cat")
	old := a.connect("old", &pb.Enter{Rules: 2})
	ann, bob, cat := us[0], us[1], us[2]
	ann.sit(9, false)
	ann.told("NO_SUCH_CABINET")
	ann.sit(1, true)
	ann.sit(2, false)
	ann.queue(2)
	ann.told("ALREADY_SEATED", "ALREADY_SEATED")
	bob.sit(1, false)
	bob.takeSeat(1)
	bob.told("CABINET_BUSY", "NOT_OPEN")
	a.table(1).join("ann")
	old.news()
	old.takeSeat(1)
	old.told("RULES_MISMATCH")
	cat.queue(1)
	bob.takeSeat(1)
	bob.told("QUEUE_FIRST")
	ann.stand()
	bob.sit(1, false)
	bob.told("QUEUE_FIRST")
}

// What the hall is told of a song: its chart's description only while it is loaded.
func TestChartIsToldWhileLoading(t *testing.T) {
	a, table, eve := duet(t)
	_, conn := eve.watch(&pb.Subscribe{CabinetId: 1})
	for _, phase := range []duopb.Phase{duopb.Phase_SETUP, duopb.Phase_LOADING, duopb.Phase_STARTING, duopb.Phase_PLAYING, duopb.Phase_RESULT} {
		switch phase {
		case duopb.Phase_PLAYING:
			table.start()
		case duopb.Phase_RESULT:
			table.finish("ann", "bob")
		default:
			table.phase(phase)
		}
		room := a.cab(1).message().Room
		if room.Phase != phase || room.Song.ChartId != "x" {
			t.Fatal(phase, room)
		}
		if got, want := len(room.Song.ChartJson) > 0, phase == duopb.Phase_LOADING || phase == duopb.Phase_STARTING; got != want {
			t.Fatal(phase, "has the chart's description:", got)
		}
	}
	if len(conn.events[0].GetBegin().GetRoom().GetSong().GetChartJson()) == 0 {
		t.Fatal("who watches is not told of it")
	}
}

// Everybody in the hall, and who watches, can draw the stage the players do.
func TestStageSeedIsToldToTheHallAndToWatchers(t *testing.T) {
	a, table, eve := duet(t)
	_, conn := eve.watch(&pb.Subscribe{CabinetId: 1})
	told := func(phase duopb.Phase, want bool) uint32 {
		t.Helper()
		room := a.cab(1).message().Room
		if room.Phase != phase || room.StageSeed != table.room.StageSeed || room.StageSeed != 0 != want {
			t.Fatal(phase, room, table.room.StageSeed)
		}
		return room.StageSeed
	}
	table.phase(duopb.Phase_SETUP)
	told(duopb.Phase_SETUP, false)
	table.phase(duopb.Phase_LOADING)
	told(duopb.Phase_LOADING, true)
	table.start()
	seed := told(duopb.Phase_PLAYING, true)
	if got := conn.events[0].GetBegin().GetRoom().GetStageSeed(); got != seed {
		t.Fatalf("who watches is told %d, the hall %d", got, seed)
	}
	table.finish("ann", "bob")
	if got := told(duopb.Phase_RESULT, true); got != seed {
		t.Fatalf("the seed went from %d to %d", seed, got)
	}
	table.again("ann", "bob")
	told(duopb.Phase_SELECT, false)
}

// What only the players' own games need of one another, however long, is not told to the hall.
func TestFlippedNotesAreNotToldToTheHall(t *testing.T) {
	a, table, eve := duet(t)
	_, conn := eve.watch(&pb.Subscribe{CabinetId: 1})
	table.phase(duopb.Phase_LOADING)
	for _, tell := range []func(){table.snapshot, table.start, func() { table.finish("ann", "bob") }} {
		for _, m := range table.room.Members {
			m.Flipped = make([]int32, 1000)
		}
		tell()
		a.settle()
		for _, m := range a.cab(1).message().Room.Members {
			if len(m.Flipped) != 0 || m.UserId == "" || !m.Connected {
				t.Fatal(table.room.Phase, m)
			}
		}
	}
	if members := conn.events[0].GetBegin().GetRoom().GetMembers(); len(members) != 2 {
		t.Fatal(conn.events[0])
	}
}

// 1P leaves while the head of the queue is asked to sit down with them: the cabinet is the head's.
func TestHostLeavesWhileSomebodyIsAsked(t *testing.T) {
	a := newArena(t)
	us := a.enter("ann", "bob")
	ann, bob := us[0], us[1]
	ann.sit(1, true)
	a.table(1).join("ann")
	bob.queue(1)
	asked := bob.news().offer
	ann.stand()
	n := bob.news()
	if !slices.Contains(n.ended, asked.Id) || n.offer == nil || n.offer.What != pb.Offer_TURN || n.offer.AnswerMs != 20000 {
		t.Fatal(n.ended, n.offer)
	}
	bob.answer(asked, true)
	a.wantState(1, handover)
	bob.answer(n.offer, true)
	a.wantState(1, seated)
}

// Two are given both seats and the first to come leaves before the other is there: the other keeps
// theirs. With the real tables, whose ticket it is.
func TestFirstOfTwoLeavesBeforeTheOtherCame(t *testing.T) {
	seats := map[string]func(a *arena, ann, bob *guest){
		"queued as two": func(a *arena, ann, bob *guest) {
			ann.queue(1, bob.id)
			bob.say(&pb.ClientMessage{Kind: &pb.ClientMessage_PartyAnswer{PartyAnswer: &pb.PartyAnswer{InviteId: bob.news().invite.Id, Accept: true}}})
			ann.answer(ann.news().offer, true)
			bob.answer(bob.news().offer, true)
			a.sitDown(ann)
		},
		"took the second seat": func(a *arena, ann, bob *guest) {
			ann.sit(1, true)
			a.sitDown(ann)
			a.wantState(1, waiting)
			bob.takeSeat(1)
		},
	}
	for name, seat := range seats {
		t.Run(name, func(t *testing.T) {
			a := newArena(t)
			a.realTables()
			us := a.enter("ann", "bob", "cat")
			ann, bob, cat := us[0], us[1], us[2]
			seat(a, ann, bob)
			a.wait(3 * time.Second)
			ann.stand()
			a.wantState(1, seated)
			cat.takeSeat(1)
			cat.told("NOT_OPEN")
			if left := a.cab(1).deadline.Sub(a.now); left != 7*time.Second {
				t.Fatal("the time to come is", left)
			}
			a.sitDown(bob)
			a.wantState(1, choosing)
			if s := a.cab(1).seats; s[0] != nil || s[1] == nil || s[1].p.UserID != "bob" {
				t.Fatal(s)
			}

			// Who then does not come gives the cabinet back.
			bob.stand()
			a.wantState(1, idle)
			seat(a, ann, cat)
			ann.stand()
			a.wait(10 * time.Second)
			a.wantState(1, idle)
			cat.told("SEAT_LOST SEAT_TIMEOUT")
		})
	}
}

// A game that has not heard `welcome` comes with its ticket again twice a second. It has the seat from
// the first time on; one whose ticket never arrived has ten seconds, as ever.
func TestComingAgainWithOneTicket(t *testing.T) {
	a := newArena(t)
	a.realTables()
	us := a.enter("ann", "bob")
	ann, bob := us[0], us[1]
	ann.sit(1, true)
	ticket := ann.news().ticket.Ticket
	a.wait(9 * time.Second)
	var last *seatConn
	var place *duo.Place
	for i := range 40 {
		conn := &seatConn{}
		next, err := a.join("ann", ticket, conn)
		if err != nil {
			t.Fatal(i, err)
		}
		if last != nil {
			// Half of the streams before are known to have broken, the others are still there.
			if i%2 == 0 && last.closed != "REPLACED" {
				t.Fatal("the stream before ended with", last.closed)
			}
			place.Disconnected()
		}
		if last, place = conn, next; i%2 == 0 {
			place.Disconnected()
		}
		a.wait(500 * time.Millisecond)
		a.wantState(1, waiting)
	}
	if last.token == "" || last.closed != "" || a.cab(1).seats[0].p.UserID != "ann" {
		t.Fatal(last, a.cab(1).seats)
	}
	ann.told()

	// Nobody else is let in by it, nor she herself once she got up.
	if _, err := a.join("bob", ticket, &seatConn{}); err == nil {
		t.Fatal("bob sits down with the ticket of ann")
	}
	ann.stand()
	if _, err := a.join("ann", ticket, &seatConn{}); err == nil {
		t.Fatal("a seat that was left is had again")
	}
	bob.sit(1, false)
	late := bob.news().ticket.Ticket
	a.wait(10 * time.Second)
	a.wantState(1, idle)
	if _, err := a.join("bob", late, &seatConn{}); err == nil {
		t.Fatal("bob came too late")
	}
}

// Whoever is left alone has the whole time to pick a song, not what the other left of it.
func TestWhoIsLeftHasTheWholeTime(t *testing.T) {
	a, table, _ := duet(t)
	bob := a.h.byID["bob"]
	for range 14 {
		table.phase(duopb.Phase_SETUP)
		a.wait(10 * time.Second)
		table.phase(duopb.Phase_SELECT)
		a.wait(10 * time.Second)
	}
	a.wait(19 * time.Second)
	if a.cab(1).seats[0] == nil {
		t.Fatal("too early")
	}
	a.wait(time.Second)
	if a.cab(1).seats[0] != nil || bob.cab == nil {
		t.Fatal(a.cab(1).seats)
	}
	a.wait(89 * time.Second)
	a.wantState(1, choosing)
	a.wait(time.Second)
	a.wantState(1, idle)
}

// Everybody wants another song, and the server drains: no song begins, and the time begins anew.
func TestResultWhileDraining(t *testing.T) {
	a := newArena(t)
	us := a.enter("ann", "bob")
	us[0].sit(1, false)
	table := a.table(1)
	table.join("ann")
	table.start()
	table.finish("ann")
	a.drain(true)
	table.member("ann").Again = true
	table.snapshot()
	a.wait(31 * time.Second)
	a.wantState(1, result)
	table.member("ann").Again = false
	table.snapshot()
	a.drain(false)
	a.wait(30 * time.Second)
	a.wantState(1, idle)
}

/* ---------- the eight rules of the queue ---------- */

// 1. First come, first served; an entry is one player, or two together.
func TestQueueIsInOrder(t *testing.T) {
	a := newArena(t, func(s *Settings) { s.QueueLength = 3 })
	us := a.enter("ann", "bob", "cat", "dan", "eve", "fay")
	us[0].sit(1, false)
	us[1].queue(1)
	us[2].queue(1, "dan")
	if invite := us[3].news().invite; invite == nil || invite.FromUserId != "cat" || len(a.cab(1).queue) != 1 {
		t.Fatal("nothing is queued until the other agrees", invite)
	} else {
		us[3].say(&pb.ClientMessage{Kind: &pb.ClientMessage_PartyAnswer{PartyAnswer: &pb.PartyAnswer{InviteId: invite.Id, Accept: true}}})
	}
	us[4].queue(1)
	us[5].queue(1)
	us[5].told("QUEUE_FULL")
	var got [][]string
	for _, e := range a.cab(1).message().Queue {
		got = append(got, e.UserIds)
	}
	if len(got) != 3 || got[0][0] != "bob" || !slices.Equal(got[1], []string{"cat", "dan"}) || got[2][0] != "eve" {
		t.Fatal(got)
	}
}

// 2. One queue at a time, and none for who sits.
func TestOneQueueAtATime(t *testing.T) {
	a := newArena(t)
	us := a.enter("ann", "bob", "cat")
	us[0].sit(1, false)
	us[1].sit(2, false)
	us[2].queue(1)
	us[2].queue(2)
	if len(a.cab(1).queue) != 0 || len(a.cab(2).queue) != 1 {
		t.Fatal("in two queues")
	}
	since := a.cab(2).queue[0]
	us[2].queue(2)
	if a.cab(2).queue[0] != since {
		t.Fatal("asking twice lost the place")
	}
	us[2].sit(3, false)
	if len(a.cab(2).queue) != 0 {
		t.Fatal("queues while sitting")
	}
}

// 3. A turn has two songs while others wait, and as many as they like while nobody does.
func TestTurnIsOver(t *testing.T) {
	a := newArena(t)
	us := a.enter("ann", "bob")
	us[0].sit(1, false)
	table := a.table(1)
	table.join("ann")
	for range 5 {
		table.start()
		table.finish("ann")
		table.again("ann")
	}
	a.wantState(1, choosing)
	us[0].told()
	table.start()
	us[1].queue(1)
	a.wantState(1, playing)
	table.finish("ann")
	us[0].told("TURN_OVER")
	a.wantState(1, result)
	table.again("ann")
	a.wantState(1, handover)
	if table.closed != "TURN_OVER" {
		t.Fatal(table.closed)
	}
	us[1].answer(us[1].news().offer, true)
	// Somebody waits again: the first song leaves one more.
	us[0].queue(1)
	table = a.table(1)
	table.join("bob")
	table.start()
	table.finish("bob")
	us[1].told()
	table.again("bob")
	a.wantState(1, choosing)
	table.start()
	table.finish("bob")
	a.wait(30 * time.Second)
	a.wantState(1, handover)
}

// 4. Who waits for a second player and has a queue: its head is asked first.
func TestHeadIsAskedToJoin(t *testing.T) {
	a := newArena(t)
	us := a.enter("ann", "bob", "cat")
	ann, bob, cat := us[0], us[1], us[2]
	ann.sit(1, true)
	table := a.table(1)
	table.join("ann")
	a.wait(time.Minute)
	bob.queue(1)
	cat.queue(1)
	offer := bob.news().offer
	if offer == nil || offer.What != pb.Offer_SECOND_SEAT || offer.WithUserId != "ann" {
		t.Fatal(offer)
	}
	a.wait(20 * time.Second)
	bob.told()
	if len(a.cab(1).queue) != 2 || a.cab(1).queue[0].people[0].UserID != "bob" || cat.news().offer != nil {
		t.Fatal("who does not want to is still the head, and nobody else is asked")
	}
	// Ann begins alone a minute after somebody queued.
	a.wait(39 * time.Second)
	a.wantState(1, waiting)
	a.wait(time.Second)
	a.wantState(1, choosing)
	ann.stand()
	bob.answer(bob.news().offer, false)
	// Cat has the cabinet now and waits; nobody queues, so whoever comes may sit down.
	cat.say(&pb.ClientMessage{Kind: &pb.ClientMessage_OfferAnswer{OfferAnswer: &pb.OfferAnswer{OfferId: cat.news().offer.Id, Accept: true, Open: true}}})
	a.table(1).join("cat")
	a.wantState(1, waiting)
	bob.queue(1)
	bob.answer(bob.news().offer, true)
	a.table(1).join("bob")
	a.wantState(1, choosing)
	if len(a.cab(1).queue) != 0 {
		t.Fatal("still in the queue")
	}
}

// 5. One of two leaves: the other goes on alone, in the same turn.
func TestOneOfTwoLeaves(t *testing.T) {
	a := newArena(t)
	us := a.enter("ann", "bob")
	us[0].sit(1, true)
	table := a.table(1)
	table.join("ann")
	us[1].takeSeat(1)
	table.join("bob")
	table.start()
	table.finish("ann", "bob")
	table.again("ann", "bob")
	table.start()
	us[0].stand()
	a.wantState(1, playing)
	table.finish("bob")
	a.wantState(1, result)
	table.again("bob")
	a.wantState(1, choosing)
	if a.cab(1).songs != 2 || a.cab(1).seats[1].p.UserID != "bob" {
		t.Fatal(a.cab(1).songs)
	}
}

// 6. Two who queue together both say yes; with one yes, that one plays alone.
func TestTurnOfTwo(t *testing.T) {
	for _, both := range []bool{true, false} {
		a := newArena(t)
		us := a.enter("ann", "bob")
		us[0].queue(1, "bob")
		us[1].say(&pb.ClientMessage{Kind: &pb.ClientMessage_PartyAnswer{PartyAnswer: &pb.PartyAnswer{InviteId: us[1].news().invite.Id, Accept: true}}})
		a.wantState(1, handover)
		toAnn, toBob := us[0].news().offer, us[1].news().offer
		if toAnn.WithUserId != "bob" || toBob.WithUserId != "ann" {
			t.Fatal(toAnn, toBob)
		}
		us[1].answer(toBob, true)
		a.wantState(1, handover)
		if both {
			us[0].answer(toAnn, true)
			a.wantState(1, seated)
			a.table(1).join("bob")
			a.wantState(1, seated)
			a.table(1).join("ann")
			a.wantState(1, choosing)
			if a.cab(1).seats[0].p.UserID != "ann" {
				t.Fatal("1P is who asked")
			}
			continue
		}
		a.wait(20 * time.Second)
		a.wantState(1, seated)
		a.table(1).join("bob")
		a.wantState(1, choosing)
		if us[0].g.self.entry != nil {
			t.Fatal("who did not answer still queues")
		}
		us[0].told("TURN_MISSED")
		us[1].told()
	}
}

// 7. A lost connection keeps the place in a queue for 30 s. (The seat's 15 s are the table's.)
func TestQueueKeepsThePlace(t *testing.T) {
	a := newArena(t)
	us := a.enter("ann", "bob")
	us[0].sit(1, false)
	a.table(1).join("ann")
	a.table(1).start()
	us[1].queue(1)
	token := us[1].g.self.token
	us[1].drop()
	if !a.cab(1).message().Queue[0].Away {
		t.Fatal("not away")
	}
	a.wait(29 * time.Second)
	bob := a.connect("bob", &pb.Enter{ResumeToken: token})
	a.wait(time.Minute)
	if len(a.cab(1).queue) != 1 {
		t.Fatal("the place is lost")
	}
	// An offer made meanwhile is said again.
	bob.drop()
	us[0].stand()
	a.wait(5 * time.Second)
	bob = a.connect("bob", &pb.Enter{ResumeToken: token})
	if n := bob.news(); !n.welcome.Resumed || n.offer == nil || n.offer.AnswerMs != 15000 {
		t.Fatal(n.offer)
	}
	bob.drop()
	a.wait(20 * time.Second)
	a.wantState(1, idle)
}

// 8. Who is blocked cannot be the second player, and is not asked to be.
func TestBlockedAreKeptApart(t *testing.T) {
	a := newArena(t)
	a.apart["ann"] = []string{"bob"}
	us := a.enter("ann", "bob")
	ann, bob := us[0], us[1]
	ann.sit(1, true)
	a.table(1).join("ann")
	bob.takeSeat(1)
	bob.told("BLOCKED")
	bob.queue(1)
	if bob.news().offer != nil {
		t.Fatal("asked")
	}
	bob.queue(1, "ann")
	bob.told("PARTY_UNAVAILABLE")
	// The site says otherwise by now.
	a.apart["ann"] = nil
	ann.say(&pb.ClientMessage{Kind: &pb.ClientMessage_BlocksChanged{BlocksChanged: &pb.BlocksChanged{}}})
	bob.takeSeat(1)
	bob.told()
	if a.cab(1).seats[1] == nil {
		t.Fatal("the head of the queue may sit down")
	}
}

// A block counts from when the hall knows of it, also for what was asked or agreed on before.
func TestBlockedMeanwhile(t *testing.T) {
	block := func(a *arena, u *guest, whom string) {
		a.apart[u.id] = []string{whom}
		u.say(&pb.ClientMessage{Kind: &pb.ClientMessage_BlocksChanged{BlocksChanged: &pb.BlocksChanged{}}})
	}
	t.Run("asked to sit down", func(t *testing.T) {
		a := newArena(t)
		us := a.enter("ann", "bob")
		us[0].sit(1, true)
		a.table(1).join("ann")
		us[1].queue(1)
		offer := us[1].news().offer
		block(a, us[0], "bob")
		if n := us[1].news(); !slices.Contains(n.ended, offer.Id) || n.offer != nil {
			t.Fatal(n.ended, n.offer)
		}
		us[1].answer(offer, true)
		if a.cab(1).seats[1] != nil || len(a.cab(1).queue) != 1 {
			t.Fatal("sat down with who blocked them")
		}
	})
	for _, blocker := range []int{0, 1} {
		for _, turn := range []bool{false, true} {
			t.Run(fmt.Sprintf("queued as two, blocked by %d, asked %v", blocker, turn), func(t *testing.T) {
				a := newArena(t)
				us := a.enter("ann", "bob", "cat", "dan")
				ann, bob, cat, dan := us[0], us[1], us[2], us[3]
				cat.sit(1, false)
				a.table(1).join("cat")
				ann.queue(1, "bob")
				bob.say(&pb.ClientMessage{Kind: &pb.ClientMessage_PartyAnswer{PartyAnswer: &pb.PartyAnswer{InviteId: bob.news().invite.Id, Accept: true}}})
				dan.queue(1)
				if turn {
					cat.stand()
					bob.answer(bob.news().offer, true)
				}
				block(a, us[blocker], us[1-blocker].id)
				if q := a.cab(1).queue; len(q) != 2 || len(q[0].people) != 1 || q[0].people[0].UserID != "ann" || bob.g.self.entry != nil {
					t.Fatal("ann keeps the place, alone")
				}
				bob.told("PARTY_UNAVAILABLE")
				if !turn {
					cat.stand()
				}
				ann.answer(ann.news().offer, true)
				if s := a.cab(1).seats; s[0] == nil || s[0].p.UserID != "ann" || s[1] != nil {
					t.Fatal(s)
				}
			})
		}
	}
	t.Run("invited", func(t *testing.T) {
		a := newArena(t)
		us := a.enter("ann", "bob")
		us[0].queue(1, "bob")
		id := us[1].news().invite.Id
		block(a, us[1], "ann")
		if n := us[1].news(); !slices.Contains(n.ended, id) {
			t.Fatal(n)
		}
		us[0].told("PARTY_UNAVAILABLE")
	})
}

// Two whose turn it is, one of whom has said yes, agree to queue as two anew: neither is seated on the
// way.
func TestQueueingAnewWhileAsked(t *testing.T) {
	a := newArena(t)
	us := a.enter("ann", "bob")
	ann, bob := us[0], us[1]
	agree := func(cabinet uint32) {
		ann.queue(cabinet, "bob")
		bob.say(&pb.ClientMessage{Kind: &pb.ClientMessage_PartyAnswer{PartyAnswer: &pb.PartyAnswer{InviteId: bob.news().invite.Id, Accept: true}}})
	}
	agree(1)
	bob.answer(bob.news().offer, true)
	a.wait(10 * time.Second)
	agree(2)
	a.wantState(1, idle)
	a.wantState(2, handover)
	if q := a.cab(2).queue; len(q) != 1 || len(q[0].people) != 2 || bob.g.self.cab != nil {
		t.Fatal(q, bob.g.self.cab)
	}
}

// Two are asked about one another once in ten seconds, whoever asks.
func TestInvitationsInARow(t *testing.T) {
	a := newArena(t)
	us := a.enter("ann", "bob", "cat")
	ann, bob, cat := us[0], us[1], us[2]
	ann.queue(1, "bob")
	if bob.news().invite == nil {
		t.Fatal("not asked")
	}
	for range 5 {
		ann.queue(1, "bob")
		bob.queue(2, "ann")
	}
	if bob.news().invite != nil || ann.news().invite != nil || len(a.h.invites) != 1 {
		t.Fatal("asked again at once")
	}
	ann.queue(1, "cat")
	if cat.news().invite == nil {
		t.Fatal("another may be asked")
	}
	a.wait(10 * time.Second)
	bob.queue(2, "ann")
	if ann.news().invite == nil {
		t.Fatal("not asked later")
	}
}

func TestInvitationsEnd(t *testing.T) {
	a := newArena(t)
	us := a.enter("ann", "bob")
	ann, bob := us[0], us[1]
	ask := func() uint64 {
		t.Helper()
		a.wait(10 * time.Second)
		ann.queue(1, "bob")
		n := bob.news()
		if n.invite == nil {
			t.Fatal("not asked")
		}
		return n.invite.Id
	}
	answer := func(id uint64, yes bool) {
		bob.say(&pb.ClientMessage{Kind: &pb.ClientMessage_PartyAnswer{PartyAnswer: &pb.PartyAnswer{InviteId: id, Accept: yes}}})
	}
	answer(ask(), false)
	ann.told("PARTY_REFUSED")
	ask()
	a.wait(20 * time.Second)
	ann.told("PARTY_REFUSED")
	ask()
	bob.sit(2, false)
	ann.told("PARTY_UNAVAILABLE")
	bob.stand()
	id := ask()
	ann.dequeue()
	if n := bob.news(); !slices.Contains(n.ended, id) {
		t.Fatal(n)
	}
	answer(id, true)
	if len(a.cab(1).queue) != 0 {
		t.Fatal("an invitation that is over was accepted")
	}
	ask()
	bob.drop()
	ann.told("PARTY_UNAVAILABLE")
}

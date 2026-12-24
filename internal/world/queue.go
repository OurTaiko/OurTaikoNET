package world

import (
	"slices"
	"time"

	"ourtaiko.dev/net/internal/multiplay"
	pb "ourtaiko.dev/net/internal/world/worldpb"
)

// entry is a place in a cabinet's queue: of one player, or of two who want both seats.
type entry struct {
	c      *cabinet
	people []*person
	since  time.Time
	// declined: asked to be the second player of who waits there now, they would not.
	declined bool
}

func (e *entry) message() *pb.QueueEntry {
	m := &pb.QueueEntry{SinceMs: e.since.UnixMilli()}
	for _, p := range e.people {
		m.UserIds = append(m.UserIds, p.UserID)
		m.Away = m.Away || p.conn == nil
	}
	return m
}

var (
	errQueueFull     = refuse("QUEUE_FULL", "The queue of this cabinet is full")
	errPartyRefused  = refuse("PARTY_REFUSED", "The other player does not want to queue as two")
	errRulesMismatch = refuse("RULES_MISMATCH", "The two games are of versions that cannot play together")
	// errApart does not say which of the two wanted it.
	errApart      = refuse("PARTY_UNAVAILABLE", "The two do not queue together any more")
	errTurnMissed = refuse("TURN_MISSED", "The cabinet was offered and not taken in time")
	errBlocked    = refuse("BLOCKED", "One of the two has blocked the other")
)

// enqueue puts a player at the end of a cabinet's queue, or asks another first to queue as two.
func (h *Hall) enqueue(p *person, id uint32, party string) *multiplay.Error {
	c, err := h.cabinet(id)
	if err == nil {
		err = h.maySit(p)
	}
	if err != nil {
		return err
	}
	if party == "" {
		if p.entry != nil && p.entry.c == c && len(p.entry.people) == 1 {
			return nil
		}
		return c.join(p)
	}
	other := h.byID[party]
	switch {
	case other == nil || other == p || other.conn == nil || other.cab != nil:
		return refuse("PARTY_UNAVAILABLE", "The other player cannot be asked")
	case other.rules != p.rules:
		return errRulesMismatch
	case keptApart(p, other):
		return errBlocked
	case c.full(p, other):
		return errQueueFull
	}
	for pair, at := range h.invited {
		if h.now().Sub(at) >= inviteAgain {
			delete(h.invited, pair)
		}
	}
	pair := [2]string{min(p.UserID, party), max(p.UserID, party)}
	if _, ok := h.invited[pair]; ok {
		if slices.ContainsFunc(h.invites, func(i *invite) bool { return i.from == p && i.to == other && i.c == c }) {
			return nil
		}
		return refuse("PARTY_UNAVAILABLE", "The two were asked about one another a moment ago")
	}
	h.invited[pair] = h.now()
	h.endInvitesOf(p, nil)
	i := &invite{id: h.nextID(), from: p, to: other, c: c}
	i.timer = h.after(h.set().Offer, func() { h.endInvite(i, errPartyRefused) })
	h.invites = append(h.invites, i)
	other.tell(&pb.ServerMessage{Kind: &pb.ServerMessage_PartyInvite{PartyInvite: &pb.PartyInvite{Id: i.id, FromUserId: p.UserID, CabinetId: c.id(), AnswerMs: millis(h.set().Offer)}}})
	return nil
}

// full says whether there is no room for players, who would leave the places they have here.
func (c *cabinet) full(people ...*person) bool {
	n := 0
	for _, e := range c.queue {
		if slices.ContainsFunc(e.people, func(p *person) bool { return !slices.Contains(people, p) }) {
			n++
		}
	}
	return n >= c.h.set().QueueLength
}

// join puts players, together, at the end of the queue; they leave any other.
func (c *cabinet) join(people ...*person) *multiplay.Error {
	if c.full(people...) {
		return errQueueFull
	}
	// If they were queued as two and one has said yes to a turn, the other's leaving would seat them.
	for _, p := range people {
		if p.entry != nil && p.entry.c.offer != nil {
			p.entry.c.offer.takeBack(p)
		}
	}
	for _, p := range people {
		c.h.endInvitesOf(p, nil)
		c.h.dequeue(p)
	}
	e := &entry{c: c, people: people, since: c.h.now()}
	for _, p := range people {
		p.entry = e
	}
	c.queue, c.changed = append(c.queue, e), true
	c.consider()
	return nil
}

// dequeue takes a player out of the queue they are in, if any. Who queued with them stays.
func (h *Hall) dequeue(p *person) {
	e := p.entry
	if e == nil {
		return
	}
	c := e.c
	p.entry, c.changed = nil, true
	p.queueTimer.cancel()
	e.people = slices.DeleteFunc(slices.Clone(e.people), func(q *person) bool { return q == p })
	if len(e.people) == 0 {
		c.drop(e)
	}
	if o := c.offer; o != nil && o.entry == e {
		o.answer(p, false, false)
	}
	c.consider()
}

func (c *cabinet) drop(e *entry) {
	c.queue, c.changed = slices.DeleteFunc(c.queue, func(x *entry) bool { return x == e }), true
}

/* ---------- offers ---------- */

// offer is a question to the head of a queue.
type offer struct {
	id    uint64
	what  pb.Offer_What
	entry *entry
	// asked are those who have not answered yet, accepted those who said yes. two: it was a
	// question to two.
	asked, accepted []*person
	two             bool
	// host is who sits at 1P, for SECOND_SEAT.
	host *person
	// open: the one player wants to wait for a second.
	open  bool
	until time.Time
	timer *timer
}

func (c *cabinet) ask(what pb.Offer_What, host *person) {
	h, e := c.h, c.queue[0]
	o := &offer{id: h.nextID(), what: what, entry: e, asked: slices.Clone(e.people), two: len(e.people) == 2, host: host, until: h.now().Add(h.set().Offer)}
	c.offer = o
	if what == pb.Offer_TURN {
		c.deadline, c.changed = o.until, true
	}
	h.metrics.offered += len(o.asked)
	o.timer = h.after(h.set().Offer, func() {
		late := slices.Clone(o.asked)
		h.metrics.unanswered += len(late)
		o.close(late...)
		if what == pb.Offer_TURN {
			// They are out of the queue, which nothing else would say.
			for _, p := range late {
				p.tell(noticeOf(errTurnMissed))
			}
		}
		o.settle()
	})
	for _, p := range o.asked {
		p.tell(o.message(p))
	}
}

func (o *offer) message(to *person) *pb.ServerMessage {
	m := &pb.Offer{Id: o.id, What: o.what, CabinetId: o.entry.c.id(), AnswerMs: millis(o.until.Sub(to.h.now()))}
	if o.host != nil {
		m.WithUserId = o.host.UserID
	}
	for _, p := range o.entry.people {
		if p != to {
			m.WithUserId = p.UserID
		}
	}
	return &pb.ServerMessage{Kind: &pb.ServerMessage_Offer{Offer: m}}
}

func ended(id uint64) *pb.ServerMessage {
	return &pb.ServerMessage{Kind: &pb.ServerMessage_OfferEnded{OfferEnded: &pb.OfferEnded{Id: id}}}
}

// close tells players that there is nothing more to answer.
func (o *offer) close(people ...*person) {
	for _, p := range slices.Clone(people) {
		o.asked = slices.DeleteFunc(o.asked, func(q *person) bool { return q == p })
		p.tell(ended(o.id))
	}
}

// stands says whether the question is still one to ask: of the same head of the queue, for the same
// seat.
func (o *offer) stands() bool {
	c := o.entry.c
	switch {
	case c.h.draining, len(c.queue) == 0, c.queue[0] != o.entry:
		return false
	case o.what == pb.Offer_TURN:
		return c.table == nil
	}
	host := c.seats[0]
	return host != nil && host.p == o.host && c.seats[1] == nil && c.state == pb.CabinetState_WAITING_2P && !keptApart(o.entry.people[0], o.host)
}

// end takes the offer back.
func (o *offer) end() {
	c := o.entry.c
	o.timer.cancel()
	c.offer = nil
	if o.what == pb.Offer_TURN {
		c.deadline, c.changed = time.Time{}, true
	}
	o.close(o.asked...)
}

func (h *Hall) answerOffer(p *person, id uint64, accept, open bool) {
	if e := p.entry; e != nil && e.c.offer != nil && e.c.offer.id == id {
		e.c.offer.answer(p, accept, open)
	}
}

func (o *offer) answer(p *person, accept, open bool) {
	if !slices.Contains(o.asked, p) {
		// Who said yes and leaves the queue takes it back.
		if !accept {
			o.takeBack(p)
		}
		return
	}
	if accept {
		o.accepted, o.open = append(o.accepted, p), open && !o.two
	}
	o.close(p)
	o.settle()
}

// takeBack forgets that a player said yes.
func (o *offer) takeBack(p *person) {
	o.accepted = slices.DeleteFunc(o.accepted, func(q *person) bool { return q == p })
}

// settle does what was answered, once everybody has.
func (o *offer) settle() {
	if len(o.asked) > 0 {
		return
	}
	e, c := o.entry, o.entry.c
	h := c.h
	o.timer.cancel()
	c.offer = nil
	if o.what == pb.Offer_SECOND_SEAT {
		e.declined = true
		if len(o.accepted) > 0 {
			if err := c.give(1, o.accepted[0]); err != nil {
				o.accepted[0].tell(noticeOf(err))
			} else {
				h.metrics.waited(h.now().Sub(e.since))
			}
		}
		c.consider()
		return
	}
	// The turn is theirs or passes; either way they are out of the queue.
	c.drop(e)
	for _, p := range e.people {
		p.entry = nil
		p.queueTimer.cancel()
	}
	if len(o.accepted) > 0 {
		h.metrics.waited(h.now().Sub(e.since))
		c.open = o.open
		// 1P is whoever asked the other to queue.
		slices.SortFunc(o.accepted, func(a, b *person) int { return slices.Index(e.people, a) - slices.Index(e.people, b) })
		for i, p := range o.accepted {
			if err := c.give(i, p); err != nil {
				p.tell(noticeOf(err))
			}
		}
	}
	c.consider()
}

/* ---------- queueing as two ---------- */

// invite is a player's question to another whether to queue together.
type invite struct {
	id       uint64
	from, to *person
	c        *cabinet
	timer    *timer
}

// endInvite ends an invitation; whoever asked is told why, if that is anything.
func (h *Hall) endInvite(i *invite, why *multiplay.Error) {
	i.timer.cancel()
	h.invites = slices.DeleteFunc(h.invites, func(x *invite) bool { return x == i })
	i.to.tell(ended(i.id))
	if why != nil {
		i.from.tell(noticeOf(why))
	}
}

// endInvitesOf ends what a player has asked others, and, when there is a why, what others have
// asked them.
func (h *Hall) endInvitesOf(p *person, why *multiplay.Error) {
	for _, i := range slices.Clone(h.invites) {
		if i.from == p {
			h.endInvite(i, nil)
		} else if i.to == p && why != nil {
			h.endInvite(i, why)
		}
	}
}

func (h *Hall) answerInvite(p *person, id uint64, accept bool) {
	n := slices.IndexFunc(h.invites, func(i *invite) bool { return i.id == id && i.to == p })
	if n < 0 {
		return
	}
	i := h.invites[n]
	if !accept {
		h.endInvite(i, errPartyRefused)
		return
	}
	h.endInvite(i, nil)
	// Who sits down, drops or is to be kept apart from the other has ended the invitation.
	if err := i.c.join(i.from, p); err != nil {
		i.from.tell(noticeOf(err))
	}
}

// partKept takes apart what a player and those to keep apart from them have agreed on, or been asked
// about: an entry of two is then the one's who asked the other, at its place.
func (h *Hall) partKept(p *person) {
	for _, i := range slices.Clone(h.invites) {
		if (i.from == p || i.to == p) && keptApart(i.from, i.to) {
			h.endInvite(i, errApart)
		}
	}
	if e := p.entry; e != nil && len(e.people) == 2 && keptApart(e.people[0], e.people[1]) {
		second := e.people[1]
		h.dequeue(second)
		second.tell(noticeOf(errApart))
	}
	// Whoever is asked to sit down beside another, and who may be asked now.
	for _, c := range h.cabinets {
		c.consider()
	}
}

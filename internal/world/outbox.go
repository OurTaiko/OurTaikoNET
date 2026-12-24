package world

import (
	"slices"
	"sync"

	"google.golang.org/protobuf/proto"
	pb "ourtaiko.dev/net/internal/world/worldpb"
)

const (
	// What may wait to be written to one stream; whoever is further behind is cut off.
	maxQueueBytes = 4 << 20
	// What a message takes in memory beside its content.
	messageOverhead = 256
	// Answers to clock pings waiting to be written; more of a player who does not read are not
	// kept.
	clockQueue = 16
)

// outbox is what waits to be written to a stream of messages M. The hall puts in, the stream's
// writer takes out. Answers to clock pings go before everything else, and are given the time as
// they do; what is only worth its newest state (idle) goes when nothing else waits.
type outbox[M proto.Message] struct {
	clockMs func() float64
	pong    func(*pb.ClockPong) M
	// idle, when set, is called with mu held, for a message when the queue is empty.
	idle func() (M, bool)

	mu    sync.Mutex
	queue []parcel[M]
	bytes int
	pongs []uint32
	// wake has something in it when the writer should look again.
	wake chan struct{}
	// ended: nothing more is taken in. done is closed when the stream is to end at once, with err;
	// closing when it is to end once the queue is written.
	ended         bool
	err           error
	done, closing chan struct{}
}

// parcel is a message, or a source of them: more gives the next, and whether another follows.
type parcel[M proto.Message] struct {
	message M
	cost    int
	more    func() (M, bool)
}

func newOutbox[M proto.Message](clockMs func() float64, pong func(*pb.ClockPong) M) *outbox[M] {
	return &outbox[M]{clockMs: clockMs, pong: pong, wake: make(chan struct{}, 1), done: make(chan struct{}), closing: make(chan struct{})}
}

func (o *outbox[M]) stir() {
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

func (o *outbox[M]) Send(m M) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.put(parcel[M]{message: m, cost: messageOverhead + proto.Size(m)})
}

func (o *outbox[M]) put(w parcel[M]) {
	if o.ended {
		return
	}
	if o.bytes+w.cost > maxQueueBytes {
		o.stop(errSlow)
		return
	}
	o.queue = append(o.queue, w)
	o.bytes += w.cost
	o.stir()
}

// stop ends the stream at once: what waits is not sent. mu must be held.
func (o *outbox[M]) stop(err error) {
	if o.err == nil {
		o.err = err
	}
	select {
	case <-o.done:
	default:
		o.ended, o.queue = true, nil
		close(o.done)
	}
}

// End ends the stream with a status.
func (o *outbox[M]) End(err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.stop(err)
}

// why is the status the stream was ended with, nil when it was not or without one.
func (o *outbox[M]) why() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.err
}

// last sends a message, and ends the stream after it.
func (o *outbox[M]) last(m M) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.ended {
		o.queue, o.ended = append(o.queue, parcel[M]{message: m}), true
		close(o.closing)
		o.stir()
	}
}

// answer has a clock ping answered.
func (o *outbox[M]) answer(id uint32) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.ended && len(o.pongs) < clockQueue {
		o.pongs = append(o.pongs, id)
		o.stir()
	}
}

// take is what is to be written next, if anything waits.
func (o *outbox[M]) take() (m M, ok bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.pongs) > 0 {
		id := o.pongs[0]
		o.pongs = o.pongs[1:]
		return o.pong(&pb.ClockPong{Id: id, ServerMs: o.clockMs()}), true
	}
	if len(o.queue) > 0 {
		head := o.queue[0]
		more := false
		if m = head.message; head.more != nil {
			m, more = head.more()
		}
		if !more {
			o.queue[0] = parcel[M]{}
			o.queue = o.queue[1:]
			o.bytes -= head.cost
		}
		return m, true
	}
	if o.idle != nil && !o.ended {
		return o.idle()
	}
	return m, false
}

// write writes what waits until the stream is over; the error is what writing failed with.
func (o *outbox[M]) write(send func(M) error) error {
	for {
		for {
			m, ok := o.take()
			if !ok {
				break
			}
			if err := send(m); err != nil {
				return err
			}
		}
		select {
		case <-o.wake:
			continue
		case <-o.done:
			return nil
		default:
		}
		select {
		case <-o.wake:
		case <-o.done:
			return nil
		case <-o.closing:
			// Everything was written, unless something was put in just now.
			o.mu.Lock()
			empty := len(o.queue) == 0
			o.mu.Unlock()
			if empty {
				return nil
			}
		}
	}
}

/* ---------- the two kinds of stream ---------- */

// hallConn is a Connect stream's outbox. Positions do not stand in the queue: they are only worth
// their newest. They go once the queue is empty, so that whoever they are of was told of before.
type hallConn struct {
	*outbox[*pb.ServerMessage]
	moved    []*pb.Position
	serverMs float64
}

func newHallConn(clockMs func() float64) *hallConn {
	c := &hallConn{outbox: newOutbox(clockMs, func(p *pb.ClockPong) *pb.ServerMessage {
		return &pb.ServerMessage{Kind: &pb.ServerMessage_Clock{Clock: p}}
	})}
	c.idle = func() (*pb.ServerMessage, bool) {
		if len(c.moved) == 0 {
			return nil, false
		}
		m := &pb.Positions{Moved: c.moved, ServerMs: c.serverMs}
		c.moved = nil
		return &pb.ServerMessage{Kind: &pb.ServerMessage_Positions{Positions: m}}, true
	}
	return c
}

func (c *hallConn) Send(m *pb.ServerMessage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if roster := m.GetRoster(); roster != nil {
		// Where these are is said in the roster, and later than the positions that wait.
		c.moved = slices.DeleteFunc(slices.Clone(c.moved), func(p *pb.Position) bool {
			return slices.ContainsFunc(roster.Changed, func(q *pb.Player) bool { return q.Number == p.Player })
		})
	}
	c.put(parcel[*pb.ServerMessage]{message: m, cost: messageOverhead + proto.Size(m)})
}

func (c *hallConn) Moved(positions []*pb.Position, serverMs float64) {
	if len(positions) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ended {
		return
	}
	if len(c.moved) > 0 {
		old := slices.DeleteFunc(slices.Clone(c.moved), func(p *pb.Position) bool {
			return slices.ContainsFunc(positions, func(q *pb.Position) bool { return q.Player == p.Player })
		})
		positions = append(old, positions...)
	}
	c.moved, c.serverMs = positions, serverMs
	c.stir()
}

func (c *hallConn) Close(code, message string) {
	c.last(&pb.ServerMessage{Kind: &pb.ServerMessage_Closed{Closed: &pb.Closed{Code: code, Message: message}}})
}

// watchConn is a Watch stream's outbox.
type watchConn struct{ *outbox[*pb.WatchEvent] }

func newWatchConn(clockMs func() float64) *watchConn {
	return &watchConn{newOutbox(clockMs, func(p *pb.ClockPong) *pb.WatchEvent {
		return &pb.WatchEvent{Kind: &pb.WatchEvent_Clock{Clock: p}}
	})}
}

func (c *watchConn) CatchUp(u *catchUp) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.put(parcel[*pb.WatchEvent]{more: u.next})
}

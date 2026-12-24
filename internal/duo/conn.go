package duo

import (
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/protobuf/proto"
	pb "ourtaiko.dev/net/internal/duo/duopb"
)

const (
	// What may wait to be written to one player, as cost counts it; a player further behind is
	// dropped. What one who comes back has missed of a play, however long, does not count: the
	// queue only points at the partner's recording (Replay). The rest is about 20 KB a second
	// at the most two who play make of it (30 batches a second from each: the partner's, and
	// the answers to the player's own), so that this is over three minutes of a player who
	// reads nothing at all, and a line that takes half a minute for the longest play's replay
	// (4 MB at 1 Mbit/s) is about a sixth of the way there. A room snapshot is a few KB.
	maxQueueBytes = 4 << 20
	// What a message takes in memory beside its content.
	messageOverhead = 256
	// Answers to clock pings waiting to be written; more of a player who does not read are not
	// kept.
	clockQueue = 16
)

// streamConn is one player's stream as their room sees it: a queue the stream's writer
// empties. Answers to clock pings do not stand in it: they go out before anything that waits,
// and are given the time as they do.
type streamConn struct {
	mu    sync.Mutex
	queue []queued
	// bytes is what the queue's messages cost.
	bytes int
	pongs []uint32
	// wake has something in it when the writer should look again.
	wake chan struct{}
	// ended: nothing more is queued. closing: it ended with `closed`, which the writer still
	// has to send. slow: it ended because too much waited, and overflow is closed.
	ended, closing, slow bool
	overflow             chan struct{}
	// closed is closed when closing becomes true.
	closed chan struct{}

	// When the stream opened, and how long after that its last message came.
	opened time.Time
	heard  atomic.Int64
}

// queued is one message to be written, or the rest of a play.
type queued struct {
	message *pb.ServerMessage
	cost    int
	replay  *replay
}

// replay is what a play holds after the batch `sent`.
type replay struct {
	of   Recording
	sent uint32
}

func cost(m *pb.ServerMessage) int { return messageOverhead + proto.Size(m) }

func newStreamConn() *streamConn {
	return &streamConn{wake: make(chan struct{}, 1), overflow: make(chan struct{}), closed: make(chan struct{}), opened: time.Now()}
}

// silence is how long nothing has come from the player.
func (c *streamConn) silence() time.Duration {
	return time.Since(c.opened) - time.Duration(c.heard.Load())
}

func (c *streamConn) stir() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *streamConn) Send(m *pb.ServerMessage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ended {
		return
	}
	if size := cost(m); c.bytes+size > maxQueueBytes {
		// The player does not read.
		c.ended, c.slow, c.queue = true, true, nil
		close(c.overflow)
	} else {
		c.queue = append(c.queue, queued{message: m, cost: size})
		c.bytes += size
	}
	c.stir()
}

func (c *streamConn) Replay(of Recording, have uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ended || have >= of.last() {
		return
	}
	c.queue = append(c.queue, queued{replay: &replay{of, have}})
	c.stir()
}

func (c *streamConn) Close(code, message string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ended {
		return
	}
	c.queue = append(c.queue, queued{message: &pb.ServerMessage{Kind: &pb.ServerMessage_Closed{Closed: &pb.Closed{Code: code, Message: message}}}})
	c.ended, c.closing = true, true
	close(c.closed)
	c.stir()
}

// abort ends the queue of a stream that is over: what waits in it is not sent.
func (c *streamConn) abort() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ended, c.queue, c.pongs = true, nil, nil
	c.stir()
}

// pong has a clock ping answered.
func (c *streamConn) pong(id uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.ended && len(c.pongs) < clockQueue {
		c.pongs = append(c.pongs, id)
		c.stir()
	}
}

// next waits for what is to be written next; nil when there will be nothing more. Only the
// writer calls it.
func (c *streamConn) next(clockMs func() float64) *pb.ServerMessage {
	for {
		c.mu.Lock()
		if len(c.pongs) > 0 {
			id := c.pongs[0]
			c.pongs = c.pongs[1:]
			c.mu.Unlock()
			return &pb.ServerMessage{Kind: &pb.ServerMessage_Clock{Clock: &pb.ClockPong{Id: id, ServerMs: clockMs()}}}
		}
		if len(c.queue) > 0 {
			head := c.queue[0]
			m := head.message
			if r := head.replay; r != nil {
				r.sent++
				m = inputs(r.of.batch(r.sent))
			}
			if head.replay == nil || head.replay.sent == head.replay.of.last() {
				c.queue[0] = queued{}
				c.queue = c.queue[1:]
				c.bytes -= head.cost
			}
			c.mu.Unlock()
			return m
		}
		ended := c.ended
		c.mu.Unlock()
		if ended {
			return nil
		}
		<-c.wake
	}
}

func (c *streamConn) state() (ended, closing, slow bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ended, c.closing, c.slow
}

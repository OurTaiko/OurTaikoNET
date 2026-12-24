package world

import (
	"sync"
	"time"
)

// loop runs functions one at a time in the order they were posted. Posting never waits, so that a
// table may post with its manager's lock held. What can be posted is bounded by who posts: a
// stream's messages by its rate, a table's words by those of its two streams.
type loop struct {
	mu     sync.Mutex
	queue  []func()
	closed bool
	wake   chan struct{}
}

func newLoop() *loop { return &loop{wake: make(chan struct{}, 1)} }

func (l *loop) stir() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// post queues f, and says whether it will be run.
func (l *loop) post(f func()) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return false
	}
	l.queue = append(l.queue, f)
	l.stir()
	return true
}

// call runs f in the loop and waits for it; false when the loop has ended.
func (l *loop) call(f func()) bool {
	done := make(chan struct{})
	if !l.post(func() { defer close(done); f() }) {
		return false
	}
	<-done
	return true
}

// step runs what is queued now and says whether anything was.
func (l *loop) step() bool {
	l.mu.Lock()
	queue := l.queue
	l.queue = nil
	l.mu.Unlock()
	for _, f := range queue {
		f()
	}
	return len(queue) > 0
}

// run runs what is posted until end, and everything posted before it.
func (l *loop) run() {
	for range l.wake {
		for l.step() {
		}
		l.mu.Lock()
		over := l.closed && len(l.queue) == 0
		l.mu.Unlock()
		if over {
			return
		}
	}
}

// end lets the loop end once what is queued has run.
func (l *loop) end() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	l.stir()
}

// timer is a call that is to come. dead: it came or was cancelled; one that was in the queue
// already when it was cancelled does nothing. Only the loop touches it.
type timer struct {
	stop func()
	dead bool
}

// after runs f in the loop, d from now.
func (h *Hall) after(d time.Duration, f func()) *timer {
	t := &timer{}
	t.stop = h.deps.AfterFunc(max(d, 0), func() {
		h.post(func() {
			if !t.dead {
				t.dead = true
				f()
			}
		})
	})
	return t
}

// cancel stops a timer; nil and finished ones are fine.
func (t *timer) cancel() {
	if t != nil && !t.dead {
		t.dead = true
		t.stop()
	}
}

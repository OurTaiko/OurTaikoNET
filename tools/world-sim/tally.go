package main

import (
	"context"
	"fmt"
	"iter"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/protobuf/proto"
	duopb "ourtaiko.dev/net/internal/duo/duopb"
	"ourtaiko.dev/net/internal/world"
	pb "ourtaiko.dev/net/internal/world/worldpb"
)

// tally is what all players have in common: what was sent, against which the watchers check what
// they get, and what is counted.
type tally struct {
	received, sent atomic.Int64
	methods        map[string]*traffic
	// halls are the bytes each player got on Connect. busy are those of each second and player, in
	// KB, while a song was on at every cabinet.
	halls []*atomic.Int64
	busy  []float64

	mu sync.Mutex
	// playing is whether a song is on at each cabinet.
	playing map[uint32]bool
	plays   map[string]*[2][]*duopb.InputBatch
	faults  []string

	songs, watched, complete int
	stalled, late            int
	lag, positionAge         []float64
	notices                  map[string]int
}

type traffic struct{ in, out atomic.Int64 }

func newTally() *tally {
	return &tally{
		methods: map[string]*traffic{"Connect": {}, "Seat": {}, "Watch": {}},
		playing: map[uint32]bool{}, plays: map[string]*[2][]*duopb.InputBatch{}, notices: map[string]int{},
	}
}

func keys[V any](m map[string]V) iter.Seq[string] { return maps.Keys(m) }

func spread(values []float64) string {
	if len(values) == 0 {
		return "none"
	}
	s := slices.Sorted(slices.Values(values))
	return fmt.Sprintf("median %.0f, 95 %% %.0f, 99 %% %.0f, most %.0f", s[len(s)/2], s[len(s)*95/100], s[len(s)*99/100], s[len(s)-1])
}

func (t *tally) fault(format string, args ...any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.faults = append(t.faults, fmt.Sprintf(format, args...))
}

func (t *tally) count(f func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f()
}

// sample looks once a second at what everybody gets of the hall, until ctx is over.
func (t *tally) sample(ctx context.Context) {
	last, full := make([]int64, len(t.halls)), false
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		t.count(func() {
			was := full
			full = len(t.playing) == len(world.Arcade.Cabinets)
			for _, on := range t.playing {
				full = full && on
			}
			for i, hall := range t.halls {
				now := hall.Load()
				if was && full {
					t.busy = append(t.busy, float64(now-last[i])/1000)
				}
				last[i] = now
			}
		})
	}
}

// send notes a batch before it leaves.
func (t *tally) send(seat duopb.Seat, b *duopb.InputBatch) {
	t.mu.Lock()
	defer t.mu.Unlock()
	play := t.plays[b.MatchId]
	if play == nil {
		play = &[2][]*duopb.InputBatch{}
		t.plays[b.MatchId] = play
	}
	play[seat-1] = append(play[seat-1], b)
}

// view is a play as one watcher sees it.
type view struct {
	matchID string
	startMs float64
	delayMs float64
	begun   bool
	sync    float64
	have    [2]int
	states  map[duopb.Seat]pb.SeatStatus_State
}

func (t *tally) begin(b *pb.WatchBegin) *view {
	v := &view{matchID: b.Room.MatchId, startMs: b.StartServerMs, delayMs: float64(b.DelayMs), states: map[duopb.Seat]pb.SeatStatus_State{}}
	for _, m := range b.Room.Members {
		v.states[m.Seat] = pb.SeatStatus_LIVE
	}
	t.count(func() { t.watched++ })
	return v
}

// frame checks a frame against what was sent. nowMs is the server's clock.
func (t *tally) frame(v *view, f *pb.WatchFrame, nowMs float64) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if f.MatchId != v.matchID {
		return fmt.Errorf("a frame of match %q in %q", f.MatchId, v.matchID)
	}
	if v.begun && f.SyncMs < v.sync {
		return fmt.Errorf("sync_ms went from %v to %v", v.sync, f.SyncMs)
	}
	v.sync, v.begun = f.SyncMs, true
	play := t.plays[v.matchID]
	if play == nil {
		play = &[2][]*duopb.InputBatch{}
	}
	for _, b := range f.Batches {
		sent, have := play[b.Seat-1], &v.have[b.Seat-1]
		if int(b.Batch.Batch) != *have+1 || *have >= len(sent) || !proto.Equal(b.Batch, sent[*have]) {
			return fmt.Errorf("batch %d of %v came after %d and is not what was sent", b.Batch.Batch, b.Seat, *have)
		}
		*have++
	}
	for seat, state := range v.states {
		if state != pb.SeatStatus_LIVE {
			continue
		}
		for _, b := range play[seat-1][v.have[seat-1]:] {
			for _, ms := range b.TimesMs {
				if ms < v.sync {
					return fmt.Errorf("sync_ms is %v and the strike of %v at %v is not here", v.sync, seat, ms)
				}
			}
		}
	}
	if !f.CatchingUp && v.sync >= 0 {
		lag := nowMs - v.startMs - v.sync
		t.lag = append(t.lag, lag)
		if lag > v.delayMs {
			t.late++
		}
	}
	return nil
}

// end checks that all of a play has come.
func (t *tally) end(v *view) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.complete++
	for seat, state := range v.states {
		sent := 0
		if play := t.plays[v.matchID]; play != nil {
			sent = len(play[seat-1])
		}
		if state == pb.SeatStatus_FINISHED && v.have[seat-1] != sent {
			return fmt.Errorf("%d batches of %v came, of %d", v.have[seat-1], seat, sent)
		}
		if state != pb.SeatStatus_FINISHED && state != pb.SeatStatus_LEFT {
			return fmt.Errorf("the play is over and %v is %v", seat, state)
		}
	}
	return nil
}

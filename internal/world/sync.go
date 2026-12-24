package world

import (
	"math"
	"sort"
)

// lane is one seat of a play as the sync point sees it.
type lane struct {
	// progress is the promise of each batch held: every strike before it is in that batch or one
	// before. It never goes back.
	progress []float64
	// released is how many of the batches the watchers have been sent.
	released int
	// stalled: nothing new came for too long after the last batch had gone out, and the others go on
	// without it.
	stalled bool
	// done: no more batches will come. end is then where the seat's play ended.
	done bool
	end  float64
}

// covered is how far every strike of the seat is in its first n batches.
func (l *lane) covered(n int) float64 {
	switch {
	case l.done && n == len(l.progress):
		return math.Inf(1)
	case n == 0:
		return math.Inf(-1)
	}
	return l.progress[n-1]
}

// mark is how far every strike of the seat is here.
func (l *lane) mark() float64 { return l.covered(len(l.progress)) }

// upTo is how many of the batches promise no more than a time, and at least those that are out.
func (l *lane) upTo(ms float64) int {
	return max(l.released, sort.Search(len(l.progress), func(i int) bool { return l.progress[i] > ms }))
}

// advance is how far a play may be shown now that could be shown up to sync before. release is how
// many batches of each seat are out then, next the new sync point, never less than sync, and back
// says which seats are no longer stalled.
//
// Whole batches go out, never parts: a batch's strikes need not be in the order of their times, and
// only its promise says that nothing before it is missing. So the sync point is the least that is
// promised by what went out, not the least that has come.
func advance(lanes []lane, sync float64) (release []int, next float64, back []bool) {
	release, back = make([]int, len(lanes)), make([]bool, len(lanes))
	out := make([]bool, len(lanes))
	for i, l := range lanes {
		out[i] = l.stalled
	}
	// A stalled seat is waited for again once what can be shown with it is no less than what was
	// shown without it. Until then what comes of it is kept back, to go out in one piece.
	for i := range lanes {
		if l := &lanes[i]; l.stalled && l.released < len(l.progress) && l.mark() > l.covered(l.released) {
			out[i] = false
			_, with := shown(lanes, out)
			back[i] = with >= sync
			out[i] = !back[i]
		}
	}
	release, next = shown(lanes, out)
	if math.IsInf(next, 1) {
		// Everybody who counts is through, and with them the song: as far as any of them went.
		next = sync
		for i, l := range lanes {
			if !out[i] {
				next = max(next, l.end)
			}
		}
	}
	return release, max(next, sync), back
}

// shown is what goes out, and how far it covers, when the seats that are `out` do not count.
func shown(lanes []lane, out []bool) (release []int, covers float64) {
	release, covers = make([]int, len(lanes)), math.Inf(1)
	point := math.Inf(1)
	for i := range lanes {
		if !out[i] {
			point = min(point, lanes[i].mark())
		}
	}
	for i := range lanes {
		release[i] = lanes[i].released
		if !out[i] {
			release[i] = lanes[i].upTo(point)
			covers = min(covers, lanes[i].covered(release[i]))
		}
	}
	return release, covers
}

package world

import (
	"math"
	"slices"
	"time"

	pb "ourtaiko.dev/net/internal/world/worldpb"
)

// metrics are what a hall counts, since the server started. Only its loop touches them.
type metrics struct {
	entered, resumed, full int
	takenBack              int
	offered, unanswered    int
	stalls                 int
	watchesCut             int
	states                 map[pb.CabinetState]*samples
	queueWait, watchLag    samples
}

func (m *metrics) init() { m.states = map[pb.CabinetState]*samples{} }

func (m *metrics) inState(state pb.CabinetState, d time.Duration) {
	if m.states[state] == nil {
		m.states[state] = &samples{}
	}
	m.states[state].add(d.Seconds())
}

func (m *metrics) waited(d time.Duration) { m.queueWait.add(d.Seconds()) }

func (m *metrics) lagging(ms float64) {
	if !math.IsInf(ms, 0) {
		m.watchLag.add(ms)
	}
}

// samples are the last values of something, and how many there have been.
type samples struct {
	count int
	last  []float64
}

const maxSamples = 4096

func (s *samples) add(v float64) {
	if len(s.last) < maxSamples {
		s.last = append(s.last, v)
	} else {
		s.last[s.count%maxSamples] = v
	}
	s.count++
}

// Spread is how values are spread: over the last maxSamples of them, but Count is of all.
type Spread struct {
	Count int     `json:"count"`
	P50   float64 `json:"p50"`
	P95   float64 `json:"p95"`
	Max   float64 `json:"max"`
}

func (s *samples) spread() Spread {
	if s.count == 0 {
		return Spread{}
	}
	sorted := slices.Sorted(slices.Values(s.last))
	n := len(sorted)
	return Spread{Count: s.count, P50: sorted[n/2], P95: sorted[n*95/100], Max: sorted[n-1]}
}

// Status is what GET /status answers. The site reads the halls and who is in them.
type Status struct {
	Draining bool          `json:"draining"`
	Lobbies  []LobbyStatus `json:"lobbies"`
}

// LobbyStatus is one hall.
type LobbyStatus struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Capacity int             `json:"capacity"`
	Players  []PlayerStatus  `json:"players"`
	Cabinets []CabinetStatus `json:"cabinets"`
	Metrics  Metrics         `json:"metrics"`
}

// PlayerStatus is somebody in a hall. CabinetID is 0 for who sits at none.
type PlayerStatus struct {
	UserID    string `json:"userId"`
	Nickname  string `json:"nickname"`
	Away      bool   `json:"away"`
	CabinetID uint32 `json:"cabinetId"`
}

// CabinetStatus is one cabinet.
type CabinetStatus struct {
	ID       uint32 `json:"id"`
	State    string `json:"state"`
	Queue    int    `json:"queue"`
	Watchers int    `json:"watchers"`
}

// Metrics are what the hall has counted since the server started.
type Metrics struct {
	Entered int `json:"entered"`
	// Resumed: came back after a lost connection. RefusedFull: the hall was full.
	Resumed     int `json:"resumed"`
	RefusedFull int `json:"refusedFull"`
	// MovesTakenBack are steps that were too far.
	MovesTakenBack int `json:"movesTakenBack"`
	// Offered are the players asked to take their turn or a second seat, Unanswered those who did
	// not answer in time.
	Offered    int `json:"offered"`
	Unanswered int `json:"unanswered"`
	// Stalls: a seat was waited for no longer. WatchesCut: a Watch stream that did not keep up.
	Stalls     int `json:"stalls"`
	WatchesCut int `json:"watchesCut"`
	// StateSeconds is how long cabinets were in each state, QueueSeconds how long the players who
	// got a seat had queued for it.
	StateSeconds map[string]Spread `json:"stateSeconds"`
	QueueSeconds Spread            `json:"queueSeconds"`
	// WatchLagMs is how far the plays that were passed on were behind, before WatchDelay.
	WatchLagMs Spread `json:"watchLagMs"`
}

func (h *Hall) status() (s LobbyStatus) {
	h.call(func() {
		m := &h.metrics
		s = LobbyStatus{ID: h.plan.ID, Name: h.plan.Name, Capacity: h.set().Capacity, Players: []PlayerStatus{}, Metrics: Metrics{
			Entered: m.entered, Resumed: m.resumed, RefusedFull: m.full, MovesTakenBack: m.takenBack, Offered: m.offered, Unanswered: m.unanswered,
			Stalls: m.stalls, WatchesCut: m.watchesCut, StateSeconds: map[string]Spread{}, QueueSeconds: m.queueWait.spread(), WatchLagMs: m.watchLag.spread(),
		}}
		for state, seconds := range m.states {
			s.Metrics.StateSeconds[state.String()] = seconds.spread()
		}
		for _, p := range h.people {
			ps := PlayerStatus{UserID: p.UserID, Nickname: p.Nickname, Away: p.conn == nil}
			if p.cab != nil {
				ps.CabinetID = p.cab.id()
			}
			s.Players = append(s.Players, ps)
		}
		for _, c := range h.cabinets {
			s.Cabinets = append(s.Cabinets, CabinetStatus{ID: c.id(), State: c.state.String(), Queue: len(c.queue), Watchers: len(c.watchers)})
		}
	})
	return s
}

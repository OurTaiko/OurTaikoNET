// Package world is world mode (ワールド): a hall that players walk about in, with drum cabinets they
// sit down at, queue for and watch one another play at. The protocol is
// proto/ourtaiko/world/v1/world.proto, whose comments are the rules.
//
// It is a program of its own (cmd/world). What is played at a cabinet is a table of remote
// two-player play (internal/duo), which this package seats players at and listens to
// (duo.Observer); who a player is and what a song is it asks the site (multiplay/roomsapi).
// Everything is in memory: a restart empties the hall.
//
// A hall (hall.go) is one loop: every message of a player, timer and word of a table is a function
// in its queue, run one at a time (loop.go), so that nothing in it needs a lock. It does no I/O:
// time, timers, the site and the tables come in through Deps, and a Conn's Send only queues.
//
//	people.go   who is there, where they stand, coming back after a lost connection
//	cabinet.go  the seven states of a cabinet, its seats and time limits
//	queue.go    a cabinet's queue, the offers made to its head, queueing as two
//	watch.go    the plays as they are passed on to who watches; sync.go says how far
//	outbox.go   what waits to be written to a stream
//	server.go   the gRPC service, admin.go what the publish script and the site ask, metrics.go
package world

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log"
	"math"
	"time"

	"ourtaiko.dev/net/internal/duo"
	duopb "ourtaiko.dev/net/internal/duo/duopb"
	"ourtaiko.dev/net/internal/multiplay"
	pb "ourtaiko.dev/net/internal/world/worldpb"
)

// Protocol is the newest version of the protocol this server speaks, MinProtocol the oldest.
const (
	Protocol    = 1
	MinProtocol = 1
)

const (
	// Metres a second, as the game walks and runs; nobody goes faster than half as fast again as
	// they can run.
	walkSpeed = 2.5
	runSpeed  = 4.5
	maxSpeed  = 1.5 * runSpeed
	// What a player may go at once: messages come unevenly over a real line, and a line that hung
	// for so long delivers the way gone meanwhile in one step.
	stepSlack = 3 * time.Second
	// What a player who was just put somewhere may go at once.
	firstStep = 1.0
	// How far beside the floor a place may be and is still taken, on the edge.
	edge = 0.05

	// Where those who come in stand: rows of so many places so far from one another, each free when
	// nobody is within arrivalRoom of it. Nothing of the hall stands there.
	arrivalRows, arrivalColumns = 5, 7
	arrivalGap                  = 0.9
	arrivalRoom                 = 0.8

	emotes = 6
	// emoteAgain is the least time between two gestures of a player, inviteAgain between two questions
	// of one of two players to the other whether to queue as two.
	emoteAgain  = time.Second
	inviteAgain = 10 * time.Second
	// A player is sent what a cabinet's play has had so far, which can be megabytes, showBurst times in
	// a row, as lines that break again and again need it, and then once in showEvery.
	showBurst = 5
	showEvery = 5 * time.Second

	// siteTimeout bounds one question to the site.
	siteTimeout = 10 * time.Second
)

// Settings are the numbers of the hall that may change without a release of the game.
type Settings struct {
	Capacity int
	// PositionInterval is how often everybody is told who moved, and the least time between two
	// states of one cabinet.
	PositionInterval time.Duration
	// Reconnect is how long the place of a player whose connection is lost is kept, QueueGrace
	// their place in a queue.
	Reconnect, QueueGrace time.Duration

	// Of a cabinet, by its state. Join is how long the Seat stream of a player who was given a
	// seat may take to come, Wait how long 1P waits for somebody to take 2P, WaitQueued the same
	// while others queue.
	Join, Wait, WaitQueued time.Duration
	// Pick is the time to pick a song, Setup to be ready for it, Choosing for both together,
	// however often a song is taken back or fails to load.
	Pick, Setup, Choosing time.Duration
	Result                time.Duration
	// Offer is the time to answer an offer or an invitation to queue as two.
	Offer time.Duration

	// SongsPerTurn is how many songs a turn has while others queue.
	SongsPerTurn int
	QueueLength  int

	// WatchDelay is how far behind the players a play is watched, Stall how long a seat may send
	// nothing new before the others go on without it.
	WatchDelay, Stall time.Duration
	WatchCabinets     int
}

// DefaultSettings are those of the production server.
var DefaultSettings = Settings{
	Capacity:         30,
	PositionInterval: 100 * time.Millisecond,
	Reconnect:        time.Minute,
	QueueGrace:       30 * time.Second,
	Join:             10 * time.Second,
	Wait:             10 * time.Minute,
	WaitQueued:       time.Minute,
	Pick:             90 * time.Second,
	Setup:            time.Minute,
	Choosing:         5 * time.Minute,
	Result:           30 * time.Second,
	Offer:            20 * time.Second,
	SongsPerTurn:     2,
	QueueLength:      10,
	WatchDelay:       time.Second,
	Stall:            2 * time.Second,
	WatchCabinets:    3,
}

func (s Settings) limits() *pb.Limits {
	return &pb.Limits{
		WalkSpeed: walkSpeed, RunSpeed: runSpeed, MaxSpeed: maxSpeed,
		PositionIntervalMs: millis(s.PositionInterval), ReconnectMs: millis(s.Reconnect), QueueGraceMs: millis(s.QueueGrace),
		OfferMs: millis(s.Offer), SongsPerTurn: uint32(s.SongsPerTurn), QueueLength: uint32(s.QueueLength),
		WatchDelayMs: millis(s.WatchDelay), WatchCabinets: uint32(s.WatchCabinets),
	}
}

func millis(d time.Duration) uint32 { return uint32(max(d, 0).Milliseconds()) }

// Plan is a hall as it is built: metres and degrees, x to the right and z away from who stands in
// the door. The game's scene (World.Lobby) has the same numbers.
type Plan struct {
	ID, Name, Scene        string
	MinX, MaxX, MinZ, MaxZ float64
	// Spawn is where who comes in stands when nobody else does; see arrival.
	Spawn Pose
	// Cabinets are the x of their middles; cabinet 1 is the first.
	Cabinets []float64
}

// Pose is where somebody stands and looks.
type Pose struct{ X, Z, Yaw float64 }

// Arcade is the hall there is.
var Arcade = Plan{
	ID: "arcade-1", Name: "Arcade 1", Scene: "arcade-1",
	MinX: -8.6, MaxX: 8.6, MinZ: -5.6, MaxZ: 5.6,
	Spawn:    Pose{0, -4.8, 0},
	Cabinets: []float64{-3.9, -1.3, 1.3, 3.9},
}

// seat is where a cabinet's 1P (0) and 2P (1) stand, turned a little to the middle of the screen.
func (p Plan) seat(cabinet, seat int) Pose {
	side := float64(2*seat - 1)
	return Pose{p.Cabinets[cabinet] + side*0.483, 4.594, -side * 10}
}

// behind is where somebody stands who got up from a seat of a cabinet: a step back from it, so that two
// who leave together do not stand in one another.
func (p Plan) behind(cabinet, seat int) Pose { return Pose{p.seat(cabinet, seat).X, 3.4, 0} }

// arrival is where somebody who comes in stands: at Spawn, or else at the nearest place in rows from
// there into the hall that others leave free. With all of them taken it is the one with the fewest there.
func (p Plan) arrival(others []*person) (best Pose) {
	fewest := math.MaxInt
	for row := range arrivalRows {
		for i := range arrivalColumns {
			// 0, 1, -1, 2, -2…
			column := (i + 1) / 2
			if i%2 == 0 {
				column = -column
			}
			at := Pose{p.Spawn.X + float64(column)*arrivalGap, p.Spawn.Z + float64(row)*arrivalGap, p.Spawn.Yaw}
			there := 0
			for _, other := range others {
				if math.Hypot(other.at.X-at.X, other.at.Z-at.Z) < arrivalRoom {
					there++
				}
			}
			if there == 0 {
				return at
			}
			if there < fewest {
				best, fewest = at, there
			}
		}
	}
	return best
}

// Tables is where cabinets get a table to play at: duo.Manager, as the hall sees it.
type Tables interface {
	// Open is a table for players of these rules, whose word goes to the observer.
	Open(rules int32, observer duo.Observer) Table
	// ClockMs is the clock of every *_server_ms.
	ClockMs() float64
}

// Table is a *duo.Table.
type Table interface {
	Invite(userID string, seat int) (ticket string)
	Begin()
	Remove(userID, code, message string)
	Close(code, message string)
}

// Deps is everything a Hall takes from outside. What is left zero is the real thing; Tables and
// Apart must be given.
type Deps struct {
	Settings Settings
	Tables   Tables
	// Apart is whom to keep apart from a player: those they have blocked and those who have
	// blocked them. It may take a while and is not asked in the loop.
	Apart func(ctx context.Context, userID string) ([]string, error)
	Now   func() time.Time
	// Hex is n random bytes nobody can guess, in lower-case hex.
	Hex func(n int) string
	// AfterFunc calls f once, d from now, and returns what stops it.
	AfterFunc func(d time.Duration, f func()) (stop func())
	// Go runs f beside the loop.
	Go   func(f func())
	Logf func(format string, args ...any)
}

func (d Deps) withDefaults() Deps {
	if d.Settings == (Settings{}) {
		d.Settings = DefaultSettings
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Hex == nil {
		d.Hex = func(n int) string {
			b := make([]byte, n)
			rand.Read(b) // never fails (crypto/rand)
			return hex.EncodeToString(b)
		}
	}
	if d.AfterFunc == nil {
		d.AfterFunc = func(wait time.Duration, f func()) func() {
			t := time.AfterFunc(wait, f)
			return func() { t.Stop() }
		}
	}
	if d.Go == nil {
		d.Go = func(f func()) { go f() }
	}
	if d.Logf == nil {
		d.Logf = log.Printf
	}
	return d
}

// refuse is a request that is refused: a notice, or for `enter` what the stream is closed with.
func refuse(code, message string) *multiplay.Error {
	return &multiplay.Error{Code: code, Message: message}
}

// pbSeat is a seat as the protocol names it.
func pbSeat(seat int) duopb.Seat { return duopb.Seat(seat + 1) }

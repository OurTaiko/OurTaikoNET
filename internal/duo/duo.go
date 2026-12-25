// Package duo is remote two-player play (遠隔ふたり): two players, each at their own machine,
// play songs together, one after another. The protocol is proto/ourtaiko/duo/v1/duo.proto,
// whose comments are the rules of its phases, rounds, matches and reconnecting.
//
// It is a program of its own (cmd/duo) beside Multi-Enso (internal/multiplay), from which it
// takes what the two share: who a player is, what a song is, and asking the site for both
// (multiplay/roomsapi). Rooms live in memory: a restart closes them, and only one instance of
// the server can run.
//
// The state machine (manager.go, room.go, play.go) does no I/O. Time, timers, randomness and
// the song catalog come in through Deps, connections are Conns. One mutex, the Manager's,
// guards the manager and every room, and nothing that can wait is done while it is held: the
// catalog is asked outside it, and a Conn's Send only puts the message in that connection's
// queue.
//
// room.go and play.go are one room of one or two seats: from the picking of a song to its
// result, for as many songs as they like. Who sits there, whose turn it is and what becomes of
// the room when one goes is its host's: pairs.go for two who found one another by a number or
// a quick match, which is all the service Duo knows of; table.go for seats that somebody else
// gives and an Observer watches, which is how world mode's cabinets (internal/world) play.
//
// streams.go carries a player's messages between their stream and their room, conn.go is the
// room's side of it, and server.go the gRPC service Duo around them.
package duo

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log"
	mathrand "math/rand/v2"
	"time"

	pb "ourtaiko.dev/net/internal/duo/duopb"
	"ourtaiko.dev/net/internal/multiplay"
)

// Protocol is the newest version of the protocol this server speaks, MinProtocol the oldest.
const (
	Protocol    = 1
	MinProtocol = 1
)

const (
	// MaxRooms is the most rooms of pairs open at once. Twice as many, with both players sending
	// 9000 batches (the most a dense song of five minutes makes), took 550 MB of the process at
	// its peak: these fit in the 512 MiB the container has (deploy/compose.production.yml). One
	// room takes 14 MB if both do all they can to fill it (TestWhatARoomTakesAtTheMost).
	MaxRooms = 150
	// lookupTimeout bounds one question to the catalog.
	lookupTimeout = 10 * time.Second

	// Of one player and match. maxInputs is what the game's own recording holds
	// (PlayRecord.MaxInputs); maxBatches lets a game send 36 a second for the longest play:
	// one for each strike of 25 a second without a pause, and the 10 a second that only say
	// how far it is. Together they take 2 MB at the most (Recording).
	maxInputs  = 100_000
	maxBatches = 65_536
	// Of one batch.
	maxBatchInputs = 256
	// The furthest chart time, as PlayRecord.MaxTimeMs.
	maxTimeMs = 86_400_000
	// The most notes ランダム can have flipped, as PlayRecord.MaxFlipped.
	maxFlipped = 100_000
	// The longest hash, digest or name a client may send.
	maxNameBytes = 128
)

// Timings are how long a room waits in each phase.
type Timings struct {
	// A room in which nobody does anything while it is somebody's turn (WAITING, SELECT, SETUP,
	// RESULT) is closed after this long.
	Idle time.Duration
	// Everyone must have loaded the song in this time.
	Loading time.Duration
	// Everyone must have answered start_play in this time. Song time 0 is StartSpare and the
	// longest of their leads after it.
	StartAnswer time.Duration
	StartSpare  time.Duration
	// The longest lead a client is given.
	MaxLead time.Duration
	// A dropped player keeps their place this long.
	ReconnectGrace time.Duration
	// No play is longer than this; who has not finished by then has left it.
	MaxPlay time.Duration
}

// DefaultTimings are the timings of the production server.
var DefaultTimings = Timings{
	Idle:           10 * time.Minute,
	Loading:        2 * time.Minute,
	StartAnswer:    3 * time.Second,
	StartSpare:     500 * time.Millisecond,
	MaxLead:        30 * time.Second,
	ReconnectGrace: 15 * time.Second,
	MaxPlay:        30 * time.Minute,
}

// Catalog is the site's songs, as this service needs them: the playable chart chartID of
// source, multiplay.ErrChartNotFound when there is none. It may take a while and is never
// asked with the manager's mutex held.
type Catalog interface {
	Get(ctx context.Context, source, chartID string) (*multiplay.Song, error)
}

// Deps is everything a Manager and its rooms take from outside. NewManager fills what is left
// zero with the real thing; tests give a clock of their own.
type Deps struct {
	Catalog Catalog
	Timings Timings
	// Now is the wall clock; its monotonic reading, counted from the manager's making, is the
	// clock both games measure themselves against (ClockPong).
	Now func() time.Time
	// Intn is a random number in [0, n), for room numbers and stage seeds.
	Intn func(n int) int
	// Hex is n random bytes nobody can guess, in lower-case hex: match ids and resume tokens.
	Hex func(n int) string
	// AfterFunc calls f once, d from now, without the manager's mutex held (f takes it), and
	// returns what stops it. A timer stopped too late does no harm: what it calls checks.
	AfterFunc func(d time.Duration, f func()) (stop func())
	// Go runs f without the manager's mutex held; the server starts a goroutine.
	Go   func(f func())
	Logf func(format string, args ...any)
	// AnyDigest lets an audio hash or chart digest of "*" agree with any other: a pretended
	// player (tools/duo-smoke) parses no chart. For local development only.
	AnyDigest bool
}

func (d Deps) withDefaults() Deps {
	if d.Timings == (Timings{}) {
		d.Timings = DefaultTimings
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Intn == nil {
		d.Intn = mathrand.IntN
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

// agree says whether two hashes of the same thing are the same.
func (d Deps) agree(a, b string) bool {
	return a == b || d.AnyDigest && (a == "*" || b == "*")
}

// Conn is one player's connection, as a room sees it. Its methods return at once and may be
// called with the manager's mutex held.
type Conn interface {
	// Send queues a message for the player.
	Send(*pb.ServerMessage)
	// Replay queues the batches of a play after number have.
	Replay(of Recording, have uint32)
	// Close sends `closed` and ends the stream. Nothing is sent after it.
	Close(code, message string)
}

// refuse is a join that is refused: the stream ends with `closed` and this code.
func refuse(code, message string) error { return &multiplay.Error{Code: code, Message: message} }

// broken is a message no correct client sends: the stream ends with `closed` PROTOCOL_ERROR.
func broken(message string) error { return refuse("PROTOCOL_ERROR", message) }

package duo

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	pb "ourtaiko.dev/net/internal/duo/duopb"
	"ourtaiko.dev/net/internal/multiplay"
)

// What the tests of the rooms are built from: a clock the test moves (fakeClock), a catalog of
// two songs, connections that keep what they were sent (fakeConn), and a manager on all of them
// (world). Nothing here waits or runs by itself.

type fakeTimer struct {
	when time.Time
	f    func()
}

// fakeClock is the time of a test and the timers set on it.
type fakeClock struct {
	now    time.Time
	timers []*fakeTimer
}

func (c *fakeClock) AfterFunc(d time.Duration, f func()) func() {
	t := &fakeTimer{c.now.Add(d), f}
	c.timers = append(c.timers, t)
	return func() { c.timers = slices.DeleteFunc(c.timers, func(x *fakeTimer) bool { return x == t }) }
}

// next takes the earliest timer due by until, moving the clock to its time.
func (c *fakeClock) next(until time.Time) *fakeTimer {
	slices.SortStableFunc(c.timers, func(a, b *fakeTimer) int { return a.when.Compare(b.when) })
	if len(c.timers) == 0 || c.timers[0].when.After(until) {
		c.now = until
		return nil
	}
	t := c.timers[0]
	c.timers = c.timers[1:]
	c.now = t.when
	return t
}

var (
	songA = &multiplay.Song{Source: "fanmade", ChartID: strings.Repeat("a", 32), Title: "Alpha", ChartJSON: []byte(`{"title":"Alpha"}`)}
	songB = &multiplay.Song{Source: "official", ChartID: strings.Repeat("b", 32), Title: "Beta", ChartJSON: []byte(`{"title":"Beta"}`)}
)

// twoSongs is a catalog; err, when set, is what it answers instead.
type twoSongs struct{ err error }

func (c *twoSongs) Get(ctx context.Context, source, chartID string) (*multiplay.Song, error) {
	if c.err != nil {
		return nil, c.err
	}
	for _, s := range []*multiplay.Song{songA, songB} {
		if s.Source == source && s.ChartID == chartID {
			return s, nil
		}
	}
	return nil, multiplay.ErrChartNotFound
}

// fakeConn keeps what a player was sent.
type fakeConn struct {
	messages []*pb.ServerMessage
	closed   *pb.Closed
}

func (c *fakeConn) Send(m *pb.ServerMessage) {
	if c.closed == nil {
		// As it was when it was sent: rooms may go on changing what they pointed at.
		c.messages = append(c.messages, proto.Clone(m).(*pb.ServerMessage))
	}
}

func (c *fakeConn) Replay(of Recording, have uint32) {
	for n := have + 1; n <= of.last(); n++ {
		c.Send(inputs(of.batch(n)))
	}
}

func (c *fakeConn) Close(code, message string) {
	if c.closed == nil {
		c.closed = &pb.Closed{Code: code, Message: message}
	}
}

// each is what get finds in the messages, in order.
func each[T any](c *fakeConn, get func(*pb.ServerMessage) *T) (out []*T) {
	for _, m := range c.messages {
		if x := get(m); x != nil {
			out = append(out, x)
		}
	}
	return out
}

func last[T any](c *fakeConn, get func(*pb.ServerMessage) *T) *T {
	if all := each(c, get); len(all) > 0 {
		return all[len(all)-1]
	}
	return nil
}

func (c *fakeConn) notices() (codes []string) {
	for _, n := range each(c, (*pb.ServerMessage).GetNotice) {
		codes = append(codes, n.Code)
	}
	return codes
}

// got are the numbers of the partner's batches the player was sent.
func (c *fakeConn) got() (numbers []uint32) {
	for _, b := range each(c, (*pb.ServerMessage).GetInputs) {
		numbers = append(numbers, b.Batch)
	}
	return numbers
}

// user is one player of a test: their place, and the connection they have now.
type user struct {
	w     *world
	n     int
	place *Place
	conn  *fakeConn
}

type world struct {
	t       *testing.T
	clock   *fakeClock
	catalog *twoSongs
	m       *Manager
	// hold keeps what the rooms start in the background (Deps.Go) until settle.
	hold    bool
	log     []string
	pending []func()
	ids     int
	seeds   int
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, clock: &fakeClock{now: time.UnixMilli(1_800_000_000_000)}, catalog: &twoSongs{}}
	w.m = NewManager(Deps{
		Catalog: w.catalog, Now: func() time.Time { return w.clock.now }, AfterFunc: w.clock.AfterFunc,
		// Room numbers come one after another: 10001, 10002, … Stage seeds do too, on a count of
		// their own: 1, 2, …
		Intn: func(n int) int {
			if n == math.MaxUint32 {
				w.seeds++
				return w.seeds - 1
			}
			w.ids++
			return w.ids
		},
		Go:   func(f func()) { w.pending = append(w.pending, f) },
		Logf: func(format string, args ...any) { w.log = append(w.log, fmt.Sprintf(format, args...)) },
	})
	return w
}

func (w *world) settle() {
	for len(w.pending) > 0 {
		f := w.pending[0]
		w.pending = w.pending[1:]
		f()
	}
}

func (w *world) advance(d time.Duration) {
	until := w.clock.now.Add(d)
	for {
		t := w.clock.next(until)
		if t == nil {
			return
		}
		t.f()
	}
}

func account(n int) multiplay.Player {
	return multiplay.Player{UserID: strings.Repeat(string(rune('0'+n)), 32), Nickname: "P" + string(rune('0'+n))}
}

func quick() *pb.Join {
	return &pb.Join{Target: &pb.Join_QuickMatch{QuickMatch: &pb.QuickMatch{}}, Protocol: 1, Rules: 1}
}
func private() *pb.Join {
	return &pb.Join{Target: &pb.Join_CreatePrivate{CreatePrivate: &pb.CreatePrivate{}}, Protocol: 1, Rules: 1}
}
func byCode(code string) *pb.Join {
	return &pb.Join{Target: &pb.Join_RoomCode{RoomCode: code}, Protocol: 1, Rules: 1}
}

// join gives player n a place and fails the test when it is refused.
func (w *world) join(n int, join *pb.Join) *user {
	w.t.Helper()
	conn := &fakeConn{}
	place, err := w.m.Join(account(n), join, conn)
	if err != nil {
		w.t.Fatalf("player %d could not join: %v", n, err)
	}
	return &user{w, n, place, conn}
}

// refused checks that a join, or a message, is refused with the code.
func (w *world) refused(err error, code string) {
	w.t.Helper()
	var e *multiplay.Error
	if !errors.As(err, &e) || e.Code != code {
		w.t.Fatalf("got %v, want a refusal with code %s", err, code)
	}
}

func (w *world) refusedJoin(n int, join *pb.Join, code string) {
	w.t.Helper()
	_, err := w.m.Join(account(n), join, &fakeConn{})
	w.refused(err, code)
}

// room is the last snapshot the player was sent.
func (u *user) room() *pb.Room { return last(u.conn, (*pb.ServerMessage).GetRoom) }

func (u *user) welcome() *pb.Welcome { return last(u.conn, (*pb.ServerMessage).GetWelcome) }

func (u *user) me() *pb.Member {
	for _, m := range u.room().GetMembers() {
		if m.UserId == account(u.n).UserID {
			return m
		}
	}
	return nil
}

func (u *user) closedWith(code string) {
	u.w.t.Helper()
	if u.conn.closed.GetCode() != code {
		u.w.t.Fatalf("player %d's stream was closed with %v, want %q", u.n, u.conn.closed, code)
	}
}

func (u *user) phase(want pb.Phase) {
	u.w.t.Helper()
	if got := u.room().GetPhase(); got != want {
		u.w.t.Fatalf("player %d sees %v, want %v", u.n, got, want)
	}
}

func (u *user) say(kind any) {
	u.w.t.Helper()
	if err := u.try(kind); err != nil {
		u.w.t.Fatalf("player %d's %T was refused: %v", u.n, kind, err)
	}
}

// try sends one message, given by what it holds.
func (u *user) try(kind any) error {
	err := u.place.Handle(message(kind))
	if !u.w.hold {
		u.w.settle()
	}
	return err
}

func message(kind any) *pb.ClientMessage {
	m := &pb.ClientMessage{}
	switch k := kind.(type) {
	case *pb.Join:
		m.Kind = &pb.ClientMessage_Join{Join: k}
	case *pb.Leave:
		m.Kind = &pb.ClientMessage_Leave{Leave: k}
	case *pb.PickSong:
		m.Kind = &pb.ClientMessage_PickSong{PickSong: k}
	case *pb.UnpickSong:
		m.Kind = &pb.ClientMessage_UnpickSong{UnpickSong: k}
	case *pb.SetSetup:
		m.Kind = &pb.ClientMessage_SetSetup{SetSetup: k}
	case *pb.Prepared:
		m.Kind = &pb.ClientMessage_Prepared{Prepared: k}
	case *pb.Loaded:
		m.Kind = &pb.ClientMessage_Loaded{Loaded: k}
	case *pb.StartAnswer:
		m.Kind = &pb.ClientMessage_StartAnswer{StartAnswer: k}
	case *pb.InputBatch:
		m.Kind = &pb.ClientMessage_Inputs{Inputs: k}
	case *pb.FinishPlay:
		m.Kind = &pb.ClientMessage_Finish{Finish: k}
	case *pb.AbandonPlay:
		m.Kind = &pb.ClientMessage_Abandon{Abandon: k}
	case *pb.Again:
		m.Kind = &pb.ClientMessage_Again{Again: k}
	case *pb.ClockPing:
		m.Kind = &pb.ClientMessage_Clock{Clock: k}
	}
	return m
}

func setup(course string) *pb.Setup {
	return &pb.Setup{Course: course, Side: "single", DifficultyId: 7, ChartHash: "v2:" + course, Level: 9, Speed: 10}
}

func pick(round int32, s *multiplay.Song) *pb.PickSong {
	return &pb.PickSong{Round: round, Source: s.Source, ChartId: s.ChartID}
}
func readied(round int32) *pb.SetSetup {
	return &pb.SetSetup{Round: round, Setup: setup("Oni"), Ready: true}
}
func preparedFor(round int32) *pb.Prepared {
	return &pb.Prepared{Round: round, Ok: true, AudioHash: "sound", Flipped: []int32{1, 4}}
}
func loadedFor(round int32) *pb.Loaded {
	return &pb.Loaded{Round: round, Ok: true, Digest_1P: "one", Digest_2P: "two", LeadMs: 1500}
}

// batch is number n of a play: one strike at n*100 ms.
func batch(match string, n uint32) *pb.InputBatch {
	ms := float64(n) * 100
	return &pb.InputBatch{MatchId: match, Batch: n, TimesMs: []float64{ms}, Types: []byte{byte(n % 4)}, ProgressMs: ms}
}
func finished(match string, lastBatch uint32) *pb.FinishPlay {
	return &pb.FinishPlay{MatchId: match, LastBatch: lastBatch, FinalMs: 9000, Stats: &pb.PlayStats{Score: int32(lastBatch) * 1000, Good: int32(lastBatch), Gauge: 1}}
}

// pair is a private room of players 1 and 2, choosing.
func (w *world) pair() (a, b *user) {
	w.t.Helper()
	a = w.join(1, private())
	return a, w.join(2, byCode(a.room().Code))
}

// ready takes two in SELECT to LOADING: whose turn it is picks Alpha, and both are ready.
func (w *world) ready(a, b *user) (round int32) {
	w.t.Helper()
	chooser := a
	if a.room().Chooser != a.welcome().Seat {
		chooser = b
	}
	chooser.say(pick(a.room().Round, songA))
	round = a.room().Round
	a.say(readied(round))
	b.say(readied(round))
	a.phase(pb.Phase_LOADING)
	return round
}

// loaded goes on to STARTING.
func (w *world) loaded(a, b *user) (round int32, match string) {
	w.t.Helper()
	round = w.ready(a, b)
	for _, u := range []*user{a, b} {
		u.say(preparedFor(round))
	}
	for _, u := range []*user{a, b} {
		u.say(loadedFor(round))
	}
	a.phase(pb.Phase_STARTING)
	return round, a.room().MatchId
}

// playing goes on to PLAYING.
func (w *world) playing(a, b *user) (match string) {
	w.t.Helper()
	round, match := w.loaded(a, b)
	for _, u := range []*user{a, b} {
		u.say(&pb.StartAnswer{Round: round, MatchId: match, Ok: true})
	}
	a.phase(pb.Phase_PLAYING)
	return match
}

// drop loses the player's connection.
func (u *user) drop() { u.place.Disconnected() }

// back returns on a new connection, with the partner's batches up to have of the match.
func (u *user) back(match string, have uint32) {
	u.w.t.Helper()
	token := u.welcome().ResumeToken
	next := u.w.join(u.n, &pb.Join{Target: &pb.Join_Resume{Resume: &pb.Resume{Token: token, MatchId: match, HaveBatch: have}}})
	u.place, u.conn = next.place, next.conn
}

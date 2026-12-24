package duo

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	pb "ourtaiko.dev/net/internal/duo/duopb"
	"ourtaiko.dev/net/internal/multiplay"
)

// The gRPC service, from real clients over loopback connections, on the real clock.

var (
	aliceToken = strings.Repeat("1", 64)
	bobToken   = strings.Repeat("2", 64)
	downToken  = strings.Repeat("d", 64)
	alice      = multiplay.Player{UserID: strings.Repeat("a", 32), Nickname: "Alice"}
	bob        = multiplay.Player{UserID: strings.Repeat("b", 32), Nickname: "Bob"}
)

// testAccounts answers for two sessions; downToken finds the account center down.
func testAccounts(ctx context.Context, token string) (multiplay.Player, error) {
	switch token {
	case aliceToken:
		return alice, nil
	case bobToken:
		return bob, nil
	case downToken:
		return multiplay.Player{}, errors.New("connection refused")
	}
	return multiplay.Player{}, multiplay.ErrUnauthenticated
}

func startServer(t *testing.T, change func(*ServerConfig)) *Server {
	t.Helper()
	timings := DefaultTimings
	timings.ReconnectGrace = 3 * time.Second
	cfg := ServerConfig{Catalog: &twoSongs{}, Authenticate: testAccounts, Timings: timings, Logf: func(string, ...any) {}}
	if change != nil {
		change(&cfg)
	}
	s := NewServer(cfg)
	if err := s.Start("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	return s
}

// client is a player's stream: it collects what the server sends and waits for the message a
// test is after.
type client struct {
	t       *testing.T
	stream  pb.Duo_ConnectClient
	cancel  context.CancelFunc
	mu      sync.Mutex
	inbox   []*pb.ServerMessage
	over    bool
	err     error
	changed chan struct{}
}

func connect(t *testing.T, s *Server, token string) *client {
	t.Helper()
	return dial(t, s.Addr().String(), token)
}

func dial(t *testing.T, addr, token string) *client {
	t.Helper()
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if token != "" {
		ctx = metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
	}
	stream, err := pb.NewDuoClient(conn).Connect(ctx)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	c := &client{t: t, stream: stream, cancel: cancel, changed: make(chan struct{}, 1)}
	t.Cleanup(func() {
		cancel()
		conn.Close()
	})
	go func() {
		for {
			m, err := stream.Recv()
			c.mu.Lock()
			if err != nil {
				c.over = true
				if err != io.EOF {
					c.err = err
				}
			} else {
				c.inbox = append(c.inbox, m)
			}
			c.mu.Unlock()
			select {
			case c.changed <- struct{}{}:
			default:
			}
			if err != nil {
				return
			}
		}
	}()
	return c
}

func (c *client) say(kinds ...any) {
	c.t.Helper()
	for _, kind := range kinds {
		if err := c.stream.Send(message(kind)); err != nil {
			c.t.Fatalf("send: %v", err)
		}
	}
}

// wait looks at the inbox again and again, with its lock held, until done is content.
func (c *client) wait(what string, done func() bool) {
	c.t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		c.mu.Lock()
		ok, over, err := done(), c.over, c.err
		c.mu.Unlock()
		if ok {
			return
		}
		if over {
			c.t.Fatalf("the stream ended (%v) before %s", err, what)
		}
		select {
		case <-c.changed:
		case <-deadline:
			c.t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// next waits for a message the test accepts and takes it, and all before it, from the inbox.
func (c *client) next(what string, accept func(*pb.ServerMessage) bool) (found *pb.ServerMessage) {
	c.t.Helper()
	c.wait(what, func() bool {
		i := slices.IndexFunc(c.inbox, accept)
		if i >= 0 {
			found = c.inbox[i]
			c.inbox = c.inbox[i+1:]
		}
		return i >= 0
	})
	return found
}

func (c *client) welcome() *pb.Welcome {
	c.t.Helper()
	return c.next("welcome", func(m *pb.ServerMessage) bool { return m.GetWelcome() != nil }).GetWelcome()
}

func (c *client) phase(p pb.Phase) *pb.Room {
	c.t.Helper()
	return c.next("the room in "+p.String(), func(m *pb.ServerMessage) bool { return m.GetRoom() != nil && m.GetRoom().Phase == p }).GetRoom()
}

// batches waits for the partner's batches first to last, each once and in order.
func (c *client) batches(first, last uint32) {
	c.t.Helper()
	for n := first; n <= last; n++ {
		m := c.next("a batch", func(m *pb.ServerMessage) bool { return m.GetInputs() != nil })
		if m.GetInputs().Batch != n {
			c.t.Fatalf("batch %d came, want %d", m.GetInputs().Batch, n)
		}
	}
}

func (c *client) finished() error {
	c.t.Helper()
	c.wait("its end", func() bool { return c.over })
	return c.err
}

func (c *client) refusedWith(code codes.Code, message string) {
	c.t.Helper()
	err := c.finished()
	if st, _ := status.FromError(err); err == nil || st.Code() != code || !strings.Contains(st.Message(), message) {
		c.t.Fatalf("the stream ended with %v, want %v %s", err, code, message)
	}
}

func (c *client) closedWith(code string) {
	c.t.Helper()
	m := c.next("closed "+code, func(m *pb.ServerMessage) bool { return m.GetClosed() != nil })
	if m.GetClosed().Code != code {
		c.t.Fatalf("closed with %v, want %s", m.GetClosed(), code)
	}
	if err := c.finished(); err != nil {
		c.t.Fatalf("after closed %s the stream ended with %v", code, err)
	}
}

func resume(token, match string, have uint32) *pb.Join {
	return &pb.Join{Target: &pb.Join_Resume{Resume: &pb.Resume{Token: token, MatchId: match, HaveBatch: have}}}
}

// play2 brings Alice and Bob from SELECT to PLAYING.
func play2(a, b *client, chooser *client, round int32) (match string) {
	a.t.Helper()
	chooser.say(pick(round, songA))
	round = a.phase(pb.Phase_SETUP).Round
	b.phase(pb.Phase_SETUP)
	a.say(readied(round))
	b.say(readied(round))
	for _, c := range []*client{a, b} {
		c.phase(pb.Phase_LOADING)
		c.say(preparedFor(round))
	}
	for _, c := range []*client{a, b} {
		c.next("both prepared", func(m *pb.ServerMessage) bool {
			r := m.GetRoom()
			return r != nil && r.Members[0].Prepared && r.Members[1].Prepared
		})
		c.say(loadedFor(round))
	}
	for _, c := range []*client{a, b} {
		start := c.next("start_play", func(m *pb.ServerMessage) bool { return m.GetStartPlay() != nil }).GetStartPlay()
		match = start.MatchId
		c.say(&pb.StartAnswer{Round: round, MatchId: match, Ok: true})
	}
	a.phase(pb.Phase_PLAYING)
	b.phase(pb.Phase_PLAYING)
	return match
}

func TestWhoMayConnect(t *testing.T) {
	s := startServer(t, func(c *ServerConfig) { c.JoinTimeout = 100 * time.Millisecond })
	connect(t, s, "").refusedWith(codes.Unauthenticated, "AUTH_REQUIRED")
	connect(t, s, strings.Repeat("9", 64)).refusedWith(codes.Unauthenticated, "AUTH_REQUIRED")
	connect(t, s, downToken).refusedWith(codes.Unavailable, "AUTH_UNAVAILABLE")
	early := connect(t, s, aliceToken)
	early.say(&pb.ClockPing{Id: 1})
	early.refusedWith(codes.FailedPrecondition, "join")
	connect(t, s, aliceToken).refusedWith(codes.DeadlineExceeded, "join")
	refused := connect(t, s, aliceToken)
	refused.say(byCode("12345"))
	refused.closedWith("ROOM_NOT_FOUND")
	seated := connect(t, s, aliceToken)
	seated.say(withTicket("0123"))
	seated.closedWith("PROTOCOL_ERROR")
	twice := connect(t, s, aliceToken)
	twice.say(private(), private())
	twice.closedWith("PROTOCOL_ERROR")
}

func TestASilentLineIsEnded(t *testing.T) {
	s := startServer(t, func(c *ServerConfig) { c.SilenceTimeout = 200 * time.Millisecond })
	a := connect(t, s, aliceToken)
	a.say(private())
	token := a.welcome().ResumeToken
	for i := range uint32(6) {
		time.Sleep(60 * time.Millisecond)
		a.say(&pb.ClockPing{Id: i + 1})
	}
	a.next("the last answer", func(m *pb.ServerMessage) bool { return m.GetClock().GetId() == 6 })
	a.refusedWith(codes.DeadlineExceeded, "SILENT")
	back := connect(t, s, aliceToken)
	back.say(resume(token, "", 0))
	back.phase(pb.Phase_WAITING)
}

func TestTheClockIsAnsweredWhileTheRoomIsBusy(t *testing.T) {
	s := startServer(t, nil)
	a := connect(t, s, aliceToken)
	a.say(private())
	a.welcome()
	a.phase(pb.Phase_WAITING)
	// Nothing about the clock takes the rooms' mutex.
	s.manager.mu.Lock()
	defer s.manager.mu.Unlock()
	before := -1.0
	for i := range uint32(5) {
		a.say(&pb.ClockPing{Id: i + 1})
		pong := a.next("the answer", func(m *pb.ServerMessage) bool { return m.GetClock() != nil }).GetClock()
		if pong.Id != i+1 || pong.ServerMs < before {
			t.Fatalf("%v after %v ms", pong, before)
		}
		before = pong.ServerMs
	}
}

// Answers to the clock overtake what is queued, and are stamped as they are written.
func TestTheClockOvertakesTheQueue(t *testing.T) {
	c := newStreamConn()
	c.Send(&pb.ServerMessage{Kind: &pb.ServerMessage_Notice{Notice: &pb.Notice{Code: "X"}}})
	c.pong(7)
	c.Close("LEFT", "")
	c.Send(&pb.ServerMessage{})
	c.pong(8)
	clock := func() float64 { return 42 }
	if m := c.next(clock).GetClock(); m.GetId() != 7 || m.ServerMs != 42 {
		t.Fatalf("%v", m)
	}
	if c.next(clock).GetNotice() == nil || c.next(clock).GetClosed() == nil || c.next(clock) != nil {
		t.Fatal("the rest came otherwise")
	}
}

func TestAPlayerWhoDoesNotReadIsDropped(t *testing.T) {
	small := inputs(batch("m", 1))
	big := &pb.ServerMessage{Kind: &pb.ServerMessage_Room{Room: &pb.Room{Song: &pb.Song{ChartJson: make([]byte, 1<<20)}}}}
	for name, m := range map[string]*pb.ServerMessage{"small": small, "big": big, "empty": {}} {
		c := newStreamConn()
		fits := maxQueueBytes / cost(m)
		for range fits {
			c.Send(m)
		}
		if ended, _, _ := c.state(); ended {
			t.Fatalf("%s: dropped within the limit", name)
		}
		// What is written makes room.
		c.next(nil)
		c.Send(m)
		if ended, _, _ := c.state(); ended {
			t.Fatalf("%s: what was written still counts", name)
		}
		c.Send(m)
		if ended, _, slow := c.state(); !ended || !slow || c.queue != nil {
			t.Fatalf("%s: the queue grows without end", name)
		}
		<-c.overflow
	}
}

// A player who comes back to the fullest play there can be gets all of it, in order, and what
// happens until then, over a line that takes a minute for it.
func TestTheLongestPlayIsReplayedWhole(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	match := w.playing(a, b)
	a.say(batch(match, 1))
	token := b.welcome().ResumeToken
	b.drop()
	a.conn.closed = &pb.Closed{} // keep nothing
	n, sent := uint32(1), 1
	full := func() *pb.InputBatch {
		n++
		// As many strikes as a play may hold, spread over its batches.
		out := &pb.InputBatch{MatchId: match, Batch: n, ProgressMs: float64(n) * 100}
		for ; sent < int(n)*maxInputs/maxBatches; sent++ {
			out.TimesMs, out.Types = append(out.TimesMs, float64(sent)), append(out.Types, byte(sent%4))
		}
		return out
	}
	const live = 60 * 30
	for n < maxBatches-live {
		a.say(full())
	}
	c := newStreamConn()
	place, err := w.m.Join(account(2), resume(token, match, 1), c)
	if err != nil {
		t.Fatal(err)
	}
	// Meanwhile the partner plays on, and so does the player.
	for i := range uint32(live) {
		a.say(full())
		if err = place.Handle(message(batch(match, i+1))); err != nil {
			t.Fatal(err)
		}
	}
	if ended, _, _ := c.state(); ended {
		t.Fatal("dropped")
	}
	t.Logf("%d of %d bytes waiting", c.bytes, maxQueueBytes)
	next, strikes := uint32(2), 1
	for next <= maxBatches {
		if in := c.next(nil).GetInputs(); in != nil {
			if in.Batch != next || in.MatchId != match || in.ProgressMs != float64(next)*100 || len(in.TimesMs) != len(in.Types) {
				t.Fatalf("%v instead of %d", in, next)
			}
			for i, ms := range in.TimesMs {
				if ms != float64(strikes) || in.Types[i] != byte(strikes%4) {
					t.Fatalf("strike %d is %v", strikes, ms)
				}
				strikes++
			}
			next++
		}
	}
	if strikes != maxInputs {
		t.Fatalf("%d strikes", strikes)
	}
}

// The most a room can hold, with both players sending all they may and reading nothing: two
// plays, two old ones still to be replayed, and two full queues.
func TestWhatARoomTakesAtTheMost(t *testing.T) {
	heap := func() int {
		var m runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m)
		return int(m.HeapAlloc)
	}
	w := newWorld(t)
	a, b := w.pair()
	for _, u := range []*user{a, b} {
		u.conn.closed = &pb.Closed{}
	}
	before := heap()
	fill := func(p *play) {
		*p = play{}
		for n := uint32(1); n <= maxBatches; n++ {
			in := batch("m", n)
			if len(p.types) == maxInputs {
				in.TimesMs, in.Types = nil, nil
			} else if n <= maxInputs-maxBatches {
				in.TimesMs, in.Types = append(in.TimesMs, 1), append(in.Types, 1)
			}
			p.add(in)
		}
	}
	var conns []*streamConn
	for _, u := range []*user{a, b} {
		fill(&u.place.self.play)
		c := newStreamConn()
		c.Replay(u.place.self.play.Recording, 0)
		for n := uint32(1); ; n++ {
			// Not shared with anything, as after the next song began.
			m := inputs(batch(strings.Repeat("m", 32), n))
			if c.bytes+cost(m) > maxQueueBytes {
				break
			}
			c.Send(m)
		}
		conns = append(conns, c)
		fill(&u.place.self.play)
	}
	took := heap() - before
	t.Logf("%.1f MB", float64(took)/(1<<20))
	if took > 16<<20 {
		t.Fatalf("a room takes %d bytes", took)
	}
	runtime.KeepAlive(conns)
	runtime.KeepAlive(w)
}

// A player told that the room is closed, who reads nothing but goes on pinging, does not keep
// the stream.
func TestAClosedStreamNobodyReadsIsEnded(t *testing.T) {
	s := startServer(t, func(c *ServerConfig) { c.CloseTimeout = 100 * time.Millisecond })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stream := &deafStream{ctx: ctx}
	over := make(chan error, 1)
	go func() { over <- s.Connect(stream) }()
	select {
	case err := <-over:
		if status.Code(err) != codes.ResourceExhausted {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the stream is still open")
	}
}

// deafStream is the stream of a player who joins, leaves and pings, and whose receive window
// is full from the start.
type deafStream struct {
	pb.Duo_ConnectServer
	ctx  context.Context
	said int
}

func (d *deafStream) Context() context.Context {
	return metadata.NewIncomingContext(d.ctx, metadata.Pairs("authorization", "Bearer "+aliceToken))
}

func (d *deafStream) Send(*pb.ServerMessage) error {
	<-d.ctx.Done()
	return d.ctx.Err()
}

func (d *deafStream) Recv() (*pb.ClientMessage, error) {
	d.said++
	switch d.said {
	case 1:
		return message(private()), nil
	case 2:
		return message(&pb.Leave{}), nil
	}
	time.Sleep(10 * time.Millisecond)
	return message(&pb.ClockPing{}), d.ctx.Err()
}

func TestThePacerSlowsAFloodDown(t *testing.T) {
	now := time.Now()
	p := pacer{rate: 10, tokens: 20, last: now}
	for range 20 {
		if p.take(now) != 0 {
			t.Fatal("a burst was held back")
		}
	}
	if wait := p.take(now); wait != 100*time.Millisecond {
		t.Fatalf("waits %v", wait)
	}
	if wait := p.take(now.Add(time.Second)); wait != 0 {
		t.Fatalf("waits %v", wait)
	}
}

// Two songs over real lines that break: in the middle of a play, at its end, and between a
// finish and its acknowledgement.
func TestTwoSongsOverLinesThatBreak(t *testing.T) {
	s := startServer(t, nil)
	a := connect(t, s, aliceToken)
	a.say(private())
	aToken := a.welcome().ResumeToken
	code := a.phase(pb.Phase_WAITING).Code
	b := connect(t, s, bobToken)
	b.say(byCode(code))
	bToken := b.welcome().ResumeToken
	a.phase(pb.Phase_SELECT)
	b.phase(pb.Phase_SELECT)

	match := play2(a, b, a, 1)
	// Out of order and twice over a line that works.
	a.say(batch(match, 1), batch(match, 3), batch(match, 2), batch(match, 2), batch(match, 3))
	b.batches(1, 3)
	b.say(batch(match, 1))
	a.batches(1, 1)

	// Bob's line breaks without a word while Alice plays on.
	b.cancel()
	a.next("Bob being away", func(m *pb.ServerMessage) bool { return m.GetRoom() != nil && !m.GetRoom().Members[1].Connected })
	a.say(batch(match, 4), batch(match, 5))
	b = connect(t, s, bobToken)
	b.say(resume(bToken, match, 3))
	if w := b.welcome(); w.AckedBatch != 1 || w.Seat != pb.Seat_SEAT_2P {
		t.Fatalf("%v", w)
	}
	b.batches(4, 5)
	b.phase(pb.Phase_PLAYING)
	b.say(batch(match, 2), finished(match, 2))
	a.batches(2, 2)
	a.next("Bob's end", func(m *pb.ServerMessage) bool { return m.GetPartnerFinish().GetLastBatch() == 2 })

	// Alice's line breaks as the song ends: her last batch and end arrive over the next one,
	// which she opens before the server has noticed (the old one is replaced).
	old := a
	a = connect(t, s, aliceToken)
	a.say(resume(aToken, match, 2))
	old.closedWith("REPLACED")
	if w := a.welcome(); w.AckedBatch != 5 {
		t.Fatalf("%v", w)
	}
	a.say(finished(match, 6), batch(match, 6), finished(match, 6))
	b.batches(6, 6)
	b.next("Alice's end", func(m *pb.ServerMessage) bool { return m.GetPartnerFinish().GetStats().GetScore() == 6000 })
	// The end was sent twice, and both are answered.
	for range 2 {
		a.next("finish_ack", func(m *pb.ServerMessage) bool { return m.GetFinishAck().GetMatchId() == match })
	}
	b.phase(pb.Phase_RESULT)

	// Again after a line lost in RESULT.
	a.cancel()
	a = connect(t, s, aliceToken)
	a.say(resume(aToken, match, 2), finished(match, 6))
	round := a.phase(pb.Phase_RESULT).Round
	a.next("finish_ack", func(m *pb.ServerMessage) bool { return m.GetFinishAck() != nil })
	a.say(&pb.Again{Round: round, Ready: true})
	b.say(&pb.Again{Round: round, Ready: true})
	if r := a.phase(pb.Phase_SELECT); r.Chooser != pb.Seat_SEAT_2P || r.Completed != 1 {
		t.Fatalf("%v", r)
	}
	b.phase(pb.Phase_SELECT)
	if second := play2(a, b, b, round); second == match {
		t.Fatal("the match id was used again")
	}
	b.say(&pb.Leave{})
	b.closedWith("LEFT")
	a.next("Bob having left", func(m *pb.ServerMessage) bool { return m.GetRoom() != nil && m.GetRoom().Members[1].LeftPlay })
}

func TestStoppingTellsThePlayers(t *testing.T) {
	s := startServer(t, nil)
	a := connect(t, s, aliceToken)
	a.say(private())
	a.phase(pb.Phase_WAITING)
	s.Stop()
	a.closedWith("DRAINING")
}

func TestTheAdminAddressDrainsAndCallsItOff(t *testing.T) {
	s := startServer(t, nil)
	admin := httptest.NewServer(s.AdminHandler())
	t.Cleanup(admin.Close)
	ask := func(method, path string, want int) (state multiplay.DrainState) {
		t.Helper()
		request, _ := http.NewRequest(method, admin.URL+path, nil)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != want {
			t.Fatalf("%s %s: %s", method, path, response.Status)
		}
		if want == http.StatusOK {
			if err = json.NewDecoder(response.Body).Decode(&state); err != nil {
				t.Fatal(err)
			}
		}
		return state
	}
	ask("GET", "/healthz", http.StatusNoContent)
	ask("POST", "/drain", http.StatusBadRequest)
	if !ask("POST", "/drain?for=1m", http.StatusOK).Draining || !ask("GET", "/drain", http.StatusOK).Draining || ask("DELETE", "/drain", http.StatusOK).Draining {
		t.Fatal("draining was not begun, or not ended")
	}
	// A publish that died does not leave the server refusing players for ever.
	ask("POST", "/drain?for=20ms", http.StatusOK)
	for deadline := time.Now().Add(5 * time.Second); ask("GET", "/drain", http.StatusOK).Draining; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("still draining")
		}
	}
}

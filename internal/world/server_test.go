package world

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"ourtaiko.dev/net/internal/duo"
	duopb "ourtaiko.dev/net/internal/duo/duopb"
	"ourtaiko.dev/net/internal/multiplay"
	pb "ourtaiko.dev/net/internal/world/worldpb"
	"ourtaiko.dev/net/internal/worldadmin"
)

// The whole service over loopback connections, on the real clock: the hall, the tables of
// internal/duo and the streams between.

var alpha = &multiplay.Song{Source: "fanmade", ChartID: strings.Repeat("a", 32), Title: "Alpha", ChartJSON: []byte(`{"title":"Alpha"}`)}

type oneSong struct{}

func (oneSong) Get(ctx context.Context, source, chartID string) (*multiplay.Song, error) {
	if source == alpha.Source && chartID == alpha.ChartID {
		return alpha, nil
	}
	return nil, multiplay.ErrChartNotFound
}
func (oneSong) Random(ctx context.Context) (*multiplay.Song, error) { return alpha, nil }

// serving is a server on a port of its own, which knows five development players.
func serving(t *testing.T, change ...func(*ServerConfig)) (*Server, pb.WorldClient) {
	t.Helper()
	cfg := ServerConfig{
		Catalog: oneSong{}, Logf: func(string, ...any) {}, Settings: DefaultSettings,
		Authenticate: duo.DevPlayers([]string{"0ann", "0bob", "0cat", "0eve", "0fay"}, func(context.Context, string) (multiplay.Player, error) {
			return multiplay.Player{}, multiplay.ErrUnauthenticated
		}),
		Apart: func(ctx context.Context, userID string) ([]string, error) { return nil, nil },
	}
	for _, f := range change {
		f(&cfg)
	}
	s := NewServer(cfg)
	if err := s.Start("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	conn, err := grpc.NewClient(s.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return s, pb.NewWorldClient(conn)
}

func as(t *testing.T, user string) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+duo.DevSession(user))
}

// until reads a stream up to a message for which get finds something.
func until[M, T any](t *testing.T, recv func() (M, error), get func(M) *T) *T {
	t.Helper()
	for {
		m, err := recv()
		if err != nil {
			t.Fatal("the stream ended: ", err)
		}
		if x := get(m); x != nil {
			return x
		}
	}
}

func entering(t *testing.T, client pb.WorldClient, user string) (pb.World_ConnectClient, *pb.Welcome) {
	t.Helper()
	stream, err := client.Connect(as(t, user))
	if err != nil {
		t.Fatal(err)
	}
	stream.Send(&pb.ClientMessage{Kind: &pb.ClientMessage_Enter{Enter: &pb.Enter{Protocol: Protocol, Rules: 1}}})
	return stream, until(t, stream.Recv, (*pb.ServerMessage).GetWelcome)
}

// drummer plays one song at the seat a ticket is for: it answers what the table asks, sends
// batches of random strikes, one every 20 ms, and leaves at the result.
type drummer struct {
	picks bool
	sent  []*duopb.InputBatch
	// half is closed when half of it is played.
	half chan struct{}
	err  error
}

const songMs = 1500

func (d *drummer) play(ctx context.Context, client pb.WorldClient, ticket *pb.SeatTicket) error {
	stream, err := client.Seat(ctx)
	if err != nil {
		return err
	}
	var line sync.Mutex
	send := func(m *duopb.ClientMessage) {
		line.Lock()
		defer line.Unlock()
		stream.Send(m)
	}
	send(&duopb.ClientMessage{Kind: &duopb.ClientMessage_Join{Join: &duopb.Join{Protocol: duo.Protocol, Rules: 1, Target: &duopb.Join_SeatTicket{SeatTicket: ticket.Ticket}}}})
	send(&duopb.ClientMessage{Kind: &duopb.ClientMessage_Clock{Clock: &duopb.ClockPing{Id: 1}}})
	var clock float64
	pinged := time.Now()
	done := ""
	once := func(what string) bool {
		if done == what {
			return false
		}
		done = what
		return true
	}
	setup := &duopb.Setup{Course: "Oni", Side: "single", DifficultyId: 1, ChartHash: "x", Level: 8, Speed: 10}
	for {
		m, err := stream.Recv()
		if err != nil {
			return err
		}
		switch k := m.Kind.(type) {
		case *duopb.ServerMessage_Clock:
			clock = k.Clock.ServerMs - float64(time.Since(pinged))/float64(time.Millisecond)
		case *duopb.ServerMessage_Closed:
			if k.Closed.Code != "LEFT" {
				return fmt.Errorf("closed %s", k.Closed.Code)
			}
			return nil
		case *duopb.ServerMessage_StartPlay:
			round, match := k.StartPlay.Round, k.StartPlay.MatchId
			send(&duopb.ClientMessage{Kind: &duopb.ClientMessage_StartAnswer{StartAnswer: &duopb.StartAnswer{Round: round, MatchId: match, Ok: true}}})
			go func() {
				begin := pinged.Add(time.Duration((k.StartPlay.StartServerMs - clock) * float64(time.Millisecond)))
				for ms := 0.0; ms < songMs; ms += 20 {
					time.Sleep(time.Until(begin.Add(time.Duration((ms + 20) * float64(time.Millisecond)))))
					b := &duopb.InputBatch{MatchId: match, Batch: uint32(len(d.sent) + 1), ProgressMs: ms + 20}
					for range rand.IntN(3) {
						b.TimesMs, b.Types = append(b.TimesMs, ms+rand.Float64()*20), append(b.Types, byte(rand.IntN(4)))
					}
					d.sent = append(d.sent, b)
					send(&duopb.ClientMessage{Kind: &duopb.ClientMessage_Inputs{Inputs: b}})
					if ms == songMs/2-10 {
						close(d.half)
					}
				}
				send(&duopb.ClientMessage{Kind: &duopb.ClientMessage_Finish{Finish: &duopb.FinishPlay{MatchId: match, LastBatch: uint32(len(d.sent)), FinalMs: songMs, Stats: &duopb.PlayStats{Score: 1234}}}})
			}()
		case *duopb.ServerMessage_Room:
			round := k.Room.Round
			var me *duopb.Member
			ready := true
			for _, m := range k.Room.Members {
				if m.Seat == ticket.Seat {
					me = m
				}
				ready = ready && m.Prepared
			}
			switch k.Room.Phase {
			case duopb.Phase_SELECT:
				if d.picks && once("pick") {
					send(&duopb.ClientMessage{Kind: &duopb.ClientMessage_PickSong{PickSong: &duopb.PickSong{Round: round, Source: alpha.Source, ChartId: alpha.ChartID}}})
				}
			case duopb.Phase_SETUP:
				if once("ready") {
					send(&duopb.ClientMessage{Kind: &duopb.ClientMessage_SetSetup{SetSetup: &duopb.SetSetup{Round: round, Setup: setup, Ready: true}}})
				}
			case duopb.Phase_LOADING:
				if !me.Prepared && once("prepare") {
					send(&duopb.ClientMessage{Kind: &duopb.ClientMessage_Prepared{Prepared: &duopb.Prepared{Round: round, Ok: true, AudioHash: "sound"}}})
				} else if ready && once("load") {
					send(&duopb.ClientMessage{Kind: &duopb.ClientMessage_Loaded{Loaded: &duopb.Loaded{Round: round, Ok: true, Digest_1P: "one", Digest_2P: "two", LeadMs: 500}}})
				}
			case duopb.Phase_RESULT:
				if once("leave") {
					send(&duopb.ClientMessage{Kind: &duopb.ClientMessage_Leave{Leave: &duopb.Leave{}}})
				}
			}
		}
	}
}

// Two sit down and play a song to its end; one watches from before it, one from the middle. Both
// get every batch the two sent.
func TestPlayedAndWatched(t *testing.T) {
	s, client := serving(t)
	ann, _ := entering(t, client, "0ann")
	bob, _ := entering(t, client, "0bob")
	entering(t, client, "0eve")
	entering(t, client, "0fay")

	watch := func(user string) pb.World_WatchClient {
		stream, err := client.Watch(as(t, user))
		if err != nil {
			t.Fatal(err)
		}
		stream.Send(&pb.WatchRequest{Kind: &pb.WatchRequest_Subscribe{Subscribe: &pb.Subscribe{CabinetId: 2}}})
		return stream
	}
	views := make(chan *view, 2)
	see := func(stream pb.World_WatchClient) {
		v := newView()
		defer func() { views <- v }()
		for !v.ended {
			e, err := stream.Recv()
			if err == nil {
				err = v.see(e, nil)
			}
			if err != nil {
				t.Error(err)
				return
			}
		}
	}
	go see(watch("0eve"))

	ann.Send(&pb.ClientMessage{Kind: &pb.ClientMessage_Sit{Sit: &pb.Sit{CabinetId: 2, Open: true}}})
	first := &drummer{picks: true, half: make(chan struct{})}
	second := &drummer{half: make(chan struct{})}
	var playing sync.WaitGroup
	sit := func(user string, d *drummer, hall pb.World_ConnectClient) {
		ticket := until(t, hall.Recv, (*pb.ServerMessage).GetSeatTicket)
		ctx := as(t, user)
		playing.Go(func() { d.err = d.play(ctx, client, ticket) })
	}
	sit("0ann", first, ann)
	until(t, bob.Recv, func(m *pb.ServerMessage) *pb.Cabinet {
		if c := m.GetCabinet(); c.GetState() == waiting {
			return c
		}
		return nil
	})
	bob.Send(&pb.ClientMessage{Kind: &pb.ClientMessage_TakeSeat{TakeSeat: &pb.TakeSeat{CabinetId: 2}}})
	sit("0bob", second, bob)

	select {
	case <-second.half:
	case <-time.After(20 * time.Second):
		t.Fatal("no song came about: ", s.Status().Lobbies[0].Cabinets, first.err, second.err)
	}
	go see(watch("0fay"))
	playing.Wait()
	if first.err != nil || second.err != nil {
		t.Fatal(first.err, second.err)
	}
	for range 2 {
		v := <-views
		if v.sync != songMs || len(v.stats) != 2 || v.stats[0].Stats.Score != 1234 || v.states[0] != pb.SeatStatus_FINISHED {
			t.Fatal(v.sync, v.stats, v.states)
		}
		for seat, d := range []*drummer{first, second} {
			if len(v.batches[seat]) != len(d.sent) {
				t.Fatalf("%d batches of seat %d, of %d", len(v.batches[seat]), seat, len(d.sent))
			}
			for i, b := range v.batches[seat] {
				if !proto.Equal(b, d.sent[i]) {
					t.Fatalf("batch %d of seat %d is %v, not %v", i+1, seat, b, d.sent[i])
				}
			}
		}
	}
	until(t, bob.Recv, func(m *pb.ServerMessage) *pb.Cabinet {
		if c := m.GetCabinet(); c.GetId() == 2 && c.State == idle {
			return c
		}
		return nil
	})
	if m := s.Status().Lobbies[0].Metrics; m.WatchLagMs.Count == 0 || m.StateSeconds["PLAYING"].Count != 1 {
		t.Fatal(m)
	}
}

func TestStreamsThatAreRefused(t *testing.T) {
	_, client := serving(t, func(c *ServerConfig) {
		c.EnterTimeout, c.SilenceTimeout, c.MessageRate = 200*time.Millisecond, 400*time.Millisecond, 20
	})
	ends := func(err error, code codes.Code, message string) {
		t.Helper()
		if s := status.Convert(err); s.Code() != code || message != "" && s.Message() != message {
			t.Fatal(err)
		}
	}
	stream, _ := client.Connect(context.Background())
	_, err := stream.Recv()
	ends(err, codes.Unauthenticated, "AUTH_REQUIRED")
	stream, _ = client.Connect(as(t, "0ann"))
	_, err = stream.Recv()
	ends(err, codes.DeadlineExceeded, "SILENT")
	stream, _ = client.Connect(as(t, "0ann"))
	stream.Send(&pb.ClientMessage{Kind: &pb.ClientMessage_Stand{Stand: &pb.Stand{}}})
	_, err = stream.Recv()
	ends(err, codes.FailedPrecondition, "")
	seat, _ := client.Seat(as(t, "0ann"))
	_, err = seat.Recv()
	ends(err, codes.FailedPrecondition, "NOT_IN_HALL")
	watch, _ := client.Watch(as(t, "0ann"))
	_, err = watch.Recv()
	ends(err, codes.FailedPrecondition, "NOT_IN_HALL")

	// A ping keeps the stream, and is answered; without, it is over.
	stream, _ = entering(t, client, "0ann")
	for id := range uint32(4) {
		time.Sleep(200 * time.Millisecond)
		stream.Send(&pb.ClientMessage{Kind: &pb.ClientMessage_Clock{Clock: &pb.ClockPing{Id: id}}})
		if c := until(t, stream.Recv, (*pb.ServerMessage).GetClock); c.Id != id || c.ServerMs <= 0 {
			t.Fatal(c)
		}
	}
	for err = nil; err == nil; {
		_, err = stream.Recv()
	}
	ends(err, codes.DeadlineExceeded, "SILENT")

	// Moves come as often as they like, nothing else does.
	stream, _ = entering(t, client, "0bob")
	for range 60 {
		stream.Send(&pb.ClientMessage{Kind: &pb.ClientMessage_Move{Move: &pb.Move{Z: -4.8}}})
	}
	stream.Send(&pb.ClientMessage{Kind: &pb.ClientMessage_Clock{Clock: &pb.ClockPing{Id: 9}}})
	until(t, stream.Recv, (*pb.ServerMessage).GetClock)
	for range 60 {
		stream.Send(&pb.ClientMessage{Kind: &pb.ClientMessage_Stand{Stand: &pb.Stand{}}})
	}
	if c := until(t, stream.Recv, (*pb.ServerMessage).GetClosed); c.Code != "PROTOCOL_ERROR" {
		t.Fatal(c)
	}
}

// What the site asks (internal/worldadmin) is answered by this program.
func TestSiteAsksTheProgram(t *testing.T) {
	s, client := serving(t)
	web := httptest.NewServer(s.AdminHandler())
	defer web.Close()
	site := worldadmin.NewClient(web.URL)
	ctx := context.Background()
	ann, _ := entering(t, client, "0ann")
	got := site.Status(ctx)
	if got.Draining || len(got.Lobbies) != 1 || got.Lobbies[0].ID != Arcade.ID || got.Lobbies[0].Name != Arcade.Name || got.Lobbies[0].Capacity != 30 ||
		len(got.Lobbies[0].Players) != 1 || got.Lobbies[0].Players[0].UserID != "0ann" {
		t.Fatal(got)
	}
	for _, user := range []string{"0ann", "0bob"} {
		if err := site.Remove(ctx, user, 10); err != nil {
			t.Fatal(err)
		}
	}
	if c := until(t, ann.Recv, (*pb.ServerMessage).GetClosed); c.Code != "REMOVED" {
		t.Fatal(c)
	}
	stream, _ := client.Connect(as(t, "0bob"))
	stream.Send(&pb.ClientMessage{Kind: &pb.ClientMessage_Enter{Enter: &pb.Enter{Protocol: Protocol, Rules: 1}}})
	if c := until(t, stream.Recv, (*pb.ServerMessage).GetClosed); c.Code != "REMOVED" {
		t.Fatal(c)
	}
	if got = site.Status(ctx); len(got.Lobbies[0].Players) != 0 {
		t.Fatal(got)
	}
	if err := site.Remove(ctx, "", 10); err == nil {
		t.Fatal("nobody was taken out")
	}
}

func TestDrainLiftsItself(t *testing.T) {
	s, client := serving(t)
	admin := s.AdminHandler()
	ask := func(method, path string) (int, string) {
		w := httptest.NewRecorder()
		admin.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w.Code, w.Body.String()
	}
	if code, _ := ask("GET", "/healthz"); code != 204 {
		t.Fatal(code)
	}
	if code, _ := ask("POST", "/drain"); code != 400 {
		t.Fatal(code)
	}
	ann, _ := entering(t, client, "0ann")
	if code, body := ask("POST", "/drain?for=300ms"); code != 200 || !strings.Contains(body, `"draining":true`) {
		t.Fatal(code, body)
	}
	if n := until(t, ann.Recv, (*pb.ServerMessage).GetNotice); n.Code != "DRAINING" {
		t.Fatal(n)
	}
	for end := time.Now().Add(5 * time.Second); s.Status().Draining; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("drains for ever")
		}
	}
	// The hall takes players again too.
	entering(t, client, "0bob")
	ask("POST", "/drain?for=1h")
	ask("DELETE", "/drain")
	entering(t, client, "0cat")
}

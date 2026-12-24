package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net"
	"strings"
	"sync/atomic"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/stats"
	"ourtaiko.dev/net/internal/duo"
	duopb "ourtaiko.dev/net/internal/duo/duopb"
	"ourtaiko.dev/net/internal/world"
	pb "ourtaiko.dev/net/internal/world/worldpb"
)

const (
	tick      = 10 * time.Millisecond
	moveEvery = 100 * time.Millisecond
	pingEvery = 5 * time.Second
	thinkFor  = 2 * time.Second
	// Without strikes the progress goes this often.
	progressEvery = 100 * time.Millisecond
	hangFor       = 3 * time.Second
	leadMs        = 1000
)

// player is one player and their three streams. Everything happens on run's goroutine.
type player struct {
	number int
	t      *tally
	client pb.WorldClient
	conn   *grpc.ClientConn

	hall  pb.World_ConnectClient
	seat  pb.World_SeatClient
	watch pb.World_WatchClient
	// come is what the streams bring.
	come chan arrival

	welcome *pb.Welcome
	// clock is the server's clock minus the time since epoch, in ms.
	epoch  time.Time
	clock  float64
	pings  map[uint32]time.Time
	pingID uint32
	pingAt time.Time
	// seatPingAt is the same of the Seat stream, which is silent at the result.
	seatPingAt time.Time
	bestTrip   time.Duration

	cabinets map[uint32]*pb.Cabinet
	// at is where they stand, to where they walk.
	x, z, toX, toZ, pace float64
	movedAt, thinkAt     time.Time

	ticket *pb.SeatTicket
	phase  string
	play   *playing

	watching map[uint32]bool
	views    map[uint32]*view
}

// playing is the song a player is at.
type playing struct {
	match   string
	startMs float64
	batches uint32
	// played is how far it was at the last tick, progress as the last batch said.
	played, progress float64
	hangs            float64
	held             []*duopb.InputBatch
	over             bool
}

type arrival struct {
	at    time.Time
	from  any
	hall  *pb.ServerMessage
	seat  *duopb.ServerMessage
	watch *pb.WatchEvent
	err   error
}

/* ---------- connections, and what goes over them ---------- */

// counted counts the bytes of a connection.
type counted struct {
	net.Conn
	t *tally
}

func (c counted) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	c.t.received.Add(int64(n))
	return n, err
}

func (c counted) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	c.t.sent.Add(int64(n))
	return n, err
}

// meter counts the messages of each kind of stream.
type meter struct {
	t *tally
	// hall are the bytes this player got on Connect.
	hall *atomic.Int64
}

type methodKey struct{}

func (m meter) TagRPC(ctx context.Context, info *stats.RPCTagInfo) context.Context {
	return context.WithValue(ctx, methodKey{}, m.t.methods[info.FullMethodName[strings.LastIndex(info.FullMethodName, "/")+1:]])
}
func (m meter) HandleRPC(ctx context.Context, s stats.RPCStats) {
	of := ctx.Value(methodKey{}).(*traffic)
	switch p := s.(type) {
	case *stats.InPayload:
		of.in.Add(int64(p.WireLength))
		if of == m.t.methods["Connect"] {
			m.hall.Add(int64(p.WireLength))
		}
	case *stats.OutPayload:
		of.out.Add(int64(p.WireLength))
	}
}
func (meter) TagConn(ctx context.Context, _ *stats.ConnTagInfo) context.Context { return ctx }
func (meter) HandleConn(context.Context, stats.ConnStats)                       {}

func newPlayer(number int, target, session string, t *tally) (*player, error) {
	hall := &atomic.Int64{}
	t.halls = append(t.halls, hall)
	conn, err := grpc.NewClient("passthrough:///"+target, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithStatsHandler(meter{t, hall}),
		grpc.WithContextDialer(func(ctx context.Context, address string) (net.Conn, error) {
			c, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
			return counted{c, t}, err
		}),
		grpc.WithStreamInterceptor(func(ctx context.Context, desc *grpc.StreamDesc, cc *grpc.ClientConn, method string, streamer grpc.Streamer, opts ...grpc.CallOption) (grpc.ClientStream, error) {
			return streamer(metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+session), desc, cc, method, opts...)
		}))
	if err != nil {
		return nil, err
	}
	return &player{
		number: number, t: t, conn: conn, client: pb.NewWorldClient(conn), epoch: time.Now(), come: make(chan arrival, 4096),
		pings: map[uint32]time.Time{}, cabinets: map[uint32]*pb.Cabinet{}, watching: map[uint32]bool{}, views: map[uint32]*view{},
	}, nil
}

func listen[M any](p *player, stream any, recv func() (M, error), put func(*arrival, M)) {
	go func() {
		for {
			m, err := recv()
			a := arrival{at: time.Now(), from: stream, err: err}
			if err == nil {
				put(&a, m)
			}
			p.come <- a
			if err != nil {
				return
			}
		}
	}()
}

func (p *player) serverMs(at time.Time) float64 {
	return float64(at.Sub(p.epoch))/float64(time.Millisecond) + p.clock
}

/* ---------- the hall ---------- */

func (p *player) run(ctx context.Context) (err error) {
	defer p.conn.Close()
	// The streams outlive ctx a little, for what is being sent to be checked.
	streams, end := context.WithCancel(context.WithoutCancel(ctx))
	defer end()
	if p.hall, err = p.client.Connect(streams); err != nil {
		return err
	}
	p.hall.Send(&pb.ClientMessage{Kind: &pb.ClientMessage_Enter{Enter: &pb.Enter{Protocol: world.Protocol, Rules: 1}}})
	listen(p, p.hall, p.hall.Recv, func(a *arrival, m *pb.ServerMessage) { a.hall = m })
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case a := <-p.come:
			if err := p.take(streams, a); err != nil {
				return err
			}
		case now := <-ticker.C:
			if p.welcome == nil {
				continue
			}
			if now.Sub(p.pingAt) >= pingEvery || p.pingID < 5 && now.Sub(p.pingAt) >= moveEvery {
				p.pingID++
				p.pingAt, p.pings[p.pingID] = now, time.Now()
				p.hall.Send(&pb.ClientMessage{Kind: &pb.ClientMessage_Clock{Clock: &pb.ClockPing{Id: p.pingID}}})
			}
			if p.seat == nil {
				p.walk(now)
				p.think(now)
			} else if now.Sub(p.seatPingAt) >= pingEvery {
				p.seatPingAt = now
				p.seat.Send(&duopb.ClientMessage{Kind: &duopb.ClientMessage_Clock{Clock: &duopb.ClockPing{Id: p.pingID}}})
			}
			p.strike(now)
		}
	}
}

// walk goes on towards a point, and picks another when it is reached.
func (p *player) walk(now time.Time) {
	if now.Sub(p.movedAt) < moveEvery {
		return
	}
	since := min(now.Sub(p.movedAt), 2*moveEvery).Seconds()
	p.movedAt = now
	l, m := p.welcome.Lobby, p.welcome.Limits
	dx, dz := p.toX-p.x, p.toZ-p.z
	left, step := math.Hypot(dx, dz), p.pace*since
	gait := pb.Gait_WALKING
	if p.pace > float64(m.WalkSpeed) {
		gait = pb.Gait_RUNNING
	}
	if left <= step || p.pace == 0 {
		p.x, p.z = p.toX, p.toZ
		p.toX = float64(l.MinX) + rand.Float64()*float64(l.MaxX-l.MinX)
		p.toZ = float64(l.MinZ) + rand.Float64()*float64(l.MaxZ-l.MinZ)
		p.pace = []float64{float64(m.WalkSpeed), float64(m.RunSpeed)}[rand.IntN(2)]
	} else {
		p.x, p.z = p.x+dx/left*step, p.z+dz/left*step
	}
	yaw := math.Atan2(dx, dz) * 180 / math.Pi
	p.hall.Send(&pb.ClientMessage{Kind: &pb.ClientMessage_Move{Move: &pb.Move{X: float32(p.x), Z: float32(p.z), Yaw: float32(yaw), Gait: gait}}})
}

// think is what somebody who stands about does next: play, queue, watch another cabinet, wave.
func (p *player) think(now time.Time) {
	if now.Before(p.thinkAt) {
		return
	}
	p.thinkAt = now.Add(thinkFor/2 + rand.N(thinkFor))
	if rand.IntN(5) == 0 {
		p.hall.Send(&pb.ClientMessage{Kind: &pb.ClientMessage_Emote{Emote: &pb.Emote{Id: uint32(1 + rand.IntN(6))}}})
	}
	if p.ticket == nil {
		c := p.cabinets[uint32(1+rand.IntN(len(p.cabinets)))]
		switch {
		case c.State == pb.CabinetState_IDLE && len(c.Queue) == 0:
			p.hall.Send(&pb.ClientMessage{Kind: &pb.ClientMessage_Sit{Sit: &pb.Sit{CabinetId: c.Id, Open: rand.IntN(4) > 0}}})
		case c.State == pb.CabinetState_WAITING_2P && len(c.Queue) == 0:
			p.hall.Send(&pb.ClientMessage{Kind: &pb.ClientMessage_TakeSeat{TakeSeat: &pb.TakeSeat{CabinetId: c.Id}}})
		case rand.IntN(8) == 0:
			p.hall.Send(&pb.ClientMessage{Kind: &pb.ClientMessage_Enqueue{Enqueue: &pb.Enqueue{CabinetId: c.Id}}})
		}
	}
	c := uint32(1 + rand.IntN(len(p.cabinets)))
	if p.watching[c] {
		if rand.IntN(3) == 0 {
			p.unwatch(c)
		}
	} else if len(p.watching) < int(p.welcome.Limits.WatchCabinets) {
		p.watching[c] = true
		p.watch.Send(&pb.WatchRequest{Kind: &pb.WatchRequest_Subscribe{Subscribe: &pb.Subscribe{CabinetId: c}}})
	}
}

func (p *player) unwatch(c uint32) {
	delete(p.watching, c)
	delete(p.views, c)
	p.watch.Send(&pb.WatchRequest{Kind: &pb.WatchRequest_Unsubscribe{Unsubscribe: &pb.Unsubscribe{CabinetId: c}}})
}

func (p *player) take(streams context.Context, a arrival) error {
	if a.err != nil {
		if a.from == any(p.seat) {
			// The table says why before it ends (Closed), or the hall does.
			p.seat, p.ticket, p.play = nil, nil, nil
			if !errors.Is(a.err, io.EOF) {
				return fmt.Errorf("the Seat stream ended: %w", a.err)
			}
			return nil
		}
		if a.from == any(p.hall) || a.from == any(p.watch) {
			return fmt.Errorf("a stream ended: %w", a.err)
		}
		return nil
	}
	switch {
	case a.hall != nil:
		return p.told(streams, a)
	case a.seat != nil && a.from == any(p.seat):
		return p.sat(a.seat)
	case a.watch != nil:
		return p.see(a)
	}
	return nil
}

func (p *player) told(streams context.Context, a arrival) error {
	switch k := a.hall.Kind.(type) {
	case *pb.ServerMessage_Welcome:
		p.welcome = k.Welcome
		for _, someone := range k.Welcome.Players {
			if someone.UserId == k.Welcome.UserId {
				p.x, p.z = float64(someone.X), float64(someone.Z)
			}
		}
		p.toX, p.toZ = p.x, p.z
		p.movedAt, p.thinkAt = a.at, a.at.Add(rand.N(thinkFor))
		for _, c := range k.Welcome.Cabinets {
			p.cabinets[c.Id] = c
		}
		var err error
		if p.watch, err = p.client.Watch(streams); err != nil {
			return err
		}
		listen(p, p.watch, p.watch.Recv, func(a *arrival, m *pb.WatchEvent) { a.watch = m })
	case *pb.ServerMessage_Clock:
		sent, ok := p.pings[k.Clock.Id]
		delete(p.pings, k.Clock.Id)
		if trip := a.at.Sub(sent); ok && (p.bestTrip == 0 || trip <= p.bestTrip) {
			p.bestTrip = trip
			p.clock = k.Clock.ServerMs - float64(sent.Add(trip/2).Sub(p.epoch))/float64(time.Millisecond)
		}
	case *pb.ServerMessage_Cabinet:
		p.cabinets[k.Cabinet.Id] = k.Cabinet
		if p.number == 0 {
			p.t.count(func() { p.t.playing[k.Cabinet.Id] = k.Cabinet.State == pb.CabinetState_PLAYING })
		}
	case *pb.ServerMessage_Positions:
		if p.bestTrip > 0 {
			p.t.count(func() { p.t.positionAge = append(p.t.positionAge, p.serverMs(a.at)-k.Positions.ServerMs) })
		}
	case *pb.ServerMessage_Placed:
		p.x, p.z = float64(k.Placed.X), float64(k.Placed.Z)
		p.toX, p.toZ = p.x, p.z
	case *pb.ServerMessage_Offer:
		p.hall.Send(&pb.ClientMessage{Kind: &pb.ClientMessage_OfferAnswer{OfferAnswer: &pb.OfferAnswer{OfferId: k.Offer.Id, Accept: rand.IntN(10) > 0, Open: rand.IntN(2) == 0}}})
	case *pb.ServerMessage_Notice:
		p.t.count(func() { p.t.notices[k.Notice.Code]++ })
	case *pb.ServerMessage_Closed:
		return fmt.Errorf("closed %s: %s", k.Closed.Code, k.Closed.Message)
	case *pb.ServerMessage_SeatTicket:
		for c := range p.watching {
			p.unwatch(c)
		}
		stream, err := p.client.Seat(streams)
		if err != nil {
			return err
		}
		p.ticket, p.seat, p.phase, p.play = k.SeatTicket, stream, "", nil
		stream.Send(&duopb.ClientMessage{Kind: &duopb.ClientMessage_Join{Join: &duopb.Join{Protocol: duo.Protocol, Rules: 1, Target: &duopb.Join_SeatTicket{SeatTicket: k.SeatTicket.Ticket}}}})
		listen(p, stream, stream.Recv, func(a *arrival, m *duopb.ServerMessage) { a.seat = m })
	}
	return nil
}

func (p *player) see(a arrival) error {
	wrong := func(cabinet uint32, err error) error {
		if err != nil {
			return fmt.Errorf("watching cabinet %d: %w", cabinet, err)
		}
		return nil
	}
	switch k := a.watch.Kind.(type) {
	case *pb.WatchEvent_Begin:
		if p.watching[k.Begin.CabinetId] {
			p.views[k.Begin.CabinetId] = p.t.begin(k.Begin)
		}
	case *pb.WatchEvent_Frame:
		if v := p.views[k.Frame.CabinetId]; v != nil {
			return wrong(k.Frame.CabinetId, p.t.frame(v, k.Frame, p.serverMs(a.at)))
		}
	case *pb.WatchEvent_Seat:
		if v := p.views[k.Seat.CabinetId]; v != nil {
			v.states[k.Seat.Seat] = k.Seat.State
			if k.Seat.State == pb.SeatStatus_STALLED {
				p.t.count(func() { p.t.stalled++ })
			}
		}
	case *pb.WatchEvent_End:
		if v := p.views[k.End.CabinetId]; v != nil {
			delete(p.views, k.End.CabinetId)
			return wrong(k.End.CabinetId, p.t.end(v))
		}
	case *pb.WatchEvent_Refused:
		// A cabinet dropped and taken again in one moment is not too many.
		return fmt.Errorf("refused to watch: %s", k.Refused.Code)
	}
	return nil
}

/* ---------- at the drum ---------- */

func (p *player) sat(m *duopb.ServerMessage) error {
	send := p.seat.Send
	switch k := m.Kind.(type) {
	case *duopb.ServerMessage_Closed:
		if k.Closed.Code == "PROTOCOL_ERROR" || k.Closed.Code == "ROOM_NOT_FOUND" {
			return fmt.Errorf("the table closed: %s %s", k.Closed.Code, k.Closed.Message)
		}
	case *duopb.ServerMessage_Notice:
		p.t.count(func() { p.t.notices[k.Notice.Code]++ })
	case *duopb.ServerMessage_StartPlay:
		p.play = &playing{match: k.StartPlay.MatchId, startMs: k.StartPlay.StartServerMs, hangs: math.Inf(1)}
		if rand.Float64() < *hang {
			p.play.hangs = rand.Float64() * float64(*length/time.Millisecond)
		}
		return send(&duopb.ClientMessage{Kind: &duopb.ClientMessage_StartAnswer{StartAnswer: &duopb.StartAnswer{Round: k.StartPlay.Round, MatchId: k.StartPlay.MatchId, Ok: true}}})
	case *duopb.ServerMessage_FinishAck:
		p.t.count(func() { p.t.songs++ })
	case *duopb.ServerMessage_Room:
		p.follow(k.Room)
	}
	return nil
}

// follow does what the table's phase asks for, once in each round and phase.
func (p *player) follow(room *duopb.Room) {
	send := p.seat.Send
	once := func(what string) bool {
		key := fmt.Sprint(room.Round, room.Phase, what)
		if p.phase == key {
			return false
		}
		p.phase = key
		return true
	}
	var me *duopb.Member
	prepared, connected := true, 0
	for _, m := range room.Members {
		if m.Connected {
			connected++
		}
		if m.Seat == p.ticket.Seat {
			me = m
		}
		prepared = prepared && m.Prepared
	}
	if me == nil {
		return
	}
	switch room.Phase {
	case duopb.Phase_SELECT:
		if room.Chooser == me.Seat && once("pick") {
			source, id, _ := strings.Cut(*songID, "/")
			send(&duopb.ClientMessage{Kind: &duopb.ClientMessage_PickSong{PickSong: &duopb.PickSong{Round: room.Round, Source: source, ChartId: id}}})
		}
	case duopb.Phase_SETUP:
		if once("ready") {
			setup := &duopb.Setup{Course: "Oni", Side: "single", DifficultyId: 1, ChartHash: "x", Level: 8, Speed: 10}
			send(&duopb.ClientMessage{Kind: &duopb.ClientMessage_SetSetup{SetSetup: &duopb.SetSetup{Round: room.Round, Setup: setup, Ready: true}}})
		}
	case duopb.Phase_LOADING:
		if !me.Prepared && once("prepare") {
			send(&duopb.ClientMessage{Kind: &duopb.ClientMessage_Prepared{Prepared: &duopb.Prepared{Round: room.Round, Ok: true, AudioHash: "*"}}})
		} else if prepared && !me.Loaded && once("load") {
			send(&duopb.ClientMessage{Kind: &duopb.ClientMessage_Loaded{Loaded: &duopb.Loaded{Round: room.Round, Ok: true, Digest_1P: "*", Digest_2P: "*", LeadMs: leadMs}}})
		}
	case duopb.Phase_RESULT:
		// Who is left alone is asked anew.
		if !once(fmt.Sprint("again", connected)) {
			return
		}
		if rand.IntN(4) == 0 {
			p.hall.Send(&pb.ClientMessage{Kind: &pb.ClientMessage_Stand{Stand: &pb.Stand{}}})
		} else {
			send(&duopb.ClientMessage{Kind: &duopb.ClientMessage_Again{Again: &duopb.Again{Round: room.Round, Ready: true}}})
		}
	}
}

// strike sends what was struck since the last time, or how far the song is.
func (p *player) strike(now time.Time) {
	s := p.play
	if s == nil || p.seat == nil || s.over {
		return
	}
	end := float64(*length / time.Millisecond)
	at := min(p.serverMs(now)-s.startMs, end)
	if at <= 0 {
		return
	}
	b := &duopb.InputBatch{MatchId: s.match, Batch: s.batches + 1, ProgressMs: at}
	if rand.Float64() < *rate*(at-s.played)/1000 {
		b.TimesMs, b.Types = []float64{s.played + rand.Float64()*(at-s.played)}, []byte{byte(rand.IntN(4))}
	}
	s.played = at
	over := at == end
	if len(b.Types) == 0 && !over && at-s.progress < float64(progressEvery/time.Millisecond) {
		return
	}
	s.batches, s.progress = b.Batch, at
	p.t.send(p.ticket.Seat, b)
	s.held = append(s.held, b)
	if hung := at >= s.hangs && at < s.hangs+float64(hangFor/time.Millisecond); hung && !over {
		return
	}
	for _, b := range s.held {
		p.seat.Send(&duopb.ClientMessage{Kind: &duopb.ClientMessage_Inputs{Inputs: b}})
	}
	s.held = nil
	if over {
		s.over = true
		p.seat.Send(&duopb.ClientMessage{Kind: &duopb.ClientMessage_Finish{Finish: &duopb.FinishPlay{MatchId: s.match, LastBatch: s.batches, FinalMs: end, Stats: &duopb.PlayStats{Score: int32(s.batches)}}}})
	}
}

package world

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"ourtaiko.dev/net/internal/duo"
	"ourtaiko.dev/net/internal/multiplay"
	pb "ourtaiko.dev/net/internal/world/worldpb"
)

// The gRPC service ourtaiko.world.v1.World, in clear text (h2c): the reverse proxy in front of it
// ends TLS.

const (
	// A Connect stream that has not sent `enter` after this long is ended.
	defaultEnterTimeout = 15 * time.Second
	// A Connect stream nothing has come from for this long is taken for gone (world.proto).
	defaultSilenceTimeout = 15 * time.Second
	// How long a stream that ends with `closed` has to send what is queued.
	defaultCloseTimeout = 5 * time.Second
	// Messages a second other than moves, and as many at once; who sends more is cut off.
	defaultMessageRate = 20
	// How long Stop waits for the streams to end by themselves.
	stopTimeout = 5 * time.Second
	// How often what the hall has counted is logged while somebody is there.
	logEvery = 5 * time.Minute
	// A table nobody does anything at is closed after this long: a net under the cabinets' own
	// limits, which are all shorter.
	tableIdle = time.Hour
)

var errSlow = status.Error(codes.ResourceExhausted, "SLOW_CONSUMER")

// ServerConfig is what a Server is made of. Catalog, Authenticate and Apart must be given.
type ServerConfig struct {
	Catalog      duo.Catalog
	Authenticate multiplay.Authenticator
	// Apart is Deps.Apart.
	Apart func(ctx context.Context, userID string) ([]string, error)
	// Settings of the hall; zero is DefaultSettings.
	Settings Settings
	// Tables are the timings of the tables; zero is DefaultTables.
	Tables duo.Timings
	// Logf is where the server logs; nil is log.Printf.
	Logf func(format string, args ...any)
	// AnyDigest is duo.Deps.AnyDigest: for local development only.
	AnyDigest bool
	// EnterTimeout, SilenceTimeout, CloseTimeout and MessageRate replace the defaults; tests
	// shorten them.
	EnterTimeout, SilenceTimeout, CloseTimeout time.Duration
	MessageRate                                float64
}

// DefaultTables are the timings of remote two-player play but for idleness, which the cabinets see
// to.
var DefaultTables = func() duo.Timings {
	t := duo.DefaultTimings
	t.Idle = tableIdle
	return t
}()

// Server is the service, its hall and the tables of the cabinets.
type Server struct {
	pb.UnimplementedWorldServer
	cfg      ServerConfig
	hall     *Hall
	tables   *duo.Manager
	seats    *duo.Streams
	grpc     *grpc.Server
	listener net.Listener
	// quit is closed when the server stops.
	quit     chan struct{}
	stopOnce sync.Once
}

// cabinetTables is a duo.Manager as cabinets use it.
type cabinetTables struct{ *duo.Manager }

func (t cabinetTables) Open(rules int32, observer duo.Observer) Table {
	return t.OpenTable(duo.TableConfig{Protocol: duo.Protocol, Rules: rules, Observer: observer})
}

// NewServer makes the service; Start makes it listen.
func NewServer(cfg ServerConfig) *Server {
	if cfg.Logf == nil {
		cfg.Logf = log.Printf
	}
	if cfg.Tables == (duo.Timings{}) {
		cfg.Tables = DefaultTables
	}
	if cfg.EnterTimeout <= 0 {
		cfg.EnterTimeout = defaultEnterTimeout
	}
	if cfg.SilenceTimeout <= 0 {
		cfg.SilenceTimeout = defaultSilenceTimeout
	}
	if cfg.CloseTimeout <= 0 {
		cfg.CloseTimeout = defaultCloseTimeout
	}
	if cfg.MessageRate <= 0 {
		cfg.MessageRate = defaultMessageRate
	}
	tables := duo.NewManager(duo.Deps{Catalog: cfg.Catalog, Timings: cfg.Tables, Logf: cfg.Logf, AnyDigest: cfg.AnyDigest})
	s := &Server{
		cfg: cfg, tables: tables, quit: make(chan struct{}),
		hall:  NewHall(Arcade, Deps{Settings: cfg.Settings, Tables: cabinetTables{tables}, Apart: cfg.Apart, Logf: cfg.Logf}),
		seats: duo.NewStreams(tables, tables.Sit, duo.StreamConfig{}),
		grpc:  grpc.NewServer(duo.ServerOptions()...),
	}
	pb.RegisterWorldServer(s.grpc, s)
	go s.hall.Run()
	return s
}

// Start listens on addr (host:port) and serves in the background.
func (s *Server) Start(addr string) error {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	s.listener = l
	go func() {
		if err := s.grpc.Serve(l); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			s.cfg.Logf("world: gRPC server stopped: %v", err)
		}
	}()
	go s.logMetrics()
	return nil
}

// Addr is the address Start listens on; nil before it.
func (s *Server) Addr() net.Addr {
	if s.listener == nil {
		return nil
	}
	return s.listener.Addr()
}

// Stop sends everybody away (DRAINING) and stops the server. Streams that do not end by
// themselves in a few seconds are cut.
func (s *Server) Stop() {
	s.stopOnce.Do(func() {
		close(s.quit)
		s.seats.Stop()
		s.hall.Close()
		s.tables.Close()
		done := make(chan struct{})
		go func() {
			s.grpc.GracefulStop()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(stopTimeout):
			s.grpc.Stop()
		}
	})
}

// Drain makes the server ready to be replaced (on), or takes that back (off): the songs being
// played go on, and nobody sits down.
func (s *Server) Drain(on bool) {
	// The hall first: the tables that wait for a second player are closed, and it must not give
	// their cabinets to somebody else.
	s.hall.Drain(on)
	s.tables.Drain(on)
}

/* ---------- streams ---------- */

// Connect is a player's stream to the hall.
func (s *Server) Connect(stream pb.World_ConnectServer) error {
	player, err := duo.SignIn(stream.Context(), s.cfg.Authenticate, s.cfg.Logf)
	if err != nil {
		return err
	}
	conn := newHallConn(s.tables.ClockMs)
	guest := s.hall.Guest(player, conn)
	defer guest.Disconnected()
	entered := false
	return serve(s, stream, conn.outbox, carrier[*pb.ClientMessage]{
		first: s.cfg.EnterTimeout, silence: s.cfg.SilenceTimeout,
		free: func(m *pb.ClientMessage) bool { return m.GetMove() != nil },
		handle: func(m *pb.ClientMessage) error {
			switch {
			case !entered && m.GetEnter() == nil:
				return status.Error(codes.FailedPrecondition, "the first message must be enter")
			case m.GetClock() != nil:
				conn.answer(m.GetClock().GetId())
			default:
				entered = true
				guest.Handle(m)
			}
			return nil
		},
		tooMany: func() { conn.Close("PROTOCOL_ERROR", "Too many messages") },
	})
}

// Seat is a player's stream to the table they sit at, which is remote two-player play's own.
func (s *Server) Seat(stream pb.World_SeatServer) error {
	player, err := duo.SignIn(stream.Context(), s.cfg.Authenticate, s.cfg.Logf)
	if err != nil {
		return err
	}
	if !s.hall.Has(player.UserID) {
		return errNotInHall
	}
	return s.seats.Serve(stream, player)
}

// Watch is a player's stream of the plays they watch. It may be silent: it ends with the player's
// place in the hall.
func (s *Server) Watch(stream pb.World_WatchServer) error {
	player, err := duo.SignIn(stream.Context(), s.cfg.Authenticate, s.cfg.Logf)
	if err != nil {
		return err
	}
	conn := newWatchConn(s.tables.ClockMs)
	watcher, err := s.hall.Watch(player.UserID, conn)
	if err != nil {
		return err
	}
	defer watcher.Disconnected()
	err = serve(s, stream, conn.outbox, carrier[*pb.WatchRequest]{
		handle: func(m *pb.WatchRequest) error {
			if m.GetClock() != nil {
				conn.answer(m.GetClock().GetId())
			} else {
				watcher.Handle(m)
			}
			return nil
		},
		tooMany: func() { conn.End(status.Error(codes.ResourceExhausted, "TOO_MANY_MESSAGES")) },
	})
	if err == errSlow {
		s.hall.post(func() { s.hall.metrics.watchesCut++ })
	}
	return err
}

// carrier is what becomes of a stream's messages.
type carrier[In any] struct {
	// The first message must come within first, any other within silence of the one before; zero is
	// for ever.
	first, silence time.Duration
	handle         func(In) error
	// free messages are not counted towards ServerConfig.MessageRate, only read no faster than a few
	// times that; nil: there are none. Who sends more of the others is a case for tooMany.
	free    func(In) bool
	tooMany func()
}

// serve carries one stream until it is over; the error is the status it ends with. Three
// goroutines share it: this one waits for the end, the reader handles the messages one at a time,
// the writer sends what was put in the outbox.
func serve[In any, Out proto.Message](s *Server, stream interface {
	Recv() (In, error)
	Send(Out) error
}, box *outbox[Out], c carrier[In]) error {
	defer box.End(nil)
	written := make(chan error, 1)
	go func() { written <- box.write(stream.Send) }()
	heard, read := make(chan struct{}, 1), make(chan error, 1)
	go func() {
		counted, all := newPace(s.cfg.MessageRate, s.cfg.MessageRate), newPace(5*s.cfg.MessageRate, 10*s.cfg.MessageRate)
		for {
			m, err := stream.Recv()
			if err == io.EOF {
				read <- nil
				return
			}
			if err != nil {
				read <- err
				return
			}
			select {
			case heard <- struct{}{}:
			default:
			}
			time.Sleep(all.take(time.Now()))
			if (c.free == nil || !c.free(m)) && counted.take(time.Now()) > 0 {
				c.tooMany()
				continue
			}
			if err = c.handle(m); err != nil {
				read <- err
				return
			}
		}
	}()

	quiet := time.NewTimer(c.first)
	defer quiet.Stop()
	if c.first == 0 {
		quiet.Stop()
	}
	closing := box.closing
	var late <-chan time.Time
	for {
		select {
		case err := <-written:
			if why := box.why(); why != nil {
				return why
			}
			return err
		case <-box.done:
			return box.why()
		case <-closing:
			closing, late = nil, time.After(s.cfg.CloseTimeout)
		case <-late:
			// The player does not read, though they may still be sending.
			return errSlow
		case err := <-read:
			if late == nil || err != nil {
				return err
			}
			// The client has ended its side; what is queued is still written.
			read = nil
		case <-heard:
			if c.silence > 0 {
				quiet.Reset(c.silence)
			}
		case <-quiet.C:
			return status.Error(codes.DeadlineExceeded, "SILENT")
		}
	}
}

// pace is a token bucket: rate a second on average, burst at once.
type pace struct {
	rate, burst, tokens float64
	last                time.Time
}

func newPace(rate, burst float64) *pace {
	return &pace{rate: rate, burst: burst, tokens: burst, last: time.Now()}
}

// take counts one message and says how much too early it is.
func (p *pace) take(now time.Time) time.Duration {
	p.tokens = min(p.burst, p.tokens+now.Sub(p.last).Seconds()*p.rate)
	p.last = now
	p.tokens--
	return time.Duration(max(0, -p.tokens) / p.rate * float64(time.Second))
}

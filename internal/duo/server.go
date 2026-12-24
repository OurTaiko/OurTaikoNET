package duo

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	pb "ourtaiko.dev/net/internal/duo/duopb"
	"ourtaiko.dev/net/internal/multiplay"
)

// The gRPC service ourtaiko.duo.v1.Duo: one bidirectional stream per player, in clear text
// (h2c): the reverse proxy in front of it ends TLS.

const (
	// A stream that has not sent `join` after this long is ended.
	defaultJoinTimeout = 15 * time.Second
	// A stream nothing has come from for this long is taken for gone: a client says something
	// every 5 s at least (duo.proto, ClockPing), and ten times a second during a play. The
	// server's own HTTP/2 pings would not find it: they only reach the reverse proxy.
	defaultSilenceTimeout = 15 * time.Second
	// Messages per second a client is heard on average; twice as many at once. A client
	// catching up after a lost connection may send more: it is read at this rate, not refused.
	defaultMessageRate = 300
	// The largest message a client may send: `prepared` with every note ランダム flipped.
	maxMessageBytes = 512 * 1024
	// How long the account center may take to answer for a session.
	authTimeout = 10 * time.Second
	// How long a stream that ends with `closed` has to send what is queued: a player who does not
	// read may still be sending, and would keep it.
	defaultCloseTimeout = 5 * time.Second
	// How long Stop waits for the streams to end by themselves.
	stopTimeout = 5 * time.Second
)

// ServerConfig is what a Server is made of. Catalog and Authenticate must be given.
type ServerConfig struct {
	Catalog      Catalog
	Authenticate multiplay.Authenticator
	// Timings of every room; zero is DefaultTimings.
	Timings Timings
	// Logf is where the server logs; nil is log.Printf.
	Logf func(format string, args ...any)
	// AnyDigest is Deps.AnyDigest: for local development only.
	AnyDigest bool
	// JoinTimeout, SilenceTimeout, CloseTimeout and MessageRate replace the defaults; tests
	// shorten them.
	JoinTimeout    time.Duration
	SilenceTimeout time.Duration
	CloseTimeout   time.Duration
	MessageRate    float64
}

// Server is the service and its rooms.
type Server struct {
	pb.UnimplementedDuoServer
	manager        *Manager
	authenticate   multiplay.Authenticator
	logf           func(format string, args ...any)
	joinTimeout    time.Duration
	silenceTimeout time.Duration
	closeTimeout   time.Duration
	messageRate    float64
	grpc           *grpc.Server
	listener       net.Listener
	// quit is closed when the server stops: streams that have no place yet end.
	quit     chan struct{}
	stopOnce sync.Once
}

// NewServer makes the service; Start makes it listen.
func NewServer(cfg ServerConfig) *Server {
	manager := NewManager(Deps{Catalog: cfg.Catalog, Timings: cfg.Timings, Logf: cfg.Logf, AnyDigest: cfg.AnyDigest})
	s := &Server{manager: manager, authenticate: cfg.Authenticate, logf: manager.deps.Logf, joinTimeout: cfg.JoinTimeout, silenceTimeout: cfg.SilenceTimeout, closeTimeout: cfg.CloseTimeout, messageRate: cfg.MessageRate, quit: make(chan struct{})}
	if s.joinTimeout <= 0 {
		s.joinTimeout = defaultJoinTimeout
	}
	if s.silenceTimeout <= 0 {
		s.silenceTimeout = defaultSilenceTimeout
	}
	if s.closeTimeout <= 0 {
		s.closeTimeout = defaultCloseTimeout
	}
	if s.messageRate <= 0 {
		s.messageRate = defaultMessageRate
	}
	s.grpc = grpc.NewServer(
		// Pings keep NAT and proxies from dropping a quiet stream.
		grpc.KeepaliveParams(keepalive.ServerParameters{Time: 30 * time.Second, Timeout: 10 * time.Second}),
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{MinTime: 5 * time.Second, PermitWithoutStream: true}),
		grpc.MaxRecvMsgSize(maxMessageBytes),
	)
	pb.RegisterDuoServer(s.grpc, s)
	return s
}

// Manager is the server's rooms.
func (s *Server) Manager() *Manager { return s.manager }

// Start listens on addr (host:port) and serves in the background.
func (s *Server) Start(addr string) error {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	s.listener = l
	go func() {
		if err := s.grpc.Serve(l); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			s.logf("duo: gRPC server stopped: %v", err)
		}
	}()
	return nil
}

// Addr is the address Start listens on; nil before it.
func (s *Server) Addr() net.Addr {
	if s.listener == nil {
		return nil
	}
	return s.listener.Addr()
}

// Stop closes every room (each player is told DRAINING and their stream ended) and stops the
// server. Streams that do not end by themselves in a few seconds are cut.
func (s *Server) Stop() {
	s.stopOnce.Do(func() {
		close(s.quit)
		s.manager.Close()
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

// bearer is the game session of the stream's `authorization: Bearer <64 hex>` metadata, or
// empty.
func bearer(ctx context.Context) string {
	md, _ := metadata.FromIncomingContext(ctx)
	values := md.Get("authorization")
	if len(values) == 0 {
		return ""
	}
	scheme, token, _ := strings.Cut(strings.TrimSpace(values[0]), " ")
	token = strings.TrimSpace(token)
	if !strings.EqualFold(scheme, "Bearer") || len(token) != 64 || strings.Trim(token, "0123456789abcdefABCDEF") != "" {
		return ""
	}
	return token
}

// Connect is one player's stream. Three goroutines share it: this one waits for the stream to
// be over; the reader handles the player's messages one at a time, in order; the writer sends
// what the room queued.
func (s *Server) Connect(stream pb.Duo_ConnectServer) error {
	ctx := stream.Context()
	token := bearer(ctx)
	if token == "" {
		return status.Error(codes.Unauthenticated, "AUTH_REQUIRED")
	}
	authCtx, cancel := context.WithTimeout(ctx, authTimeout)
	player, err := s.authenticate(authCtx, token)
	cancel()
	if errors.Is(err, multiplay.ErrUnauthenticated) || err == nil && player.UserID == "" {
		return status.Error(codes.Unauthenticated, "AUTH_REQUIRED")
	}
	if err != nil {
		if ctx.Err() == nil {
			s.logf("duo: the site could not be asked whose session it is: %v", err)
		}
		return status.Error(codes.Unavailable, "AUTH_UNAVAILABLE")
	}

	c := newStreamConn()
	defer c.abort()
	writerDone := make(chan error, 1)
	go func() {
		for {
			m := c.next(s.manager.ClockMs)
			if m == nil {
				writerDone <- nil
				return
			}
			if err := stream.Send(m); err != nil {
				writerDone <- err
				return
			}
		}
	}()
	joined := make(chan struct{})
	readerDone := make(chan error, 1)
	go func() { readerDone <- s.read(stream, c, player, joined) }()

	joinTimer := time.NewTimer(s.joinTimeout)
	defer joinTimer.Stop()
	silenceTimer := time.NewTimer(s.silenceTimeout)
	defer silenceTimer.Stop()
	quit, closed := s.quit, c.closed
	var closeTimer <-chan time.Time
	hasJoined := func() bool {
		select {
		case <-joined:
			return true
		default:
			return false
		}
	}
	for {
		// A stream that ends with `closed` is let end by itself, everything queued sent first.
		select {
		case err := <-writerDone:
			if _, _, slow := c.state(); err == nil && slow {
				return errSlow
			}
			return err
		case <-c.overflow:
			return errSlow
		case <-closed:
			closed, closeTimer = nil, time.After(s.closeTimeout)
		case <-closeTimer:
			// The player does not read, though they may still be sending.
			return errSlow
		case err := <-readerDone:
			// The player ended the stream, or the reader did with a status.
			if _, closing, _ := c.state(); err == nil && closing {
				select {
				case <-writerDone:
				case <-time.After(s.closeTimeout):
				}
			}
			return err
		case <-joinTimer.C:
			if ended, _, _ := c.state(); !ended && !hasJoined() {
				return status.Error(codes.DeadlineExceeded, "join was not sent")
			}
		case <-silenceTimer.C:
			// Ending the stream is all there is to do: the reader then tells the room, which
			// keeps the place, and a player who is there after all comes back to it.
			left := s.silenceTimeout - c.silence()
			if left <= 0 {
				return status.Error(codes.DeadlineExceeded, "SILENT")
			}
			silenceTimer.Reset(left)
		case <-quit:
			// A player in a room is told by the room, which is closing.
			quit = nil
			if ended, _, _ := c.state(); !ended && !hasJoined() {
				return status.Error(codes.Unavailable, "SERVER_CLOSING")
			}
		}
	}
}

var errSlow = status.Error(codes.ResourceExhausted, "SLOW_CONSUMER")

// read handles the player's messages until the stream ends. A non-nil error is the status the
// stream ends with.
func (s *Server) read(stream pb.Duo_ConnectServer, c *streamConn, player multiplay.Player, joined chan struct{}) error {
	pace := pacer{rate: s.messageRate, tokens: 2 * s.messageRate, last: time.Now()}
	var place *Place
	// The stream is over for this player, however it ended: the room keeps the place for a
	// while. (After `leave` or a replaced connection this finds nothing to do.)
	defer func() {
		if place != nil {
			place.Disconnected()
		}
	}()
	for {
		message, err := stream.Recv()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		c.heard.Store(int64(time.Since(c.opened)))
		if ended, _, _ := c.state(); ended {
			continue
		}
		if wait := pace.take(time.Now()); wait > 0 {
			select {
			case <-time.After(wait):
			case <-stream.Context().Done():
				return stream.Context().Err()
			}
		}
		switch {
		case place == nil:
			if message.GetJoin() == nil {
				return status.Error(codes.FailedPrecondition, "the first message must be join")
			}
			if place, err = s.manager.Join(player, message.GetJoin(), c); err == nil {
				close(joined)
			}
		case message.GetClock() != nil:
			c.pong(message.GetClock().GetId())
		default:
			err = place.Handle(message)
		}
		var refused *multiplay.Error
		switch {
		case err == nil:
		case errors.As(err, &refused):
			if refused.Code == "PROTOCOL_ERROR" {
				s.logf("duo: player %s: %s", player.UserID, refused.Message)
			}
			c.Close(refused.Code, refused.Message)
		case errors.Is(err, ErrServerFull):
			return status.Error(codes.ResourceExhausted, "SERVER_FULL")
		default:
			return status.Error(codes.Internal, "SERVER_ERROR")
		}
	}
}

// pacer is a token bucket: rate messages a second on average, twice as many at once.
type pacer struct {
	rate, tokens float64
	last         time.Time
}

// take counts one message and says how long to wait before it is handled.
func (p *pacer) take(now time.Time) time.Duration {
	p.tokens = min(2*p.rate, p.tokens+now.Sub(p.last).Seconds()*p.rate)
	p.last = now
	p.tokens--
	if p.tokens >= 0 {
		return 0
	}
	return time.Duration(-p.tokens / p.rate * float64(time.Second))
}

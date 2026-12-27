package duo

import (
	"errors"
	"io"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	pb "ourtaiko.dev/net/internal/duo/duopb"
	"ourtaiko.dev/net/internal/multiplay"
)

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
	// How long a stream that ends with `closed` has to send what is queued: a player who does not
	// read may still be sending, and would keep it.
	defaultCloseTimeout = 5 * time.Second
)

// StreamConfig is how long a stream may do nothing, and how much it may say. What is zero is
// the default; tests shorten them.
type StreamConfig struct {
	JoinTimeout    time.Duration
	SilenceTimeout time.Duration
	CloseTimeout   time.Duration
	MessageRate    float64
}

// Streams carries players' messages between their streams and a Manager's rooms. The service
// Duo has one, and so has any other whose stream is of the same messages (World.Seat).
type Streams struct {
	StreamConfig
	manager *Manager
	enter   Entrance
	// quit is closed when the server stops: streams that have not asked for a place yet end.
	quit     chan struct{}
	stopOnce sync.Once
}

// Entrance answers a stream's first message with a place: Manager.Join, or Manager.Sit.
type Entrance func(player multiplay.Player, join *pb.Join, conn Conn) (*Place, error)

// NewStreams serves streams that come to the manager's rooms by enter.
func NewStreams(manager *Manager, enter Entrance, cfg StreamConfig) *Streams {
	if cfg.JoinTimeout <= 0 {
		cfg.JoinTimeout = defaultJoinTimeout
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
	return &Streams{StreamConfig: cfg, manager: manager, enter: enter, quit: make(chan struct{})}
}

// Stop ends the streams that have not asked for a place yet. Those that have are ended by the
// rooms (Manager.Close): with the room they are in, or by being refused one.
func (s *Streams) Stop() { s.stopOnce.Do(func() { close(s.quit) }) }

// Serve is one stream of a player the caller has asked who they are (SignIn), from its first
// message until it ends; the error is the status it ends with. The server it comes from must
// take messages as large as ServerOptions says. Three goroutines share the stream: this one
// waits for it to be over; the reader handles the player's messages one at a time, in order;
// the writer sends what the room queued.
func (s *Streams) Serve(stream pb.Duo_ConnectServer, player multiplay.Player) error {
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
	// joining is closed when the player's join goes to the rooms, before they answer it: the
	// player may see the answer before the reader does.
	joining := make(chan struct{})
	readerDone := make(chan error, 1)
	go func() { readerDone <- s.read(stream, c, player, joining) }()

	joinTimer := time.NewTimer(s.JoinTimeout)
	defer joinTimer.Stop()
	silenceTimer := time.NewTimer(s.SilenceTimeout)
	defer silenceTimer.Stop()
	quit, closed := s.quit, c.closed
	var closeTimer <-chan time.Time
	hasAsked := func() bool {
		select {
		case <-joining:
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
			closed, closeTimer = nil, time.After(s.CloseTimeout)
		case <-closeTimer:
			// The player does not read, though they may still be sending.
			return errSlow
		case err := <-readerDone:
			// The player ended the stream, or the reader did with a status.
			if _, closing, _ := c.state(); err == nil && closing {
				select {
				case <-writerDone:
				case <-time.After(s.CloseTimeout):
				}
			}
			return err
		case <-joinTimer.C:
			if ended, _, _ := c.state(); !ended && !hasAsked() {
				return status.Error(codes.DeadlineExceeded, "join was not sent")
			}
		case <-silenceTimer.C:
			// Ending the stream is all there is to do: the reader then tells the room, which
			// keeps the place, and a player who is there after all comes back to it.
			left := s.SilenceTimeout - c.silence()
			if left <= 0 {
				return status.Error(codes.DeadlineExceeded, "SILENT")
			}
			silenceTimer.Reset(left)
		case <-quit:
			// A player whose join is with the rooms is told by them, which are closing.
			quit = nil
			if ended, _, _ := c.state(); !ended && !hasAsked() {
				return status.Error(codes.Unavailable, "SERVER_CLOSING")
			}
		}
	}
}

var errSlow = status.Error(codes.ResourceExhausted, "SLOW_CONSUMER")

// read handles the player's messages until the stream ends. A non-nil error is the status the
// stream ends with.
func (s *Streams) read(stream pb.Duo_ConnectServer, c *streamConn, player multiplay.Player, joining chan struct{}) error {
	pace := pacer{rate: s.MessageRate, tokens: 2 * s.MessageRate, last: time.Now()}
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
			// Only once: a join that is refused ends the stream.
			close(joining)
			place, err = s.enter(player, message.GetJoin(), c)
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
				s.manager.deps.Logf("duo: player %s: %s", player.UserID, refused.Message)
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

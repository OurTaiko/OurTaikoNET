package duo

import (
	"context"
	"errors"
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

// How long the account center may take to answer for a session.
const authTimeout = 10 * time.Second

// How long Stop waits for the streams to end by themselves.
const stopTimeout = 5 * time.Second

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
	StreamConfig
}

// Server is the service and its rooms.
type Server struct {
	pb.UnimplementedDuoServer
	manager      *Manager
	streams      *Streams
	authenticate multiplay.Authenticator
	logf         func(format string, args ...any)
	grpc         *grpc.Server
	listener     net.Listener
	stopOnce     sync.Once
}

// NewServer makes the service; Start makes it listen.
func NewServer(cfg ServerConfig) *Server {
	manager := NewManager(Deps{Catalog: cfg.Catalog, Timings: cfg.Timings, Logf: cfg.Logf, AnyDigest: cfg.AnyDigest})
	s := &Server{manager: manager, streams: NewStreams(manager, manager.Join, cfg.StreamConfig), authenticate: cfg.Authenticate, logf: manager.deps.Logf, grpc: grpc.NewServer(ServerOptions()...)}
	pb.RegisterDuoServer(s.grpc, s)
	return s
}

// ServerOptions are the settings of a gRPC server that Streams are served by.
func ServerOptions() []grpc.ServerOption {
	return []grpc.ServerOption{
		// Pings keep NAT and proxies from dropping a quiet stream.
		grpc.KeepaliveParams(keepalive.ServerParameters{Time: 30 * time.Second, Timeout: 10 * time.Second}),
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{MinTime: 5 * time.Second, PermitWithoutStream: true}),
		grpc.MaxRecvMsgSize(maxMessageBytes),
	}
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
		s.streams.Stop()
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

// SignIn is whose stream it is, by its `authorization` metadata. An error is the gRPC status
// the stream ends with.
func SignIn(ctx context.Context, authenticate multiplay.Authenticator, logf func(format string, args ...any)) (multiplay.Player, error) {
	token := bearer(ctx)
	if token == "" {
		return multiplay.Player{}, status.Error(codes.Unauthenticated, "AUTH_REQUIRED")
	}
	authCtx, cancel := context.WithTimeout(ctx, authTimeout)
	defer cancel()
	player, err := authenticate(authCtx, token)
	if errors.Is(err, multiplay.ErrUnauthenticated) || err == nil && player.UserID == "" {
		return multiplay.Player{}, status.Error(codes.Unauthenticated, "AUTH_REQUIRED")
	}
	if err != nil {
		if ctx.Err() == nil {
			logf("duo: the site could not be asked whose session it is: %v", err)
		}
		return multiplay.Player{}, status.Error(codes.Unavailable, "AUTH_UNAVAILABLE")
	}
	return player, nil
}

// Connect is one player's stream.
func (s *Server) Connect(stream pb.Duo_ConnectServer) error {
	player, err := SignIn(stream.Context(), s.authenticate, s.logf)
	if err != nil {
		return err
	}
	return s.streams.Serve(stream, player)
}

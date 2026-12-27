package duo

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/grpc"
	pb "ourtaiko.dev/net/internal/duo/duopb"
	"ourtaiko.dev/net/internal/multiplay"
)

// heldStream is a player's stream without a connection, for synctest: goroutines that wait for
// the network never count as idle there.
type heldStream struct {
	grpc.ServerStream
	ctx  context.Context
	in   chan *pb.ClientMessage
	sent []*pb.ServerMessage // the writer's own while Serve runs
}

func (s *heldStream) Context() context.Context { return s.ctx }

func (s *heldStream) Send(m *pb.ServerMessage) error {
	s.sent = append(s.sent, m)
	return nil
}

func (s *heldStream) Recv() (*pb.ClientMessage, error) {
	select {
	case m := <-s.in:
		return m, nil
	case <-s.ctx.Done():
		return nil, s.ctx.Err()
	}
}

// A room answers a player before the stream's reader is back from the join: a player who has
// seen the room must not be taken for one who has no place yet.
func TestAPlayerTheRoomHasAnsweredHasAPlace(t *testing.T) {
	const joinTimeout = time.Second
	for name, meanwhile := range map[string]func(*Streams){
		"the server stops":         func(s *Streams) { s.Stop() },
		"the time to join is over": func(*Streams) { time.Sleep(2 * joinTimeout) }, // of synctest's clock
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m := NewManager(Deps{Catalog: &twoSongs{}, Logf: t.Logf})
				back := make(chan struct{})
				streams := NewStreams(m, func(player multiplay.Player, join *pb.Join, conn Conn) (*Place, error) {
					place, err := m.Join(player, join, conn)
					<-back
					return place, err
				}, StreamConfig{JoinTimeout: joinTimeout})
				ctx, cancel := context.WithCancel(t.Context())
				stream := &heldStream{ctx: ctx, in: make(chan *pb.ClientMessage, 1)}
				ended := make(chan error, 1)
				go func() { ended <- streams.Serve(stream, alice) }()
				stream.in <- message(private())
				synctest.Wait()

				meanwhile(streams)
				synctest.Wait()
				m.Close()
				err := <-ended
				close(back)
				cancel()
				if err != nil {
					t.Fatalf("the stream ended with %v, not by its room", err)
				}
				if last := stream.sent[len(stream.sent)-1].GetClosed(); last.GetCode() != "DRAINING" {
					t.Fatalf("the player was not told why: %v", stream.sent)
				}
			})
		})
	}
}

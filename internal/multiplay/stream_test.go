package multiplay

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	pb "ourtaiko.dev/net/internal/multiplay/multiplaypb"
)

// heldStream is a player's stream without a connection, for synctest: goroutines that wait for
// the network never count as idle there.
type heldStream struct {
	grpc.ServerStream
	ctx  context.Context
	in   chan *pb.ClientMessage
	sent []*pb.ServerMessage // the writer's own while Connect runs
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

// Once a player's join is with the rooms, it is they who answer it and end the stream: the player
// may have seen the room before the stream's reader is back from the join.
func TestAJoinUnderWayIsTheRoomsToAnswer(t *testing.T) {
	const joinTimeout = time.Second
	for name, meanwhile := range map[string]func(*Server){
		"the server stops":         func(s *Server) { close(s.quit) },             // as Stop begins
		"the time to join is over": func(*Server) { time.Sleep(2 * joinTimeout) }, // of synctest's clock
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := NewServer(ServerConfig{Catalog: staticCatalog{}, Authenticate: testAccounts, Logf: t.Logf, JoinTimeout: joinTimeout})
				// The join is held where the room gets its number.
				goOn := make(chan struct{})
				s.manager.deps.Intn = func(int) int {
					<-goOn
					return 0
				}
				ctx, cancel := context.WithCancel(metadata.NewIncomingContext(t.Context(), metadata.Pairs("authorization", "Bearer "+aliceToken)))
				stream := &heldStream{ctx: ctx, in: make(chan *pb.ClientMessage, 1)}
				ended := make(chan error, 1)
				go func() { ended <- s.Connect(stream) }()
				stream.in <- joinPrivate()
				synctest.Wait()

				meanwhile(s)
				synctest.Wait()
				close(goOn)
				synctest.Wait()
				s.manager.Close()
				err := <-ended
				cancel()
				if err != nil {
					t.Fatalf("the stream ended with %v, not by its room", err)
				}
				if last := stream.sent[len(stream.sent)-1].GetClosed(); last.GetCode() != "ROOM_CLOSED" {
					t.Fatalf("the player was not told why: %v", stream.sent)
				}
			})
		})
	}
}

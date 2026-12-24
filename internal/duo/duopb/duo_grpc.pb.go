// Remote two-player play (遠隔ふたり): two players, each at their own machine, play songs together.
// Served by OurTaikoNet's program cmd/duo; apart from Multi-Enso (ourtaiko.multiplay.v1).
//
// One bidirectional stream per player. The first ClientMessage must be `join`; the server answers
// with `welcome`, then with a `room` snapshot whenever anything in the room changes.
//
// Authentication: gRPC metadata `authorization: Bearer <game session>`, as for Multi-Enso.
//
// Phases of a round:
//   WAITING   one player; the other has not come. SEAT_1P opened the room, SEAT_2P joined it (a
//             quick match: the server gives the seats). Seats never change once both are there.
//   SELECT    `chooser` picks a song (`pick_song`); the other waits.
//   SETUP     both see the song; each sends `set_setup` (course, options) and `ready`. Either may take
//             ready back. The chooser may send `unpick_song`, which returns to SELECT.
//   LOADING   both setups are fixed. Each client downloads the song and sends `prepared` with what only
//             it knows of its own seat (the notes ランダム flipped). With both, each builds both seats'
//             charts and sends `loaded` with a digest of each. The server compares them seat by seat:
//             this client's 1P with the other's 1P, and 2P with 2P.
//   STARTING  `start_play` names the match and the server time of song time 0. Each answers
//             `start_answer`. A refusal, or no answer in time, voids it: the match id is never used and
//             the room returns to SETUP with neither ready.
//   PLAYING   inputs are relayed; no pause and no restart.
//   RESULT    each has finished or left the play. Both `again` begins the next SELECT.
//
// The chooser alternates after each completed song (both finished), and at no other time: a failed
// load, a ready taken back or a reconnect does not move it. In RESULT `chooser` is already the next
// song's. Every message about a round carries its `round`, and every message about a play its
// `match_id`; those of another round, match or phase are dropped. `round` starts at 1 and is new each
// time a song is picked and each time a round falls back to SETUP; taking a song back or beginning the
// next SELECT keeps it.
//
// Order. The server's messages to one player come in the order things happened, except `clock`, which
// waits for nothing. What a change says besides the room's state (`welcome`, `start_play`, `notice`,
// `partner_finish`) comes before the `room` that shows it. `inputs` go by their match_id alone: the
// partner's first may come before the room shows PLAYING.
//
// Losing the connection. A stream that says nothing for 15 s is ended: send `clock` every 5 s or more
// often, in every phase. A stream that ends without `leave` keeps the player's place for
// Welcome.reconnect_ms (Member.connected is false); `join` with `resume` takes it back, in any phase,
// also while the old stream still seems open (that one is closed REPLACED). `welcome` then says what
// the server has of the player's own batches, and is followed by what the player missed: `start_play`
// when it is still to be answered (answer it, again if need be), the partner's batches after
// `have_batch`, their `partner_finish`, and the room. The player sends their own batches after
// `acked_batch`, and `finish` if they had.
//
// One who comes back to the WAITING of a quick match may find that somebody else has asked for one
// meanwhile and waits too: the two are paired then, and the seat in this `welcome` may be another than
// in the first. Always go by the last `welcome`.
//
// Without a token. A game that was started again, or that never got its first `welcome`, has no token
// and joins as if for the first time; where the account still has its place it gets that back, with a
// `welcome` as on a first join:
//   room_code    of the room the place is in, in any phase. Only for the player who opened the room, and
//                only while their old stream is open, it is SAME_ACCOUNT.
//   quick_match  when it was paired already and no song has been picked in the room yet.
// Since such a game knows nothing of the round, nobody waits for it: in SETUP it is not `ready` any
// more, LOADING and STARTING fall back to SETUP (LOAD_FAILED, START_VOIDED), and in PLAYING it has
// `left_play` (unless it had finished) and waits for RESULT with nothing to play. In every other case a
// new `join` that is accepted gives the account's old place up: an account has one.
//
// Leaving for good (`leave`, or away too long) during PLAYING lets the other play on: the member has
// `left_play` (unless they had finished) and is not `connected`, and `again` or their own leaving
// closes the room. In RESULT it is the same while the other is not connected but may still come back,
// so that they get the partner's last batches and `partner_finish`. Otherwise it closes the room at
// once (PARTNER_LEFT).
//
// The server parses no chart and stores no score: each game sends its own score and recording to the
// site with the match id and its seat.

// Code generated by protoc-gen-go-grpc. DO NOT EDIT.
// versions:
// - protoc-gen-go-grpc v1.6.2
// - protoc             v7.36.2
// source: ourtaiko/duo/v1/duo.proto

package duopb

import (
	context "context"
	grpc "google.golang.org/grpc"
	codes "google.golang.org/grpc/codes"
	status "google.golang.org/grpc/status"
)

// This is a compile-time assertion to ensure that this generated file
// is compatible with the grpc package it is being compiled against.
// Requires gRPC-Go v1.64.0 or later.
const _ = grpc.SupportPackageIsVersion9

const (
	Duo_Connect_FullMethodName = "/ourtaiko.duo.v1.Duo/Connect"
)

// DuoClient is the client API for Duo service.
//
// For semantics around ctx use and closing/ending streaming RPCs, please refer to https://pkg.go.dev/google.golang.org/grpc/?tab=doc#ClientConn.NewStream.
type DuoClient interface {
	Connect(ctx context.Context, opts ...grpc.CallOption) (grpc.BidiStreamingClient[ClientMessage, ServerMessage], error)
}

type duoClient struct {
	cc grpc.ClientConnInterface
}

func NewDuoClient(cc grpc.ClientConnInterface) DuoClient {
	return &duoClient{cc}
}

func (c *duoClient) Connect(ctx context.Context, opts ...grpc.CallOption) (grpc.BidiStreamingClient[ClientMessage, ServerMessage], error) {
	cOpts := append([]grpc.CallOption{grpc.StaticMethod()}, opts...)
	stream, err := c.cc.NewStream(ctx, &Duo_ServiceDesc.Streams[0], Duo_Connect_FullMethodName, cOpts...)
	if err != nil {
		return nil, err
	}
	x := &grpc.GenericClientStream[ClientMessage, ServerMessage]{ClientStream: stream}
	return x, nil
}

// This type alias is provided for backwards compatibility with existing code that references the prior non-generic stream type by name.
type Duo_ConnectClient = grpc.BidiStreamingClient[ClientMessage, ServerMessage]

// DuoServer is the server API for Duo service.
// All implementations must embed UnimplementedDuoServer
// for forward compatibility.
type DuoServer interface {
	Connect(grpc.BidiStreamingServer[ClientMessage, ServerMessage]) error
	mustEmbedUnimplementedDuoServer()
}

// UnimplementedDuoServer must be embedded to have
// forward compatible implementations.
//
// NOTE: this should be embedded by value instead of pointer to avoid a nil
// pointer dereference when methods are called.
type UnimplementedDuoServer struct{}

func (UnimplementedDuoServer) Connect(grpc.BidiStreamingServer[ClientMessage, ServerMessage]) error {
	return status.Error(codes.Unimplemented, "method Connect not implemented")
}
func (UnimplementedDuoServer) mustEmbedUnimplementedDuoServer() {}
func (UnimplementedDuoServer) testEmbeddedByValue()             {}

// UnsafeDuoServer may be embedded to opt out of forward compatibility for this service.
// Use of this interface is not recommended, as added methods to DuoServer will
// result in compilation errors.
type UnsafeDuoServer interface {
	mustEmbedUnimplementedDuoServer()
}

func RegisterDuoServer(s grpc.ServiceRegistrar, srv DuoServer) {
	// If the following call panics, it indicates UnimplementedDuoServer was
	// embedded by pointer and is nil.  This will cause panics if an
	// unimplemented method is ever invoked, so we test this at initialization
	// time to prevent it from happening at runtime later due to I/O.
	if t, ok := srv.(interface{ testEmbeddedByValue() }); ok {
		t.testEmbeddedByValue()
	}
	s.RegisterService(&Duo_ServiceDesc, srv)
}

func _Duo_Connect_Handler(srv interface{}, stream grpc.ServerStream) error {
	return srv.(DuoServer).Connect(&grpc.GenericServerStream[ClientMessage, ServerMessage]{ServerStream: stream})
}

// This type alias is provided for backwards compatibility with existing code that references the prior non-generic stream type by name.
type Duo_ConnectServer = grpc.BidiStreamingServer[ClientMessage, ServerMessage]

// Duo_ServiceDesc is the grpc.ServiceDesc for Duo service.
// It's only intended for direct use with grpc.RegisterService,
// and not to be introspected or modified (even as a copy)
var Duo_ServiceDesc = grpc.ServiceDesc{
	ServiceName: "ourtaiko.duo.v1.Duo",
	HandlerType: (*DuoServer)(nil),
	Methods:     []grpc.MethodDesc{},
	Streams: []grpc.StreamDesc{
		{
			StreamName:    "Connect",
			Handler:       _Duo_Connect_Handler,
			ServerStreams: true,
			ClientStreams: true,
		},
	},
	Metadata: "ourtaiko/duo/v1/duo.proto",
}

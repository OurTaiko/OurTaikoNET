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

// Code generated by protoc-gen-go. DO NOT EDIT.
// versions:
// 	protoc-gen-go v1.36.12
// 	protoc        v7.36.2
// source: ourtaiko/duo/v1/duo.proto

package duopb

import (
	protoreflect "google.golang.org/protobuf/reflect/protoreflect"
	protoimpl "google.golang.org/protobuf/runtime/protoimpl"
	reflect "reflect"
	sync "sync"
	unsafe "unsafe"
)

const (
	// Verify that this generated code is sufficiently up-to-date.
	_ = protoimpl.EnforceVersion(20 - protoimpl.MinVersion)
	// Verify that runtime/protoimpl is sufficiently up-to-date.
	_ = protoimpl.EnforceVersion(protoimpl.MaxVersion - 20)
)

type Seat int32

const (
	Seat_SEAT_UNSPECIFIED Seat = 0
	Seat_SEAT_1P          Seat = 1
	Seat_SEAT_2P          Seat = 2
)

// Enum value maps for Seat.
var (
	Seat_name = map[int32]string{
		0: "SEAT_UNSPECIFIED",
		1: "SEAT_1P",
		2: "SEAT_2P",
	}
	Seat_value = map[string]int32{
		"SEAT_UNSPECIFIED": 0,
		"SEAT_1P":          1,
		"SEAT_2P":          2,
	}
)

func (x Seat) Enum() *Seat {
	p := new(Seat)
	*p = x
	return p
}

func (x Seat) String() string {
	return protoimpl.X.EnumStringOf(x.Descriptor(), protoreflect.EnumNumber(x))
}

func (Seat) Descriptor() protoreflect.EnumDescriptor {
	return file_ourtaiko_duo_v1_duo_proto_enumTypes[0].Descriptor()
}

func (Seat) Type() protoreflect.EnumType {
	return &file_ourtaiko_duo_v1_duo_proto_enumTypes[0]
}

func (x Seat) Number() protoreflect.EnumNumber {
	return protoreflect.EnumNumber(x)
}

// Deprecated: Use Seat.Descriptor instead.
func (Seat) EnumDescriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{0}
}

type Phase int32

const (
	Phase_PHASE_UNSPECIFIED Phase = 0
	Phase_WAITING           Phase = 1
	Phase_SELECT            Phase = 2
	Phase_SETUP             Phase = 3
	Phase_LOADING           Phase = 4
	Phase_STARTING          Phase = 5
	Phase_PLAYING           Phase = 6
	Phase_RESULT            Phase = 7
)

// Enum value maps for Phase.
var (
	Phase_name = map[int32]string{
		0: "PHASE_UNSPECIFIED",
		1: "WAITING",
		2: "SELECT",
		3: "SETUP",
		4: "LOADING",
		5: "STARTING",
		6: "PLAYING",
		7: "RESULT",
	}
	Phase_value = map[string]int32{
		"PHASE_UNSPECIFIED": 0,
		"WAITING":           1,
		"SELECT":            2,
		"SETUP":             3,
		"LOADING":           4,
		"STARTING":          5,
		"PLAYING":           6,
		"RESULT":            7,
	}
)

func (x Phase) Enum() *Phase {
	p := new(Phase)
	*p = x
	return p
}

func (x Phase) String() string {
	return protoimpl.X.EnumStringOf(x.Descriptor(), protoreflect.EnumNumber(x))
}

func (Phase) Descriptor() protoreflect.EnumDescriptor {
	return file_ourtaiko_duo_v1_duo_proto_enumTypes[1].Descriptor()
}

func (Phase) Type() protoreflect.EnumType {
	return &file_ourtaiko_duo_v1_duo_proto_enumTypes[1]
}

func (x Phase) Number() protoreflect.EnumNumber {
	return protoreflect.EnumNumber(x)
}

// Deprecated: Use Phase.Descriptor instead.
func (Phase) EnumDescriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{1}
}

type ClientMessage struct {
	state protoimpl.MessageState `protogen:"open.v1"`
	// Types that are valid to be assigned to Kind:
	//
	//	*ClientMessage_Join
	//	*ClientMessage_Leave
	//	*ClientMessage_PickSong
	//	*ClientMessage_UnpickSong
	//	*ClientMessage_SetSetup
	//	*ClientMessage_Prepared
	//	*ClientMessage_Loaded
	//	*ClientMessage_StartAnswer
	//	*ClientMessage_Inputs
	//	*ClientMessage_Finish
	//	*ClientMessage_Abandon
	//	*ClientMessage_Again
	//	*ClientMessage_Clock
	Kind          isClientMessage_Kind `protobuf_oneof:"kind"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *ClientMessage) Reset() {
	*x = ClientMessage{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[0]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *ClientMessage) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*ClientMessage) ProtoMessage() {}

func (x *ClientMessage) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[0]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use ClientMessage.ProtoReflect.Descriptor instead.
func (*ClientMessage) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{0}
}

func (x *ClientMessage) GetKind() isClientMessage_Kind {
	if x != nil {
		return x.Kind
	}
	return nil
}

func (x *ClientMessage) GetJoin() *Join {
	if x != nil {
		if x, ok := x.Kind.(*ClientMessage_Join); ok {
			return x.Join
		}
	}
	return nil
}

func (x *ClientMessage) GetLeave() *Leave {
	if x != nil {
		if x, ok := x.Kind.(*ClientMessage_Leave); ok {
			return x.Leave
		}
	}
	return nil
}

func (x *ClientMessage) GetPickSong() *PickSong {
	if x != nil {
		if x, ok := x.Kind.(*ClientMessage_PickSong); ok {
			return x.PickSong
		}
	}
	return nil
}

func (x *ClientMessage) GetUnpickSong() *UnpickSong {
	if x != nil {
		if x, ok := x.Kind.(*ClientMessage_UnpickSong); ok {
			return x.UnpickSong
		}
	}
	return nil
}

func (x *ClientMessage) GetSetSetup() *SetSetup {
	if x != nil {
		if x, ok := x.Kind.(*ClientMessage_SetSetup); ok {
			return x.SetSetup
		}
	}
	return nil
}

func (x *ClientMessage) GetPrepared() *Prepared {
	if x != nil {
		if x, ok := x.Kind.(*ClientMessage_Prepared); ok {
			return x.Prepared
		}
	}
	return nil
}

func (x *ClientMessage) GetLoaded() *Loaded {
	if x != nil {
		if x, ok := x.Kind.(*ClientMessage_Loaded); ok {
			return x.Loaded
		}
	}
	return nil
}

func (x *ClientMessage) GetStartAnswer() *StartAnswer {
	if x != nil {
		if x, ok := x.Kind.(*ClientMessage_StartAnswer); ok {
			return x.StartAnswer
		}
	}
	return nil
}

func (x *ClientMessage) GetInputs() *InputBatch {
	if x != nil {
		if x, ok := x.Kind.(*ClientMessage_Inputs); ok {
			return x.Inputs
		}
	}
	return nil
}

func (x *ClientMessage) GetFinish() *FinishPlay {
	if x != nil {
		if x, ok := x.Kind.(*ClientMessage_Finish); ok {
			return x.Finish
		}
	}
	return nil
}

func (x *ClientMessage) GetAbandon() *AbandonPlay {
	if x != nil {
		if x, ok := x.Kind.(*ClientMessage_Abandon); ok {
			return x.Abandon
		}
	}
	return nil
}

func (x *ClientMessage) GetAgain() *Again {
	if x != nil {
		if x, ok := x.Kind.(*ClientMessage_Again); ok {
			return x.Again
		}
	}
	return nil
}

func (x *ClientMessage) GetClock() *ClockPing {
	if x != nil {
		if x, ok := x.Kind.(*ClientMessage_Clock); ok {
			return x.Clock
		}
	}
	return nil
}

type isClientMessage_Kind interface {
	isClientMessage_Kind()
}

type ClientMessage_Join struct {
	Join *Join `protobuf:"bytes,1,opt,name=join,proto3,oneof"`
}

type ClientMessage_Leave struct {
	Leave *Leave `protobuf:"bytes,2,opt,name=leave,proto3,oneof"`
}

type ClientMessage_PickSong struct {
	PickSong *PickSong `protobuf:"bytes,3,opt,name=pick_song,json=pickSong,proto3,oneof"`
}

type ClientMessage_UnpickSong struct {
	UnpickSong *UnpickSong `protobuf:"bytes,4,opt,name=unpick_song,json=unpickSong,proto3,oneof"`
}

type ClientMessage_SetSetup struct {
	SetSetup *SetSetup `protobuf:"bytes,5,opt,name=set_setup,json=setSetup,proto3,oneof"`
}

type ClientMessage_Prepared struct {
	Prepared *Prepared `protobuf:"bytes,6,opt,name=prepared,proto3,oneof"`
}

type ClientMessage_Loaded struct {
	Loaded *Loaded `protobuf:"bytes,7,opt,name=loaded,proto3,oneof"`
}

type ClientMessage_StartAnswer struct {
	StartAnswer *StartAnswer `protobuf:"bytes,8,opt,name=start_answer,json=startAnswer,proto3,oneof"`
}

type ClientMessage_Inputs struct {
	Inputs *InputBatch `protobuf:"bytes,9,opt,name=inputs,proto3,oneof"`
}

type ClientMessage_Finish struct {
	Finish *FinishPlay `protobuf:"bytes,10,opt,name=finish,proto3,oneof"`
}

type ClientMessage_Abandon struct {
	Abandon *AbandonPlay `protobuf:"bytes,11,opt,name=abandon,proto3,oneof"`
}

type ClientMessage_Again struct {
	Again *Again `protobuf:"bytes,12,opt,name=again,proto3,oneof"`
}

type ClientMessage_Clock struct {
	Clock *ClockPing `protobuf:"bytes,13,opt,name=clock,proto3,oneof"`
}

func (*ClientMessage_Join) isClientMessage_Kind() {}

func (*ClientMessage_Leave) isClientMessage_Kind() {}

func (*ClientMessage_PickSong) isClientMessage_Kind() {}

func (*ClientMessage_UnpickSong) isClientMessage_Kind() {}

func (*ClientMessage_SetSetup) isClientMessage_Kind() {}

func (*ClientMessage_Prepared) isClientMessage_Kind() {}

func (*ClientMessage_Loaded) isClientMessage_Kind() {}

func (*ClientMessage_StartAnswer) isClientMessage_Kind() {}

func (*ClientMessage_Inputs) isClientMessage_Kind() {}

func (*ClientMessage_Finish) isClientMessage_Kind() {}

func (*ClientMessage_Abandon) isClientMessage_Kind() {}

func (*ClientMessage_Again) isClientMessage_Kind() {}

func (*ClientMessage_Clock) isClientMessage_Kind() {}

type Join struct {
	state protoimpl.MessageState `protogen:"open.v1"`
	// Types that are valid to be assigned to Target:
	//
	//	*Join_QuickMatch
	//	*Join_CreatePrivate
	//	*Join_RoomCode
	//	*Join_Resume
	//	*Join_SeatTicket
	Target isJoin_Target `protobuf_oneof:"target"`
	// Protocol version the client speaks (currently 1).
	Protocol int32 `protobuf:"varint,5,opt,name=protocol,proto3" json:"protocol,omitempty"`
	// Version of the game's judging and chart rules. Two players must have the same; quick match
	// pairs only those, a room number of another version is refused (closed RULES_MISMATCH).
	Rules         int32 `protobuf:"varint,6,opt,name=rules,proto3" json:"rules,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *Join) Reset() {
	*x = Join{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[1]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *Join) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*Join) ProtoMessage() {}

func (x *Join) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[1]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use Join.ProtoReflect.Descriptor instead.
func (*Join) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{1}
}

func (x *Join) GetTarget() isJoin_Target {
	if x != nil {
		return x.Target
	}
	return nil
}

func (x *Join) GetQuickMatch() *QuickMatch {
	if x != nil {
		if x, ok := x.Target.(*Join_QuickMatch); ok {
			return x.QuickMatch
		}
	}
	return nil
}

func (x *Join) GetCreatePrivate() *CreatePrivate {
	if x != nil {
		if x, ok := x.Target.(*Join_CreatePrivate); ok {
			return x.CreatePrivate
		}
	}
	return nil
}

func (x *Join) GetRoomCode() string {
	if x != nil {
		if x, ok := x.Target.(*Join_RoomCode); ok {
			return x.RoomCode
		}
	}
	return ""
}

func (x *Join) GetResume() *Resume {
	if x != nil {
		if x, ok := x.Target.(*Join_Resume); ok {
			return x.Resume
		}
	}
	return nil
}

func (x *Join) GetSeatTicket() string {
	if x != nil {
		if x, ok := x.Target.(*Join_SeatTicket); ok {
			return x.SeatTicket
		}
	}
	return ""
}

func (x *Join) GetProtocol() int32 {
	if x != nil {
		return x.Protocol
	}
	return 0
}

func (x *Join) GetRules() int32 {
	if x != nil {
		return x.Rules
	}
	return 0
}

type isJoin_Target interface {
	isJoin_Target()
}

type Join_QuickMatch struct {
	QuickMatch *QuickMatch `protobuf:"bytes,1,opt,name=quick_match,json=quickMatch,proto3,oneof"`
}

type Join_CreatePrivate struct {
	CreatePrivate *CreatePrivate `protobuf:"bytes,2,opt,name=create_private,json=createPrivate,proto3,oneof"`
}

type Join_RoomCode struct {
	// The 5-digit number of a private room that is waiting, or that the account has its place in (see
	// "Without a token"). After 10 numbers in a minute that let the account in nowhere, every number is
	// ROOM_NOT_FOUND to it for the rest of that minute.
	RoomCode string `protobuf:"bytes,3,opt,name=room_code,json=roomCode,proto3,oneof"`
}

type Join_Resume struct {
	// Back to the room after a lost connection.
	Resume *Resume `protobuf:"bytes,4,opt,name=resume,proto3,oneof"`
}

type Join_SeatTicket struct {
	// World mode's Seat stream only (ourtaiko.world.v1): the seat at a cabinet that World.Connect gave the
	// ticket for. A cabinet's room may have one seat: `members` has one, nobody's `inputs` come and there
	// is no `partner_finish`; `loaded` needs that seat's digest alone. Until it is too old (30 s) the
	// same account may join with it again, as often as it takes to hear `welcome`: it has the seat as
	// after a lost connection, and the stream before ends with REPLACED. A ticket that is too old, was
	// followed by another, or is for a seat that was left or taken back: `closed` ROOM_NOT_FOUND. The
	// service Duo refuses it (PROTOCOL_ERROR).
	SeatTicket string `protobuf:"bytes,7,opt,name=seat_ticket,json=seatTicket,proto3,oneof"`
}

func (*Join_QuickMatch) isJoin_Target() {}

func (*Join_CreatePrivate) isJoin_Target() {}

func (*Join_RoomCode) isJoin_Target() {}

func (*Join_Resume) isJoin_Target() {}

func (*Join_SeatTicket) isJoin_Target() {}

type QuickMatch struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *QuickMatch) Reset() {
	*x = QuickMatch{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[2]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *QuickMatch) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*QuickMatch) ProtoMessage() {}

func (x *QuickMatch) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[2]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use QuickMatch.ProtoReflect.Descriptor instead.
func (*QuickMatch) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{2}
}

type CreatePrivate struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *CreatePrivate) Reset() {
	*x = CreatePrivate{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[3]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *CreatePrivate) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*CreatePrivate) ProtoMessage() {}

func (x *CreatePrivate) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[3]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use CreatePrivate.ProtoReflect.Descriptor instead.
func (*CreatePrivate) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{3}
}

type Resume struct {
	state protoimpl.MessageState `protogen:"open.v1"`
	// Welcome.resume_token of this session; only the same account may use it.
	Token string `protobuf:"bytes,1,opt,name=token,proto3" json:"token,omitempty"`
	// The match the client is in, and the last batch of the partner's it holds with none missing
	// before it. The server sends those after it again.
	MatchId       string `protobuf:"bytes,2,opt,name=match_id,json=matchId,proto3" json:"match_id,omitempty"`
	HaveBatch     uint32 `protobuf:"varint,3,opt,name=have_batch,json=haveBatch,proto3" json:"have_batch,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *Resume) Reset() {
	*x = Resume{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[4]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *Resume) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*Resume) ProtoMessage() {}

func (x *Resume) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[4]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use Resume.ProtoReflect.Descriptor instead.
func (*Resume) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{4}
}

func (x *Resume) GetToken() string {
	if x != nil {
		return x.Token
	}
	return ""
}

func (x *Resume) GetMatchId() string {
	if x != nil {
		return x.MatchId
	}
	return ""
}

func (x *Resume) GetHaveBatch() uint32 {
	if x != nil {
		return x.HaveBatch
	}
	return 0
}

// Leaves the room for good, or stops waiting for a partner. When one came at the same moment, the
// `room` of the pair may still arrive before `closed` LEFT: the player is out either way.
type Leave struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *Leave) Reset() {
	*x = Leave{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[5]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *Leave) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*Leave) ProtoMessage() {}

func (x *Leave) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[5]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use Leave.ProtoReflect.Descriptor instead.
func (*Leave) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{5}
}

// A pick sent while the one before is still being looked up replaces it.
type PickSong struct {
	state protoimpl.MessageState `protogen:"open.v1"`
	Round int32                  `protobuf:"varint,1,opt,name=round,proto3" json:"round,omitempty"`
	// The site's source ("fanmade", "official") and the chart's id.
	Source        string `protobuf:"bytes,2,opt,name=source,proto3" json:"source,omitempty"`
	ChartId       string `protobuf:"bytes,3,opt,name=chart_id,json=chartId,proto3" json:"chart_id,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *PickSong) Reset() {
	*x = PickSong{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[6]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *PickSong) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*PickSong) ProtoMessage() {}

func (x *PickSong) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[6]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use PickSong.ProtoReflect.Descriptor instead.
func (*PickSong) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{6}
}

func (x *PickSong) GetRound() int32 {
	if x != nil {
		return x.Round
	}
	return 0
}

func (x *PickSong) GetSource() string {
	if x != nil {
		return x.Source
	}
	return ""
}

func (x *PickSong) GetChartId() string {
	if x != nil {
		return x.ChartId
	}
	return ""
}

type UnpickSong struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Round         int32                  `protobuf:"varint,1,opt,name=round,proto3" json:"round,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *UnpickSong) Reset() {
	*x = UnpickSong{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[7]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *UnpickSong) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*UnpickSong) ProtoMessage() {}

func (x *UnpickSong) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[7]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use UnpickSong.ProtoReflect.Descriptor instead.
func (*UnpickSong) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{7}
}

func (x *UnpickSong) GetRound() int32 {
	if x != nil {
		return x.Round
	}
	return 0
}

// How a seat plays. The block is the one SeatBlocks.Reads(together: true) gives for the seat, named as
// the catalog has it.
type Setup struct {
	state protoimpl.MessageState `protogen:"open.v1"`
	// Easy, Normal, Hard, Oni or Edit; single, p1 or p2.
	Course       string `protobuf:"bytes,1,opt,name=course,proto3" json:"course,omitempty"`
	Side         string `protobuf:"bytes,2,opt,name=side,proto3" json:"side,omitempty"`
	DifficultyId int64  `protobuf:"varint,3,opt,name=difficulty_id,json=difficultyId,proto3" json:"difficulty_id,omitempty"`
	ChartHash    string `protobuf:"bytes,4,opt,name=chart_hash,json=chartHash,proto3" json:"chart_hash,omitempty"`
	Level        int32  `protobuf:"varint,5,opt,name=level,proto3" json:"level,omitempty"`
	// PlayRecord's options: speed in tenths, あべこべ, ドロン, ランダム's RandomMode.
	Speed         int32 `protobuf:"varint,6,opt,name=speed,proto3" json:"speed,omitempty"`
	Inverse       bool  `protobuf:"varint,7,opt,name=inverse,proto3" json:"inverse,omitempty"`
	Display       bool  `protobuf:"varint,8,opt,name=display,proto3" json:"display,omitempty"`
	Random        int32 `protobuf:"varint,9,opt,name=random,proto3" json:"random,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *Setup) Reset() {
	*x = Setup{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[8]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *Setup) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*Setup) ProtoMessage() {}

func (x *Setup) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[8]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use Setup.ProtoReflect.Descriptor instead.
func (*Setup) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{8}
}

func (x *Setup) GetCourse() string {
	if x != nil {
		return x.Course
	}
	return ""
}

func (x *Setup) GetSide() string {
	if x != nil {
		return x.Side
	}
	return ""
}

func (x *Setup) GetDifficultyId() int64 {
	if x != nil {
		return x.DifficultyId
	}
	return 0
}

func (x *Setup) GetChartHash() string {
	if x != nil {
		return x.ChartHash
	}
	return ""
}

func (x *Setup) GetLevel() int32 {
	if x != nil {
		return x.Level
	}
	return 0
}

func (x *Setup) GetSpeed() int32 {
	if x != nil {
		return x.Speed
	}
	return 0
}

func (x *Setup) GetInverse() bool {
	if x != nil {
		return x.Inverse
	}
	return false
}

func (x *Setup) GetDisplay() bool {
	if x != nil {
		return x.Display
	}
	return false
}

func (x *Setup) GetRandom() int32 {
	if x != nil {
		return x.Random
	}
	return 0
}

type SetSetup struct {
	state protoimpl.MessageState `protogen:"open.v1"`
	Round int32                  `protobuf:"varint,1,opt,name=round,proto3" json:"round,omitempty"`
	// Unset: the one sent last stands. It stands too when a round falls back to SETUP. A message that
	// changes nothing is not answered with a `room`; the same goes for `again`.
	Setup         *Setup `protobuf:"bytes,2,opt,name=setup,proto3" json:"setup,omitempty"`
	Ready         bool   `protobuf:"varint,3,opt,name=ready,proto3" json:"ready,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *SetSetup) Reset() {
	*x = SetSetup{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[9]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *SetSetup) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*SetSetup) ProtoMessage() {}

func (x *SetSetup) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[9]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use SetSetup.ProtoReflect.Descriptor instead.
func (*SetSetup) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{9}
}

func (x *SetSetup) GetRound() int32 {
	if x != nil {
		return x.Round
	}
	return 0
}

func (x *SetSetup) GetSetup() *Setup {
	if x != nil {
		return x.Setup
	}
	return nil
}

func (x *SetSetup) GetReady() bool {
	if x != nil {
		return x.Ready
	}
	return false
}

type Prepared struct {
	state protoimpl.MessageState `protogen:"open.v1"`
	Round int32                  `protobuf:"varint,1,opt,name=round,proto3" json:"round,omitempty"`
	// False: the song could not be downloaded or read; the round falls back to SETUP.
	Ok    bool   `protobuf:"varint,2,opt,name=ok,proto3" json:"ok,omitempty"`
	Error string `protobuf:"bytes,3,opt,name=error,proto3" json:"error,omitempty"`
	// Of the audio file the client will play; the server compares the two (AUDIO_MISMATCH).
	AudioHash string `protobuf:"bytes,4,opt,name=audio_hash,json=audioHash,proto3" json:"audio_hash,omitempty"`
	// Indexes of the notes ランダム flipped in the client's own chart, ascending. At a seat taken with a
	// seat_ticket each is below 100000.
	Flipped       []int32 `protobuf:"varint,5,rep,packed,name=flipped,proto3" json:"flipped,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *Prepared) Reset() {
	*x = Prepared{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[10]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *Prepared) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*Prepared) ProtoMessage() {}

func (x *Prepared) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[10]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use Prepared.ProtoReflect.Descriptor instead.
func (*Prepared) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{10}
}

func (x *Prepared) GetRound() int32 {
	if x != nil {
		return x.Round
	}
	return 0
}

func (x *Prepared) GetOk() bool {
	if x != nil {
		return x.Ok
	}
	return false
}

func (x *Prepared) GetError() string {
	if x != nil {
		return x.Error
	}
	return ""
}

func (x *Prepared) GetAudioHash() string {
	if x != nil {
		return x.AudioHash
	}
	return ""
}

func (x *Prepared) GetFlipped() []int32 {
	if x != nil {
		return x.Flipped
	}
	return nil
}

// Only once both members are `prepared`.
type Loaded struct {
	state protoimpl.MessageState `protogen:"open.v1"`
	Round int32                  `protobuf:"varint,1,opt,name=round,proto3" json:"round,omitempty"`
	Ok    bool                   `protobuf:"varint,2,opt,name=ok,proto3" json:"ok,omitempty"`
	Error string                 `protobuf:"bytes,3,opt,name=error,proto3" json:"error,omitempty"`
	// Digest of each seat's chart as it will be played.
	Digest_1P string `protobuf:"bytes,4,opt,name=digest_1p,json=digest1p,proto3" json:"digest_1p,omitempty"`
	Digest_2P string `protobuf:"bytes,5,opt,name=digest_2p,json=digest2p,proto3" json:"digest_2p,omitempty"`
	// How long before song time 0 this client must be told of the start, for the song's lead-in and its
	// audio output; at most 30 s. The start is the longer of the two leads and 3.5 s after `start_play`
	// is sent: 3 s for both answers, the rest for the way there.
	LeadMs        int32 `protobuf:"varint,6,opt,name=lead_ms,json=leadMs,proto3" json:"lead_ms,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *Loaded) Reset() {
	*x = Loaded{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[11]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *Loaded) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*Loaded) ProtoMessage() {}

func (x *Loaded) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[11]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use Loaded.ProtoReflect.Descriptor instead.
func (*Loaded) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{11}
}

func (x *Loaded) GetRound() int32 {
	if x != nil {
		return x.Round
	}
	return 0
}

func (x *Loaded) GetOk() bool {
	if x != nil {
		return x.Ok
	}
	return false
}

func (x *Loaded) GetError() string {
	if x != nil {
		return x.Error
	}
	return ""
}

func (x *Loaded) GetDigest_1P() string {
	if x != nil {
		return x.Digest_1P
	}
	return ""
}

func (x *Loaded) GetDigest_2P() string {
	if x != nil {
		return x.Digest_2P
	}
	return ""
}

func (x *Loaded) GetLeadMs() int32 {
	if x != nil {
		return x.LeadMs
	}
	return 0
}

type StartAnswer struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Round         int32                  `protobuf:"varint,1,opt,name=round,proto3" json:"round,omitempty"`
	MatchId       string                 `protobuf:"bytes,2,opt,name=match_id,json=matchId,proto3" json:"match_id,omitempty"`
	Ok            bool                   `protobuf:"varint,3,opt,name=ok,proto3" json:"ok,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *StartAnswer) Reset() {
	*x = StartAnswer{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[12]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *StartAnswer) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*StartAnswer) ProtoMessage() {}

func (x *StartAnswer) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[12]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use StartAnswer.ProtoReflect.Descriptor instead.
func (*StartAnswer) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{12}
}

func (x *StartAnswer) GetRound() int32 {
	if x != nil {
		return x.Round
	}
	return 0
}

func (x *StartAnswer) GetMatchId() string {
	if x != nil {
		return x.MatchId
	}
	return ""
}

func (x *StartAnswer) GetOk() bool {
	if x != nil {
		return x.Ok
	}
	return false
}

// The sender's drum, in the order the game judged it (PlayRecord.Inputs).
type InputBatch struct {
	state   protoimpl.MessageState `protogen:"open.v1"`
	MatchId string                 `protobuf:"bytes,1,opt,name=match_id,json=matchId,proto3" json:"match_id,omitempty"`
	// 1, 2, 3, … of one sender and match, without gaps. A batch sent again has the same content. The
	// server takes only the next one: with one missing before it a batch is not kept, and `input_ack`
	// says where to go on from. At most 65536 batches and 100000 inputs of a player and match.
	Batch uint32 `protobuf:"varint,2,opt,name=batch,proto3" json:"batch,omitempty"`
	// Judged chart time in ms with the judge offset already taken off, and PlayRecord's type for each:
	// 0 left ka, 1 left don, 2 right don, 3 right ka. Equal lengths, at most 256; both may be empty.
	TimesMs []float64 `protobuf:"fixed64,3,rep,packed,name=times_ms,json=timesMs,proto3" json:"times_ms,omitempty"`
	Types   []byte    `protobuf:"bytes,4,opt,name=types,proto3" json:"types,omitempty"`
	// Every input judged at an earlier chart time is in this batch or one before it. Never goes back: the
	// server passes on the largest so far.
	ProgressMs    float64 `protobuf:"fixed64,5,opt,name=progress_ms,json=progressMs,proto3" json:"progress_ms,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *InputBatch) Reset() {
	*x = InputBatch{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[13]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *InputBatch) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*InputBatch) ProtoMessage() {}

func (x *InputBatch) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[13]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use InputBatch.ProtoReflect.Descriptor instead.
func (*InputBatch) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{13}
}

func (x *InputBatch) GetMatchId() string {
	if x != nil {
		return x.MatchId
	}
	return ""
}

func (x *InputBatch) GetBatch() uint32 {
	if x != nil {
		return x.Batch
	}
	return 0
}

func (x *InputBatch) GetTimesMs() []float64 {
	if x != nil {
		return x.TimesMs
	}
	return nil
}

func (x *InputBatch) GetTypes() []byte {
	if x != nil {
		return x.Types
	}
	return nil
}

func (x *InputBatch) GetProgressMs() float64 {
	if x != nil {
		return x.ProgressMs
	}
	return 0
}

type PlayStats struct {
	state     protoimpl.MessageState `protogen:"open.v1"`
	Score     int32                  `protobuf:"varint,1,opt,name=score,proto3" json:"score,omitempty"`
	Good      int32                  `protobuf:"varint,2,opt,name=good,proto3" json:"good,omitempty"`
	Ok        int32                  `protobuf:"varint,3,opt,name=ok,proto3" json:"ok,omitempty"`
	Bad       int32                  `protobuf:"varint,4,opt,name=bad,proto3" json:"bad,omitempty"`
	MaxCombo  int32                  `protobuf:"varint,5,opt,name=max_combo,json=maxCombo,proto3" json:"max_combo,omitempty"`
	Rolls     int32                  `protobuf:"varint,6,opt,name=rolls,proto3" json:"rolls,omitempty"`
	AdLibGood int32                  `protobuf:"varint,7,opt,name=ad_lib_good,json=adLibGood,proto3" json:"ad_lib_good,omitempty"`
	AdLibOk   int32                  `protobuf:"varint,8,opt,name=ad_lib_ok,json=adLibOk,proto3" json:"ad_lib_ok,omitempty"`
	Mines     int32                  `protobuf:"varint,9,opt,name=mines,proto3" json:"mines,omitempty"`
	Gauge     float64                `protobuf:"fixed64,10,opt,name=gauge,proto3" json:"gauge,omitempty"`
	Cleared   bool                   `protobuf:"varint,11,opt,name=cleared,proto3" json:"cleared,omitempty"`
	// Crown as its number: 0 none, 1 clear, 2 full combo, 3 donderful combo.
	Crown         int32 `protobuf:"varint,12,opt,name=crown,proto3" json:"crown,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *PlayStats) Reset() {
	*x = PlayStats{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[14]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *PlayStats) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*PlayStats) ProtoMessage() {}

func (x *PlayStats) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[14]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use PlayStats.ProtoReflect.Descriptor instead.
func (*PlayStats) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{14}
}

func (x *PlayStats) GetScore() int32 {
	if x != nil {
		return x.Score
	}
	return 0
}

func (x *PlayStats) GetGood() int32 {
	if x != nil {
		return x.Good
	}
	return 0
}

func (x *PlayStats) GetOk() int32 {
	if x != nil {
		return x.Ok
	}
	return 0
}

func (x *PlayStats) GetBad() int32 {
	if x != nil {
		return x.Bad
	}
	return 0
}

func (x *PlayStats) GetMaxCombo() int32 {
	if x != nil {
		return x.MaxCombo
	}
	return 0
}

func (x *PlayStats) GetRolls() int32 {
	if x != nil {
		return x.Rolls
	}
	return 0
}

func (x *PlayStats) GetAdLibGood() int32 {
	if x != nil {
		return x.AdLibGood
	}
	return 0
}

func (x *PlayStats) GetAdLibOk() int32 {
	if x != nil {
		return x.AdLibOk
	}
	return 0
}

func (x *PlayStats) GetMines() int32 {
	if x != nil {
		return x.Mines
	}
	return 0
}

func (x *PlayStats) GetGauge() float64 {
	if x != nil {
		return x.Gauge
	}
	return 0
}

func (x *PlayStats) GetCleared() bool {
	if x != nil {
		return x.Cleared
	}
	return false
}

func (x *PlayStats) GetCrown() int32 {
	if x != nil {
		return x.Crown
	}
	return 0
}

// The play reached the song's end. Sent again until `finish_ack`, which comes once every batch up to
// last_batch has; also after a reconnect. No batch comes after last_batch.
type FinishPlay struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	MatchId       string                 `protobuf:"bytes,1,opt,name=match_id,json=matchId,proto3" json:"match_id,omitempty"`
	LastBatch     uint32                 `protobuf:"varint,2,opt,name=last_batch,json=lastBatch,proto3" json:"last_batch,omitempty"`
	FinalMs       float64                `protobuf:"fixed64,3,opt,name=final_ms,json=finalMs,proto3" json:"final_ms,omitempty"`
	Stats         *PlayStats             `protobuf:"bytes,4,opt,name=stats,proto3" json:"stats,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *FinishPlay) Reset() {
	*x = FinishPlay{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[15]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *FinishPlay) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*FinishPlay) ProtoMessage() {}

func (x *FinishPlay) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[15]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use FinishPlay.ProtoReflect.Descriptor instead.
func (*FinishPlay) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{15}
}

func (x *FinishPlay) GetMatchId() string {
	if x != nil {
		return x.MatchId
	}
	return ""
}

func (x *FinishPlay) GetLastBatch() uint32 {
	if x != nil {
		return x.LastBatch
	}
	return 0
}

func (x *FinishPlay) GetFinalMs() float64 {
	if x != nil {
		return x.FinalMs
	}
	return 0
}

func (x *FinishPlay) GetStats() *PlayStats {
	if x != nil {
		return x.Stats
	}
	return nil
}

// The player left the play before its end but may stay in the room.
type AbandonPlay struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	MatchId       string                 `protobuf:"bytes,1,opt,name=match_id,json=matchId,proto3" json:"match_id,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *AbandonPlay) Reset() {
	*x = AbandonPlay{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[16]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *AbandonPlay) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*AbandonPlay) ProtoMessage() {}

func (x *AbandonPlay) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[16]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use AbandonPlay.ProtoReflect.Descriptor instead.
func (*AbandonPlay) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{16}
}

func (x *AbandonPlay) GetMatchId() string {
	if x != nil {
		return x.MatchId
	}
	return ""
}

type Again struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Round         int32                  `protobuf:"varint,1,opt,name=round,proto3" json:"round,omitempty"`
	Ready         bool                   `protobuf:"varint,2,opt,name=ready,proto3" json:"ready,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *Again) Reset() {
	*x = Again{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[17]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *Again) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*Again) ProtoMessage() {}

func (x *Again) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[17]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use Again.ProtoReflect.Descriptor instead.
func (*Again) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{17}
}

func (x *Again) GetRound() int32 {
	if x != nil {
		return x.Round
	}
	return 0
}

func (x *Again) GetReady() bool {
	if x != nil {
		return x.Ready
	}
	return false
}

// Answered at once, before anything that waits to be sent. Also what a client says when it has nothing
// else to say (see "Losing the connection").
type ClockPing struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Id            uint32                 `protobuf:"varint,1,opt,name=id,proto3" json:"id,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *ClockPing) Reset() {
	*x = ClockPing{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[18]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *ClockPing) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*ClockPing) ProtoMessage() {}

func (x *ClockPing) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[18]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use ClockPing.ProtoReflect.Descriptor instead.
func (*ClockPing) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{18}
}

func (x *ClockPing) GetId() uint32 {
	if x != nil {
		return x.Id
	}
	return 0
}

type ServerMessage struct {
	state protoimpl.MessageState `protogen:"open.v1"`
	// Types that are valid to be assigned to Kind:
	//
	//	*ServerMessage_Welcome
	//	*ServerMessage_Room
	//	*ServerMessage_StartPlay
	//	*ServerMessage_Inputs
	//	*ServerMessage_InputAck
	//	*ServerMessage_PartnerFinish
	//	*ServerMessage_FinishAck
	//	*ServerMessage_Clock
	//	*ServerMessage_Notice
	//	*ServerMessage_Closed
	Kind          isServerMessage_Kind `protobuf_oneof:"kind"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *ServerMessage) Reset() {
	*x = ServerMessage{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[19]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *ServerMessage) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*ServerMessage) ProtoMessage() {}

func (x *ServerMessage) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[19]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use ServerMessage.ProtoReflect.Descriptor instead.
func (*ServerMessage) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{19}
}

func (x *ServerMessage) GetKind() isServerMessage_Kind {
	if x != nil {
		return x.Kind
	}
	return nil
}

func (x *ServerMessage) GetWelcome() *Welcome {
	if x != nil {
		if x, ok := x.Kind.(*ServerMessage_Welcome); ok {
			return x.Welcome
		}
	}
	return nil
}

func (x *ServerMessage) GetRoom() *Room {
	if x != nil {
		if x, ok := x.Kind.(*ServerMessage_Room); ok {
			return x.Room
		}
	}
	return nil
}

func (x *ServerMessage) GetStartPlay() *StartPlay {
	if x != nil {
		if x, ok := x.Kind.(*ServerMessage_StartPlay); ok {
			return x.StartPlay
		}
	}
	return nil
}

func (x *ServerMessage) GetInputs() *InputBatch {
	if x != nil {
		if x, ok := x.Kind.(*ServerMessage_Inputs); ok {
			return x.Inputs
		}
	}
	return nil
}

func (x *ServerMessage) GetInputAck() *InputAck {
	if x != nil {
		if x, ok := x.Kind.(*ServerMessage_InputAck); ok {
			return x.InputAck
		}
	}
	return nil
}

func (x *ServerMessage) GetPartnerFinish() *PartnerFinish {
	if x != nil {
		if x, ok := x.Kind.(*ServerMessage_PartnerFinish); ok {
			return x.PartnerFinish
		}
	}
	return nil
}

func (x *ServerMessage) GetFinishAck() *FinishAck {
	if x != nil {
		if x, ok := x.Kind.(*ServerMessage_FinishAck); ok {
			return x.FinishAck
		}
	}
	return nil
}

func (x *ServerMessage) GetClock() *ClockPong {
	if x != nil {
		if x, ok := x.Kind.(*ServerMessage_Clock); ok {
			return x.Clock
		}
	}
	return nil
}

func (x *ServerMessage) GetNotice() *Notice {
	if x != nil {
		if x, ok := x.Kind.(*ServerMessage_Notice); ok {
			return x.Notice
		}
	}
	return nil
}

func (x *ServerMessage) GetClosed() *Closed {
	if x != nil {
		if x, ok := x.Kind.(*ServerMessage_Closed); ok {
			return x.Closed
		}
	}
	return nil
}

type isServerMessage_Kind interface {
	isServerMessage_Kind()
}

type ServerMessage_Welcome struct {
	Welcome *Welcome `protobuf:"bytes,1,opt,name=welcome,proto3,oneof"`
}

type ServerMessage_Room struct {
	Room *Room `protobuf:"bytes,2,opt,name=room,proto3,oneof"`
}

type ServerMessage_StartPlay struct {
	StartPlay *StartPlay `protobuf:"bytes,3,opt,name=start_play,json=startPlay,proto3,oneof"`
}

type ServerMessage_Inputs struct {
	Inputs *InputBatch `protobuf:"bytes,4,opt,name=inputs,proto3,oneof"`
}

type ServerMessage_InputAck struct {
	InputAck *InputAck `protobuf:"bytes,5,opt,name=input_ack,json=inputAck,proto3,oneof"`
}

type ServerMessage_PartnerFinish struct {
	PartnerFinish *PartnerFinish `protobuf:"bytes,6,opt,name=partner_finish,json=partnerFinish,proto3,oneof"`
}

type ServerMessage_FinishAck struct {
	FinishAck *FinishAck `protobuf:"bytes,7,opt,name=finish_ack,json=finishAck,proto3,oneof"`
}

type ServerMessage_Clock struct {
	Clock *ClockPong `protobuf:"bytes,8,opt,name=clock,proto3,oneof"`
}

type ServerMessage_Notice struct {
	Notice *Notice `protobuf:"bytes,9,opt,name=notice,proto3,oneof"`
}

type ServerMessage_Closed struct {
	Closed *Closed `protobuf:"bytes,10,opt,name=closed,proto3,oneof"`
}

func (*ServerMessage_Welcome) isServerMessage_Kind() {}

func (*ServerMessage_Room) isServerMessage_Kind() {}

func (*ServerMessage_StartPlay) isServerMessage_Kind() {}

func (*ServerMessage_Inputs) isServerMessage_Kind() {}

func (*ServerMessage_InputAck) isServerMessage_Kind() {}

func (*ServerMessage_PartnerFinish) isServerMessage_Kind() {}

func (*ServerMessage_FinishAck) isServerMessage_Kind() {}

func (*ServerMessage_Clock) isServerMessage_Kind() {}

func (*ServerMessage_Notice) isServerMessage_Kind() {}

func (*ServerMessage_Closed) isServerMessage_Kind() {}

type Welcome struct {
	state       protoimpl.MessageState `protogen:"open.v1"`
	UserId      string                 `protobuf:"bytes,1,opt,name=user_id,json=userId,proto3" json:"user_id,omitempty"`
	Seat        Seat                   `protobuf:"varint,2,opt,name=seat,proto3,enum=ourtaiko.duo.v1.Seat" json:"seat,omitempty"`
	ResumeToken string                 `protobuf:"bytes,3,opt,name=resume_token,json=resumeToken,proto3" json:"resume_token,omitempty"`
	Protocol    int32                  `protobuf:"varint,4,opt,name=protocol,proto3" json:"protocol,omitempty"`
	// On a resume into the match Resume named: the last batch of this player's the server holds with none
	// missing.
	AckedBatch uint32 `protobuf:"varint,5,opt,name=acked_batch,json=ackedBatch,proto3" json:"acked_batch,omitempty"`
	// How long a lost player's place is kept.
	ReconnectMs   int32 `protobuf:"varint,6,opt,name=reconnect_ms,json=reconnectMs,proto3" json:"reconnect_ms,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *Welcome) Reset() {
	*x = Welcome{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[20]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *Welcome) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*Welcome) ProtoMessage() {}

func (x *Welcome) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[20]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use Welcome.ProtoReflect.Descriptor instead.
func (*Welcome) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{20}
}

func (x *Welcome) GetUserId() string {
	if x != nil {
		return x.UserId
	}
	return ""
}

func (x *Welcome) GetSeat() Seat {
	if x != nil {
		return x.Seat
	}
	return Seat_SEAT_UNSPECIFIED
}

func (x *Welcome) GetResumeToken() string {
	if x != nil {
		return x.ResumeToken
	}
	return ""
}

func (x *Welcome) GetProtocol() int32 {
	if x != nil {
		return x.Protocol
	}
	return 0
}

func (x *Welcome) GetAckedBatch() uint32 {
	if x != nil {
		return x.AckedBatch
	}
	return 0
}

func (x *Welcome) GetReconnectMs() int32 {
	if x != nil {
		return x.ReconnectMs
	}
	return 0
}

type Room struct {
	state protoimpl.MessageState `protogen:"open.v1"`
	// Empty for a quick match.
	Code  string `protobuf:"bytes,1,opt,name=code,proto3" json:"code,omitempty"`
	Phase Phase  `protobuf:"varint,2,opt,name=phase,proto3,enum=ourtaiko.duo.v1.Phase" json:"phase,omitempty"`
	Round int32  `protobuf:"varint,3,opt,name=round,proto3" json:"round,omitempty"`
	// Unix ms; 0: the phase has no deadline. In WAITING, SELECT, SETUP and RESULT it is when the room is
	// closed for idleness (IDLE), and moves with everything a player does.
	DeadlineMs   int64 `protobuf:"varint,4,opt,name=deadline_ms,json=deadlineMs,proto3" json:"deadline_ms,omitempty"`
	ServerTimeMs int64 `protobuf:"varint,5,opt,name=server_time_ms,json=serverTimeMs,proto3" json:"server_time_ms,omitempty"`
	Chooser      Seat  `protobuf:"varint,6,opt,name=chooser,proto3,enum=ourtaiko.duo.v1.Seat" json:"chooser,omitempty"`
	// 1P first; one while WAITING.
	Members []*Member `protobuf:"bytes,7,rep,name=members,proto3" json:"members,omitempty"`
	// From SETUP on.
	Song *Song `protobuf:"bytes,8,opt,name=song,proto3" json:"song,omitempty"`
	// The match of STARTING, PLAYING and RESULT; empty in other phases.
	MatchId string `protobuf:"bytes,9,opt,name=match_id,json=matchId,proto3" json:"match_id,omitempty"`
	// Songs completed in this room.
	Completed int32 `protobuf:"varint,10,opt,name=completed,proto3" json:"completed,omitempty"`
	// LOADING, STARTING, PLAYING and RESULT: what everybody who shows this round draws its stage with where
	// the chart names none, so that the players and those who watch them see the same one. Drawn anew for
	// every round, never 0 there; 0 in other phases, and from a server that sends none (each then draws
	// its own).
	StageSeed     uint32 `protobuf:"varint,11,opt,name=stage_seed,json=stageSeed,proto3" json:"stage_seed,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *Room) Reset() {
	*x = Room{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[21]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *Room) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*Room) ProtoMessage() {}

func (x *Room) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[21]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use Room.ProtoReflect.Descriptor instead.
func (*Room) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{21}
}

func (x *Room) GetCode() string {
	if x != nil {
		return x.Code
	}
	return ""
}

func (x *Room) GetPhase() Phase {
	if x != nil {
		return x.Phase
	}
	return Phase_PHASE_UNSPECIFIED
}

func (x *Room) GetRound() int32 {
	if x != nil {
		return x.Round
	}
	return 0
}

func (x *Room) GetDeadlineMs() int64 {
	if x != nil {
		return x.DeadlineMs
	}
	return 0
}

func (x *Room) GetServerTimeMs() int64 {
	if x != nil {
		return x.ServerTimeMs
	}
	return 0
}

func (x *Room) GetChooser() Seat {
	if x != nil {
		return x.Chooser
	}
	return Seat_SEAT_UNSPECIFIED
}

func (x *Room) GetMembers() []*Member {
	if x != nil {
		return x.Members
	}
	return nil
}

func (x *Room) GetSong() *Song {
	if x != nil {
		return x.Song
	}
	return nil
}

func (x *Room) GetMatchId() string {
	if x != nil {
		return x.MatchId
	}
	return ""
}

func (x *Room) GetCompleted() int32 {
	if x != nil {
		return x.Completed
	}
	return 0
}

func (x *Room) GetStageSeed() uint32 {
	if x != nil {
		return x.StageSeed
	}
	return 0
}

type Member struct {
	state     protoimpl.MessageState `protogen:"open.v1"`
	Seat      Seat                   `protobuf:"varint,1,opt,name=seat,proto3,enum=ourtaiko.duo.v1.Seat" json:"seat,omitempty"`
	UserId    string                 `protobuf:"bytes,2,opt,name=user_id,json=userId,proto3" json:"user_id,omitempty"`
	Nickname  string                 `protobuf:"bytes,3,opt,name=nickname,proto3" json:"nickname,omitempty"`
	AvatarUrl string                 `protobuf:"bytes,4,opt,name=avatar_url,json=avatarUrl,proto3" json:"avatar_url,omitempty"`
	Connected bool                   `protobuf:"varint,5,opt,name=connected,proto3" json:"connected,omitempty"`
	// SETUP: as last sent; fixed from LOADING on.
	Setup *Setup `protobuf:"bytes,6,opt,name=setup,proto3" json:"setup,omitempty"`
	Ready bool   `protobuf:"varint,7,opt,name=ready,proto3" json:"ready,omitempty"`
	// From LOADING on: what `prepared` gave.
	Prepared bool    `protobuf:"varint,8,opt,name=prepared,proto3" json:"prepared,omitempty"`
	Flipped  []int32 `protobuf:"varint,9,rep,packed,name=flipped,proto3" json:"flipped,omitempty"`
	Loaded   bool    `protobuf:"varint,10,opt,name=loaded,proto3" json:"loaded,omitempty"`
	Finished bool    `protobuf:"varint,11,opt,name=finished,proto3" json:"finished,omitempty"`
	// Left this match (abandoned it, or was away too long).
	LeftPlay bool `protobuf:"varint,12,opt,name=left_play,json=leftPlay,proto3" json:"left_play,omitempty"`
	// RESULT.
	Again         bool `protobuf:"varint,13,opt,name=again,proto3" json:"again,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *Member) Reset() {
	*x = Member{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[22]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *Member) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*Member) ProtoMessage() {}

func (x *Member) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[22]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use Member.ProtoReflect.Descriptor instead.
func (*Member) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{22}
}

func (x *Member) GetSeat() Seat {
	if x != nil {
		return x.Seat
	}
	return Seat_SEAT_UNSPECIFIED
}

func (x *Member) GetUserId() string {
	if x != nil {
		return x.UserId
	}
	return ""
}

func (x *Member) GetNickname() string {
	if x != nil {
		return x.Nickname
	}
	return ""
}

func (x *Member) GetAvatarUrl() string {
	if x != nil {
		return x.AvatarUrl
	}
	return ""
}

func (x *Member) GetConnected() bool {
	if x != nil {
		return x.Connected
	}
	return false
}

func (x *Member) GetSetup() *Setup {
	if x != nil {
		return x.Setup
	}
	return nil
}

func (x *Member) GetReady() bool {
	if x != nil {
		return x.Ready
	}
	return false
}

func (x *Member) GetPrepared() bool {
	if x != nil {
		return x.Prepared
	}
	return false
}

func (x *Member) GetFlipped() []int32 {
	if x != nil {
		return x.Flipped
	}
	return nil
}

func (x *Member) GetLoaded() bool {
	if x != nil {
		return x.Loaded
	}
	return false
}

func (x *Member) GetFinished() bool {
	if x != nil {
		return x.Finished
	}
	return false
}

func (x *Member) GetLeftPlay() bool {
	if x != nil {
		return x.LeftPlay
	}
	return false
}

func (x *Member) GetAgain() bool {
	if x != nil {
		return x.Again
	}
	return false
}

type Song struct {
	state    protoimpl.MessageState `protogen:"open.v1"`
	Source   string                 `protobuf:"bytes,1,opt,name=source,proto3" json:"source,omitempty"`
	ChartId  string                 `protobuf:"bytes,2,opt,name=chart_id,json=chartId,proto3" json:"chart_id,omitempty"`
	Title    string                 `protobuf:"bytes,3,opt,name=title,proto3" json:"title,omitempty"`
	Subtitle string                 `protobuf:"bytes,4,opt,name=subtitle,proto3" json:"subtitle,omitempty"`
	// The chart as the source's API describes it, UTF-8 JSON (as Multi-Enso's Song.chart_json).
	ChartJson     []byte `protobuf:"bytes,5,opt,name=chart_json,json=chartJson,proto3" json:"chart_json,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *Song) Reset() {
	*x = Song{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[23]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *Song) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*Song) ProtoMessage() {}

func (x *Song) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[23]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use Song.ProtoReflect.Descriptor instead.
func (*Song) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{23}
}

func (x *Song) GetSource() string {
	if x != nil {
		return x.Source
	}
	return ""
}

func (x *Song) GetChartId() string {
	if x != nil {
		return x.ChartId
	}
	return ""
}

func (x *Song) GetTitle() string {
	if x != nil {
		return x.Title
	}
	return ""
}

func (x *Song) GetSubtitle() string {
	if x != nil {
		return x.Subtitle
	}
	return ""
}

func (x *Song) GetChartJson() []byte {
	if x != nil {
		return x.ChartJson
	}
	return nil
}

type StartPlay struct {
	state protoimpl.MessageState `protogen:"open.v1"`
	Round int32                  `protobuf:"varint,1,opt,name=round,proto3" json:"round,omitempty"`
	// 32 lower-case hex digits, new for each start: the `match.id` of both scores.
	MatchId string `protobuf:"bytes,2,opt,name=match_id,json=matchId,proto3" json:"match_id,omitempty"`
	// The server's clock (ClockPong's) at song time 0.
	StartServerMs float64 `protobuf:"fixed64,3,opt,name=start_server_ms,json=startServerMs,proto3" json:"start_server_ms,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *StartPlay) Reset() {
	*x = StartPlay{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[24]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *StartPlay) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*StartPlay) ProtoMessage() {}

func (x *StartPlay) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[24]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use StartPlay.ProtoReflect.Descriptor instead.
func (*StartPlay) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{24}
}

func (x *StartPlay) GetRound() int32 {
	if x != nil {
		return x.Round
	}
	return 0
}

func (x *StartPlay) GetMatchId() string {
	if x != nil {
		return x.MatchId
	}
	return ""
}

func (x *StartPlay) GetStartServerMs() float64 {
	if x != nil {
		return x.StartServerMs
	}
	return 0
}

// The answer to every batch: the last one the server holds with none missing before it.
type InputAck struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	MatchId       string                 `protobuf:"bytes,1,opt,name=match_id,json=matchId,proto3" json:"match_id,omitempty"`
	Batch         uint32                 `protobuf:"varint,2,opt,name=batch,proto3" json:"batch,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *InputAck) Reset() {
	*x = InputAck{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[25]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *InputAck) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*InputAck) ProtoMessage() {}

func (x *InputAck) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[25]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use InputAck.ProtoReflect.Descriptor instead.
func (*InputAck) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{25}
}

func (x *InputAck) GetMatchId() string {
	if x != nil {
		return x.MatchId
	}
	return ""
}

func (x *InputAck) GetBatch() uint32 {
	if x != nil {
		return x.Batch
	}
	return 0
}

// The partner finished, and every batch up to last_batch has been relayed before this.
type PartnerFinish struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	MatchId       string                 `protobuf:"bytes,1,opt,name=match_id,json=matchId,proto3" json:"match_id,omitempty"`
	LastBatch     uint32                 `protobuf:"varint,2,opt,name=last_batch,json=lastBatch,proto3" json:"last_batch,omitempty"`
	FinalMs       float64                `protobuf:"fixed64,3,opt,name=final_ms,json=finalMs,proto3" json:"final_ms,omitempty"`
	Stats         *PlayStats             `protobuf:"bytes,4,opt,name=stats,proto3" json:"stats,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *PartnerFinish) Reset() {
	*x = PartnerFinish{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[26]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *PartnerFinish) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*PartnerFinish) ProtoMessage() {}

func (x *PartnerFinish) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[26]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use PartnerFinish.ProtoReflect.Descriptor instead.
func (*PartnerFinish) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{26}
}

func (x *PartnerFinish) GetMatchId() string {
	if x != nil {
		return x.MatchId
	}
	return ""
}

func (x *PartnerFinish) GetLastBatch() uint32 {
	if x != nil {
		return x.LastBatch
	}
	return 0
}

func (x *PartnerFinish) GetFinalMs() float64 {
	if x != nil {
		return x.FinalMs
	}
	return 0
}

func (x *PartnerFinish) GetStats() *PlayStats {
	if x != nil {
		return x.Stats
	}
	return nil
}

type FinishAck struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	MatchId       string                 `protobuf:"bytes,1,opt,name=match_id,json=matchId,proto3" json:"match_id,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *FinishAck) Reset() {
	*x = FinishAck{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[27]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *FinishAck) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*FinishAck) ProtoMessage() {}

func (x *FinishAck) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[27]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use FinishAck.ProtoReflect.Descriptor instead.
func (*FinishAck) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{27}
}

func (x *FinishAck) GetMatchId() string {
	if x != nil {
		return x.MatchId
	}
	return ""
}

type ClockPong struct {
	state protoimpl.MessageState `protogen:"open.v1"`
	Id    uint32                 `protobuf:"varint,1,opt,name=id,proto3" json:"id,omitempty"`
	// A monotonic clock of the server as the answer is written, in ms with a fraction; no wall clock.
	ServerMs      float64 `protobuf:"fixed64,2,opt,name=server_ms,json=serverMs,proto3" json:"server_ms,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *ClockPong) Reset() {
	*x = ClockPong{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[28]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *ClockPong) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*ClockPong) ProtoMessage() {}

func (x *ClockPong) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[28]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use ClockPong.ProtoReflect.Descriptor instead.
func (*ClockPong) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{28}
}

func (x *ClockPong) GetId() uint32 {
	if x != nil {
		return x.Id
	}
	return 0
}

func (x *ClockPong) GetServerMs() float64 {
	if x != nil {
		return x.ServerMs
	}
	return 0
}

// Something the player should be told; the stream stays open. The game shows `code` in the player's
// language, `message` is for logs. Codes: NOT_CHOOSER, SONG_UNAVAILABLE, LOAD_FAILED, AUDIO_MISMATCH,
// CHART_MISMATCH, LOAD_TIMEOUT, START_VOIDED (the last five fall back to SETUP), DRAINING (the server is
// about to be replaced: what is being played goes on, no song begins).
type Notice struct {
	state   protoimpl.MessageState `protogen:"open.v1"`
	Code    string                 `protobuf:"bytes,1,opt,name=code,proto3" json:"code,omitempty"`
	Message string                 `protobuf:"bytes,2,opt,name=message,proto3" json:"message,omitempty"`
	// Whose fault it was, where it was one player's.
	Seat          Seat `protobuf:"varint,3,opt,name=seat,proto3,enum=ourtaiko.duo.v1.Seat" json:"seat,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *Notice) Reset() {
	*x = Notice{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[29]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *Notice) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*Notice) ProtoMessage() {}

func (x *Notice) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[29]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use Notice.ProtoReflect.Descriptor instead.
func (*Notice) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{29}
}

func (x *Notice) GetCode() string {
	if x != nil {
		return x.Code
	}
	return ""
}

func (x *Notice) GetMessage() string {
	if x != nil {
		return x.Message
	}
	return ""
}

func (x *Notice) GetSeat() Seat {
	if x != nil {
		return x.Seat
	}
	return Seat_SEAT_UNSPECIFIED
}

// The server ends the stream after this. Codes: LEFT, PARTNER_LEFT, ROOM_NOT_FOUND, ROOM_FULL,
// SAME_ACCOUNT, RULES_MISMATCH, UPDATE_REQUIRED, RESUME_REFUSED, REPLACED, IDLE, DRAINING,
// PROTOCOL_ERROR (a message no correct client sends). A stream that cannot be served at all ends with a
// gRPC status instead: UNAUTHENTICATED AUTH_REQUIRED (no session, or one that is refused), UNAVAILABLE
// AUTH_UNAVAILABLE (the session could not be checked; try again), FAILED_PRECONDITION (the first message
// was not `join`), DEADLINE_EXCEEDED (no `join` in 15 s, or SILENT), RESOURCE_EXHAUSTED (SERVER_FULL,
// SLOW_CONSUMER, or a message over 512 KiB). Fields this server does not know are not passed on.
type Closed struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Code          string                 `protobuf:"bytes,1,opt,name=code,proto3" json:"code,omitempty"`
	Message       string                 `protobuf:"bytes,2,opt,name=message,proto3" json:"message,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *Closed) Reset() {
	*x = Closed{}
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[30]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *Closed) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*Closed) ProtoMessage() {}

func (x *Closed) ProtoReflect() protoreflect.Message {
	mi := &file_ourtaiko_duo_v1_duo_proto_msgTypes[30]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use Closed.ProtoReflect.Descriptor instead.
func (*Closed) Descriptor() ([]byte, []int) {
	return file_ourtaiko_duo_v1_duo_proto_rawDescGZIP(), []int{30}
}

func (x *Closed) GetCode() string {
	if x != nil {
		return x.Code
	}
	return ""
}

func (x *Closed) GetMessage() string {
	if x != nil {
		return x.Message
	}
	return ""
}

var File_ourtaiko_duo_v1_duo_proto protoreflect.FileDescriptor

const file_ourtaiko_duo_v1_duo_proto_rawDesc = "" +
	"\n" +
	"\x19ourtaiko/duo/v1/duo.proto\x12\x0fourtaiko.duo.v1\"\xe3\x05\n" +
	"\rClientMessage\x12+\n" +
	"\x04join\x18\x01 \x01(\v2\x15.ourtaiko.duo.v1.JoinH\x00R\x04join\x12.\n" +
	"\x05leave\x18\x02 \x01(\v2\x16.ourtaiko.duo.v1.LeaveH\x00R\x05leave\x128\n" +
	"\tpick_song\x18\x03 \x01(\v2\x19.ourtaiko.duo.v1.PickSongH\x00R\bpickSong\x12>\n" +
	"\vunpick_song\x18\x04 \x01(\v2\x1b.ourtaiko.duo.v1.UnpickSongH\x00R\n" +
	"unpickSong\x128\n" +
	"\tset_setup\x18\x05 \x01(\v2\x19.ourtaiko.duo.v1.SetSetupH\x00R\bsetSetup\x127\n" +
	"\bprepared\x18\x06 \x01(\v2\x19.ourtaiko.duo.v1.PreparedH\x00R\bprepared\x121\n" +
	"\x06loaded\x18\a \x01(\v2\x17.ourtaiko.duo.v1.LoadedH\x00R\x06loaded\x12A\n" +
	"\fstart_answer\x18\b \x01(\v2\x1c.ourtaiko.duo.v1.StartAnswerH\x00R\vstartAnswer\x125\n" +
	"\x06inputs\x18\t \x01(\v2\x1b.ourtaiko.duo.v1.InputBatchH\x00R\x06inputs\x125\n" +
	"\x06finish\x18\n" +
	" \x01(\v2\x1b.ourtaiko.duo.v1.FinishPlayH\x00R\x06finish\x128\n" +
	"\aabandon\x18\v \x01(\v2\x1c.ourtaiko.duo.v1.AbandonPlayH\x00R\aabandon\x12.\n" +
	"\x05again\x18\f \x01(\v2\x16.ourtaiko.duo.v1.AgainH\x00R\x05again\x122\n" +
	"\x05clock\x18\r \x01(\v2\x1a.ourtaiko.duo.v1.ClockPingH\x00R\x05clockB\x06\n" +
	"\x04kind\"\xc0\x02\n" +
	"\x04Join\x12>\n" +
	"\vquick_match\x18\x01 \x01(\v2\x1b.ourtaiko.duo.v1.QuickMatchH\x00R\n" +
	"quickMatch\x12G\n" +
	"\x0ecreate_private\x18\x02 \x01(\v2\x1e.ourtaiko.duo.v1.CreatePrivateH\x00R\rcreatePrivate\x12\x1d\n" +
	"\troom_code\x18\x03 \x01(\tH\x00R\broomCode\x121\n" +
	"\x06resume\x18\x04 \x01(\v2\x17.ourtaiko.duo.v1.ResumeH\x00R\x06resume\x12!\n" +
	"\vseat_ticket\x18\a \x01(\tH\x00R\n" +
	"seatTicket\x12\x1a\n" +
	"\bprotocol\x18\x05 \x01(\x05R\bprotocol\x12\x14\n" +
	"\x05rules\x18\x06 \x01(\x05R\x05rulesB\b\n" +
	"\x06target\"\f\n" +
	"\n" +
	"QuickMatch\"\x0f\n" +
	"\rCreatePrivate\"X\n" +
	"\x06Resume\x12\x14\n" +
	"\x05token\x18\x01 \x01(\tR\x05token\x12\x19\n" +
	"\bmatch_id\x18\x02 \x01(\tR\amatchId\x12\x1d\n" +
	"\n" +
	"have_batch\x18\x03 \x01(\rR\thaveBatch\"\a\n" +
	"\x05Leave\"S\n" +
	"\bPickSong\x12\x14\n" +
	"\x05round\x18\x01 \x01(\x05R\x05round\x12\x16\n" +
	"\x06source\x18\x02 \x01(\tR\x06source\x12\x19\n" +
	"\bchart_id\x18\x03 \x01(\tR\achartId\"\"\n" +
	"\n" +
	"UnpickSong\x12\x14\n" +
	"\x05round\x18\x01 \x01(\x05R\x05round\"\xef\x01\n" +
	"\x05Setup\x12\x16\n" +
	"\x06course\x18\x01 \x01(\tR\x06course\x12\x12\n" +
	"\x04side\x18\x02 \x01(\tR\x04side\x12#\n" +
	"\rdifficulty_id\x18\x03 \x01(\x03R\fdifficultyId\x12\x1d\n" +
	"\n" +
	"chart_hash\x18\x04 \x01(\tR\tchartHash\x12\x14\n" +
	"\x05level\x18\x05 \x01(\x05R\x05level\x12\x14\n" +
	"\x05speed\x18\x06 \x01(\x05R\x05speed\x12\x18\n" +
	"\ainverse\x18\a \x01(\bR\ainverse\x12\x18\n" +
	"\adisplay\x18\b \x01(\bR\adisplay\x12\x16\n" +
	"\x06random\x18\t \x01(\x05R\x06random\"d\n" +
	"\bSetSetup\x12\x14\n" +
	"\x05round\x18\x01 \x01(\x05R\x05round\x12,\n" +
	"\x05setup\x18\x02 \x01(\v2\x16.ourtaiko.duo.v1.SetupR\x05setup\x12\x14\n" +
	"\x05ready\x18\x03 \x01(\bR\x05ready\"\x7f\n" +
	"\bPrepared\x12\x14\n" +
	"\x05round\x18\x01 \x01(\x05R\x05round\x12\x0e\n" +
	"\x02ok\x18\x02 \x01(\bR\x02ok\x12\x14\n" +
	"\x05error\x18\x03 \x01(\tR\x05error\x12\x1d\n" +
	"\n" +
	"audio_hash\x18\x04 \x01(\tR\taudioHash\x12\x18\n" +
	"\aflipped\x18\x05 \x03(\x05R\aflipped\"\x97\x01\n" +
	"\x06Loaded\x12\x14\n" +
	"\x05round\x18\x01 \x01(\x05R\x05round\x12\x0e\n" +
	"\x02ok\x18\x02 \x01(\bR\x02ok\x12\x14\n" +
	"\x05error\x18\x03 \x01(\tR\x05error\x12\x1b\n" +
	"\tdigest_1p\x18\x04 \x01(\tR\bdigest1p\x12\x1b\n" +
	"\tdigest_2p\x18\x05 \x01(\tR\bdigest2p\x12\x17\n" +
	"\alead_ms\x18\x06 \x01(\x05R\x06leadMs\"N\n" +
	"\vStartAnswer\x12\x14\n" +
	"\x05round\x18\x01 \x01(\x05R\x05round\x12\x19\n" +
	"\bmatch_id\x18\x02 \x01(\tR\amatchId\x12\x0e\n" +
	"\x02ok\x18\x03 \x01(\bR\x02ok\"\x8f\x01\n" +
	"\n" +
	"InputBatch\x12\x19\n" +
	"\bmatch_id\x18\x01 \x01(\tR\amatchId\x12\x14\n" +
	"\x05batch\x18\x02 \x01(\rR\x05batch\x12\x19\n" +
	"\btimes_ms\x18\x03 \x03(\x01R\atimesMs\x12\x14\n" +
	"\x05types\x18\x04 \x01(\fR\x05types\x12\x1f\n" +
	"\vprogress_ms\x18\x05 \x01(\x01R\n" +
	"progressMs\"\xa2\x02\n" +
	"\tPlayStats\x12\x14\n" +
	"\x05score\x18\x01 \x01(\x05R\x05score\x12\x12\n" +
	"\x04good\x18\x02 \x01(\x05R\x04good\x12\x0e\n" +
	"\x02ok\x18\x03 \x01(\x05R\x02ok\x12\x10\n" +
	"\x03bad\x18\x04 \x01(\x05R\x03bad\x12\x1b\n" +
	"\tmax_combo\x18\x05 \x01(\x05R\bmaxCombo\x12\x14\n" +
	"\x05rolls\x18\x06 \x01(\x05R\x05rolls\x12\x1e\n" +
	"\vad_lib_good\x18\a \x01(\x05R\tadLibGood\x12\x1a\n" +
	"\tad_lib_ok\x18\b \x01(\x05R\aadLibOk\x12\x14\n" +
	"\x05mines\x18\t \x01(\x05R\x05mines\x12\x14\n" +
	"\x05gauge\x18\n" +
	" \x01(\x01R\x05gauge\x12\x18\n" +
	"\acleared\x18\v \x01(\bR\acleared\x12\x14\n" +
	"\x05crown\x18\f \x01(\x05R\x05crown\"\x93\x01\n" +
	"\n" +
	"FinishPlay\x12\x19\n" +
	"\bmatch_id\x18\x01 \x01(\tR\amatchId\x12\x1d\n" +
	"\n" +
	"last_batch\x18\x02 \x01(\rR\tlastBatch\x12\x19\n" +
	"\bfinal_ms\x18\x03 \x01(\x01R\afinalMs\x120\n" +
	"\x05stats\x18\x04 \x01(\v2\x1a.ourtaiko.duo.v1.PlayStatsR\x05stats\"(\n" +
	"\vAbandonPlay\x12\x19\n" +
	"\bmatch_id\x18\x01 \x01(\tR\amatchId\"3\n" +
	"\x05Again\x12\x14\n" +
	"\x05round\x18\x01 \x01(\x05R\x05round\x12\x14\n" +
	"\x05ready\x18\x02 \x01(\bR\x05ready\"\x1b\n" +
	"\tClockPing\x12\x0e\n" +
	"\x02id\x18\x01 \x01(\rR\x02id\"\xc8\x04\n" +
	"\rServerMessage\x124\n" +
	"\awelcome\x18\x01 \x01(\v2\x18.ourtaiko.duo.v1.WelcomeH\x00R\awelcome\x12+\n" +
	"\x04room\x18\x02 \x01(\v2\x15.ourtaiko.duo.v1.RoomH\x00R\x04room\x12;\n" +
	"\n" +
	"start_play\x18\x03 \x01(\v2\x1a.ourtaiko.duo.v1.StartPlayH\x00R\tstartPlay\x125\n" +
	"\x06inputs\x18\x04 \x01(\v2\x1b.ourtaiko.duo.v1.InputBatchH\x00R\x06inputs\x128\n" +
	"\tinput_ack\x18\x05 \x01(\v2\x19.ourtaiko.duo.v1.InputAckH\x00R\binputAck\x12G\n" +
	"\x0epartner_finish\x18\x06 \x01(\v2\x1e.ourtaiko.duo.v1.PartnerFinishH\x00R\rpartnerFinish\x12;\n" +
	"\n" +
	"finish_ack\x18\a \x01(\v2\x1a.ourtaiko.duo.v1.FinishAckH\x00R\tfinishAck\x122\n" +
	"\x05clock\x18\b \x01(\v2\x1a.ourtaiko.duo.v1.ClockPongH\x00R\x05clock\x121\n" +
	"\x06notice\x18\t \x01(\v2\x17.ourtaiko.duo.v1.NoticeH\x00R\x06notice\x121\n" +
	"\x06closed\x18\n" +
	" \x01(\v2\x17.ourtaiko.duo.v1.ClosedH\x00R\x06closedB\x06\n" +
	"\x04kind\"\xd0\x01\n" +
	"\aWelcome\x12\x17\n" +
	"\auser_id\x18\x01 \x01(\tR\x06userId\x12)\n" +
	"\x04seat\x18\x02 \x01(\x0e2\x15.ourtaiko.duo.v1.SeatR\x04seat\x12!\n" +
	"\fresume_token\x18\x03 \x01(\tR\vresumeToken\x12\x1a\n" +
	"\bprotocol\x18\x04 \x01(\x05R\bprotocol\x12\x1f\n" +
	"\vacked_batch\x18\x05 \x01(\rR\n" +
	"ackedBatch\x12!\n" +
	"\freconnect_ms\x18\x06 \x01(\x05R\vreconnectMs\"\x8c\x03\n" +
	"\x04Room\x12\x12\n" +
	"\x04code\x18\x01 \x01(\tR\x04code\x12,\n" +
	"\x05phase\x18\x02 \x01(\x0e2\x16.ourtaiko.duo.v1.PhaseR\x05phase\x12\x14\n" +
	"\x05round\x18\x03 \x01(\x05R\x05round\x12\x1f\n" +
	"\vdeadline_ms\x18\x04 \x01(\x03R\n" +
	"deadlineMs\x12$\n" +
	"\x0eserver_time_ms\x18\x05 \x01(\x03R\fserverTimeMs\x12/\n" +
	"\achooser\x18\x06 \x01(\x0e2\x15.ourtaiko.duo.v1.SeatR\achooser\x121\n" +
	"\amembers\x18\a \x03(\v2\x17.ourtaiko.duo.v1.MemberR\amembers\x12)\n" +
	"\x04song\x18\b \x01(\v2\x15.ourtaiko.duo.v1.SongR\x04song\x12\x19\n" +
	"\bmatch_id\x18\t \x01(\tR\amatchId\x12\x1c\n" +
	"\tcompleted\x18\n" +
	" \x01(\x05R\tcompleted\x12\x1d\n" +
	"\n" +
	"stage_seed\x18\v \x01(\rR\tstageSeed\"\x86\x03\n" +
	"\x06Member\x12)\n" +
	"\x04seat\x18\x01 \x01(\x0e2\x15.ourtaiko.duo.v1.SeatR\x04seat\x12\x17\n" +
	"\auser_id\x18\x02 \x01(\tR\x06userId\x12\x1a\n" +
	"\bnickname\x18\x03 \x01(\tR\bnickname\x12\x1d\n" +
	"\n" +
	"avatar_url\x18\x04 \x01(\tR\tavatarUrl\x12\x1c\n" +
	"\tconnected\x18\x05 \x01(\bR\tconnected\x12,\n" +
	"\x05setup\x18\x06 \x01(\v2\x16.ourtaiko.duo.v1.SetupR\x05setup\x12\x14\n" +
	"\x05ready\x18\a \x01(\bR\x05ready\x12\x1a\n" +
	"\bprepared\x18\b \x01(\bR\bprepared\x12\x18\n" +
	"\aflipped\x18\t \x03(\x05R\aflipped\x12\x16\n" +
	"\x06loaded\x18\n" +
	" \x01(\bR\x06loaded\x12\x1a\n" +
	"\bfinished\x18\v \x01(\bR\bfinished\x12\x1b\n" +
	"\tleft_play\x18\f \x01(\bR\bleftPlay\x12\x14\n" +
	"\x05again\x18\r \x01(\bR\x05again\"\x8a\x01\n" +
	"\x04Song\x12\x16\n" +
	"\x06source\x18\x01 \x01(\tR\x06source\x12\x19\n" +
	"\bchart_id\x18\x02 \x01(\tR\achartId\x12\x14\n" +
	"\x05title\x18\x03 \x01(\tR\x05title\x12\x1a\n" +
	"\bsubtitle\x18\x04 \x01(\tR\bsubtitle\x12\x1d\n" +
	"\n" +
	"chart_json\x18\x05 \x01(\fR\tchartJson\"d\n" +
	"\tStartPlay\x12\x14\n" +
	"\x05round\x18\x01 \x01(\x05R\x05round\x12\x19\n" +
	"\bmatch_id\x18\x02 \x01(\tR\amatchId\x12&\n" +
	"\x0fstart_server_ms\x18\x03 \x01(\x01R\rstartServerMs\";\n" +
	"\bInputAck\x12\x19\n" +
	"\bmatch_id\x18\x01 \x01(\tR\amatchId\x12\x14\n" +
	"\x05batch\x18\x02 \x01(\rR\x05batch\"\x96\x01\n" +
	"\rPartnerFinish\x12\x19\n" +
	"\bmatch_id\x18\x01 \x01(\tR\amatchId\x12\x1d\n" +
	"\n" +
	"last_batch\x18\x02 \x01(\rR\tlastBatch\x12\x19\n" +
	"\bfinal_ms\x18\x03 \x01(\x01R\afinalMs\x120\n" +
	"\x05stats\x18\x04 \x01(\v2\x1a.ourtaiko.duo.v1.PlayStatsR\x05stats\"&\n" +
	"\tFinishAck\x12\x19\n" +
	"\bmatch_id\x18\x01 \x01(\tR\amatchId\"8\n" +
	"\tClockPong\x12\x0e\n" +
	"\x02id\x18\x01 \x01(\rR\x02id\x12\x1b\n" +
	"\tserver_ms\x18\x02 \x01(\x01R\bserverMs\"a\n" +
	"\x06Notice\x12\x12\n" +
	"\x04code\x18\x01 \x01(\tR\x04code\x12\x18\n" +
	"\amessage\x18\x02 \x01(\tR\amessage\x12)\n" +
	"\x04seat\x18\x03 \x01(\x0e2\x15.ourtaiko.duo.v1.SeatR\x04seat\"6\n" +
	"\x06Closed\x12\x12\n" +
	"\x04code\x18\x01 \x01(\tR\x04code\x12\x18\n" +
	"\amessage\x18\x02 \x01(\tR\amessage*6\n" +
	"\x04Seat\x12\x14\n" +
	"\x10SEAT_UNSPECIFIED\x10\x00\x12\v\n" +
	"\aSEAT_1P\x10\x01\x12\v\n" +
	"\aSEAT_2P\x10\x02*v\n" +
	"\x05Phase\x12\x15\n" +
	"\x11PHASE_UNSPECIFIED\x10\x00\x12\v\n" +
	"\aWAITING\x10\x01\x12\n" +
	"\n" +
	"\x06SELECT\x10\x02\x12\t\n" +
	"\x05SETUP\x10\x03\x12\v\n" +
	"\aLOADING\x10\x04\x12\f\n" +
	"\bSTARTING\x10\x05\x12\v\n" +
	"\aPLAYING\x10\x06\x12\n" +
	"\n" +
	"\x06RESULT\x10\a2T\n" +
	"\x03Duo\x12M\n" +
	"\aConnect\x12\x1e.ourtaiko.duo.v1.ClientMessage\x1a\x1e.ourtaiko.duo.v1.ServerMessage(\x010\x01B=Z#ourtaiko.dev/net/internal/duo/duopb\xaa\x02\x15OurTaiko.Remote.Protob\x06proto3"

var (
	file_ourtaiko_duo_v1_duo_proto_rawDescOnce sync.Once
	file_ourtaiko_duo_v1_duo_proto_rawDescData []byte
)

func file_ourtaiko_duo_v1_duo_proto_rawDescGZIP() []byte {
	file_ourtaiko_duo_v1_duo_proto_rawDescOnce.Do(func() {
		file_ourtaiko_duo_v1_duo_proto_rawDescData = protoimpl.X.CompressGZIP(unsafe.Slice(unsafe.StringData(file_ourtaiko_duo_v1_duo_proto_rawDesc), len(file_ourtaiko_duo_v1_duo_proto_rawDesc)))
	})
	return file_ourtaiko_duo_v1_duo_proto_rawDescData
}

var file_ourtaiko_duo_v1_duo_proto_enumTypes = make([]protoimpl.EnumInfo, 2)
var file_ourtaiko_duo_v1_duo_proto_msgTypes = make([]protoimpl.MessageInfo, 31)
var file_ourtaiko_duo_v1_duo_proto_goTypes = []any{
	(Seat)(0),             // 0: ourtaiko.duo.v1.Seat
	(Phase)(0),            // 1: ourtaiko.duo.v1.Phase
	(*ClientMessage)(nil), // 2: ourtaiko.duo.v1.ClientMessage
	(*Join)(nil),          // 3: ourtaiko.duo.v1.Join
	(*QuickMatch)(nil),    // 4: ourtaiko.duo.v1.QuickMatch
	(*CreatePrivate)(nil), // 5: ourtaiko.duo.v1.CreatePrivate
	(*Resume)(nil),        // 6: ourtaiko.duo.v1.Resume
	(*Leave)(nil),         // 7: ourtaiko.duo.v1.Leave
	(*PickSong)(nil),      // 8: ourtaiko.duo.v1.PickSong
	(*UnpickSong)(nil),    // 9: ourtaiko.duo.v1.UnpickSong
	(*Setup)(nil),         // 10: ourtaiko.duo.v1.Setup
	(*SetSetup)(nil),      // 11: ourtaiko.duo.v1.SetSetup
	(*Prepared)(nil),      // 12: ourtaiko.duo.v1.Prepared
	(*Loaded)(nil),        // 13: ourtaiko.duo.v1.Loaded
	(*StartAnswer)(nil),   // 14: ourtaiko.duo.v1.StartAnswer
	(*InputBatch)(nil),    // 15: ourtaiko.duo.v1.InputBatch
	(*PlayStats)(nil),     // 16: ourtaiko.duo.v1.PlayStats
	(*FinishPlay)(nil),    // 17: ourtaiko.duo.v1.FinishPlay
	(*AbandonPlay)(nil),   // 18: ourtaiko.duo.v1.AbandonPlay
	(*Again)(nil),         // 19: ourtaiko.duo.v1.Again
	(*ClockPing)(nil),     // 20: ourtaiko.duo.v1.ClockPing
	(*ServerMessage)(nil), // 21: ourtaiko.duo.v1.ServerMessage
	(*Welcome)(nil),       // 22: ourtaiko.duo.v1.Welcome
	(*Room)(nil),          // 23: ourtaiko.duo.v1.Room
	(*Member)(nil),        // 24: ourtaiko.duo.v1.Member
	(*Song)(nil),          // 25: ourtaiko.duo.v1.Song
	(*StartPlay)(nil),     // 26: ourtaiko.duo.v1.StartPlay
	(*InputAck)(nil),      // 27: ourtaiko.duo.v1.InputAck
	(*PartnerFinish)(nil), // 28: ourtaiko.duo.v1.PartnerFinish
	(*FinishAck)(nil),     // 29: ourtaiko.duo.v1.FinishAck
	(*ClockPong)(nil),     // 30: ourtaiko.duo.v1.ClockPong
	(*Notice)(nil),        // 31: ourtaiko.duo.v1.Notice
	(*Closed)(nil),        // 32: ourtaiko.duo.v1.Closed
}
var file_ourtaiko_duo_v1_duo_proto_depIdxs = []int32{
	3,  // 0: ourtaiko.duo.v1.ClientMessage.join:type_name -> ourtaiko.duo.v1.Join
	7,  // 1: ourtaiko.duo.v1.ClientMessage.leave:type_name -> ourtaiko.duo.v1.Leave
	8,  // 2: ourtaiko.duo.v1.ClientMessage.pick_song:type_name -> ourtaiko.duo.v1.PickSong
	9,  // 3: ourtaiko.duo.v1.ClientMessage.unpick_song:type_name -> ourtaiko.duo.v1.UnpickSong
	11, // 4: ourtaiko.duo.v1.ClientMessage.set_setup:type_name -> ourtaiko.duo.v1.SetSetup
	12, // 5: ourtaiko.duo.v1.ClientMessage.prepared:type_name -> ourtaiko.duo.v1.Prepared
	13, // 6: ourtaiko.duo.v1.ClientMessage.loaded:type_name -> ourtaiko.duo.v1.Loaded
	14, // 7: ourtaiko.duo.v1.ClientMessage.start_answer:type_name -> ourtaiko.duo.v1.StartAnswer
	15, // 8: ourtaiko.duo.v1.ClientMessage.inputs:type_name -> ourtaiko.duo.v1.InputBatch
	17, // 9: ourtaiko.duo.v1.ClientMessage.finish:type_name -> ourtaiko.duo.v1.FinishPlay
	18, // 10: ourtaiko.duo.v1.ClientMessage.abandon:type_name -> ourtaiko.duo.v1.AbandonPlay
	19, // 11: ourtaiko.duo.v1.ClientMessage.again:type_name -> ourtaiko.duo.v1.Again
	20, // 12: ourtaiko.duo.v1.ClientMessage.clock:type_name -> ourtaiko.duo.v1.ClockPing
	4,  // 13: ourtaiko.duo.v1.Join.quick_match:type_name -> ourtaiko.duo.v1.QuickMatch
	5,  // 14: ourtaiko.duo.v1.Join.create_private:type_name -> ourtaiko.duo.v1.CreatePrivate
	6,  // 15: ourtaiko.duo.v1.Join.resume:type_name -> ourtaiko.duo.v1.Resume
	10, // 16: ourtaiko.duo.v1.SetSetup.setup:type_name -> ourtaiko.duo.v1.Setup
	16, // 17: ourtaiko.duo.v1.FinishPlay.stats:type_name -> ourtaiko.duo.v1.PlayStats
	22, // 18: ourtaiko.duo.v1.ServerMessage.welcome:type_name -> ourtaiko.duo.v1.Welcome
	23, // 19: ourtaiko.duo.v1.ServerMessage.room:type_name -> ourtaiko.duo.v1.Room
	26, // 20: ourtaiko.duo.v1.ServerMessage.start_play:type_name -> ourtaiko.duo.v1.StartPlay
	15, // 21: ourtaiko.duo.v1.ServerMessage.inputs:type_name -> ourtaiko.duo.v1.InputBatch
	27, // 22: ourtaiko.duo.v1.ServerMessage.input_ack:type_name -> ourtaiko.duo.v1.InputAck
	28, // 23: ourtaiko.duo.v1.ServerMessage.partner_finish:type_name -> ourtaiko.duo.v1.PartnerFinish
	29, // 24: ourtaiko.duo.v1.ServerMessage.finish_ack:type_name -> ourtaiko.duo.v1.FinishAck
	30, // 25: ourtaiko.duo.v1.ServerMessage.clock:type_name -> ourtaiko.duo.v1.ClockPong
	31, // 26: ourtaiko.duo.v1.ServerMessage.notice:type_name -> ourtaiko.duo.v1.Notice
	32, // 27: ourtaiko.duo.v1.ServerMessage.closed:type_name -> ourtaiko.duo.v1.Closed
	0,  // 28: ourtaiko.duo.v1.Welcome.seat:type_name -> ourtaiko.duo.v1.Seat
	1,  // 29: ourtaiko.duo.v1.Room.phase:type_name -> ourtaiko.duo.v1.Phase
	0,  // 30: ourtaiko.duo.v1.Room.chooser:type_name -> ourtaiko.duo.v1.Seat
	24, // 31: ourtaiko.duo.v1.Room.members:type_name -> ourtaiko.duo.v1.Member
	25, // 32: ourtaiko.duo.v1.Room.song:type_name -> ourtaiko.duo.v1.Song
	0,  // 33: ourtaiko.duo.v1.Member.seat:type_name -> ourtaiko.duo.v1.Seat
	10, // 34: ourtaiko.duo.v1.Member.setup:type_name -> ourtaiko.duo.v1.Setup
	16, // 35: ourtaiko.duo.v1.PartnerFinish.stats:type_name -> ourtaiko.duo.v1.PlayStats
	0,  // 36: ourtaiko.duo.v1.Notice.seat:type_name -> ourtaiko.duo.v1.Seat
	2,  // 37: ourtaiko.duo.v1.Duo.Connect:input_type -> ourtaiko.duo.v1.ClientMessage
	21, // 38: ourtaiko.duo.v1.Duo.Connect:output_type -> ourtaiko.duo.v1.ServerMessage
	38, // [38:39] is the sub-list for method output_type
	37, // [37:38] is the sub-list for method input_type
	37, // [37:37] is the sub-list for extension type_name
	37, // [37:37] is the sub-list for extension extendee
	0,  // [0:37] is the sub-list for field type_name
}

func init() { file_ourtaiko_duo_v1_duo_proto_init() }
func file_ourtaiko_duo_v1_duo_proto_init() {
	if File_ourtaiko_duo_v1_duo_proto != nil {
		return
	}
	file_ourtaiko_duo_v1_duo_proto_msgTypes[0].OneofWrappers = []any{
		(*ClientMessage_Join)(nil),
		(*ClientMessage_Leave)(nil),
		(*ClientMessage_PickSong)(nil),
		(*ClientMessage_UnpickSong)(nil),
		(*ClientMessage_SetSetup)(nil),
		(*ClientMessage_Prepared)(nil),
		(*ClientMessage_Loaded)(nil),
		(*ClientMessage_StartAnswer)(nil),
		(*ClientMessage_Inputs)(nil),
		(*ClientMessage_Finish)(nil),
		(*ClientMessage_Abandon)(nil),
		(*ClientMessage_Again)(nil),
		(*ClientMessage_Clock)(nil),
	}
	file_ourtaiko_duo_v1_duo_proto_msgTypes[1].OneofWrappers = []any{
		(*Join_QuickMatch)(nil),
		(*Join_CreatePrivate)(nil),
		(*Join_RoomCode)(nil),
		(*Join_Resume)(nil),
		(*Join_SeatTicket)(nil),
	}
	file_ourtaiko_duo_v1_duo_proto_msgTypes[19].OneofWrappers = []any{
		(*ServerMessage_Welcome)(nil),
		(*ServerMessage_Room)(nil),
		(*ServerMessage_StartPlay)(nil),
		(*ServerMessage_Inputs)(nil),
		(*ServerMessage_InputAck)(nil),
		(*ServerMessage_PartnerFinish)(nil),
		(*ServerMessage_FinishAck)(nil),
		(*ServerMessage_Clock)(nil),
		(*ServerMessage_Notice)(nil),
		(*ServerMessage_Closed)(nil),
	}
	type x struct{}
	out := protoimpl.TypeBuilder{
		File: protoimpl.DescBuilder{
			GoPackagePath: reflect.TypeOf(x{}).PkgPath(),
			RawDescriptor: unsafe.Slice(unsafe.StringData(file_ourtaiko_duo_v1_duo_proto_rawDesc), len(file_ourtaiko_duo_v1_duo_proto_rawDesc)),
			NumEnums:      2,
			NumMessages:   31,
			NumExtensions: 0,
			NumServices:   1,
		},
		GoTypes:           file_ourtaiko_duo_v1_duo_proto_goTypes,
		DependencyIndexes: file_ourtaiko_duo_v1_duo_proto_depIdxs,
		EnumInfos:         file_ourtaiko_duo_v1_duo_proto_enumTypes,
		MessageInfos:      file_ourtaiko_duo_v1_duo_proto_msgTypes,
	}.Build()
	File_ourtaiko_duo_v1_duo_proto = out.File
	file_ourtaiko_duo_v1_duo_proto_goTypes = nil
	file_ourtaiko_duo_v1_duo_proto_depIdxs = nil
}

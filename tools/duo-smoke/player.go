package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"ourtaiko.dev/net/internal/duo"
	pb "ourtaiko.dev/net/internal/duo/duopb"
)

const (
	tick = 5 * time.Millisecond
	// Without strikes the progress goes this often.
	progressEvery = 100 * time.Millisecond
	// A batch or the finish not acknowledged for this long is sent again.
	sendAgain = 500 * time.Millisecond
	leadMs    = 1000
)

// song is one play: what this player sent, and what came of the partner's.
type song struct {
	match   string
	chooser pb.Seat
	startMs float64

	strikes []strike
	next    int
	endMs   float64
	batches []*pb.InputBatch
	acked   uint32
	stats   *pb.PlayStats
	ended   bool
	// When anything was last sent, sent again or acknowledged.
	sentAt, movedAt, finishAt time.Time
	finishAcked               bool
	wasCut                    bool
	// late are batches on their way: the line's delay.
	late []lateBatch

	partner       []*pb.InputBatch
	partnerFinish *pb.PartnerFinish
	// arrivals are how old the partner's progress was, in ms, as each batch came in.
	arrivals []float64
}

type lateBatch struct {
	at    time.Time
	batch *pb.InputBatch
}

// same checks that what this player got is what the other sent.
func (s *song) same(other *song) error {
	if len(s.partner) != len(other.batches) {
		return fmt.Errorf("%d batches arrived of %d", len(s.partner), len(other.batches))
	}
	for i, b := range s.partner {
		if !proto.Equal(b, other.batches[i]) {
			return fmt.Errorf("batch %d arrived as %v, sent as %v", i+1, b, other.batches[i])
		}
	}
	if s.partnerFinish == nil || !proto.Equal(s.partnerFinish.Stats, other.stats) || int(s.partnerFinish.LastBatch) != len(other.batches) {
		return fmt.Errorf("the partner's finish is %v", s.partnerFinish)
	}
	return nil
}

// player is one player: everything happens on run's goroutine.
type player struct {
	name          string
	client        pb.DuoClient
	session       string
	audio, digest string
	// stopAfter is how many songs to play before leaving; 0: until the room closes.
	stopAfter int
	// opened is told the number of a private room.
	opened chan string

	stream pb.Duo_ConnectClient
	hangUp context.CancelFunc
	// messages are the stream's; closed when it is over.
	messages chan arrival
	token    string
	seat     pb.Seat
	room     *pb.Room
	chooser  pb.Seat
	// done is what was already answered in the room's round and phase.
	done string
	// due is what to do a little later, for the round and phase it was meant for.
	due []chore

	epoch    time.Time
	pings    map[uint32]time.Time
	pingID   uint32
	pingAt   time.Time
	bestTrip time.Duration
	// clock is the server's clock minus this player's, in ms.
	clock float64

	playing *song
	played  []*song
}

type arrival struct {
	at      time.Time
	message *pb.ServerMessage
	err     error
}

type chore struct {
	at    time.Time
	state string
	f     func()
}

func newPlayer(name string, client pb.DuoClient, session string) *player {
	return &player{name: name, client: client, session: session, opened: make(chan string, 1), epoch: time.Now(), pings: map[uint32]time.Time{}}
}

// serverMs is the server's clock at a time of this machine.
func (p *player) serverMs(at time.Time) float64 {
	return float64(at.Sub(p.epoch))/float64(time.Millisecond) + p.clock
}

func (p *player) say(format string, args ...any) {
	fmt.Printf("%s  %-7s %s\n", time.Now().Format("15:04:05.000"), p.name, fmt.Sprintf(format, args...))
}

// show prints a message as one line of JSON. A chart's own JSON is replaced by its size.
func (p *player) show(arrow string, m proto.Message, quiet bool) {
	if quiet && !*shown {
		return
	}
	note := ""
	if s, ok := m.(*pb.ServerMessage); ok && len(s.GetRoom().GetSong().GetChartJson()) > 0 {
		clone := proto.Clone(s).(*pb.ServerMessage)
		note = fmt.Sprintf("   # chart_json: %d bytes", len(clone.GetRoom().Song.ChartJson))
		clone.GetRoom().Song.ChartJson = nil
		m = clone
	}
	line, _ := protojson.MarshalOptions{UseProtoNames: true}.Marshal(m)
	var compact bytes.Buffer
	if json.Compact(&compact, line) == nil {
		line = compact.Bytes()
	}
	p.say("%s %s%s", arrow, line, note)
}

func (p *player) send(m *pb.ClientMessage) {
	if p.stream == nil {
		return
	}
	p.show("->", m, m.GetInputs() != nil || m.GetClock() != nil)
	// A stream that broke is found by what reads it.
	p.stream.Send(m)
}

// connect opens a stream and sends the join.
func (p *player) connect(ctx context.Context, join *pb.Join) error {
	ctx, p.hangUp = context.WithCancel(metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+p.session))
	stream, err := p.client.Connect(ctx)
	if err != nil {
		return err
	}
	messages := make(chan arrival, 1024)
	p.stream, p.messages = stream, messages
	go func() {
		for {
			m, err := stream.Recv()
			messages <- arrival{time.Now(), m, err}
			if err != nil {
				return
			}
		}
	}()
	join.Protocol, join.Rules = duo.Protocol, 1
	p.send(&pb.ClientMessage{Kind: &pb.ClientMessage_Join{Join: join}})
	return nil
}

// drop loses the connection without a word, as a network does.
func (p *player) drop() {
	p.hangUp()
	p.stream, p.messages = nil, nil
	p.pings, p.pingAt = map[uint32]time.Time{}, time.Time{}
	if p.playing != nil {
		p.playing.late = nil
	}
}

func (p *player) resume(ctx context.Context) error {
	resume := &pb.Resume{Token: p.token}
	if s := p.playing; s != nil {
		resume.MatchId, resume.HaveBatch = s.match, uint32(len(s.partner))
	}
	return p.connect(ctx, &pb.Join{Target: &pb.Join_Resume{Resume: resume}})
}

// run plays until the room closes, the songs asked for are played or ctx ends.
func (p *player) run(ctx context.Context, join *pb.Join) error {
	if err := p.connect(ctx, join); err != nil {
		return err
	}
	defer func() { p.hangUp() }()
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	var back time.Time
	for {
		select {
		case <-ctx.Done():
			p.send(&pb.ClientMessage{Kind: &pb.ClientMessage_Leave{Leave: &pb.Leave{}}})
			// The word needs a moment to leave.
			time.Sleep(100 * time.Millisecond)
			return ctx.Err()
		case a := <-p.messages:
			if a.err != nil {
				if errors.Is(a.err, io.EOF) {
					return nil
				}
				return fmt.Errorf("%s: the stream ended: %w", p.name, a.err)
			}
			if err := p.take(a); err != nil {
				return fmt.Errorf("%s: %w", p.name, err)
			}
		case now := <-ticker.C:
			if p.stream == nil {
				if now.Before(back) {
					// The own play goes on without the line.
					p.play(now)
					continue
				}
				p.say("# back on a new connection")
				if err := p.resume(ctx); err != nil {
					return err
				}
			}
			if s := p.playing; s != nil && *cut > 0 && !s.wasCut && p.serverMs(now)-s.startMs >= float64(*cut)/float64(time.Millisecond) {
				p.say("# connection lost for %v", *cutFor)
				s.wasCut = true
				back = now.Add(*cutFor)
				p.drop()
				continue
			}
			p.work(now)
		}
	}
}

// work is what a moment asks for: a ping, chores that are due, the play.
func (p *player) work(now time.Time) {
	if p.token != "" && now.Sub(p.pingAt) >= map[bool]time.Duration{true: 100 * time.Millisecond, false: time.Second}[p.pingID < 10] {
		p.pingID++
		p.pingAt = now
		p.pings[p.pingID] = time.Now()
		p.send(&pb.ClientMessage{Kind: &pb.ClientMessage_Clock{Clock: &pb.ClockPing{Id: p.pingID}}})
	}
	due := p.due
	p.due = nil
	for _, c := range due {
		if now.Before(c.at) {
			p.due = append(p.due, c)
		} else if c.state == p.state() {
			c.f()
		}
	}
	p.play(now)
}

// state names the round and phase, so that each is answered once.
func (p *player) state() string { return fmt.Sprint(p.room.GetRound(), p.room.GetPhase()) }

// once does f a little later, once in this round and phase.
func (p *player) once(what string, f func()) {
	if key := p.state() + what; p.done != key {
		p.done = key
		p.due = append(p.due, chore{time.Now().Add(*ready), p.state(), f})
	}
}

func (p *player) take(a arrival) error {
	m := a.message
	p.show("<-", m, m.GetInputs() != nil || m.GetInputAck() != nil || m.GetClock() != nil)
	s := p.playing
	switch k := m.GetKind().(type) {
	case *pb.ServerMessage_Welcome:
		p.token, p.seat = k.Welcome.ResumeToken, k.Welcome.Seat
		if s != nil {
			// What the server lacks goes again, in order.
			s.acked = max(s.acked, k.Welcome.AckedBatch)
			s.movedAt, s.finishAt = time.Time{}, time.Time{}
		}
	case *pb.ServerMessage_Clock:
		sent, ok := p.pings[k.Clock.Id]
		delete(p.pings, k.Clock.Id)
		if trip := a.at.Sub(sent); ok && (p.bestTrip == 0 || trip <= p.bestTrip) {
			p.bestTrip = trip
			p.clock = k.Clock.ServerMs - float64(sent.Add(trip/2).Sub(p.epoch))/float64(time.Millisecond)
		}
	case *pb.ServerMessage_Room:
		return p.follow(k.Room)
	case *pb.ServerMessage_StartPlay:
		return p.start(k.StartPlay)
	case *pb.ServerMessage_InputAck:
		if s != nil && s.match == k.InputAck.MatchId && k.InputAck.Batch > s.acked {
			s.acked, s.movedAt = k.InputAck.Batch, a.at
		}
	case *pb.ServerMessage_Inputs:
		if s == nil || s.match != k.Inputs.MatchId {
			return fmt.Errorf("inputs of another match: %v", k.Inputs)
		}
		if int(k.Inputs.Batch) != len(s.partner)+1 {
			return fmt.Errorf("batch %d came after batch %d", k.Inputs.Batch, len(s.partner))
		}
		s.partner = append(s.partner, k.Inputs)
		s.arrivals = append(s.arrivals, p.serverMs(a.at)-s.startMs-k.Inputs.ProgressMs)
	case *pb.ServerMessage_PartnerFinish:
		if s != nil && s.match == k.PartnerFinish.MatchId {
			s.partnerFinish = k.PartnerFinish
		}
	case *pb.ServerMessage_FinishAck:
		if s != nil && s.match == k.FinishAck.MatchId {
			s.finishAcked = true
		}
	case *pb.ServerMessage_Closed:
		if k.Closed.Code != "LEFT" && p.stopAfter > 0 && len(p.played) < p.stopAfter {
			return fmt.Errorf("closed %s: %s", k.Closed.Code, k.Closed.Message)
		}
	}
	return nil
}

func (p *player) start(sp *pb.StartPlay) error {
	if p.playing == nil || p.playing.match != sp.MatchId {
		b, seconds, err := chooseBlock(p.room.Song.ChartJson, p.seat)
		if err != nil {
			return err
		}
		strikes, end, err := script(b, seconds)
		if err != nil {
			return err
		}
		p.playing = &song{match: sp.MatchId, chooser: p.chooser, startMs: sp.StartServerMs, strikes: strikes, endMs: end}
	}
	left := sp.StartServerMs - p.serverMs(time.Now())
	p.say("# match %s begins in %.0f ms: %d strikes, %.1f s", sp.MatchId, left, len(p.playing.strikes), p.playing.endMs/1000)
	p.send(&pb.ClientMessage{Kind: &pb.ClientMessage_StartAnswer{StartAnswer: &pb.StartAnswer{Round: sp.Round, MatchId: sp.MatchId, Ok: left > leadMs}}})
	return nil
}

// follow does what the room's phase asks of this player.
func (p *player) follow(room *pb.Room) error {
	if p.room == nil && room.Code != "" {
		p.say("# room %s", room.Code)
		p.opened <- room.Code
	}
	p.room = room
	var me, partner *pb.Member
	for _, m := range room.Members {
		if m.Seat == p.seat {
			me = m
		} else {
			partner = m
		}
	}
	round := room.Round
	if room.MatchId == "" && p.playing != nil {
		p.playing = nil
	}
	switch room.Phase {
	case pb.Phase_SELECT:
		p.chooser = room.Chooser
		if room.Chooser == p.seat {
			p.once("pick", func() {
				if *songID == "" {
					*songID = someSong()
				}
				source, id, _ := strings.Cut(*songID, "/")
				p.send(&pb.ClientMessage{Kind: &pb.ClientMessage_PickSong{PickSong: &pb.PickSong{Round: round, Source: source, ChartId: id}}})
			})
		}
	case pb.Phase_SETUP:
		p.chooser = room.Chooser
		b, _, err := chooseBlock(room.Song.ChartJson, p.seat)
		if err != nil {
			return err
		}
		p.once("ready", func() {
			setup := &pb.Setup{Course: b.Course, Side: b.Side, DifficultyId: b.ID, ChartHash: b.Hash, Level: b.Level, Speed: 10}
			p.send(&pb.ClientMessage{Kind: &pb.ClientMessage_SetSetup{SetSetup: &pb.SetSetup{Round: round, Setup: setup, Ready: true}}})
		})
	case pb.Phase_LOADING:
		if !me.Prepared {
			p.once("prepare", func() {
				p.send(&pb.ClientMessage{Kind: &pb.ClientMessage_Prepared{Prepared: &pb.Prepared{Round: round, Ok: true, AudioHash: p.audio}}})
			})
		} else if partner.GetPrepared() && !me.Loaded {
			p.once("load", func() {
				p.send(&pb.ClientMessage{Kind: &pb.ClientMessage_Loaded{Loaded: &pb.Loaded{Round: round, Ok: true, Digest_1P: p.digest, Digest_2P: p.digest, LeadMs: leadMs}}})
			})
		}
	case pb.Phase_RESULT:
		if s := p.playing; s != nil && !slices.Contains(p.played, s) {
			p.played = append(p.played, s)
			p.report(s, partner)
		}
		p.once("again", func() {
			if p.stopAfter > 0 && len(p.played) >= p.stopAfter {
				p.send(&pb.ClientMessage{Kind: &pb.ClientMessage_Leave{Leave: &pb.Leave{}}})
				return
			}
			p.send(&pb.ClientMessage{Kind: &pb.ClientMessage_Again{Again: &pb.Again{Round: round, Ready: true}}})
		})
	}
	return nil
}

func (p *player) report(s *song, partner *pb.Member) {
	strikes := 0
	for _, b := range s.partner {
		strikes += len(b.Types)
	}
	p.say("# result of %s: sent %d batches; got %d batches with %d strikes; the partner %s", s.match, len(s.batches), len(s.partner), strikes,
		map[bool]string{true: "left", false: "finished"}[partner.GetLeftPlay()])
	if n := len(s.arrivals); n > 0 {
		sorted := slices.Sorted(slices.Values(s.arrivals))
		p.say("# the partner's progress was %.0f ms old as it came (median; 95 %% %.0f, most %.0f); best trip %v", sorted[n/2], sorted[n*95/100], sorted[n-1], p.bestTrip.Round(time.Microsecond))
	}
}

// play sends what the song's time asks for: strikes as they happen, else progress.
func (p *player) play(now time.Time) {
	s := p.playing
	if s == nil || s.finishAcked {
		return
	}
	if at := p.serverMs(now) - s.startMs; !s.ended && at >= 0 {
		at = min(at, s.endMs)
		batch := &pb.InputBatch{MatchId: s.match, Batch: uint32(len(s.batches) + 1), ProgressMs: at}
		for s.next < len(s.strikes) && s.strikes[s.next].ms <= at && len(batch.Types) < 256 {
			batch.TimesMs = append(batch.TimesMs, s.strikes[s.next].ms)
			batch.Types = append(batch.Types, s.strikes[s.next].kind)
			s.next++
		}
		s.ended = at == s.endMs && (s.next == len(s.strikes) || s.strikes[s.next].ms > at)
		if len(batch.Types) > 0 || s.ended || now.Sub(s.sentAt) >= progressEvery {
			s.sentAt = now
			s.batches = append(s.batches, batch)
			if len(s.batches) == int(s.acked)+1 {
				s.movedAt = now
			}
			p.carry(now, batch)
		}
		if s.ended {
			n := int32(s.next)
			s.stats = &pb.PlayStats{Score: n * 1000, Good: n, MaxCombo: n, Gauge: 10000, Cleared: true, Crown: 1}
		}
	}
	if p.stream == nil || p.room.GetMatchId() != s.match {
		return
	}
	if missing := s.batches[min(int(s.acked), len(s.batches)):]; len(missing) > 0 && now.Sub(s.movedAt) >= sendAgain+*delay+*jitter {
		s.movedAt = now
		s.late = nil
		for _, b := range missing {
			p.carry(now, b)
		}
	}
	waiting := s.late
	s.late = nil
	for _, l := range waiting {
		if now.Before(l.at) {
			s.late = append(s.late, l)
		} else {
			p.send(&pb.ClientMessage{Kind: &pb.ClientMessage_Inputs{Inputs: l.batch}})
		}
	}
	if s.ended && now.Sub(s.finishAt) >= sendAgain {
		s.finishAt = now
		p.send(&pb.ClientMessage{Kind: &pb.ClientMessage_Finish{Finish: &pb.FinishPlay{MatchId: s.match, LastBatch: uint32(len(s.batches)), FinalMs: s.endMs, Stats: s.stats}}})
	}
}

// carry puts a batch on the line, which delays or loses it.
func (p *player) carry(now time.Time, batch *pb.InputBatch) {
	if p.stream == nil || rand.Float64() < *loss {
		return
	}
	if *delay == 0 && *jitter == 0 {
		p.send(&pb.ClientMessage{Kind: &pb.ClientMessage_Inputs{Inputs: batch}})
		return
	}
	at := now.Add(*delay + rand.N(*jitter+1))
	// One stream keeps its order: what is behind a late batch waits for it.
	if late := p.playing.late; len(late) > 0 && at.Before(late[len(late)-1].at) {
		at = late[len(late)-1].at
	}
	p.playing.late = append(p.playing.late, lateBatch{at, batch})
}

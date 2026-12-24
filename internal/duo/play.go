package duo

import (
	"math"

	pb "ourtaiko.dev/net/internal/duo/duopb"
)

// Recording is the batches received of a play, with none missing before them. It only grows,
// so that a copy is what it was when it was made, and may be read without the mutex held. They
// are kept as columns: a message for each would take five times the memory.
type Recording struct {
	matchID string
	// Batch n's strikes end before ends[n-1] of times and types; progress[n-1] is its promise.
	ends     []uint32
	progress []float64
	times    []float64
	types    []byte
}

func (r *Recording) last() uint32 { return uint32(len(r.ends)) }

func (r *Recording) add(b *pb.InputBatch) {
	r.matchID = b.MatchId
	r.times = append(r.times, b.TimesMs...)
	r.types = append(r.types, b.Types...)
	r.ends = append(r.ends, uint32(len(r.times)))
	r.progress = append(r.progress, b.ProgressMs)
}

func (r *Recording) batch(n uint32) *pb.InputBatch {
	from, to := uint32(0), r.ends[n-1]
	if n > 1 {
		from = r.ends[n-2]
	}
	return &pb.InputBatch{MatchId: r.matchID, Batch: n, TimesMs: r.times[from:to:to], Types: r.types[from:to:to], ProgressMs: r.progress[n-1]}
}

func inputs(b *pb.InputBatch) *pb.ServerMessage {
	return &pb.ServerMessage{Kind: &pb.ServerMessage_Inputs{Inputs: b}}
}

// play is what a player has sent of the match they are in. It is kept until the next song, so
// that a partner who dropped gets what they missed.
type play struct {
	Recording
	// claimed is the player's word that they reached the end; finish is that word once every
	// batch it speaks of is here.
	claimed, finish *pb.FinishPlay
	// left: the player gave the play up, or was away too long.
	left bool
}

func (p *play) over() bool { return p.finish != nil || p.left }

func (p *play) leave() { p.left = p.finish == nil }

// replay sends a partner who came back the batches after the last one they have.
func (p *play) replay(to Conn, have uint32) {
	to.Replay(p.Recording, have)
	if p.finish != nil {
		to.Send(partnerFinish(p.finish))
	}
}

func partnerFinish(f *pb.FinishPlay) *pb.ServerMessage {
	return &pb.ServerMessage{Kind: &pb.ServerMessage_PartnerFinish{PartnerFinish: &pb.PartnerFinish{MatchId: f.MatchId, LastBatch: f.LastBatch, FinalMs: f.FinalMs, Stats: f.Stats}}}
}

func chartTime(ms float64) bool { return !math.IsNaN(ms) && math.Abs(ms) <= maxTimeMs }

func checkBatch(b *pb.InputBatch) error {
	if b.GetBatch() == 0 {
		return broken("batches are numbered from 1")
	}
	if len(b.GetTimesMs()) != len(b.GetTypes()) || len(b.GetTypes()) > maxBatchInputs {
		return broken("a batch holds at most 256 inputs, each with a time and a type")
	}
	if !chartTime(b.GetProgressMs()) {
		return broken("progress_ms is no chart time")
	}
	for i, ms := range b.GetTimesMs() {
		if !chartTime(ms) || b.GetTypes()[i] > 3 {
			return broken("an input is no strike at a chart time")
		}
	}
	return nil
}

// input takes a batch of a player's strikes. The next one is kept and passed on at once; one
// that is here already changes nothing; one with others missing before it is not taken. In any
// case the player is told the last whole one, so that they send on from there.
func (r *Room) input(self *member, b *pb.InputBatch) error {
	p := &self.play
	if p.left {
		return nil
	}
	if err := checkBatch(b); err != nil {
		return err
	}
	if b.GetBatch() == p.last()+1 && p.finish == nil && (p.claimed == nil || b.GetBatch() <= p.claimed.LastBatch) {
		if p.last() == maxBatches || len(p.types)+len(b.GetTypes()) > maxInputs {
			return broken("the play holds too many inputs")
		}
		// The partner judges up to the progress promised: it stands when a later batch says less.
		progress := b.GetProgressMs()
		if n := len(p.progress); n > 0 {
			progress = max(progress, p.progress[n-1])
		}
		batch := &pb.InputBatch{MatchId: r.matchID, Batch: b.Batch, TimesMs: b.TimesMs, Types: b.Types, ProgressMs: progress}
		p.add(batch)
		r.tellPartner(self, inputs(batch))
		if r.phase == pb.Phase_PLAYING {
			r.observer.Batch(r.matchID, self.seat, batch)
		}
	}
	self.conn.Send(&pb.ServerMessage{Kind: &pb.ServerMessage_InputAck{InputAck: &pb.InputAck{MatchId: r.matchID, Batch: p.last()}}})
	r.settleFinish(self)
	return nil
}

// tellPartner passes something of a player's play on, if somebody plays with them.
func (r *Room) tellPartner(self *member, message *pb.ServerMessage) {
	if partner := r.other(self); partner != nil && partner.conn != nil && !partner.play.left {
		partner.conn.Send(message)
	}
}

// finish is a player's word that they reached the song's end. It counts once every batch it
// speaks of is here; until then the player is not answered and says it again.
func (r *Room) finish(self *member, f *pb.FinishPlay) error {
	p := &self.play
	if p.left {
		return nil
	}
	if !chartTime(f.GetFinalMs()) || f.GetStats() == nil {
		return broken("finish has no end or no counts")
	}
	if gauge := f.GetStats().GetGauge(); math.IsNaN(gauge) || math.IsInf(gauge, 0) {
		return broken("finish has no soul gauge")
	}
	if p.finish != nil {
		self.conn.Send(finishAck(r.matchID))
		return nil
	}
	if f.GetLastBatch() < p.last() {
		return broken("finish leaves out batches that were sent")
	}
	p.claimed = &pb.FinishPlay{MatchId: r.matchID, LastBatch: f.LastBatch, FinalMs: f.FinalMs, Stats: known(f.Stats)}
	r.settleFinish(self)
	return nil
}

func finishAck(matchID string) *pb.ServerMessage {
	return &pb.ServerMessage{Kind: &pb.ServerMessage_FinishAck{FinishAck: &pb.FinishAck{MatchId: matchID}}}
}

func (r *Room) settleFinish(self *member) {
	p := &self.play
	if p.finish != nil || p.claimed == nil || p.claimed.LastBatch != p.last() {
		return
	}
	p.finish = p.claimed
	self.conn.Send(finishAck(r.matchID))
	r.tellPartner(self, partnerFinish(p.finish))
	r.observer.Finished(r.matchID, self.seat, p.finish)
	r.changed()
	r.maybeEndPlay()
}

// abandon is a player giving the play up while staying in the room. Before the play began it
// voids the start.
func (r *Room) abandon(self *member) {
	if r.phase == pb.Phase_STARTING {
		r.fallBack("START_VOIDED", "A player gave the start up", self.seat)
		return
	}
	if r.phase != pb.Phase_PLAYING || self.play.over() {
		return
	}
	r.giveUp(self)
	r.changed()
	r.maybeEndPlay()
}

// giveUp ends a player's play before its end.
func (r *Room) giveUp(self *member) {
	self.play.leave()
	r.tellSeat(self)
}

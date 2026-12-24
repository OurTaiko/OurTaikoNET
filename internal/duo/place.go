package duo

import (
	pb "ourtaiko.dev/net/internal/duo/duopb"
)

// ask runs what a player asks of their room, unless the connection it came on is not theirs
// any more.
func (p *Place) ask(f func(*Room) error) error {
	p.m.mu.Lock()
	defer p.m.unlock()
	r := p.self.room
	if r.closed || p.self.conn != p.conn {
		return nil
	}
	return f(r)
}

// Disconnected is called when the player's stream ended, however it did.
func (p *Place) Disconnected() {
	p.m.mu.Lock()
	defer p.m.unlock()
	p.self.room.disconnected(p.self, p.conn)
}

// Handle is one message of the player after their join. What is about another round, match or
// phase than the room's is dropped. ClockPing is not for the room: the server answers it.
func (p *Place) Handle(message *pb.ClientMessage) error {
	return p.ask(func(r *Room) error {
		in := func(round int32, phases ...pb.Phase) bool {
			for _, phase := range phases {
				if r.phase == phase {
					return r.round == round
				}
			}
			return false
		}
		match := func(id string) bool { return id != "" && id == r.matchID }
		switch m := message.GetKind().(type) {
		case *pb.ClientMessage_Leave:
			r.leave(p.self, "LEFT", "Left the room")
		case *pb.ClientMessage_PickSong:
			if in(m.PickSong.GetRound(), pb.Phase_SELECT) {
				return r.pick(p.self, m.PickSong.GetSource(), m.PickSong.GetChartId())
			}
		case *pb.ClientMessage_UnpickSong:
			if in(m.UnpickSong.GetRound(), pb.Phase_SELECT, pb.Phase_SETUP) {
				r.unpick(p.self)
			}
		case *pb.ClientMessage_SetSetup:
			if in(m.SetSetup.GetRound(), pb.Phase_SETUP) {
				return r.setSetup(p.self, m.SetSetup.GetSetup(), m.SetSetup.GetReady())
			}
		case *pb.ClientMessage_Prepared:
			if in(m.Prepared.GetRound(), pb.Phase_LOADING) {
				return r.prepare(p.self, m.Prepared)
			}
		case *pb.ClientMessage_Loaded:
			if in(m.Loaded.GetRound(), pb.Phase_LOADING) {
				return r.load(p.self, m.Loaded)
			}
		case *pb.ClientMessage_StartAnswer:
			if in(m.StartAnswer.GetRound(), pb.Phase_STARTING) && match(m.StartAnswer.GetMatchId()) {
				r.answerStart(p.self, m.StartAnswer.GetOk())
			}
		// The one who answered the start first may be playing before the other's answer is here.
		case *pb.ClientMessage_Inputs:
			if match(m.Inputs.GetMatchId()) {
				return r.input(p.self, m.Inputs)
			}
		case *pb.ClientMessage_Finish:
			if match(m.Finish.GetMatchId()) && r.phase != pb.Phase_STARTING {
				return r.finish(p.self, m.Finish)
			}
		case *pb.ClientMessage_Abandon:
			if match(m.Abandon.GetMatchId()) {
				r.abandon(p.self)
			}
		case *pb.ClientMessage_Again:
			if in(m.Again.GetRound(), pb.Phase_RESULT) {
				r.playAgain(p.self, m.Again.GetReady())
			}
		case *pb.ClientMessage_Join:
			return broken("join is a stream's first message only")
		default:
			return broken("unknown message")
		}
		return nil
	})
}

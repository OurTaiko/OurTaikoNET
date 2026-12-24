package duo

import (
	pb "ourtaiko.dev/net/internal/duo/duopb"
)

// Observer watches a table: what the seats are told, and more. It is called with the manager's
// mutex held, in the order things happen: it must neither wait nor call the Manager, its
// tables or its places, only note what it is told. The messages are shared with others: they
// may be kept, and must not be changed.
//
// What is said of a match comes after its Started and before the Room that shows its RESULT.
// A start that is agreed on by nobody is not told of, except in Room.
type Observer interface {
	// Room is every snapshot the seats are sent.
	Room(room *pb.Room)
	// Started: everyone has agreed to the start of room.match_id; startServerMs is ClockMs at
	// its song time 0. digests are the charts' by seat, empty where nobody sits.
	Started(room *pb.Room, startServerMs float64, digests [2]string)
	// Batch is each batch of a seat (0 is 1P), once and with none missing before it; its
	// progress_ms never goes back.
	Batch(matchID string, seat int, batch *pb.InputBatch)
	// Seat: a player's connection was lost or is back, or they left the play (left; whoever
	// finished has not).
	Seat(matchID string, seat int, connected, left bool)
	// Finished: a player reached the end, and every batch up to last_batch has been told.
	Finished(matchID string, seat int, finish *pb.FinishPlay)
	// Gone: a player's place has ended for good. code is what their stream was closed with,
	// empty for one who was away too long. The snapshots may still show their play.
	Gone(userID string, seat int, code string)
	// Emptied: the table is closed, whoever closed it. Nothing comes after it.
	Emptied()
}

// unobserved is the observer of a room nobody watches.
type unobserved struct{}

func (unobserved) Room(*pb.Room)                        {}
func (unobserved) Started(*pb.Room, float64, [2]string) {}
func (unobserved) Batch(string, int, *pb.InputBatch)    {}
func (unobserved) Seat(string, int, bool, bool)         {}
func (unobserved) Finished(string, int, *pb.FinishPlay) {}
func (unobserved) Gone(string, int, string)             {}
func (unobserved) Emptied()                             {}

// tellSeat tells the observer how a player stands in the match, if one is on.
func (r *Room) tellSeat(p *member) {
	if r.phase == pb.Phase_PLAYING || r.phase == pb.Phase_RESULT {
		r.observer.Seat(r.matchID, p.seat, connected(p), p.play.left)
	}
}

// tellStarted tells the observer of the match, and what was sent of it already: whoever
// answered the start first may be playing before the other's answer is here.
func (r *Room) tellStarted() {
	var digests [2]string
	for p := range r.seated() {
		digests[p.seat] = [2]string{p.loaded.Digest_1P, p.loaded.Digest_2P}[p.seat]
	}
	r.observer.Started(r.snapshot(), r.startMs, digests)
	for p := range r.seated() {
		for n := uint32(1); n <= p.play.last(); n++ {
			r.observer.Batch(r.matchID, p.seat, p.play.batch(n))
		}
	}
}

package duo

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"math"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	pb "ourtaiko.dev/net/internal/duo/duopb"
	"ourtaiko.dev/net/internal/multiplay"
)

// member is one player's place in a room: their seat.
type member struct {
	multiplay.Player
	room *Room
	// seat is 0 for 1P, 1 for 2P.
	seat int
	// token takes the place back after a lost connection.
	token string
	// conn is nil while the player is disconnected; dropTimer runs while the place is kept.
	conn      Conn
	dropTimer *timer
	// gone: the player left for good. They stay in the room for what it shows of a play that the
	// other goes on with, or of its RESULT.
	gone bool

	// SETUP; the setup is fixed from LOADING on.
	setup *pb.Setup
	ready bool
	// LOADING.
	prepared *pb.Prepared
	loaded   *pb.Loaded
	// STARTING: the player can be in time.
	answered bool
	// STARTING, PLAYING and RESULT.
	play play
	// RESULT.
	again bool
}

func (p *member) pbSeat() pb.Seat { return pb.Seat(p.seat + 1) }

// Room is where one or two players play songs one after another: from the picking of a song to
// its RESULT. How they come to it, whose turn it is to pick and what becomes of it without one
// of them is its host's to say. Everything here expects the manager's mutex held; players ask
// through their Place.
type Room struct {
	m        *Manager
	host     host
	observer Observer
	// code is the number of a pair's private room, otherwise empty.
	code string
	// What both games speak.
	protocol, rules int32
	phase           pb.Phase
	round           int32
	closed          bool
	// members are by seat, nil where nobody sits. From SELECT on there is one at least, and
	// nobody new comes.
	members [2]*member
	// chooser is the seat that picks the song.
	chooser   int
	completed int32

	song        *multiplay.Song
	songMessage *pb.Song
	// wanted is the song the chooser picked while it is being looked up; looking says that
	// lookUp runs, which there is one of at most.
	wanted  *wish
	looking bool
	// stageSeed is what everybody who shows the round draws its stage with: from LOADING to RESULT,
	// 0 otherwise.
	stageSeed uint32
	// matchID names the start of STARTING, the play of PLAYING and its RESULT.
	matchID string
	startMs float64

	// maxNotes bounds the indexes of the flipped notes; 0: only their number is bounded
	// (maxFlipped).
	maxNotes int32
	// deadline is when phaseTimer fires.
	deadline   time.Time
	phaseTimer *timer
	// dirty: a snapshot is owed (Manager.unlock).
	dirty bool
}

// host is whoever opened a room: pairs, or a Table.
type host interface {
	// playOver is called when a play has come to its RESULT; completed says that everyone who
	// played finished it. The host sets whose turn the next song is, and may close the room.
	playOver(r *Room, completed bool)
	// partnerLeft is called when one of two has gone for good while no play was on, and again
	// when the one who stays asks for another song after a play the other has left.
	partnerLeft(r *Room, stays *member)
	// awaits is called when the last player has gone for good: whether the room waits on for
	// somebody who has yet to come. The host forgets what it kept for the one who has gone.
	awaits(gone *member) bool
	// dissolved is called when the room is no more.
	dissolved(r *Room)
}

func (r *Room) t() Timings { return r.m.deps.Timings }

// other is the partner of a member, nil when they are alone.
func (r *Room) other(self *member) *member { return r.members[1-self.seat] }

// busy: a song is being played or loaded to be.
func (r *Room) busy() bool {
	return r.phase == pb.Phase_LOADING || r.phase == pb.Phase_STARTING || r.phase == pb.Phase_PLAYING
}

// seated are the members, 1P first.
func (r *Room) seated() iter.Seq[*member] {
	return func(yield func(*member) bool) {
		for _, p := range r.members {
			if p != nil && !yield(p) {
				return
			}
		}
	}
}

// all says whether every member is as the test wants them.
func (r *Room) all(is func(*member) bool) bool {
	for p := range r.seated() {
		if !is(p) {
			return false
		}
	}
	return true
}

func connected(p *member) bool { return p.conn != nil }

/* ---------- coming and going ---------- */

// sit gives a player a seat of a room that waits; with both taken it begins.
func (r *Room) sit(self *member, seat int) {
	self.room, self.seat, r.members[seat] = r, seat, self
	if r.other(self) != nil {
		r.selectSong()
		return
	}
	r.setPhase(pb.Phase_WAITING)
	r.idle()
}

func (r *Room) welcome(self *member, acked uint32) *pb.ServerMessage {
	return &pb.ServerMessage{Kind: &pb.ServerMessage_Welcome{Welcome: &pb.Welcome{
		UserId: self.UserID, Seat: self.pbSeat(), ResumeToken: self.token, Protocol: r.protocol,
		AckedBatch: acked, ReconnectMs: int32(r.t().ReconnectGrace.Milliseconds()),
	}}}
}

// reconnect puts a player who dropped (or is still connected from before) on a new connection.
func (r *Room) reconnect(self *member, player multiplay.Player, conn Conn) {
	if self.conn != nil {
		self.conn.Close("REPLACED", "This account came in again from elsewhere")
	}
	self.dropTimer.cancel()
	self.dropTimer = nil
	self.Player, self.conn = player, conn
	r.changed()
	r.tellSeat(self)
}

// comeBack gives a player their place on a new connection, and sends what they missed of the
// match they are in.
func (r *Room) comeBack(self *member, player multiplay.Player, resume *pb.Resume, conn Conn) {
	r.reconnect(self, player, conn)
	inMatch := r.matchID != "" && resume.GetMatchId() == r.matchID
	var acked, have uint32
	if inMatch {
		acked, have = self.play.last(), resume.GetHaveBatch()
	}
	conn.Send(r.welcome(self, acked))
	// Whoever has not answered the start may not have been told of the match, nor of what the
	// partner has sent since they answered it.
	unanswered := r.phase == pb.Phase_STARTING && !self.answered
	if unanswered {
		conn.Send(r.startPlay())
	}
	if partner := r.other(self); partner != nil && (inMatch || unanswered) && !self.play.left {
		partner.play.replay(conn, have)
	}
	// The next step waits for the connection of all who are ready, or have loaded.
	r.maybeLoad()
	r.maybeStart()
}

// rejoin gives a player who joins without a resume the place they still have: their game was
// started again, or never got the first `welcome`. It knows nothing of the room, so that what
// only the old one knew (the notes flipped, the chart, the play) is lost, and nobody may wait
// for it.
func (r *Room) rejoin(self *member, player multiplay.Player, conn Conn) {
	r.reconnect(self, player, conn)
	conn.Send(r.welcome(self, 0))
	const lost = "A player's game was started again"
	switch r.phase {
	case pb.Phase_SETUP:
		self.ready = false
	case pb.Phase_LOADING:
		r.fallBack("LOAD_FAILED", lost, self.seat)
	case pb.Phase_STARTING:
		r.fallBack("START_VOIDED", lost, self.seat)
	case pb.Phase_PLAYING:
		r.giveUp(self)
		r.maybeEndPlay()
	}
}

// disconnected is called when a player's stream ended without `leave`: the place is kept for a
// while. A player who has another stream by now is left alone.
func (r *Room) disconnected(self *member, conn Conn) {
	if self.conn != conn || r.closed {
		return
	}
	self.conn = nil
	self.dropTimer = r.m.after(r.t().ReconnectGrace, func() {
		self.dropTimer = nil
		r.leave(self, "", "")
	})
	r.changed()
	r.tellSeat(self)
}

// leave ends a player's place for good, and their connection, if any, with the code. During a
// play the other plays on; otherwise the host says what becomes of the room. With nobody left
// it is closed, unless the host awaits somebody.
func (r *Room) leave(self *member, code, message string) {
	if r.closed || self.gone {
		return
	}
	r.part(self, code, message)
	r.giveUp(self)
	partner := r.other(self)
	if partner == nil || partner.gone {
		if r.host.awaits(self) {
			r.members[self.seat] = nil
			r.idle()
			return
		}
		r.close(code, message)
		return
	}
	// Their wish for another song was for one with the player who has gone.
	partner.again = false
	r.changed()
	if r.phase == pb.Phase_PLAYING {
		r.maybeEndPlay()
	} else {
		r.host.partnerLeft(r, partner)
	}
}

// part takes a member's place and connection from them.
func (r *Room) part(p *member, code, message string) {
	p.gone = true
	if p.conn != nil {
		p.conn.Close(code, message)
		p.conn = nil
	}
	p.dropTimer.cancel()
	p.dropTimer = nil
	r.m.forget(p)
	r.observer.Gone(p.UserID, p.seat, code)
}

// close ends the room: whoever is still in it is told why.
func (r *Room) close(code, message string) {
	if r.closed {
		return
	}
	for p := range r.seated() {
		if !p.gone {
			r.part(p, code, message)
		}
	}
	r.dissolve()
}

// dissolve takes the room away and leaves its members' places alone.
func (r *Room) dissolve() {
	r.closed = true
	r.phaseTimer.cancel()
	r.wantNothing()
	delete(r.m.rooms, r)
	r.host.dissolved(r)
}

/* ---------- phases ---------- */

func (r *Room) setPhase(phase pb.Phase) {
	r.phase = phase
	r.changed()
}

func (r *Room) setPhaseTimer(d time.Duration, f func()) {
	r.phaseTimer.cancel()
	r.deadline = r.m.deps.Now().Add(d)
	r.phaseTimer = r.m.after(d, f)
}

// idle (again) gives the players all the time a phase that waits for one of them has.
func (r *Room) idle() {
	r.closeIdle()
	r.changed()
}

// closeIdle closes the room when nothing happens from now on.
func (r *Room) closeIdle() {
	r.setPhaseTimer(r.t().Idle, func() { r.close("IDLE", "Nothing happened in the room for too long") })
}

// selectSong begins the next song: its chooser picks. It is for who is here still.
func (r *Room) selectSong() {
	for seat, p := range r.members {
		if p != nil && p.gone {
			r.members[seat] = nil
		}
	}
	if r.members[r.chooser] == nil {
		r.chooser = 1 - r.chooser
		r.wantNothing()
	}
	r.song, r.songMessage = nil, nil
	r.forgetPlay()
	for p := range r.seated() {
		p.setup, p.ready, p.prepared, p.loaded, p.again = nil, false, nil, nil, false
	}
	r.setPhase(pb.Phase_SELECT)
	r.idle()
}

// forgetPlay takes away what LOADING and STARTING gave the round, and how it was played.
func (r *Room) forgetPlay() {
	r.stageSeed, r.matchID, r.startMs = 0, "", 0
	for p := range r.seated() {
		p.answered, p.play = false, play{}
	}
}

// setUp is the song's SETUP, of a new round: nobody is ready.
func (r *Room) setUp() {
	r.round++
	r.forgetPlay()
	for p := range r.seated() {
		p.ready, p.prepared, p.loaded = false, nil, nil
	}
	r.setPhase(pb.Phase_SETUP)
	r.idle()
}

// fallBack gives a round up before its play began: back to the song's SETUP, and everyone is
// told why. seat is whose fault it was, -1 when it was not one player's.
func (r *Room) fallBack(code, message string, seat int) {
	r.m.deps.Logf("duo: back to setup: %s (seat %d): %q", code, seat+1, message)
	r.notice(nil, code, message, seat)
	r.setUp()
}

// pick is the chooser's song. The catalog is asked without the mutex, and without holding up
// what else the player sends.
func (r *Room) pick(self *member, source, chartID string) error {
	if len(source) > maxNameBytes || len(chartID) > maxNameBytes || strings.TrimSpace(source) == "" || strings.TrimSpace(chartID) == "" {
		return broken("pick_song names no song")
	}
	if self.seat != r.chooser {
		r.notice(self, "NOT_CHOOSER", "The other player picks this song", self.seat)
		return nil
	}
	if r.m.draining {
		r.notice(self, "DRAINING", "The server is about to restart: no song begins now", -1)
		return nil
	}
	if r.wanted != nil && r.wanted.source == source && r.wanted.chartID == chartID {
		return nil
	}
	r.wantNothing()
	r.wanted = &wish{source: source, chartID: chartID}
	r.idle()
	if !r.looking {
		r.looking = true
		r.m.deps.Go(r.lookUp)
	}
	return nil
}

// wish is a song being looked up. cancel stops the question once it is asked.
type wish struct {
	source, chartID string
	cancel          context.CancelFunc
}

// wantNothing takes a pick back that is still being looked up.
func (r *Room) wantNothing() {
	if r.wanted != nil && r.wanted.cancel != nil {
		r.wanted.cancel()
	}
	r.wanted = nil
}

// lookUp asks the catalog for the song wanted, and again when another was picked meanwhile. It
// runs without the mutex held (Deps.Go), which it takes between the questions.
func (r *Room) lookUp() {
	m := r.m
	m.mu.Lock()
	defer m.unlock()
	for r.wanted != nil {
		want := r.wanted
		var ctx context.Context
		ctx, want.cancel = context.WithTimeout(m.ctx, lookupTimeout)
		m.unlock()
		song, err := m.deps.Catalog.Get(ctx, want.source, want.chartID)
		want.cancel()
		m.mu.Lock()
		// The room may be gone, or the chooser have changed their mind, meanwhile.
		if r.wanted == want {
			r.wanted = nil
			r.lookedUp(song, err)
		}
	}
	r.looking = false
}

// lookedUp is the catalog's answer to the chooser's pick.
func (r *Room) lookedUp(song *multiplay.Song, err error) {
	if err == nil && song == nil {
		err = multiplay.ErrChartNotFound
	}
	if err != nil {
		message := "No such playable chart"
		if !errors.Is(err, multiplay.ErrChartNotFound) {
			r.m.deps.Logf("duo: chart lookup failed: %v", err)
			message = "The chart could not be looked up; try again"
		}
		r.notice(r.members[r.chooser], "SONG_UNAVAILABLE", message, r.chooser)
		return
	}
	r.song = song
	r.songMessage = &pb.Song{Source: song.Source, ChartId: song.ChartID, Title: song.Title, Subtitle: song.Subtitle, ChartJson: song.ChartJSON}
	r.setUp()
}

// unpick takes the song back, also while it is still being looked up.
func (r *Room) unpick(self *member) {
	if self.seat != r.chooser {
		r.notice(self, "NOT_CHOOSER", "The other player picks this song", self.seat)
		return
	}
	r.wantNothing()
	if r.phase == pb.Phase_SETUP {
		r.selectSong()
	}
}

// known is a copy of a message without what this server does not know in it: only that is
// kept and passed on. The message must hold no other messages.
func known[M proto.Message](message M) M {
	clone := proto.Clone(message).(M)
	clone.ProtoReflect().SetUnknown(nil)
	return clone
}

func checkSetup(s *pb.Setup) error {
	switch {
	case !slices.Contains(multiplay.CourseNames(), s.GetCourse()):
		return broken("setup names no course")
	case s.GetSide() != "single" && s.GetSide() != "p1" && s.GetSide() != "p2":
		return broken("setup names no side")
	case s.GetChartHash() == "" || len(s.GetChartHash()) > maxNameBytes:
		return broken("setup has no chart_hash")
	}
	return nil
}

// setSetup is how a player will play. Without a setup the last one stands.
func (r *Room) setSetup(self *member, setup *pb.Setup, ready bool) error {
	if setup == nil {
		setup = self.setup
	} else if err := checkSetup(setup); err != nil {
		return err
	} else {
		setup = known(setup)
	}
	if ready && setup == nil {
		return broken("ready without a setup")
	}
	if ready == self.ready && proto.Equal(setup, self.setup) {
		return nil
	}
	self.setup, self.ready = setup, ready
	if ready && r.m.draining {
		r.notice(self, "DRAINING", "The server is about to restart: no song begins now", -1)
	}
	r.idle()
	r.maybeLoad()
	return nil
}

func (r *Room) maybeLoad() {
	if r.phase != pb.Phase_SETUP || r.m.draining || !r.all(func(p *member) bool { return p.ready && connected(p) }) {
		return
	}
	// The games choose their stage while they load, before the match has its id.
	r.stageSeed = uint32(1 + r.m.deps.Intn(math.MaxUint32))
	r.setPhase(pb.Phase_LOADING)
	r.setPhaseTimer(r.t().Loading, func() {
		r.fallBack("LOAD_TIMEOUT", "The song was not loaded in time", r.missing(func(p *member) bool { return p.loaded != nil }))
	})
}

// missing is the seat of the one player who has not done what the round waits for, -1 when it
// is not one.
func (r *Room) missing(done func(*member) bool) int {
	seat := -1
	for p := range r.seated() {
		if !done(p) {
			if seat >= 0 {
				return -1
			}
			seat = p.seat
		}
	}
	return seat
}

func loadError(reason string) string {
	if reason == "" {
		return "The song could not be loaded"
	}
	return "The song could not be loaded: " + strings.ToValidUTF8(reason[:min(len(reason), 200)], "")
}

func (r *Room) prepare(self *member, prepared *pb.Prepared) error {
	if !prepared.GetOk() {
		r.fallBack("LOAD_FAILED", loadError(prepared.GetError()), self.seat)
		return nil
	}
	if self.prepared != nil {
		return nil
	}
	if hash := prepared.GetAudioHash(); hash == "" || len(hash) > maxNameBytes {
		return broken("prepared has no audio_hash")
	}
	if len(prepared.GetFlipped()) > maxFlipped {
		return broken("prepared flips too many notes")
	}
	last := int32(-1)
	for _, i := range prepared.GetFlipped() {
		if i <= last {
			return broken("the flipped notes are not ascending")
		}
		if r.maxNotes > 0 && i >= r.maxNotes {
			return broken("prepared flips a note no chart has")
		}
		last = i
	}
	self.prepared = &pb.Prepared{Ok: true, AudioHash: prepared.AudioHash, Flipped: prepared.Flipped}
	r.changed()
	if partner := r.other(self); partner != nil && partner.prepared != nil && !r.m.deps.agree(partner.prepared.AudioHash, prepared.AudioHash) {
		r.fallBack("AUDIO_MISMATCH", "The two games have different audio files", -1)
	}
	return nil
}

func (r *Room) load(self *member, loaded *pb.Loaded) error {
	if !loaded.GetOk() {
		r.fallBack("LOAD_FAILED", loadError(loaded.GetError()), self.seat)
		return nil
	}
	if self.loaded != nil {
		return nil
	}
	if !r.all(func(p *member) bool { return p.prepared != nil }) {
		return broken("loaded before both have prepared")
	}
	// A digest of each seat somebody plays at: what a game says of an empty one is not kept.
	digests := [2]string{loaded.GetDigest_1P(), loaded.GetDigest_2P()}
	for seat := range digests {
		if r.members[seat] == nil {
			digests[seat] = ""
		} else if digests[seat] == "" || len(digests[seat]) > maxNameBytes {
			return broken("loaded has not both digests")
		}
	}
	self.loaded = &pb.Loaded{Ok: true, Digest_1P: digests[0], Digest_2P: digests[1], LeadMs: loaded.LeadMs}
	r.changed()
	if partner := r.other(self); partner != nil && partner.loaded != nil {
		for seat, digest := range [2]string{partner.loaded.Digest_1P, partner.loaded.Digest_2P} {
			if !r.m.deps.agree(digest, digests[seat]) {
				r.fallBack("CHART_MISMATCH", fmt.Sprintf("The two games made different charts for %dP", seat+1), -1)
				return nil
			}
		}
	}
	r.maybeStart()
	return nil
}

// maybeStart names the match and the time it starts, once everyone has loaded and is there to
// be told.
func (r *Room) maybeStart() {
	if r.phase != pb.Phase_LOADING || !r.all(func(p *member) bool { return p.loaded != nil && connected(p) }) {
		return
	}
	lead := time.Duration(0)
	for p := range r.seated() {
		lead = max(lead, time.Duration(p.loaded.LeadMs)*time.Millisecond)
	}
	wait := r.t().StartAnswer + r.t().StartSpare + min(lead, r.t().MaxLead)
	r.matchID = r.m.deps.Hex(16)
	r.startMs = r.m.ClockMs() + float64(wait)/float64(time.Millisecond)
	r.setPhase(pb.Phase_STARTING)
	r.broadcast(r.startPlay())
	r.setPhaseTimer(r.t().StartAnswer, func() {
		r.fallBack("START_VOIDED", "The start was not answered in time", r.missing(func(p *member) bool { return p.answered }))
	})
}

func (r *Room) startPlay() *pb.ServerMessage {
	return &pb.ServerMessage{Kind: &pb.ServerMessage_StartPlay{StartPlay: &pb.StartPlay{Round: r.round, MatchId: r.matchID, StartServerMs: r.startMs}}}
}

func (r *Room) answerStart(self *member, ok bool) {
	if !ok {
		r.fallBack("START_VOIDED", "A player cannot be in time for the start", self.seat)
		return
	}
	self.answered = true
	if !r.all(func(p *member) bool { return p.answered }) {
		return
	}
	r.setPhase(pb.Phase_PLAYING)
	r.setPhaseTimer(r.t().MaxPlay, func() {
		for p := range r.seated() {
			if !p.play.over() {
				r.giveUp(p)
			}
		}
		r.changed()
		r.maybeEndPlay()
	})
	r.tellStarted()
}

// maybeEndPlay shows the result once everyone has finished the play or left it.
func (r *Room) maybeEndPlay() {
	if r.phase != pb.Phase_PLAYING || !r.all(func(p *member) bool { return p.play.over() }) {
		return
	}
	completed := r.all(func(p *member) bool { return p.play.finish != nil })
	if completed {
		r.completed++
	}
	r.setPhase(pb.Phase_RESULT)
	r.idle()
	r.host.playOver(r, completed)
}

// playAgain is a player's wish for another song, or its taking back.
func (r *Room) playAgain(self *member, ready bool) {
	if partner := r.other(self); ready && partner != nil && partner.gone {
		if r.host.partnerLeft(r, self); r.closed {
			return
		}
	}
	if ready == self.again {
		return
	}
	self.again = ready
	if ready && r.m.draining {
		r.notice(self, "DRAINING", "The server is about to restart: no song begins now", -1)
	}
	r.idle()
	r.maybeSelect()
}

func (r *Room) maybeSelect() {
	if r.phase == pb.Phase_RESULT && !r.m.draining && r.all(func(p *member) bool { return p.again || p.gone }) {
		r.selectSong()
	}
}

/* ---------- messages ---------- */

// notice tells one player, or with to nil everyone, something. seat is whose fault it was, -1
// when it was not one player's.
func (r *Room) notice(to *member, code, message string, seat int) {
	out := &pb.ServerMessage{Kind: &pb.ServerMessage_Notice{Notice: &pb.Notice{Code: code, Message: message, Seat: pb.Seat(seat + 1)}}}
	if to == nil {
		r.broadcast(out)
	} else if to.conn != nil {
		to.conn.Send(out)
	}
}

func (r *Room) broadcast(message *pb.ServerMessage) {
	for p := range r.seated() {
		if p.conn != nil {
			p.conn.Send(message)
		}
	}
}

// changed notes that a snapshot is owed. However many changes one operation makes, there is
// one, when the manager's mutex is released.
func (r *Room) changed() {
	if !r.dirty && !r.closed {
		r.dirty = true
		r.m.dirty = append(r.m.dirty, r)
	}
}

func (r *Room) snapshot() *pb.Room {
	room := &pb.Room{
		Code: r.code, Phase: r.phase, Round: r.round, DeadlineMs: r.deadline.UnixMilli(), ServerTimeMs: r.m.deps.Now().UnixMilli(),
		Chooser: pb.Seat(r.chooser + 1), Song: r.songMessage, MatchId: r.matchID, Completed: r.completed,
		StageSeed: r.stageSeed,
	}
	for p := range r.seated() {
		room.Members = append(room.Members, &pb.Member{
			Seat: p.pbSeat(), UserId: p.UserID, Nickname: p.Nickname, AvatarUrl: p.AvatarURL, Connected: p.conn != nil,
			Setup: p.setup, Ready: p.ready, Prepared: p.prepared != nil, Flipped: p.prepared.GetFlipped(), Loaded: p.loaded != nil,
			Finished: p.play.finish != nil, LeftPlay: p.play.left, Again: p.again,
		})
	}
	return room
}

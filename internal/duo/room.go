package duo

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	pb "ourtaiko.dev/net/internal/duo/duopb"
	"ourtaiko.dev/net/internal/multiplay"
)

// member is one player's place in a room: their seat, for as long as the room lives.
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
	// gone: the player left during a play, which the other goes on with. There is no way back.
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

// Room is one room. Everything here expects the manager's mutex held; players ask through
// their Place.
type Room struct {
	m *Manager
	// code is the number of a private room, empty for a quick match.
	code string
	// What both games speak.
	protocol, rules int32
	phase           pb.Phase
	round           int32
	closed          bool
	// members are by seat; the second is nil while WAITING.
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
	// matchID names the start of STARTING, the play of PLAYING and its RESULT.
	matchID string
	startMs float64

	// deadline is when phaseTimer fires.
	deadline   time.Time
	phaseTimer *timer
	// dirty: a snapshot is owed to the members (Manager.unlock).
	dirty bool
}

func (r *Room) t() Timings { return r.m.deps.Timings }

// other is the partner of a member; nil while WAITING.
func (r *Room) other(self *member) *member { return r.members[1-self.seat] }

// busy: a song is being played or loaded to be.
func (r *Room) busy() bool {
	return r.phase == pb.Phase_LOADING || r.phase == pb.Phase_STARTING || r.phase == pb.Phase_PLAYING
}

// both says whether both players are there and as the test wants them.
func (r *Room) both(is func(*member) bool) bool {
	return r.members[0] != nil && r.members[1] != nil && is(r.members[0]) && is(r.members[1])
}

func connected(p *member) bool { return p.conn != nil }

/* ---------- coming and going ---------- */

// enter gives a new player the next seat; with two the room begins.
func (r *Room) enter(player multiplay.Player, conn Conn) *member {
	self := &member{Player: player, token: r.m.deps.Hex(32), conn: conn}
	if r.members[0] == nil {
		self.room, r.members[0] = r, self
		r.setPhase(pb.Phase_WAITING)
		r.idle()
		return self
	}
	r.pairWith(self)
	return self
}

// pairWith gives a player the second seat of a room that waits, and the room begins.
func (r *Room) pairWith(self *member) {
	self.room, self.seat, r.members[1] = r, 1, self
	r.m.notWaiting(r)
	r.selectSong()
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
}

// comeBack gives a player their place on a new connection, and sends what they missed of the
// match they are in.
func (r *Room) comeBack(self *member, player multiplay.Player, resume *pb.Resume, conn Conn) {
	r.reconnect(self, player, conn)
	if r.phase == pb.Phase_WAITING && r.code == "" {
		// Whoever asked for a quick match while this player was away waits in a room of their own.
		if waiting := r.m.waitingFor(self.UserID, r.protocol, r.rules); waiting != nil {
			r.dissolve()
			waiting.pairWith(self)
			conn.Send(waiting.welcome(self, 0))
			return
		}
	}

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
	if (inMatch || unanswered) && !self.play.left {
		r.other(self).play.replay(conn, have)
	}
	// Two who are ready, or have loaded, wait for one another's connection.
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
		self.play.leave()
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
}

// leave ends a player's place for good, and their connection, if any, with the code. During a
// play the other plays on and the room stays for them, as it does in RESULT for one who dropped
// and may still be owed the play's end; otherwise it is closed.
func (r *Room) leave(self *member, code, message string) {
	if r.closed || self.gone {
		return
	}
	if self.conn != nil {
		self.conn.Close(code, message)
		self.conn = nil
	}
	self.dropTimer.cancel()
	self.dropTimer = nil
	partner := r.other(self)
	playsOn := r.phase == pb.Phase_PLAYING && !partner.gone
	comesBack := r.phase == pb.Phase_RESULT && !partner.gone && !connected(partner)
	if playsOn || comesBack {
		self.gone = true
		r.m.forget(self)
		self.play.leave()
		// Their wish for another song was for one with the player who has gone.
		partner.again = false
		r.changed()
		r.maybeEndPlay()
		return
	}
	r.close("PARTNER_LEFT", "The other player left the room")
}

// close ends the room: whoever is still connected is told why.
func (r *Room) close(code, message string) {
	if r.closed {
		return
	}
	r.dissolve()
	for _, p := range r.members {
		if p == nil {
			continue
		}
		p.dropTimer.cancel()
		if p.conn != nil {
			p.conn.Close(code, message)
			p.conn = nil
		}
		r.m.forget(p)
	}
}

// dissolve takes the room away and leaves its members' places alone.
func (r *Room) dissolve() {
	r.closed = true
	r.phaseTimer.cancel()
	r.wantNothing()
	r.m.notWaiting(r)
	delete(r.m.rooms, r)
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
	r.setPhaseTimer(r.t().Idle, func() { r.close("IDLE", "Nothing happened in the room for too long") })
	r.changed()
}

// selectSong begins the next song: its chooser picks.
func (r *Room) selectSong() {
	r.song, r.songMessage = nil, nil
	r.forgetMatch()
	for _, p := range r.members {
		p.setup, p.ready, p.prepared, p.loaded, p.again = nil, false, nil, nil, false
	}
	r.setPhase(pb.Phase_SELECT)
	r.idle()
}

func (r *Room) forgetMatch() {
	r.matchID, r.startMs = "", 0
	for _, p := range r.members {
		p.answered, p.play = false, play{}
	}
}

// setUp is the song's SETUP, of a new round: neither is ready.
func (r *Room) setUp() {
	r.round++
	r.forgetMatch()
	for _, p := range r.members {
		p.ready, p.prepared, p.loaded = false, nil, nil
	}
	r.setPhase(pb.Phase_SETUP)
	r.idle()
}

// fallBack gives a round up before its play began: back to the song's SETUP, and both are told
// why. seat is whose fault it was, -1 when it was not one player's.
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
	if r.phase != pb.Phase_SETUP || r.m.draining || !r.both(func(p *member) bool { return p.ready && connected(p) }) {
		return
	}
	r.setPhase(pb.Phase_LOADING)
	r.setPhaseTimer(r.t().Loading, func() {
		r.fallBack("LOAD_TIMEOUT", "The song was not loaded in time", r.missing(func(p *member) bool { return p.loaded != nil }))
	})
}

// missing is the seat of the one player who has not done what the other has, -1 when neither
// or both have.
func (r *Room) missing(done func(*member) bool) int {
	first, second := done(r.members[0]), done(r.members[1])
	switch {
	case first && !second:
		return 1
	case second && !first:
		return 0
	}
	return -1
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
		last = i
	}
	self.prepared = &pb.Prepared{Ok: true, AudioHash: prepared.AudioHash, Flipped: prepared.Flipped}
	r.changed()
	if partner := r.other(self); partner.prepared != nil && !r.m.deps.agree(partner.prepared.AudioHash, prepared.AudioHash) {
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
	if !r.both(func(p *member) bool { return p.prepared != nil }) {
		return broken("loaded before both have prepared")
	}
	for _, digest := range []string{loaded.GetDigest_1P(), loaded.GetDigest_2P()} {
		if digest == "" || len(digest) > maxNameBytes {
			return broken("loaded has not both digests")
		}
	}
	self.loaded = &pb.Loaded{Ok: true, Digest_1P: loaded.Digest_1P, Digest_2P: loaded.Digest_2P, LeadMs: loaded.LeadMs}
	r.changed()
	if partner := r.other(self).loaded; partner != nil {
		for seat, digests := range [2][2]string{{partner.Digest_1P, loaded.Digest_1P}, {partner.Digest_2P, loaded.Digest_2P}} {
			if !r.m.deps.agree(digests[0], digests[1]) {
				r.fallBack("CHART_MISMATCH", fmt.Sprintf("The two games made different charts for %dP", seat+1), -1)
				return nil
			}
		}
	}
	r.maybeStart()
	return nil
}

// maybeStart names the match and the time it starts, once both have loaded and are there to be
// told.
func (r *Room) maybeStart() {
	if r.phase != pb.Phase_LOADING || !r.both(func(p *member) bool { return p.loaded != nil && connected(p) }) {
		return
	}
	lead := time.Duration(max(r.members[0].loaded.LeadMs, r.members[1].loaded.LeadMs, 0)) * time.Millisecond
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
	if !r.both(func(p *member) bool { return p.answered }) {
		return
	}
	r.setPhase(pb.Phase_PLAYING)
	r.setPhaseTimer(r.t().MaxPlay, func() {
		for _, p := range r.members {
			p.play.leave()
		}
		r.changed()
		r.maybeEndPlay()
	})
}

// maybeEndPlay shows the result once each player has finished the play or left it.
func (r *Room) maybeEndPlay() {
	if r.phase != pb.Phase_PLAYING || !r.both(func(p *member) bool { return p.play.over() }) {
		return
	}
	finished := func(p *member) bool { return p.play.finish != nil }
	for _, p := range r.members {
		if p.gone && !finished(r.other(p)) {
			// Nobody finished, and one of them is not even here.
			r.close("PARTNER_LEFT", "The other player left the room")
			return
		}
	}
	if r.both(finished) {
		r.completed++
		r.chooser = 1 - r.chooser
	}
	r.setPhase(pb.Phase_RESULT)
	r.idle()
}

// playAgain is a player's wish for another song, or its taking back.
func (r *Room) playAgain(self *member, ready bool) {
	if ready && r.other(self).gone {
		r.close("PARTNER_LEFT", "The other player left the room")
		return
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
	if r.phase == pb.Phase_RESULT && !r.m.draining && r.both(func(p *member) bool { return p.again }) {
		r.selectSong()
	}
}

/* ---------- messages ---------- */

// notice tells one player, or with to nil both, something. seat is whose fault it was, -1 when
// it was not one player's.
func (r *Room) notice(to *member, code, message string, seat int) {
	out := &pb.ServerMessage{Kind: &pb.ServerMessage_Notice{Notice: &pb.Notice{Code: code, Message: message, Seat: pb.Seat(seat + 1)}}}
	if to == nil {
		r.broadcast(out)
	} else if to.conn != nil {
		to.conn.Send(out)
	}
}

func (r *Room) broadcast(message *pb.ServerMessage) {
	for _, p := range r.members {
		if p != nil && p.conn != nil {
			p.conn.Send(message)
		}
	}
}

// changed notes that the members are owed a snapshot. However many changes one operation
// makes, they get one, when the manager's mutex is released.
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
	}
	for _, p := range r.members {
		if p == nil {
			continue
		}
		room.Members = append(room.Members, &pb.Member{
			Seat: p.pbSeat(), UserId: p.UserID, Nickname: p.Nickname, AvatarUrl: p.AvatarURL, Connected: p.conn != nil,
			Setup: p.setup, Ready: p.ready, Prepared: p.prepared != nil, Flipped: p.prepared.GetFlipped(), Loaded: p.loaded != nil,
			Finished: p.play.finish != nil, LeftPlay: p.play.left, Again: p.again,
		})
	}
	return room
}

// Package presence is whether a player is at the game or the website right now, and what they
// are doing there.
//
// A client that has a player signed in says so again and again (a report): the game for each
// seat about every thirty seconds and whenever its screen changes, the website while its page
// is shown. Each report is of one session, a game's seat or a browser's tab, which names itself;
// it stands until its time is up (TTL, or as long as the report asks for a play that sends
// nothing until the song is over) or the client says it has left. A player with a session
// standing is online, and is doing what the foremost of their sessions says: a game before the
// website, a play before anything else, otherwise the latest. Nothing else makes a player
// online: the site infers nothing from their other requests.
//
// The sessions live in the memory of the site's program, which runs as one (as the chats'
// waiters do, package chat): nothing a report says outlives it for more than minutes, so
// none of it is written down, and a restarted site learns it again from the next reports.
// What is kept is when a player was last seen (net.player_presence, migration 0058), written
// when they leave and every few minutes while they stay.
//
// Players who follow one another are told when the other comes online: the answer to a report
// names those who did since the session's report before (Board.Report, Service.news). Coming
// online is going from no session to one; a player already at the website who opens the game
// "started the game". Neither is told twice within Quiet, nor of a player who was gone for
// less than Quiet, nor in the first minutes of a site that has just started, when every
// player's next report looks like an arrival.
//
// Who may see a player's presence is the player's choice (package gamesettings,
// presenceVisibility): everyone, the players who follow them and whom they follow, or nobody.
// A player never shows to someone they have blocked. To anyone who may not see them they are
// offline, with no last time seen: hidden cannot be told from away.
//
// Board is the sessions and does no I/O; its clock is the caller's. Service is the routes
// around it, the database and the players' names.
package presence

import (
	"sort"
	"sync"
	"time"
)

const (
	// TTL is how long a report stands when it asks for nothing else: three of the game's
	// reports.
	TTL = 90 * time.Second
	// Interval is how often a client is asked to report, in the answer to each report.
	Interval = 30 * time.Second
	// MinTTL and MaxTTL bound what a report may ask for. The longest is for a play that sends
	// nothing until it is over; no play lasts longer, a 段位 course of several songs included.
	MinTTL = 30 * time.Second
	MaxTTL = 20 * time.Minute
	// MaxSessions is how many sessions a player has at once; another one ends the one that
	// reported longest ago.
	MaxSessions = 8
	// Quiet is how long a player must have been gone for their return to be news, and the
	// least time between two pieces of news of one kind about one player.
	Quiet = 10 * time.Minute
	// Settling is how long a Board tells no news after it was made: a site that has just
	// started knows nobody, and everyone's next report looks like an arrival.
	Settling = 2 * time.Minute
	// SaveEvery is how often a player who stays is written down as seen.
	SaveEvery = 5 * time.Minute
	// newsKept is how long a piece of news waits for the sessions it is for: longer than any
	// session goes between two reports and still stands, but for one in a play.
	newsKept = 2 * TTL
	// maxNews is the most news one answer carries; a player of many friends who all arrive at
	// once is told of the first of them.
	maxNews = 20
)

// The clients a session is of.
const (
	Game = "game"
	Web  = "web"
)

// The activities of each client. One a client names that is not among its own is taken as the
// first of them (Idle), so that a newer client's new screen shows as "at the game" to a site
// that does not know it yet.
var activities = map[string][]string{
	Game: {"menu", "song_select", "playing", "result", "dan", "battle", "story", "multi_room", "remote_room", "world_lobby"},
	Web:  {"browsing", "viewing_chart", "editing"},
}

// Playing is the activity that goes before every other of a player's sessions.
const Playing = "playing"

// Idle is the activity of a client when it names none the site knows.
func Idle(client string) string { return activities[client][0] }

// Activities are the activities of a client, the idle one first.
func Activities(client string) []string { return activities[client] }

// Doing is what a session's player is doing: the activity and what it is about.
type Doing struct {
	Client   string
	Activity string
	// Source and ChartID name the chart played or looked at, DanID the 段位 course; Course and
	// Mode say how it is played. Each is empty where the activity has none or the client gave
	// none (a chart of the player's own disk has no ID).
	Source, ChartID, DanID, Course, Mode string
}

// The kinds of news: a player came online, or one who was at the website started the game. A
// player who comes online at the game "started the game" too, and is told as that.
const (
	CameOnline  = "online"
	StartedGame = "game"
)

// News is a player having come online, as a session is told.
type News struct {
	User string
	Kind string
}

type session struct {
	doing Doing
	// since is when the session began doing what it does; reported and until, when it last
	// said so and how long that stands.
	since, reported, until time.Time
	// seen is the number of the last news the session was told or came after.
	seen uint64
}

type player struct {
	sessions map[string]*session
	// gone is when the player's last session ended, zero for one never seen to leave.
	gone time.Time
	// told is when news of each kind was last made about the player.
	toldOnline, toldGame time.Time
	// saved is when the player was last written down as seen.
	saved time.Time
}

type news struct {
	seq  uint64
	at   time.Time
	user string
	kind string
}

// Left is a player whose last session ended: when, and at which client.
type Left struct {
	User   string
	At     time.Time
	Client string
}

// Board is every player's sessions. The zero Board is not ready: use NewBoard.
type Board struct {
	mu      sync.Mutex
	started time.Time
	players map[string]*player
	news    []news
	seq     uint64
	// left are the players gone since Sweep last gave them.
	left []Left
}

// NewBoard is an empty board made at now.
func NewBoard(now time.Time) *Board {
	return &Board{started: now, players: map[string]*player{}}
}

// Reported is what a report made of the board.
type Reported struct {
	// News are the players who came online since this session's report before, the session's
	// own player left out, oldest first. Who of them the player may be told of is the
	// caller's to say.
	News []News
	// Save: the player is due to be written down as seen.
	Save bool
}

// Report is a session of user saying what it does, to stand for ttl (0: TTL; bounded by MinTTL
// and MaxTTL).
func (b *Board) Report(user, id string, doing Doing, ttl time.Duration, now time.Time) Reported {
	switch {
	case ttl == 0:
		ttl = TTL
	case ttl < MinTTL:
		ttl = MinTTL
	case ttl > MaxTTL:
		ttl = MaxTTL
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.players[user]
	if p == nil {
		p = &player{sessions: map[string]*session{}}
		b.players[user] = p
	}
	b.prune(user, p, now)
	wasOnline, wasAtGame := len(p.sessions) > 0, p.at(Game)
	s := p.sessions[id]
	if s == nil {
		if len(p.sessions) >= MaxSessions {
			p.drop(p.stalest())
		}
		// A session is told only of what happens after it began.
		s = &session{since: now, seen: b.seq}
		p.sessions[id] = s
	} else if s.doing != doing {
		s.since = now
	}
	s.doing, s.reported, s.until = doing, now, now.Add(ttl)

	// What this report is news of, if anything, comes after what the session is told now: a
	// session is not told of its own player.
	out := Reported{News: b.unseen(user, s, now)}
	back := !wasOnline && (p.gone.IsZero() || now.Sub(p.gone) >= Quiet)
	switch {
	case now.Sub(b.started) < Settling:
	case doing.Client == Game && (back || wasOnline && !wasAtGame) && now.Sub(p.toldGame) >= Quiet:
		p.toldGame = now
		// Who is told they started the game need not be told they are online as well.
		p.toldOnline = now
		b.tell(user, StartedGame, now)
	case doing.Client != Game && back && now.Sub(p.toldOnline) >= Quiet:
		p.toldOnline = now
		b.tell(user, CameOnline, now)
	}
	s.seen = b.seq
	if now.Sub(p.saved) >= SaveEvery {
		p.saved, out.Save = now, true
	}
	return out
}

// Leave ends a session of user; one that is not there is no error. It reports whether that
// was the player's last, and the client it was of.
func (b *Board) Leave(user, id string, now time.Time) (last bool, client string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.players[user]
	if p == nil {
		return false, ""
	}
	b.prune(user, p, now)
	s := p.sessions[id]
	if s == nil {
		return false, ""
	}
	p.drop(id)
	if len(p.sessions) > 0 {
		return false, s.doing.Client
	}
	p.gone, p.saved = now, time.Time{}
	return true, s.doing.Client
}

// Status is a player's presence: what the foremost of their sessions does and since when.
type Status struct {
	Doing
	Since time.Time
}

// Of is the presence of each of users who is online.
func (b *Board) Of(users []string, now time.Time) map[string]Status {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := map[string]Status{}
	for _, user := range users {
		p := b.players[user]
		if p == nil {
			continue
		}
		b.prune(user, p, now)
		if s := p.foremost(); s != nil {
			out[user] = Status{s.doing, s.since}
		}
	}
	return out
}

// Count is how many players are online: all of them, and those of them at the game.
type Count struct {
	Online, Game int
}

// Count counts the players online at now.
func (b *Board) Count(now time.Time) Count {
	b.mu.Lock()
	defer b.mu.Unlock()
	var c Count
	for user, p := range b.players {
		b.prune(user, p, now)
		if len(p.sessions) == 0 {
			continue
		}
		c.Online++
		if p.at(Game) {
			c.Game++
		}
	}
	return c
}

// Sweep ends the sessions whose time is up, forgets the players and the news nobody needs any
// more, and gives the players who have left since it was last called (their time having run
// out; one who said so is Leave's to tell).
func (b *Board) Sweep(now time.Time) []Left {
	b.mu.Lock()
	defer b.mu.Unlock()
	for user, p := range b.players {
		b.prune(user, p, now)
		// A player long gone is as one never seen: their return is news either way.
		if len(p.sessions) == 0 && now.Sub(p.gone) >= Quiet && now.Sub(p.toldOnline) >= Quiet && now.Sub(p.toldGame) >= Quiet {
			delete(b.players, user)
		}
	}
	keep := 0
	for keep < len(b.news) && now.Sub(b.news[keep].at) >= newsKept {
		keep++
	}
	b.news = append(b.news[:0], b.news[keep:]...)
	left := b.left
	b.left = nil
	return left
}

// prune ends the sessions of p whose time was up by now. Called with the board locked.
func (b *Board) prune(user string, p *player, now time.Time) {
	if len(p.sessions) == 0 {
		return
	}
	var last *session
	for id, s := range p.sessions {
		if s.until.After(now) {
			continue
		}
		if last == nil || s.until.After(last.until) {
			last = s
		}
		delete(p.sessions, id)
	}
	if len(p.sessions) == 0 && last != nil {
		// The player was last known to be there when their last session reported.
		p.gone, p.saved = last.until, time.Time{}
		b.left = append(b.left, Left{user, last.reported, last.doing.Client})
	}
}

// tell makes news of user. Called with the board locked.
func (b *Board) tell(user, kind string, now time.Time) {
	b.seq++
	b.news = append(b.news, news{b.seq, now, user, kind})
}

// unseen is the news s has not been told, but its own player's. Called with the board locked.
func (b *Board) unseen(user string, s *session, now time.Time) []News {
	var out []News
	for _, n := range b.news {
		if n.seq <= s.seen || n.user == user || now.Sub(n.at) >= newsKept {
			continue
		}
		if out = append(out, News{n.user, n.kind}); len(out) == maxNews {
			break
		}
	}
	return out
}

func (p *player) at(client string) bool {
	for _, s := range p.sessions {
		if s.doing.Client == client {
			return true
		}
	}
	return false
}

func (p *player) drop(id string) { delete(p.sessions, id) }

// stalest is the session that reported longest ago.
func (p *player) stalest() string {
	ids := p.order(func(a, b *session) bool { return a.reported.Before(b.reported) })
	return ids[0]
}

// foremost is the session that says what the player is doing: a game's before a website's, a
// play before anything else, then the one that reported last. Nil for a player with none.
func (p *player) foremost() *session {
	rank := func(s *session) int {
		switch {
		case s.doing.Client == Game && s.doing.Activity == Playing:
			return 2
		case s.doing.Client == Game:
			return 1
		}
		return 0
	}
	ids := p.order(func(a, b *session) bool {
		if rank(a) != rank(b) {
			return rank(a) > rank(b)
		}
		return a.reported.After(b.reported)
	})
	if len(ids) == 0 {
		return nil
	}
	return p.sessions[ids[0]]
}

// order is the sessions' names with those less puts first first, and by name among equals, so
// that the same sessions always give the same answer.
func (p *player) order(less func(a, b *session) bool) []string {
	ids := make([]string, 0, len(p.sessions))
	for id := range p.sessions {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := p.sessions[ids[i]], p.sessions[ids[j]]
		if less(a, b) {
			return true
		}
		if less(b, a) {
			return false
		}
		return ids[i] < ids[j]
	})
	return ids
}

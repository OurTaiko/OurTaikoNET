package presence

import (
	"context"
	"log"
	"net/http"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/gamesettings"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

const (
	// MaxBody is the largest report the routes read, in bytes.
	MaxBody = 1 << 10
	// MaxAsked is how many players one question may be about.
	MaxAsked = 100
	// MaxReports is how many reports a player may make in a minute, over all their sessions:
	// one each half minute and one for every change of screen come to far fewer.
	MaxReports = 60
)

// DB is a pool, a connection or a transaction that reads and writes net.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Person is a player as an answer names them.
type Person struct {
	Nickname   string
	AvatarPath string
}

// Auth says who a request is from: a *web.Problem (401, or with write 403 for a request that may
// not change anything, such as a website's request without its CSRF token) when nobody may ask.
type Auth func(r *http.Request, write bool) (user string, err error)

// Service is the presence of the site's players: the board, and what the routes need around
// it.
type Service struct {
	DB    DB
	Board *Board
	// People names players for the news of them (their nickname and avatar); one it does not
	// name is told with neither. Nil: nobody is named.
	People func(ctx context.Context, ids []string) map[string]Person
	// Now is the clock; nil: time.Now. Tests move it.
	Now func() time.Time

	mu sync.Mutex
	// How many reports each player made in the minute that began at since.
	reports map[string]window
}

type window struct {
	since time.Time
	count int
}

// New is the presence of the players in db, nobody online.
func New(db DB) *Service {
	s := &Service{DB: db, reports: map[string]window{}}
	s.Board = NewBoard(s.now())
	return s
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Run sweeps the board until ctx ends, and writes down when the players whose time ran out
// were last seen.
func (s *Service) Run(ctx context.Context) {
	tick := time.NewTicker(Interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.Sweep(ctx)
		}
	}
}

// Sweep is one round of Run.
func (s *Service) Sweep(ctx context.Context) {
	now := s.now()
	for _, left := range s.Board.Sweep(now) {
		s.seen(ctx, left.User, left.Client, left.At)
	}
	s.mu.Lock()
	for user, w := range s.reports {
		if now.Sub(w.since) >= time.Minute {
			delete(s.reports, user)
		}
	}
	s.mu.Unlock()
}

// allowed counts a report of user and says whether it is within MaxReports a minute.
func (s *Service) allowed(user string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.reports[user]
	if now.Sub(w.since) >= time.Minute {
		w = window{since: now}
	}
	w.count++
	s.reports[user] = w
	return w.count <= MaxReports
}

// seen writes down that user was last seen at at, at client, unless they show to nobody: of
// such a player nothing is kept. A failure is only logged: the next report or the next
// leaving writes it again.
func (s *Service) seen(ctx context.Context, user, client string, at time.Time) {
	_, err := s.DB.Exec(ctx, `INSERT INTO net.player_presence AS kept (user_id,last_seen_at,last_client)
 SELECT $1,$2,$3 WHERE NOT EXISTS (SELECT 1 FROM net.game_settings WHERE user_id=$1 AND settings->>$4=$5)
 ON CONFLICT(user_id) DO UPDATE SET last_seen_at=EXCLUDED.last_seen_at, last_client=EXCLUDED.last_client
 WHERE kept.last_seen_at<EXCLUDED.last_seen_at`,
		user, at, client, gamesettings.PresenceVisibility, gamesettings.VisibleToNobody)
	if err != nil {
		log.Printf("presence: last seen: %v", err)
	}
}

// visible reads which of users viewer may see the presence of, and when each of those was last
// seen (zero: never written down). viewer is "" for a visitor. A player sees themselves; one
// who has blocked the viewer shows to them never; otherwise the player's presenceVisibility
// says: everyone, the players they follow who follow them, or nobody.
func (s *Service) visible(ctx context.Context, viewer string, users []string) (map[string]time.Time, error) {
	rows, err := s.DB.Query(ctx, `SELECT u.id, p.last_seen_at
 FROM unnest($2::text[]) AS u(id)
 LEFT JOIN net.game_settings g ON g.user_id=u.id
 LEFT JOIN net.player_presence p ON p.user_id=u.id
 WHERE u.id=$1 OR (
   NOT EXISTS (SELECT 1 FROM net.chat_blocks WHERE user_id=u.id AND blocked_id=$1)
   AND CASE COALESCE(g.settings->>$3,$4)
     WHEN $4 THEN true
     WHEN $5 THEN EXISTS (SELECT 1 FROM net.follows WHERE follower_id=$1 AND followee_id=u.id)
              AND EXISTS (SELECT 1 FROM net.follows WHERE follower_id=u.id AND followee_id=$1)
     ELSE false END)`,
		viewer, users, gamesettings.PresenceVisibility, gamesettings.VisibleToEveryone, gamesettings.VisibleToMutual)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]time.Time{}
	for rows.Next() {
		var id string
		var at *time.Time
		if err := rows.Scan(&id, &at); err != nil {
			return nil, err
		}
		if at != nil {
			out[id] = *at
		} else {
			out[id] = time.Time{}
		}
	}
	return out, rows.Err()
}

// friends reads which of users user is told of when they come online: those user follows, who
// follow user and show to them; none when user has turned the news off (friendOnlineNotice).
func (s *Service) friends(ctx context.Context, user string, users []string) (map[string]bool, error) {
	rows, err := s.DB.Query(ctx, `SELECT u.id FROM unnest($2::text[]) AS u(id)
 LEFT JOIN net.game_settings g ON g.user_id=u.id
 WHERE COALESCE(g.settings->>$3,$4)<>$5
   AND EXISTS (SELECT 1 FROM net.follows WHERE follower_id=$1 AND followee_id=u.id)
   AND EXISTS (SELECT 1 FROM net.follows WHERE follower_id=u.id AND followee_id=$1)
   AND NOT EXISTS (SELECT 1 FROM net.chat_blocks WHERE user_id=u.id AND blocked_id=$1)
   AND NOT EXISTS (SELECT 1 FROM net.game_settings WHERE user_id=$1 AND settings->$6='false'::jsonb)`,
		user, users, gamesettings.PresenceVisibility, gamesettings.VisibleToEveryone, gamesettings.VisibleToNobody, gamesettings.FriendOnlineNotice)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// Arrival is a player who came online, as the answer to a report tells a player who follows
// them and whom they follow.
type Arrival struct {
	UserID     string `json:"userId"`
	Nickname   string `json:"nickname" doc:"Empty while the account center does not answer."`
	AvatarPath string `json:"avatarPath" doc:"The avatar's path under the distribution root (see GET /distribution/source); may be empty."`
	Kind       string "json:\"kind\" enum:\"online,game\" doc:\"`game`: the player started the game, having been away or at the website. `online`: the player came to the website, having been away.\""
}

// news is what user is told of the players in found: those among them who are user's friends,
// named. A failure to read who they are tells nothing, and is logged: news is not worth
// failing a report for.
func (s *Service) news(ctx context.Context, user string, found []News) []Arrival {
	out := []Arrival{}
	if len(found) == 0 {
		return out
	}
	ids := make([]string, 0, len(found))
	for _, n := range found {
		if !slices.Contains(ids, n.User) {
			ids = append(ids, n.User)
		}
	}
	friends, err := s.friends(ctx, user, ids)
	if err != nil {
		log.Printf("presence: friends: %v", err)
		return out
	}
	ids = slices.DeleteFunc(ids, func(id string) bool { return !friends[id] })
	if len(ids) == 0 {
		return out
	}
	var people map[string]Person
	if s.People != nil {
		people = s.People(ctx, ids)
	}
	// Of a player who came online and then started the game, the later is told.
	kinds := map[string]string{}
	for _, n := range found {
		kinds[n.User] = n.Kind
	}
	for _, id := range ids {
		out = append(out, Arrival{id, people[id].Nickname, people[id].AvatarPath, kinds[id]})
	}
	return out
}

// Report is what a session says of itself.
type Report struct {
	Session  string "json:\"session\" pattern:\"^[A-Za-z0-9_-]{8,64}$\" doc:\"The session's name, made up by the client and kept for as long as it runs: a game's seat, a browser's tab. Reports under one name are of one session; a player has at most 8, and another ends the one that reported longest ago.\""
	Activity string "json:\"activity\" doc:\"What the player is doing. The game's: `menu`, `song_select`, `playing`, `result`, `dan`, `battle`, `story`, `multi_room`, `remote_room`, `world_lobby`. The website's: `browsing`, `viewing_chart`, `editing`. One the server does not know is taken as `menu` or `browsing`, so that a newer client's new screen is not refused.\""
	Source   string `json:"source,omitempty" enum:"fanmade,official" doc:"The source of the chart the activity is about; needed with chartId."`
	ChartID  string `json:"chartId,omitempty" pattern:"^[0-9a-f]{32}$" doc:"The chart played, shown in the result or looked at. Left out for a chart of the player's own disk; the server does not check that it exists."`
	DanID    string `json:"danId,omitempty" pattern:"^[0-9a-f]{32}$" doc:"The 段位 course, with activity dan."`
	Course   string `json:"course,omitempty" enum:"Easy,Normal,Hard,Oni,Edit" doc:"The course played."`
	Mode     string `json:"mode,omitempty" enum:"single,double,practice,ghost,multi,remote" doc:"How the chart is played."`
	TTL      int    `json:"ttl,omitempty" minimum:"0" maximum:"1200" doc:"How many seconds the report stands without another, from 30 to 1200; 0 or left out is 90. A game that sends nothing during a play asks for the play's length and a little more."`
}

var (
	sessionName = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)
	hexID       = regexp.MustCompile(`^[0-9a-f]{32}$`)
	sources     = []string{"fanmade", "official"}
	courses     = []string{"Easy", "Normal", "Hard", "Oni", "Edit"}
	modes       = []string{"single", "double", "practice", "ghost", "multi", "remote"}
)

// read is the report as the board takes it, of a session of client; its error says which value
// is wrong.
func (r Report) read(client string) (Doing, time.Duration, *web.Problem) {
	bad := func(message string) (Doing, time.Duration, *web.Problem) {
		return Doing{}, 0, web.NewProblem(400, "PRESENCE_INVALID", message)
	}
	switch {
	case !sessionName.MatchString(r.Session):
		return bad("session must be 8 to 64 letters, digits, - or _")
	case r.Activity == "" || len(r.Activity) > 32:
		return bad("activity must be 1 to 32 characters")
	case r.Source != "" && !slices.Contains(sources, r.Source):
		return bad("source must be fanmade or official")
	case r.ChartID != "" && !hexID.MatchString(r.ChartID):
		return bad("chartId must be a chart's ID")
	case r.DanID != "" && !hexID.MatchString(r.DanID):
		return bad("danId must be a 段位 course's ID")
	case r.ChartID != "" && r.Source == "":
		return bad("chartId needs its source")
	case r.Course != "" && !slices.Contains(courses, r.Course):
		return bad("course must be Easy, Normal, Hard, Oni or Edit")
	case r.Mode != "" && !slices.Contains(modes, r.Mode):
		return bad("mode must be single, double, practice, ghost, multi or remote")
	case r.TTL < 0 || r.TTL > int(MaxTTL/time.Second):
		return bad("ttl must be from 0 to 1200")
	}
	doing := Doing{Client: client, Activity: r.Activity, Source: r.Source, ChartID: r.ChartID, DanID: r.DanID, Course: r.Course, Mode: r.Mode}
	if !slices.Contains(Activities(client), doing.Activity) {
		// A screen this site does not know: the player is at the client, and no more is said.
		doing = Doing{Client: client, Activity: Idle(client)}
	}
	return doing, time.Duration(r.TTL) * time.Second, nil
}

type reportInput struct {
	Body Report
}

// ReportedAnswer is the answer to a report.
type ReportedAnswer struct {
	CameOnline []Arrival `json:"cameOnline" doc:"The players who came online since this session's report before, of those the player follows who follow them: those who show their presence to them, and none when the player has turned friendOnlineNotice off. A session's first report names nobody."`
	Interval   int       `json:"interval" doc:"How many seconds from now the server asks for the session's next report, unless what the player is doing changes before."`
}

type leaveInput struct {
	Session string "query:\"session\" required:\"true\" pattern:\"^[A-Za-z0-9_-]{8,64}$\" doc:\"The session's name, as its reports gave it.\""
}

// Presence is one player's presence as a viewer may see it.
type Presence struct {
	UserID     string     `json:"userId"`
	Online     bool       `json:"online" doc:"Whether the player is at the game or the website now. Also false for a player the viewer may not see the presence of, who cannot be told from one who is away."`
	Client     string     `json:"client,omitempty" enum:"game,web" doc:"Where an online player is: the game before the website when at both."`
	Activity   string     `json:"activity,omitempty" enum:"menu,song_select,playing,result,dan,battle,story,multi_room,remote_room,world_lobby,browsing,viewing_chart,editing" doc:"What an online player is doing."`
	Source     string     `json:"source,omitempty" enum:"fanmade,official" doc:"The source of chartId. With a danId alone, what a client from before the courses were the site's named."`
	ChartID    string     `json:"chartId,omitempty" doc:"The chart the activity is about, as the player's client named it: it may not exist, or not be the viewer's to see."`
	DanID      string     `json:"danId,omitempty" doc:"The 段位 course the activity is about, as the player's client named it."`
	Course     string     `json:"course,omitempty" enum:"Easy,Normal,Hard,Oni,Edit"`
	Mode       string     `json:"mode,omitempty" enum:"single,double,practice,ghost,multi,remote"`
	Since      *time.Time `json:"since,omitempty" doc:"Since when an online player has been doing this."`
	LastSeenAt *time.Time `json:"lastSeenAt,omitempty" doc:"When a player who is not online was last seen; absent for one never seen, and for one the viewer may not see the presence of."`
}

type presenceInput struct {
	IDs []string `query:"ids" required:"true" minItems:"1" maxItems:"100" doc:"The players' account IDs, separated by commas; at most 100."`
}

type getPresenceResponse struct {
	Players []Presence `json:"players" doc:"One for each ID asked, in the order asked."`
}

// Summary is how many players are online.
type Summary struct {
	Online int `json:"online" doc:"Players at the game or the website now, each counted once, those who show their presence to nobody among them."`
	Game   int `json:"game" doc:"Those of them at the game."`
	Web    int `json:"web" doc:"Those of them at the website only."`
}

// The routes' paths.
const (
	GamePath    = "/api/game/presence"
	SitePath    = "/api/me/presence"
	ReadPath    = "/api/presence"
	SummaryPath = "/api/presence/summary"
)

// Routes serves the reports of one client on mux, for players auth signs in: the game's (with
// its token) when game, the website's (with its session) when not. The site mounts it once for
// each, and Readers once.
//
//	PUT    /api/game/presence {"session","activity",…} → {"cameOnline": […], "interval": 30}
//	DELETE /api/game/presence?session=…                → {"ok": true}
//	PUT    /api/me/presence, DELETE /api/me/presence   the same, for the website
func (s *Service) Routes(mux *http.ServeMux, game bool, auth Auth) {
	inner := http.NewServeMux()
	s.Operations(game, auth)(operations.New(inner, operations.Config{}))
	path := SitePath
	if game {
		path = GamePath
	}
	mux.Handle("PUT "+path, begin(inner))
	mux.Handle("DELETE "+path, begin(inner))
}

// Readers serves what anyone may ask on mux; viewer says who asks, "" for a visitor.
//
//	GET /api/presence?ids=a,b,c → {"players": [{"userId","online",…}, …]}
//	GET /api/presence/summary   → {"online","game","web"}
func (s *Service) Readers(mux *http.ServeMux, viewer func(*http.Request) string) {
	inner := http.NewServeMux()
	s.ReadOperations(viewer)(operations.New(inner, operations.Config{}))
	mux.Handle("GET "+ReadPath, begin(inner))
	mux.Handle("GET "+SummaryPath, begin(inner))
}

// begin marks an answer as this request's own: presence is of this moment, and never served
// from a cache.
func begin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-ID", web.NewID())
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// Operations declares the reports' routes for the game or the website (Routes).
func (s *Service) Operations(game bool, auth Auth) func(huma.API) {
	client := Web
	if game {
		client = Game
	}
	report := func(ctx context.Context, in *reportInput) (*operations.Answer[ReportedAnswer], error) {
		user, err := auth(operations.Request(ctx), true)
		if err != nil {
			return nil, err
		}
		doing, ttl, problem := in.Body.read(client)
		if problem != nil {
			return nil, problem
		}
		now := s.now()
		if !s.allowed(user, now) {
			return nil, web.NewProblem(429, "RATE_LIMITED", "上报过于频繁，请稍后再试")
		}
		reported := s.Board.Report(user, in.Body.Session, doing, ttl, now)
		if reported.Save {
			s.seen(ctx, user, client, now)
		}
		return operations.With(ReportedAnswer{s.news(ctx, user, reported.News), int(Interval / time.Second)}), nil
	}
	leave := func(ctx context.Context, in *leaveInput) (*operations.Answer[operations.OK], error) {
		user, err := auth(operations.Request(ctx), true)
		if err != nil {
			return nil, err
		}
		now := s.now()
		if last, was := s.Board.Leave(user, in.Session, now); last {
			s.seen(ctx, user, was, now)
		}
		return operations.Done()
	}
	const (
		what    = "Says that the signed-in player is here and what they are doing, for one session: a game's seat, a browser's tab. The report stands for `ttl` seconds (90 unless asked otherwise); a player with a report standing is online (`GET /presence`). A client reports again every `interval` seconds of the answer and at once when what the player does changes. The answer names the players who came online since the session's report before, of those the player follows who follow them.\n\nThe server keeps a report in memory only: after a restart of the site a player is offline until their next report."
		invalid = "`PRESENCE_INVALID` a value is not one its field takes (the message names it), `REQUEST_INVALID` the body is not a JSON object or has a field there is none of"
		limited = "`RATE_LIMITED` more than 60 reports in a minute from one player"
		gone    = "Ends a session at once, without waiting for its last report to run out: the game as it quits or signs a seat out, the website as its tab closes. A session that is not there is no error."
	)
	if game {
		return func(api huma.API) {
			operations.Register(api, huma.Operation{
				OperationID:  "reportGamePresence",
				Method:       http.MethodPut,
				Path:         "/game/presence",
				Tags:         []string{"Game"},
				MaxBodyBytes: MaxBody,
				Summary:      "Report the player's presence at the game",
				Description:  what + "\n\nThe game reports for each signed-in seat with that seat's token, and takes the website's activities for none of its own. Like every game request that is not a GET, it must be sent without an `Origin` header.",
				Security:     operations.GameToken,
				Responses: map[string]*huma.Response{
					"200": {Description: "The report stands."},
					"400": operations.Problem(invalid),
					"401": operations.Unauthorized,
					"429": operations.Problem(limited),
				},
			}, report)
			operations.Register(api, huma.Operation{
				OperationID: "leaveGamePresence",
				Method:      http.MethodDelete,
				Path:        "/game/presence",
				Tags:        []string{"Game"},
				Summary:     "End a session of the game's presence",
				Description: gone,
				Security:    operations.GameToken,
				Responses: map[string]*huma.Response{
					"200": {Description: "The session is over."},
					"401": operations.Unauthorized,
				},
			}, leave)
		}
	}
	return func(api huma.API) {
		operations.Register(api, operations.WithSession(huma.Operation{
			OperationID:  "reportMyPresence",
			Method:       http.MethodPut,
			Path:         "/me/presence",
			Tags:         []string{"Presence"},
			MaxBodyBytes: MaxBody,
			Summary:      "Report your presence at the website",
			Description:  "Requires sign-in. " + what + "\n\nThe website reports while its page is shown, and takes the game's activities for none of its own.",
			Responses: map[string]*huma.Response{
				"200": {Description: "The report stands."},
				"400": operations.Problem(invalid),
				"429": operations.Problem(limited),
			},
		}, true), report)
		operations.Register(api, operations.WithSession(huma.Operation{
			OperationID: "leaveMyPresence",
			Method:      http.MethodDelete,
			Path:        "/me/presence",
			Tags:        []string{"Presence"},
			Summary:     "End a session of your presence at the website",
			Description: "Requires sign-in. " + gone,
			Responses:   map[string]*huma.Response{"200": {Description: "The session is over."}},
		}, true), leave)
	}
}

// ReadOperations declares what anyone may ask (Readers).
func (s *Service) ReadOperations(viewer func(*http.Request) string) func(huma.API) {
	read := func(ctx context.Context, in *presenceInput) (*operations.Answer[getPresenceResponse], error) {
		if len(in.IDs) > MaxAsked {
			return nil, web.NewProblem(400, "QUERY_INVALID", "ids names at most 100 players")
		}
		for _, id := range in.IDs {
			if !account.ValidSubject(id) {
				return nil, web.NewProblem(400, "QUERY_INVALID", "ids must be account IDs separated by commas")
			}
		}
		seen, err := s.visible(ctx, viewer(operations.Request(ctx)), in.IDs)
		if err != nil {
			return nil, err
		}
		online := s.Board.Of(in.IDs, s.now())
		out := getPresenceResponse{Players: make([]Presence, 0, len(in.IDs))}
		for _, id := range in.IDs {
			p := Presence{UserID: id}
			at, shown := seen[id]
			status, here := online[id]
			switch {
			case !shown:
			case here:
				since := status.Since.UTC()
				p.Online, p.Client, p.Activity, p.Since = true, status.Client, status.Activity, &since
				p.Source, p.ChartID, p.DanID, p.Course, p.Mode = status.Source, status.ChartID, status.DanID, status.Course, status.Mode
			case !at.IsZero():
				at = at.UTC()
				p.LastSeenAt = &at
			}
			out.Players = append(out.Players, p)
		}
		return operations.With(out), nil
	}
	summary := func(context.Context, *struct{}) (*operations.Answer[Summary], error) {
		c := s.Board.Count(s.now())
		return operations.With(Summary{c.Online, c.Game, c.Online - c.Game}), nil
	}
	return func(api huma.API) {
		operations.Register(api, huma.Operation{
			OperationID: "getPresence",
			Method:      http.MethodGet,
			Path:        "/presence",
			Tags:        []string{"Presence"},
			Summary:     "Get players' presence",
			Description: "Whether each of the players asked about is at the game or the website now, and what they are doing there. A player chooses who may see this (`presenceVisibility` of their game settings): everyone, the players they follow who follow them, or nobody; and never someone they have blocked. To anyone else they are `online: false` with no `lastSeenAt`, as a player who was never there. A player sees their own presence whatever they chose. An ID that is nobody's is answered the same way.\n\nA player is online while a report of theirs stands (`PUT /game/presence`, `PUT /me/presence`): for up to 90 seconds after their client went away without saying so. The answer is `Cache-Control: no-store`.",
			Security:    operations.MaybeSession,
			Responses: map[string]*huma.Response{
				"200": {Description: "The players' presence, as the viewer may see it."},
				"400": operations.Problem("`QUERY_INVALID` ids is missing, names more than 100 players or has something that is no account ID"),
			},
		}, read)
		operations.Register(api, huma.Operation{
			OperationID: "getPresenceSummary",
			Method:      http.MethodGet,
			Path:        "/presence/summary",
			Tags:        []string{"Presence"},
			Summary:     "Count the players online",
			Description: "How many players are at the game or the website now. The answer is `Cache-Control: no-store`.",
			Security:    operations.Public,
			Responses:   map[string]*huma.Response{"200": {Description: "The counts."}},
		}, summary)
	}
}

func init() {
	operations.Named(Report{}, "PresenceReport")
	operations.Named(ReportedAnswer{}, "PresenceReported")
	operations.Named(Arrival{}, "PresenceArrival")
	operations.Named(Presence{}, "Presence")
	operations.Named(Summary{}, "PresenceSummary")
	operations.Describe(Report{}, "What a session says of its player: that they are here, and what they are doing.")
	operations.Describe(Arrival{}, "A player who came online, told to a player they follow who follows them.")
	operations.Describe(Presence{}, "Whether a player is online and what they are doing, as the viewer may see it.")
	operations.Describe(Summary{}, "How many players are online.")
}

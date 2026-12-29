package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"ourtaiko.dev/net/internal/dans"
	"ourtaiko.dev/net/internal/web/operations"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/rewards/rules"
	"ourtaiko.dev/net/internal/signin"
	"ourtaiko.dev/net/internal/web"
)

// The game API, as OurTaikoPlay speaks it: chart blocks as slots of course × side
// (chartSlotVersion 1), resource manifests (resourceDownloadVersion 1) and scores with an
// input recording (scoreReplayVersion 1) and the two-player play they are of (scoreMatchVersion
// 1; on two machines, remoteScoreMatchVersion 1). The game sends its account-center session as a
// bearer token to the game routes, where a browser cookie authorizes nothing; on every other
// route only the website's session counts, so a token kept in a game cannot do what the
// website can.
func isGameRequest(r *http.Request) bool {
	return strings.HasPrefix(r.URL.Path, "/api/game/")
}

func (s *Server) gameLogin(ctx context.Context, in *loginGameInput) (*operations.Answer[loginGameResponse], error) {
	c := in.Body
	var result struct {
		User    User   `json:"user"`
		Token   string `json:"accessToken"`
		Expires int    `json:"expiresIn"`
	}
	if s.Config.SSO == nil {
		if s.Config.DevUserID == "" {
			return nil, web.NewProblem(503, "LOGIN_UNAVAILABLE", "此服务器未接入账号中心")
		}
		result.User, result.Token, result.Expires = devUser(s.Config.DevUserID), s.devGameToken(), 86400
	} else {
		e := s.Config.SSO.Call(ctx, "game/login", c, &result)
		var remote *account.Error
		if errors.As(e, &remote) {
			switch remote.Status {
			case 401:
				return nil, web.NewProblem(401, "LOGIN_INVALID", "用户名或密码不正确")
			case 429:
				operations.Header(ctx).Set("Retry-After", "600")
				return nil, web.NewProblem(429, "RATE_LIMITED", "尝试次数过多，请稍后重试")
			case 400:
				return nil, web.NewProblem(400, "REQUEST_INVALID", "登录信息格式不正确")
			}
		}
		if e != nil {
			return nil, e
		}
		if !account.ValidSubject(result.User.ID) || len(result.Token) != 64 {
			return nil, errors.New("invalid SSO login response")
		}
		result.User.AvatarURL = s.Config.SSO.AvatarURL(result.User)
	}
	if e := signin.RecordActivity(ctx, s.DB, result.User.ID, true, rules.GameLogin); e != nil {
		return nil, e
	}
	return operations.With(loginGameResponse{account.Show(result.User), result.Token, result.Expires}), nil
}

type loginGameInput struct {
	Body struct {
		Username string `json:"username" doc:"The account's user name at the account center."`
		Password string `json:"password"`
	}
}

type loginGameResponse struct {
	User    account.Shown `json:"user"`
	Token   string        "json:\"accessToken\" minLength:\"64\" maxLength:\"64\" doc:\"The game token, 64 characters. Sent as `Authorization: Bearer <accessToken>` to `/game/` routes.\""
	Expires int           `json:"expiresIn" doc:"Seconds until the token ends, as the account center says."`
}

// gameCatalog is the complete song list for a game client: the categories, every published
// chart with files that is in at least one, and the playlists everyone gets, read in one
// snapshot so the counts match the charts. It is the same for everyone and ignores any
// session; an account's scores are GET /game/scores and its own playlists GET /game/playlists.
func (s *Server) gameCatalog(ctx context.Context, _ *struct{}) (*operations.Answer[GameCatalog], error) {
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, chartSelect+` WHERE `+gameChart+` ORDER BY c.published_at DESC,c.id DESC`)
	if err != nil {
		return nil, err
	}
	charts, err := s.readCharts(rows)
	if err != nil {
		return nil, err
	}
	playlists, err := s.gamePlaylists(ctx, tx, nil)
	if err != nil {
		return nil, err
	}
	tags, err := gameTags(ctx, tx)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, c := range charts {
		for _, id := range c.CategoryIDs {
			counts[id]++
		}
	}
	categories := make([]Category, 0, len(s.source().Categories))
	for _, entry := range s.source().Categories {
		category := entry.Category
		category.ChartCount = counts[category.ID]
		categories = append(categories, category)
	}
	s.chartNames(ctx, charts)
	if err = s.gamePlaylistDetails(ctx, playlists); err != nil {
		return nil, err
	}
	body := GameCatalog{
		Categories: categories, Charts: charts, ChartCount: len(charts), Playlists: playlists, PlaylistVersion: 1,
		ChartSlotVersion: 1, ResourceDownloadVersion: 1, ScoreReplayVersion: 1, ScoreMatchVersion: 1, RemoteScoreMatchVersion: 1, DanVersion: 1, DanResultsVersion: 1,
		GenreFrame: s.source().GenreFrame, Tags: tags,
	}
	// Where charts carry their preview clip (audioPreview).
	if !s.source().Official {
		body.AudioPreviewVersion = 1
	}
	if s.Config.SSO != nil {
		accounts := s.Config.SSO.GameAccounts()
		body.SSO = &GameAccounts{accounts["issuer"], accounts["service"]}
	}
	return operations.With(body), nil
}

// GameCatalog is a source's song list for the game.
type GameCatalog struct {
	Categories              []Category     "json:\"categories\" doc:\"The source's categories, in its own order; `chartCount` counts the charts of this catalog.\""
	Charts                  []Chart        `json:"charts" doc:"Every published chart with files that is in at least one category, newest first."`
	ChartCount              int            `json:"chartCount" doc:"The number of charts."`
	Playlists               []GamePlaylist `json:"playlists" doc:"The folders everyone gets (the public system playlists that are not empty)."`
	PlaylistVersion         int            `json:"playlistVersion" const:"1" doc:"Version of the playlist (folder) format."`
	ChartSlotVersion        int            `json:"chartSlotVersion" const:"1" doc:"Version of the chart block format (blocks as slots of course × side)."`
	ResourceDownloadVersion int            `json:"resourceDownloadVersion" const:"1" doc:"Version of the resource manifest format."`
	ScoreReplayVersion      int            "json:\"scoreReplayVersion\" const:\"1\" doc:\"Says scores take an input recording (`replay_data`).\""
	ScoreMatchVersion       int            "json:\"scoreMatchVersion\" const:\"1\" doc:\"Says scores take the two-player play they are of (`match`); a server without it refuses the field.\""
	RemoteScoreMatchVersion int            "json:\"remoteScoreMatchVersion\" const:\"1\" doc:\"Says a `match` may be of two machines (its `remote`); a server without it drops such a match and keeps the score alone.\""
	DanVersion              int            `json:"danVersion" const:"1" doc:"Version of the dan course format."`
	DanResultsVersion       int            "json:\"danResultsVersion\" const:\"1\" doc:\"Says the server takes `POST /sources/{source}/game/dan-results`.\""
	AudioPreviewVersion     int            "json:\"audioPreviewVersion,omitempty\" const:\"1\" doc:\"Present where charts carry their preview clip (`audioPreview`); the `fanmade` source only.\""
	GenreFrame              int            `json:"genreFrame" doc:"The game's genre bar frame (0–12) for this source's own song-select folder."`
	// The official tags, in the catalog's order: what the IDs in a chart's tags name.
	Tags []GameTag     "json:\"tags\" doc:\"The official tags, in the catalog's order; what the IDs in a chart's `tags` name.\""
	SSO  *GameAccounts "json:\"sso,omitempty\" doc:\"Where a game trades an OurTaiko account for a game token of this site without sending a password here (the account center's `POST /api/v1/game/tokens`). Absent on a server without an account center.\""
}

// GameAccounts is where a game trades an OurTaiko account for a game token of this site.
type GameAccounts struct {
	Issuer  string `json:"issuer" doc:"The account center's address, without a trailing slash."`
	Service string `json:"service" doc:"This site's service ID at the account center."`
}

// gameScoreList returns the signed-in account's scores on published charts,
// those of replaced files included; the client prefers current ones.
func (s *Server) gameScoreList(ctx context.Context, _ *struct{}) (*operations.Answer[listGameScoresResponse], error) {
	u, err := s.user(ctx, false)
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.Query(ctx, scoreSelect+` JOIN charts c ON c.id=d.chart_id WHERE sc.user_id=$1 AND `+publishedChart+` ORDER BY sc.submitted_at,sc.id`, u.User.ID)
	if err != nil {
		return nil, err
	}
	scores, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Score, error) { return readScore(row) })
	if err != nil {
		return nil, err
	}
	if scores == nil {
		scores = []Score{}
	}
	return operations.With(listGameScoresResponse{scores}), nil
}

type listGameScoresResponse struct {
	Scores []Score `json:"scores"`
}

// devGameToken stands for the account center's game session of DEV_USER_ID on a local server
// without an account center.
func (s *Server) devGameToken() string {
	h := sha256.Sum256([]byte("ourtaiko-dev-game:" + s.Config.DevUserID))
	return hex.EncodeToString(h[:])
}

// gameOperations declares the routes the game reads with.
func (s *Server) gameOperations(api huma.API) {
	operations.Register(api, huma.Operation{
		OperationID: "loginGame",
		Method:      http.MethodPost,
		Path:        "/game/login",
		Tags:        []string{"Game"},
		Summary:     "Sign a game in with a password",
		Description: "Trades an OurTaiko account's user name and password for a game token of this site. The\ntoken is then sent as `Authorization: Bearer <accessToken>` to every `/game/` route, of\neither source and of the site (`/game/sources`, `/game/rewards`, `/game/battle/…`): one\ntoken is good for all of them. It is the account center's game session; this API has no\nroute to refresh or revoke it. `expiresIn` says how long it lives; after that, or once the\naccount center withdraws it, `/game/` routes answer 401 `UNAUTHORIZED` and the game signs\nin again. A withdrawn token may still be accepted for up to 30 seconds.\n\nA game that would rather not send a password here trades the account for a token at the\naccount center itself: see `sso` in the catalog (`GET /sources/{source}/game/catalog`).\n\nLike every game request that is not a GET, it must be sent without an `Origin` header.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "Signed in."},
			"401": operations.Problem("`LOGIN_INVALID` wrong user name or password"),
			"429": operations.RetryAfter(operations.Problem("`RATE_LIMITED` too many attempts at the account center"), 600),
			"503": operations.Problem("`LOGIN_UNAVAILABLE` this server has no account center"),
		},
	}, s.gameLogin)
	operations.Register(api, huma.Operation{
		OperationID:  "submitGameDanResult",
		Method:       http.MethodPost,
		Path:         "/game/dan-results",
		Tags:         []string{"Game"},
		MaxBodyBytes: dans.MaxAttemptBytes,
		Summary:      "Submit a dan attempt with its scores",
		Description:  "Records one attempt at a 段位 course by the signed-in player, together with the scores of\nthe songs played: the scores and the attempt are kept in one step, both or neither. The\nbadge a formal course earns is recorded with it (`profile`); titles and items are given\nby rule and are told through `X-Pending-Rewards` and `GET /game/rewards`. The result is\ntrusted as single scores are.\n\n**Body.** JSON, at most 3 × (8 MiB + 8192) + 8192 bytes, no unknown fields. `scores` is\nrequired (an empty array for an attempt that played nothing) and holds one entry per song\nplayed, in the course's song order, at most 3; an entry is `null` for a song without a\nscore. `songsPlayed` (the deprecated `dan-attempts` form) must not be sent.\n\n**Scores.** Each is a score as `POST /sources/{source}/game/scores` takes it, with the\nhashes of the chart block and audio it was played on. A score that is not valid refuses\nthe whole attempt (422 `SCORE_INVALID`). A score whose block is gone, whose chart is not\npublished, that the site cannot score, or whose `chartHash`/`audioHash` is no longer the\nchart's, is left out: the attempt is kept and that entry of `scores` and `scoreIds` in\nthe answer is `null`. A recording that is not valid is dropped, as for single scores.\n\n**Retries.** `Idempotency-Key` is required. The same request under the same key answers\nthe attempt first kept (200, nothing recorded twice); a different request under a used\nkey is 409 `IDEMPOTENCY_CONFLICT`. A request that failed is sent again with the same key.\n\nMust be sent without an `Origin` header.",
		Security:     operations.GameToken,
		Responses: map[string]*huma.Response{
			"200": {Description: "The attempt as kept, new or from an earlier request with this key."},
			"400": operations.Problem("`IDEMPOTENCY_KEY_INVALID` header missing or not 8–128 printable ASCII characters"),
			"401": {Ref: "#/components/responses/Unauthorized"},
			"404": operations.Problem("`DAN_NOT_FOUND` no published course with this ID"),
			"409": operations.Problem("`IDEMPOTENCY_CONFLICT` the key was used for a different attempt"),
			"422": operations.Problem("`DAN_ATTEMPT_INVALID` scores missing, songsPlayed sent, courseId not an ID, verdict not 0–6 or more than 3 scores; `SCORE_INVALID` one of the scores is not valid"),
		},
	}, s.submitDanResult)
	operations.Register(api, huma.Operation{
		OperationID:   "submitGameScore",
		Method:        http.MethodPost,
		Path:          "/game/scores",
		Tags:          []string{"Game"},
		DefaultStatus: http.StatusCreated,
		MaxBodyBytes:  maxScoreRequestBytes,
		Summary:       "Submit a score",
		Description:   "Records one play of one block (`difficultyId`, from the chart's blocks in the catalog) for\nthe signed-in player. The site works the score and its rank out from the counts; a `score`\nsent by the game is ignored. The answer is the score as kept. It does not say what the\nplay earned: the answer's `X-Pending-Rewards` header counts the rewards to fetch at\n`GET /game/rewards`.\n\n**Body.** `Content-Type: application/json`; one JSON object and nothing after it, at most\n8 MiB + 8192 bytes, with no field this schema does not name. `good`, `ok`, `bad`,\n`drumroll` and `max_combo` must all be present, zero included.\n\n**Recording.** `replay_data` is optional. One that is not valid (see `ScoreReplay`), or is\nover 4 MiB, is dropped and the score is still kept (`hasReplay` false): a recording never\nrefuses a score.\n\n**Two players.** `match` is optional: the two scores of one play by two players,\neach sent under its own account, carry the same `id` and a `seat` each, and `remote` when\nthe two played on a machine each. The second to arrive is linked to the first. A match that\nis not valid, or that the score does not fit (another song, the same player, a seat that is\ntaken, only one of the two `remote`), is dropped and the score is still kept (`twoPlayer`\nfalse).\n\n**Retries.** With an `Idempotency-Key`, sending the same score again under the same key\nanswers 200 with the score first kept instead of making another; a different score under\na used key is 409 `IDEMPOTENCY_CONFLICT`; a key whose score was cleared because the song's\nfiles were replaced is 409 `SCORE_REMOVED` (do not send it again). The key is looked up\nbefore the block is, so a retry of a kept score succeeds even if the chart has gone since.\n`match` is no part of what is compared: a retry with one links a score kept without; a match\nonce kept is neither changed nor removed.\nWithout the header every request makes a new score.\n\nMust be sent without an `Origin` header.",
		Security:      operations.GameToken,
		Responses: map[string]*huma.Response{
			"200": {Description: "A retry; the score kept the first time under this `Idempotency-Key`.",
				Content: map[string]*huma.MediaType{"application/json": {Schema: operations.Ref("Score")}}},
			"201": {Description: "The score was recorded."},
			"400": operations.Problem("`REQUEST_INVALID` not one JSON object, an unknown field or a value of the wrong type, `IDEMPOTENCY_KEY_INVALID`"),
			"401": {Ref: "#/components/responses/Unauthorized"},
			"404": operations.Problem("`DIFFICULTY_NOT_FOUND` no such block, `CHART_NOT_FOUND` its chart is not published"),
			"409": operations.Problem("`SCORE_REMOVED` the song's files were replaced and this score cleared, `IDEMPOTENCY_CONFLICT` the key was used for a different score"),
			"413": operations.Problem("`REQUEST_TOO_LARGE` body over 8 MiB + 8192 bytes"),
			"422": operations.Problem("`SCORE_INVALID` a count missing, negative or over 2147483647, difficultyId not positive, ClearStatus not 0–3, adlib not two counts; `DIFFICULTY_NOT_SCORABLE` the site cannot score this block"),
		},
	}, s.submitScore)
	// What only the Fanmade site's older clients still send: its score route from before the
	// game routes, with a website session.
	if !s.source().Official {
		operations.Register(api, huma.Operation{
			OperationID:   "submitScoreBeforeGameRoutes",
			Method:        http.MethodPost,
			Path:          "/scores",
			Hidden:        true,
			DefaultStatus: http.StatusCreated,
			MaxBodyBytes:  maxScoreRequestBytes,
		}, s.submitScore)
	}
	operations.Register(api, huma.Operation{
		OperationID: "getGameCatalog",
		Method:      http.MethodGet,
		Path:        "/game/catalog",
		Tags:        []string{"Game"},
		Summary:     "Get a source's whole song list",
		Description: "Everything a game needs to show the source's songs, read in one snapshot: the categories,\nevery published chart that has its files and is in at least one category (newest first,\nnot paginated), the playlists everyone gets and the official tags. The answer is the same\nfor everyone and ignores any token; a player's own scores are\n`GET /sources/{source}/game/scores` and own playlists `GET /sources/{source}/game/playlists`.\n`GET /game/sources` gives this for every source in one answer.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "The catalog."},
		},
	}, s.gameCatalog)
	operations.Register(api, huma.Operation{
		OperationID: "searchGameCharts",
		Method:      http.MethodGet,
		Path:        "/game/search",
		Tags:        []string{"Game"},
		Summary:     "Search the songs of the catalog",
		Description: "The game's song search. It finds what the catalog lists (published charts with files, in\nat least one category) and returns every match, without pagination. `course` and `level`\nmust hold for the same block of a chart. With a game token, `order=unfc` or\n`order=unperfect` puts first the songs with a matching block the player has not yet full\ncombo'd (or played all 良); without a token, or with one that is not valid, the order is\nthe default (newest first).",
		Security:    operations.MaybeGameToken,
		Responses: map[string]*huma.Response{
			"200": {Description: "Every matching chart."},
			"400": operations.Problem("`QUERY_INVALID` q too long, or course, level or order not one of the values listed"),
		},
	}, s.gameSearch)
	operations.Register(api, huma.Operation{
		OperationID: "listGameScores",
		Method:      http.MethodGet,
		Path:        "/game/scores",
		Tags:        []string{"Game"},
		Summary:     "List the player's scores in a source",
		Description: "Every score of the signed-in player on published charts of the source, oldest first, not\npaginated. Scores made on files that were since replaced are included (`isLatest` false);\na client prefers the current ones.",
		Security:    operations.GameToken,
		Responses: map[string]*huma.Response{
			"200": {Description: "The player's scores."},
			"401": {Ref: "#/components/responses/Unauthorized"},
		},
	}, s.gameScoreList)
	operations.Register(api, huma.Operation{
		OperationID: "listGameDans",
		Method:      http.MethodGet,
		Path:        "/game/dans",
		Tags:        []string{"Game"},
		Summary:     "List the formal dan courses of a source",
		Description: "For games from before the dan packs, which take `GET /game/dans` instead: the courses in a\npublished formal pack whose songs are all of this source (at most 500, newest first). Songs\nare given whole, hidden ones included, since the game plays them. A song whose `available`\nis false can no longer be challenged. Other courses are reached by their code\n(`GET /sources/{source}/game/dans/{code}`).",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "The formal courses."},
		},
	}, s.gameDans)
	operations.Register(api, huma.Operation{
		OperationID: "getGameDanByCode",
		Method:      http.MethodGet,
		Path:        "/game/dans/{code}",
		Tags:        []string{"Game"},
		Summary:     "Get a dan course by its code",
		Description: "One published course whose songs are all of this source, by the six-character code a player\ntyped (`GET /game/dans/{code}` finds the others too). The code is read without regard to case or surrounding white space. A course with any song\nthat is no longer available is not found: the game only challenges courses it can play\nwhole.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "The course."},
			"404": operations.Problem("`DAN_NOT_FOUND` no such code, or the course cannot be played whole"),
		},
	}, s.gameDanByCode)
	operations.Register(api, huma.Operation{
		OperationID: "listGamePlaylists",
		Method:      http.MethodGet,
		Path:        "/game/playlists",
		Tags:        []string{"Game"},
		Summary:     "List the player's own folders",
		Description: "The song-select folders that exist only for the signed-in player: the playlists they own,\nthe public playlists they favorited, and the personal system playlists. Empty ones are\nleft out. A game adds them to the catalog's `playlists`, which carry the folders everyone\ngets.",
		Security:    operations.GameToken,
		Responses: map[string]*huma.Response{
			"200": {Description: "The player's folders."},
			"401": {Ref: "#/components/responses/Unauthorized"},
		},
	}, s.gamePlaylistList)
	operations.Register(api, huma.Operation{
		OperationID: "getGameChartVote",
		Method:      http.MethodGet,
		Path:        "/game/charts/{id}/vote",
		Tags:        []string{"Game"},
		Summary:     "Get the player's vote on a chart",
		Description: "The signed-in player's own vote on a published chart. The game asks after a play, to offer the vote only to a player who has not given one.",
		Security:    operations.GameToken,
		Responses: map[string]*huma.Response{
			"200": {Description: "The vote."},
			"401": {Ref: "#/components/responses/Unauthorized"},
			"404": operations.Problem("`CHART_NOT_FOUND`"),
		},
	}, s.gameChartVote)
	operations.Register(api, huma.Operation{
		OperationID: "listGameMyPlaylists",
		Method:      http.MethodGet,
		Path:        "/game/me/playlists",
		Tags:        []string{"Game"},
		Summary:     "List the player's playlists and favorites",
		Description: "The same as the website's `GET /sources/{source}/me/playlists`, with the game's token. Unlike `GET /sources/{source}/game/playlists`, which gives the folders of song select, empty playlists are here too. With `chart`, each owned playlist also says whether it contains that chart: the game asks after an upvote, to offer the playlists to add the chart to.",
		Security:    operations.GameToken,
		Responses: map[string]*huma.Response{
			"200": {Description: "The player's playlists and favorites."},
			"401": {Ref: "#/components/responses/Unauthorized"},
		},
	}, s.myPlaylists)
	operations.Register(api, huma.Operation{
		OperationID:   "addGamePlaylistItem",
		Method:        http.MethodPut,
		Path:          "/game/playlists/{id}/items/{chart}",
		Tags:          []string{"Game"},
		DefaultStatus: http.StatusCreated,
		Summary:       "Add a chart to a playlist from the game",
		Description:   "Appends a published chart to a playlist of the signed-in player's; the same as the website's, with the game's token. Adding one already in it changes nothing. Must be sent without an `Origin` header.",
		Security:      operations.GameToken,
		Responses: map[string]*huma.Response{
			"200": {Description: "The chart was already in the playlist.",
				Content: map[string]*huma.MediaType{"application/json": {Schema: operations.Ref("AddPlaylistItemResponse")}}},
			"201": {Description: "The chart was added."},
			"401": {Ref: "#/components/responses/Unauthorized"},
			"403": operations.Problem("`FORBIDDEN` not the owner"),
			"404": operations.Problem("`PLAYLIST_NOT_FOUND`, `CHART_NOT_FOUND`"),
			"409": operations.Problem("`PLAYLIST_FULL` the playlist already has 500 charts"),
		},
	}, s.addPlaylistItem)
}

func init() {
	operations.Describe(GameCatalog{}, "A source's song list for the game (`GET /sources/{source}/game/catalog`).")
	operations.Describe(GamePlaylist{}, "A folder of the game's song select, as IDs of charts in the catalog.")
	operations.Describe(GameTag{}, "A tag as the game's catalog names it.")
}

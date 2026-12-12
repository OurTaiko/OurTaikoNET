package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"ourtaiko.dev/net/internal/web/operations"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/rewards/rules"
	"ourtaiko.dev/net/internal/signin"
	"ourtaiko.dev/net/internal/web"
)

// The game API, as OurTaikoPlay speaks it: chart blocks as slots of course × side
// (chartSlotVersion 1), resource manifests (resourceDownloadVersion 1) and scores with an
// input recording (scoreReplayVersion 1). The game sends its account-center session as a
// bearer token to the game routes, where a browser cookie authorizes nothing; on every other
// route only the website's session counts, so a token kept in a game cannot do what the
// website can.
func isGameRequest(r *http.Request) bool {
	return strings.HasPrefix(r.URL.Path, "/api/game/")
}

func (s *Server) gameLogin(w http.ResponseWriter, r *http.Request) {
	var c struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decode(w, r, &c) {
		return
	}
	var result struct {
		User    User   `json:"user"`
		Token   string `json:"accessToken"`
		Expires int    `json:"expiresIn"`
	}
	if s.Config.SSO == nil {
		if s.Config.DevUserID == "" {
			problem(w, 503, "LOGIN_UNAVAILABLE", "此服务器未接入账号中心")
			return
		}
		result.User, result.Token, result.Expires = devUser(s.Config.DevUserID), s.devGameToken(), 86400
	} else {
		e := s.Config.SSO.Call(r.Context(), "game/login", c, &result)
		var remote *account.Error
		if errors.As(e, &remote) {
			switch remote.Status {
			case 401:
				problem(w, 401, "LOGIN_INVALID", "用户名或密码不正确")
				return
			case 429:
				w.Header().Set("Retry-After", "600")
				problem(w, 429, "RATE_LIMITED", "尝试次数过多，请稍后重试")
				return
			case 400:
				problem(w, 400, "REQUEST_INVALID", "登录信息格式不正确")
				return
			}
		}
		if e != nil {
			internal(w, e)
			return
		}
		if !account.ValidSubject(result.User.ID) || len(result.Token) != 64 {
			internal(w, errors.New("invalid SSO login response"))
			return
		}
		result.User.AvatarURL = s.Config.SSO.AvatarURL(result.User)
	}
	shown := struct {
		User    account.Shown `json:"user"`
		Token   string        `json:"accessToken"`
		Expires int           `json:"expiresIn"`
	}{account.Show(result.User), result.Token, result.Expires}
	if e := signin.RecordActivity(r.Context(), s.DB, result.User.ID, true, rules.GameLogin); e != nil {
		internal(w, e)
		return
	}
	web.Respond(w, 200, shown)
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
	rows, err := tx.Query(ctx, chartSelect+` WHERE `+gameChart+` ORDER BY c.created_at DESC,c.id DESC`)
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
		ChartSlotVersion: 1, ResourceDownloadVersion: 1, ScoreReplayVersion: 1, DanVersion: 1, DanResultsVersion: 1,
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
		Summary:     "List the official dan courses",
		Description: "The source's official 段位 courses, for the game's list (at most 500, newest first). Songs\nare given whole, hidden ones included, since the game plays them. A song whose `available`\nis false can no longer be challenged. Other courses are reached by their code\n(`GET /sources/{source}/game/dans/{code}`).",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "The official courses."},
		},
	}, s.gameDans)
	operations.Register(api, huma.Operation{
		OperationID: "getGameDanByCode",
		Method:      http.MethodGet,
		Path:        "/game/dans/{code}",
		Tags:        []string{"Game"},
		Summary:     "Get a dan course by its code",
		Description: "One published course, official or not, by the six-character code a player typed. The\ncode is read without regard to case or surrounding white space. A course with any song\nthat is no longer available is not found: the game only challenges courses it can play\nwhole.",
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
}

func init() {
	operations.Describe(GameCatalog{}, "A source's song list for the game (`GET /sources/{source}/game/catalog`).")
	operations.Describe(GamePlaylist{}, "A folder of the game's song select, as IDs of charts in the catalog.")
	operations.Describe(GameTag{}, "A tag as the game's catalog names it.")
}

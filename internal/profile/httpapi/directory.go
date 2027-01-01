package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/files"
	"ourtaiko.dev/net/internal/netdb"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// How many players a page of the directory has when the client does not say, and the most a
// client can ask for: as the chart list (listUsersInput says them to the document).
const (
	defaultDirectoryPageSize = 24
	maxDirectoryPageSize     = 100
)

// PlayerTotals is what a player did on the whole site: every source added together. Never add
// login names, email, roles or credentials here: this is public.
type PlayerTotals struct {
	FirstLoginAt *time.Time `json:"firstLoginAt" nullable:"true" doc:"When the player first signed in; null when unknown."`
	LastActiveAt *time.Time `json:"lastActiveAt" nullable:"true" doc:"When the player was last seen; null when unknown."`
	ChartCount   int64      `json:"chartCount" doc:"Published charts the player owns."`
	ScoreCount   int64      `json:"scoreCount" doc:"Plays on published charts."`
	CommentCount int64      `json:"commentCount" doc:"Visible comments written."`
	// Karma counts other users' upvotes on what of the player's is on show: songs, comments and
	// courses. A 何意味 takes nothing off, and the owners of a song do not count for one another.
	Karma int64 `json:"karma" doc:"Other users' upvotes on what of the player's is on show: songs, comments and dan courses. Downvotes take nothing off, and a song's owners do not count for one another."`
	// PlaylistCount counts public playlists only.
	PlaylistCount int64 `json:"playlistCount" doc:"Public playlists only."`
}

// DirectoryUser is one player of the directory. Nickname is null while the account center
// cannot say it.
type DirectoryUser struct {
	ID         string  `json:"id"`
	Nickname   *string `json:"nickname" nullable:"true" doc:"Null while the account center cannot say it."`
	AvatarPath string  `json:"avatarPath" doc:"The avatar's path under the distribution root (see GET /distribution/source); empty when there is none or it is unknown."`
	PlayerTotals
}

// UserDirectory is GET /api/users.
type UserDirectory struct {
	Items             []DirectoryUser `json:"items"`
	Total             int             `json:"total" doc:"How many players match."`
	Page              int             `json:"page"`
	PageSize          int             `json:"pageSize"`
	ProfilesAvailable bool            `json:"profilesAvailable" doc:"False when the account center is not configured or did not answer, so nicknames and avatars are missing."`
}

// overSources adds up what each source says, and what the site does.
func overSources(parts []string) string {
	return `(` + strings.Join(parts, `+`) + `)::bigint`
}

// karmaTotal is the karma of a row u of net.users, over all sources.
var karmaTotal = func() string {
	// What the 段位 courses, which are of no source, add: the comments under them and the votes
	// on them.
	karma := []string{
		`(SELECT count(*) FROM net.comment_votes v JOIN net.comments m ON m.id=v.comment_id JOIN net.dan_courses d ON d.id=m.dan_id
 WHERE m.author_id=u.id AND v.value=1 AND v.user_id<>u.id AND ` + netdb.LiveComment + ` AND ` + netdb.PublishedDan + `)`,
		`(SELECT count(*) FROM net.dan_votes v JOIN net.dan_courses d ON d.id=v.dan_id WHERE d.owner_id=u.id AND v.value=1 AND v.user_id<>u.id AND ` + netdb.PublishedDan + `)`,
	}
	for _, source := range netdb.Sources {
		schema := pgx.Identifier{source}.Sanitize()
		karma = append(karma,
			`(SELECT count(*) FROM `+schema+`.comment_votes v JOIN `+schema+`.comments m ON m.id=v.comment_id JOIN `+schema+`.charts c ON c.id=m.chart_id
 WHERE m.author_id=u.id AND v.value=1 AND v.user_id<>u.id AND `+netdb.LiveComment+` AND `+netdb.PublishedChart+`)`,
			`(SELECT count(*) FROM `+schema+`.chart_votes v JOIN `+schema+`.charts c ON c.id=v.chart_id WHERE c.owner_ids @> ARRAY[u.id] AND v.value=1 AND v.user_id<>ALL(c.owner_ids) AND `+netdb.PublishedChart+`)`)
	}
	return overSources(karma)
}()

// totalsColumns selects a player's PlayerTotals from a row u of net.users. Official charts
// belong to the built-in account, so adding the sources counts only what players made.
var totalsColumns = func() string {
	var charts, scores, playlists []string
	comments := []string{`(SELECT count(*) FROM net.comments m JOIN net.dan_courses d ON d.id=m.dan_id WHERE m.author_id=u.id AND ` + netdb.LiveComment + ` AND ` + netdb.PublishedDan + `)`}
	for _, source := range netdb.Sources {
		schema := pgx.Identifier{source}.Sanitize()
		charts = append(charts, `(SELECT count(*) FROM `+schema+`.charts c WHERE c.owner_ids @> ARRAY[u.id] AND `+netdb.PublishedChart+`)`)
		scores = append(scores, `(SELECT count(*) FROM `+schema+`.scores sc JOIN `+schema+`.chart_difficulties d ON d.id=sc.difficulty_id JOIN `+schema+`.charts c ON c.id=d.chart_id
 WHERE sc.user_id=u.id AND `+netdb.PublishedChart+`)`)
		comments = append(comments, `(SELECT count(*) FROM `+schema+`.comments m JOIN `+schema+`.charts c ON c.id=m.chart_id
 WHERE m.author_id=u.id AND `+netdb.LiveComment+` AND `+netdb.PublishedChart+`)`)
		playlists = append(playlists, `(SELECT count(*) FROM `+schema+`.playlists p WHERE p.owner_id=u.id AND p.is_public)`)
	}
	return `u.first_login_at,u.last_active_at,` + strings.Join([]string{overSources(charts), overSources(scores), overSources(comments), karmaTotal, overSources(playlists)}, `,`)
}()

// totalsInto is where a row of totalsColumns is scanned, after any columns before it.
func totalsInto(t *PlayerTotals) []any {
	return []any{&t.FirstLoginAt, &t.LastActiveAt, &t.ChartCount, &t.ScoreCount, &t.CommentCount, &t.Karma, &t.PlaylistCount}
}

// playerTotals reads one player's totals; all zero for a player the site has not seen.
func (s *Server) playerTotals(ctx context.Context, id string) (PlayerTotals, error) {
	var totals PlayerTotals
	err := s.DB.QueryRow(ctx, `SELECT `+totalsColumns+` FROM net.users u WHERE u.id=$1`, id).Scan(totalsInto(&totals)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return PlayerTotals{}, nil
	}
	return totals, err
}

type listUsersInput struct {
	Q string `query:"q" doc:"Search text, trimmed; at most 200 bytes. Empty lists everyone."`
	operations.Page
	PageSize int    `query:"pageSize" minimum:"1" maximum:"100" default:"24"`
	Sort     string "query:\"sort\" enum:\"active,newest,karma\" default:\"active\" doc:\"`active`: last seen first. `newest`: first sign-in latest first. `karma`: most karma first, then last seen.\""
}

// listUsers is GET /api/users: the site's players with what they did on all sources together,
// pageSize of them at a time.
func (s *Server) listUsers(ctx context.Context, in *listUsersInput) (*operations.Answer[UserDirectory], error) {
	q := strings.TrimSpace(in.Q)
	if len(q) > 200 {
		return nil, web.NewProblem(400, "QUERY_INVALID", "搜索内容过长")
	}
	page, pageSize := in.Page.Page, in.PageSize
	// sort_value is what the players are ranked by before their last visit, when it is not that.
	order, sortValue := "u.last_active_at DESC NULLS LAST,u.id", `0::bigint`
	switch in.Sort {
	case "newest":
		order = "u.first_login_at DESC NULLS LAST,u.id"
	case "karma":
		order, sortValue = "sort_value DESC,"+order, karmaTotal
	}
	matching := []string{}
	if q != "" {
		if s.Config.SSO == nil {
			return nil, web.NewProblem(503, "SSO_NOT_CONFIGURED", "此服务器未接入 Spark Account，无法搜索用户")
		}
		var err error
		if matching, err = s.Config.SSO.Search(ctx, q); err != nil {
			return nil, err
		}
	}
	// Count, pagination and totals all describe the same database snapshot.
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	result := UserDirectory{Items: []DirectoryUser{}, Page: page, PageSize: pageSize, ProfilesAvailable: s.Config.SSO != nil}
	const filter = ` WHERE u.id<>'` + account.SystemUserID + `' AND ($1='' OR u.id=ANY($2::text[]))`
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM net.users u`+filter, q, matching).Scan(&result.Total); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `WITH selected AS (
 SELECT u.id,u.first_login_at,u.last_active_at,`+sortValue+` AS sort_value FROM net.users u`+filter+`
 ORDER BY `+order+` LIMIT $3 OFFSET $4)
 SELECT u.id,`+totalsColumns+` FROM selected u ORDER BY `+order, q, matching, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var user DirectoryUser
		if err = rows.Scan(append([]any{&user.ID}, totalsInto(&user.PlayerTotals)...)...); err != nil {
			rows.Close()
			return nil, err
		}
		result.Items = append(result.Items, user)
		ids = append(ids, user.ID)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	// The transaction is over before the account center is asked. An outage still lists the
	// players and their totals, but never passes for an empty search (above).
	if s.Config.SSO != nil && len(ids) > 0 {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		names, err := s.Config.SSO.Profiles(ctx, ids)
		if err != nil {
			result.ProfilesAvailable = false
		}
		for i := range result.Items {
			if p, ok := names[result.Items[i].ID]; ok {
				result.Items[i].Nickname, result.Items[i].AvatarPath = &p.Nickname, files.Path(p.AvatarURL)
			}
		}
	}
	return operations.With(result), nil
}

func init() {
	operations.Named(Source{}, "PlayerSource")
	operations.Describe(PlayerTotals{}, "What a player did on the whole site, every source added together.")
	operations.Describe(DirectoryUser{}, "One player of the directory.")
	operations.Describe(ProfileUser{}, "The player and their totals.")
	operations.Describe(Follows{}, "What a player's page says of following.")
	operations.Describe(Nameplate{}, "What a player wears, as the game and the website draw it.")
	operations.Describe(DanBadge{}, "A player's best result of one 段位.")
	operations.Describe(Title{}, "One title. A private title is its maker's alone: they hold it, change it as they like, and nobody else can be given it. A public one stands in the catalog and only title managers decide who gets it.")
	operations.Describe(Layers{}, "The band, the effect over it and the icon on its end that a nameplate wears for a title. Each part is told three ways: `ids` is its number, `band`/`effect`/`icon` name it `<type>/<name>`, and `hashes` says where its picture is: `nameplate/items/<hash>.otanim` under the distribution root (see GET /distribution/source).")
	operations.Describe(LayerIDs{}, "A title's layers by part number (a title part's `id`).")
	operations.Describe(LayerHashes{}, "The SHA-256 of each layer's file.")
	operations.Describe(Source{}, "A song source whose plays are shown.")
}

// playerOperations declares the players' directory, profiles, nameplates and follows.
func (s *Server) playerOperations(api huma.API) {
	operations.Register(api, huma.Operation{
		OperationID: "listUsers",
		Method:      http.MethodGet,
		Path:        "/users",
		Tags:        []string{"Players"},
		Summary:     "List players",
		Description: "The site's players (the built-in system account excluded), each with what they did on all sources together. With `q`, only the players the account center finds for that text. Nicknames and avatars come from the account center; when it does not answer, the players are still listed with `nickname: null` and `profilesAvailable` is false.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "One page of players"},
			"400": operations.Problem("`QUERY_INVALID` (`q` too long, `page`, `pageSize` or `sort` invalid)"),
			"503": operations.Problem("`SSO_NOT_CONFIGURED` (a search on a server without an account center)"),
		},
	}, s.listUsers)
	operations.Register(api, huma.Operation{
		OperationID: "getUser",
		Method:      http.MethodGet,
		Path:        "/users/{id}",
		Tags:        []string{"Players"},
		Summary:     "Get a player's profile",
		Description: "Who the player is, their totals over all sources, their nameplate, their follow counts and the song sources. `follows.followed` tells a signed-in viewer whether they follow the player; it is false for a visitor. The answer outlives its parts: when the account center does not answer, `profilesAvailable` is false and the nickname and avatar are empty; when the totals cannot be added up, `totalsAvailable` is false and they are zero.",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "The player's profile"},
			"404": operations.Problem("`USER_NOT_FOUND` (malformed ID, the system account, or no such active account)"),
		},
	}, s.userProfile)
	follow := func(id, method, summary, description, notFound string, handler func(context.Context, *PlayerRef) (*operations.Answer[Follows], error)) {
		operations.Register(api, operations.WithSession(huma.Operation{
			OperationID: id,
			Method:      method,
			Path:        "/users/{id}/follow",
			Tags:        []string{"Players"},
			Summary:     summary,
			Description: description,
			Responses: map[string]*huma.Response{
				"200": {Description: "The player's follow counts as the caller now sees them"},
				"404": operations.Problem(notFound),
				"422": operations.Problem("`FOLLOW_SELF`"),
			},
		}, true), handler)
	}
	follow("followUser", http.MethodPut, "Follow a player", "The signed-in player follows the player. May be repeated. Nobody follows themselves or the system account, and a player the account center does not know cannot be followed.", "`USER_NOT_FOUND`", s.followUser)
	follow("unfollowUser", http.MethodDelete, "Stop following a player", "The signed-in player stops following the player. May be repeated.", "`USER_NOT_FOUND` (malformed ID or the system account)", s.unfollowUser)
	operations.Register(api, huma.Operation{
		OperationID: "getUserNameplate",
		Method:      http.MethodGet,
		Path:        "/users/{id}/nameplate",
		Tags:        []string{"Nameplates"},
		Summary:     "Get a player's nameplate",
		Description: "What the player wears: the chosen title while they still hold it, and their highest 段位 unless they hide it. The game reads it for each signed-in seat. Nickname and avatar are empty while the account center does not answer. An ID no player has answers a plain plate. Readable from any website (`Access-Control-Allow-Origin: *`).",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "The nameplate"},
			"404": operations.Problem("`USER_NOT_FOUND` (malformed ID)"),
		},
	}, s.userNameplate)
	operations.Register(api, huma.Operation{
		OperationID: "listNameplates",
		Method:      http.MethodGet,
		Path:        "/nameplates",
		Tags:        []string{"Nameplates"},
		Summary:     "Get several players' nameplates",
		Description: "The titles and 段位 of up to 100 players at once, keyed by player ID. The account center is not asked: `nickname` and `avatarPath` are always empty here. Readable from any website (`Access-Control-Allow-Origin: *`).",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "The nameplates by player ID"},
			"400": operations.Problem("`QUERY_INVALID` (a malformed ID, or more than 100 IDs)"),
		},
	}, s.nameplates)
}

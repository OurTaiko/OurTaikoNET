package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	"ourtaiko.dev/net/internal/files"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// Playlists are the same on both song sources: a player's own, private or public,
// ordered, with one category and an optional cover; favorites of other players'
// public playlists; and system playlists the server computes.
const (
	maxPlaylists         = 100
	maxPlaylistItems     = 500
	maxPlaylistFavorites = 200
	maxPlaylistName      = 50
	maxPlaylistText      = 500
	playlistPageSize     = 12
)

// PlaylistOwner is the public profile of a playlist's owner.
type PlaylistOwner struct {
	ID         string `json:"id"`
	Nickname   string `json:"nickname" doc:"The owner's nickname; a placeholder when the profile could not be read."`
	AvatarPath string `json:"avatarPath" doc:"Path under the distribution root (see GET /distribution/source); empty for none."`
}

// Playlist is an ordered list of songs. A stored playlist's ID is 32 hex digits;
// a system playlist's is a word, and it has no owner and cannot be edited or kept
// as a favorite.
type Playlist struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Public      bool   `json:"public" doc:"Anyone may see it; a system playlist is public unless it depends on the viewer."`
	System      bool   `json:"system" doc:"Computed by the server."`
	// The category's genre selects the folder artwork in the game.
	CategoryID string "json:\"categoryId\" doc:\"One of the source's categories (see `GET /sources/{source}/categories`).\""
	Genre      string `json:"genre" doc:"The category's genre, which selects the folder artwork in the game."`
	// ScenePreset is the play backdrop the game uses for songs opened from the playlist (a
	// stage preset's name); empty for none.
	ScenePreset string         `json:"scenePreset" doc:"The play backdrop the game uses for songs opened from the playlist (a stage preset's name); empty for none."`
	OwnerID     string         `json:"ownerId,omitempty" doc:"Left out for a system playlist."`
	Owner       *PlaylistOwner `json:"owner" null:"true" doc:"Null for a system playlist."`
	CoverHash   string         `json:"coverHash,omitempty" doc:"SHA-256 of the cover file; left out when there is no cover."`
	// SongListCoverPath is the cover's file (package files), as a chart's SongCoverPath.
	SongListCoverPath string `json:"songListCoverPath,omitempty" doc:"The cover, a path under the distribution root (see GET /distribution/source); left out when there is none."`
	coverKey          string
	ChartCount        int `json:"chartCount" doc:"The playlist's charts that are still published."`
	FavoriteCount     int `json:"favoriteCount"`
	// Favorited is only filled for a signed-in viewer.
	Favorited bool       `json:"favorited" doc:"The signed-in caller keeps it as a favorite; false for a guest."`
	CreatedAt *time.Time `json:"createdAt" nullable:"true" doc:"Null for a system playlist."`
	UpdatedAt *time.Time `json:"updatedAt" nullable:"true" doc:"Null for a system playlist."`
	// Only in the viewer's own list when it asks about one song.
	ContainsChart *bool "json:\"containsChart,omitempty\" doc:\"Only on the caller's own playlists in `GET /sources/{source}/me/playlists?chart=` and the game's `GET /sources/{source}/game/me/playlists?chart=`.\""
	// Only in the detail response, in playlist order.
	Charts []Chart "json:\"charts,omitempty\" doc:\"Only in `GET /sources/{source}/playlists/{id}`, in playlist order; left out when the playlist has no published chart.\""
}

type PlaylistPage struct {
	Items    []Playlist `json:"items"`
	Total    int        `json:"total"`
	Page     int        `json:"page"`
	PageSize int        `json:"pageSize" const:"12"`
}

type MyPlaylists struct {
	Owned        []Playlist `json:"owned"`
	Favorites    []Playlist `json:"favorites"`
	MaxPlaylists int        `json:"maxPlaylists" const:"100" doc:"How many playlists a player may have."`
	MaxItems     int        `json:"maxItems" const:"500" doc:"How many charts a playlist may hold."`
}

type playlistQuerier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// playlistID parses a stored playlist's ID.
func playlistID(raw string) (string, bool) {
	return raw, validID(raw)
}

// playlistChartCount counts the songs of playlist p that are still published.
const playlistChartCount = `(SELECT count(*) FROM playlist_items i JOIN charts c ON c.id=i.chart_id WHERE i.playlist_id=p.id AND ` + publishedChart + `)`

// $1 is the viewer, empty for a guest.
const playlistSelect = `SELECT p.id,p.owner_id,p.name,p.description,p.is_public,p.category_flag,p.scene_preset,
 COALESCE((SELECT sha256 FROM chart_resources WHERE id=p.cover_file),''),COALESCE((SELECT storage_key FROM chart_resources WHERE id=p.cover_file),''),p.created_at,p.updated_at,` + playlistChartCount + `,
 (SELECT count(*) FROM playlist_favorites f WHERE f.playlist_id=p.id),
 EXISTS(SELECT 1 FROM playlist_favorites f WHERE f.playlist_id=p.id AND f.user_id=$1)
 FROM playlists p `

func (src *Source) readPlaylist(row pgx.Row) (Playlist, error) {
	var p Playlist
	var flag CategoryFlags
	var created, updated time.Time
	e := row.Scan(&p.ID, &p.OwnerID, &p.Name, &p.Description, &p.Public, &flag, &p.ScenePreset, &p.CoverHash, &p.coverKey, &created, &updated, &p.ChartCount, &p.FavoriteCount, &p.Favorited)
	category := src.categoryByFlag(flag)
	p.CategoryID, p.Genre, p.CreatedAt, p.UpdatedAt = category.ID, category.Genre, &created, &updated
	return p, e
}

func (src *Source) readPlaylists(ctx context.Context, db playlistQuerier, sql string, args ...any) ([]Playlist, error) {
	rows, e := db.Query(ctx, sql, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	items := []Playlist{}
	for rows.Next() {
		p, e := src.readPlaylist(rows)
		if e != nil {
			return nil, e
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

// profiles looks up public profiles; the account center being down leaves
// them unknown rather than failing the request.
func (s *Server) profiles(ctx context.Context, ids []string) map[string]account.PublicProfile {
	found := map[string]account.PublicProfile{}
	if s.Config.SSO == nil {
		for _, id := range ids {
			if id == s.Config.DevUserID {
				found[id] = account.PublicProfile{Nickname: devUser(id).Nickname}
			}
		}
		return found
	}
	if len(ids) > 0 {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if result, e := s.Config.SSO.Profiles(ctx, ids); e == nil {
			found = result
		}
	}
	return found
}

// playlistOwners fills the owners' public profiles; call it after the database
// work is done, because it contacts SSO.
func (s *Server) playlistOwners(ctx context.Context, lists ...[]Playlist) {
	// Every playlist answer passes here, so the cover addresses are filled here too.
	for _, items := range lists {
		s.withCoverPaths(items)
	}
	ids, seen := []string{}, map[string]bool{}
	for _, items := range lists {
		for _, p := range items {
			if p.OwnerID != "" && !seen[p.OwnerID] {
				seen[p.OwnerID] = true
				ids = append(ids, p.OwnerID)
			}
		}
	}
	if len(ids) == 0 {
		return
	}
	profiles := s.profiles(ctx, ids)
	for _, items := range lists {
		for i := range items {
			if id := items[i].OwnerID; id != "" {
				p, ok := profiles[id]
				if !ok {
					p.Nickname = "未知用户"
				}
				items[i].Owner = &PlaylistOwner{ID: id, Nickname: p.Nickname, AvatarPath: files.Path(p.AvatarURL)}
			}
		}
	}
}

// namedPlaylists answers GET /api/playlists?ids=a,b: the public ones of the playlists
// named (at most a page of them), in the order they were named and without their songs. A
// playlist that is private or gone is left out; the asker sees which by what is missing.
func (s *Server) namedPlaylists(ctx context.Context, raw string) (*operations.Answer[PlaylistPage], error) {
	ids := strings.Split(raw, ",")
	if len(ids) > playlistPageSize || slices.ContainsFunc(ids, func(id string) bool { return !validID(id) }) {
		return nil, web.NewProblem(http.StatusBadRequest, "QUERY_INVALID", "歌单 ID 无效")
	}
	items, e := s.source().readPlaylists(ctx, s.DB, playlistSelect+` WHERE p.is_public AND p.id=ANY($2::text[]) ORDER BY array_position($2::text[],p.id)`, s.viewer(operations.Request(ctx)), ids)
	if e != nil {
		return nil, e
	}
	s.playlistOwners(ctx, items)
	return operations.With(PlaylistPage{Items: items, Total: len(items), Page: 1, PageSize: playlistPageSize}), nil
}

// listPlaylistsInput is GET /playlists's.
type listPlaylistsInput struct {
	IDs   string `query:"ids" doc:"Comma-separated playlist IDs (32 lowercase hex digits each), at most 12."`
	Q     string `query:"q" maxLength:"100" doc:"Text to find in the name or description, case-insensitive; at most 100 characters."`
	Owner string `query:"owner" doc:"Player ID; only this player's public playlists."`
	Sort  string `query:"sort" enum:"updated,newest,favorites" default:"updated"`
	operations.Page
}

// listMyPlaylistsInput is GET /me/playlists's.
type listMyPlaylistsInput struct {
	Chart string "query:\"chart\" doc:\"Chart ID to look for in each owned playlist (`containsChart`).\""
}

// PlaylistRef is a route's playlist: path parameter id.
type PlaylistRef struct {
	ID string `path:"id" doc:"Playlist ID (32 lowercase hex digits), or a system playlist's word."`
}

func (s *Server) listPlaylists(ctx context.Context, in *listPlaylistsInput) (*operations.Answer[PlaylistPage], error) {
	if in.IDs != "" {
		return s.namedPlaylists(ctx, in.IDs)
	}
	q, owner, page := strings.TrimSpace(in.Q), in.Owner, in.Page.Page
	if utf8.RuneCountInString(q) > 100 || (owner != "" && !account.ValidSubject(owner)) {
		return nil, web.NewProblem(http.StatusBadRequest, "QUERY_INVALID", "搜索条件无效")
	}
	order := `p.updated_at DESC,p.id`
	switch in.Sort {
	case "newest":
		order = `p.created_at DESC,p.id`
	case "favorites":
		order = `(SELECT count(*) FROM playlist_favorites f WHERE f.playlist_id=p.id) DESC,p.updated_at DESC,p.id`
	}
	// The plaza leaves out playlists without a public song; a user's own page lists them all.
	const filter = ` WHERE p.is_public AND ($2='' OR position(lower($2) in lower(p.name||' '||p.description))>0)
 AND (CASE WHEN $3='' THEN ` + playlistChartCount + `>0 ELSE p.owner_id=$3 END)`
	tx, e := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	result := PlaylistPage{Page: page, PageSize: playlistPageSize}
	viewer := s.viewer(operations.Request(ctx))
	listing := playlistSelect + filter
	if e = tx.QueryRow(ctx, `SELECT count(*) FROM (`+listing+`) listed`, viewer, q, owner).Scan(&result.Total); e == nil {
		result.Items, e = s.source().readPlaylists(ctx, tx, listing+` ORDER BY `+order+` LIMIT $4 OFFSET $5`, viewer, q, owner, playlistPageSize, (page-1)*playlistPageSize)
	}
	if e == nil {
		e = tx.Commit(ctx)
	}
	if e != nil {
		return nil, e
	}
	s.playlistOwners(ctx, result.Items)
	return operations.With(result), nil
}

func (s *Server) myPlaylists(ctx context.Context, in *listMyPlaylistsInput) (*operations.Answer[MyPlaylists], error) {
	u, e := s.user(ctx, false)
	if e != nil {
		return nil, e
	}
	tx, e := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	result := MyPlaylists{MaxPlaylists: maxPlaylists, MaxItems: maxPlaylistItems}
	result.Owned, e = s.source().readPlaylists(ctx, tx, playlistSelect+` WHERE p.owner_id=$1 ORDER BY p.updated_at DESC,p.id`, u.User.ID)
	if e == nil {
		result.Favorites, e = s.source().readPlaylists(ctx, tx, playlistSelect+` JOIN playlist_favorites mine ON mine.playlist_id=p.id
 WHERE mine.user_id=$1 AND p.is_public ORDER BY mine.favorited_at DESC,p.id`, u.User.ID)
	}
	if chart := in.Chart; e == nil && chart != "" {
		var rows pgx.Rows
		if rows, e = tx.Query(ctx, `SELECT i.playlist_id FROM playlist_items i JOIN playlists p ON p.id=i.playlist_id WHERE p.owner_id=$1 AND i.chart_id=$2`, u.User.ID, chart); e == nil {
			var containing []string
			if containing, e = pgx.CollectRows(rows, pgx.RowTo[string]); e == nil {
				for i := range result.Owned {
					contains := slices.Contains(containing, result.Owned[i].ID)
					result.Owned[i].ContainsChart = &contains
				}
			}
		}
	}
	if e == nil {
		e = tx.Commit(ctx)
	}
	if e != nil {
		return nil, e
	}
	s.playlistOwners(ctx, result.Owned, result.Favorites)
	return operations.With(result), nil
}

// storedPlaylistSongs reads a playlist the requester may see and its song
// IDs in order.
func (s *Server) storedPlaylistSongs(ctx context.Context, raw string) (Playlist, []string, error) {
	r := operations.Request(ctx)
	id, ok := playlistID(raw)
	p, e := Playlist{}, pgx.ErrNoRows
	if ok {
		p, e = s.source().readPlaylist(s.DB.QueryRow(ctx, playlistSelect+` WHERE p.id=$2`, s.viewer(r), id))
	}
	if e == nil && !p.Public {
		// A private playlist needs a verified session, not just the cookie.
		u, ue := s.current(r)
		if ue != nil && !errors.Is(ue, pgx.ErrNoRows) {
			return p, nil, ue
		}
		if ue != nil || u.User.ID != p.OwnerID {
			e = pgx.ErrNoRows
		}
	}
	if errors.Is(e, pgx.ErrNoRows) {
		return p, nil, web.NewProblem(http.StatusNotFound, "PLAYLIST_NOT_FOUND", "歌单不存在或未公开")
	}
	var ids []string
	if e == nil {
		var rows pgx.Rows
		if rows, e = s.DB.Query(ctx, `SELECT chart_id FROM playlist_items WHERE playlist_id=$1 ORDER BY position,added_at,chart_id`, id); e == nil {
			ids, e = pgx.CollectRows(rows, pgx.RowTo[string])
		}
	}
	return p, ids, e
}

func (s *Server) playlistDetail(ctx context.Context, in *PlaylistRef) (*operations.Answer[Playlist], error) {
	var p Playlist
	var ids []string
	if system := systemPlaylistByID(in.ID); system != nil {
		viewer := s.viewer(operations.Request(ctx))
		if system.personal && viewer == "" {
			return nil, errSignIn
		}
		var e error
		if ids, e = system.chartIDs(ctx, s.DB, viewer); e != nil {
			return nil, e
		}
		p = system.playlist(s.source(), len(ids))
	} else {
		var e error
		if p, ids, e = s.storedPlaylistSongs(ctx, in.ID); e != nil {
			return nil, e
		}
	}
	charts, e := s.playlistCharts(ctx, ids)
	if e != nil {
		return nil, e
	}
	p.Charts, p.ChartCount = charts, len(charts)
	items := []Playlist{p}
	s.playlistOwners(ctx, items)
	return operations.With(items[0]), nil
}

func init() {
	operations.Describe(Playlist{}, "An ordered list of charts. A stored playlist's ID is 32 hex digits; a system playlist's is a word, and it has no owner and cannot be edited or kept as a favorite.")
	operations.Describe(PlaylistOwner{}, "The public profile of a playlist's owner.")
}

// playlistOperations declares the playlists.
func (s *Server) playlistOperations(api huma.API) {
	operations.Register(api, huma.Operation{
		OperationID: "listPlaylists",
		Method:      http.MethodGet,
		Path:        "/playlists",
		Tags:        []string{"Playlists"},
		Summary:     "List public playlists",
		Description: "Anyone may call it; a signed-in caller also learns which they keep as favorites. Public playlists without their songs, 12 a page. Without `owner`, playlists with no published song are left out; with `owner`, all of that player's public playlists are listed. With `ids`, every other parameter is ignored and the public ones of the playlists named are answered in the order named (a private or missing one is left out).",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "One page of playlists."},
			"400": operations.Problem("`QUERY_INVALID` bad `ids` (more than 12 or malformed), `q` too long, malformed `owner`, unknown `sort` or bad `page`"),
		},
	}, s.listPlaylists)
	operations.Register(api, huma.Operation{
		OperationID: "listSystemPlaylists",
		Method:      http.MethodGet,
		Path:        "/playlists/system",
		Tags:        []string{"Playlists"},
		Summary:     "List system playlists",
		Description: "Anyone may call it. The playlists the server computes that currently have songs: `popular`, `acclaimed`, `daily`, and for a signed-in caller `liked` (the songs they upvoted) and `following` (the 20 newest songs by the makers they follow). Their songs come from `GET /sources/{source}/playlists/{id}`.",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "The system playlists, without songs."},
		},
	}, s.listSystemPlaylists)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "listMyPlaylists",
		Method:      http.MethodGet,
		Path:        "/me/playlists",
		Tags:        []string{"Playlists"},
		Summary:     "List your playlists and favorites",
		Description: "Requires sign-in. The caller's own playlists (private ones too, most recently updated first) and the public playlists they keep as favorites (most recently kept first), without songs, and the limits that apply. With `chart`, each owned playlist also says whether it contains that chart.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The caller's playlists and favorites."},
		},
	}, false), s.myPlaylists)
	operations.Register(api, huma.Operation{
		OperationID: "getPlaylist",
		Method:      http.MethodGet,
		Path:        "/playlists/{id}",
		Tags:        []string{"Playlists"},
		Summary:     "Get a playlist with its songs",
		Description: "Anyone may read a public playlist or a system playlist (`popular`, `acclaimed`, `daily`); a private playlist only its owner, and the system playlists `liked` and `following` only a signed-in caller. The answer carries the playlist's published charts in playlist order.",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "The playlist with `charts` (left out when it has none)."},
			"401": operations.Problem("`UNAUTHORIZED` the system playlist `liked` or `following` asked for without a session"),
			"404": operations.Problem("`PLAYLIST_NOT_FOUND` no such playlist, or a private one of someone else"),
		},
	}, s.playlistDetail)
}

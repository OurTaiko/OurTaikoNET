package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"ourtaiko.dev/net/internal/files"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/web"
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
	Nickname   string `json:"nickname"`
	AvatarPath string `json:"avatarPath"`
}

// Playlist is an ordered list of songs. A stored playlist's ID is 32 hex digits;
// a system playlist's is a word, and it has no owner and cannot be edited or kept
// as a favorite.
type Playlist struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Public      bool   `json:"public"`
	System      bool   `json:"system"`
	// The category's genre selects the folder artwork in the game.
	CategoryID string `json:"categoryId"`
	Genre      string `json:"genre"`
	// ScenePreset is the play backdrop the game uses for songs opened from the playlist (a
	// stage preset's name); empty for none.
	ScenePreset string         `json:"scenePreset"`
	OwnerID     string         `json:"ownerId,omitempty"`
	Owner       *PlaylistOwner `json:"owner"`
	CoverHash   string         `json:"coverHash,omitempty"`
	// SongListCoverPath is the cover's file (package files), as a chart's SongCoverPath.
	SongListCoverPath string `json:"songListCoverPath,omitempty"`
	coverKey          string
	ChartCount        int `json:"chartCount"`
	FavoriteCount     int `json:"favoriteCount"`
	// Favorited is only filled for a signed-in viewer.
	Favorited bool       `json:"favorited"`
	CreatedAt *time.Time `json:"createdAt"`
	UpdatedAt *time.Time `json:"updatedAt"`
	// Only in the viewer's own list when it asks about one song.
	ContainsChart *bool `json:"containsChart,omitempty"`
	// Only in the detail response, in playlist order.
	Charts []Chart `json:"charts,omitempty"`
}

type PlaylistPage struct {
	Items    []Playlist `json:"items"`
	Total    int        `json:"total"`
	Page     int        `json:"page"`
	PageSize int        `json:"pageSize"`
}

type MyPlaylists struct {
	Owned        []Playlist `json:"owned"`
	Favorites    []Playlist `json:"favorites"`
	MaxPlaylists int        `json:"maxPlaylists"`
	MaxItems     int        `json:"maxItems"`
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
func (s *Server) namedPlaylists(w http.ResponseWriter, r *http.Request, raw string) {
	ids := strings.Split(raw, ",")
	if len(ids) > playlistPageSize || slices.ContainsFunc(ids, func(id string) bool { return !validID(id) }) {
		problem(w, 400, "QUERY_INVALID", "歌单 ID 无效")
		return
	}
	items, e := s.source().readPlaylists(r.Context(), s.DB, playlistSelect+` WHERE p.is_public AND p.id=ANY($2::text[]) ORDER BY array_position($2::text[],p.id)`, s.viewer(r), ids)
	if e != nil {
		internal(w, e)
		return
	}
	s.playlistOwners(r.Context(), items)
	web.Respond(w, 200, PlaylistPage{Items: items, Total: len(items), Page: 1, PageSize: playlistPageSize})
}

func (s *Server) listPlaylists(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	if ids := query.Get("ids"); ids != "" {
		s.namedPlaylists(w, r, ids)
		return
	}
	q, owner := strings.TrimSpace(query.Get("q")), query.Get("owner")
	if utf8.RuneCountInString(q) > 100 || (owner != "" && !account.ValidSubject(owner)) {
		problem(w, 400, "QUERY_INVALID", "搜索条件无效")
		return
	}
	page := 1
	if raw := query.Get("page"); raw != "" {
		n, e := strconv.Atoi(raw)
		if e != nil || n < 1 || n > 10000 {
			problem(w, 400, "QUERY_INVALID", "页码无效")
			return
		}
		page = n
	}
	order := `p.updated_at DESC,p.id`
	switch query.Get("sort") {
	case "", "updated":
	case "newest":
		order = `p.created_at DESC,p.id`
	case "favorites":
		order = `(SELECT count(*) FROM playlist_favorites f WHERE f.playlist_id=p.id) DESC,p.updated_at DESC,p.id`
	default:
		problem(w, 400, "QUERY_INVALID", "顺序必须为 updated / newest / favorites")
		return
	}
	// The plaza leaves out playlists without a public song; a user's own page lists them all.
	const filter = ` WHERE p.is_public AND ($2='' OR position(lower($2) in lower(p.name||' '||p.description))>0)
 AND (CASE WHEN $3='' THEN ` + playlistChartCount + `>0 ELSE p.owner_id=$3 END)`
	tx, e := s.DB.BeginTx(r.Context(), pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if e != nil {
		internal(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	result := PlaylistPage{Page: page, PageSize: playlistPageSize}
	viewer := s.viewer(r)
	listing := playlistSelect + filter
	if e = tx.QueryRow(r.Context(), `SELECT count(*) FROM (`+listing+`) listed`, viewer, q, owner).Scan(&result.Total); e == nil {
		result.Items, e = s.source().readPlaylists(r.Context(), tx, listing+` ORDER BY `+order+` LIMIT $4 OFFSET $5`, viewer, q, owner, playlistPageSize, (page-1)*playlistPageSize)
	}
	if e == nil {
		e = tx.Commit(r.Context())
	}
	if e != nil {
		internal(w, e)
		return
	}
	s.playlistOwners(r.Context(), result.Items)
	web.Respond(w, 200, result)
}

func (s *Server) myPlaylists(w http.ResponseWriter, r *http.Request) {
	u, ok := s.required(w, r, false)
	if !ok {
		return
	}
	ctx := r.Context()
	tx, e := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if e != nil {
		internal(w, e)
		return
	}
	defer tx.Rollback(ctx)
	result := MyPlaylists{MaxPlaylists: maxPlaylists, MaxItems: maxPlaylistItems}
	result.Owned, e = s.source().readPlaylists(ctx, tx, playlistSelect+` WHERE p.owner_id=$1 ORDER BY p.updated_at DESC,p.id`, u.User.ID)
	if e == nil {
		result.Favorites, e = s.source().readPlaylists(ctx, tx, playlistSelect+` JOIN playlist_favorites mine ON mine.playlist_id=p.id
 WHERE mine.user_id=$1 AND p.is_public ORDER BY mine.favorited_at DESC,p.id`, u.User.ID)
	}
	if chart := r.URL.Query().Get("chart"); e == nil && chart != "" {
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
		internal(w, e)
		return
	}
	s.playlistOwners(ctx, result.Owned, result.Favorites)
	web.Respond(w, 200, result)
}

// storedPlaylistSongs reads a playlist the requester may see and its song
// IDs in order. It reports false after writing the error response.
func (s *Server) storedPlaylistSongs(w http.ResponseWriter, r *http.Request, raw string) (Playlist, []string, bool) {
	ctx := r.Context()
	id, ok := playlistID(raw)
	p, e := Playlist{}, pgx.ErrNoRows
	if ok {
		p, e = s.source().readPlaylist(s.DB.QueryRow(ctx, playlistSelect+` WHERE p.id=$2`, s.viewer(r), id))
	}
	if e == nil && !p.Public {
		// A private playlist needs a verified session, not just the cookie.
		u, ue := s.current(r)
		if ue != nil && !errors.Is(ue, pgx.ErrNoRows) {
			internal(w, ue)
			return p, nil, false
		}
		if ue != nil || u.User.ID != p.OwnerID {
			e = pgx.ErrNoRows
		}
	}
	if errors.Is(e, pgx.ErrNoRows) {
		problem(w, 404, "PLAYLIST_NOT_FOUND", "歌单不存在或未公开")
		return p, nil, false
	}
	var ids []string
	if e == nil {
		var rows pgx.Rows
		if rows, e = s.DB.Query(ctx, `SELECT chart_id FROM playlist_items WHERE playlist_id=$1 ORDER BY position,added_at,chart_id`, id); e == nil {
			ids, e = pgx.CollectRows(rows, pgx.RowTo[string])
		}
	}
	if e != nil {
		internal(w, e)
		return p, nil, false
	}
	return p, ids, true
}

func (s *Server) playlistDetail(w http.ResponseWriter, r *http.Request) {
	var p Playlist
	var ids []string
	if system := systemPlaylistByID(r.PathValue("id")); system != nil {
		viewer := s.viewer(r)
		if system.personal && viewer == "" {
			problem(w, 401, "UNAUTHORIZED", "请先登录")
			return
		}
		var e error
		if ids, e = system.chartIDs(r.Context(), s.DB, viewer); e != nil {
			internal(w, e)
			return
		}
		p = system.playlist(s.source(), len(ids))
	} else {
		var ok bool
		if p, ids, ok = s.storedPlaylistSongs(w, r, r.PathValue("id")); !ok {
			return
		}
	}
	charts, e := s.playlistCharts(r.Context(), ids)
	if e != nil {
		internal(w, e)
		return
	}
	p.Charts, p.ChartCount = charts, len(charts)
	items := []Playlist{p}
	s.playlistOwners(r.Context(), items)
	web.Respond(w, 200, items[0])
}

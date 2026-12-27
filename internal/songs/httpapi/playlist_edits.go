package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/kit/tja"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// playlistRequest is the fields of a playlist a player sets (PlaylistRequest).
type playlistRequest struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Public      *bool   `json:"public"`
	CategoryID  *string `json:"categoryId"`
	ScenePreset *string `json:"scenePreset"`
}

// Schema describes the fields as the document does (PlaylistRequest).
func (playlistRequest) Schema(huma.Registry) *huma.Schema { return operations.Ref("PlaylistRequest") }

// newPlaylistRequest is a playlistRequest that names the playlist.
type newPlaylistRequest playlistRequest

// Schema describes the fields as PlaylistRequest with name required.
func (newPlaylistRequest) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{AllOf: []*huma.Schema{operations.Ref("PlaylistRequest"), {Required: []string{"name"}}}}
}

// A stage preset's name as the game writes it (SCENEPRESET): letters, digits and underscores.
// onlyScenePreset reports whether the request changes the scene preset and nothing else.
func (body *playlistRequest) onlyScenePreset() bool {
	return body.ScenePreset != nil && body.Name == nil && body.Description == nil && body.Public == nil && body.CategoryID == nil
}

// normalize trims and validates the fields that are present.
func (body *playlistRequest) normalize(src *Source) (CategoryFlags, error) {
	clean := func(text string, limit int, multiline bool) (string, bool) {
		text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
		for _, c := range text {
			if unicode.IsControl(c) && !(multiline && c == '\n') {
				return "", false
			}
		}
		return text, utf8.RuneCountInString(text) <= limit
	}
	if body.Name != nil {
		name, ok := clean(*body.Name, maxPlaylistName, false)
		if !ok || name == "" {
			return 0, web.NewProblem(400, "PLAYLIST_INVALID", "歌单名称需为 1–50 个字符")
		}
		body.Name = &name
	}
	if body.Description != nil {
		text, ok := clean(*body.Description, maxPlaylistText, true)
		if !ok {
			return 0, web.NewProblem(400, "PLAYLIST_INVALID", "歌单简介不能超过 500 个字符")
		}
		body.Description = &text
	}
	if body.ScenePreset != nil {
		preset := strings.TrimSpace(*body.ScenePreset)
		if !tja.ValidScenePreset(preset) {
			return 0, web.NewProblem(400, "SCENE_PRESET_INVALID", "演奏背景的名称只能是 32 个以内的字母、数字和下划线")
		}
		body.ScenePreset = &preset
	}
	flag, _ := src.categoryFlag("variety")
	if body.CategoryID != nil {
		var ok bool
		if flag, ok = src.categoryFlag(*body.CategoryID); !ok {
			return 0, web.NewProblem(400, "CATEGORY_INVALID", "分类无效")
		}
	}
	return flag, nil
}

// playlistAnswer is the playlist as viewer sees it now, without songs.
func (s *Server) playlistAnswer(ctx context.Context, viewer, id string) (*operations.Answer[Playlist], error) {
	p, e := s.source().readPlaylist(s.DB.QueryRow(ctx, playlistSelect+` WHERE p.id=$2`, viewer, id))
	if e != nil {
		return nil, e
	}
	items := []Playlist{p}
	s.playlistOwners(ctx, items)
	return operations.With(items[0]), nil
}

func (s *Server) createPlaylist(ctx context.Context, in *createPlaylistInput) (*operations.Answer[Playlist], error) {
	u, e := s.user(ctx, true)
	if e != nil {
		return nil, e
	}
	body := playlistRequest(in.Body)
	if body.Name == nil {
		return nil, web.NewProblem(400, "PLAYLIST_INVALID", "歌单名称需为 1–50 个字符")
	}
	flag, e := body.normalize(s.source())
	if e != nil {
		return nil, e
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	// Serialize one user's creations so the limit holds.
	var count int
	if _, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "playlists:"+u.User.ID); e == nil {
		e = tx.QueryRow(ctx, `SELECT count(*) FROM playlists WHERE owner_id=$1`, u.User.ID).Scan(&count)
	}
	if e != nil {
		return nil, e
	}
	if count >= maxPlaylists {
		return nil, web.NewProblem(409, "PLAYLIST_LIMIT", "每位用户最多创建 100 个歌单")
	}
	id, description, preset := web.NewID(), "", ""
	if body.Description != nil {
		description = *body.Description
	}
	if body.ScenePreset != nil {
		preset = *body.ScenePreset
	}
	if _, e = tx.Exec(ctx, `INSERT INTO playlists(id,owner_id,name,description,is_public,category_flag,scene_preset) VALUES($1,$2,$3,$4,$5,$6,$7)`,
		id, u.User.ID, *body.Name, description, body.Public != nil && *body.Public, flag, preset); e == nil {
		e = tx.Commit(ctx)
	}
	if e != nil {
		return nil, e
	}
	return s.playlistAnswer(ctx, u.User.ID, id)
}

type createPlaylistInput struct {
	Body newPlaylistRequest
}

// OwnPlaylistRef names a playlist of the caller's.
type OwnPlaylistRef struct {
	ID string `path:"id" doc:"Playlist ID."`
}

// PlaylistItemRef names a chart of a playlist of the caller's.
type PlaylistItemRef struct {
	OwnPlaylistRef
	Chart string `path:"chart" doc:"Chart ID."`
}

var errNoPlaylist = web.NewProblem(http.StatusNotFound, "PLAYLIST_NOT_FOUND", "歌单不存在或未公开")

// lockOwnPlaylist locks a playlist for the rest of tx and reports whether the
// user owns it. Others see a private playlist as missing; anyPublic lets the user
// (an administrator) have a public playlist that is someone else's.
func lockOwnPlaylist(ctx context.Context, tx pgx.Tx, raw, user string, anyPublic bool) (string, error) {
	id, valid := playlistID(raw)
	var owner string
	var public bool
	e := pgx.ErrNoRows
	if valid {
		e = tx.QueryRow(ctx, `SELECT owner_id,is_public FROM playlists WHERE id=$1 FOR UPDATE`, id).Scan(&owner, &public)
	}
	switch {
	case e != nil && !errors.Is(e, pgx.ErrNoRows):
		return "", e
	case e != nil || (owner != user && !public):
		return "", errNoPlaylist
	case owner != user && !anyPublic:
		return "", web.NewProblem(403, "FORBIDDEN", "只能修改自己的歌单")
	}
	return id, nil
}

// ownPlaylist runs change in a transaction holding the user's playlist (raw is its ID as asked
// for), and answers its error itself.
func (s *Server) ownPlaylist(w http.ResponseWriter, r *http.Request, user string, change func(tx pgx.Tx, id string) error) (string, bool) {
	id, e := s.heldPlaylist(r.Context(), r.PathValue("id"), user, false, change)
	return id, !answered(w, e)
}

// heldPlaylist runs change in a transaction holding the user's playlist; with anyPublic it also
// takes a public playlist of someone else. A change that fails is not kept.
func (s *Server) heldPlaylist(ctx context.Context, raw, user string, anyPublic bool, change func(tx pgx.Tx, id string) error) (string, error) {
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return "", e
	}
	defer tx.Rollback(ctx)
	id, e := lockOwnPlaylist(ctx, tx, raw, user, anyPublic)
	if e == nil {
		e = change(tx, id)
	}
	if e == nil {
		e = tx.Commit(ctx)
	}
	return id, e
}

func (s *Server) editPlaylist(ctx context.Context, in *editPlaylistInput) (*operations.Answer[Playlist], error) {
	u, e := s.user(ctx, true)
	if e != nil {
		return nil, e
	}
	body := in.Body
	flag, e := body.normalize(s.source())
	if e != nil {
		return nil, e
	}
	var category *CategoryFlags
	if body.CategoryID != nil {
		category = &flag
	}
	// An administrator may choose the backdrop of any public playlist, and nothing else of it.
	admin := u.User.IsAdmin && body.onlyScenePreset()
	// An empty description or scene preset clears it; only an absent field keeps the old value.
	// A playlist is not newer for an administrator's choice: its owner's own list stays in order.
	id, e := s.heldPlaylist(ctx, in.ID, u.User.ID, admin, func(tx pgx.Tx, id string) error {
		_, e := tx.Exec(ctx, `UPDATE playlists SET name=COALESCE($2,name),description=COALESCE($3,description),
 is_public=COALESCE($4,is_public),category_flag=COALESCE($5,category_flag),scene_preset=COALESCE($6,scene_preset),
 updated_at=CASE WHEN owner_id=$7 THEN now() ELSE updated_at END WHERE id=$1`,
			id, body.Name, body.Description, body.Public, category, body.ScenePreset, u.User.ID)
		return e
	})
	if e != nil {
		return nil, e
	}
	return s.playlistAnswer(ctx, u.User.ID, id)
}

type editPlaylistInput struct {
	OwnPlaylistRef
	Body playlistRequest
}

// deletePlaylist lets the owner delete a playlist, and an administrator a
// public one; the owner is then told which playlist was removed.
func (s *Server) deletePlaylist(ctx context.Context, in *OwnPlaylistRef) (*operations.Answer[operations.OK], error) {
	u, e := s.user(ctx, true)
	if e != nil {
		return nil, e
	}
	id, valid := playlistID(in.ID)
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	var owner, name string
	var public bool
	var covers []*int64
	e = pgx.ErrNoRows
	if valid {
		e = tx.QueryRow(ctx, `SELECT owner_id,name,is_public,ARRAY[cover_file] FROM playlists WHERE id=$1 FOR UPDATE`, id).Scan(&owner, &name, &public, &covers)
	}
	if errors.Is(e, pgx.ErrNoRows) || (e == nil && owner != u.User.ID && !public) {
		return nil, errNoPlaylist
	}
	if e != nil {
		return nil, e
	}
	if owner != u.User.ID && !u.User.IsAdmin {
		return nil, web.NewProblem(403, "FORBIDDEN", "只能删除自己的歌单")
	}
	if _, e = tx.Exec(ctx, `DELETE FROM playlists WHERE id=$1`, id); e == nil && owner != u.User.ID {
		// The owner learns of a removal, but not which administrator removed it.
		e = s.notices().Notify(ctx, tx, Notice{Recipient: owner, Kind: "playlist_removed", Data: map[string]any{"name": name}})
	}
	if e == nil {
		e = tx.Commit(ctx)
	}
	if e != nil {
		return nil, e
	}
	s.releaseCovers(ctx, covers)
	return operations.Done()
}

func (s *Server) addPlaylistItem(ctx context.Context, in *PlaylistItemRef) (*addPlaylistItemOutput, error) {
	u, e := s.user(ctx, true)
	if e != nil {
		return nil, e
	}
	chart := in.Chart
	added, count := false, 0
	_, e = s.heldPlaylist(ctx, in.ID, u.User.ID, false, func(tx pgx.Tx, id string) error {
		// Holding the song row FOR SHARE serializes the addition with a deletion.
		e := tx.QueryRow(ctx, `SELECT c.id FROM charts c WHERE c.id=$1 AND `+publishedChart+` FOR SHARE`, chart).Scan(&chart)
		if errors.Is(e, pgx.ErrNoRows) {
			return web.NewProblem(404, "CHART_NOT_FOUND", "谱面不存在或已删除")
		}
		var exists bool
		var last *int
		if e == nil {
			e = tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE `+publishedChart+`),max(i.position),COALESCE(bool_or(i.chart_id=$2),false) FROM playlist_items i JOIN charts c ON c.id=i.chart_id WHERE i.playlist_id=$1`, id, chart).Scan(&count, &last, &exists)
		}
		if e != nil || exists {
			return e
		}
		if count >= maxPlaylistItems {
			return web.NewProblem(409, "PLAYLIST_FULL", "每个歌单最多收录 500 首歌曲")
		}
		position := 0
		if last != nil {
			position = *last + 1
		}
		if _, e = tx.Exec(ctx, `INSERT INTO playlist_items(playlist_id,chart_id,position) VALUES($1,$2,$3)`, id, chart, position); e == nil {
			_, e = tx.Exec(ctx, `UPDATE playlists SET updated_at=now() WHERE id=$1`, id)
		}
		added, count = true, count+1
		return e
	})
	if e != nil {
		return nil, e
	}
	status := http.StatusOK
	if added {
		status = http.StatusCreated
	}
	return &addPlaylistItemOutput{status, addPlaylistItemResponse{added, count}}, nil
}

type addPlaylistItemResponse struct {
	Added     bool `json:"added" doc:"False when the chart was already in the playlist."`
	ItemCount int  `json:"itemCount" doc:"The playlist's published charts now."`
}

type addPlaylistItemOutput struct {
	Status int
	Body   addPlaylistItemResponse
}

func (s *Server) removePlaylistItem(ctx context.Context, in *PlaylistItemRef) (*operations.Answer[operations.OK], error) {
	u, e := s.user(ctx, true)
	if e != nil {
		return nil, e
	}
	_, e = s.heldPlaylist(ctx, in.ID, u.User.ID, false, func(tx pgx.Tx, id string) error {
		tag, e := tx.Exec(ctx, `DELETE FROM playlist_items WHERE playlist_id=$1 AND chart_id=$2`, id, in.Chart)
		if e == nil && tag.RowsAffected() > 0 {
			_, e = tx.Exec(ctx, `UPDATE playlists SET updated_at=now() WHERE id=$1`, id)
		}
		return e
	})
	if e != nil {
		return nil, e
	}
	return operations.Done()
}

// orderPlaylist moves the listed songs to the front in the given order. Songs
// the request leaves out, such as ones hidden from the editor, keep their
// relative order behind them.
func (s *Server) orderPlaylist(ctx context.Context, in *orderPlaylistInput) (*operations.Answer[operations.OK], error) {
	u, e := s.user(ctx, true)
	if e != nil {
		return nil, e
	}
	body := in.Body
	seen := map[string]bool{}
	for _, chart := range body.ChartIDs {
		seen[chart] = true
	}
	if len(body.ChartIDs) > maxPlaylistItems || len(seen) != len(body.ChartIDs) {
		return nil, web.NewProblem(400, "PLAYLIST_INVALID", "歌曲顺序无效")
	}
	_, e = s.heldPlaylist(ctx, in.ID, u.User.ID, false, func(tx pgx.Tx, id string) error {
		rows, e := tx.Query(ctx, `SELECT chart_id FROM playlist_items WHERE playlist_id=$1 ORDER BY position,added_at,chart_id`, id)
		if e != nil {
			return e
		}
		current, e := pgx.CollectRows(rows, pgx.RowTo[string])
		if e != nil {
			return e
		}
		order := slices.Clone(body.ChartIDs)
		for _, chart := range current {
			if !seen[chart] {
				order = append(order, chart)
			}
		}
		if len(order) != len(current) {
			return web.NewProblem(409, "PLAYLIST_CHANGED", "歌单内容已变化，请刷新后重试")
		}
		_, e = tx.Exec(ctx, `UPDATE playlist_items i SET position=listed.ord-1 FROM unnest($2::text[]) WITH ORDINALITY listed(chart_id,ord)
 WHERE i.playlist_id=$1 AND i.chart_id=listed.chart_id`, id, order)
		if e == nil {
			_, e = tx.Exec(ctx, `UPDATE playlists SET updated_at=now() WHERE id=$1`, id)
		}
		return e
	})
	if e != nil {
		return nil, e
	}
	return operations.Done()
}

type orderPlaylistInput struct {
	OwnPlaylistRef
	Body struct {
		ChartIDs []string `json:"chartIds" required:"false" maxItems:"500" uniqueItems:"true" doc:"Chart IDs of the playlist, in the order wanted; each at most once."`
	}
}

// favoritePlaylist keeps a public playlist of another user as a favorite.
func (s *Server) favoritePlaylist(ctx context.Context, in *OwnPlaylistRef) (*operations.Answer[PlaylistFavoriteResponse], error) {
	u, e := s.user(ctx, true)
	if e != nil {
		return nil, e
	}
	id, valid := playlistID(in.ID)
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	// Holding the playlist FOR SHARE serializes the favorite with a deletion.
	var owner string
	e = pgx.ErrNoRows
	if valid {
		e = tx.QueryRow(ctx, `SELECT owner_id FROM playlists WHERE id=$1 AND is_public FOR SHARE`, id).Scan(&owner)
	}
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, errNoPlaylist
	}
	if e == nil && owner == u.User.ID {
		return nil, web.NewProblem(409, "OWN_PLAYLIST", "不能收藏自己的歌单")
	}
	// Serialize one user's favorites so the limit holds.
	var count int
	var exists bool
	if e == nil {
		_, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "playlist-favorites:"+u.User.ID)
	}
	if e == nil {
		e = tx.QueryRow(ctx, `SELECT count(*),COALESCE(bool_or(playlist_id=$2),false) FROM playlist_favorites WHERE user_id=$1`, u.User.ID, id).Scan(&count, &exists)
	}
	if e == nil && !exists {
		if count >= maxPlaylistFavorites {
			return nil, web.NewProblem(409, "FAVORITE_LIMIT", "最多收藏 200 个歌单")
		}
		_, e = tx.Exec(ctx, `INSERT INTO playlist_favorites(playlist_id,user_id) VALUES($1,$2)`, id, u.User.ID)
	}
	return favoriteAnswer(ctx, tx, id, true, e)
}

// unfavoritePlaylist also works on a playlist that has turned private.
func (s *Server) unfavoritePlaylist(ctx context.Context, in *OwnPlaylistRef) (*operations.Answer[PlaylistFavoriteResponse], error) {
	u, e := s.user(ctx, true)
	if e != nil {
		return nil, e
	}
	id, _ := playlistID(in.ID)
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	_, e = tx.Exec(ctx, `DELETE FROM playlist_favorites WHERE playlist_id=$1 AND user_id=$2`, id, u.User.ID)
	return favoriteAnswer(ctx, tx, id, false, e)
}

// favoriteAnswer commits a favorite change, unless e reports that it failed, and answers with
// the playlist's new count.
func favoriteAnswer(ctx context.Context, tx pgx.Tx, id string, favorited bool, e error) (*operations.Answer[PlaylistFavoriteResponse], error) {
	var total int
	if e == nil {
		e = tx.QueryRow(ctx, `SELECT count(*) FROM playlist_favorites WHERE playlist_id=$1`, id).Scan(&total)
	}
	if e == nil {
		e = tx.Commit(ctx)
	}
	if e != nil {
		return nil, e
	}
	return operations.With(PlaylistFavoriteResponse{favorited, total}), nil
}

// PlaylistFavoriteResponse is whether the caller keeps a playlist as a favorite now.
type PlaylistFavoriteResponse struct {
	Favorited     bool `json:"favorited"`
	FavoriteCount int  `json:"favoriteCount" doc:"How many players keep the playlist as a favorite."`
}

// playlistEditOperations declares the changes a player makes to playlists.
func (s *Server) playlistEditOperations(api huma.API) {
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:   "createPlaylist",
		Method:        http.MethodPost,
		Path:          "/playlists",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Playlists"},
		Summary:       "Create a playlist",
		Description:   "Requires sign-in. Creates an empty playlist of the caller's, private unless `public` is true. A player may have at most 100 playlists.",
		Responses: map[string]*huma.Response{
			"201": {Description: "The new playlist, without songs."},
			"400": operations.Problem("`PLAYLIST_INVALID` name missing, empty or over 50 characters, or description over 500, `SCENE_PRESET_INVALID`, `CATEGORY_INVALID`"),
			"409": operations.Problem("`PLAYLIST_LIMIT` the caller already has 100 playlists"),
		},
	}, true), s.createPlaylist)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "editPlaylist",
		Method:      http.MethodPatch,
		Path:        "/playlists/{id}",
		Tags:        []string{"Playlists"},
		Summary:     "Edit a playlist",
		Description: "Requires sign-in; only the playlist's owner may edit it, except that a source manager may set `scenePreset`, and nothing else, on any public playlist. Fields left out keep their value; an empty `description` or `scenePreset` clears it.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The playlist as it now is, without songs."},
			"400": operations.Problem("`PLAYLIST_INVALID`, `SCENE_PRESET_INVALID`, `CATEGORY_INVALID`"),
			"403": operations.Problem("`FORBIDDEN` a public playlist of someone else, `CSRF_INVALID`"),
			"404": operations.Problem("`PLAYLIST_NOT_FOUND` no such playlist, or a private one of someone else"),
		},
	}, true), s.editPlaylist)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "deletePlaylist",
		Method:      http.MethodDelete,
		Path:        "/playlists/{id}",
		Tags:        []string{"Playlists"},
		Summary:     "Delete a playlist",
		Description: "Requires sign-in; the owner may delete their playlist and a source manager any public one (its owner is then told which playlist was removed, not by whom).",
		Responses: map[string]*huma.Response{
			"200": {Description: "Done."},
			"403": operations.Problem("`FORBIDDEN` a public playlist of someone else and the caller is no manager, `CSRF_INVALID`"),
			"404": operations.Problem("`PLAYLIST_NOT_FOUND` no such playlist, or a private one of someone else"),
		},
	}, true), s.deletePlaylist)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "removePlaylistCover",
		Method:      http.MethodDelete,
		Path:        "/playlists/{id}/cover",
		Tags:        []string{"Playlists"},
		Summary:     "Remove a playlist's cover",
		Description: "Requires sign-in; only the playlist's owner. Leaves the playlist without a cover.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The cover fields, both empty."},
			"403": operations.Problem("`FORBIDDEN` not the owner, `CSRF_INVALID`"),
			"404": operations.Problem("`PLAYLIST_NOT_FOUND`"),
		},
	}, true), s.removePlaylistCover)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:   "addPlaylistItem",
		Method:        http.MethodPut,
		Path:          "/playlists/{id}/items/{chart}",
		Tags:          []string{"Playlists"},
		DefaultStatus: http.StatusCreated,
		Summary:       "Add a chart to a playlist",
		Description:   "Requires sign-in; only the playlist's owner. Appends a published chart to the end of the playlist; adding one already in it changes nothing. A playlist holds at most 500 published charts.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The chart was already in the playlist.",
				Content: map[string]*huma.MediaType{"application/json": {Schema: operations.Ref("AddPlaylistItemResponse")}}},
			"201": {Description: "The chart was added."},
			"403": operations.Problem("`FORBIDDEN` not the owner, `CSRF_INVALID`"),
			"404": operations.Problem("`PLAYLIST_NOT_FOUND`, `CHART_NOT_FOUND`"),
			"409": operations.Problem("`PLAYLIST_FULL` the playlist already has 500 charts"),
		},
	}, true), s.addPlaylistItem)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "removePlaylistItem",
		Method:      http.MethodDelete,
		Path:        "/playlists/{id}/items/{chart}",
		Tags:        []string{"Playlists"},
		Summary:     "Remove a chart from a playlist",
		Description: "Requires sign-in; only the playlist's owner. Removing a chart that is not in the playlist also answers 200.",
		Responses: map[string]*huma.Response{
			"200": {Description: "Done."},
			"403": operations.Problem("`FORBIDDEN` not the owner, `CSRF_INVALID`"),
			"404": operations.Problem("`PLAYLIST_NOT_FOUND`"),
		},
	}, true), s.removePlaylistItem)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "orderPlaylist",
		Method:      http.MethodPut,
		Path:        "/playlists/{id}/order",
		Tags:        []string{"Playlists"},
		Summary:     "Reorder a playlist's charts",
		Description: "Requires sign-in; only the playlist's owner. Moves the listed charts to the front in the given order; charts of the playlist that are left out keep their relative order behind them.",
		Responses: map[string]*huma.Response{
			"200": {Description: "Done."},
			"400": operations.Problem("`PLAYLIST_INVALID` more than 500 IDs or one named twice"),
			"403": operations.Problem("`FORBIDDEN` not the owner, `CSRF_INVALID`"),
			"404": operations.Problem("`PLAYLIST_NOT_FOUND`"),
			"409": operations.Problem("`PLAYLIST_CHANGED` a listed chart is not in the playlist; reload and retry"),
		},
	}, true), s.orderPlaylist)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "favoritePlaylist",
		Method:      http.MethodPut,
		Path:        "/playlists/{id}/favorite",
		Tags:        []string{"Playlists"},
		Summary:     "Keep a playlist as a favorite",
		Description: "Requires sign-in. Keeps another player's public playlist as a favorite; repeating it changes nothing. A player may keep at most 200. System playlists cannot be kept.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The playlist's favorite state and count."},
			"404": operations.Problem("`PLAYLIST_NOT_FOUND` no such playlist, or it is private"),
			"409": operations.Problem("`OWN_PLAYLIST` the caller's own playlist, `FAVORITE_LIMIT` the caller already keeps 200"),
		},
	}, true), s.favoritePlaylist)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "unfavoritePlaylist",
		Method:      http.MethodDelete,
		Path:        "/playlists/{id}/favorite",
		Tags:        []string{"Playlists"},
		Summary:     "Stop keeping a playlist as a favorite",
		Description: "Requires sign-in. Also works on a playlist that has turned private; a playlist the caller did not keep, or that does not exist, also answers 200.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The playlist's favorite state and count."},
		},
	}, true), s.unfavoritePlaylist)
}

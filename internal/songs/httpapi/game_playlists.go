package httpapi

import (
	"context"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/web/operations"
)

// GamePlaylist is a folder of the game's song select: the user's own and
// favorite playlists and the system ones, as IDs of songs in the catalog.
type GamePlaylist struct {
	ID    string `json:"id" doc:"The playlist's ID, or a system playlist's name."`
	Title string `json:"title" doc:"The folder's name; a system playlist's is English."`
	// Only a system playlist has them; the game shows the one of its language, else Title.
	TitleTranslations map[string]string "json:\"titleTranslations,omitempty\" doc:\"A system playlist's name by language (`en`, `ja`, `zh`, `ko`); absent for a player's playlist, whose name is theirs.\""
	Genre             string            `json:"genre" doc:"The game genre the folder is shown as (from the category it is filed under)."`
	// The play backdrop for songs opened from the folder (Playlist.ScenePreset); empty for none.
	ScenePreset string `json:"scenePreset" doc:"The play backdrop for songs opened from the folder; empty for none."`
	// "owned", "favorite" or "system".
	Kind    string `json:"kind" enum:"owned,favorite,system" doc:"Whether the player owns it, favorited it, or the site makes it."`
	OwnerID string `json:"ownerId,omitempty" doc:"The owner's user ID; absent for system playlists."`
	Owner   string `json:"owner" doc:"The owner's nickname; empty for system playlists."`
	// The folder's picture, the WebP the website shows (the game decodes WebP): its file
	// (package files), SHA-256 and size; absent without one.
	SongListCoverPath   string   `json:"songListCoverPath,omitempty" doc:"The folder's picture (WebP), a path under the distribution root, see GET /distribution/source. Absent without one."`
	SongListCoverSHA256 string   `json:"songListCoverSha256,omitempty" doc:"SHA-256 of the picture; absent without one."`
	SongListCoverSize   int64    `json:"songListCoverSize,omitempty" doc:"Size of the picture in bytes; absent without one."`
	ChartIDs            []string `json:"chartIds" doc:"The folder's charts, in order; never empty."`
	// The stored cover, resolved after the snapshot.
	coverKey, coverHash string
	coverSize           int64
}

// gamePlaylists reads the folders for user (nil for a guest) from the
// catalog snapshot. Empty playlists are left out; owner names and cover
// links are filled later by gamePlaylistDetails.
func (s *Server) gamePlaylists(ctx context.Context, tx pgx.Tx, user *User) ([]GamePlaylist, error) {
	items := []GamePlaylist{}
	viewer := ""
	if user != nil {
		viewer = user.ID
		rows, e := tx.Query(ctx, `SELECT p.id,p.name,p.category_flag,p.scene_preset,p.owner_id,p.owner_id=$1,COALESCE(gc.storage_key,''),COALESCE(gc.sha256,''),COALESCE(gc.byte_size,0),
 ARRAY(SELECT i.chart_id FROM playlist_items i JOIN charts c ON c.id=i.chart_id WHERE i.playlist_id=p.id AND `+systemChart+` ORDER BY i.position,i.added_at,i.chart_id)
 FROM playlists p LEFT JOIN playlist_favorites mine ON mine.playlist_id=p.id AND mine.user_id=$1
 LEFT JOIN chart_resources gc ON gc.id=p.cover_file
 WHERE p.owner_id=$1 OR (mine.user_id IS NOT NULL AND p.is_public)
 ORDER BY p.owner_id<>$1,CASE WHEN p.owner_id=$1 THEN p.updated_at ELSE mine.favorited_at END DESC,p.id`, viewer)
		if e != nil {
			return nil, e
		}
		for rows.Next() {
			p := GamePlaylist{Kind: "favorite"}
			var flag CategoryFlags
			var own bool
			if e = rows.Scan(&p.ID, &p.Title, &flag, &p.ScenePreset, &p.OwnerID, &own, &p.coverKey, &p.coverHash, &p.coverSize, &p.ChartIDs); e != nil {
				rows.Close()
				return nil, e
			}
			if own {
				p.Kind = "owned"
			}
			p.Genre = s.source().categoryByFlag(flag).Genre
			if len(p.ChartIDs) > 0 {
				items = append(items, p)
			}
		}
		rows.Close()
		if e = rows.Err(); e != nil {
			return nil, e
		}
	}
	for i := range systemPlaylists {
		p := &systemPlaylists[i]
		if p.personal && user == nil {
			continue
		}
		ids, e := p.chartIDs(ctx, tx, viewer)
		if e != nil {
			return nil, e
		}
		if len(ids) > 0 {
			items = append(items, GamePlaylist{ID: p.id, Title: p.name(), TitleTranslations: p.names, Genre: s.source().playlistCategory(p.id).Genre, Kind: "system", ChartIDs: ids})
		}
	}
	return items, nil
}

// personalGamePlaylists keeps the folders that exist only for an account: its
// own and favorite playlists and the personal system ones. The public system
// playlists are part of the catalog.
func personalGamePlaylists(items []GamePlaylist) []GamePlaylist {
	personal := []GamePlaylist{}
	for _, p := range items {
		if system := systemPlaylistByID(p.ID); p.Kind != "system" || (system != nil && system.personal) {
			personal = append(personal, p)
		}
	}
	return personal
}

// gamePlaylistList returns the signed-in account's own folders, which the
// public catalog cannot carry. A client adds them to the catalog's playlists.
func (s *Server) gamePlaylistList(ctx context.Context, _ *struct{}) (*operations.Answer[listGamePlaylistsResponse], error) {
	u, err := s.user(ctx, false)
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	playlists, err := s.gamePlaylists(ctx, tx, &u.User)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	playlists = personalGamePlaylists(playlists)
	if err = s.gamePlaylistDetails(ctx, playlists); err != nil {
		return nil, err
	}
	return operations.With(listGamePlaylistsResponse{playlists, 1}), nil
}

type listGamePlaylistsResponse struct {
	Playlists       []GamePlaylist `json:"playlists"`
	PlaylistVersion int            `json:"playlistVersion" const:"1"`
}

func (s *Server) gamePlaylistDetails(ctx context.Context, items []GamePlaylist) error {
	ids := []string{}
	for i, p := range items {
		if p.OwnerID != "" {
			ids = append(ids, p.OwnerID)
		}
		if p.coverKey != "" {
			items[i].SongListCoverPath, items[i].SongListCoverSHA256, items[i].SongListCoverSize = s.filePath(p.coverKey), p.coverHash, p.coverSize
		}
	}
	if len(ids) == 0 {
		return nil
	}
	profiles := s.publicProfiles(ctx, ids)
	for i := range items {
		if items[i].OwnerID != "" {
			items[i].Owner = profiles[items[i].OwnerID].Nickname
		}
	}
	return nil
}

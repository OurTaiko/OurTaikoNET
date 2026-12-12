package httpapi

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// setPlaylistCover points a playlist at its cover, or at none, and returns the
// file it pointed at before.
func setPlaylistCover(ctx context.Context, tx pgx.Tx, id string, file *int64) ([]*int64, error) {
	var previous []*int64
	e := tx.QueryRow(ctx, `SELECT ARRAY[cover_file] FROM playlists WHERE id=$1`, id).Scan(&previous)
	if e == nil {
		_, e = tx.Exec(ctx, `UPDATE playlists SET cover_file=$2,updated_at=now() WHERE id=$1`, id, file)
	}
	return previous, e
}

func (s *Server) replacePlaylistCover(w http.ResponseWriter, r *http.Request) {
	u, ok := s.required(w, r, true)
	if !ok {
		return
	}
	select {
	case s.uploads <- struct{}{}:
		defer func() { <-s.uploads }()
	default:
		problem(w, 503, "UPLOAD_BUSY", "当前正在处理其他上传，请稍后重试")
		return
	}
	encoded, ok := receiveCover(w, r)
	if !ok {
		return
	}
	var previous []*int64
	// Ownership is checked after encoding, under the playlist's lock.
	_, ok = s.ownPlaylist(w, r, u.User.ID, func(tx pgx.Tx, id string) error {
		file, e := s.storeCover(r.Context(), tx, encoded)
		if e != nil {
			return e
		}
		previous, e = setPlaylistCover(r.Context(), tx, id, &file)
		return e
	})
	if !ok {
		return
	}
	s.releaseCovers(r.Context(), previous)
	digest := web.Hash(string(encoded))
	web.Respond(w, 200, PlaylistCover{digest, s.filePath(digest + ".webp")})
}

func (s *Server) removePlaylistCover(ctx context.Context, in *OwnPlaylistRef) (*operations.Answer[PlaylistCover], error) {
	u, e := s.user(ctx, true)
	if e != nil {
		return nil, e
	}
	var previous []*int64
	_, e = s.heldPlaylist(ctx, in.ID, u.User.ID, false, func(tx pgx.Tx, id string) error {
		var e error
		previous, e = setPlaylistCover(ctx, tx, id, nil)
		return e
	})
	if e != nil {
		return nil, e
	}
	s.releaseCovers(ctx, previous)
	return operations.With(PlaylistCover{}), nil
}

// PlaylistCover is a playlist's cover as stored.
type PlaylistCover struct {
	CoverHash         string `json:"coverHash" doc:"SHA-256 of the stored cover; empty when there is none."`
	SongListCoverPath string `json:"songListCoverPath" doc:"The cover, a path under the distribution root (see GET /distribution/source); empty when there is none."`
}

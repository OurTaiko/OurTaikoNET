package httpapi

import (
	"context"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/web/operations"
)

// systemPlaylist is a playlist the server computes on request. Its ID is a
// plain word, which no stored playlist ID (32 hex digits) can equal. Each source files it
// under a category (Source.PlaylistCategories), which only chooses the folder artwork.
type systemPlaylist struct {
	id, name, description string
	// personal lists depend on the viewer and do not exist for a guest.
	personal bool
	// query selects song IDs from charts c in playlist order; a personal
	// query takes the viewer as $1.
	query string
}

// Only songs of the game catalog are listed, so the website and the game show
// the same songs.
const systemChart = playableChart + ` AND c.category_flags<>0`

// Names are English like the category titles; the website translates them by ID.
var systemPlaylists = []systemPlaylist{
	{"liked", "Liked Songs", "Songs you upvoted, newest first.", true,
		`SELECT c.id FROM chart_votes v JOIN charts c ON c.id=v.chart_id WHERE v.user_id=$1 AND v.value=1 AND ` + systemChart + `
 ORDER BY v.voted_at DESC,c.id LIMIT 500`},
	// A chart with several owners is here when the viewer follows any of them, as in the chart
	// list's following filter.
	{"following", "By Makers You Follow", "The 20 newest songs by the makers you follow.", true,
		`SELECT c.id FROM charts c WHERE ` + systemChart + ` AND c.owner_ids && ARRAY(SELECT f.followee_id FROM net.follows f WHERE f.follower_id=$1)
 ORDER BY c.published_at DESC,c.id LIMIT 20`},
	// Players before plays: one player's many plays do not carry a song.
	{"popular", "Popular This Week", "The 20 songs the most players played in the last 7 days.", false,
		`SELECT c.id FROM charts c JOIN (SELECT d.chart_id AS song_id,count(DISTINCT sc.user_id) AS players,count(*) AS plays FROM scores sc JOIN chart_difficulties d ON d.id=sc.difficulty_id WHERE sc.submitted_at>now()-interval '7 days' GROUP BY d.chart_id) played ON played.song_id=c.id
 WHERE ` + systemChart + ` ORDER BY played.players DESC,played.plays DESC,c.published_at DESC,c.id LIMIT 20`},
	{"acclaimed", "Recently Acclaimed", "The 20 most upvoted songs uploaded in the last 30 days.", false,
		`SELECT c.id FROM charts c WHERE ` + systemChart + ` AND c.published_at>now()-interval '30 days' AND ` + chartScoreSQL + `>0
 ORDER BY ` + chartScoreSQL + ` DESC,c.published_at DESC,c.id LIMIT 20`},
	// The date seeds the draw, so everyone gets the same ten songs until midnight in China.
	{"daily", "Daily Challenge", "Ten songs drawn at random every day.", false,
		`SELECT c.id FROM charts c WHERE ` + systemChart + `
 ORDER BY md5(c.id||to_char(now() AT TIME ZONE 'Asia/Shanghai','YYYYMMDD')),c.id LIMIT 10`},
}

func systemPlaylistByID(id string) *systemPlaylist {
	for i := range systemPlaylists {
		if systemPlaylists[i].id == id {
			return &systemPlaylists[i]
		}
	}
	return nil
}

func (p *systemPlaylist) chartIDs(ctx context.Context, db playlistQuerier, viewer string) ([]string, error) {
	args := []any{}
	if p.personal {
		args = append(args, viewer)
	}
	rows, e := db.Query(ctx, p.query, args...)
	if e != nil {
		return nil, e
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (p *systemPlaylist) playlist(src *Source, charts int) Playlist {
	category := src.playlistCategory(p.id)
	return Playlist{ID: p.id, Name: p.name, Description: p.description, Public: !p.personal, System: true,
		CategoryID: category.ID, Genre: category.Genre, ChartCount: charts}
}

// listSystemPlaylists returns the system playlists that currently have songs.
type listSystemPlaylistsResponse struct {
	Items []Playlist `json:"items"`
}

func (s *Server) listSystemPlaylists(ctx context.Context, _ *struct{}) (*operations.Answer[listSystemPlaylistsResponse], error) {
	viewer := s.viewer(operations.Request(ctx))
	items := []Playlist{}
	for i := range systemPlaylists {
		p := &systemPlaylists[i]
		if p.personal && viewer == "" {
			continue
		}
		ids, e := p.chartIDs(ctx, s.DB, viewer)
		if e != nil {
			return nil, e
		}
		if len(ids) > 0 {
			items = append(items, p.playlist(s.source(), len(ids)))
		}
	}
	return operations.With(listSystemPlaylistsResponse{items}), nil
}

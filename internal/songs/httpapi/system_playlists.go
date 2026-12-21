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
	id string
	// names by language, keyed as a chart's titleTranslations: the game shows the one of its
	// language. They are the website's own (playlists.system in web/src/kit/locales).
	names       map[string]string
	description string
	// personal lists depend on the viewer and do not exist for a guest.
	personal bool
	// query selects song IDs from charts c in playlist order; a personal
	// query takes the viewer as $1.
	query string
}

// Only songs of the game catalog are listed, so the website and the game show
// the same songs.
const systemChart = playableChart + ` AND c.category_flags<>0`

// The website names and describes them in the visitor's language by ID; description is English.
var systemPlaylists = []systemPlaylist{
	{"liked", map[string]string{"en": "Liked Songs", "ja": "高評価した曲", "ko": "내가 추천한 곡", "zh": "我赞过的"}, "Songs you upvoted, newest first.", true,
		`SELECT c.id FROM chart_votes v JOIN charts c ON c.id=v.chart_id WHERE v.user_id=$1 AND v.value=1 AND ` + systemChart + `
 ORDER BY v.voted_at DESC,c.id LIMIT 500`},
	// A chart with several owners is here when the viewer follows any of them, as in the chart
	// list's following filter.
	{"following", map[string]string{"en": "By Makers You Follow", "ja": "フォロー中の制作者の新譜面", "ko": "팔로우한 제작자의 곡", "zh": "关注谱师的新作"}, "The 20 newest songs by the makers you follow.", true,
		`SELECT c.id FROM charts c WHERE ` + systemChart + ` AND c.owner_ids && ARRAY(SELECT f.followee_id FROM net.follows f WHERE f.follower_id=$1)
 ORDER BY c.published_at DESC,c.id LIMIT 20`},
	// Players before plays: one player's many plays do not carry a song.
	{"popular", map[string]string{"en": "Popular This Week", "ja": "みんなが遊んでいる曲", "ko": "모두가 플레이하는 곡", "zh": "大家都在玩"}, "The 20 songs the most players played in the last 7 days.", false,
		`SELECT c.id FROM charts c JOIN (SELECT d.chart_id AS song_id,count(DISTINCT sc.user_id) AS players,count(*) AS plays FROM scores sc JOIN chart_difficulties d ON d.id=sc.difficulty_id WHERE sc.submitted_at>now()-interval '7 days' GROUP BY d.chart_id) played ON played.song_id=c.id
 WHERE ` + systemChart + ` ORDER BY played.players DESC,played.plays DESC,c.published_at DESC,c.id LIMIT 20`},
	{"acclaimed", map[string]string{"en": "Recently Acclaimed", "ja": "最近の高評価", "ko": "최근 호평", "zh": "近期好评"}, "The 20 most upvoted songs uploaded in the last 30 days.", false,
		`SELECT c.id FROM charts c WHERE ` + systemChart + ` AND c.published_at>now()-interval '30 days' AND ` + chartScoreSQL + `>0
 ORDER BY ` + chartScoreSQL + ` DESC,c.published_at DESC,c.id LIMIT 20`},
	// The date seeds the draw, so everyone gets the same ten songs until midnight in China.
	{"daily", map[string]string{"en": "Daily Challenge", "ja": "今日の課題", "ko": "오늘의 과제", "zh": "今日课题"}, "Ten songs drawn at random every day.", false,
		`SELECT c.id FROM charts c WHERE ` + systemChart + `
 ORDER BY md5(c.id||to_char(now() AT TIME ZONE 'Asia/Shanghai','YYYYMMDD')),c.id LIMIT 10`},
}

// name is the English one, for a reader that does not choose by language.
func (p *systemPlaylist) name() string { return p.names["en"] }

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
	return Playlist{ID: p.id, Name: p.name(), Description: p.description, Public: !p.personal, System: true,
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

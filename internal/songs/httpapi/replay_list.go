package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"ourtaiko.dev/net/internal/files"

	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// ReplayListing is one recorded play on the public replay list: the score, the song's title and
// the block's level, and who played it. GET /api/scores/{id}/replay gives its recording.
type ReplayListing struct {
	Score
	Title             string          `json:"title"`
	TitleTranslations json.RawMessage `json:"titleTranslations" values:"any" doc:"The title's translations, an object keyed by language."`
	Subtitle          string          `json:"subtitle"`
	Level             int             `json:"level" doc:"The played block's level."`
	Nickname          string          `json:"nickname" doc:"The player's public nickname."`
	AvatarPath        string          `json:"avatarPath" doc:"The player's avatar, a path under the distribution root (see GET /distribution/source); empty for none."`
}

const replayListPageSize = 20

var replayListOrders = map[string]string{
	"recent": "sc.submitted_at DESC,sc.id",
	"score":  "sc.score DESC,sc.submitted_at DESC,sc.id",
}

// listReplaysInput is GET /replays's.
type listReplaysInput struct {
	Sort       string `query:"sort" enum:"recent,score" default:"recent"`
	Course     string `query:"course" enum:"Easy,Normal,Hard,Oni,Edit" doc:"Narrow to one course."`
	CategoryID string "query:\"categoryId\" doc:\"Narrow to the songs of one of the source's categories (see `GET /sources/{source}/categories`).\""
	operations.Page
}

// listReplaysResponse is one page of recorded plays.
type listReplaysResponse struct {
	Items    []ReplayListing `json:"items"`
	Total    int             `json:"total"`
	Page     int             `json:"page"`
	PageSize int             `json:"pageSize" const:"20"`
	Sort     string          `json:"sort" enum:"recent,score" doc:"The order applied."`
}

// replayList is GET /api/replays, public like the leaderboards: the plays whose recording is
// kept, on the current files of published charts, so each can be played back over the chart as
// it is now (the game's ghost battle). sort is recent (default) or score; course narrows to one
// course and categoryId to the songs of one category (as the game catalog lists them); 20 a page.
func (s *Server) replayList(ctx context.Context, in *listReplaysInput) (*operations.Answer[listReplaysResponse], error) {
	sort, page, course := in.Sort, in.Page.Page, in.Course
	order := replayListOrders[sort]
	args := []any{}
	where := `sc.replay_data IS NOT NULL AND sc.is_latest AND ` + publishedChart
	if course != "" {
		args = append(args, course)
		where += fmt.Sprintf(` AND d.course=$%d`, len(args))
	}
	if id := in.CategoryID; id != "" {
		flag, ok := s.source().categoryFlag(id)
		if !ok {
			return nil, web.NewProblem(http.StatusBadRequest, "QUERY_INVALID", "分类不存在")
		}
		args = append(args, int(flag))
		where += fmt.Sprintf(` AND (c.category_flags & $%d::int)<>0`, len(args))
	}
	sql := `SELECT ` + scoreColumns + `,COALESCE(c.title,''),c.title_translations,COALESCE(c.subtitle,''),d.level,count(*) OVER()
	 FROM scores sc JOIN chart_difficulties d ON d.id=sc.difficulty_id JOIN charts c ON c.id=d.chart_id
	 WHERE ` + where + ` ORDER BY ` + order + fmt.Sprintf(` LIMIT %d OFFSET %d`, replayListPageSize, (page-1)*replayListPageSize)
	rows, err := s.DB.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []ReplayListing{}
	total := 0
	for rows.Next() {
		var v ReplayListing
		var translations []byte
		if err = rows.Scan(append(v.Score.fields(), &v.Title, &translations, &v.Subtitle, &v.Level, &total)...); err != nil {
			return nil, err
		}
		v.TitleTranslations = translations
		items = append(items, v)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if len(items) == 0 && page > 1 {
		// Past the last page: the count still says how many there are.
		if err = s.DB.QueryRow(ctx, `SELECT count(*) FROM scores sc JOIN chart_difficulties d ON d.id=sc.difficulty_id JOIN charts c ON c.id=d.chart_id WHERE `+where, args...).Scan(&total); err != nil {
			return nil, err
		}
	}
	ids := []string{}
	for _, item := range items {
		ids = append(ids, item.UserID)
	}
	profiles := s.publicProfiles(ctx, ids)
	for i := range items {
		p := profiles[items[i].UserID]
		items[i].Nickname, items[i].AvatarPath = p.Nickname, files.Path(p.AvatarURL)
	}
	return operations.With(listReplaysResponse{items, total, page, replayListPageSize, sort}), nil
}

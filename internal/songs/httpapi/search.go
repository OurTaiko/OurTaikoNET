package httpapi

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// chartScoreSQL is a chart's score: its upvotes. A 何意味 takes nothing off.
const chartScoreSQL = `COALESCE((SELECT upvotes FROM chart_stats WHERE chart_id=c.id),0)`

// gameSearch is the game's song picker: keyword, course and star level that
// hold for the same block (a course covers all its sides), optionally putting
// songs the player has not full-combo'd (unfc) or all-perfected (unperfect)
// yet first. A block's scores of replaced files count only while it has no
// current one. It finds what the catalog lists (playable songs in a category) and returns
// every match, without pagination.
func (s *Server) gameSearch(ctx context.Context, in *searchGameChartsInput) (*operations.Answer[searchGameChartsResponse], error) {
	q := strings.TrimSpace(in.Q)
	if len(q) > 200 {
		return nil, web.NewProblem(400, "QUERY_INVALID", "搜索内容过长")
	}
	course, level, order := in.Course, in.Level, in.Order
	if level == 0 {
		level = -1
	}
	// Only a game session personalizes the order; guests keep the default.
	userID := ""
	if order == "unfc" || order == "unperfect" {
		if u, e := s.current(operations.Request(ctx)); e == nil {
			userID = u.User.ID
		} else if !errors.Is(e, pgx.ErrNoRows) {
			return nil, e
		}
	}
	const matching = `SELECT 1 FROM chart_difficulties d WHERE d.chart_id=c.id AND ($3='' OR d.course=$3) AND ($4::int=-1 OR d.level=$4)`
	rows, e := s.DB.Query(ctx, chartSelect+` WHERE `+playableChart+` AND c.category_flags<>0 AND `+keywordClause("$1", "$2")+` AND EXISTS(`+matching+`)
	 ORDER BY ($5::text<>'' AND EXISTS(`+matching+`
	 AND NOT EXISTS(SELECT 1 FROM scores sc WHERE sc.user_id=$5 AND sc.difficulty_id=d.id
	 AND (sc.is_latest OR NOT EXISTS(SELECT 1 FROM scores cur WHERE cur.user_id=$5 AND cur.difficulty_id=d.id AND cur.is_latest))
	 AND sc.bad=0 AND (sc.good>0 OR sc.ok>0) AND ($6::text='unfc' OR sc.ok=0)))) DESC, c.published_at DESC,c.id DESC`,
		q, keywordNumber(q), course, level, userID, order)
	if e != nil {
		return nil, e
	}
	items, e := s.readCharts(rows)
	if e != nil {
		return nil, e
	}
	s.chartNames(ctx, items)
	return operations.With(searchGameChartsResponse{items, len(items)}), nil
}

type searchGameChartsInput struct {
	Q      string `query:"q" maxLength:"200" doc:"Keyword; surrounding white space is ignored. At most 200 bytes. Empty matches every song."`
	Course string `query:"course" enum:"Easy,Normal,Hard,Oni,Edit" doc:"Only songs that have a block of this course."`
	Level  int    `query:"level" minimum:"1" maximum:"10" doc:"Only songs that have a block with this many stars."`
	Order  string `query:"order" enum:"default,unfc,unperfect" default:"default"`
}

type searchGameChartsResponse struct {
	Items []Chart `json:"items"`
	Total int     `json:"total" doc:"The number of items."`
}

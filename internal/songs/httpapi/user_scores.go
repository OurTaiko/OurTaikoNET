package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// UserScore is one row of a player's public score list: a play, the song's title and the
// block's level. In the best view it also carries the best clear status among the plays it
// stands for and how many there were.
type UserScore struct {
	Score
	Title             string          `json:"title" doc:"The song's title."`
	TitleTranslations json.RawMessage `json:"titleTranslations" values:"any" doc:"The title's translations, an object keyed by language."`
	Level             int             `json:"level" doc:"The played block's level."`
	BestClearStatus   *int            "json:\"bestClearStatus,omitempty\" doc:\"Only with `view=best`; the best clear status among the plays the row stands for.\""
	PlayCount         *int            "json:\"playCount,omitempty\" doc:\"Only with `view=best`; how many plays the row stands for.\""
}

const userScorePageSize = 50

// The plays of one user on published charts, with the block and title; $1 is the user.
const userPlays = `SELECT sc.id,sc.user_id,d.chart_id,sc.difficulty_id,d.course,d.side,sc.good,sc.ok,sc.bad,sc.score,sc.drumroll,sc.max_combo,sc.clear_status,sc.is_latest,sc.submitted_at,sc.adlib,sc.mines,sc.replay_data IS NOT NULL AS has_replay,sc.score_rank,sc.match_id IS NOT NULL AS two_player,sc.match_remote AS remote,` + replayPlayable + ` AS replay_playable,
 c.title,c.title_translations,d.level
 FROM scores sc JOIN chart_difficulties d ON d.id=sc.difficulty_id JOIN charts c ON c.id=d.chart_id
 WHERE sc.user_id=$1 AND ` + publishedChart

var userScoreOrders = map[string]string{
	"recent": "submitted_at DESC,id",
	"score":  "score DESC,submitted_at DESC,id",
	"level":  "level DESC,score DESC,id",
}

// listUserScoresInput is GET /users/{id}/scores's.
type listUserScoresInput struct {
	ID           string "path:\"id\" doc:\"Player ID (32 lowercase hex digits).\""
	View         string `query:"view" enum:"best,all" default:"best"`
	Sort         string "query:\"sort\" enum:\"recent,score,level\" doc:\"Default `level` for `view=best`, `recent` for `view=all`.\""
	Course       string `query:"course" enum:"Easy,Normal,Hard,Oni,Edit" doc:"Narrow to one course."`
	DifficultyID int64  `query:"difficultyId" minimum:"1" doc:"Narrow to one chart block."`
	TwoPlayer    string "query:\"twoPlayer\" enum:\"true,false\" doc:\"`true`: only plays that are one of a two-player play, on one machine or on two; `false`: only the others. With `view=best` the best of those.\""
	operations.Page
}

// listUserScoresResponse is one page of a player's scores.
type listUserScoresResponse struct {
	Items    []UserScore `json:"items"`
	Total    int         `json:"total"`
	Page     int         `json:"page"`
	PageSize int         `json:"pageSize" const:"50"`
	View     string      `json:"view" enum:"best,all" doc:"The view applied."`
	Sort     string      `json:"sort" enum:"recent,score,level" doc:"The order applied."`
}

// userScores is GET /api/users/{id}/scores, public like the leaderboards. view=best (the
// default) gives one row per chart block: the highest score among the plays of the song's
// current files, or of replaced files while the block has none of the current ones, with the
// best clear status of those plays and their count. view=all gives every play. sort is
// recent, score or level (default level for best, recent for all); course narrows to one
// course, difficultyId to one block (a play's page lists the player's others of it) and
// twoPlayer to two-player plays or the others; 50 rows a page.
func (s *Server) userScores(ctx context.Context, in *listUserScoresInput) (*operations.Answer[listUserScoresResponse], error) {
	id := in.ID
	if !account.ValidSubject(id) {
		return nil, web.NewProblem(http.StatusNotFound, "USER_NOT_FOUND", "用户不存在")
	}
	view, sort, course, difficulty, page := in.View, in.Sort, in.Course, in.DifficultyID, in.Page.Page
	if sort == "" {
		sort = map[string]string{"best": "level", "all": "recent"}[view]
	}
	order := userScoreOrders[sort]
	args := []any{id}
	plays := userPlays
	if course != "" {
		args = append(args, course)
		plays += fmt.Sprintf(` AND d.course=$%d`, len(args))
	}
	if difficulty != 0 {
		args = append(args, difficulty)
		plays += fmt.Sprintf(` AND d.id=$%d`, len(args))
	}
	if in.TwoPlayer != "" {
		args = append(args, in.TwoPlayer == "true")
		plays += fmt.Sprintf(` AND (sc.match_id IS NOT NULL)=$%d`, len(args))
	}
	columns := `id,user_id,chart_id,difficulty_id,course,side,good,ok,bad,score,drumroll,max_combo,clear_status,is_latest,submitted_at,adlib,mines,has_replay,score_rank,two_player,remote,replay_playable,title,title_translations,level`
	var sql string
	if view == "all" {
		sql = `SELECT ` + columns + `,NULL::int,NULL::int,count(*) OVER() FROM (` + plays + `) p`
	} else {
		sql = `WITH plays AS (SELECT p.*,bool_or(p.is_latest) OVER (PARTITION BY p.difficulty_id) AS has_latest FROM (` + plays + `) p),
 considered AS (SELECT * FROM plays WHERE is_latest OR NOT has_latest),
 best AS (SELECT DISTINCT ON (difficulty_id) *,max(clear_status) OVER (PARTITION BY difficulty_id) AS best_clear,count(*) OVER (PARTITION BY difficulty_id) AS play_count
  FROM considered ORDER BY difficulty_id,score DESC,submitted_at,id)
 SELECT ` + columns + `,best_clear::int,play_count::int,count(*) OVER() FROM best`
	}
	sql += ` ORDER BY ` + order + fmt.Sprintf(` LIMIT %d OFFSET %d`, userScorePageSize, (page-1)*userScorePageSize)
	rows, err := s.DB.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []UserScore{}
	total := 0
	for rows.Next() {
		var v UserScore
		var translations []byte
		if err = rows.Scan(&v.ID, &v.UserID, &v.SongID, &v.DifficultyID, &v.Course, &v.Side, &v.Good, &v.OK, &v.Bad, &v.Score.Score, &v.Drumroll, &v.MaxCombo, &v.ClearStatus, &v.IsLatest, &v.SubmittedAt, &v.AdLib, &v.Mines, &v.HasReplay, &v.ScoreRank, &v.TwoPlayer, &v.Remote, &v.ReplayPlayable,
			&v.Title, &translations, &v.Level, &v.BestClearStatus, &v.PlayCount, &total); err != nil {
			return nil, err
		}
		v.TitleTranslations = translations
		items = append(items, v)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(items) == 0 && page > 1 {
		// Past the last page: the count still says how many there are.
		count := `count(*)`
		if view == "best" {
			count = `count(DISTINCT difficulty_id)`
		}
		if err = s.DB.QueryRow(ctx, `SELECT `+count+` FROM (`+plays+`) p`, args...).Scan(&total); err != nil {
			return nil, err
		}
	}
	return operations.With(listUserScoresResponse{items, total, page, userScorePageSize, view, sort}), nil
}

package httpapi

import (
	"context"
	"errors"
	"net/http"

	"ourtaiko.dev/net/internal/files"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// A chart's leaderboard, as on Fanmade: each block (course and side) ranks on
// its own, each player once with their best current play (R024's open questions
// settled the Fanmade way: slots apart, is_latest only).
type LeaderboardEntry struct {
	Score
	Nickname   string `json:"nickname" doc:"The player's public nickname; empty when unknown."`
	AvatarPath string `json:"avatarPath" doc:"The player's avatar, a path under the distribution root (see GET /distribution/source); empty for none."`
	Rank       int64  `json:"rank" doc:"Place on the block's leaderboard, from 1; equal scores share a rank."`
}

type getChartLeaderboardResponse struct {
	SongID string `json:"songId" doc:"The chart's ID."`
	// The ranked block; each block of a song has its own leaderboard.
	DifficultyID int64              `json:"difficultyId" doc:"The ranked block."`
	Course       string             `json:"course" enum:"Easy,Normal,Hard,Oni,Edit"`
	Side         string             `json:"side" enum:"single,p1,p2"`
	Items        []LeaderboardEntry `json:"items"`
	Total        int                `json:"total" doc:"How many players the leaderboard has."`
	Page         int                `json:"page"`
	PageSize     int                `json:"pageSize" const:"20"`
}

// getChartLeaderboardInput is GET /charts/{id}/leaderboard's.
type getChartLeaderboardInput struct {
	ChartRef
	DifficultyID int64 `query:"difficultyId" minimum:"1" doc:"The block to rank; one of the chart's own blocks. Without it, the hardest: Oni, then Edit, down to Easy."`
	operations.Page
}

func (s *Server) leaderboard(ctx context.Context, in *getChartLeaderboardInput) (*operations.Answer[getChartLeaderboardResponse], error) {
	id, page, difficulty := in.ID, in.Page.Page, in.DifficultyID
	if !validID(id) {
		return nil, errChartGone
	}
	// One snapshot keeps the chart, count, ranks and page consistent.
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	result := getChartLeaderboardResponse{Page: page, PageSize: 20, Items: []LeaderboardEntry{}}
	err = tx.QueryRow(ctx, `SELECT id FROM charts c WHERE c.id=$1 AND `+publishedChart, id).Scan(&result.SongID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errChartGone
	}
	if err != nil {
		return nil, err
	}
	// Without a block, the hardest one: Oni, then Edit, down to Easy.
	err = tx.QueryRow(ctx, `SELECT d.id,d.course,d.side FROM chart_difficulties d WHERE d.chart_id=$1 AND ($2=0 OR d.id=$2)
	 ORDER BY array_position(ARRAY['Oni','Edit','Hard','Normal','Easy'],d.course),array_position(ARRAY['single','p1','p2'],d.side) LIMIT 1`, result.SongID, difficulty).
		Scan(&result.DifficultyID, &result.Course, &result.Side)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, web.NewProblem(http.StatusNotFound, "DIFFICULTY_NOT_FOUND", "谱面没有这个难度")
	}
	if err != nil {
		return nil, err
	}
	// Scores of replaced files are kept but no longer ranked.
	err = tx.QueryRow(ctx, `SELECT count(DISTINCT user_id) FROM scores WHERE difficulty_id=$1 AND is_latest`, result.DifficultyID).Scan(&result.Total)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `WITH best AS (
	 SELECT DISTINCT ON (user_id) * FROM scores
	 WHERE difficulty_id=$1 AND is_latest
	 ORDER BY user_id,score DESC,submitted_at,id
	), ranked AS (
	 SELECT best.*,rank() OVER (ORDER BY score DESC) AS place FROM best
	)
	SELECT `+scoreColumns+`,sc.place
	FROM ranked sc JOIN chart_difficulties d ON d.id=sc.difficulty_id
	ORDER BY sc.score DESC,sc.submitted_at,sc.id LIMIT $2 OFFSET $3`, result.DifficultyID, result.PageSize, (page-1)*result.PageSize)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var v LeaderboardEntry
		if err = rows.Scan(append(v.Score.fields(), &v.Rank)...); err != nil {
			rows.Close()
			return nil, err
		}
		result.Items = append(result.Items, v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	ids := []string{}
	for _, entry := range result.Items {
		ids = append(ids, entry.UserID)
	}
	profiles := s.publicProfiles(ctx, ids)
	for i := range result.Items {
		p := profiles[result.Items[i].UserID]
		result.Items[i].Nickname, result.Items[i].AvatarPath = p.Nickname, files.Path(p.AvatarURL)
	}
	return operations.With(result), nil
}

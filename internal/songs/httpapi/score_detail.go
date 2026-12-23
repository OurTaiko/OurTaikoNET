package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/files"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// scoreNeighbors is how many leaderboard rows are given on each side of a score.
const scoreNeighbors = 2

// ScoreChart is what a score's page says of the song before it has read the chart itself,
// and what a link card of the page says (internal/site/head.go).
type ScoreChart struct {
	ID                   string          `json:"id"`
	Title                string          `json:"title"`
	Subtitle             string          `json:"subtitle"`
	TitleTranslations    json.RawMessage `json:"titleTranslations" values:"any" doc:"The title's translations, an object keyed by language."`
	SubtitleTranslations json.RawMessage "json:\"subtitleTranslations\" values:\"any\" doc:\"The subtitle's translations, as `titleTranslations`.\""
	SongCoverPath        string          `json:"songCoverPath,omitempty" doc:"The song's cover, a path under the distribution root (see GET /distribution/source); left out when there is none."`
	// The played block's level.
	Level int `json:"level" doc:"The played block's level."`
}

type ScorePlayer struct {
	ID         string `json:"id"`
	Nickname   string `json:"nickname"`
	AvatarPath string `json:"avatarPath" doc:"Path under the distribution root (see GET /distribution/source); empty for none."`
}

// getScoreResponse is one play with where it stands: GET /api/scores/{id}.
type getScoreResponse struct {
	Score  Score       `json:"score"`
	Player ScorePlayer `json:"player"`
	Chart  ScoreChart  `json:"chart"`
	// Seat and Partner are of a two-player play on one machine (score_match.go); null for any
	// other. Partner is null too while the other player's score has not arrived, or is gone.
	Seat    *int          `json:"seat" nullable:"true" minimum:"1" maximum:"2" doc:"The player's seat in a two-player play on one machine, 1 (1P) or 2 (2P); null for any other play."`
	Partner *ScorePartner `json:"partner" null:"true" doc:"The other player's score of a two-player play; null for any other play, and while that score has not arrived or is gone."`
	// The play options of the recording (speed in tenths, inverse, display, random), without
	// the notes ランダム flipped; null for a play without a version 2 recording.
	Options json.RawMessage "json:\"options\" schema:\"ReplayOptions\" null:\"true\" doc:\"The recording's play options without `flipped`; null for a play without a version 2 recording.\""
	// Rank is the play's place on its block's leaderboard, as the leaderboard gives it; null
	// for a play that is not on it: one of replaced files, or not the player's best.
	Rank *int64 `json:"rank" nullable:"true" doc:"The play's place on its block's leaderboard; null for a play that is not on it (of replaced files, or not the player's best)."`
	// Players is how many the block's leaderboard has.
	Players int `json:"players" doc:"How many players the block's leaderboard has."`
	// PersonalBest: this is the play the leaderboard shows of the player. BestScoreID is that
	// play, null while the player has none on the song's current files.
	PersonalBest bool    `json:"personalBest" doc:"This is the play the leaderboard shows of the player."`
	BestScoreID  *string `json:"bestScoreId" nullable:"true" doc:"The play the leaderboard shows of the player; null while they have none on the song's current files."`
	// PlayCount is the player's plays of the block, those of replaced files too.
	PlayCount int `json:"playCount" doc:"The player's plays of the block, those of replaced files too."`
	// Neighbors are the leaderboard's rows around the play, itself among them, in order;
	// empty when Rank is null.
	Neighbors []LeaderboardEntry "json:\"neighbors\" doc:\"The leaderboard's rows around the play (up to two on each side), itself among them, in order; empty when `rank` is null.\""
}

// ScoreRef is a route's play: path parameter id.
type ScoreRef struct {
	ID string `path:"id" doc:"Score ID."`
}

// scoreDetailOf is GET /api/scores/{id}, public like the leaderboards: a play on a published
// chart, the player, the song, and the play's place among the block's best plays. The ranks
// follow the leaderboard's rules: plays of the song's current files, each player's best.
func (s *Server) scoreDetailOf(ctx context.Context, in *ScoreRef) (*operations.Answer[getScoreResponse], error) {
	id := in.ID
	// One snapshot keeps the play, its rank and its neighbours consistent.
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	result := getScoreResponse{Neighbors: []LeaderboardEntry{}}
	var coverKey string
	var titles, subtitles []byte
	row := tx.QueryRow(ctx, `SELECT `+scoreColumns+`,
 (sc.replay_data->'options')-'flipped',c.title,c.subtitle,c.title_translations,c.subtitle_translations,
 COALESCE((SELECT storage_key FROM chart_resources WHERE id=c.cover_file),''),d.level,sc.match_seat
 FROM scores sc JOIN chart_difficulties d ON d.id=sc.difficulty_id JOIN charts c ON c.id=d.chart_id
 WHERE sc.id=$1 AND `+publishedChart, id)
	err = row.Scan(append(result.Score.fields(), &result.Options, &result.Chart.Title, &result.Chart.Subtitle, &titles, &subtitles, &coverKey, &result.Chart.Level, &result.Seat)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, web.NewProblem(http.StatusNotFound, "SCORE_NOT_FOUND", "成绩不存在或已删除")
	}
	if err != nil {
		return nil, err
	}
	score := &result.Score
	result.Chart.ID, result.Chart.TitleTranslations, result.Chart.SubtitleTranslations = score.SongID, titles, subtitles
	result.Chart.SongCoverPath = s.filePath(coverKey)
	if result.Options == nil {
		result.Options = json.RawMessage("null")
	}
	err = tx.QueryRow(ctx, `SELECT (SELECT count(DISTINCT user_id) FROM scores WHERE difficulty_id=$1 AND is_latest),
 (SELECT count(*) FROM scores WHERE difficulty_id=$1 AND user_id=$2),
 (SELECT id FROM scores WHERE difficulty_id=$1 AND user_id=$2 AND is_latest ORDER BY score DESC,submitted_at,id LIMIT 1)`,
		score.DifficultyID, score.UserID).Scan(&result.Players, &result.PlayCount, &result.BestScoreID)
	if err != nil {
		return nil, err
	}
	result.PersonalBest = result.BestScoreID != nil && *result.BestScoreID == score.ID
	if result.PersonalBest {
		// The leaderboard's own order and ranks, cut to the rows around this play.
		rows, err := tx.Query(ctx, `WITH best AS (
	 SELECT DISTINCT ON (user_id) * FROM scores
	 WHERE difficulty_id=$1 AND is_latest
	 ORDER BY user_id,score DESC,submitted_at,id
	), ranked AS (
	 SELECT best.*,rank() OVER (ORDER BY score DESC) AS place,row_number() OVER (ORDER BY score DESC,submitted_at,id) AS position FROM best
	)
	SELECT `+scoreColumns+`,sc.place
	FROM ranked sc JOIN chart_difficulties d ON d.id=sc.difficulty_id JOIN ranked me ON me.id=$2
	WHERE sc.position BETWEEN me.position-$3 AND me.position+$3
	ORDER BY sc.position`, score.DifficultyID, score.ID, scoreNeighbors)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var v LeaderboardEntry
			if err = rows.Scan(append(v.Score.fields(), &v.Rank)...); err != nil {
				rows.Close()
				return nil, err
			}
			if v.ID == score.ID {
				rank := v.Rank
				result.Rank = &rank
			}
			result.Neighbors = append(result.Neighbors, v)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	if score.TwoPlayer {
		if result.Partner, err = scorePartner(ctx, tx, score.ID); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	ids := []string{score.UserID}
	if result.Partner != nil {
		ids = append(ids, result.Partner.Score.UserID)
	}
	for _, entry := range result.Neighbors {
		ids = append(ids, entry.UserID)
	}
	profiles := s.publicProfiles(ctx, ids)
	for i := range result.Neighbors {
		p := profiles[result.Neighbors[i].UserID]
		result.Neighbors[i].Nickname, result.Neighbors[i].AvatarPath = p.Nickname, files.Path(p.AvatarURL)
	}
	result.Player = scorePlayer(score.UserID, profiles[score.UserID])
	if partner := result.Partner; partner != nil {
		partner.Player = scorePlayer(partner.Score.UserID, profiles[partner.Score.UserID])
	}
	return operations.With(result), nil
}

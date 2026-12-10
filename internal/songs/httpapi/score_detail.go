package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/files"
	"ourtaiko.dev/net/internal/web"
)

// scoreNeighbors is how many leaderboard rows are given on each side of a score.
const scoreNeighbors = 2

// scoreChart is what a score's page says of the song before it has read the chart itself,
// and what a link card of the page says (internal/site/head.go).
type scoreChart struct {
	ID                   string          `json:"id"`
	Title                string          `json:"title"`
	Subtitle             string          `json:"subtitle"`
	TitleTranslations    json.RawMessage `json:"titleTranslations"`
	SubtitleTranslations json.RawMessage `json:"subtitleTranslations"`
	SongCoverPath        string          `json:"songCoverPath,omitempty"`
	// The played block's level.
	Level int `json:"level"`
}

type scorePlayer struct {
	ID         string `json:"id"`
	Nickname   string `json:"nickname"`
	AvatarPath string `json:"avatarPath"`
}

// scoreDetail is one play with where it stands: GET /api/scores/{id}.
type scoreDetail struct {
	Score  Score       `json:"score"`
	Player scorePlayer `json:"player"`
	Chart  scoreChart  `json:"chart"`
	// The play options of the recording (speed in tenths, inverse, display, random), without
	// the notes ランダム flipped; null for a play without a version 2 recording.
	Options json.RawMessage `json:"options"`
	// Rank is the play's place on its block's leaderboard, as the leaderboard gives it; null
	// for a play that is not on it: one of replaced files, or not the player's best.
	Rank *int64 `json:"rank"`
	// Players is how many the block's leaderboard has.
	Players int `json:"players"`
	// PersonalBest: this is the play the leaderboard shows of the player. BestScoreID is that
	// play, null while the player has none on the song's current files.
	PersonalBest bool    `json:"personalBest"`
	BestScoreID  *string `json:"bestScoreId"`
	// PlayCount is the player's plays of the block, those of replaced files too.
	PlayCount int `json:"playCount"`
	// Neighbors are the leaderboard's rows around the play, itself among them, in order;
	// empty when Rank is null.
	Neighbors []leaderboardEntry `json:"neighbors"`
}

// scoreDetailOf is GET /api/scores/{id}, public like the leaderboards: a play on a published
// chart, the player, the song, and the play's place among the block's best plays. The ranks
// follow the leaderboard's rules: plays of the song's current files, each player's best.
func (s *Server) scoreDetailOf(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	// One snapshot keeps the play, its rank and its neighbours consistent.
	tx, err := s.DB.BeginTx(r.Context(), pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	result := scoreDetail{Neighbors: []leaderboardEntry{}}
	var coverKey string
	var titles, subtitles []byte
	row := tx.QueryRow(r.Context(), `SELECT `+scoreColumns+`,
 (sc.replay_data->'options')-'flipped',c.title,c.subtitle,c.title_translations,c.subtitle_translations,
 COALESCE((SELECT storage_key FROM chart_resources WHERE id=c.cover_file),''),d.level
 FROM scores sc JOIN chart_difficulties d ON d.id=sc.difficulty_id JOIN charts c ON c.id=d.chart_id
 WHERE sc.id=$1 AND `+publishedChart, id)
	err = row.Scan(append(result.Score.fields(), &result.Options, &result.Chart.Title, &result.Chart.Subtitle, &titles, &subtitles, &coverKey, &result.Chart.Level)...)
	if errors.Is(err, pgx.ErrNoRows) {
		problem(w, 404, "SCORE_NOT_FOUND", "成绩不存在或已删除")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	score := &result.Score
	result.Chart.ID, result.Chart.TitleTranslations, result.Chart.SubtitleTranslations = score.SongID, titles, subtitles
	result.Chart.SongCoverPath = s.filePath(coverKey)
	if result.Options == nil {
		result.Options = json.RawMessage("null")
	}
	err = tx.QueryRow(r.Context(), `SELECT (SELECT count(DISTINCT user_id) FROM scores WHERE difficulty_id=$1 AND is_latest),
 (SELECT count(*) FROM scores WHERE difficulty_id=$1 AND user_id=$2),
 (SELECT id FROM scores WHERE difficulty_id=$1 AND user_id=$2 AND is_latest ORDER BY score DESC,submitted_at,id LIMIT 1)`,
		score.DifficultyID, score.UserID).Scan(&result.Players, &result.PlayCount, &result.BestScoreID)
	if err != nil {
		internal(w, err)
		return
	}
	result.PersonalBest = result.BestScoreID != nil && *result.BestScoreID == score.ID
	if result.PersonalBest {
		// The leaderboard's own order and ranks, cut to the rows around this play.
		rows, err := tx.Query(r.Context(), `WITH best AS (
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
			internal(w, err)
			return
		}
		for rows.Next() {
			var v leaderboardEntry
			if err = rows.Scan(append(v.Score.fields(), &v.Rank)...); err != nil {
				rows.Close()
				internal(w, err)
				return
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
			internal(w, err)
			return
		}
	}
	if err = tx.Commit(r.Context()); err != nil {
		internal(w, err)
		return
	}
	ids := []string{score.UserID}
	for _, entry := range result.Neighbors {
		ids = append(ids, entry.UserID)
	}
	profiles := s.publicProfiles(r.Context(), ids)
	for i := range result.Neighbors {
		p := profiles[result.Neighbors[i].UserID]
		result.Neighbors[i].Nickname, result.Neighbors[i].AvatarPath = p.Nickname, files.Path(p.AvatarURL)
	}
	p := profiles[score.UserID]
	result.Player = scorePlayer{ID: score.UserID, Nickname: p.Nickname, AvatarPath: files.Path(p.AvatarURL)}
	web.Respond(w, 200, result)
}

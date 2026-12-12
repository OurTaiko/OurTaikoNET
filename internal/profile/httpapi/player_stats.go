package httpapi

import (
	"context"
	"log"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/web/operations"
)

// Crowns counts chart blocks by the best clear a player reached on them: each block once, and
// one played all good is also among the full combos and the cleared.
type Crowns struct {
	Blocks    int `json:"blocks" doc:"Difficulties played."`
	Cleared   int `json:"cleared"`
	FullCombo int `json:"fullCombo"`
	AllGood   int `json:"allGood"`
}

func (c *Crowns) add(o Crowns) {
	c.Blocks += o.Blocks
	c.Cleared += o.Cleared
	c.FullCombo += o.FullCombo
	c.AllGood += o.AllGood
}

// PlayerStats sums up a player's plays on every source: how many, the blocks played by their
// best clear, the same for each star level (hardest first, only levels with a play), and the
// plays of each of the last statsDays days (UTC, oldest first, days without a play included).
type PlayerStats struct {
	Plays int `json:"plays" doc:"Plays on published charts, all sources."`
	Crowns
	Levels  []LevelStats  `json:"levels" doc:"The same counts for each star level with a play, hardest first."`
	Days    []DayStats    `json:"days" doc:"The plays of each of the last 30 days (UTC), oldest first, days without a play included."`
	Sources []SourceStats `json:"sources"`
}

type LevelStats struct {
	Level int `json:"level" doc:"The star level."`
	Crowns
}

type DayStats struct {
	Date  string `json:"date" format:"date" doc:"The day (UTC)."`
	Plays int    `json:"plays"`
}

// SourceStats is one source's part; Error is set when it could not be read, and it is then
// left out of the sums.
type SourceStats struct {
	ID    string `json:"id" doc:"The source's ID."`
	Plays int    `json:"plays"`
	Crowns
	Error string "json:\"error,omitempty\" doc:\"Present (`unreadable`) when the source could not be read; it is then left out of the sums.\""
}

const statsDays = 30

type sourceStats struct {
	plays  int
	levels map[int]Crowns
	days   map[string]int
}

// sourceStats reads one source's part. The blocks follow the rules of the best view of the
// score lists (plays): plays on published charts, of a block's current files, or of replaced
// files while it has none of the current ones.
func (s *Server) sourceStats(ctx context.Context, source Source, user string, since time.Time) (sourceStats, error) {
	schema := pgx.Identifier{source.ID}.Sanitize()
	stats := sourceStats{levels: map[int]Crowns{}, days: map[string]int{}}
	rows, err := s.DB.Query(ctx, `
WITH plays AS (SELECT sc.difficulty_id,d.level,sc.clear_status,sc.is_latest,sc.submitted_at,bool_or(sc.is_latest) OVER (PARTITION BY sc.difficulty_id) AS has_latest
  FROM net.scores sc JOIN `+schema+`.chart_difficulties d ON d.id=sc.difficulty_id JOIN `+schema+`.charts c ON c.id=d.chart_id
  WHERE sc.source=$2 AND sc.user_id=$1 AND c.status='published'),
 best AS (SELECT difficulty_id,level,max(clear_status) AS clear FROM plays WHERE is_latest OR NOT has_latest GROUP BY difficulty_id,level)
SELECT 'level',level::text,count(*)::int,(count(*) FILTER (WHERE clear>=1))::int,(count(*) FILTER (WHERE clear>=2))::int,(count(*) FILTER (WHERE clear>=3))::int FROM best GROUP BY level
UNION ALL SELECT 'day',to_char(submitted_at AT TIME ZONE 'UTC','YYYY-MM-DD'),count(*)::int,0,0,0 FROM plays WHERE submitted_at>=$3 GROUP BY 2
UNION ALL SELECT 'plays','',count(*)::int,0,0,0 FROM plays`, user, source.ID, since)
	if err != nil {
		return stats, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, key string
		var c Crowns
		if err = rows.Scan(&kind, &key, &c.Blocks, &c.Cleared, &c.FullCombo, &c.AllGood); err != nil {
			return stats, err
		}
		switch kind {
		case "level":
			level, _ := strconv.Atoi(key)
			stats.levels[level] = c
		case "day":
			stats.days[key] = c.Blocks
		default:
			stats.plays = c.Blocks
		}
	}
	return stats, rows.Err()
}

// playerStats is GET /api/users/{id}/stats, public like the score lists. A source that cannot
// be read is reported in sources[].error while the others still count.
func (s *Server) playerStats(ctx context.Context, in *PlayerRef) (*operations.Answer[PlayerStats], error) {
	id := in.ID
	if !account.ValidSubject(id) {
		return nil, errNoUser
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	since := today.AddDate(0, 0, 1-statsDays)
	result := PlayerStats{Levels: []LevelStats{}, Sources: []SourceStats{}}
	levels := map[int]Crowns{}
	days := map[string]int{}
	for _, source := range s.Config.Sources {
		part := SourceStats{ID: source.ID}
		stats, err := s.sourceStats(ctx, source, id, since)
		if err != nil {
			log.Printf("stats of %s on %s: %v", id, source.ID, err)
			part.Error = "unreadable"
			result.Sources = append(result.Sources, part)
			continue
		}
		part.Plays = stats.plays
		for level, crowns := range stats.levels {
			part.Crowns.add(crowns)
			sum := levels[level]
			sum.add(crowns)
			levels[level] = sum
		}
		for day, plays := range stats.days {
			days[day] += plays
		}
		result.Plays += part.Plays
		result.Crowns.add(part.Crowns)
		result.Sources = append(result.Sources, part)
	}
	for level, crowns := range levels {
		result.Levels = append(result.Levels, LevelStats{Level: level, Crowns: crowns})
	}
	sort.Slice(result.Levels, func(i, j int) bool { return result.Levels[i].Level > result.Levels[j].Level })
	for day := since; !day.After(today); day = day.AddDate(0, 0, 1) {
		date := day.Format("2006-01-02")
		result.Days = append(result.Days, DayStats{Date: date, Plays: days[date]})
	}
	return operations.With(result), nil
}

func init() {
	operations.Describe(SourceScore{}, "One row of a player's list: a play (or, in the best view, the best play of a chart difficulty), with the song's title, the difficulty's level and the source it was played on.")
	operations.Describe(SourceStats{}, "One source's part of the sums.")
	operations.Describe(Crowns{}, "Chart difficulties counted by the best clear reached on them: each once, and one played all good is also among the full combos and the cleared.")
	operations.Describe(ReportBlock{}, "A chart difficulty a player played in a report's period.")
	operations.Describe(SourceStatus{}, "A selected source and how its part went.")
}

// playOperations declares a player's plays over all sources: their scores, statistics and
// reports.
func (s *Server) playOperations(api huma.API) {
	operations.Register(api, huma.Operation{
		OperationID: "listUserScoresSite",
		Method:      http.MethodGet,
		Path:        "/users/{id}/scores",
		Tags:        []string{"Players"},
		Summary:     "List a player's scores across sources",
		Description: "The player's plays on published charts of every source (or one, with `source`) in one list, 50 rows a page. `view=best` gives one row per chart difficulty: the highest score among the plays of the song's current files (or of replaced files while the difficulty has none of the current ones), with the best clear status and the count of those plays. `view=all` gives every play. A source that cannot be read is reported in `sources[].error` while the others still show. An ID that no player has answers an empty list.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "One page of the player's scores"},
			"400": operations.Problem("`QUERY_INVALID` (`view`, `sort`, `course`, `source` or `page` invalid)"),
			"404": operations.Problem("`USER_NOT_FOUND` (malformed ID)"),
		},
	}, s.userScores)
	operations.Register(api, huma.Operation{
		OperationID: "getUserStats",
		Method:      http.MethodGet,
		Path:        "/users/{id}/stats",
		Tags:        []string{"Players"},
		Summary:     "Get a player's play statistics",
		Description: "Sums up the player's plays on every source: how many, the chart difficulties played counted by the best clear reached on them, the same for each star level, and the plays of each of the last 30 days (UTC). The difficulties follow the rules of the best view of the score list. A source that cannot be read is reported in `sources[].error` and left out of the sums.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "The player's statistics"},
			"404": operations.Problem("`USER_NOT_FOUND` (malformed ID)"),
		},
	}, s.playerStats)
	operations.Register(api, huma.Operation{
		OperationID: "getUserReport",
		Method:      http.MethodGet,
		Path:        "/users/{id}/report",
		Tags:        []string{"Players"},
		Summary:     "Get a player's monthly or yearly report",
		Description: "The player's calendar month or year (UTC) on every source: the plays of the period, the days with a play, the chart difficulties played counted by the best clear reached within the period, and the five difficulties played most. Plays on published charts count, whichever files they were of. A source that cannot be read is reported in `sources[].error` and left out of the sums.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "The player's report of the period"},
			"400": operations.Problem("`QUERY_INVALID` (`period` missing or not `YYYY` / `YYYY-MM`)"),
			"404": operations.Problem("`USER_NOT_FOUND` (malformed ID)"),
		},
	}, s.playerReport)
}

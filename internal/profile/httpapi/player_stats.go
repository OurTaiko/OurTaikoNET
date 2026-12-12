package httpapi

import (
	"context"
	"log"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/web"
)

// Crowns counts chart blocks by the best clear a player reached on them: each block once, and
// one played all good is also among the full combos and the cleared.
type Crowns struct {
	Blocks    int `json:"blocks"`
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
	Plays int `json:"plays"`
	Crowns
	Levels  []LevelStats  `json:"levels"`
	Days    []DayStats    `json:"days"`
	Sources []SourceStats `json:"sources"`
}

type LevelStats struct {
	Level int `json:"level"`
	Crowns
}

type DayStats struct {
	Date  string `json:"date"`
	Plays int    `json:"plays"`
}

// SourceStats is one source's part; Error is set when it could not be read, and it is then
// left out of the sums.
type SourceStats struct {
	ID    string `json:"id"`
	Plays int    `json:"plays"`
	Crowns
	Error string `json:"error,omitempty"`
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
func (s *Server) playerStats(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !account.ValidSubject(id) {
		problem(w, 404, "USER_NOT_FOUND", "用户不存在")
		return
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	since := today.AddDate(0, 0, 1-statsDays)
	result := PlayerStats{Levels: []LevelStats{}, Sources: []SourceStats{}}
	levels := map[int]Crowns{}
	days := map[string]int{}
	for _, source := range s.Config.Sources {
		part := SourceStats{ID: source.ID}
		stats, err := s.sourceStats(r.Context(), source, id, since)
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
	web.Respond(w, 200, result)
}

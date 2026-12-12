package httpapi

import (
	"context"
	"encoding/json"
	"log"
	"regexp"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// ReportBlock is a chart block a player played in a report's period: how often, and the best
// score and clear of those plays.
type ReportBlock struct {
	Source            string          `json:"source" doc:"The source's ID."`
	ChartID           string          `json:"chartId"`
	Title             string          `json:"title" doc:"The song's title."`
	TitleTranslations json.RawMessage `json:"titleTranslations" values:"any" doc:"The song's title in other languages, as the chart stores it."`
	Course            string          `json:"course"`
	Side              string          `json:"side"`
	Level             int             `json:"level"`
	Plays             int             `json:"plays" doc:"Plays within the period."`
	Best              int64           `json:"best" doc:"The best score of those plays."`
	ClearStatus       int             `json:"ClearStatus" doc:"The best clear of those plays: 0 not cleared, 1 cleared, 2 full combo, 3 all good."`
}

// PlayerReport is a player's month or year on every source: the plays of the period, the days
// with a play, the blocks played by the best clear reached on them within it, and the blocks
// played most. The period is a calendar month or year in UTC; From and To are its bounds.
type PlayerReport struct {
	Period string    `json:"period" doc:"The period as asked for."`
	From   time.Time `json:"from" doc:"The period's start (inclusive, UTC)."`
	To     time.Time `json:"to" doc:"The period's end (exclusive, UTC)."`
	Plays  int       `json:"plays" doc:"Plays within the period."`
	Days   int       `json:"days" doc:"Days (UTC) with a play."`
	Crowns
	Top     []ReportBlock `json:"top" maxItems:"5" doc:"The five difficulties played most; the better score first among those played as often."`
	Sources []SourceStats `json:"sources"`
}

const reportTop = 5

var reportPeriod = regexp.MustCompile(`^(\d{4})(-(0[1-9]|1[0-2]))?$`)

// periodBounds reads "2026" or "2026-11" as that year or month in UTC.
func periodBounds(period string) (from, to time.Time, ok bool) {
	if !reportPeriod.MatchString(period) {
		return
	}
	if len(period) == 4 {
		from, _ = time.Parse("2006", period)
		return from, from.AddDate(1, 0, 0), from.Year() >= 2000
	}
	from, _ = time.Parse("2006-01", period)
	return from, from.AddDate(0, 1, 0), from.Year() >= 2000
}

// sourceReport reads one source's blocks and days of the period: plays on published charts,
// whichever files they were of (a report tells what was played, not what still counts).
func (s *Server) sourceReport(ctx context.Context, source Source, user string, from, to time.Time) ([]ReportBlock, []string, error) {
	schema := pgx.Identifier{source.ID}.Sanitize()
	plays := ` FROM net.scores sc JOIN ` + schema + `.chart_difficulties d ON d.id=sc.difficulty_id JOIN ` + schema + `.charts c ON c.id=d.chart_id
 WHERE sc.source=$2 AND sc.user_id=$1 AND c.status='published' AND sc.submitted_at>=$3 AND sc.submitted_at<$4`
	rows, err := s.DB.Query(ctx, `SELECT d.chart_id,c.title,c.title_translations,d.course,d.side,d.level,count(*)::int,max(sc.score),max(sc.clear_status)::int`+plays+
		` GROUP BY d.id,d.chart_id,c.title,c.title_translations,d.course,d.side,d.level`, user, source.ID, from, to)
	if err != nil {
		return nil, nil, err
	}
	blocks, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (b ReportBlock, e error) {
		var translations []byte
		e = row.Scan(&b.ChartID, &b.Title, &translations, &b.Course, &b.Side, &b.Level, &b.Plays, &b.Best, &b.ClearStatus)
		b.Source, b.TitleTranslations = source.ID, translations
		return
	})
	if err != nil {
		return nil, nil, err
	}
	rows, err = s.DB.Query(ctx, `SELECT DISTINCT to_char(sc.submitted_at AT TIME ZONE 'UTC','YYYY-MM-DD')`+plays, user, source.ID, from, to)
	if err != nil {
		return nil, nil, err
	}
	days, err := pgx.CollectRows(rows, pgx.RowTo[string])
	return blocks, days, err
}

type getUserReportInput struct {
	PlayerRef
	Period string "query:\"period\" required:\"true\" pattern:\"^(\\\\d{4})(-(0[1-9]|1[0-2]))?$\" doc:\"A year (`2026`) or a month (`2026-11`); the year 2000 or later.\""
}

// playerReport is GET /api/users/{id}/report?period=2026-11 (a month) or 2026 (a year), public
// like the score lists. A source that cannot be read is reported in sources[].error while the
// others still count.
func (s *Server) playerReport(ctx context.Context, in *getUserReportInput) (*operations.Answer[PlayerReport], error) {
	id := in.ID
	if !account.ValidSubject(id) {
		return nil, errNoUser
	}
	period := in.Period
	from, to, ok := periodBounds(period)
	if !ok {
		return nil, web.NewProblem(400, "QUERY_INVALID", "period 必须为 YYYY 或 YYYY-MM")
	}
	report := PlayerReport{Period: period, From: from, To: to, Top: []ReportBlock{}, Sources: []SourceStats{}}
	days := map[string]bool{}
	var all []ReportBlock
	for _, source := range s.Config.Sources {
		part := SourceStats{ID: source.ID}
		blocks, played, err := s.sourceReport(ctx, source, id, from, to)
		if err != nil {
			log.Printf("report of %s on %s: %v", id, source.ID, err)
			part.Error = "unreadable"
			report.Sources = append(report.Sources, part)
			continue
		}
		for _, b := range blocks {
			part.Plays += b.Plays
			part.Crowns.add(Crowns{Blocks: 1, Cleared: bit(b.ClearStatus >= 1), FullCombo: bit(b.ClearStatus >= 2), AllGood: bit(b.ClearStatus >= 3)})
		}
		for _, day := range played {
			days[day] = true
		}
		all = append(all, blocks...)
		report.Plays += part.Plays
		report.Crowns.add(part.Crowns)
		report.Sources = append(report.Sources, part)
	}
	report.Days = len(days)
	// The blocks played most; the better score first among those played as often.
	sort.SliceStable(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.Plays != b.Plays {
			return a.Plays > b.Plays
		}
		if a.Best != b.Best {
			return a.Best > b.Best
		}
		return a.Source+a.ChartID+a.Course+a.Side < b.Source+b.ChartID+b.Course+b.Side
	})
	report.Top = append(report.Top, all[:min(reportTop, len(all))]...)
	return operations.With(report), nil
}

func bit(yes bool) int {
	if yes {
		return 1
	}
	return 0
}

package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// Source is a song source whose plays are shown. ID is its name in ourtaiko_net (the schema
// its charts are in, and the source of its rows in net.scores); Site is where its chart pages
// are, for links: an address, or a path on this site, which is answered at the site's address
// the request came to (sourcesAt).
type Source struct {
	ID   string "json:\"id\" doc:\"The source's ID (`fanmade`, `official`).\""
	Name string `json:"name" doc:"The source's display name."`
	Site string `json:"site" doc:"The address of the source's pages on the website, for links."`
	// Categories are the source's categories, each ID with its bit in charts.category_flags:
	// what a rule of a category is written with (package rules).
	Categories map[string]int `json:"-"`
}

// SourceScore is one row of a player's list: a play (or, in the best view, the best play of a
// chart block), the song's title, the block's level, and the source it was played on.
type SourceScore struct {
	ID                string          `json:"id" doc:"The play's ID."`
	SongID            json.RawMessage `json:"songId" raw:"string" doc:"The chart's ID."`
	DifficultyID      int64           `json:"difficultyId" doc:"The chart difficulty played."`
	Course            string          "json:\"course\" doc:\"The course: `Easy`, `Normal`, `Hard`, `Oni` or `Edit`.\""
	Side              string          `json:"side" doc:"The side of the difficulty played, as the source's chart gives it."`
	Good              int64           `json:"good"`
	OK                int64           `json:"ok"`
	Bad               int64           `json:"bad"`
	Score             int64           `json:"score"`
	Drumroll          int64           `json:"drumroll"`
	MaxCombo          int64           `json:"max_combo"`
	ClearStatus       int             `json:"ClearStatus" doc:"The play's clear: 0 not cleared, 1 cleared, 2 full combo, 3 all good."`
	IsLatest          bool            `json:"isLatest" doc:"Whether the play is of the song's current files."`
	SubmittedAt       time.Time       `json:"submittedAt"`
	Title             string          `json:"title" doc:"The song's title."`
	TitleTranslations json.RawMessage `json:"titleTranslations" values:"any" doc:"The song's title in other languages, as the chart stores it."`
	Level             int             `json:"level" doc:"The difficulty's star level."`
	BestClearStatus   *int            "json:\"bestClearStatus,omitempty\" doc:\"Best view only (absent in `view=all`); the best clear status among the plays considered.\""
	PlayCount         *int            "json:\"playCount,omitempty\" doc:\"Best view only (absent in `view=all`); how many plays were considered.\""
	Source            string          `json:"source" doc:"The source's ID."`
	ChartURL          string          `json:"chartUrl" doc:"The address of the chart's page on the website."`
	// ScoreURL is the play's own page on its source: its judgements, its place on the
	// leaderboard and, when HasReplay, its recording.
	ScoreURL  string `json:"scoreUrl" doc:"The address of the play's own page on the website."`
	HasReplay bool   `json:"hasReplay" doc:"Whether the play has a recording."`
	// ReplayPlayable: the files the recording was made on are kept for it.
	ReplayPlayable bool `json:"replayPlayable" doc:"Whether the recording can be watched: false without one, and for a play of replaced files that are no longer kept."`
	TwoPlayer      bool `json:"twoPlayer" doc:"Whether the play is one of a two-player play, on one machine or on two."`
	Remote         bool `json:"remote" doc:"Whether the two players of a two-player play were each on a machine of their own."`
}

const scorePageSize = 50

type sourceList struct {
	rows []SourceScore
	err  error
}

// plays reads a player's whole list on one source. view=all is every play on a published
// chart; view=best is one row per chart block: the highest score among the plays of the
// song's current files, or of replaced files while the block has none of the current ones,
// with the best clear status of those plays and their count. These are the rules of each
// source's own list (its GET /api/users/{id}/scores).
func (s *Server) plays(ctx context.Context, source Source, user, view, course, twoPlayer string) *sourceList {
	list := &sourceList{rows: []SourceScore{}}
	schema := pgx.Identifier{source.ID}.Sanitize()
	args := []any{user, source.ID}
	plays := `SELECT sc.id,d.chart_id,sc.difficulty_id,d.course,d.side,sc.good,sc.ok,sc.bad,sc.score,sc.drumroll,sc.max_combo,sc.clear_status,sc.is_latest,sc.submitted_at,sc.replay_data IS NOT NULL AS has_replay,sc.match_id IS NOT NULL AS two_player,sc.match_remote AS remote,sc.replay_data IS NOT NULL AND (sc.is_latest OR sc.replay_tja_file IS NOT NULL) AS replay_playable,
 c.title,c.title_translations,d.level
 FROM net.scores sc JOIN ` + schema + `.chart_difficulties d ON d.id=sc.difficulty_id JOIN ` + schema + `.charts c ON c.id=d.chart_id
 WHERE sc.source=$2 AND sc.user_id=$1 AND c.status='published'`
	if course != "" {
		args = append(args, course)
		plays += ` AND d.course=$3`
	}
	if twoPlayer != "" {
		args = append(args, twoPlayer == "true")
		plays += fmt.Sprintf(` AND (sc.match_id IS NOT NULL)=$%d`, len(args))
	}
	columns := `id,chart_id,difficulty_id,course,side,good,ok,bad,score,drumroll,max_combo,clear_status,is_latest,submitted_at,has_replay,two_player,remote,replay_playable,title,title_translations,level`
	var sql string
	if view == "all" {
		sql = `SELECT ` + columns + `,NULL::int,NULL::int FROM (` + plays + `) p`
	} else {
		sql = `WITH plays AS (SELECT p.*,bool_or(p.is_latest) OVER (PARTITION BY p.difficulty_id) AS has_latest FROM (` + plays + `) p),
 considered AS (SELECT * FROM plays WHERE is_latest OR NOT has_latest),
 best AS (SELECT DISTINCT ON (difficulty_id) *,max(clear_status) OVER (PARTITION BY difficulty_id) AS best_clear,count(*) OVER (PARTITION BY difficulty_id) AS play_count
  FROM considered ORDER BY difficulty_id,score DESC,submitted_at,id)
 SELECT ` + columns + `,best_clear::int,play_count::int FROM best`
	}
	rows, err := s.DB.Query(ctx, sql, args...)
	if err != nil {
		list.err = errors.New("unreadable")
		log.Printf("scores of %s on %s: %v", user, source.ID, err)
		return list
	}
	defer rows.Close()
	for rows.Next() {
		var row SourceScore
		var chart string
		var translations []byte
		if err = rows.Scan(&row.ID, &chart, &row.DifficultyID, &row.Course, &row.Side, &row.Good, &row.OK, &row.Bad, &row.Score, &row.Drumroll, &row.MaxCombo, &row.ClearStatus, &row.IsLatest, &row.SubmittedAt, &row.HasReplay, &row.TwoPlayer, &row.Remote, &row.ReplayPlayable,
			&row.Title, &translations, &row.Level, &row.BestClearStatus, &row.PlayCount); err != nil {
			break
		}
		row.SongID = json.RawMessage(strconv.Quote(chart))
		row.TitleTranslations = translations
		row.Source = source.ID
		row.ChartURL = source.Site + "/charts/" + chart
		row.ScoreURL = source.Site + "/scores/" + url.PathEscape(row.ID)
		list.rows = append(list.rows, row)
	}
	if err == nil {
		err = rows.Err()
	}
	if err != nil {
		log.Printf("scores of %s on %s: %v", user, source.ID, err)
		return &sourceList{rows: []SourceScore{}, err: errors.New("unreadable")}
	}
	return list
}

var scoreOrders = map[string]func(a, b *SourceScore) bool{
	"recent": func(a, b *SourceScore) bool { return a.SubmittedAt.After(b.SubmittedAt) },
	"score": func(a, b *SourceScore) bool {
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		return a.SubmittedAt.After(b.SubmittedAt)
	},
	"level": func(a, b *SourceScore) bool {
		if a.Level != b.Level {
			return a.Level > b.Level
		}
		return a.Score > b.Score
	},
}

var scoreCourses = map[string]bool{"Easy": true, "Normal": true, "Hard": true, "Oni": true, "Edit": true}

type listUserScoresInput struct {
	PlayerRef
	View      string "query:\"view\" enum:\"best,all\" default:\"best\""
	Sort      string "query:\"sort\" enum:\"level,score,recent\" doc:\"`level`: highest level first, then score. `score`: highest score first, then latest. `recent`: latest first. Default `level` for `view=best`, `recent` for `view=all`.\""
	Course    string `query:"course" enum:"Easy,Normal,Hard,Oni,Edit" doc:"Only plays of this course."`
	TwoPlayer string "query:\"twoPlayer\" enum:\"true,false\" doc:\"`true`: only plays that are one of a two-player play, on one machine or on two; `false`: only the others. With `view=best` the best of those.\""
	Source    string "query:\"source\" default:\"all\" doc:\"A source's ID (`fanmade`, `official`), or `all`.\""
	operations.Page
}

// SourceStatus is how a source's part of a player's score list went.
type SourceStatus struct {
	Source
	Count     int    `json:"count" doc:"The source's rows before paging."`
	Truncated bool   `json:"truncated" doc:"Always false; kept for older clients."`
	Error     string "json:\"error,omitempty\" doc:\"Present (`unreadable`) when the source could not be read; its rows are then missing.\""
}

type listUserScoresSiteResponse struct {
	Items    []SourceScore  `json:"items"`
	Total    int            `json:"total" doc:"Rows over all selected sources."`
	Page     int            `json:"page"`
	PageSize int            `json:"pageSize" doc:"Always 50."`
	View     string         `json:"view" enum:"best,all" doc:"The view answered."`
	Sort     string         `json:"sort" enum:"level,score,recent" doc:"The order answered."`
	Sources  []SourceStatus `json:"sources" doc:"Each selected source and how its part went."`
}

// userScores is GET /api/users/{id}/scores: the player's rows of every source (or one,
// source=<id>) in one list, public like the sources' own. view=best (default) or all, sort
// level/score/recent (default level for best, recent for all), course, twoPlayer, 50 rows a page. A
// source that cannot be read is reported in sources[].error while the others still show.
func (s *Server) userScores(ctx context.Context, in *listUserScoresInput) (*operations.Answer[listUserScoresSiteResponse], error) {
	id := in.ID
	if !account.ValidSubject(id) {
		return nil, errNoUser
	}
	view, order, course, source, page := in.View, in.Sort, in.Course, in.Source, in.Page.Page
	if order == "" {
		order = map[string]string{"best": "level", "all": "recent"}[view]
	}
	less, sorted := scoreOrders[order]
	selected := []Source{}
	for _, src := range s.sourcesAt(ctx) {
		if source == "all" || source == src.ID {
			selected = append(selected, src)
		}
	}
	if (view != "best" && view != "all") || !sorted || (course != "" && !scoreCourses[course]) || len(selected) == 0 {
		return nil, web.NewProblem(400, "QUERY_INVALID", "查询参数无效")
	}
	lists := make([]*sourceList, len(selected))
	var wait sync.WaitGroup
	for i, src := range selected {
		wait.Add(1)
		go func() {
			defer wait.Done()
			lists[i] = s.plays(ctx, src, id, view, course, in.TwoPlayer)
		}()
	}
	wait.Wait()
	rows := []SourceScore{}
	statuses := []SourceStatus{}
	for i, list := range lists {
		// Truncated is from when a source's list was fetched and capped; it is always false now.
		st := SourceStatus{Source: selected[i], Count: len(list.rows)}
		if list.err != nil {
			st.Error = list.err.Error()
		}
		statuses = append(statuses, st)
		rows = append(rows, list.rows...)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := &rows[i], &rows[j]
		if less(a, b) {
			return true
		}
		if less(b, a) {
			return false
		}
		if a.Source != b.Source {
			return a.Source < b.Source
		}
		return a.ID < b.ID
	})
	total := len(rows)
	start := min((page-1)*scorePageSize, total)
	end := min(start+scorePageSize, total)
	return operations.With(listUserScoresSiteResponse{rows[start:end], total, page, scorePageSize, view, order, statuses}), nil
}

func (s *Server) sources(w http.ResponseWriter, r *http.Request) {
	web.Respond(w, 200, map[string]any{"sources": s.sourcesAt(r.Context())})
}

// sourcesAt is Config.Sources with each Site that is a path on this site made the address of
// it at the site's origin the request of ctx came to (web.Origins).
func (s *Server) sourcesAt(ctx context.Context) []Source {
	// Never nil: a site without sources answers an empty list, not null.
	sources := append([]Source{}, s.Config.Sources...)
	for i := range sources {
		if strings.HasPrefix(sources[i].Site, "/") {
			sources[i].Site = web.Origin(ctx, s.Config.Origin) + sources[i].Site
		}
	}
	return sources
}

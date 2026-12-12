package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/web"
)

// ChartVersion is one update of a chart: the version its files became, what its owner wrote
// about the change, and whether plays stopped being of the latest files with it.
type ChartVersion struct {
	Version     int       `json:"version"`
	Note        string    `json:"note"`
	ScoresReset bool      `json:"scoresReset"`
	CreatedAt   time.Time `json:"createdAt"`
}

// chartVersions is GET /api/charts/{id}/versions, public like the chart: its updates, the
// newest first, and the version it is now (version). A chart never updated is version 1 and
// has none. The chart's own answer does not say: it is what the game and the rooms read too.
func (s *Server) chartVersions(w http.ResponseWriter, r *http.Request) {
	id, ok := chartID(w, r)
	if !ok {
		return
	}
	var found string
	err := s.DB.QueryRow(r.Context(), `SELECT id FROM charts c WHERE c.id=$1 AND `+publishedChart, id).Scan(&found)
	if errors.Is(err, pgx.ErrNoRows) {
		problem(w, 404, "CHART_NOT_FOUND", "谱面不存在或已删除")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	rows, err := s.DB.Query(r.Context(), `SELECT version,note,scores_reset,created_at FROM chart_versions WHERE chart_id=$1 ORDER BY version DESC`, id)
	if err != nil {
		internal(w, err)
		return
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (v ChartVersion, e error) {
		e = row.Scan(&v.Version, &v.Note, &v.ScoresReset, &v.CreatedAt)
		return
	})
	if err != nil {
		internal(w, err)
		return
	}
	// The version the chart is now: 1 as published, one more for each update.
	version := 1
	if len(items) > 0 {
		version = items[0].Version
	}
	web.Respond(w, 200, map[string]any{"version": version, "items": items})
}

package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/web/operations"
)

// ChartVersion is one update of a chart: the version its files became, what its owner wrote
// about the change, and whether plays stopped being of the latest files with it.
type ChartVersion struct {
	Version     int       `json:"version" minimum:"2" doc:"The version the chart's files became with this update."`
	Note        string    "json:\"note\" doc:\"What the owner wrote about the change (`changeNote`); may be empty.\""
	ScoresReset bool      `json:"scoresReset" doc:"Whether plays stopped counting as of the latest files with this update (a block's notes, the OFFSET or the audio changed, or a block was removed)."`
	CreatedAt   time.Time `json:"createdAt"`
}

// listChartVersionsResponse is a chart's version and its updates.
type listChartVersionsResponse struct {
	Version int            `json:"version" minimum:"1" doc:"The version the chart is now; 1 as published, one more for each update."`
	Items   []ChartVersion `json:"items"`
}

// chartVersions is GET /api/charts/{id}/versions, public like the chart: its updates, the
// newest first, and the version it is now (version). A chart never updated is version 1 and
// has none. The chart's own answer does not say: it is what the game and the rooms read too.
func (s *Server) chartVersions(ctx context.Context, in *ChartRef) (*operations.Answer[listChartVersionsResponse], error) {
	id := in.ID
	if !validID(id) {
		return nil, errChartGone
	}
	c := Chart{ID: id}
	err := s.DB.QueryRow(ctx, `SELECT c.status,c.owner_ids FROM charts c WHERE c.id=$1 AND `+liveChart, id).Scan(&c.Status, &c.OwnerIDs)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errChartGone
	}
	if err == nil {
		err = s.readable(operations.Request(ctx), c)
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.Query(ctx, `SELECT version,note,scores_reset,created_at FROM chart_versions WHERE chart_id=$1 ORDER BY version DESC`, id)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (v ChartVersion, e error) {
		e = row.Scan(&v.Version, &v.Note, &v.ScoresReset, &v.CreatedAt)
		return
	})
	if err != nil {
		return nil, err
	}
	// The version the chart is now: 1 as published, one more for each update.
	version := 1
	if len(items) > 0 {
		version = items[0].Version
	}
	return operations.With(listChartVersionsResponse{version, items}), nil
}

// versionOperations declares a chart's versions.
func (s *Server) versionOperations(api huma.API) {
	operations.Register(api, huma.Operation{
		OperationID: "listChartVersions",
		Method:      http.MethodGet,
		Path:        "/charts/{id}/versions",
		Tags:        []string{"Charts"},
		Summary:     "List a chart's file updates",
		Description: "The chart's update history, newest first: one entry each time its TJA or audio was replaced by different files. A chart never updated is version 1 and has no entries.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "The chart's current version and its updates"},
			"404": operations.Problem("`CHART_NOT_FOUND`"),
		},
	}, s.chartVersions)
}
func init() { operations.Describe(ChartVersion{}, "One update of a chart's files.") }

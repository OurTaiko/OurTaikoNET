package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"

	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// setChartOwnersInput is PUT /charts/{id}/owners.
type setChartOwnersInput struct {
	ChartRef
	Body struct {
		UserIDs []string `json:"userIds" minItems:"1" uniqueItems:"true" doc:"The chart's owners from now on, the first of them in the uploader's place. Each must have signed in to the site before."`
	}
}

// validOwners judges the owners a manager names for a chart: one at least, each a user who
// could be invited, none twice.
func validOwners(ids []string) error {
	if len(ids) == 0 {
		return web.NewProblem(http.StatusBadRequest, "USER_INVALID", "谱面至少要有一位所有者")
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if !invitable(id) || seen[id] {
			return web.NewProblem(http.StatusBadRequest, "USER_INVALID", "请选择有效且不重复的用户")
		}
		seen[id] = true
	}
	return nil
}

// setOwners answers PUT /charts/{id}/owners: a manager of the source names a chart's owners,
// whatever the chart's status. The list replaces the one the chart had: whoever is left out
// owns it no more, whoever is added owns it at once, with no invitation, and the first is in
// the uploader's place. Nothing else of the chart changes: its ID, its files, its scores and
// comments, the event it was entered in and by whom. The chart counts as an upload of each of
// its owners, so the rules that count uploads are looked at again.
func (s *Server) setOwners(ctx context.Context, in *setChartOwnersInput) (*operations.Answer[Chart], error) {
	u, e := s.user(ctx, true)
	if e != nil {
		return nil, e
	}
	to := in.Body.UserIDs
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	// The row lock serializes this with invitations being accepted and owners leaving.
	var status string
	var owners []string
	e = tx.QueryRow(ctx, `SELECT c.status,c.owner_ids FROM charts c WHERE c.id=$1 AND `+liveChart+` FOR UPDATE`, in.ID).Scan(&status, &owners)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, errChartGone
	}
	if e != nil {
		return nil, e
	}
	if !u.User.IsAdmin {
		const message = "只有管理员可以更改谱面的所有者"
		// An owner finds the chart whatever its status; anyone else only a published one.
		if slices.Contains(owners, u.User.ID) {
			return nil, web.NewProblem(http.StatusForbidden, "FORBIDDEN", message)
		}
		return nil, notManaged(Chart{Status: status}, message)
	}
	if s.source().Official {
		return nil, web.NewProblem(http.StatusConflict, "OFFICIAL_CHART", "官方谱面属于内置账号，不能更改所有者")
	}
	// The body is read, not checked against its schema (operations): the list is checked here.
	if e = validOwners(to); e != nil {
		return nil, e
	}
	changed := !slices.Equal(owners, to)
	if changed {
		var known int
		if e = tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE id=ANY($1)`, to).Scan(&known); e != nil {
			return nil, e
		}
		if known != len(to) {
			return nil, web.NewProblem(http.StatusNotFound, "USER_NOT_FOUND", "用户尚未加入本站")
		}
		if _, e = tx.Exec(ctx, `UPDATE charts SET owner_ids=$2 WHERE id=$1`, in.ID, to); e != nil {
			return nil, e
		}
	}
	if e = tx.Commit(ctx); e != nil {
		return nil, e
	}
	if changed {
		s.rulesAfterChartChange(ctx)
	}
	c, e := s.chart(ctx, in.ID)
	if e != nil {
		return nil, e
	}
	if e = s.addDetail(operations.Request(ctx), &c); e != nil {
		return nil, e
	}
	return operations.With(c), nil
}

// ownerOperations declares the route by which a manager names a chart's owners.
func (s *Server) ownerOperations(api huma.API) {
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "setChartOwners",
		Method:      http.MethodPut,
		Path:        "/charts/{id}/owners",
		Tags:        []string{"Charts"},
		Summary:     "Name a chart's owners",
		Description: "Only a manager of the source, for a chart of any status that is not deleted. `userIds` replaces the chart's `ownerIds`: a user left out owns the chart no more, a user added owns it at once, without an invitation, and the first is in the uploader's place. Nothing else of the chart changes: its files, scores, comments and event entry stay as they are, and nobody is notified. Naming the owners the chart has changes nothing. Official charts belong to the system account and keep it. Answers the chart as `GET /sources/{source}/charts/{id}` does.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The chart with its owners now"},
			"400": operations.Problem("`USER_INVALID` (no owner, one named twice, not a user ID, or the system account)"),
			"403": operations.Problem("`CSRF_INVALID`, `FORBIDDEN` (not a manager)"),
			"404": operations.Problem("`CHART_NOT_FOUND`, `USER_NOT_FOUND` (one of the users has never signed in to the site)"),
			"409": operations.Problem("`OFFICIAL_CHART`"),
		},
	}, true), s.setOwners)
}

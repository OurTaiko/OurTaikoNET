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

// transferChartInput is PUT /charts/{id}/owner.
type transferChartInput struct {
	ChartRef
	Body struct {
		UserID string `json:"userId" pattern:"^[0-9a-f]{32}$" doc:"The user the chart is given to; must have signed in to the site before."`
	}
}

// transferredOwners is a chart's owners once a manager gave it to user to: to takes the place
// of the uploader, the first owner, who owns it no more, and the collaborators stay, in their
// order. A collaborator it is given to moves to the front.
func transferredOwners(owners []string, to string) []string {
	next := []string{to}
	for _, id := range owners[1:] {
		if id != to {
			next = append(next, id)
		}
	}
	return next
}

// transferChart answers PUT /charts/{id}/owner: a manager of the source gives a chart to
// another user, whatever the chart's status. Nothing else of the chart changes: its ID, its
// files, its scores and comments, the event it was entered in and by whom. The chart counts as
// an upload of each of its owners, so the rules that count uploads are looked at again.
func (s *Server) transferChart(ctx context.Context, in *transferChartInput) (*operations.Answer[Chart], error) {
	u, e := s.user(ctx, true)
	if e != nil {
		return nil, e
	}
	to := in.Body.UserID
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
		const message = "只有管理员可以转移谱面的所有权"
		// An owner finds the chart whatever its status; anyone else only a published one.
		if slices.Contains(owners, u.User.ID) {
			return nil, web.NewProblem(http.StatusForbidden, "FORBIDDEN", message)
		}
		return nil, notManaged(Chart{Status: status}, message)
	}
	if s.source().Official {
		return nil, web.NewProblem(http.StatusConflict, "OFFICIAL_CHART", "官方谱面属于内置账号，不能转移")
	}
	// The body is read, not checked against its schema (operations): the ID is checked here.
	if !invitable(to) {
		return nil, web.NewProblem(http.StatusBadRequest, "USER_INVALID", "请选择有效的用户")
	}
	if owners[0] == to {
		return nil, web.NewProblem(http.StatusConflict, "ALREADY_OWNER", "这份谱面已经属于该用户")
	}
	var exists bool
	if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id=$1)`, to).Scan(&exists); e != nil {
		return nil, e
	}
	if !exists {
		return nil, web.NewProblem(http.StatusNotFound, "USER_NOT_FOUND", "用户尚未加入本站")
	}
	if _, e = tx.Exec(ctx, `UPDATE charts SET owner_ids=$2 WHERE id=$1`, in.ID, transferredOwners(owners, to)); e != nil {
		return nil, e
	}
	if e = tx.Commit(ctx); e != nil {
		return nil, e
	}
	s.rulesAfterChartChange(ctx)
	c, e := s.chart(ctx, in.ID)
	if e != nil {
		return nil, e
	}
	if e = s.addDetail(operations.Request(ctx), &c); e != nil {
		return nil, e
	}
	return operations.With(c), nil
}

// transferOperations declares the route that gives a chart to another user.
func (s *Server) transferOperations(api huma.API) {
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "transferChart",
		Method:      http.MethodPut,
		Path:        "/charts/{id}/owner",
		Tags:        []string{"Charts"},
		Summary:     "Give a chart to another user",
		Description: "Only a manager of the source, for a chart of any status that is not deleted. The user takes the place of the chart's uploader (the first of `ownerIds`), who owns the chart no more; the chart's collaborators stay, and a collaborator it is given to becomes the first owner. Nothing else of the chart changes: its files, scores, comments and event entry stay as they are, and nobody is notified. Official charts belong to the system account and are not transferred. Answers the chart as `GET /sources/{source}/charts/{id}` does.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The chart with its new owners"},
			"400": operations.Problem("`USER_INVALID` (`userId` is not a user ID, or is the system account)"),
			"403": operations.Problem("`CSRF_INVALID`, `FORBIDDEN` (not a manager)"),
			"404": operations.Problem("`CHART_NOT_FOUND`, `USER_NOT_FOUND` (the user has never signed in to the site)"),
			"409": operations.Problem("`OFFICIAL_CHART`, `ALREADY_OWNER` (the user is the chart's first owner already)"),
		},
	}, true), s.transferChart)
}

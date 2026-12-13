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

// A chart's status (charts.status, migration 0051_chart_drafts; README, "A chart's status").
// Only a published chart is on show: every reader of the site and the game asks for
// publishedChart. The chart's owners and the source's managers still find the others that are
// not deleted on the chart's own website routes (mayRead), and change them as they change a
// published one (liveChart).
const (
	// statusPublished is on show.
	statusPublished = "published"
	// statusDraft was uploaded to be finished first and has never been on show.
	statusDraft = "draft"
	// statusHidden was withdrawn from show by an owner or a manager; either brings it back.
	statusHidden = "hidden"
	// statusHiddenByAdmin was withdrawn from show by a manager; only a manager brings it back.
	statusHiddenByAdmin = "hidden-by-admin"
)

const draftEventMessage = "草稿不能参加活动，请在发布时报名"

// uploadDraft reads an upload's status field: published (or none) or draft. It reports false
// after answering.
func uploadDraft(w http.ResponseWriter, raw string) (bool, bool) {
	switch raw {
	case "", statusPublished:
		return false, true
	case statusDraft:
		return true, true
	}
	problem(w, 422, "STATUS_INVALID", "上传时只能选择发布或保存为草稿")
	return false, false
}

// insertedStatus is the status a new chart is inserted with.
func insertedStatus(draft bool) string {
	if draft {
		return statusDraft
	}
	return statusPublished
}

// publishedAtOnInsert is the published_at of a chart inserted with the status in parameter
// status: now, unless it is a draft, which has never been published.
func publishedAtOnInsert(status string) string {
	return `CASE WHEN ` + status + `='` + statusDraft + `' THEN NULL ELSE now() END`
}

// mayRead says whether the request may read chart c on one of the chart's own routes (its
// detail, its files, its versions): a published chart anyone may, one that is not only its
// owners and the source's managers, on the website. The game finds published charts alone.
func (s *Server) mayRead(r *http.Request, c Chart) (bool, error) {
	if c.Status == statusPublished {
		return true, nil
	}
	if isGameRequest(r) {
		return false, nil
	}
	v, e := s.current(r)
	if errors.Is(e, pgx.ErrNoRows) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	return canManage(v.User, c), nil
}

// readable is mayRead as a route's error: CHART_NOT_FOUND for a chart the request may not read,
// as for one that does not exist.
func (s *Server) readable(r *http.Request, c Chart) error {
	ok, e := s.mayRead(r, c)
	if e == nil && !ok {
		e = errChartGone
	}
	return e
}

// setChartStatusInput is PUT /charts/{id}/status.
type setChartStatusInput struct {
	ChartRef
	Body struct {
		Status  string "json:\"status\" enum:\"published,hidden,hidden-by-admin\" doc:\"What the chart is to be: `published` (publishes a draft, or brings back a hidden chart), `hidden` (withdraws a published chart from show) or `hidden-by-admin` (the same, by a manager, so that only a manager brings it back; managers only). A chart never goes back to being a draft.\""
		EventID string "json:\"eventId,omitempty\" required:\"false\" doc:\"Only when an owner publishes a draft: the event to enter it in, judged as an upload's `eventId` is.\""
	}
}

// statusMove judges a change of a chart from status from to status to by u, the chart's owners
// being owners: an owner publishes a draft, hides a published chart and brings back one hidden
// so; a manager does all of that, and hides a chart so that only a manager brings it back. A
// draft is only published, and nothing becomes a draft.
func statusMove(u User, owners []string, from, to string) error {
	// The body is read, not checked against its schema (operations): the enum is checked here.
	if to != statusPublished && to != statusHidden && to != statusHiddenByAdmin {
		return web.NewProblem(422, "STATUS_INVALID", "状态只能是 published、hidden 或 hidden-by-admin")
	}
	if !u.IsAdmin && !slices.Contains(owners, u.ID) {
		return notManaged(Chart{Status: from}, "只有所有者或管理员可以修改谱面状态")
	}
	if !u.IsAdmin && (to == statusHiddenByAdmin || from == statusHiddenByAdmin) {
		return web.NewProblem(http.StatusForbidden, "FORBIDDEN", "这份谱面由管理员隐藏，只有管理员可以修改它的状态")
	}
	if from == statusDraft && to != statusPublished {
		return web.NewProblem(http.StatusConflict, "CHART_STATUS_INVALID", "草稿只能发布")
	}
	return nil
}

// setStatus answers PUT /charts/{id}/status: publishes a draft, hides a published chart or
// brings a hidden one back. Publishing a draft is when it is first published: it is new from
// then on in the chart list, its uploader's followers are told of it, and it may be entered in
// an event. Asking for the status a chart has changes nothing.
func (s *Server) setStatus(ctx context.Context, in *setChartStatusInput) (*operations.Answer[Chart], error) {
	u, e := s.user(ctx, true)
	if e != nil {
		return nil, e
	}
	to := in.Body.Status
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	// The row lock serializes this with deleting the chart, editing it and scores submitted.
	var from string
	var owners []string
	e = tx.QueryRow(ctx, `SELECT c.status,c.owner_ids FROM charts c WHERE c.id=$1 AND `+liveChart+` FOR UPDATE`, in.ID).Scan(&from, &owners)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, errChartGone
	}
	if e != nil {
		return nil, e
	}
	if e = statusMove(u.User, owners, from, to); e != nil {
		return nil, e
	}
	publishing := from == statusDraft
	if in.Body.EventID != "" {
		if !publishing {
			return nil, web.NewProblem(422, "EVENT_INVALID", "只有发布草稿时可以报名活动")
		}
		if !slices.Contains(owners, u.User.ID) {
			return nil, web.NewProblem(http.StatusForbidden, "FORBIDDEN", "只有谱面的所有者可以报名活动")
		}
	}
	if from != to {
		if _, e = tx.Exec(ctx, `UPDATE charts SET status=$2,published_at=COALESCE(published_at,now()) WHERE id=$1`, in.ID, to); e != nil {
			return nil, e
		}
	}
	if publishing {
		event, accounts, e := s.entryEvent(ctx, in.Body.EventID, "", u.User)
		if e != nil {
			return nil, e
		}
		if e = enterEvent(ctx, tx, in.ID, event, u.User.ID, accounts); errors.Is(e, errEventEntered) {
			return nil, web.NewProblem(409, "EVENT_ALREADY_ENTERED", eventEnteredMessage)
		} else if e != nil {
			return nil, e
		}
		if e = notifyFollowers(ctx, tx, owners[0], in.ID); e != nil {
			return nil, e
		}
	}
	if e = tx.Commit(ctx); e != nil {
		return nil, e
	}
	if from != to {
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

// statusOperations declares the route that changes a chart's status.
func (s *Server) statusOperations(api huma.API) {
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "setChartStatus",
		Method:      http.MethodPut,
		Path:        "/charts/{id}/status",
		Tags:        []string{"Charts"},
		Summary:     "Publish, hide or bring back a chart",
		Description: "The chart's owners and the source's managers. `published` publishes a draft (from then on it is new in the chart list, the uploader's followers are told, and with `eventId` an owner enters it in an event) or brings back a hidden chart; `hidden` withdraws a published chart from show; `hidden-by-admin` does the same for a manager, and then only a manager changes the chart's status again. Only a published chart is on show, on the website and in the game; the owners and the managers still find a draft or a hidden chart on the website, and change it as any other. A draft is only published. Asking for the status the chart has changes nothing. Answers the chart as `GET /sources/{source}/charts/{id}` does.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The chart after the change"},
			"403": operations.Problem("`CSRF_INVALID`, `FORBIDDEN` (neither an owner nor a manager; `hidden-by-admin` asked for, or the chart hidden so, by an owner; `eventId` from a manager who is not an owner), `EVENT_REQUIREMENTS_UNMET`"),
			"404": operations.Problem("`CHART_NOT_FOUND`"),
			"409": operations.Problem("`CHART_STATUS_INVALID` (a draft can only be published), `EVENT_CLOSED`, `EVENT_ALREADY_ENTERED`"),
			"422": operations.Problem("`STATUS_INVALID` (not one of the three), `EVENT_INVALID` (no such event, or `eventId` when the chart is not a draft)"),
		},
	}, true), s.setStatus)
}

package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"

	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/mail"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// A manager deleting someone's chart because it breaks the rules says which, and its owners are
// told: a notice on the site (chart_removed) and a mail (removal_mail.go). The chart is deleted
// as by DELETE /charts/{id}, which tells nobody.

// maxRemovalNote is the longest note to the owners, in characters.
const maxRemovalNote = 500

// The rules a chart may break. Each has its words in removalReasons, and in the website's
// chartRemoval.reason.
const (
	reasonOfficialContent = "official_content" // an official chart, or official audio
	reasonNotOwnWork      = "not_own_work"     // someone else's chart, uploaded without their leave
	reasonInappropriate   = "inappropriate"    // content that has no place on the site
	reasonNotPlayable     = "not_playable"     // a test, spam, or a chart that does not work
	reasonOther           = "other"            // what the note says, which it then needs
)

var removalReasonIDs = []string{reasonOfficialContent, reasonNotOwnWork, reasonInappropriate, reasonNotPlayable, reasonOther}

// markDeleted deletes the chart (README, "Deleting a chart"), and says whether there was one.
func markDeleted(ctx context.Context, db mail.Execer, id string) (bool, error) {
	// The row lock waits for a score being submitted, which holds the row FOR SHARE.
	tag, e := db.Exec(ctx, `UPDATE charts c SET status='deleted' WHERE c.id=$1 AND `+liveChart, id)
	return e == nil && tag.RowsAffected() > 0, e
}

// removeChartInput is POST /charts/{id}/removal.
type removeChartInput struct {
	ChartRef
	Body struct {
		Reason string "json:\"reason\" enum:\"official_content,not_own_work,inappropriate,not_playable,other\" doc:\"Which rule the chart breaks: `official_content` (an official Bandai Namco chart or audio), `not_own_work` (someone else's chart, uploaded without permission), `inappropriate`, `not_playable` (a test, spam, or a chart that does not work) or `other`.\""
		Note   string "json:\"note,omitempty\" required:\"false\" maxLength:\"500\" doc:\"What the owners are told besides, as it is written. Required when `reason` is `other`.\""
	}
}

// removeForRule answers POST /charts/{id}/removal, for the source's managers.
func (s *Server) removeForRule(ctx context.Context, in *removeChartInput) (*operations.Answer[operations.OK], error) {
	u, e := s.user(ctx, true)
	if e != nil {
		return nil, e
	}
	// The body is read, not checked against its schema (operations).
	reason, note := in.Body.Reason, strings.TrimSpace(in.Body.Note)
	if !slices.Contains(removalReasonIDs, reason) {
		return nil, web.NewProblem(422, "REMOVAL_REASON_INVALID", "请选择违规原因")
	}
	if utf8.RuneCountInString(note) > maxRemovalNote || strings.ContainsRune(note, 0) {
		return nil, web.NewProblem(422, "REMOVAL_NOTE_INVALID", "补充说明最多 500 字")
	}
	if reason == reasonOther && note == "" {
		return nil, web.NewProblem(422, "REMOVAL_NOTE_INVALID", "选择「其他」时必须填写补充说明")
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	var c Chart
	e = tx.QueryRow(ctx, `SELECT c.id,c.title,c.status,c.owner_ids FROM charts c WHERE c.id=$1 AND `+liveChart+` FOR UPDATE`, in.ID).Scan(&c.ID, &c.Title, &c.Status, &c.OwnerIDs)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, errChartGone
	}
	if e != nil {
		return nil, e
	}
	if !u.User.IsAdmin {
		return nil, notManaged(c, "只有管理员可以按违规移除谱面")
	}
	if _, e = markDeleted(ctx, tx, c.ID); e != nil {
		return nil, e
	}
	if e = s.tellOfRemoval(ctx, tx, u.User.ID, c, reason, note); e != nil {
		return nil, e
	}
	if e = tx.Commit(ctx); e != nil {
		return nil, e
	}
	s.rulesAfterChartChange(ctx)
	return operations.Done()
}

// tellOfRemoval tells the chart's owners that it was removed and why, but neither the manager
// who did it, should they be one, nor the system account. The owners do not learn who it was.
func (s *Server) tellOfRemoval(ctx context.Context, tx pgx.Tx, manager string, c Chart, reason, note string) error {
	rows, e := tx.Query(ctx, `SELECT id,nickname FROM net.users WHERE id=ANY($1) AND id<>$2 AND id<>$3`, c.OwnerIDs, manager, account.SystemUserID)
	if e != nil {
		return e
	}
	type owner struct{ ID, Nickname string }
	owners, e := pgx.CollectRows(rows, pgx.RowToStructByPos[owner])
	if e != nil {
		return e
	}
	for _, o := range owners {
		// The chart is gone, so the notice names it instead of pointing at it.
		data := map[string]any{"title": c.Title, "reason": reason, "note": note}
		if e = s.notices().Notify(ctx, tx, Notice{Recipient: o.ID, Kind: "chart_removed", Data: data}); e != nil {
			return e
		}
		if e = mail.Queue(ctx, tx, o.ID, removalMail(o.Nickname, c.Title, reason, note, s.Config.Origin)); e != nil {
			return e
		}
	}
	return nil
}

// removalOperations declares the route a manager removes a chart by.
func (s *Server) removalOperations(api huma.API) {
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "removeChart",
		Method:      http.MethodPost,
		Path:        "/charts/{id}/removal",
		Tags:        []string{"Charts"},
		Summary:     "Remove a chart that breaks the rules",
		Description: "Only the source's managers may call it. Deletes the chart as `DELETE /sources/{source}/charts/{id}` does, and tells its owners why: each gets a notice of kind `chart_removed` and, once the account center has sent it, a mail to their confirmed address. A manager who is an owner is not told of their own removal.",
		Responses: map[string]*huma.Response{
			"200": {Description: "Deleted; the owners are being told"},
			"403": operations.Problem("`CSRF_INVALID`, `FORBIDDEN` (not a manager)"),
			"404": operations.Problem("`CHART_NOT_FOUND`"),
			"422": operations.Problem("`REMOVAL_REASON_INVALID`, `REMOVAL_NOTE_INVALID` (over 500 characters, or missing with `other`)"),
		},
	}, true), s.removeForRule)
}

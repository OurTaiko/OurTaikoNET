package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"ourtaiko.dev/net/internal/files"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/notices"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// Collaboration is an invitation as its chart's owners see it. An accepted
// recipient may have left since; the record keeps what they answered.
// RespondedAt is when it was answered or revoked; RevokedBy who revoked it.
type Collaboration struct {
	ID          string                     `json:"id"`
	Status      string                     `json:"status" enum:"pending,accepted,declined,revoked"`
	CreatedAt   time.Time                  `json:"createdAt"`
	RespondedAt *time.Time                 `json:"respondedAt" nullable:"true" doc:"When it was answered or revoked; null while pending."`
	Inviter     *notices.NotificationActor `json:"inviter"`
	Recipient   *notices.NotificationActor `json:"recipient"`
	RevokedBy   *notices.NotificationActor `json:"revokedBy" null:"true" doc:"The owner who revoked it; null unless revoked."`
}

type listChartCollaborationsResponse struct {
	Items []Collaboration `json:"items"`
}

// listCollaborations shows a chart's owners every invitation sent for it, so
// an invitation is not lost once the dialog that sent it closes. Pending ones
// come first, then the most recent; older history is cut at 100.
func (s *Server) listCollaborations(ctx context.Context, in *ChartRef) (*operations.Answer[listChartCollaborationsResponse], error) {
	u, err := s.user(ctx, false)
	if err != nil {
		return nil, err
	}
	var owners []string
	e := s.DB.QueryRow(ctx, `SELECT owner_ids FROM charts c WHERE c.id=$1 AND `+liveChart, in.ID).Scan(&owners)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, web.NewProblem(404, "CHART_NOT_FOUND", "作品不存在")
	}
	if e != nil {
		return nil, e
	}
	if !slices.Contains(owners, u.User.ID) {
		return nil, web.NewProblem(403, "FORBIDDEN", "只有所有者可以查看邀请")
	}
	rows, e := s.DB.Query(ctx, `SELECT id,status,created_at,responded_at,inviter_id,recipient_id,revoked_by FROM chart_collaborations
 WHERE chart_id=$1 ORDER BY status='pending' DESC,created_at DESC,id LIMIT 100`, in.ID)
	if e != nil {
		return nil, e
	}
	items := []Collaboration{}
	users := []string{}
	for rows.Next() {
		var c Collaboration
		var inviter, recipient string
		var revoker *string
		if e = rows.Scan(&c.ID, &c.Status, &c.CreatedAt, &c.RespondedAt, &inviter, &recipient, &revoker); e != nil {
			rows.Close()
			return nil, e
		}
		c.Inviter, c.Recipient = &notices.NotificationActor{ID: inviter}, &notices.NotificationActor{ID: recipient}
		users = append(users, inviter, recipient)
		if revoker != nil {
			c.RevokedBy = &notices.NotificationActor{ID: *revoker}
			users = append(users, *revoker)
		}
		items = append(items, c)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	if len(users) > 0 {
		profiles := s.publicProfiles(ctx, users)
		for _, c := range items {
			for _, a := range []*notices.NotificationActor{c.Inviter, c.Recipient, c.RevokedBy} {
				if a == nil {
					continue
				}
				p := profiles[a.ID]
				a.Nickname, a.AvatarPath = p.Nickname, files.Path(p.AvatarURL)
			}
		}
	}
	return operations.With(listChartCollaborationsResponse{items}), nil
}

// invitationsPerDay bounds the new invitations one user sends in a day, on all charts together.
const invitationsPerDay = 20

// lockInvitations serializes the per-sender limit across different charts without taking a user lock.
func lockInvitations(ctx context.Context, tx pgx.Tx, inviter string) error {
	_, e := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,37))`, inviter)
	return e
}

// invitationsLeft is how many more invitations inviter may send today.
func invitationsLeft(ctx context.Context, db rowScanner, inviter string) (left int, e error) {
	e = db.QueryRow(ctx, `SELECT $2-count(*) FROM chart_collaborations WHERE inviter_id=$1 AND created_at>now()-interval '1 day'`, inviter, invitationsPerDay).Scan(&left)
	return
}

func sendInvitation(ctx context.Context, tx pgx.Tx, chart, inviter, recipient string) (string, error) {
	invitation := web.NewID()
	_, e := tx.Exec(ctx, `INSERT INTO chart_collaborations(id,chart_id,inviter_id,recipient_id) VALUES($1,$2,$3,$4)`, invitation, chart, inviter, recipient)
	if e == nil {
		// Actionable invitations are always delivered, independently of social-notice mutes.
		_, e = tx.Exec(ctx, `INSERT INTO notifications(id,recipient_id,kind,actor_id,chart_id,collaboration_id) VALUES($1,$2,'chart_collaboration',$3,$4,$5)`, web.NewID(), recipient, inviter, chart, invitation)
	}
	return invitation, e
}

// invitable reports whether id can be asked to co-create a chart.
func invitable(id string) bool { return account.ValidSubject(id) && id != account.SystemUserID }

// uploadCollaborators reads the co-creators chosen with a new upload, a JSON
// array of user IDs, and applies the checks of inviteCollaborator while the
// uploader is still there to be told. They are invited once the chart is published.
func (s *Server) uploadCollaborators(w http.ResponseWriter, r *http.Request, raw, uploader string) ([]string, bool) {
	if raw == "" {
		return nil, true
	}
	var ids []string
	if json.Unmarshal([]byte(raw), &ids) != nil {
		problem(w, 400, "USER_INVALID", "共同创作者必须为用户 ID 数组")
		return nil, false
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) == 0 {
		return nil, true
	}
	if s.source().Official {
		problem(w, 409, "OFFICIAL_CHART", "官方谱面没有共同创作者")
		return nil, false
	}
	if slices.ContainsFunc(ids, func(id string) bool { return !invitable(id) }) {
		problem(w, 400, "USER_INVALID", "请选择有效的用户")
		return nil, false
	}
	if slices.Contains(ids, uploader) {
		problem(w, 409, "ALREADY_OWNER", "你已经是所有者，不需要邀请自己")
		return nil, false
	}
	var known int
	if e := s.DB.QueryRow(r.Context(), `SELECT count(*) FROM users WHERE id=ANY($1)`, ids).Scan(&known); e != nil {
		internal(w, e)
		return nil, false
	}
	if known != len(ids) {
		problem(w, 404, "USER_NOT_FOUND", "用户尚未加入本站")
		return nil, false
	}
	left, e := invitationsLeft(r.Context(), s.DB, uploader)
	if e != nil {
		internal(w, e)
		return nil, false
	}
	if len(ids) > left {
		problem(w, 429, "RATE_LIMITED", "今天发送的邀请过多，请减少共同创作者或稍后再试")
		return nil, false
	}
	return ids, true
}

// inviteOnPublish sends a new chart's invitations in the transaction that
// publishes it. uploadCollaborators checked them when the upload was accepted;
// what changed while it waited is skipped rather than failing the upload: an
// account removed since, and invitations beyond the day's limit that other
// requests used up in the meantime.
func inviteOnPublish(ctx context.Context, tx pgx.Tx, chart, inviter string, recipients []string) error {
	if len(recipients) == 0 {
		return nil
	}
	if e := lockInvitations(ctx, tx, inviter); e != nil {
		return e
	}
	left, e := invitationsLeft(ctx, tx, inviter)
	if e != nil {
		return e
	}
	rows, e := tx.Query(ctx, `SELECT id FROM users WHERE id=ANY($1) ORDER BY id`, recipients)
	if e != nil {
		return e
	}
	present, e := pgx.CollectRows(rows, pgx.RowTo[string])
	if e != nil {
		return e
	}
	for _, recipient := range present[:max(0, min(left, len(present)))] {
		if _, e = sendInvitation(ctx, tx, chart, inviter, recipient); e != nil {
			return e
		}
	}
	return nil
}

type inviteChartCollaboratorInput struct {
	ChartRef
	Body struct {
		UserID string `json:"userId" pattern:"^[0-9a-f]{32}$" doc:"The user to invite; must have signed in to the site before."`
	}
}

// inviteChartCollaboratorResponse is an invitation waiting for its recipient.
type inviteChartCollaboratorResponse struct {
	ID     string `json:"id" doc:"The invitation's ID."`
	Status string `json:"status" const:"pending"`
}

// inviteChartCollaboratorOutput is 201 for an invitation sent, 200 for one already waiting.
type inviteChartCollaboratorOutput struct {
	Status int
	Body   inviteChartCollaboratorResponse
}

type revokeChartCollaborationInput struct {
	ChartRef
	Invitation string `path:"invitation" doc:"Invitation ID, from the list or from the invitation's creation."`
}

type revokeChartCollaborationResponse struct {
	Status string `json:"status" const:"revoked"`
}

type leaveChartResponse struct {
	OwnerIDs []string `json:"ownerIds" doc:"The chart's owners after leaving, uploader first."`
}

// Invitations grant nothing until the recipient explicitly accepts. Every
// transition locks the chart first, serializing invitations, acceptance and deletion.
func (s *Server) inviteCollaborator(ctx context.Context, in *inviteChartCollaboratorInput) (*inviteChartCollaboratorOutput, error) {
	u, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	req := in.Body
	if !invitable(req.UserID) {
		return nil, web.NewProblem(400, "USER_INVALID", "请选择有效的用户")
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	var owners []string
	e = tx.QueryRow(ctx, `SELECT owner_ids FROM charts c WHERE c.id=$1 AND `+liveChart+` FOR UPDATE`, in.ID).Scan(&owners)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, web.NewProblem(404, "CHART_NOT_FOUND", "作品不存在")
	}
	if e != nil {
		return nil, e
	}
	if !slices.Contains(owners, u.User.ID) {
		return nil, web.NewProblem(403, "FORBIDDEN", "只有所有者可以邀请共同创作者")
	}
	if slices.Contains(owners, req.UserID) {
		return nil, web.NewProblem(409, "ALREADY_OWNER", "该用户已经是所有者")
	}
	var exists bool
	e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id=$1)`, req.UserID).Scan(&exists)
	if e != nil {
		return nil, e
	}
	if !exists {
		return nil, web.NewProblem(404, "USER_NOT_FOUND", "用户尚未加入本站")
	}
	var invitation string
	e = tx.QueryRow(ctx, `SELECT id FROM chart_collaborations WHERE chart_id=$1 AND recipient_id=$2 AND status='pending'`, in.ID, req.UserID).Scan(&invitation)
	if e == nil {
		return &inviteChartCollaboratorOutput{http.StatusOK, inviteChartCollaboratorResponse{invitation, "pending"}}, nil
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return nil, e
	}
	if e = lockInvitations(ctx, tx, u.User.ID); e != nil {
		return nil, e
	}
	left, e := invitationsLeft(ctx, tx, u.User.ID)
	if e != nil {
		return nil, e
	}
	if left < 1 {
		return nil, web.NewProblem(429, "RATE_LIMITED", "今天发送的邀请过多，请稍后再试")
	}
	invitation, e = sendInvitation(ctx, tx, in.ID, u.User.ID, req.UserID)
	if e == nil {
		e = tx.Commit(ctx)
	}
	if e != nil {
		return nil, e
	}
	return &inviteChartCollaboratorOutput{http.StatusCreated, inviteChartCollaboratorResponse{invitation, "pending"}}, nil
}

// revokeCollaboration lets any owner withdraw a pending invitation, theirs or
// another owner's. The record stays as revoked; the recipient's notice is
// marked read and shows the revocation, and can no longer be accepted.
func (s *Server) revokeCollaboration(ctx context.Context, in *revokeChartCollaborationInput) (*operations.Answer[revokeChartCollaborationResponse], error) {
	u, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	// The chart lock serializes this with the recipient accepting.
	var owners []string
	e = tx.QueryRow(ctx, `SELECT owner_ids FROM charts c WHERE c.id=$1 AND `+liveChart+` FOR UPDATE`, in.ID).Scan(&owners)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, web.NewProblem(404, "CHART_NOT_FOUND", "作品不存在")
	}
	if e != nil {
		return nil, e
	}
	if !slices.Contains(owners, u.User.ID) {
		return nil, web.NewProblem(403, "FORBIDDEN", "只有所有者可以撤回邀请")
	}
	var status string
	e = tx.QueryRow(ctx, `SELECT status FROM chart_collaborations WHERE id=$1 AND chart_id=$2 FOR UPDATE`, in.Invitation, in.ID).Scan(&status)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, web.NewProblem(404, "INVITATION_NOT_FOUND", "邀请不存在")
	}
	if e != nil {
		return nil, e
	}
	switch status {
	case "revoked":
		return operations.With(revokeChartCollaborationResponse{status}), nil
	case "pending":
	default:
		return nil, web.NewProblem(409, "INVITATION_RESOLVED", "对方已经回复，不能撤回")
	}
	_, e = tx.Exec(ctx, `UPDATE chart_collaborations SET status='revoked',responded_at=now(),revoked_by=$2 WHERE id=$1`, in.Invitation, u.User.ID)
	if e == nil {
		_, e = tx.Exec(ctx, `UPDATE notifications SET read_at=COALESCE(read_at,now()) WHERE collaboration_id=$1`, in.Invitation)
	}
	if e == nil {
		e = tx.Commit(ctx)
	}
	if e != nil {
		return nil, e
	}
	return operations.With(revokeChartCollaborationResponse{"revoked"}), nil
}

type respondToCollaborationInvitationInput struct {
	ID   string `path:"id" doc:"ID of the invitation's notification."`
	Body struct {
		Accept *bool `json:"accept" required:"true" nullable:"false"`
	}
}

type respondToCollaborationInvitationResponse struct {
	Status string `json:"status" enum:"accepted,declined"`
}

func (s *Server) respondCollaboration(ctx context.Context, in *respondToCollaborationInvitationInput) (*operations.Answer[respondToCollaborationInvitationResponse], error) {
	u, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	req := in.Body
	if req.Accept == nil {
		return nil, web.NewProblem(400, "REQUEST_INVALID", "缺少 accept")
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	var chartID, invitation string
	e = tx.QueryRow(ctx, `SELECT chart_id,collaboration_id FROM notifications WHERE id=$1 AND recipient_id=$2 AND kind='chart_collaboration'`, in.ID, u.User.ID).Scan(&chartID, &invitation)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, web.NewProblem(404, "NOTIFICATION_NOT_FOUND", "邀请不存在")
	}
	if e != nil {
		return nil, e
	}
	var owners []string
	e = tx.QueryRow(ctx, `SELECT owner_ids FROM charts c WHERE c.id=$1 AND `+liveChart+` FOR UPDATE`, chartID).Scan(&owners)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, web.NewProblem(404, "CHART_NOT_FOUND", "作品不存在")
	}
	if e != nil {
		return nil, e
	}
	var status, inviter string
	e = tx.QueryRow(ctx, `SELECT status,inviter_id FROM chart_collaborations WHERE id=$1 AND recipient_id=$2 FOR UPDATE`, invitation, u.User.ID).Scan(&status, &inviter)
	if e != nil {
		return nil, e
	}
	desired := "declined"
	if *req.Accept {
		desired = "accepted"
	}
	if status == "revoked" {
		return nil, web.NewProblem(409, "INVITATION_REVOKED", "邀请已被撤回")
	}
	if status != "pending" && status != desired {
		return nil, web.NewProblem(409, "INVITATION_RESOLVED", "邀请已经处理")
	}
	joined := false
	if status == "pending" {
		if *req.Accept {
			if !slices.Contains(owners, inviter) {
				return nil, web.NewProblem(409, "INVITATION_INVALID", "邀请者已不是所有者")
			}
			if !slices.Contains(owners, u.User.ID) {
				_, e = tx.Exec(ctx, `UPDATE charts SET owner_ids=array_append(owner_ids,$2::text) WHERE id=$1`, chartID, u.User.ID)
				joined = true
			}
		}
		if e == nil {
			_, e = tx.Exec(ctx, `UPDATE chart_collaborations SET status=$2,responded_at=now() WHERE id=$1`, invitation, desired)
		}
	}
	if e == nil {
		_, e = tx.Exec(ctx, `UPDATE notifications SET read_at=COALESCE(read_at,now()) WHERE id=$1 AND recipient_id=$2`, in.ID, u.User.ID)
	}
	if e == nil {
		e = tx.Commit(ctx)
	}
	if e != nil {
		return nil, e
	}
	// The chart counts as an upload of each of its owners: one more now.
	if joined {
		s.rulesAfterChartChange(ctx)
	}
	return operations.With(respondToCollaborationInvitationResponse{desired}), nil
}

// leaveChart lets an owner give up a co-owned chart. The last owner cannot
// leave: a chart always has an owner, and a sole owner deletes it instead.
func (s *Server) leaveChart(ctx context.Context, in *ChartRef) (*operations.Answer[leaveChartResponse], error) {
	u, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	// The chart lock serializes this with invitations being accepted and with
	// other owners leaving, so two owners cannot both leave a chart of two.
	var owners []string
	e = tx.QueryRow(ctx, `SELECT owner_ids FROM charts c WHERE c.id=$1 AND `+liveChart+` FOR UPDATE`, in.ID).Scan(&owners)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, web.NewProblem(404, "CHART_NOT_FOUND", "作品不存在")
	}
	if e != nil {
		return nil, e
	}
	if !slices.Contains(owners, u.User.ID) {
		return nil, web.NewProblem(403, "FORBIDDEN", "你不是这个作品的所有者")
	}
	if len(owners) < 2 {
		return nil, web.NewProblem(409, "LAST_OWNER", "你是唯一的所有者，不能放弃；如不再需要可以删除作品")
	}
	e = tx.QueryRow(ctx, `UPDATE charts SET owner_ids=array_remove(owner_ids,$2::text) WHERE id=$1 RETURNING owner_ids`, in.ID, u.User.ID).Scan(&owners)
	if e == nil {
		e = tx.Commit(ctx)
	}
	if e != nil {
		return nil, e
	}
	return operations.With(leaveChartResponse{owners}), nil
}

// collaborationOperations declares a chart's co-creator invitations.
func (s *Server) collaborationOperations(api huma.API) {
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:   "inviteChartCollaborator",
		Method:        http.MethodPost,
		Path:          "/charts/{id}/collaborations",
		Tags:          []string{"Charts"},
		DefaultStatus: http.StatusCreated,
		Summary:       "Invite a co-creator to a chart",
		Description:   "Only the chart's owners may call it. Sends the user an invitation notification; they become an owner only once they accept it. Inviting someone who already has a pending invitation for the chart answers that invitation with `200`. A user may send at most 20 new invitations a day over all charts. Official charts belong to the system account, so nobody can invite to them.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The user already has a pending invitation for this chart",
				Content: map[string]*huma.MediaType{"application/json": {Schema: operations.Ref("InviteChartCollaboratorResponse")}}},
			"201": {Description: "Invitation sent"},
			"400": operations.Problem("`USER_INVALID` (`userId` is not a user ID, or is the system account)"),
			"403": operations.Problem("`CSRF_INVALID`, `FORBIDDEN` (not an owner)"),
			"404": operations.Problem("`CHART_NOT_FOUND`, `USER_NOT_FOUND` (the user has never signed in to the site)"),
			"409": operations.Problem("`ALREADY_OWNER`"),
			"429": operations.Problem("`RATE_LIMITED` (20 invitations sent in the last day)"),
		},
	}, true), s.inviteCollaborator)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "revokeChartCollaboration",
		Method:      http.MethodDelete,
		Path:        "/charts/{id}/collaborations/{invitation}",
		Tags:        []string{"Charts"},
		Summary:     "Revoke a pending co-creator invitation",
		Description: "Only the chart's owners may call it; any owner may revoke an invitation, their own or another owner's. The invitation stays in the list as `revoked` and can no longer be accepted. Revoking an already revoked invitation succeeds.",
		Responses: map[string]*huma.Response{
			"200": {Description: "Revoked"},
			"403": operations.Problem("`CSRF_INVALID`, `FORBIDDEN` (not an owner)"),
			"404": operations.Problem("`CHART_NOT_FOUND`, `INVITATION_NOT_FOUND`"),
			"409": operations.Problem("`INVITATION_RESOLVED` (the recipient has already accepted or declined)"),
		},
	}, true), s.revokeCollaboration)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "leaveChart",
		Method:      http.MethodDelete,
		Path:        "/charts/{id}/owners/me",
		Tags:        []string{"Charts"},
		Summary:     "Give up ownership of a co-owned chart",
		Description: "Only an owner of the chart may call it. Removes the signed-in user from the chart's owners. The last owner cannot leave; a sole owner deletes the chart instead.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The remaining owners"},
			"403": operations.Problem("`CSRF_INVALID`, `FORBIDDEN` (not an owner)"),
			"404": operations.Problem("`CHART_NOT_FOUND`"),
			"409": operations.Problem("`LAST_OWNER`"),
		},
	}, true), s.leaveChart)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "listChartCollaborations",
		Method:      http.MethodGet,
		Path:        "/charts/{id}/collaborations",
		Tags:        []string{"Charts"},
		Summary:     "List a chart's co-creator invitations",
		Description: "Only the chart's owners may call it (a source manager who is not an owner may not). Every invitation sent for the chart: pending ones first, then the most recent, at most 100.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The invitations"},
			"403": operations.Problem("`FORBIDDEN` (not an owner)"),
			"404": operations.Problem("`CHART_NOT_FOUND`"),
		},
	}, false), s.listCollaborations)
}

func init() {
	operations.Describe(Collaboration{}, "A co-creator invitation as the chart's owners see it. An accepted recipient may have left the chart since.")
}

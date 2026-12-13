package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/files"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// Notification kinds the server emits, in the order the settings page lists
// them. A new event registers its kind here and calls notify. As on Fanmade.
var notificationKinds = []string{
	"comment_reply",   // someone replied to the recipient's comment
	"chart_comment",   // someone commented on the recipient's song
	"chart_upvotes",   // the recipient's song reached an upvote milestone
	"dan_comment",     // someone commented on the recipient's 段位 course
	"dan_upvotes",     // the recipient's course reached an upvote milestone
	"comment_upvotes", // the recipient's comment reached an upvote milestone
	"comment_removed", // an administrator removed the recipient's comment
	"followed_chart",  // someone the recipient follows published a song
}

// Kinds about the recipient's own content. They are not listed in the
// settings and cannot be muted: the notice is the only report of the outcome.
var systemNotificationKinds = []string{
	"upload_result",     // an upload the recipient did not wait for was published or failed
	"playlist_removed",  // an administrator deleted the recipient's public playlist
	"dan_change_result", // a manager approved or returned a change the recipient's fixed 段位 course was asked
}

// Upvote counts that notify the author, as Reddit does, instead of every vote.
var upvoteMilestones = []int{5, 10, 25, 50, 100, 250, 500, 1000, 2500, 5000, 10000}

// Notice is one event for one recipient. Empty or zero IDs mean "not linked".
type Notice struct {
	// DanID links a 段位 course instead of a song.
	Recipient, Kind, Actor, ChartID, CommentID, DanID string
	// DedupeKey makes the event notify the recipient at most once.
	DedupeKey string
	Data      map[string]any
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// notify records a notice in the caller's transaction. Nobody is notified
// about their own actions, and muted kinds are skipped.
func notify(ctx context.Context, db execer, n Notice) error {
	if n.Recipient == "" || n.Recipient == n.Actor || n.Recipient == account.SystemUserID {
		return nil
	}
	if !slices.Contains(notificationKinds, n.Kind) && !slices.Contains(systemNotificationKinds, n.Kind) {
		return errors.New("unregistered notification kind " + n.Kind)
	}
	data := n.Data
	if data == nil {
		data = map[string]any{}
	}
	raw, e := json.Marshal(data)
	if e != nil {
		return e
	}
	_, e = db.Exec(ctx, `INSERT INTO notifications(id,recipient_id,kind,actor_id,chart_id,dan_id,comment_id,data,dedupe_key)
	 SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9 WHERE NOT EXISTS(SELECT 1 FROM notification_mutes WHERE user_id=$2 AND kind=$3)
	 ON CONFLICT(recipient_id,dedupe_key) WHERE dedupe_key IS NOT NULL DO NOTHING`,
		web.NewID(), n.Recipient, n.Kind, nullable(n.Actor), nullable(n.ChartID), nullable(n.DanID), nullable(n.CommentID), raw, nullable(n.DedupeKey))
	return e
}

// notifyFollowers tells everyone who follows owner that they published the chart, in the
// caller's transaction: one notice each, none for a follower who muted the kind.
func notifyFollowers(ctx context.Context, db execer, owner, chart string) error {
	_, e := db.Exec(ctx, `INSERT INTO notifications(id,recipient_id,kind,actor_id,chart_id,dedupe_key)
 SELECT replace(gen_random_uuid()::text,'-',''),f.follower_id,'followed_chart',$1,$2,'followed_chart:'||$2 FROM net.follows f
 WHERE f.followee_id=$1 AND NOT EXISTS(SELECT 1 FROM notification_mutes m WHERE m.user_id=f.follower_id AND m.kind='followed_chart')
 ON CONFLICT(recipient_id,dedupe_key) WHERE dedupe_key IS NOT NULL DO NOTHING`, owner, chart)
	return e
}

// notifyUpvoteMilestone notifies an author when an upvote count lands exactly
// on a milestone. link names the chart, course and comment; the dedupe key
// keeps a withdrawn and recast vote quiet.
func notifyUpvoteMilestone(ctx context.Context, db execer, kind, recipient string, link Notice, upvotes int) error {
	if !slices.Contains(upvoteMilestones, upvotes) {
		return nil
	}
	target := link.CommentID
	if target == "" {
		target = link.ChartID
	}
	if target == "" {
		target = "dan" + link.DanID
	}
	link.Recipient, link.Kind = recipient, kind
	link.DedupeKey, link.Data = kind+":"+target+":"+strconv.Itoa(upvotes), map[string]any{"upvotes": upvotes}
	return notify(ctx, db, link)
}

type NotificationActor struct {
	ID         string `json:"id" doc:"User ID."`
	Nickname   string `json:"nickname"`
	AvatarPath string `json:"avatarPath" doc:"The user's avatar, a path under the distribution root, see GET /distribution/source; empty when they have none."`
}

// NotificationChart is the song a notice is about, by its ID: the website reads the chart for
// its names in each language.
type NotificationChart struct {
	ID string `json:"id"`
}
type NotificationDan struct {
	ID    string            `json:"id"`
	Title map[string]string `json:"title" nullable:"true" doc:"The course's title in each language."`
}
type NotificationComment struct {
	ID       string  `json:"id"`
	ParentID *string `json:"parentId" nullable:"true"`
	Excerpt  string  `json:"excerpt" doc:"The first 200 characters of the comment."`
}
type Notification struct {
	ID        string               `json:"id"`
	Kind      string               "json:\"kind\" doc:\"What happened: `comment_reply`, `chart_comment`, `chart_upvotes`, `dan_comment`, `dan_upvotes`, `comment_upvotes`, `comment_removed`, `followed_chart`, `upload_result`, `playlist_removed`, `dan_change_result` or `chart_collaboration`. Clients should pass over kinds they do not know.\""
	CreatedAt time.Time            `json:"createdAt"`
	Read      bool                 `json:"read"`
	Actor     *NotificationActor   `json:"actor" null:"true" doc:"Who did it; null when nobody is named."`
	Chart     *NotificationChart   `json:"chart" null:"true"`
	Dan       *NotificationDan     `json:"dan" null:"true"`
	Comment   *NotificationComment `json:"comment" null:"true"`
	Data      map[string]any       "json:\"data\" doc:\"Details by kind, an empty object when there are none. Upvote milestones: `upvotes`. `upload_result`: `title`, `status` (`published`, `updated` or `failed`), and `code` when failed or `failedFiles` when some files were not kept. `playlist_removed`: `name`. `dan_change_result`: `approved`, `reply`. `chart_collaboration`: `status` of the invitation (`pending`, `accepted`, `declined` or `revoked`).\""
}
type NotificationPage struct {
	Items    []Notification `json:"items"`
	Total    int            `json:"total" doc:"Notices matching the filter."`
	Unread   int            `json:"unread" doc:"The caller's unread notices, whatever the filter."`
	Page     int            `json:"page"`
	PageSize int            `json:"pageSize" const:"20"`
}

const notificationPageSize = 20

// listNotificationsInput is GET /me/notifications's.
type listNotificationsInput struct {
	Filter string `query:"filter" enum:"all,unread" default:"all"`
	operations.Page
}

type countUnreadNotificationsResponse struct {
	Count int `json:"count"`
}

// Notices about charts that are no longer public or comments that were deleted
// stay stored but are not shown; n is the notice, $1 the recipient. A chart that is not
// published but not deleted either (a draft, a hidden chart) is still there for its owners and
// for whoever is invited to become one.
const visibleNotification = `n.recipient_id=$1
 AND (n.chart_id IS NULL OR EXISTS(SELECT 1 FROM charts c WHERE c.id=n.chart_id AND (` + publishedChart + `
   OR (` + liveChart + ` AND (n.kind='chart_collaboration' OR c.owner_ids @> ARRAY[n.recipient_id])))))
 AND (n.dan_id IS NULL OR EXISTS(SELECT 1 FROM dan_courses d WHERE d.id=n.dan_id AND d.status='published'))
 AND (n.comment_id IS NULL OR EXISTS(SELECT 1 FROM comments m WHERE m.id=n.comment_id AND m.deleted_at IS NULL AND m.removed_at IS NULL))`

func (s *Server) listNotifications(ctx context.Context, in *listNotificationsInput) (*operations.Answer[NotificationPage], error) {
	u, e := s.user(ctx, false)
	if e != nil {
		return nil, e
	}
	page := in.Page.Page
	filter := visibleNotification
	if in.Filter == "unread" {
		filter += ` AND n.read_at IS NULL`
	}
	tx, e := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	result := NotificationPage{Items: []Notification{}, Page: page, PageSize: notificationPageSize}
	e = tx.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE n.read_at IS NULL) FROM notifications n WHERE `+visibleNotification, u.User.ID).Scan(&result.Total, &result.Unread)
	if e == nil && filter != visibleNotification {
		result.Total = result.Unread
	}
	if e != nil {
		return nil, e
	}
	rows, e := tx.Query(ctx, `SELECT n.id,n.kind,n.created_at,n.read_at IS NOT NULL,n.actor_id,n.chart_id,n.dan_id,d.title,n.comment_id,m.parent_id,left(m.body,200),n.data || CASE WHEN i.id IS NULL THEN '{}'::jsonb ELSE jsonb_build_object('status',i.status) END
	 FROM notifications n LEFT JOIN dan_courses d ON d.id=n.dan_id LEFT JOIN comments m ON m.id=n.comment_id LEFT JOIN chart_collaborations i ON i.id=n.collaboration_id
	 WHERE `+filter+` ORDER BY n.created_at DESC,n.id LIMIT $2 OFFSET $3`, u.User.ID, notificationPageSize, (page-1)*notificationPageSize)
	if e != nil {
		return nil, e
	}
	actors := []string{}
	for rows.Next() {
		var n Notification
		var actor, chartID, commentID, parentID, excerpt *string
		var danID *string
		var danTitle []byte
		if e = rows.Scan(&n.ID, &n.Kind, &n.CreatedAt, &n.Read, &actor, &chartID, &danID, &danTitle, &commentID, &parentID, &excerpt, &n.Data); e != nil {
			rows.Close()
			return nil, e
		}
		if actor != nil {
			n.Actor = &NotificationActor{ID: *actor}
			actors = append(actors, *actor)
		}
		if chartID != nil {
			n.Chart = &NotificationChart{ID: *chartID}
		}
		if danID != nil && len(danTitle) > 0 {
			n.Dan = &NotificationDan{ID: *danID}
			json.Unmarshal(danTitle, &n.Dan.Title)
		}
		if commentID != nil && excerpt != nil {
			n.Comment = &NotificationComment{ID: *commentID, ParentID: parentID, Excerpt: *excerpt}
		}
		result.Items = append(result.Items, n)
	}
	rows.Close()
	if e = rows.Err(); e == nil {
		e = tx.Commit(ctx)
	}
	if e != nil {
		return nil, e
	}
	if len(actors) > 0 {
		profiles := s.publicProfiles(ctx, actors)
		for _, n := range result.Items {
			if n.Actor != nil {
				p := profiles[n.Actor.ID]
				n.Actor.Nickname, n.Actor.AvatarPath = p.Nickname, files.Path(p.AvatarURL)
			}
		}
	}
	return operations.With(result), nil
}

func (s *Server) unreadNotifications(ctx context.Context, _ *struct{}) (*operations.Answer[countUnreadNotificationsResponse], error) {
	u, e := s.user(ctx, false)
	if e != nil {
		return nil, e
	}
	var count int
	if e := s.DB.QueryRow(ctx, `SELECT count(*) FROM notifications n WHERE `+visibleNotification+` AND n.read_at IS NULL`, u.User.ID).Scan(&count); e != nil {
		return nil, e
	}
	return operations.With(countUnreadNotificationsResponse{count}), nil
}

// readAllNotifications marks the listed notices read, or all of them when the
// request names none.
// NotificationRef names one of the caller's notices.
type NotificationRef struct {
	ID string `path:"id" doc:"Notification ID."`
}

type markNotificationsReadInput struct {
	Body struct {
		IDs []string `json:"ids" required:"false" nullable:"true" maxItems:"100" doc:"Notices to mark read; leave out (or null) for all. An empty array marks none."`
	}
}

func (s *Server) readAllNotifications(ctx context.Context, in *markNotificationsReadInput) (*operations.Answer[operations.OK], error) {
	u, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	ids := in.Body.IDs
	if len(ids) > 100 {
		return nil, web.NewProblem(400, "REQUEST_INVALID", "一次最多标记 100 条通知")
	}
	if ids == nil {
		_, err = s.DB.Exec(ctx, `UPDATE notifications SET read_at=now() WHERE recipient_id=$1 AND read_at IS NULL`, u.User.ID)
	} else {
		_, err = s.DB.Exec(ctx, `UPDATE notifications SET read_at=now() WHERE recipient_id=$1 AND read_at IS NULL AND id=ANY($2)`, u.User.ID, ids)
	}
	if err != nil {
		return nil, err
	}
	return operations.Done()
}

type markNotificationInput struct {
	NotificationRef
	Body struct {
		Read *bool `json:"read" required:"true" nullable:"false"`
	}
}

func (s *Server) markNotification(ctx context.Context, in *markNotificationInput) (*operations.Answer[operations.OK], error) {
	u, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	if in.Body.Read == nil {
		return nil, web.NewProblem(400, "REQUEST_INVALID", "缺少 read")
	}
	tag, err := s.DB.Exec(ctx, `UPDATE notifications SET read_at=CASE WHEN $3 THEN COALESCE(read_at,now()) END WHERE id=$1 AND recipient_id=$2`, in.ID, u.User.ID, *in.Body.Read)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, web.NewProblem(404, "NOTIFICATION_NOT_FOUND", "通知不存在")
	}
	return operations.Done()
}

func (s *Server) dismissNotification(ctx context.Context, in *NotificationRef) (*operations.Answer[operations.OK], error) {
	u, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	tag, err := s.DB.Exec(ctx, `DELETE FROM notifications n WHERE id=$1 AND recipient_id=$2 AND NOT EXISTS(SELECT 1 FROM chart_collaborations i WHERE i.id=n.collaboration_id AND i.status='pending')`, in.ID, u.User.ID)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, web.NewProblem(404, "NOTIFICATION_NOT_FOUND", "通知不存在")
	}
	return operations.Done()
}

// NotificationSetting is whether a player gets a kind of notice.
type NotificationSetting struct {
	Kind    string `json:"kind" schema:"MutableNotificationKind"`
	Enabled bool   `json:"enabled"`
}

// NotificationSettings is every mutable kind of notice, in the order the settings page lists
// them, with whether the player gets it.
type NotificationSettings struct {
	Items []NotificationSetting `json:"items" doc:"Every mutable kind, in the order the settings page lists them."`
}

// settingsOf is every mutable kind of notice with whether user has it on.
func (s *Server) settingsOf(ctx context.Context, user string) (NotificationSettings, error) {
	rows, e := s.DB.Query(ctx, `SELECT kind FROM notification_mutes WHERE user_id=$1`, user)
	if e != nil {
		return NotificationSettings{}, e
	}
	muted, e := pgx.CollectRows(rows, pgx.RowTo[string])
	if e != nil {
		return NotificationSettings{}, e
	}
	items := make([]NotificationSetting, len(notificationKinds))
	for i, kind := range notificationKinds {
		items[i] = NotificationSetting{kind, !slices.Contains(muted, kind)}
	}
	return NotificationSettings{items}, nil
}

func (s *Server) notificationSettings(ctx context.Context, _ *struct{}) (*operations.Answer[NotificationSettings], error) {
	u, e := s.user(ctx, false)
	if e != nil {
		return nil, e
	}
	settings, e := s.settingsOf(ctx, u.User.ID)
	if e != nil {
		return nil, e
	}
	return operations.With(settings), nil
}

// NotificationSettingsPatch is {"<kind>": true|false, ...}; omitted kinds keep their setting.
type NotificationSettingsPatch map[string]bool

// Schema describes the patch as a map from mutable kinds.
func (NotificationSettingsPatch) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{
		Type:                 "object",
		Description:          "A map of notification kind to whether it is enabled.",
		AdditionalProperties: &huma.Schema{Type: "boolean"},
		Extensions:           map[string]any{"propertyNames": operations.Ref("MutableNotificationKind")},
	}
}

type updateNotificationSettingsInput struct {
	Body NotificationSettingsPatch
}

// updateNotificationSettings turns kinds on or off. Turning a kind off stops new notices;
// existing ones remain.
func (s *Server) updateNotificationSettings(ctx context.Context, in *updateNotificationSettingsInput) (*operations.Answer[NotificationSettings], error) {
	u, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	for kind := range in.Body {
		if !slices.Contains(notificationKinds, kind) {
			return nil, web.NewProblem(400, "NOTIFICATION_KIND_INVALID", "未知的通知类型")
		}
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	for kind, enabled := range in.Body {
		if enabled {
			_, err = tx.Exec(ctx, `DELETE FROM notification_mutes WHERE user_id=$1 AND kind=$2`, u.User.ID, kind)
		} else {
			_, err = tx.Exec(ctx, `INSERT INTO notification_mutes(user_id,kind) VALUES($1,$2) ON CONFLICT DO NOTHING`, u.User.ID, kind)
		}
		if err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	settings, err := s.settingsOf(ctx, u.User.ID)
	if err != nil {
		return nil, err
	}
	return operations.With(settings), nil
}

// PruneNotifications drops read notices after 90 days and unread ones after a year.
// Pending collaboration invitations stay actionable until explicitly resolved.
func (s *Server) PruneNotifications(ctx context.Context) error {
	_, e := s.DB.Exec(ctx, `DELETE FROM notifications n WHERE ((read_at IS NOT NULL AND read_at<now()-interval '90 days') OR created_at<now()-interval '365 days') AND NOT EXISTS(SELECT 1 FROM chart_collaborations i WHERE i.id=n.collaboration_id AND i.status='pending')`)
	return e
}

func (s *Server) RunNotificationPrune(ctx context.Context) {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		if err := s.PruneNotifications(ctx); err != nil && ctx.Err() == nil {
			log.Printf("notification prune pending: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// execer is the pool or a transaction.
type execer interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func init() {
	operations.Describe(NotificationChart{}, "The chart a notice is about, by its ID alone.")
}

// notificationOperations declares the signed-in player's notices.
func (s *Server) notificationOperations(api huma.API) {
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "markNotificationsRead",
		Method:      http.MethodPost,
		Path:        "/me/notifications/read",
		Tags:        []string{"Notifications"},
		Summary:     "Mark notifications read",
		Description: "Requires sign-in. Marks the listed notices read, or every unread notice of the caller when `ids` is absent or null. IDs that are not the caller's are ignored.",
		Responses: map[string]*huma.Response{
			"200": {Description: "Done."},
			"400": operations.Problem("`REQUEST_INVALID` more than 100 IDs"),
		},
	}, true), s.readAllNotifications)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "markNotification",
		Method:      http.MethodPatch,
		Path:        "/me/notifications/{id}",
		Tags:        []string{"Notifications"},
		Summary:     "Mark one notification read or unread",
		Description: "Requires sign-in. Sets one of the caller's notices read or unread.",
		Responses: map[string]*huma.Response{
			"200": {Description: "Done."},
			"400": operations.Problem("`REQUEST_INVALID` `read` missing"),
			"404": operations.Problem("`NOTIFICATION_NOT_FOUND`"),
		},
	}, true), s.markNotification)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "dismissNotification",
		Method:      http.MethodDelete,
		Path:        "/me/notifications/{id}",
		Tags:        []string{"Notifications"},
		Summary:     "Dismiss a notification",
		Description: "Requires sign-in. Deletes one of the caller's notices. A collaboration invitation that is still pending cannot be dismissed (it answers 404); respond to it first.",
		Responses: map[string]*huma.Response{
			"200": {Description: "Done."},
			"404": operations.Problem("`NOTIFICATION_NOT_FOUND` no such notice of the caller's, or a pending invitation"),
		},
	}, true), s.dismissNotification)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "respondToCollaborationInvitation",
		Method:      http.MethodPost,
		Path:        "/me/notifications/{id}/respond",
		Tags:        []string{"Notifications"},
		Summary:     "Accept or decline a collaboration invitation",
		Description: "Requires sign-in. Answers the invitation a notice of kind `chart_collaboration` carries: accepting makes the caller an owner of the chart. The notice is marked read. Repeating the same answer is accepted and changes nothing.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The invitation's status now."},
			"400": operations.Problem("`REQUEST_INVALID` `accept` missing"),
			"404": operations.Problem("`NOTIFICATION_NOT_FOUND` no such invitation notice of the caller's, `CHART_NOT_FOUND` the chart is no longer published"),
			"409": operations.Problem("`INVITATION_REVOKED`, `INVITATION_RESOLVED` already answered the other way, `INVITATION_INVALID` the inviter is no longer an owner"),
		},
	}, true), s.respondCollaboration)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "updateNotificationSettings",
		Method:      http.MethodPut,
		Path:        "/me/notification-settings",
		Tags:        []string{"Notifications"},
		Summary:     "Update your notification settings",
		Description: "Requires sign-in. Turns kinds of notice on or off; kinds left out keep their setting. Turning a kind off stops new notices; existing ones remain.",
		RequestBody: &huma.RequestBody{Content: map[string]*huma.MediaType{"application/json": {
			Example: map[string]bool{"chart_upvotes": false, "comment_reply": true},
		}}},
		Responses: map[string]*huma.Response{
			"200": {Description: "Every mutable kind with its setting now."},
			"400": operations.Problem("`NOTIFICATION_KIND_INVALID` a key is not a mutable kind"),
		},
	}, true), s.updateNotificationSettings)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "listNotifications",
		Method:      http.MethodGet,
		Path:        "/me/notifications",
		Tags:        []string{"Notifications"},
		Summary:     "List your notifications",
		Description: "Requires sign-in. The caller's notices in this source, newest first, 20 a page. Notices about a chart or course that is no longer published, or a comment that was deleted, are not shown.",
		Responses: map[string]*huma.Response{
			"200": {Description: "One page of notices."},
			"400": operations.Problem("`QUERY_INVALID` unknown `filter` or bad `page`"),
		},
	}, false), s.listNotifications)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "countUnreadNotifications",
		Method:      http.MethodGet,
		Path:        "/me/notifications/unread",
		Tags:        []string{"Notifications"},
		Summary:     "Count your unread notifications",
		Description: "Requires sign-in. How many of the caller's visible notices in this source are unread.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The unread count."},
		},
	}, false), s.unreadNotifications)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "getNotificationSettings",
		Method:      http.MethodGet,
		Path:        "/me/notification-settings",
		Tags:        []string{"Notifications"},
		Summary:     "Get your notification settings",
		Description: "Requires sign-in. Which kinds of notice the caller receives in this source. Kinds about the caller's own content (`upload_result`, `playlist_removed`, `dan_change_result`, `chart_collaboration`) are not listed and cannot be muted.",
		Responses: map[string]*huma.Response{
			"200": {Description: "Every mutable kind with its setting."},
		},
	}, false), s.notificationSettings)
}

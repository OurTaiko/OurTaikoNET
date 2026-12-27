// Package notices is what the site tells a player of what others did with their things: a reply,
// a comment, an upvote milestone, an outcome. Whatever tells players something keeps its notices
// in tables of its own, named notifications and notification_mutes in its schema, and describes
// itself as a Host; each song source is one (its charts), and the site itself another (the 段位
// courses).
package notices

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
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/comments"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// Host is one place that keeps notices: its tables are the notifications and notification_mutes
// its pool's search_path finds.
type Host struct {
	DB *pgxpool.Pool
	// Kinds are the kinds of notice it sends that a player may turn off, in the order the
	// settings page lists them. A new event registers its kind here and calls Notify.
	Kinds []string
	// System are kinds about the recipient's own content. They are not listed in the settings
	// and cannot be muted: the notice is the only report of the outcome.
	System []string
	// Subject is the column that names what a notice is about: chart_id or dan_id.
	Subject string
	// Shown says that what a notice n of the recipient $1 is about is still there for them.
	// Notices of what is gone stay stored but are not shown.
	Shown string
	// Joins joins a notice n to what Title and Data read. Title is a 段位 course's titles in
	// each language, or NULL; Data the notice's details.
	Joins, Title, Data string
	// Held, when not empty, says that a notice n still waits for an answer: it is neither
	// dismissed nor pruned.
	Held string
	// User is the verified signed-in player of an operation's request, CSRF checked for a
	// write; its error is the 401 or 403 to answer when there is none.
	User func(ctx context.Context, write bool) (string, error)
	// Profiles are the public names and pictures of the given players.
	Profiles func(context.Context, []string) map[string]Profile
}

// Profile is what is shown of a notice's actor.
type Profile struct {
	Nickname, AvatarPath string
}

// Upvote counts that notify the author, as Reddit does, instead of every vote.
var upvoteMilestones = []int{5, 10, 25, 50, 100, 250, 500, 1000, 2500, 5000, 10000}

// Notice is one event for one recipient. Empty IDs mean "not linked".
type Notice struct {
	// SubjectID names what it is about (Host.Subject).
	Recipient, Kind, Actor, SubjectID, CommentID string
	// DedupeKey makes the event notify the recipient at most once.
	DedupeKey string
	Data      map[string]any
}

// Execer is the pool or a transaction.
type Execer interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Notify records a notice in the caller's transaction. Nobody is notified
// about their own actions, and muted kinds are skipped.
func (h *Host) Notify(ctx context.Context, db Execer, n Notice) error {
	if n.Recipient == "" || n.Recipient == n.Actor || n.Recipient == account.SystemUserID {
		return nil
	}
	if !slices.Contains(h.Kinds, n.Kind) && !slices.Contains(h.System, n.Kind) {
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
	_, e = db.Exec(ctx, `INSERT INTO notifications(id,recipient_id,kind,actor_id,`+h.Subject+`,comment_id,data,dedupe_key)
	 SELECT $1,$2,$3,$4,$5,$6,$7,$8 WHERE NOT EXISTS(SELECT 1 FROM notification_mutes WHERE user_id=$2 AND kind=$3)
	 ON CONFLICT(recipient_id,dedupe_key) WHERE dedupe_key IS NOT NULL DO NOTHING`,
		web.NewID(), n.Recipient, n.Kind, nullable(n.Actor), nullable(n.SubjectID), nullable(n.CommentID), raw, nullable(n.DedupeKey))
	return e
}

// NotifyUpvotes notifies an author (link.Recipient) when an upvote count lands exactly on a
// milestone. link names what was voted on and the kind; the dedupe key keeps a withdrawn and
// recast vote quiet.
func (h *Host) NotifyUpvotes(ctx context.Context, db Execer, link Notice, upvotes int) error {
	if !slices.Contains(upvoteMilestones, upvotes) {
		return nil
	}
	target := link.CommentID
	if target == "" {
		target = link.SubjectID
	}
	link.DedupeKey, link.Data = link.Kind+":"+target+":"+strconv.Itoa(upvotes), map[string]any{"upvotes": upvotes}
	return h.Notify(ctx, db, link)
}

// OfComment tells of what happened to the comments under the host's things (comments.Host.Tell):
// a top-level comment (the kind posted) to those it hangs on, a reply to the parent's author, a
// removal to the comment's author, and an upvote milestone to its author too.
func (h *Host) OfComment(posted string) func(context.Context, pgx.Tx, comments.Event) error {
	return func(ctx context.Context, tx pgx.Tx, e comments.Event) error {
		n := Notice{Recipient: e.Recipient, Actor: e.Actor, SubjectID: e.ThreadID, CommentID: e.CommentID}
		switch e.Kind {
		case comments.Posted:
			n.Kind = posted
		case comments.Replied:
			n.Kind = "comment_reply"
		case comments.Removed:
			// The notice outlives the comment, so it does not point at it.
			n.Kind, n.CommentID, n.DedupeKey = "comment_removed", "", "comment_removed:"+e.CommentID
		case comments.Hidden:
			_, err := tx.Exec(ctx, `DELETE FROM notifications WHERE comment_id=$1`, e.CommentID)
			return err
		case comments.Upvoted:
			n.Kind = "comment_upvotes"
			return h.NotifyUpvotes(ctx, tx, n, e.Upvotes)
		default:
			return errors.New("unknown comment event " + e.Kind)
		}
		return h.Notify(ctx, tx, n)
	}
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
	Kind      string               "json:\"kind\" doc:\"What happened: `comment_reply`, `chart_comment`, `chart_upvotes`, `dan_comment`, `dan_upvotes`, `comment_upvotes`, `comment_removed`, `followed_chart`, `upload_result`, `playlist_removed`, `chart_removed`, `dan_change_result`, `dan_chart_changed` or `chart_collaboration`. Clients should pass over kinds they do not know.\""
	CreatedAt time.Time            `json:"createdAt"`
	Read      bool                 `json:"read"`
	Actor     *NotificationActor   `json:"actor" null:"true" doc:"Who did it; null when nobody is named."`
	Chart     *NotificationChart   `json:"chart" null:"true"`
	Dan       *NotificationDan     `json:"dan" null:"true"`
	Comment   *NotificationComment `json:"comment" null:"true"`
	Data      map[string]any       "json:\"data\" doc:\"Details by kind, an empty object when there are none. Upvote milestones: `upvotes`. `upload_result`: `title`, `status` (`published`, `updated` or `failed`), and `code` when failed or `failedFiles` when some files were not kept. `playlist_removed`: `name`. `chart_removed` (a manager removed the chart, which is gone): `title`, `reason` (as `POST /sources/{source}/charts/{id}/removal` takes it) and `note`, which may be empty. `dan_change_result`: `approved`, `reply`. `dan_chart_changed` (a chart of a course in a formal pack was changed or deleted, to whoever saved the pack last): `packId`, `song` (which song of the course, from 1), `source`, `chartId`. `chart_collaboration`: `status` of the invitation (`pending`, `accepted`, `declined` or `revoked`).\""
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

// visible selects the notices of the recipient $1 that are shown: not those of what is gone or
// of comments that were deleted. n is the notice.
func (h *Host) visible() string {
	return `n.recipient_id=$1 AND ` + h.Shown + `
 AND (n.comment_id IS NULL OR EXISTS(SELECT 1 FROM comments m WHERE m.id=n.comment_id AND m.deleted_at IS NULL AND m.removed_at IS NULL))`
}

// free selects the notices n that wait for no answer.
func (h *Host) free() string {
	if h.Held == "" {
		return "true"
	}
	return "NOT " + h.Held
}

func (h *Host) listNotifications(ctx context.Context, in *listNotificationsInput) (*operations.Answer[NotificationPage], error) {
	user, e := h.User(ctx, false)
	if e != nil {
		return nil, e
	}
	page := in.Page.Page
	visible := h.visible()
	filter := visible
	if in.Filter == "unread" {
		filter += ` AND n.read_at IS NULL`
	}
	tx, e := h.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	result := NotificationPage{Items: []Notification{}, Page: page, PageSize: notificationPageSize}
	e = tx.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE n.read_at IS NULL) FROM notifications n WHERE `+visible, user).Scan(&result.Total, &result.Unread)
	if e == nil && filter != visible {
		result.Total = result.Unread
	}
	if e != nil {
		return nil, e
	}
	rows, e := tx.Query(ctx, `SELECT n.id,n.kind,n.created_at,n.read_at IS NOT NULL,n.actor_id,n.`+h.Subject+`,`+h.Title+`,n.comment_id,m.parent_id,left(m.body,200),`+h.Data+`
	 FROM notifications n`+h.Joins+` LEFT JOIN comments m ON m.id=n.comment_id
	 WHERE `+filter+` ORDER BY n.created_at DESC,n.id LIMIT $2 OFFSET $3`, user, notificationPageSize, (page-1)*notificationPageSize)
	if e != nil {
		return nil, e
	}
	actors := []string{}
	for rows.Next() {
		var n Notification
		var actor, subject, commentID, parentID, excerpt *string
		var title []byte
		if e = rows.Scan(&n.ID, &n.Kind, &n.CreatedAt, &n.Read, &actor, &subject, &title, &commentID, &parentID, &excerpt, &n.Data); e != nil {
			rows.Close()
			return nil, e
		}
		if actor != nil {
			n.Actor = &NotificationActor{ID: *actor}
			actors = append(actors, *actor)
		}
		if subject != nil && h.Subject == "chart_id" {
			n.Chart = &NotificationChart{ID: *subject}
		}
		if subject != nil && h.Subject == "dan_id" {
			n.Dan = &NotificationDan{ID: *subject}
			json.Unmarshal(title, &n.Dan.Title)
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
		profiles := h.Profiles(ctx, actors)
		for _, n := range result.Items {
			if n.Actor != nil {
				p := profiles[n.Actor.ID]
				n.Actor.Nickname, n.Actor.AvatarPath = p.Nickname, p.AvatarPath
			}
		}
	}
	return operations.With(result), nil
}

func (h *Host) unreadNotifications(ctx context.Context, _ *struct{}) (*operations.Answer[countUnreadNotificationsResponse], error) {
	user, e := h.User(ctx, false)
	if e != nil {
		return nil, e
	}
	var count int
	if e := h.DB.QueryRow(ctx, `SELECT count(*) FROM notifications n WHERE `+h.visible()+` AND n.read_at IS NULL`, user).Scan(&count); e != nil {
		return nil, e
	}
	return operations.With(countUnreadNotificationsResponse{count}), nil
}

// NotificationRef names one of the caller's notices.
type NotificationRef struct {
	ID string `path:"id" doc:"Notification ID."`
}

type markNotificationsReadInput struct {
	Body struct {
		IDs []string `json:"ids" required:"false" nullable:"true" maxItems:"100" doc:"Notices to mark read; leave out (or null) for all. An empty array marks none."`
	}
}

// readAllNotifications marks the listed notices read, or all of them when the
// request names none.
func (h *Host) readAllNotifications(ctx context.Context, in *markNotificationsReadInput) (*operations.Answer[operations.OK], error) {
	user, err := h.User(ctx, true)
	if err != nil {
		return nil, err
	}
	ids := in.Body.IDs
	if len(ids) > 100 {
		return nil, web.NewProblem(400, "REQUEST_INVALID", "一次最多标记 100 条通知")
	}
	if ids == nil {
		_, err = h.DB.Exec(ctx, `UPDATE notifications SET read_at=now() WHERE recipient_id=$1 AND read_at IS NULL`, user)
	} else {
		_, err = h.DB.Exec(ctx, `UPDATE notifications SET read_at=now() WHERE recipient_id=$1 AND read_at IS NULL AND id=ANY($2)`, user, ids)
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

func (h *Host) markNotification(ctx context.Context, in *markNotificationInput) (*operations.Answer[operations.OK], error) {
	user, err := h.User(ctx, true)
	if err != nil {
		return nil, err
	}
	if in.Body.Read == nil {
		return nil, web.NewProblem(400, "REQUEST_INVALID", "缺少 read")
	}
	tag, err := h.DB.Exec(ctx, `UPDATE notifications SET read_at=CASE WHEN $3 THEN COALESCE(read_at,now()) END WHERE id=$1 AND recipient_id=$2`, in.ID, user, *in.Body.Read)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, web.NewProblem(404, "NOTIFICATION_NOT_FOUND", "通知不存在")
	}
	return operations.Done()
}

func (h *Host) dismissNotification(ctx context.Context, in *NotificationRef) (*operations.Answer[operations.OK], error) {
	user, err := h.User(ctx, true)
	if err != nil {
		return nil, err
	}
	tag, err := h.DB.Exec(ctx, `DELETE FROM notifications n WHERE id=$1 AND recipient_id=$2 AND `+h.free(), in.ID, user)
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
func (h *Host) settingsOf(ctx context.Context, user string) (NotificationSettings, error) {
	rows, e := h.DB.Query(ctx, `SELECT kind FROM notification_mutes WHERE user_id=$1`, user)
	if e != nil {
		return NotificationSettings{}, e
	}
	muted, e := pgx.CollectRows(rows, pgx.RowTo[string])
	if e != nil {
		return NotificationSettings{}, e
	}
	items := make([]NotificationSetting, len(h.Kinds))
	for i, kind := range h.Kinds {
		items[i] = NotificationSetting{kind, !slices.Contains(muted, kind)}
	}
	return NotificationSettings{items}, nil
}

func (h *Host) notificationSettings(ctx context.Context, _ *struct{}) (*operations.Answer[NotificationSettings], error) {
	user, e := h.User(ctx, false)
	if e != nil {
		return nil, e
	}
	settings, e := h.settingsOf(ctx, user)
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
func (h *Host) updateNotificationSettings(ctx context.Context, in *updateNotificationSettingsInput) (*operations.Answer[NotificationSettings], error) {
	user, err := h.User(ctx, true)
	if err != nil {
		return nil, err
	}
	for kind := range in.Body {
		if !slices.Contains(h.Kinds, kind) {
			return nil, web.NewProblem(400, "NOTIFICATION_KIND_INVALID", "未知的通知类型")
		}
	}
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	for kind, enabled := range in.Body {
		if enabled {
			_, err = tx.Exec(ctx, `DELETE FROM notification_mutes WHERE user_id=$1 AND kind=$2`, user, kind)
		} else {
			_, err = tx.Exec(ctx, `INSERT INTO notification_mutes(user_id,kind) VALUES($1,$2) ON CONFLICT DO NOTHING`, user, kind)
		}
		if err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	settings, err := h.settingsOf(ctx, user)
	if err != nil {
		return nil, err
	}
	return operations.With(settings), nil
}

// Prune drops read notices after 90 days and unread ones after a year. Those that wait for an
// answer (Held) stay until they have it.
func (h *Host) Prune(ctx context.Context) error {
	_, e := h.DB.Exec(ctx, `DELETE FROM notifications n WHERE ((read_at IS NOT NULL AND read_at<now()-interval '90 days') OR created_at<now()-interval '365 days') AND `+h.free())
	return e
}

// RunPrune prunes once a day until ctx ends.
func (h *Host) RunPrune(ctx context.Context) {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		if err := h.Prune(ctx); err != nil && ctx.Err() == nil {
			log.Printf("notification prune pending: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func init() {
	operations.Describe(NotificationChart{}, "The chart a notice is about, by its ID alone.")
}

// Operations declares the signed-in player's notices here. suffix is added to the operations'
// names, which are one set over the whole document; where says which notices these are ("in this
// source"), and pending what the document adds of notices that wait for an answer.
func (h *Host) Operations(api huma.API, suffix, where, pending string) {
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "markNotificationsRead" + suffix,
		Method:      http.MethodPost,
		Path:        "/me/notifications/read",
		Tags:        []string{"Notifications"},
		Summary:     "Mark notifications read",
		Description: "Requires sign-in. Marks the listed notices read, or every unread notice of the caller when `ids` is absent or null. IDs that are not the caller's are ignored.",
		Responses: map[string]*huma.Response{
			"200": {Description: "Done."},
			"400": operations.Problem("`REQUEST_INVALID` more than 100 IDs"),
		},
	}, true), h.readAllNotifications)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "markNotification" + suffix,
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
	}, true), h.markNotification)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "dismissNotification" + suffix,
		Method:      http.MethodDelete,
		Path:        "/me/notifications/{id}",
		Tags:        []string{"Notifications"},
		Summary:     "Dismiss a notification",
		Description: "Requires sign-in. Deletes one of the caller's notices." + pending,
		Responses: map[string]*huma.Response{
			"200": {Description: "Done."},
			"404": operations.Problem("`NOTIFICATION_NOT_FOUND` no such notice of the caller's"),
		},
	}, true), h.dismissNotification)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "updateNotificationSettings" + suffix,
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
	}, true), h.updateNotificationSettings)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "listNotifications" + suffix,
		Method:      http.MethodGet,
		Path:        "/me/notifications",
		Tags:        []string{"Notifications"},
		Summary:     "List your notifications " + where,
		Description: "Requires sign-in. The caller's notices " + where + ", newest first, 20 a page. Notices about a chart or course that is no longer published, or a comment that was deleted, are not shown.",
		Responses: map[string]*huma.Response{
			"200": {Description: "One page of notices."},
			"400": operations.Problem("`QUERY_INVALID` unknown `filter` or bad `page`"),
		},
	}, false), h.listNotifications)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "countUnreadNotifications" + suffix,
		Method:      http.MethodGet,
		Path:        "/me/notifications/unread",
		Tags:        []string{"Notifications"},
		Summary:     "Count your unread notifications " + where,
		Description: "Requires sign-in. How many of the caller's visible notices " + where + " are unread.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The unread count."},
		},
	}, false), h.unreadNotifications)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "getNotificationSettings" + suffix,
		Method:      http.MethodGet,
		Path:        "/me/notification-settings",
		Tags:        []string{"Notifications"},
		Summary:     "Get your notification settings " + where,
		Description: "Requires sign-in. Which kinds of notice the caller receives " + where + ". Kinds that report on the caller's own things (`upload_result`, `playlist_removed`, `chart_removed`, `chart_collaboration`, `dan_change_result`) are not listed and cannot be muted.",
		Responses: map[string]*huma.Response{
			"200": {Description: "Every mutable kind with its setting."},
		},
	}, false), h.notificationSettings)
}

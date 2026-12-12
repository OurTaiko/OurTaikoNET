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

	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/files"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"ourtaiko.dev/net/internal/web"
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
	Title map[string]string `json:"title"`
}
type NotificationComment struct {
	ID       string  `json:"id"`
	ParentID *string `json:"parentId"`
	Excerpt  string  `json:"excerpt"`
}
type Notification struct {
	ID        string               `json:"id"`
	Kind      string               `json:"kind"`
	CreatedAt time.Time            `json:"createdAt"`
	Read      bool                 `json:"read"`
	Actor     *NotificationActor   `json:"actor"`
	Chart     *NotificationChart   `json:"chart"`
	Dan       *NotificationDan     `json:"dan"`
	Comment   *NotificationComment `json:"comment"`
	Data      map[string]any       `json:"data"`
}
type NotificationPage struct {
	Items    []Notification `json:"items"`
	Total    int            `json:"total"`
	Unread   int            `json:"unread"`
	Page     int            `json:"page"`
	PageSize int            `json:"pageSize"`
}

const notificationPageSize = 20

// Notices about charts that are no longer public or comments that were deleted
// stay stored but are not shown; n is the notice, $1 the recipient.
const visibleNotification = `n.recipient_id=$1
 AND (n.chart_id IS NULL OR EXISTS(SELECT 1 FROM charts c WHERE c.id=n.chart_id AND ` + publishedChart + `))
 AND (n.dan_id IS NULL OR EXISTS(SELECT 1 FROM dan_courses d WHERE d.id=n.dan_id AND d.status='published'))
 AND (n.comment_id IS NULL OR EXISTS(SELECT 1 FROM comments m WHERE m.id=n.comment_id AND m.deleted_at IS NULL AND m.removed_at IS NULL))`

func (s *Server) listNotifications(w http.ResponseWriter, r *http.Request) {
	u, ok := s.required(w, r, false)
	if !ok {
		return
	}
	page, ok := answers.Page(w, r)
	if !ok {
		return
	}
	filter := visibleNotification
	switch r.URL.Query().Get("filter") {
	case "", "all":
	case "unread":
		filter += ` AND n.read_at IS NULL`
	default:
		problem(w, 400, "QUERY_INVALID", "筛选必须为 all / unread")
		return
	}
	ctx := r.Context()
	tx, e := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if e != nil {
		internal(w, e)
		return
	}
	defer tx.Rollback(ctx)
	result := NotificationPage{Items: []Notification{}, Page: page, PageSize: notificationPageSize}
	e = tx.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE n.read_at IS NULL) FROM notifications n WHERE `+visibleNotification, u.User.ID).Scan(&result.Total, &result.Unread)
	if e == nil && filter != visibleNotification {
		result.Total = result.Unread
	}
	if e != nil {
		internal(w, e)
		return
	}
	rows, e := tx.Query(ctx, `SELECT n.id,n.kind,n.created_at,n.read_at IS NOT NULL,n.actor_id,n.chart_id,n.dan_id,d.title,n.comment_id,m.parent_id,left(m.body,200),n.data || CASE WHEN i.id IS NULL THEN '{}'::jsonb ELSE jsonb_build_object('status',i.status) END
	 FROM notifications n LEFT JOIN dan_courses d ON d.id=n.dan_id LEFT JOIN comments m ON m.id=n.comment_id LEFT JOIN chart_collaborations i ON i.id=n.collaboration_id
	 WHERE `+filter+` ORDER BY n.created_at DESC,n.id LIMIT $2 OFFSET $3`, u.User.ID, notificationPageSize, (page-1)*notificationPageSize)
	if e != nil {
		internal(w, e)
		return
	}
	actors := []string{}
	for rows.Next() {
		var n Notification
		var actor, chartID, commentID, parentID, excerpt *string
		var danID *string
		var danTitle []byte
		if e = rows.Scan(&n.ID, &n.Kind, &n.CreatedAt, &n.Read, &actor, &chartID, &danID, &danTitle, &commentID, &parentID, &excerpt, &n.Data); e != nil {
			rows.Close()
			internal(w, e)
			return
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
		internal(w, e)
		return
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
	web.Respond(w, 200, result)
}

func (s *Server) unreadNotifications(w http.ResponseWriter, r *http.Request) {
	u, ok := s.required(w, r, false)
	if !ok {
		return
	}
	var count int
	if e := s.DB.QueryRow(r.Context(), `SELECT count(*) FROM notifications n WHERE `+visibleNotification+` AND n.read_at IS NULL`, u.User.ID).Scan(&count); e != nil {
		internal(w, e)
		return
	}
	web.Respond(w, 200, map[string]int{"count": count})
}

// readAllNotifications marks the listed notices read, or all of them when the
// request names none.
func (s *Server) readAllNotifications(w http.ResponseWriter, r *http.Request) {
	u, ok := s.required(w, r, true)
	if !ok {
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if !decode(w, r, &req) {
		return
	}
	if len(req.IDs) > 100 {
		problem(w, 400, "REQUEST_INVALID", "一次最多标记 100 条通知")
		return
	}
	var e error
	if req.IDs == nil {
		_, e = s.DB.Exec(r.Context(), `UPDATE notifications SET read_at=now() WHERE recipient_id=$1 AND read_at IS NULL`, u.User.ID)
	} else {
		_, e = s.DB.Exec(r.Context(), `UPDATE notifications SET read_at=now() WHERE recipient_id=$1 AND read_at IS NULL AND id=ANY($2)`, u.User.ID, req.IDs)
	}
	if e != nil {
		internal(w, e)
		return
	}
	web.Respond(w, 200, map[string]bool{"ok": true})
}

func (s *Server) markNotification(w http.ResponseWriter, r *http.Request) {
	u, ok := s.required(w, r, true)
	if !ok {
		return
	}
	var req struct {
		Read *bool `json:"read"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Read == nil {
		problem(w, 400, "REQUEST_INVALID", "缺少 read")
		return
	}
	tag, e := s.DB.Exec(r.Context(), `UPDATE notifications SET read_at=CASE WHEN $3 THEN COALESCE(read_at,now()) END WHERE id=$1 AND recipient_id=$2`, r.PathValue("id"), u.User.ID, *req.Read)
	if e != nil {
		internal(w, e)
		return
	}
	if tag.RowsAffected() == 0 {
		problem(w, 404, "NOTIFICATION_NOT_FOUND", "通知不存在")
		return
	}
	web.Respond(w, 200, map[string]bool{"ok": true})
}

func (s *Server) dismissNotification(w http.ResponseWriter, r *http.Request) {
	u, ok := s.required(w, r, true)
	if !ok {
		return
	}
	tag, e := s.DB.Exec(r.Context(), `DELETE FROM notifications n WHERE id=$1 AND recipient_id=$2 AND NOT EXISTS(SELECT 1 FROM chart_collaborations i WHERE i.id=n.collaboration_id AND i.status='pending')`, r.PathValue("id"), u.User.ID)
	if e != nil {
		internal(w, e)
		return
	}
	if tag.RowsAffected() == 0 {
		problem(w, 404, "NOTIFICATION_NOT_FOUND", "通知不存在")
		return
	}
	web.Respond(w, 200, map[string]bool{"ok": true})
}

type notificationSetting struct {
	Kind    string `json:"kind"`
	Enabled bool   `json:"enabled"`
}

func (s *Server) writeNotificationSettings(w http.ResponseWriter, r *http.Request, user string) {
	rows, e := s.DB.Query(r.Context(), `SELECT kind FROM notification_mutes WHERE user_id=$1`, user)
	if e != nil {
		internal(w, e)
		return
	}
	muted, e := pgx.CollectRows(rows, pgx.RowTo[string])
	if e != nil {
		internal(w, e)
		return
	}
	items := make([]notificationSetting, len(notificationKinds))
	for i, kind := range notificationKinds {
		items[i] = notificationSetting{kind, !slices.Contains(muted, kind)}
	}
	web.Respond(w, 200, map[string]any{"items": items})
}

func (s *Server) notificationSettings(w http.ResponseWriter, r *http.Request) {
	u, ok := s.required(w, r, false)
	if ok {
		s.writeNotificationSettings(w, r, u.User.ID)
	}
}

// updateNotificationSettings takes {"<kind>": true|false, ...}; omitted kinds keep
// their setting. Turning a kind off stops new notices; existing ones remain.
func (s *Server) updateNotificationSettings(w http.ResponseWriter, r *http.Request) {
	u, ok := s.required(w, r, true)
	if !ok {
		return
	}
	var req map[string]bool
	if !decode(w, r, &req) {
		return
	}
	for kind := range req {
		if !slices.Contains(notificationKinds, kind) {
			problem(w, 400, "NOTIFICATION_KIND_INVALID", "未知的通知类型")
			return
		}
	}
	ctx := r.Context()
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		internal(w, e)
		return
	}
	defer tx.Rollback(ctx)
	for kind, enabled := range req {
		if enabled {
			_, e = tx.Exec(ctx, `DELETE FROM notification_mutes WHERE user_id=$1 AND kind=$2`, u.User.ID, kind)
		} else {
			_, e = tx.Exec(ctx, `INSERT INTO notification_mutes(user_id,kind) VALUES($1,$2) ON CONFLICT DO NOTHING`, u.User.ID, kind)
		}
		if e != nil {
			internal(w, e)
			return
		}
	}
	if e = tx.Commit(ctx); e != nil {
		internal(w, e)
		return
	}
	s.writeNotificationSettings(w, r, u.User.ID)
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

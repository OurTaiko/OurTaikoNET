package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"ourtaiko.dev/net/internal/files"
	"ourtaiko.dev/net/internal/notices"
	"ourtaiko.dev/net/internal/web/operations"
)

// The notices of what happens to a source's songs are package notices', kept in the source's
// own notifications and notification_mutes tables.

// Notice is one event for one recipient; its subject is a chart.
type Notice = notices.Notice

// notices is this source as a host of notices.
func (s *Server) notices() *notices.Host {
	return &notices.Host{
		DB: s.DB,
		Kinds: []string{
			"comment_reply",   // someone replied to the recipient's comment
			"chart_comment",   // someone commented on the recipient's song
			"chart_upvotes",   // the recipient's song reached an upvote milestone
			"comment_upvotes", // the recipient's comment reached an upvote milestone
			"comment_removed", // an administrator removed the recipient's comment
			"followed_chart",  // someone the recipient follows published a song
		},
		System: []string{
			"upload_result",    // an upload the recipient did not wait for was published or failed
			"playlist_removed", // an administrator deleted the recipient's public playlist
			"chart_removed",    // a manager removed the recipient's chart for breaking the rules
		},
		Subject: "chart_id",
		// A chart that is not published but not deleted either (a draft, a hidden chart) is still
		// there for its owners and for whoever is invited to become one.
		Shown: `(n.chart_id IS NULL OR EXISTS(SELECT 1 FROM charts c WHERE c.id=n.chart_id AND (` + publishedChart + `
   OR (` + liveChart + ` AND (n.kind='chart_collaboration' OR c.owner_ids @> ARRAY[n.recipient_id])))))`,
		Joins: ` LEFT JOIN chart_collaborations i ON i.id=n.collaboration_id`,
		Title: `NULL::jsonb`,
		Data:  `n.data || CASE WHEN i.id IS NULL THEN '{}'::jsonb ELSE jsonb_build_object('status',i.status) END`,
		Held:  `EXISTS(SELECT 1 FROM chart_collaborations i WHERE i.id=n.collaboration_id AND i.status='pending')`,
		User: func(ctx context.Context, write bool) (string, error) {
			u, e := s.user(ctx, write)
			return u.User.ID, e
		},
		Profiles: func(ctx context.Context, ids []string) map[string]notices.Profile {
			shown := map[string]notices.Profile{}
			for id, p := range s.publicProfiles(ctx, ids) {
				shown[id] = notices.Profile{Nickname: p.Nickname, AvatarPath: files.Path(p.AvatarURL)}
			}
			return shown
		},
	}
}

// notifyFollowers tells everyone who follows owner that they published the chart, in the
// caller's transaction: one notice each, none for a follower who muted the kind.
func notifyFollowers(ctx context.Context, db notices.Execer, owner, chart string) error {
	_, e := db.Exec(ctx, `INSERT INTO notifications(id,recipient_id,kind,actor_id,chart_id,dedupe_key)
 SELECT replace(gen_random_uuid()::text,'-',''),f.follower_id,'followed_chart',$1,$2,'followed_chart:'||$2 FROM net.follows f
 WHERE f.followee_id=$1 AND NOT EXISTS(SELECT 1 FROM notification_mutes m WHERE m.user_id=f.follower_id AND m.kind='followed_chart')
 ON CONFLICT(recipient_id,dedupe_key) WHERE dedupe_key IS NOT NULL DO NOTHING`, owner, chart)
	return e
}

// RunNotificationPrune drops the source's old notices once a day (notices.Host.Prune).
func (s *Server) RunNotificationPrune(ctx context.Context) { s.notices().RunPrune(ctx) }

// notificationOperations declares the signed-in player's notices in this source, and the answer
// to an invitation one carries.
func (s *Server) notificationOperations(api huma.API) {
	s.notices().Operations(api, "", "in this source", " A collaboration invitation that is still pending cannot be dismissed (it answers 404); respond to it first.")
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
}

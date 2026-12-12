package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/comments"
	"ourtaiko.dev/net/internal/files"
	"ourtaiko.dev/net/internal/netdb"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// The comments under a source's songs and 段位 courses are package comments' threads, kept in
// the source's own comments and comment_votes tables. What is of the source is here: what a
// thread hangs on, who may see it, who writes, and whom the source's notices tell.

// The shapes of package comments, by the names this package and its clients know them.
type (
	Comment     = comments.Comment
	CommentPage = comments.Page
	CommentList = comments.Flat
)

var (
	chartThreads = comments.Kind{Column: "chart_id", Table: "charts"}
	danThreads   = comments.Kind{Column: "dan_id", Table: "dan_courses"}
)

// subjectWriteLock is how writers lock a comment's or vote's song or course (comments.WriteLock).
const subjectWriteLock = comments.WriteLock

// commentSubject is what a thread hangs on: a published song or 段位 course.
type commentSubject struct {
	chartID, danID string
	// Who is told about new top-level comments and upvote milestones.
	owners       []string
	commentCount int
}

func (t commentSubject) column() string {
	if t.danID != "" {
		return "dan_id"
	}
	return "chart_id"
}

func (t commentSubject) id() any {
	if t.danID != "" {
		return t.danID
	}
	return t.chartID
}

// A subjectLoader reads the subject id with the given row lock; when there is none, its error is
// the subject's 404.
type subjectLoader func(ctx context.Context, id string, db rowScanner, lock string) (commentSubject, error)

// subjectOf reads the subject r's path names for a route registered with HandleFunc, answering
// when there is none.
func subjectOf(w http.ResponseWriter, r *http.Request, load subjectLoader, db rowScanner, lock string) (commentSubject, bool) {
	t, e := load(r.Context(), r.PathValue("id"), db, lock)
	return t, !answered(w, e)
}

var (
	errNoChart = web.NewProblem(http.StatusNotFound, "CHART_NOT_FOUND", "作品不存在或已删除")
	errNoDan   = web.NewProblem(http.StatusNotFound, "DAN_NOT_FOUND", "段位不存在")
)

type rowScanner = comments.RowScanner

func chartSubject(ctx context.Context, id string, db rowScanner, lock string) (commentSubject, error) {
	var t commentSubject
	e := db.QueryRow(ctx, `SELECT c.id,c.owner_ids,COALESCE((SELECT comment_count FROM chart_stats WHERE chart_id=c.id),0)
	 FROM charts c WHERE c.id=$1 AND `+publishedChart+` `+lock, id).Scan(&t.chartID, &t.owners, &t.commentCount)
	if errors.Is(e, pgx.ErrNoRows) {
		return t, errNoChart
	}
	return t, e
}

func danSubject(ctx context.Context, id string, db rowScanner, lock string) (commentSubject, error) {
	var t commentSubject
	var e error = pgx.ErrNoRows
	if validID(id) {
		var owner string
		e = db.QueryRow(ctx, `SELECT d.id,d.owner_id,d.comment_count FROM dan_courses d WHERE d.id=$1 AND d.status='published' `+lock, id).Scan(&t.danID, &owner, &t.commentCount)
		t.owners = []string{owner}
	}
	if errors.Is(e, pgx.ErrNoRows) {
		return t, errNoDan
	}
	return t, e
}

// thread is the subject as package comments knows it.
func (t commentSubject) thread() comments.Thread {
	kind := chartThreads
	if t.danID != "" {
		kind = danThreads
	}
	return comments.Thread{Kind: kind, ID: t.id().(string), Owners: t.owners, CommentCount: t.commentCount}
}

// threadOf makes a subject's loader the loader of its comments.
func threadOf(load subjectLoader) comments.Loader {
	return func(ctx context.Context, id string, db comments.RowScanner, lock string) (comments.Thread, error) {
		subject, e := load(ctx, id, db, lock)
		return subject.thread(), e
	}
}

// comments is this source as a host of comments.
func (s *Server) comments() *comments.Host {
	return &comments.Host{
		DB:    s.DB,
		Kinds: []comments.Kind{chartThreads, danThreads},
		// A comment m beside its song c or its course d.
		Joins: ` LEFT JOIN charts c ON c.id=m.chart_id LEFT JOIN dan_courses d ON d.id=m.dan_id`,
		// Comments of hidden songs and deleted courses stay out of sight.
		Shown:  netdb.PublishedCommentSubject,
		Title:  `d.title`,
		Viewer: func(ctx context.Context) string { return s.viewer(operations.Request(ctx)) },
		Writer: func(ctx context.Context) (comments.Writer, error) {
			u, e := s.user(ctx, true)
			return comments.Writer{ID: u.User.ID, Nickname: u.User.Nickname, AvatarPath: files.Path(s.avatarOf(u.User)), Moderator: u.User.IsAdmin}, e
		},
		Profiles: func(ctx context.Context, ids []string) map[string]comments.Profile {
			shown := map[string]comments.Profile{}
			for id, p := range s.publicProfiles(ctx, ids) {
				shown[id] = comments.Profile{Nickname: p.Nickname, AvatarPath: files.Path(p.AvatarURL)}
			}
			return shown
		},
		Tell: tellOfComment,
	}
}

// tellOfComment turns what happened to a comment into the source's notices: a top-level
// comment tells the song's uploaders or the course's maker, a reply the parent's author, a
// removal the comment's author, and an upvote milestone its author too.
func tellOfComment(ctx context.Context, tx pgx.Tx, e comments.Event) error {
	notice := Notice{Recipient: e.Recipient, Actor: e.Actor, CommentID: e.CommentID}
	if e.Thread == danThreads {
		notice.DanID = e.ThreadID
	} else {
		notice.ChartID = e.ThreadID
	}
	switch e.Kind {
	case comments.Posted:
		notice.Kind = "chart_comment"
		if notice.DanID != "" {
			notice.Kind = "dan_comment"
		}
	case comments.Replied:
		notice.Kind = "comment_reply"
	case comments.Removed:
		// The notice outlives the comment, so it does not point at it.
		notice.Kind, notice.CommentID, notice.DedupeKey = "comment_removed", "", "comment_removed:"+e.CommentID
	case comments.Hidden:
		_, err := tx.Exec(ctx, `DELETE FROM notifications WHERE comment_id=$1`, e.CommentID)
		return err
	case comments.Upvoted:
		return notifyUpvoteMilestone(ctx, tx, "comment_upvotes", e.Recipient, notice, e.Upvotes)
	default:
		return errors.New("unknown comment event " + e.Kind)
	}
	return notify(ctx, tx, notice)
}

// commentOperations declares the comments under the source's songs and 段位 courses (package
// comments).
func (s *Server) commentOperations(api huma.API) {
	h := s.comments()
	operations.Register(api, huma.Operation{
		OperationID: "listChartComments",
		Method:      http.MethodGet,
		Path:        "/charts/{id}/comments",
		Tags:        []string{"Comments"},
		Summary:     "List a chart's comments",
		Description: "Anyone may call it; a signed-in caller also gets their own vote on each comment (`myVote`). One page of 20 top-level comments of a published chart, each with its reply tree (at most 1500 replies over the page; a reply cut off is reached through its parent's permalink). Replies are ordered like the top level.",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "One page of the thread."},
			"400": operations.Problem("`QUERY_INVALID` unknown `sort` or bad `page`"),
			"404": operations.Problem("`CHART_NOT_FOUND`"),
		},
	}, h.List(threadOf(chartSubject)))
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:   "createChartComment",
		MaxBodyBytes:  comments.MaxBody,
		Method:        http.MethodPost,
		Path:          "/charts/{id}/comments",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Comments"},
		Summary:       "Comment on a chart",
		Description:   "Requires sign-in. Posts a top-level comment on a published chart, or with `parentId` a reply to a comment of the same chart. The new comment starts with its author's upvote. A player may post at most 8 comments a minute. The chart's owners are told of a top-level comment, the parent's author of a reply.",
		Responses: map[string]*huma.Response{
			"201": {Description: "The comment as posted."},
			"400": operations.Problem("`COMMENT_INVALID` empty, over 10000 characters or with control characters, `COMMENT_TOO_DEEP` the parent is already 999 levels deep"),
			"404": operations.Problem("`CHART_NOT_FOUND`, `COMMENT_NOT_FOUND` the parent does not exist or is on another thread"),
			"409": operations.Problem("`COMMENT_DELETED` the parent was deleted or removed"),
			"429": operations.Problem("`RATE_LIMITED` more than 8 comments in the last minute; `Retry-After: 60`"),
		},
	}, true), h.Create(threadOf(chartSubject)))
	operations.Register(api, huma.Operation{
		OperationID: "listDanComments",
		Method:      http.MethodGet,
		Path:        "/dans/{id}/comments",
		Tags:        []string{"Comments"},
		Summary:     "List a dan course's comments",
		Description: "Anyone may call it; a signed-in caller also gets their own vote on each comment. As a chart's comments, for a published 段位 course.",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "One page of the thread."},
			"400": operations.Problem("`QUERY_INVALID` unknown `sort` or bad `page`"),
			"404": operations.Problem("`DAN_NOT_FOUND`"),
		},
	}, h.List(threadOf(danSubject)))
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:   "createDanComment",
		MaxBodyBytes:  comments.MaxBody,
		Method:        http.MethodPost,
		Path:          "/dans/{id}/comments",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Comments"},
		Summary:       "Comment on a dan course",
		Description:   "Requires sign-in. As commenting on a chart, for a published 段位 course; the course's maker is told of a top-level comment.",
		Responses: map[string]*huma.Response{
			"201": {Description: "The comment as posted."},
			"400": operations.Problem("`COMMENT_INVALID` empty, over 10000 characters or with control characters, `COMMENT_TOO_DEEP` the parent is already 999 levels deep"),
			"404": operations.Problem("`DAN_NOT_FOUND`, `COMMENT_NOT_FOUND` the parent does not exist or is on another thread"),
			"409": operations.Problem("`COMMENT_DELETED` the parent was deleted or removed"),
			"429": operations.Problem("`RATE_LIMITED` more than 8 comments in the last minute; `Retry-After: 60`"),
		},
	}, true), h.Create(threadOf(danSubject)))
	operations.Register(api, huma.Operation{
		OperationID: "getComment",
		Method:      http.MethodGet,
		Path:        "/comments/{id}",
		Tags:        []string{"Comments"},
		Summary:     "Get a comment with its replies",
		Description: "Anyone may call it; a signed-in caller also gets their own votes. A comment's permalink: the comment (of a published chart or course) and every reply below it, at most 1500, ordered by `sort`.",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "The comment and its reply tree."},
			"400": operations.Problem("`QUERY_INVALID` unknown `sort`"),
			"404": operations.Problem("`COMMENT_NOT_FOUND`"),
		},
	}, h.One)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:  "editComment",
		MaxBodyBytes: comments.MaxBody,
		Method:       http.MethodPatch,
		Path:         "/comments/{id}",
		Tags:         []string{"Comments"},
		Summary:      "Edit your own comment",
		Description:  "Requires sign-in; only the comment's author may edit it. Changes the text and sets `editedAt`.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The comment as it now reads."},
			"400": operations.Problem("`COMMENT_INVALID`"),
			"403": operations.Problem("`FORBIDDEN` not the author, `CSRF_INVALID`"),
			"404": operations.Problem("`COMMENT_NOT_FOUND`"),
			"409": operations.Problem("`COMMENT_DELETED`"),
		},
	}, true), h.Edit)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "deleteComment",
		Method:      http.MethodDelete,
		Path:        "/comments/{id}",
		Tags:        []string{"Comments"},
		Summary:     "Delete or remove a comment",
		Description: "Requires sign-in; the comment's author may delete it and a source manager may remove anyone's (the author is then told, without the manager's name). A comment without replies disappears, together with placeholder ancestors left only for it; one with replies keeps its place without author or text. Repeating the request on a placeholder changes nothing.",
		Responses: map[string]*huma.Response{
			"200": {Description: "Done."},
			"403": operations.Problem("`FORBIDDEN` neither the author nor a manager, `CSRF_INVALID`"),
			"404": operations.Problem("`COMMENT_NOT_FOUND`"),
		},
	}, true), h.Delete)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "voteComment",
		Method:      http.MethodPut,
		Path:        "/comments/{id}/vote",
		Tags:        []string{"Comments"},
		Summary:     "Vote on a comment",
		Description: "Requires sign-in. Sets, changes or withdraws the caller's vote: 1 is an upvote, -1 a 何意味 (\"what?\", which the API calls a downvote and which takes nothing off the score), 0 withdraws. Withdrawing stays possible after the comment was deleted. The author is told when the upvotes reach a milestone.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The comment's tally after the vote."},
			"400": operations.Problem("`VOTE_INVALID` `value` missing or not 1, 0 or -1"),
			"404": operations.Problem("`COMMENT_NOT_FOUND`"),
			"409": operations.Problem("`COMMENT_DELETED` a vote other than 0 on a deleted or removed comment"),
		},
	}, true), h.Vote)
	operations.Register(api, huma.Operation{
		OperationID: "listUserComments",
		Method:      http.MethodGet,
		Path:        "/users/{id}/comments",
		Tags:        []string{"Comments"},
		Summary:     "List a player's comments in this source",
		Description: "Anyone may call it; a signed-in caller also gets their own votes. The player's live comments on published charts and courses of this source, out of their threads (`replies` is always empty), 20 a page. Each names what it hangs on (`chartId`, or `danId` with `danTitle`).",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "One page of the player's comments."},
			"400": operations.Problem("`QUERY_INVALID` unknown `sort` or bad `page`"),
			"404": operations.Problem("`USER_NOT_FOUND` the ID does not have the form of a player ID"),
		},
	}, h.ByAuthor)
}

package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/comments"
	"ourtaiko.dev/net/internal/files"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// The comments under an announcement are package comments' threads, as under a song of a
// song source: replies, votes, orders, editing and removal are that package's. They are kept in
// net.comments and net.comment_votes, which this server's connection finds by those names.
// What is of the site is here: the thread is an announcement, the site's administrator may
// remove a comment, and nobody is sent a notice (the site keeps none of its own).

var announcementThreads = comments.Kind{Column: "announcement_id", Table: "announcements"}

var errNoAnnouncement = web.NewProblem(http.StatusNotFound, "ANNOUNCEMENT_NOT_FOUND", "公告不存在")

// announcementThread reads the announcement id as what comments hang on.
func announcementThread(ctx context.Context, id string, db comments.RowScanner, lock string) (comments.Thread, error) {
	t := comments.Thread{Kind: announcementThreads}
	err := db.QueryRow(ctx, `SELECT id,comment_count FROM net.announcements WHERE id=$1 `+lock, id).Scan(&t.ID, &t.CommentCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, errNoAnnouncement
	}
	return t, err
}

// comments is the site as a host of comments.
func (s *Server) comments() *comments.Host {
	return &comments.Host{
		DB:    s.DB,
		Kinds: []comments.Kind{announcementThreads},
		// A comment goes with its announcement (the foreign key deletes it), so every comment
		// there is hangs on one that is on show.
		Shown: `true`,
		Viewer: func(ctx context.Context) string {
			v, err := s.sessions().Local(operations.Request(ctx))
			if err != nil {
				return ""
			}
			return v.User.ID
		},
		Writer: func(ctx context.Context) (comments.Writer, error) {
			v, err := s.user(ctx, true)
			return comments.Writer{ID: v.User.ID, Nickname: v.User.Nickname, AvatarPath: files.Path(v.User.AvatarURL), Moderator: v.User.SiteAdmin}, err
		},
		Profiles: func(ctx context.Context, ids []string) map[string]comments.Profile {
			known := s.profiles(ctx, ids)
			shown := map[string]comments.Profile{}
			for _, id := range ids {
				p, ok := known[id]
				if !ok {
					p.Nickname = "未知用户"
				}
				shown[id] = comments.Profile{Nickname: p.Nickname, AvatarPath: files.Path(p.AvatarURL)}
			}
			return shown
		},
	}
}

// commentOperations declares the comments under announcements (package comments).
func (s *Server) commentOperations(api huma.API) {
	h := s.comments()
	operations.Register(api, huma.Operation{
		OperationID: "listAnnouncementComments",
		Method:      http.MethodGet,
		Path:        "/announcements/{id}/comments",
		Tags:        []string{"Comments"},
		Summary:     "List an announcement's comments",
		Description: "One page (20) of the announcement's top-level comments, each with its tree of replies (at most 1500 replies over the page; a reply cut off is reached through its own `GET /comments/{id}`). With a website session, `myVote` is the viewer's own vote.",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "One page of comment trees."},
			"400": operations.Problem("`QUERY_INVALID` unknown `sort` or `page` out of range"),
			"404": operations.Problem("`ANNOUNCEMENT_NOT_FOUND`"),
		},
	}, h.List(announcementThread))
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:   "createAnnouncementComment",
		MaxBodyBytes:  comments.MaxBody,
		Method:        http.MethodPost,
		Path:          "/announcements/{id}/comments",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Comments"},
		Summary:       "Comment on an announcement",
		Description:   "Posts a comment under the announcement, or with `parentId` a reply to one of its comments. The author's own upvote is counted from the start. A player may post 8 comments a minute (429 `RATE_LIMITED` with `Retry-After: 60` beyond that). The body may be at most 64 KiB.",
		Responses: map[string]*huma.Response{
			"201": {Description: "The comment as posted."},
			"400": operations.Problem("`COMMENT_INVALID` empty, too long or with control characters, `COMMENT_TOO_DEEP` the parent is at depth 999"),
			"404": operations.Problem("`ANNOUNCEMENT_NOT_FOUND`, `COMMENT_NOT_FOUND` no such parent under this announcement"),
			"409": operations.Problem("`COMMENT_DELETED` the parent was deleted or removed"),
		},
	}, true), h.Create(announcementThread))
	operations.Register(api, huma.Operation{
		OperationID: "getCommentSite",
		Method:      http.MethodGet,
		Path:        "/comments/{id}",
		Tags:        []string{"Comments"},
		Summary:     "Get an announcement comment thread",
		Description: "A comment under an announcement and every reply below it (at most 1500): the comment's permalink. With a website session, `myVote` is the viewer's own vote.",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "The comment with its replies."},
			"400": operations.Problem("`QUERY_INVALID` unknown `sort`"),
			"404": operations.Problem("`COMMENT_NOT_FOUND`"),
		},
	}, h.One)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:  "editCommentSite",
		MaxBodyBytes: comments.MaxBody,
		Method:       http.MethodPatch,
		Path:         "/comments/{id}",
		Tags:         []string{"Comments"},
		Summary:      "Edit an announcement comment",
		Description:  "Changes the text of the signed-in player's own comment; `editedAt` is set when the text changed.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The comment as it now reads (without its replies)."},
			"400": operations.Problem("`COMMENT_INVALID`"),
			"403": operations.Problem("`CSRF_INVALID`, `FORBIDDEN` not the comment's author"),
			"404": operations.Problem("`COMMENT_NOT_FOUND`"),
			"409": operations.Problem("`COMMENT_DELETED`"),
		},
	}, true), h.Edit)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "deleteCommentSite",
		Method:      http.MethodDelete,
		Path:        "/comments/{id}",
		Tags:        []string{"Comments"},
		Summary:     "Delete an announcement comment",
		Description: "The author deletes their own comment, or the site administrator removes anyone's. A comment without replies disappears (with any deleted ancestors left only for it); one with replies keeps its place without author or text. Repeating the request on a comment already deleted changes nothing.",
		Responses: map[string]*huma.Response{
			"200": {Description: "Deleted."},
			"403": operations.Problem("`CSRF_INVALID`, `FORBIDDEN` neither the author nor the site administrator"),
			"404": operations.Problem("`COMMENT_NOT_FOUND`"),
		},
	}, true), h.Delete)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "voteCommentSite",
		Method:      http.MethodPut,
		Path:        "/comments/{id}/vote",
		Tags:        []string{"Comments"},
		Summary:     "Vote on an announcement comment",
		Description: "Sets, changes or withdraws the signed-in player's vote on a comment. A downvote takes nothing off the score, which is the number of upvotes. A vote on a deleted comment can only be withdrawn.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The comment's tally after the vote."},
			"400": operations.Problem("`VOTE_INVALID` `value` missing or not 1, 0 or -1"),
			"404": operations.Problem("`COMMENT_NOT_FOUND`"),
			"409": operations.Problem("`COMMENT_DELETED` a vote other than 0 on a deleted comment"),
		},
	}, true), h.Vote)
}

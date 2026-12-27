package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/comments"
	"ourtaiko.dev/net/internal/dans"
	"ourtaiko.dev/net/internal/files"
	"ourtaiko.dev/net/internal/netdb"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// The comments under an announcement and under a 段位 course are package comments' threads, as
// under a song of a song source: replies, votes, orders, editing and removal are that package's.
// They are kept in net.comments and net.comment_votes, which this server's connection finds by
// those names. What is of the site is here: what a thread hangs on, who may remove a comment
// (the site's administrator; under a course its managers too), and that what happens under a
// course is told (notices.go), under an announcement nobody is.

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
		Kinds: []comments.Kind{announcementThreads, dans.Threads},
		// A comment goes with its announcement (the foreign key deletes it), so one under an
		// announcement hangs on one that is on show. A deleted course's stay out of sight.
		Joins: ` LEFT JOIN dan_courses d ON d.id=m.dan_id`,
		Shown: `(m.dan_id IS NULL OR ` + netdb.PublishedDan + `)`,
		Title: `d.title`,
		Viewer: func(ctx context.Context) string {
			v, err := s.sessions().Local(operations.Request(ctx))
			if err != nil {
				return ""
			}
			return v.User.ID
		},
		Writer: func(ctx context.Context) (comments.Writer, error) {
			v, err := s.user(ctx, true)
			return comments.Writer{ID: v.User.ID, Nickname: v.User.Nickname, AvatarPath: files.Path(v.User.AvatarURL),
				Moderates: func(kind comments.Kind) bool {
					return v.User.SiteAdmin || (kind == dans.Threads && v.User.managesDans())
				}}, err
		},
		Profiles: s.shownProfiles,
		Tell: func(ctx context.Context, tx pgx.Tx, e comments.Event) error {
			if e.Thread != dans.Threads {
				return nil
			}
			return s.notices().OfComment("dan_comment")(ctx, tx, e)
		},
	}
}

// shownProfiles is how the given players are shown beside what they said or did, a placeholder
// for one the account center does not know.
func (s *Server) shownProfiles(ctx context.Context, ids []string) map[string]comments.Profile {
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
}

// commentOperations declares the comments under announcements and 段位 courses (package comments).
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
		Description:   "Posts a comment under the announcement, or with `parentId` a reply to one of its comments. The author's own upvote is counted from the start. A player may post 8 comments a minute. The body may be at most 64 KiB.",
		Responses: map[string]*huma.Response{
			"201": {Description: "The comment as posted."},
			"400": operations.Problem("`COMMENT_INVALID` empty, too long or with control characters, `COMMENT_TOO_DEEP` the parent is at depth 999"),
			"404": operations.Problem("`ANNOUNCEMENT_NOT_FOUND`, `COMMENT_NOT_FOUND` no such parent under this announcement"),
			"409": operations.Problem("`COMMENT_DELETED` the parent was deleted or removed"),
			"429": operations.RetryAfter(operations.Problem("`RATE_LIMITED` more than 8 comments in the last minute"), 60),
		},
	}, true), h.Create(announcementThread))
	operations.Register(api, huma.Operation{
		OperationID: "listDanComments",
		Method:      http.MethodGet,
		Path:        "/dans/{id}/comments",
		Tags:        []string{"Comments"},
		Summary:     "List a dan course's comments",
		Description: "One page (20) of a published 段位 course's top-level comments, as an announcement's.",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "One page of comment trees."},
			"400": operations.Problem("`QUERY_INVALID` unknown `sort` or `page` out of range"),
			"404": operations.Problem("`DAN_NOT_FOUND`"),
		},
	}, h.List(dans.Thread))
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:   "createDanComment",
		MaxBodyBytes:  comments.MaxBody,
		Method:        http.MethodPost,
		Path:          "/dans/{id}/comments",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Comments"},
		Summary:       "Comment on a dan course",
		Description:   "Posts a comment under a published 段位 course, or with `parentId` a reply to one of its comments, as under an announcement (8 comments a minute over both). The course's maker is told of a top-level comment, the parent's author of a reply.",
		Responses: map[string]*huma.Response{
			"201": {Description: "The comment as posted."},
			"400": operations.Problem("`COMMENT_INVALID` empty, too long or with control characters, `COMMENT_TOO_DEEP` the parent is at depth 999"),
			"404": operations.Problem("`DAN_NOT_FOUND`, `COMMENT_NOT_FOUND` no such parent under this course"),
			"409": operations.Problem("`COMMENT_DELETED` the parent was deleted or removed"),
			"429": operations.RetryAfter(operations.Problem("`RATE_LIMITED` more than 8 comments in the last minute"), 60),
		},
	}, true), h.Create(dans.Thread))
	// A player's own page lists what they said of the courses: only that kind of thread.
	ofDans := s.comments()
	ofDans.Kinds, ofDans.Shown = []comments.Kind{dans.Threads}, `m.dan_id IS NOT NULL AND `+netdb.PublishedDan
	operations.Register(api, huma.Operation{
		OperationID: "listUserDanComments",
		Method:      http.MethodGet,
		Path:        "/users/{id}/comments",
		Tags:        []string{"Comments"},
		Summary:     "List a player's comments on dan courses",
		Description: "Anyone may call it; a signed-in caller also gets their own votes. The player's live comments on published 段位 courses, out of their threads (`replies` is always empty), 20 a page. Each names its course (`danId`, `danTitle`). Those on songs are each source's (`GET /sources/{source}/users/{id}/comments`).",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "One page of the player's comments."},
			"400": operations.Problem("`QUERY_INVALID` unknown `sort` or bad `page`"),
			"404": operations.Problem("`USER_NOT_FOUND` the ID does not have the form of a player ID"),
		},
	}, ofDans.ByAuthor)
	operations.Register(api, huma.Operation{
		OperationID: "getCommentSite",
		Method:      http.MethodGet,
		Path:        "/comments/{id}",
		Tags:        []string{"Comments"},
		Summary:     "Get a comment thread of the site",
		Description: "A comment under an announcement or a 段位 course and every reply below it (at most 1500): the comment's permalink. With a website session, `myVote` is the viewer's own vote.",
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
		Summary:      "Edit a comment of the site",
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
		Summary:     "Delete a comment of the site",
		Description: "The author deletes their own comment, or the site administrator removes anyone's; under a 段位 course a manager of either source may too, and the author is told. A comment without replies disappears (with any deleted ancestors left only for it); one with replies keeps its place without author or text. Repeating the request on a comment already deleted changes nothing.",
		Responses: map[string]*huma.Response{
			"200": {Description: "Deleted."},
			"403": operations.Problem("`CSRF_INVALID`, `FORBIDDEN` neither the author nor one who may remove it"),
			"404": operations.Problem("`COMMENT_NOT_FOUND`"),
		},
	}, true), h.Delete)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "voteCommentSite",
		Method:      http.MethodPut,
		Path:        "/comments/{id}/vote",
		Tags:        []string{"Comments"},
		Summary:     "Vote on a comment of the site",
		Description: "Sets, changes or withdraws the signed-in player's vote on a comment. A downvote takes nothing off the score, which is the number of upvotes. A vote on a deleted comment can only be withdrawn.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The comment's tally after the vote."},
			"400": operations.Problem("`VOTE_INVALID` `value` missing or not 1, 0 or -1"),
			"404": operations.Problem("`COMMENT_NOT_FOUND`"),
			"409": operations.Problem("`COMMENT_DELETED` a vote other than 0 on a deleted comment"),
		},
	}, true), h.Vote)
}

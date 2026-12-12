package comments

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// A vote is an upvote (1) or a 何意味 "what?" (-1), which the API and the tables still call a
// downvote; 0 withdraws it. A 何意味 is no bad mark: it takes nothing off, so the score is the
// upvotes. The website shows the two counts side by side.

// VoteResult is the target's tally after the viewer's vote was applied.
type VoteResult struct {
	Score     int "json:\"score\" doc:\"Equal to `upvotes`.\""
	Upvotes   int `json:"upvotes"`
	Downvotes int `json:"downvotes"`
	MyVote    int `json:"myVote" enum:"1,0,-1"`
}

// ReadVote reads the vote a request carries, {"value": 1 | 0 | -1}. It reports false after
// answering.
func ReadVote(p web.Problems, w http.ResponseWriter, r *http.Request) (int, bool) {
	var body struct {
		Value *int `json:"value"`
	}
	if !p.Decode(w, r, &body) {
		return 0, false
	}
	if body.Value == nil || *body.Value < -1 || *body.Value > 1 {
		p.Problem(w, 400, "VOTE_INVALID", "投票值必须为 1、0 或 -1")
		return 0, false
	}
	return *body.Value, true
}

// ApplyVote sets, changes or withdraws (value 0) one user's vote on a row.
func ApplyVote(ctx context.Context, tx pgx.Tx, table, column string, target any, user string, value int) error {
	var e error
	if value == 0 {
		_, e = tx.Exec(ctx, `DELETE FROM `+table+` WHERE `+column+`=$1 AND user_id=$2`, target, user)
	} else {
		_, e = tx.Exec(ctx, `INSERT INTO `+table+`(`+column+`,user_id,value) VALUES($1,$2,$3)
 ON CONFLICT(`+column+`,user_id) DO UPDATE SET value=EXCLUDED.value,voted_at=now() WHERE `+table+`.value<>EXCLUDED.value`, target, user, value)
	}
	return e
}

// VoteBody is the vote a request carries, {"value": 1 | 0 | -1}.
type VoteBody struct {
	Value *int `json:"value" nullable:"false" enum:"1,0,-1" doc:"1 upvote, -1 downvote (何意味), 0 withdraw the vote."`
}

// Read is the vote, or its problem.
func (b VoteBody) Read() (int, error) {
	if b.Value == nil || *b.Value < -1 || *b.Value > 1 {
		return 0, web.NewProblem(400, "VOTE_INVALID", "投票值必须为 1、0 或 -1")
	}
	return *b.Value, nil
}

// VoteInput is what Vote reads of a request.
type VoteInput struct {
	ID
	Body VoteBody
}

// Vote is the writer's vote on the comment the path names.
func (h *Host) Vote(ctx context.Context, in *VoteInput) (*operations.Answer[VoteResult], error) {
	u, e := h.Writer(ctx)
	if e != nil {
		return nil, e
	}
	value, e := in.Body.Read()
	if e != nil {
		return nil, e
	}
	tx, e := h.DB.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	c, e := h.lock(ctx, in.ID.ID, tx, "FOR UPDATE OF m")
	if e != nil {
		return nil, e
	}
	// Withdrawing a vote stays possible after a comment was deleted.
	if value != 0 && c.gone {
		return nil, web.NewProblem(409, "COMMENT_DELETED", "评论已删除")
	}
	if e = ApplyVote(ctx, tx, "comment_votes", "comment_id", c.id, u.ID, value); e != nil {
		return nil, e
	}
	result := VoteResult{MyVote: value}
	e = tx.QueryRow(ctx, `SELECT upvotes,downvotes FROM comments WHERE id=$1`, c.id).Scan(&result.Upvotes, &result.Downvotes)
	// The author's own vote is nothing to tell them.
	if e == nil && value == 1 && c.authorID != u.ID {
		e = h.tell(ctx, tx, Event{Kind: Upvoted, Recipient: c.authorID, Thread: c.thread, ThreadID: c.threadID, CommentID: c.id, Upvotes: result.Upvotes})
	}
	if e == nil {
		e = tx.Commit(ctx)
	}
	if e != nil {
		return nil, e
	}
	result.Score = result.Upvotes
	return operations.With(result), nil
}

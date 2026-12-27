package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/comments"
	"ourtaiko.dev/net/internal/web/operations"
)

// Votes on charts and comments: an upvote (1) or a 何意味 "what?" (-1), which the
// API and the tables still call a downvote. A 何意味 takes nothing off the score. The website shows the two counts side by side.
// VoteResult is the target's tally after the viewer's vote was applied.
type VoteResult = comments.VoteResult

type voteChartInput struct {
	ChartRef
	Body comments.VoteBody
}

func (s *Server) voteChart(ctx context.Context, in *voteChartInput) (*operations.Answer[VoteResult], error) {
	u, e := s.user(ctx, true)
	if e != nil {
		return nil, e
	}
	value, e := in.Body.Read()
	if e != nil {
		return nil, e
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	// The lock also serializes the vote with a deletion.
	chart, e := chartSubject(ctx, in.ID, tx, subjectWriteLock)
	if e != nil {
		return nil, e
	}
	if e = comments.ApplyVote(ctx, tx, "chart_votes", "chart_id", chart.ID, u.User.ID, value); e != nil {
		return nil, e
	}
	result := VoteResult{MyVote: value}
	e = tx.QueryRow(ctx, `SELECT COALESCE((SELECT upvotes FROM chart_stats WHERE chart_id=$1),0),COALESCE((SELECT downvotes FROM chart_stats WHERE chart_id=$1),0)`, chart.ID).Scan(&result.Upvotes, &result.Downvotes)
	// A milestone names no voter; the owner's own vote never notifies them.
	if e == nil && value == 1 {
		for _, owner := range chart.Owners {
			if owner == u.User.ID {
				continue
			}
			if e = s.notices().NotifyUpvotes(ctx, tx, Notice{Recipient: owner, Kind: "chart_upvotes", SubjectID: chart.ID}, result.Upvotes); e != nil {
				break
			}
		}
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

// gameChartVote is the player's own vote on a chart (1, -1, or 0 for none). The game asks it
// after a play, to offer the vote only to a player who has not given one; the vote itself is
// voteChart's, with the game's token (PUT /api/game/charts/{id}/vote).
func (s *Server) gameChartVote(ctx context.Context, in *ChartRef) (*operations.Answer[getGameChartVoteResponse], error) {
	u, err := s.user(ctx, false)
	if err != nil {
		return nil, err
	}
	subject, err := chartSubject(ctx, in.ID, s.DB, "")
	if err != nil {
		return nil, err
	}
	value := 0
	err = s.DB.QueryRow(ctx, `SELECT value FROM chart_votes WHERE chart_id=$1 AND user_id=$2`, subject.ID, u.User.ID).Scan(&value)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	return operations.With(getGameChartVoteResponse{value}), nil
}

type getGameChartVoteResponse struct {
	MyVote int `json:"myVote" enum:"1,0,-1" doc:"1 upvote, -1 何意味 (\"what?\"), 0 none."`
}

// viewer is the signed-in user by the website cookie alone, without asking the
// account center; empty for a guest.
func (s *Server) viewer(r *http.Request) string {
	v, e := s.sessions().Local(r)
	if e != nil {
		return ""
	}
	return v.User.ID
}

// voteOperations declares the votes on songs.
func (s *Server) voteOperations(api huma.API) {
	operations.Register(api, huma.Operation{
		OperationID: "setGameChartVote",
		Method:      http.MethodPut,
		Path:        "/game/charts/{id}/vote",
		Tags:        []string{"Game"},
		Summary:     "Vote on a chart from the game",
		Description: "Sets, changes or withdraws the signed-in player's vote on a published chart; the same as\nthe website's chart vote, with the game's token. Must be sent without an `Origin` header.",
		Security:    operations.GameToken,
		Responses: map[string]*huma.Response{
			"200": {Description: "The chart's tally after the vote."},
			"400": operations.Problem("`VOTE_INVALID` value missing or not 1, 0 or -1"),
			"401": {Ref: "#/components/responses/Unauthorized"},
			"404": operations.Problem("`CHART_NOT_FOUND`"),
		},
	}, s.voteChart)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "voteChart",
		Method:      http.MethodPut,
		Path:        "/charts/{id}/vote",
		Tags:        []string{"Charts"},
		Summary:     "Vote on a chart",
		Description: "Sets, changes or withdraws the signed-in user's vote on a chart: `1` is an upvote, `-1` a \"what?\" (kept as a downvote count but taking nothing off the score), `0` withdraws the vote. Upvote milestones notify the chart's owners.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The chart's tally after the vote"},
			"400": operations.Problem("`VOTE_INVALID` (`value` missing or not -1, 0 or 1)"),
			"404": operations.Problem("`CHART_NOT_FOUND`"),
		},
	}, true), s.voteChart)
}

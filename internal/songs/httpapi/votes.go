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

// Votes on charts, 段位 courses and comments: an upvote (1) or a 何意味 "what?" (-1), which the
// API and the tables still call a downvote. A 何意味 takes nothing off the score. The website shows the two counts side by side.
// VoteResult is the target's tally after the viewer's vote was applied.
type VoteResult = comments.VoteResult

// applyVote sets, changes or withdraws (value 0) one user's vote on a row.
var applyVote = comments.ApplyVote

type voteChartInput struct {
	ChartRef
	Body comments.VoteBody
}

func (s *Server) voteChart(ctx context.Context, in *voteChartInput) (*operations.Answer[VoteResult], error) {
	return s.voteSubject(ctx, in.ID, in.Body, chartSubject)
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
	err = s.DB.QueryRow(ctx, `SELECT value FROM chart_votes WHERE chart_id=$1 AND user_id=$2`, subject.chartID, u.User.ID).Scan(&value)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	return operations.With(getGameChartVoteResponse{value}), nil
}

type getGameChartVoteResponse struct {
	MyVote int `json:"myVote" enum:"1,0,-1" doc:"1 upvote, -1 何意味 (\"what?\"), 0 none."`
}

// voteDan is a chart vote on a 段位 course; the course keeps its own tallies.
type voteDanInput struct {
	DanRef
	Body comments.VoteBody
}

func (s *Server) voteDan(ctx context.Context, in *voteDanInput) (*operations.Answer[VoteResult], error) {
	return s.voteSubject(ctx, in.ID, in.Body, danSubject)
}

func (s *Server) voteSubject(ctx context.Context, id string, vote comments.VoteBody, load subjectLoader) (*operations.Answer[VoteResult], error) {
	u, e := s.user(ctx, true)
	if e != nil {
		return nil, e
	}
	value, e := vote.Read()
	if e != nil {
		return nil, e
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	// The lock also serializes the vote with a deletion.
	subject, e := load(ctx, id, tx, subjectWriteLock)
	if e != nil {
		return nil, e
	}
	table, tally, kind := "chart_votes", `SELECT COALESCE((SELECT upvotes FROM chart_stats WHERE chart_id=$1),0),COALESCE((SELECT downvotes FROM chart_stats WHERE chart_id=$1),0)`, "chart_upvotes"
	if subject.danID != "" {
		table, tally, kind = "dan_votes", `SELECT upvotes,downvotes FROM dan_courses WHERE id=$1`, "dan_upvotes"
	}
	if e = applyVote(ctx, tx, table, subject.column(), subject.id(), u.User.ID, value); e != nil {
		return nil, e
	}
	result := VoteResult{MyVote: value}
	e = tx.QueryRow(ctx, tally, subject.id()).Scan(&result.Upvotes, &result.Downvotes)
	// A milestone names no voter; the owner's own vote never notifies them.
	if e == nil && value == 1 {
		for _, owner := range subject.owners {
			if owner == u.User.ID {
				continue
			}
			if e = notifyUpvoteMilestone(ctx, tx, kind, owner, Notice{ChartID: subject.chartID, DanID: subject.danID}, result.Upvotes); e != nil {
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

// viewer is the signed-in user by the website cookie alone, without asking the
// account center; empty for a guest.
func (s *Server) viewer(r *http.Request) string {
	v, e := s.sessions().Local(r)
	if e != nil {
		return ""
	}
	return v.User.ID
}

// voteOperations declares the votes on songs and 段位 courses.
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
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "voteDan",
		Method:      http.MethodPut,
		Path:        "/dans/{id}/vote",
		Tags:        []string{"Dans"},
		Summary:     "Vote on a dan course",
		Description: "Any signed-in player sets, changes or withdraws (0) their own vote on a published course: 1 is an upvote, -1 a \"何意味\" (kept as a downvote, takes nothing off the score).",
		Responses: map[string]*huma.Response{
			"200": {Description: "The course's tally after the vote"},
			"400": operations.Problem("`VOTE_INVALID` value missing or not 1, 0 or -1"),
			"404": operations.Problem("`DAN_NOT_FOUND`"),
		},
	}, true), s.voteDan)
}

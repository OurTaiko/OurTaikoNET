package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"regexp"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/files"
	"ourtaiko.dev/net/internal/web/operations"
)

// Two players, on one machine or on two: each one's score is sent under their own account, and
// the game says with both which play they are of (net.scores.match_id, match_seat, match_remote).

// gameScoreSubmission is what the score routes take: a score, and beside it the two-player play
// it is of. The match is no part of the score: a request is the same request with and without
// it (the digest is the scoreSubmission's alone), and a 段位 attempt's scores have none.
type gameScoreSubmission struct {
	scoreSubmission
	// Kept as it came, so that one of the wrong type does not refuse the score (readScoreMatch).
	Match json.RawMessage `json:"match,omitempty"`
}

// Schema describes a submission as the document does (GameScoreSubmission).
func (gameScoreSubmission) Schema(huma.Registry) *huma.Schema {
	return operations.Ref("GameScoreSubmission")
}

// scoreMatch is the match a game sends with a score.
type scoreMatch struct {
	ID   string `json:"id"`
	Seat int    `json:"seat"`
	// The two played on a machine each. Left out, as games from before that do, it is one machine.
	Remote remoteFlag `json:"remote"`
}

// remoteFlag is true or false and nothing else: decoding a bool takes null for one left out,
// which would link a play of two machines as one of one.
type remoteFlag bool

func (v *remoteFlag) UnmarshalJSON(raw []byte) error {
	switch string(raw) {
	case "true":
		*v = true
	case "false":
		*v = false
	default:
		return errors.New("remote is not a boolean")
	}
	return nil
}

var matchIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// readScoreMatch is the match sent with a score; nil when there is none, or it is not one. As
// with a recording, a match that is not valid must not lose the score.
func readScoreMatch(raw json.RawMessage) *scoreMatch {
	if len(raw) == 0 {
		return nil
	}
	var match scoreMatch
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&match) != nil || !matchIDPattern.MatchString(match.ID) || (match.Seat != 1 && match.Seat != 2) {
		return nil
	}
	return &match
}

// linkMatch puts a kept score in a match, and says so in it. It does not when the score is
// already in one, or does not fit beside the match's other score: another song, the same player,
// a seat that is taken (so a third score never fits), or one of the two on one machine and the
// other not. The match's lock is held until tx ends, so that of two scores arriving together the
// later sees the earlier.
func (s *Server) linkMatch(ctx context.Context, tx pgx.Tx, score *Score, match *scoreMatch) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "score-match:"+s.source().schema()+":"+match.ID); err != nil {
		return err
	}
	linked, err := tx.Exec(ctx, `UPDATE scores sc SET match_id=$2,match_seat=$3,match_remote=$4 FROM chart_difficulties d
	 WHERE sc.id=$1 AND d.id=sc.difficulty_id AND sc.match_id IS NULL AND NOT EXISTS(
	  SELECT 1 FROM scores other JOIN chart_difficulties od ON od.id=other.difficulty_id
	   WHERE other.source=sc.source AND other.match_id=$2 AND (other.match_seat=$3 OR other.match_remote<>$4 OR other.user_id=sc.user_id OR od.chart_id<>d.chart_id))`,
		score.ID, match.ID, match.Seat, bool(match.Remote))
	if err != nil {
		return err
	}
	if linked.RowsAffected() == 1 {
		score.TwoPlayer, score.Remote = true, bool(match.Remote)
	}
	return nil
}

// ScorePartner is the other player's score of a two-player play.
type ScorePartner struct {
	Seat   int         `json:"seat" minimum:"1" maximum:"2" doc:"The other player's seat: 1 (1P) or 2 (2P)."`
	Score  Score       `json:"score"`
	Level  int         `json:"level" doc:"The level of the block the other player played."`
	Player ScorePlayer `json:"player"`
}

func init() {
	operations.Describe(ScorePartner{}, "The other player's score of a two-player play.")
}

// scorePartner is the score beside the given one in its match, without its player's name and
// picture; nil when there is none, or its chart is not on show.
func scorePartner(ctx context.Context, tx pgx.Tx, score string) (*ScorePartner, error) {
	rows, err := tx.Query(ctx, `SELECT `+scoreColumns+`,sc.match_seat,d.level
	 FROM scores me JOIN scores sc ON sc.source=me.source AND sc.match_id=me.match_id AND sc.match_seat<>me.match_seat
	 JOIN chart_difficulties d ON d.id=sc.difficulty_id JOIN charts c ON c.id=d.chart_id
	 WHERE me.id=$1 AND `+publishedChart, score)
	if err != nil {
		return nil, err
	}
	partners, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*ScorePartner, error) {
		var v ScorePartner
		err := row.Scan(append(v.Score.fields(), &v.Seat, &v.Level)...)
		return &v, err
	})
	if err != nil || len(partners) == 0 {
		return nil, err
	}
	return partners[0], nil
}

// scorePlayer is a play's player as its page names them.
func scorePlayer(id string, p account.PublicProfile) ScorePlayer {
	return ScorePlayer{ID: id, Nickname: p.Nickname, AvatarPath: files.Path(p.AvatarURL)}
}

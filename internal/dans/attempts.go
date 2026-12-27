package dans

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/awards"
	"ourtaiko.dev/net/internal/rewards/rules"
	"ourtaiko.dev/net/internal/web"
)

// Scores is a song source as the keeper of the scores that come with an attempt.
type Scores interface {
	// ReadDanScore reads a score as the game sends it with an attempt; its error is the problem
	// to answer when it is not one.
	ReadDanScore(raw json.RawMessage) (Score, error)
	// DanScore is the kept score id as the game reads it.
	DanScore(ctx context.Context, tx pgx.Tx, id string) (any, error)
}

// Score is a song's score that came with an attempt.
type Score interface {
	// Payload is the score as an attempt's digest counts it.
	Payload() json.RawMessage
	// Save keeps the score under key in the attempt's transaction and returns its ID; nil when
	// it is left out: its block is gone or not published, cannot be scored, or is not what was
	// played.
	Save(ctx context.Context, tx pgx.Tx, user, key string) (*string, error)
}

// Attempt is a recorded attempt.
type Attempt struct {
	ID          string `json:"id"`
	CourseID    string `json:"courseId"`
	Verdict     int    `json:"verdict"`
	SongsPlayed int    `json:"songsPlayed"`
	// The scores of the songs played, in order; null where a song's score is not known.
	ScoreIDs    []*string `json:"scoreIds"`
	SubmittedAt time.Time `json:"submittedAt"`
}

// Played is an attempt as a game sends it.
type Played struct {
	CourseID string
	Verdict  int
	// Scores are the played songs' scores in song order, nil for a song without one.
	Scores []Score
	// SongsPlayed is how many songs were played, from a game before the scores came with the
	// attempt (Scores is nil): it sends them on their own, and they are looked for by time
	// (net.dan_attempt_scores), when the attempt comes and as each score follows it.
	SongsPlayed *int
}

// Reply is an attempt as kept, with its scores and what it earned.
type Reply struct {
	Attempt Attempt `json:"attempt"`
	Scores  []any   `json:"scores"`
	// What the attempt earned (profile.Server.Grant); null when nothing was recorded.
	Profile json.RawMessage `json:"profile"`
	// ProfileRejected is why the attempt will never earn anything, a code.
	ProfileRejected string `json:"profileRejected,omitempty"`
}

var errAttempt = web.NewProblem(422, "DAN_ATTEMPT_INVALID", "段位成绩无效")

// ErrKey answers an attempt without a key that names it (ValidKey).
var ErrKey = web.NewProblem(400, "IDEMPOTENCY_KEY_INVALID", "需要 Idempotency-Key")

// ValidKey: 8–128 printable ASCII characters without spaces.
func ValidKey(key string) bool {
	return len(key) >= 8 && len(key) <= 128 && !strings.ContainsFunc(key, func(c rune) bool { return c < 0x21 || c > 0x7e })
}

func (p Played) songs() int {
	if p.SongsPlayed != nil {
		return *p.SongsPlayed
	}
	return len(p.Scores)
}

// digest is what tells an attempt sent again under its key from another one. It stands in
// dan_attempts.payload_digest, and a game sends an attempt it had no answer to again however
// long after: how it is worked out does not change, and it names no source, so that an attempt a
// game first sent to a source is the same one sent to the site.
func (p Played) digest() string {
	digest := web.Hash(strings.Join([]string{p.CourseID, strconv.Itoa(p.Verdict), strconv.Itoa(p.songs())}, "|"))
	if p.Scores == nil {
		return digest
	}
	// The scores follow for an attempt that came with them, as the array the game sent.
	parts := make([]string, len(p.Scores))
	for i, score := range p.Scores {
		parts[i] = "null"
		if score != nil {
			parts[i] = string(score.Payload())
		}
	}
	return web.Hash(digest + "|[" + strings.Join(parts, ",") + "]")
}

// Submit keeps an attempt of user's under key, which the game names it by. The scores that came
// with it are saved first and the attempt with their IDs, in one transaction, each score in its
// own source's table: an attempt and its scores are there together or not at all. What the
// attempt earns is recorded in the same transaction, and a failure is this request's failure,
// which the game retries with the same key. The result is trusted as single scores are.
func (s *Service) Submit(ctx context.Context, user, key string, p Played) (Reply, error) {
	songs := p.songs()
	if (p.Scores == nil) == (p.SongsPlayed == nil) || !danID.MatchString(p.CourseID) || p.Verdict < 0 || p.Verdict > 6 || songs < 0 || songs > maxSongs {
		return Reply{}, errAttempt
	}
	c, err := s.one(ctx, s.DB, p.CourseID)
	if err != nil {
		return Reply{}, err
	}
	digest := p.digest()
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return Reply{}, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "dan:"+user+":"+key); err != nil {
		return Reply{}, err
	}
	var a Attempt
	var stored string
	var granted []byte
	err = tx.QueryRow(ctx, `SELECT id,course_id,verdict,songs_played,submitted_at,payload_digest,granted FROM dan_attempts WHERE user_id=$1 AND idempotency_key=$2`, user, key).
		Scan(&a.ID, &a.CourseID, &a.Verdict, &a.ScoreIDs, &a.SubmittedAt, &stored, &granted)
	if err == nil && stored != digest {
		return Reply{}, web.NewProblem(409, "IDEMPOTENCY_CONFLICT", "同一个 Idempotency-Key 对应了不同的成绩")
	}
	fresh := errors.Is(err, pgx.ErrNoRows)
	if fresh {
		ids := make([]*string, songs)
		for i, score := range p.Scores {
			if score == nil {
				continue
			}
			if ids[i], err = score.Save(ctx, tx, user, web.Hash("dan-score:"+key+":"+strconv.Itoa(i))); err != nil {
				return Reply{}, err
			}
		}
		err = tx.QueryRow(ctx, `INSERT INTO dan_attempts(id,course_id,user_id,idempotency_key,payload_digest,verdict,songs_played) VALUES($1,$2,$3,$4,$5,$6,$7)
 RETURNING id,course_id,verdict,songs_played,submitted_at`, web.NewID(), p.CourseID, user, key, digest, p.Verdict, ids).Scan(&a.ID, &a.CourseID, &a.Verdict, &a.ScoreIDs, &a.SubmittedAt)
		if err == nil && p.Scores == nil && songs > 0 {
			err = tx.QueryRow(ctx, `UPDATE dan_attempts a SET songs_played=dan_attempt_scores(a.id) WHERE a.id=$1 RETURNING songs_played`, a.ID).Scan(&a.ScoreIDs)
		}
	}
	if err != nil {
		return Reply{}, err
	}
	if a.ScoreIDs == nil {
		a.ScoreIDs = []*string{}
	}
	a.SongsPlayed = len(a.ScoreIDs)
	reply := Reply{Attempt: a, Scores: []any{}}
	if p.Scores != nil {
		if reply.Scores, err = s.kept(ctx, tx, a.ScoreIDs); err != nil {
			return Reply{}, err
		}
	}
	if granted == nil {
		var refused *awards.Rejection
		answer, err := s.Award(ctx, tx, award(c, a, user))
		if errors.As(err, &refused) {
			reply.ProfileRejected, err = refused.Code, nil
		} else if err == nil {
			granted = answer
			_, err = tx.Exec(ctx, `UPDATE dan_attempts SET granted=$2 WHERE id=$1`, a.ID, granted)
		}
		if err != nil {
			return Reply{}, err
		}
	}
	if granted != nil {
		reply.Profile = json.RawMessage(granted)
	}
	if fresh {
		judge(ctx, tx, user, a)
	}
	return reply, tx.Commit(ctx)
}

// kept is the scores ids name, each as its source gives it to the game.
func (s *Service) kept(ctx context.Context, tx pgx.Tx, ids []*string) ([]any, error) {
	scores := make([]any, len(ids))
	rows, err := tx.Query(ctx, `SELECT id,source FROM scores WHERE id=ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	sources := map[string]string{}
	var id, source string
	if _, err = pgx.ForEachRow(rows, []any{&id, &source}, func() error { sources[id] = source; return nil }); err != nil {
		return nil, err
	}
	for i, id := range ids {
		if id == nil || sources[*id] == "" {
			continue
		}
		if scores[i], err = s.Scores[sources[*id]].DanScore(ctx, tx, *id); err != nil {
			return nil, err
		}
	}
	return scores, nil
}

// award is what the players' part is asked to record for an attempt: the 段位 of a formal
// course. What else passing it gives is given by rule (judge).
func award(c Course, a Attempt, user string) awards.Request {
	request := awards.Request{Key: a.ID, UserID: user, CourseID: c.ID, CourseTitle: c.name(), Official: c.Formal, Verdict: a.Verdict}
	if c.Formal {
		request.Dan = c.dan()
	}
	return request
}

// judge judges, inside the attempt's transaction, the rules of the course a new attempt that
// passed it can have met (package rules). The answer never says what was given: a client learns
// of its rewards as of any others. A failure is only logged and fails nothing: the rules are
// judged again with the player's next attempt.
func judge(ctx context.Context, tx pgx.Tx, user string, a Attempt) {
	if a.Verdict < 1 {
		return
	}
	inner, err := tx.Begin(ctx)
	if err != nil {
		log.Printf("rules after a dan attempt: %v", err)
		return
	}
	defer inner.Rollback(ctx)
	if _, err = rules.DanAttempted(ctx, inner, user, a.CourseID); err == nil {
		err = inner.Commit(ctx)
	}
	if err != nil {
		log.Printf("rules after a dan attempt: %v", err)
	}
}

// AttemptInput is an attempt as the game sends it to the site: each score with its source.
type AttemptInput struct {
	CourseID string            `json:"courseId"`
	Verdict  int               `json:"verdict"`
	Scores   []json.RawMessage `json:"scores"`
}

// played reads the scores of an attempt, each as its source reads its own.
func (s *Service) played(in AttemptInput) (Played, error) {
	p := Played{CourseID: in.CourseID, Verdict: in.Verdict}
	if in.Scores == nil {
		return p, errAttempt
	}
	p.Scores = make([]Score, len(in.Scores))
	for i, raw := range in.Scores {
		if string(raw) == "null" {
			continue
		}
		var fields map[string]json.RawMessage
		var source string
		if json.Unmarshal(raw, &fields) != nil || json.Unmarshal(fields["source"], &source) != nil || s.Scores[source] == nil {
			return p, web.NewProblem(422, "SCORE_INVALID", "段位里的成绩需要注明曲源")
		}
		delete(fields, "source")
		rest, err := json.Marshal(fields)
		if err != nil {
			return p, err
		}
		if p.Scores[i], err = s.Scores[source].ReadDanScore(rest); err != nil {
			return p, err
		}
	}
	return p, nil
}

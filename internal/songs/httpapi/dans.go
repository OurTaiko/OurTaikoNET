package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/dans"
	"ourtaiko.dev/net/internal/netdb"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// The 段位 courses are the site's (package dans). A source keeps the scores that come with an
// attempt (danScores), and answers released games, which ask each source by itself, with the
// courses whose songs are all of it.

// danScores is the source as the keeper of its scores (dans.Scores).
type danScores struct{ s *Server }

// DanScores is the source as package dans has its scores kept.
func (s *Server) DanScores() dans.Scores { return danScores{s} }

// danScore is a song's score sent with its attempt: a score as POST /game/scores takes it, and
// the hashes of the block and the audio it was played on. When either is no longer the chart's
// (its files were replaced since), the score is left out, as the game leaves such a score out
// when it uploads it alone.
type danScore struct {
	scoreSubmission
	ChartHash string `json:"chartHash,omitempty"`
	AudioHash string `json:"audioHash,omitempty"`
}

// keptDanScore is a danScore with the source that keeps it.
type keptDanScore struct {
	danScore
	schema string
}

func (d danScores) ReadDanScore(raw json.RawMessage) (dans.Score, error) {
	score := keptDanScore{schema: d.s.source().schema()}
	read := json.NewDecoder(bytes.NewReader(raw))
	read.DisallowUnknownFields()
	if read.Decode(&score.danScore) != nil {
		return nil, web.NewProblem(http.StatusBadRequest, "REQUEST_INVALID", "请求格式不正确")
	}
	if !score.valid() {
		return nil, web.NewProblem(422, "SCORE_INVALID", "段位里的成绩无效")
	}
	score.ReplayData = normalizeScoreReplay(score.ReplayData)
	score.normalize()
	return &score, nil
}

// inSource runs do with the transaction's search_path the source's, as on its own connections,
// and then the site's again.
func inSource(ctx context.Context, tx pgx.Tx, schema string, do func() error) error {
	set := func(path string) error {
		_, err := tx.Exec(ctx, `SELECT set_config('search_path',$1,true)`, path)
		return err
	}
	if err := set(netdb.SearchPath(schema)); err != nil {
		return err
	}
	if err := do(); err != nil {
		return err
	}
	return set("net")
}

func (d danScores) DanScore(ctx context.Context, tx pgx.Tx, id string) (any, error) {
	var score Score
	err := inSource(ctx, tx, d.s.source().schema(), func() (err error) {
		score, err = readScore(tx.QueryRow(ctx, scoreSelect+` WHERE sc.id=$1`, id))
		return err
	})
	return &score, err
}

// Payload is the score as it digests: the fields and their order do not change (dans.Played).
func (v *keptDanScore) Payload() json.RawMessage {
	payload, _ := json.Marshal(v.danScore)
	return payload
}

// Save saves the score under the key the attempt gives it and returns its ID; nil when the
// block is gone, its chart is not published, the site cannot score it, or the block or the audio
// is not what the game played.
func (v *keptDanScore) Save(ctx context.Context, tx pgx.Tx, user, key string) (*string, error) {
	var saved *string
	return saved, inSource(ctx, tx, v.schema, func() error {
		var published, scorable bool
		var chartHash, audioHash string
		err := tx.QueryRow(ctx, `SELECT `+publishedChart+`,d.good_points IS NOT NULL,COALESCE(d.content_hash,''),COALESCE(af.sha256,'')
	 FROM chart_difficulties d JOIN charts c ON c.id=d.chart_id LEFT JOIN chart_resources af ON af.id=c.audio_file WHERE d.id=$1 FOR SHARE OF c`, v.DifficultyID).
			Scan(&published, &scorable, &chartHash, &audioHash)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if !published || !scorable || (v.ChartHash != "" && v.ChartHash != chartHash) || (v.AudioHash != "" && v.AudioHash != audioHash) {
			return nil
		}
		payload, _ := json.Marshal(v.scoreSubmission)
		// score and score_rank are worked out by the trigger scores_shinuchi.
		return tx.QueryRow(ctx, `INSERT INTO scores(id,user_id,difficulty_id,good,ok,bad,drumroll,max_combo,idempotency_key,payload_digest,replay_data,clear_status,adlib,mines)
	 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) RETURNING id`,
			web.NewID(), user, v.DifficultyID, *v.Good, *v.OK, *v.Bad, *v.Drumroll, *v.MaxCombo, key, web.Hash(string(payload)), v.ReplayData, v.ClearStatus, v.adLibValue(), v.Mines).Scan(&saved)
	})
}

type listSourceDansResponse struct {
	Dans []dans.Course `json:"dans"`
}

type listGameDansResponse struct {
	Dans       []dans.Course `json:"dans"`
	DanVersion int           `json:"danVersion" const:"1"`
}

func (s *Server) listDans(ctx context.Context, _ *struct{}) (*operations.Answer[listSourceDansResponse], error) {
	courses, err := s.Config.Dans.List(ctx, operations.Request(ctx), s.source().schema())
	if err != nil {
		return nil, err
	}
	return operations.With(listSourceDansResponse{courses}), nil
}

func (s *Server) danDetail(ctx context.Context, in *dans.Ref) (*operations.Answer[dans.Course], error) {
	course, err := s.Config.Dans.Get(ctx, operations.Request(ctx), in.ID, s.source().schema())
	if err != nil {
		return nil, err
	}
	return operations.With(course), nil
}

// gameDans is GET /api/game/dans: the formal courses for the list of a game from before the
// packs, which finds the songs in this source's catalog. The others are reached by code.
func (s *Server) gameDans(ctx context.Context, _ *struct{}) (*operations.Answer[listGameDansResponse], error) {
	courses, err := s.Config.Dans.GameList(ctx, s.source().schema())
	if err != nil {
		return nil, err
	}
	return operations.With(listGameDansResponse{courses, 1}), nil
}

// gameDanByCode is GET /api/game/dans/{code}: the course by the code the game's 外伝 entry took.
func (s *Server) gameDanByCode(ctx context.Context, in *dans.CodeRef) (*operations.Answer[dans.Course], error) {
	course, err := s.Config.Dans.ByCode(ctx, in.Code, s.source().schema())
	if err != nil {
		return nil, err
	}
	return operations.With(course), nil
}

type submitGameDanResultInput struct {
	dans.Key
	Body danAttemptBody
}

// danAttemptBody is an attempt as the game sends it to a source: with its scores to
// dan-results, with the number of songs played to dan-attempts.
type danAttemptBody struct {
	CourseID    string            `json:"courseId"`
	Verdict     int               `json:"verdict"`
	SongsPlayed *int              `json:"songsPlayed,omitempty"`
	Scores      []json.RawMessage `json:"scores,omitempty"`
}

// Schema describes the body as dan-results takes it (SubmitGameDanResultRequest).
func (danAttemptBody) Schema(huma.Registry) *huma.Schema {
	return operations.Ref("SubmitGameDanResultRequest")
}

// submitDanResult is POST /api/game/dan-results: an attempt whose scores are all this source's.
func (s *Server) submitDanResult(ctx context.Context, in *submitGameDanResultInput) (*operations.Answer[dans.Reply], error) {
	u, err := s.user(ctx, false)
	if err != nil {
		return nil, err
	}
	// The count of songs is dan-attempts' form: with it, Submit refuses the attempt.
	played := dans.Played{CourseID: in.Body.CourseID, Verdict: in.Body.Verdict, SongsPlayed: in.Body.SongsPlayed}
	if in.Body.Scores != nil {
		played.Scores = make([]dans.Score, len(in.Body.Scores))
	}
	for i, raw := range in.Body.Scores {
		if string(raw) == "null" {
			continue
		}
		if played.Scores[i], err = s.DanScores().ReadDanScore(raw); err != nil {
			return nil, err
		}
	}
	if played.Scores == nil {
		played.SongsPlayed = nil
	}
	reply, err := s.Config.Dans.Submit(ctx, u.User.ID, in.Key.Key, played)
	if err != nil {
		return nil, err
	}
	return operations.With(reply), nil
}

// danAttemptsDeprecated is when POST /game/dan-attempts was deprecated (2026-11-10 UTC), as its
// Deprecation header says.
const danAttemptsDeprecated = "@1794268800"

// Deprecated: submitDanAttempt is POST /api/game/dan-attempts {courseId, verdict,
// songsPlayed}, what games before dan-results send. They upload the songs' scores on their own
// (POST /game/scores), around the attempt (dans.Played.SongsPlayed). Use POST /game/dan-results.
func (s *Server) submitDanAttempt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Deprecation", danAttemptsDeprecated)
	w.Header().Set("Link", `</api/game/dan-results>; rel="successor-version"`)
	u, ok := s.required(w, r, false)
	if !ok {
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if !dans.ValidKey(key) {
		answered(w, dans.ErrKey)
		return
	}
	var body danAttemptBody
	if !decode(w, r, &body) {
		return
	}
	// Scores are dan-results' form: with them, Submit refuses the attempt.
	if body.Scores != nil {
		body.SongsPlayed = nil
	}
	reply, err := s.Config.Dans.Submit(r.Context(), u.User.ID, key, dans.Played{CourseID: body.CourseID, Verdict: body.Verdict, SongsPlayed: body.SongsPlayed})
	if answered(w, err) {
		return
	}
	// The reply of before dan-results: no scores.
	answer := map[string]any{"attempt": reply.Attempt, "profile": reply.Profile}
	if reply.ProfileRejected != "" {
		answer["profileRejected"] = reply.ProfileRejected
	}
	web.Respond(w, 200, answer)
}

// danOperations declares what the source's part of the website still reads of the courses; they
// are changed at the site's own routes.
func (s *Server) danOperations(api huma.API) {
	operations.Register(api, huma.Operation{
		OperationID: "listSourceDans",
		Method:      http.MethodGet,
		Path:        "/dans",
		Tags:        []string{"Dans"},
		Summary:     "List the dan courses of a source",
		Description: "The courses of `GET /dans` whose songs are all of this source.",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "The courses"},
		},
	}, s.listDans)
	operations.Register(api, huma.Operation{
		OperationID: "getSourceDan",
		Method:      http.MethodGet,
		Path:        "/dans/{id}",
		Tags:        []string{"Dans"},
		Summary:     "Get a dan course of a source",
		Description: "The course as `GET /dans/{id}` gives it, when its songs are all of this source.",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "The course"},
			"404": operations.Problem("`DAN_NOT_FOUND`, also for a course with a song of another source"),
		},
	}, s.danDetail)
}

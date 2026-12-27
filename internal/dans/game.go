package dans

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// MaxAttemptBytes is the largest attempt a game sends: three scores, each with a recording (at
// most 8 MiB and what is around it).
const MaxAttemptBytes = 3*(8<<20+8192) + 8192

// Auth says who a game's request is from: a *web.Problem (401) when nobody is signed in.
type Auth func(r *http.Request, write bool) (user string, err error)

// Key is the name a game gives an attempt.
type Key struct {
	Key string `header:"Idempotency-Key" required:"true" minLength:"8" maxLength:"128" pattern:"^[\\x21-\\x7e]{8,128}$" doc:"The game's own name for this attempt, kept per player. 8–128 printable ASCII characters without spaces."`
}

// Resolve refuses a missing or bad key with its own code.
func (in *Key) Resolve(huma.Context) []error {
	if !ValidKey(in.Key) {
		return []error{ErrKey}
	}
	return nil
}

// CodeRef names a course by its code. A code that is not six letters or digits is a course not
// found, not a bad request: the game asks for what a player typed.
type CodeRef struct {
	Code string `path:"code" doc:"Six letters or digits; case does not matter."`
}

// Schema describes the attempt as the document does (SubmitDanResultRequest).
func (AttemptInput) Schema(huma.Registry) *huma.Schema {
	return operations.Ref("SubmitDanResultRequest")
}

// Schema describes the reply as the document does (SubmitGameDanResultResponse).
func (Reply) Schema(huma.Registry) *huma.Schema {
	return operations.Ref("SubmitGameDanResultResponse")
}

type listGameDanPacksResponse struct {
	DanVersion int    `json:"danVersion" const:"2" doc:"Version of the packs' format."`
	Packs      []Pack `json:"packs"`
}

type submitDanResultInput struct {
	Key
	Body AttemptInput
}

// GameRoutes is the game's API at /api/game/dans and /api/game/dan-results, for players auth
// signs in. A page in a browser that got hold of a token sends an Origin, and may not submit.
func (s *Service) GameRoutes(mux *http.ServeMux, auth Auth) {
	inner := http.NewServeMux()
	s.GameOperations(auth)(operations.New(inner, operations.Config{}))
	served := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-ID", web.NewID())
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodPost && r.Header.Get("Origin") != "" {
			web.Problems{}.Problem(w, 403, "ORIGIN_INVALID", "请求来源无效")
			return
		}
		w, finish := web.GzipJSON(w, r)
		defer finish()
		inner.ServeHTTP(w, r)
	})
	mux.Handle("GET /api/game/dans", served)
	mux.Handle("GET /api/game/dans/{code}", served)
	mux.Handle("POST /api/game/dan-results", served)
}

// GameOperations declares the game's routes (GameRoutes).
func (s *Service) GameOperations(auth Auth) func(huma.API) {
	return func(api huma.API) {
		operations.Register(api, huma.Operation{
			OperationID: "listGameDanPacks",
			Method:      http.MethodGet,
			Path:        "/game/dans",
			Tags:        []string{"Game"},
			Summary:     "List the dan packs",
			Description: "Every published pack with its courses, the latest released first (then by ID): the first formal one is what a game shows at the start. Songs are given whole, hidden ones included, since the game plays them; each names its source, whose catalog has the chart. A song whose `available` is false can no longer be challenged. Courses in no pack are reached by their code (`GET /game/dans/{code}`).",
			Security:    operations.Public,
			Responses: map[string]*huma.Response{
				"200": {Description: "The packs."},
			},
		}, func(ctx context.Context, _ *struct{}) (*operations.Answer[listGameDanPacksResponse], error) {
			packs, err := s.PublishedPacks(ctx)
			return answer(listGameDanPacksResponse{2, packs}, err)
		})
		operations.Register(api, huma.Operation{
			OperationID: "getGameDan",
			Method:      http.MethodGet,
			Path:        "/game/dans/{code}",
			Tags:        []string{"Game"},
			Summary:     "Get a dan course by its code",
			Description: "One published course, in a pack or not, by the six-character code a player typed. The code is read without regard to case or surrounding white space. A course with any song that is no longer available is not found: the game only challenges courses it can play whole.",
			Security:    operations.Public,
			Responses: map[string]*huma.Response{
				"200": {Description: "The course."},
				"404": operations.Problem("`DAN_NOT_FOUND` no such code, or the course cannot be played whole"),
			},
		}, func(ctx context.Context, in *CodeRef) (*operations.Answer[Course], error) {
			return answer(s.ByCode(ctx, in.Code, ""))
		})
		operations.Register(api, huma.Operation{
			OperationID:  "submitDanResult",
			Method:       http.MethodPost,
			Path:         "/game/dan-results",
			Tags:         []string{"Game"},
			MaxBodyBytes: MaxAttemptBytes,
			Summary:      "Submit a dan attempt with its scores",
			Description:  "Records one attempt at a 段位 course by the signed-in player, together with the scores of the songs played, each in its own source: the scores and the attempt are kept in one step, all or none. The badge a formal course earns is recorded with it (`profile`); titles and items are given by rule and are told through `X-Pending-Rewards` and `GET /game/rewards`. The result is trusted as single scores are.\n\n**Body.** JSON, at most 3 × (8 MiB + 8192) + 8192 bytes, no unknown fields. `scores` is required (an empty array for an attempt that played nothing) and holds one entry per song played, in the course's song order, at most 3; an entry is `null` for a song without a score.\n\n**Scores.** Each is a score as `POST /sources/{source}/game/scores` takes it, with its `source` and the hashes of the chart block and audio it was played on. A score that is not valid refuses the whole attempt (422 `SCORE_INVALID`). A score whose block is gone, whose chart is not published, that the site cannot score, or whose `chartHash`/`audioHash` is no longer the chart's, is left out: the attempt is kept and that entry of `scores` and `scoreIds` in the answer is `null`. A recording that is not valid is dropped, as for single scores.\n\n**Retries.** `Idempotency-Key` is required. The same request under the same key answers the attempt first kept (200, nothing recorded twice), also when it was first sent to `POST /sources/{source}/game/dan-results`; a different request under a used key is 409 `IDEMPOTENCY_CONFLICT`. A request that failed is sent again with the same key.\n\nMust be sent without an `Origin` header.",
			Security:     operations.GameToken,
			Responses: map[string]*huma.Response{
				"200": {Description: "The attempt as kept, new or from an earlier request with this key."},
				"400": operations.Problem("`IDEMPOTENCY_KEY_INVALID` header missing or not 8–128 printable ASCII characters"),
				"401": {Ref: "#/components/responses/Unauthorized"},
				"404": operations.Problem("`DAN_NOT_FOUND` no published course with this ID"),
				"409": operations.Problem("`IDEMPOTENCY_CONFLICT` the key was used for a different attempt"),
				"422": operations.Problem("`DAN_ATTEMPT_INVALID` scores missing, courseId not an ID, verdict not 0–6 or more than 3 scores; `SCORE_INVALID` one of the scores is not valid or names no source"),
			},
		}, func(ctx context.Context, in *submitDanResultInput) (*operations.Answer[Reply], error) {
			user, err := auth(operations.Request(ctx), true)
			if err != nil {
				return nil, err
			}
			attempt, err := s.played(in.Body)
			if err != nil {
				return nil, err
			}
			return answer(s.Submit(ctx, user, in.Key.Key, attempt))
		})
	}
}

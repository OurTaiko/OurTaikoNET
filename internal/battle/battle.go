// Package battle keeps a player's progress in the game's 演奏バトル (the RPG mode), so that it
// follows them to another device. A series is a campaign of its own, named by the game (Series);
// a player has one progress in each.
//
// The game plays and settles a battle by itself: experience, rewards and what a win opens are
// worked out there. The server is told the result as one document (State) and keeps it
// (net.battle_progress); it checks the document's shape and the range of each value, and
// nothing else. It is not a defence against a game that lies about its own progress.
//
// Two devices may write the same player's progress. Each write names the revision it was made
// from, and the one that comes second is refused with what is kept now, for the game to merge
// and send again. Nor does the package know how a request is signed in: Routes is given that.
package battle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// The ranges of a State's values. How far each goes is the series' (OurTaikoPlay, a
// BattleSeries), and the server knows no series: these only keep out what no series could
// have, and the game holds each value to its series' own range as it reads it.
const (
	MaxStage      = 99
	MaxBond       = 999
	MaxOrbRewards = 9
	// MaxMoves is the most special moves a series has: the skill slots' values after them are
	// the game's own (MaxSkill).
	MaxMoves = 10
	// MaxCount bounds the counts that only grow (experience, stones…): what the game's own
	// 32-bit numbers hold.
	MaxCount = 1<<31 - 1
	// MaxBeaten is every bit of the mask of bosses beaten (bit n is stage n's) that the game's
	// 32-bit number holds.
	MaxBeaten = MaxCount
	// MaxSkill is the last of the values a skill slot may hold, whatever the series: the moves,
	// then the game's "random" and "none". What each means is the game's.
	MaxSkill = 11
	Skills   = 3
	// MaxSeenStories is how many watched stories a State may name.
	MaxSeenStories = 128
	// MaxBody is the largest request the routes read, in bytes.
	MaxBody = 16 << 10
)

var (
	storyID = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)
	// Series is what a series' id may be (net.battle_progress checks it too).
	Series = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)
)

// State is a player's progress as the game saves it. Every field but SeenStories must be sent.
type State struct {
	Stage      *int64 `json:"stage"`
	Bond       *int64 `json:"bond"`
	Exp        *int64 `json:"exp"`
	BestPower  *int64 `json:"bestPower"`
	BossHP     *int64 `json:"bossHp"`
	Stones     *int64 `json:"stones"`
	Moves      *int64 `json:"moves"`
	Orbs       *int64 `json:"orbs"`
	OrbRewards *int64 `json:"orbRewards"`
	// Beaten is a mask of the bosses beaten.
	Beaten *int64 `json:"beaten"`
	// Skills are the three skill slots.
	Skills []*int64 `json:"skills"`
	// SeenStories are the ids of the stories the player has watched. The game ships its
	// stories in itself, and this is the only record of which were watched.
	SeenStories []string `json:"seenStories,omitempty"`
}

// Validate says what is wrong with the state's shape or ranges, or nil.
func (s State) Validate() error {
	for _, f := range []struct {
		name     string
		value    *int64
		min, max int64
	}{
		{"stage", s.Stage, 1, MaxStage},
		{"bond", s.Bond, 1, MaxBond},
		{"exp", s.Exp, 0, MaxCount},
		{"bestPower", s.BestPower, 0, MaxCount},
		{"bossHp", s.BossHP, 0, MaxCount},
		{"stones", s.Stones, 0, MaxCount},
		{"moves", s.Moves, 1, MaxMoves},
		{"orbs", s.Orbs, 0, MaxCount},
		{"orbRewards", s.OrbRewards, 0, MaxOrbRewards},
		{"beaten", s.Beaten, 0, MaxBeaten},
	} {
		if f.value == nil || *f.value < f.min || *f.value > f.max {
			return fmt.Errorf("%s must be an integer from %d to %d", f.name, f.min, f.max)
		}
	}
	if len(s.Skills) != Skills {
		return fmt.Errorf("skills must be %d integers", Skills)
	}
	for _, skill := range s.Skills {
		if skill == nil || *skill < 0 || *skill > MaxSkill {
			return fmt.Errorf("skills must be integers from 0 to %d", MaxSkill)
		}
	}
	if len(s.SeenStories) > MaxSeenStories {
		return fmt.Errorf("seenStories must name at most %d stories", MaxSeenStories)
	}
	for _, id := range s.SeenStories {
		if !storyID.MatchString(id) {
			return errors.New("seenStories must be story ids: 1 to 64 of a-z, 0-9 and _")
		}
	}
	return nil
}

// Saved is a player's progress in a series as it is kept: Revision counts the writes, and is 0,
// with no State, for a player who has none there.
type Saved struct {
	Revision int64  `json:"revision"`
	State    *State `json:"state"`
}

// DB is a pool, a connection or a transaction that reads net.
type DB interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Store reads and writes net.battle_progress.
type Store struct {
	DB DB
	// Saved, when set, is told of each save the PUT route kept, before it answers: what a save
	// can earn (a boss beaten) is judged there, which this package does not know. It fails
	// nothing: what it cannot do it logs itself.
	Saved func(ctx context.Context, user, series string)
}

// Load is the player's progress in series as it is kept.
func (s Store) Load(ctx context.Context, user, series string) (Saved, error) {
	var saved Saved
	var state []byte
	err := s.DB.QueryRow(ctx, `SELECT revision,state FROM net.battle_progress WHERE user_id=$1 AND series=$2`, user, series).
		Scan(&saved.Revision, &state)
	if errors.Is(err, pgx.ErrNoRows) {
		return Saved{}, nil
	}
	if err != nil {
		return Saved{}, err
	}
	return saved, json.Unmarshal(state, &saved.State)
}

// Save keeps state as the player's progress in series if what is kept there is still at revision
// from (0: there is none), and returns the new revision. ok is false when another write came
// first: nothing was kept.
func (s Store) Save(ctx context.Context, user, series string, from int64, state State) (revision int64, ok bool, err error) {
	text, err := json.Marshal(state)
	if err != nil {
		return 0, false, err
	}
	if from == 0 {
		err = s.DB.QueryRow(ctx, `INSERT INTO net.battle_progress(user_id,series,state) VALUES($1,$2,$3)
 ON CONFLICT(user_id,series) DO NOTHING RETURNING revision`, user, series, text).Scan(&revision)
	} else {
		err = s.DB.QueryRow(ctx, `UPDATE net.battle_progress SET state=$4,revision=revision+1,updated_at=now()
 WHERE user_id=$1 AND series=$2 AND revision=$3 RETURNING revision`, user, series, from, text).Scan(&revision)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	return revision, err == nil, err
}

// Auth says who a request is from: a *web.Problem (401) when nobody is signed in.
type Auth func(r *http.Request, write bool) (user string, err error)

// Routes is the progress's API at /api/game/battle/{series}, for players auth signs in; each
// series is kept apart:
//
//	GET  {"revision": n, "state": {…}}; {"revision": 0, "state": null} with none kept
//	PUT  {"revision": n, "state": {…}} → {"revision": n+1}, n being the revision the state was
//	     made from. 409 BATTLE_CONFLICT when what is kept is at another revision, with
//	     "revision" and "state" as GET gives them; 400 BATTLE_INVALID for a state out of shape
//	     or range.
//
// A series whose id is not one (Series) is 404 NOT_FOUND: there is no such save to have. A kept
// save is told to Saved before the answer, which says nothing of what it earned. Every answer
// is the request's own (begin), and a PUT from a browser (one with an Origin) is refused.
func (s Store) Routes(mux *http.ServeMux, auth Auth) {
	inner := http.NewServeMux()
	s.Operations(auth)(operations.New(inner, operations.Config{}))
	mux.Handle("GET "+Path, begin(inner))
	mux.Handle("PUT "+Path, begin(inner))
}

// Path is where the routes are.
const Path = "/api/game/battle/{series}"

// begin marks an answer as this request's own: a save is never served from a cache. The game
// sends no Origin; a page in a browser that got hold of a token does, and may not save.
func begin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-ID", web.NewID())
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet && r.Header.Get("Origin") != "" {
			web.Problems{}.Problem(w, 403, "ORIGIN_INVALID", "请求来源无效")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// SeriesRef names a series.
type SeriesRef struct {
	Series string `path:"series" pattern:"^[a-z0-9_]{1,32}$" doc:"The series' ID, as the game names it. Each series is a save of its own."`
}

// Resolve answers a series that is not one 404: there is no such save to have.
func (in *SeriesRef) Resolve(huma.Context) []error {
	if !Series.MatchString(in.Series) {
		return []error{web.NewProblem(404, "NOT_FOUND", "Not found")}
	}
	return nil
}

type putBattleInput struct {
	SeriesRef
	Body struct {
		Revision *int64 `json:"revision" minimum:"0" nullable:"false" doc:"The revision the state was made from; 0 when the player had none."`
		State    *State `json:"state"`
	}
}

type putBattleResponse struct {
	Revision int64 `json:"revision" doc:"The revision of what is now kept; send it with the next save."`
}

// Schema describes a state as the document does (BattleState).
func (State) Schema(huma.Registry) *huma.Schema { return operations.Ref("BattleState") }

// Schema describes a save as the document does (BattleSaved).
func (Saved) Schema(huma.Registry) *huma.Schema { return operations.Ref("BattleSaved") }

// Operations declares the routes (Routes).
func (s Store) Operations(auth Auth) func(huma.API) {
	get := func(ctx context.Context, in *SeriesRef) (*operations.Answer[Saved], error) {
		user, err := auth(operations.Request(ctx), false)
		if err != nil {
			return nil, err
		}
		saved, err := s.Load(ctx, user, in.Series)
		if err != nil {
			return nil, err
		}
		return operations.With(saved), nil
	}
	put := func(ctx context.Context, in *putBattleInput) (*operations.Answer[putBattleResponse], error) {
		user, err := auth(operations.Request(ctx), true)
		if err != nil {
			return nil, err
		}
		body := in.Body
		if body.Revision == nil || *body.Revision < 0 {
			return nil, web.NewProblem(400, "BATTLE_INVALID", "revision must be the revision the state was made from, 0 for none")
		}
		if body.State == nil {
			return nil, web.NewProblem(400, "BATTLE_INVALID", "state is missing")
		}
		if err := body.State.Validate(); err != nil {
			return nil, web.NewProblem(400, "BATTLE_INVALID", err.Error())
		}
		revision, ok, err := s.Save(ctx, user, in.Series, *body.Revision, *body.State)
		if err == nil && !ok {
			var saved Saved
			if saved, err = s.Load(ctx, user, in.Series); err == nil {
				conflict := web.NewProblem(409, "BATTLE_CONFLICT", "进度已在别处更新，请合并后重试")
				conflict.Extra = map[string]any{"revision": saved.Revision, "state": saved.State}
				return nil, conflict
			}
		}
		if err != nil {
			return nil, err
		}
		if s.Saved != nil {
			s.Saved(ctx, user, in.Series)
		}
		return operations.With(putBattleResponse{revision}), nil
	}
	notFound := operations.Problem("`NOT_FOUND` series is not a series ID")
	return func(api huma.API) {
		operations.Register(api, huma.Operation{
			OperationID: "getGameBattleSave",
			Method:      http.MethodGet,
			Path:        "/game/battle/{series}",
			Tags:        []string{"Game"},
			Summary:     "Get the player's battle save",
			Description: "The signed-in player's progress in one series of 演奏バトル (the game's RPG mode), so that it follows them to another device. A player with nothing kept in the series gets `{\"revision\": 0, \"state\": null}`. The answer is `Cache-Control: no-store`.",
			Security:    operations.GameToken,
			Responses: map[string]*huma.Response{
				"200": {Description: "The save as kept."},
				"401": operations.Unauthorized,
				"404": notFound,
			},
		}, get)
		operations.Register(api, huma.Operation{
			OperationID:  "putGameBattleSave",
			Method:       http.MethodPut,
			Path:         "/game/battle/{series}",
			Tags:         []string{"Game"},
			MaxBodyBytes: MaxBody,
			Summary:      "Save the player's battle progress",
			Description:  "Keeps `state` as the signed-in player's progress in the series, if what is kept is still at `revision`, the revision the state was made from (0: from nothing). The answer is the new revision. When another device wrote first nothing is kept: 409 `BATTLE_CONFLICT` carries the kept `revision` and `state`, for the game to merge and send again.\n\nThe game settles battles by itself; the server checks only the shape of the state and the range of each value. A kept save may earn rewards (a boss beaten): the answer's `X-Pending-Rewards` header already counts them. The body is at most 16 KiB. Must be sent without an `Origin` header.",
			Security:     operations.GameToken,
			Responses: map[string]*huma.Response{
				"200": {Description: "The save was kept."},
				"400": operations.Problem("`BATTLE_INVALID` revision missing or negative, state missing, or a value out of shape or range (the message names the field)"),
				"401": operations.Unauthorized,
				"404": notFound,
				"409": {Description: "`BATTLE_CONFLICT` what is kept is at another revision; the body also carries it",
					Content: map[string]*huma.MediaType{"application/json": {Schema: &huma.Schema{AllOf: []*huma.Schema{operations.Ref("Problem"), operations.Ref("BattleSaved")}}}}},
			},
		}, put)
	}
}

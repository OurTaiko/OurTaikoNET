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

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"ourtaiko.dev/net/internal/web"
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
	// SeenStories are the ids of the stories watched from the game's own files. The stories
	// the server hands out are recorded apart (package story, net.story_seen).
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

// Auth says who a request is from, answering it itself when nobody is.
type Auth func(w http.ResponseWriter, r *http.Request, write bool) (user string, ok bool)

var answers = web.Problems{}

// Routes is the progress's API at path/{series}, for players auth signs in; each series is
// kept apart:
//
//	GET <path>/{series}  → {"revision": n, "state": {…}}; {"revision": 0, "state": null} with
//	                     none kept
//	PUT <path>/{series}  {"revision": n, "state": {…}} → {"revision": n+1}, n being the revision
//	                     the state was made from. 409 BATTLE_CONFLICT when what is kept is at
//	                     another revision, with "revision" and "state" as GET gives them; 400
//	                     BATTLE_INVALID for a state out of shape or range.
//
// A series whose id is not one (Series) is 404 NOT_FOUND: there is no such save to have. A kept
// save is told to Saved before the answer, which says nothing of what it earned.
func (s Store) Routes(mux *http.ServeMux, path string, auth Auth) {
	path += "/{series}"
	mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		begin(w)
		series, ok := seriesOf(w, r)
		if !ok {
			return
		}
		user, ok := auth(w, r, false)
		if !ok {
			return
		}
		saved, err := s.Load(r.Context(), user, series)
		if err != nil {
			answers.Internal(w, err)
			return
		}
		web.Respond(w, 200, saved)
	})
	mux.HandleFunc("PUT "+path, func(w http.ResponseWriter, r *http.Request) {
		begin(w)
		// The game sends no Origin; a page in a browser that got hold of a token does.
		if r.Header.Get("Origin") != "" {
			answers.Problem(w, 403, "ORIGIN_INVALID", "请求来源无效")
			return
		}
		series, ok := seriesOf(w, r)
		if !ok {
			return
		}
		user, ok := auth(w, r, true)
		if !ok {
			return
		}
		var body struct {
			Revision *int64 `json:"revision"`
			State    *State `json:"state"`
		}
		if !answers.DecodeLimit(w, r, &body, MaxBody) {
			return
		}
		if body.Revision == nil || *body.Revision < 0 {
			answers.Problem(w, 400, "BATTLE_INVALID", "revision must be the revision the state was made from, 0 for none")
			return
		}
		if body.State == nil {
			answers.Problem(w, 400, "BATTLE_INVALID", "state is missing")
			return
		}
		if err := body.State.Validate(); err != nil {
			answers.Problem(w, 400, "BATTLE_INVALID", err.Error())
			return
		}
		revision, ok, err := s.Save(r.Context(), user, series, *body.Revision, *body.State)
		if err == nil && !ok {
			var saved Saved
			if saved, err = s.Load(r.Context(), user, series); err == nil {
				web.Problems{Extra: map[string]any{"revision": saved.Revision, "state": saved.State}}.
					Problem(w, 409, "BATTLE_CONFLICT", "进度已在别处更新，请合并后重试")
				return
			}
		}
		if err != nil {
			answers.Internal(w, err)
			return
		}
		if s.Saved != nil {
			s.Saved(r.Context(), user, series)
		}
		web.Respond(w, 200, map[string]int64{"revision": revision})
	})
}

// seriesOf is the request's series, answering the request itself when its id is not one.
func seriesOf(w http.ResponseWriter, r *http.Request) (string, bool) {
	series := r.PathValue("series")
	if !Series.MatchString(series) {
		answers.Problem(w, 404, "NOT_FOUND", "Not found")
		return "", false
	}
	return series, true
}

// begin marks an answer as this request's own: a save is never served from a cache.
func begin(w http.ResponseWriter) {
	w.Header().Set("X-Request-ID", web.NewID())
	w.Header().Set("Cache-Control", "no-store")
}

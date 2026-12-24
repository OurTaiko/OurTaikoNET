package site

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// World is where the game finds world mode (internal/world), a gRPC service of its own as remote
// two-player play is: the answer of GET /api/game/world. A server that does not run it answers
// 404 WORLD_UNAVAILABLE.
type World struct {
	URL         string       `json:"url" doc:"The address to dial for the gRPC service (https: TLS, http: clear text)."`
	Protocol    int          `json:"protocol" doc:"The oldest version of the protocol a game may speak."`
	MaxProtocol int          `json:"maxProtocol" doc:"The newest version of the protocol the server speaks."`
	Lobbies     []WorldLobby `json:"lobbies" doc:"The halls, the one a game enters unless told otherwise first. Empty while the service has not said yet, which does not mean that it cannot be entered."`
	// AtSite is as Duo's.
	AtSite bool `json:"-"`
	// Halls is what the service says of its halls now; it does not fail and does not take long
	// (package worldadmin).
	Halls func(ctx context.Context) []WorldLobby `json:"-"`
}

// WorldLobby is one hall and how full it is.
type WorldLobby struct {
	ID       string "json:\"id\" doc:\"What `Enter.lobby_id` names it by.\""
	Name     string `json:"name"`
	Capacity int    `json:"capacity" doc:"How many players it holds."`
	Online   int    `json:"online" doc:"How many are in it, a few seconds ago at most; while the service is being replaced, how many were."`
}

// WithWorld says the server runs world mode, and where.
func WithWorld(w World) Option {
	return func(o *options) { o.world = &w }
}

// worldOperations declares where world mode is; world is nil where it is off.
func worldOperations(api huma.API, world *World) {
	operations.Register(api, huma.Operation{
		OperationID: "getGameWorld",
		Method:      http.MethodGet,
		Path:        "/game/world",
		Tags:        []string{"Game"},
		Summary:     "Find world mode",
		Description: "Where the game finds world mode (ワールド), a hall players walk about in and play drum cabinets at: a\ngRPC service of its own (`ourtaiko.world.v1.World`), not part of this API. The game asks before it\nconnects, and sends its game token there as `authorization: Bearer <token>` metadata. `protocol` and\n`maxProtocol` are read as those of `GET /game/duo`. The answer is `Cache-Control: no-store`.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "Where and how to connect, and the halls there are."},
			"404": operations.Problem("`WORLD_UNAVAILABLE` this server does not run the service"),
		},
	}, func(ctx context.Context, _ *struct{}) (*operations.Answer[World], error) {
		// Switching the service on or off is seen at once.
		operations.Header(ctx).Set("Cache-Control", "no-store")
		if world == nil {
			return nil, web.NewProblem(404, "WORLD_UNAVAILABLE", "World mode is not available on this server")
		}
		answer := *world
		if answer.AtSite {
			answer.URL = web.Origin(ctx, answer.URL)
		}
		answer.Lobbies = answer.Halls(ctx)
		return operations.With(answer), nil
	})
}

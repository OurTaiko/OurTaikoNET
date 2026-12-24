package site

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// Duo is where the game finds remote two-player play (internal/duo), a gRPC service of its own
// beside Multi-Enso: the answer of GET /api/game/duo. A server that does not run it answers
// 404 DUO_UNAVAILABLE.
type Duo struct {
	URL         string `json:"url" doc:"The address to dial for the gRPC service (https: TLS, http: clear text)."`
	Protocol    int    `json:"protocol" doc:"The oldest version of the protocol a game may speak."`
	MaxProtocol int    `json:"maxProtocol" doc:"The newest version of the protocol the server speaks."`
	// AtSite is set when URL is the site's own origin: a request that came to another of the
	// site's addresses (web.Origins) is told to dial that one, whose proxy passes the service on.
	AtSite bool `json:"-"`
}

// WithDuo says the server runs remote two-player play, and where.
func WithDuo(d Duo) Option {
	return func(o *options) { o.duo = &d }
}

// Operations declares the site's own typed routes; duo is nil where remote two-player play is
// off, world where world mode is.
func Operations(duo *Duo, world *World) func(huma.API) {
	return func(api huma.API) {
		worldOperations(api, world)
		operations.Register(api, huma.Operation{
			OperationID: "getGameDuo",
			Method:      http.MethodGet,
			Path:        "/game/duo",
			Tags:        []string{"Game"},
			Summary:     "Find remote two-player play",
			Description: "Where the game finds remote two-player play (遠隔ふたり): a gRPC service of its own\n(`ourtaiko.duo.v1.Duo`), not part of this API. The game asks before it connects, and sends its\ngame token there as `authorization: Bearer <token>` metadata. A game that speaks only protocol\nversions older than `protocol` asks its player to update; one that knows versions newer than\n`maxProtocol` joins with `maxProtocol`. The answer is `Cache-Control: no-store`.",
			Security:    operations.Public,
			Responses: map[string]*huma.Response{
				"200": {Description: "Where and how to connect."},
				"404": operations.Problem("`DUO_UNAVAILABLE` this server does not run the service"),
			},
		}, func(ctx context.Context, _ *struct{}) (*operations.Answer[Duo], error) {
			// Switching the service on or off is seen at once.
			operations.Header(ctx).Set("Cache-Control", "no-store")
			if duo == nil {
				return nil, web.NewProblem(404, "DUO_UNAVAILABLE", "Remote two-player play is not available on this server")
			}
			answer := *duo
			if answer.AtSite {
				answer.URL = web.Origin(ctx, answer.URL)
			}
			return operations.With(answer), nil
		})
	}
}

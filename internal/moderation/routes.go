package moderation

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// The routes' paths.
const (
	GameBlocksPath  = "/api/game/blocks"
	SiteBlocksPath  = "/api/me/blocks"
	GameReportsPath = "/api/game/player-reports"
	ReportsPath     = "/api/admin/player-reports"
	RemovalPath     = "/api/admin/players/{user}/world-removal"
)

// Routes serves the package on mux: game knows a player by the game's token, site by the
// website's session, and admin the site's administrator by theirs.
//
//	GET    /api/game/blocks, /api/me/blocks                whom the caller has blocked
//	PUT    /api/game/blocks/{user}, /api/me/blocks/{user}  block a player; DELETE lifts it
//	POST   /api/game/player-reports {"userId","reason","detail"?,"context"}
//	GET    /api/admin/player-reports?status=pending|resolved&page=n
//	POST   /api/admin/player-reports/{id}/resolve
//	POST   /api/admin/players/{user}/world-removal {"minutes"}
func (s *Service) Routes(mux *http.ServeMux, game, site, admin Auth) {
	inner := http.NewServeMux()
	s.Operations(game, site, admin)(operations.New(inner, operations.Config{}))
	for _, pattern := range []string{
		"GET " + GameBlocksPath, "PUT " + GameBlocksPath + "/{user}", "DELETE " + GameBlocksPath + "/{user}",
		"GET " + SiteBlocksPath, "PUT " + SiteBlocksPath + "/{user}", "DELETE " + SiteBlocksPath + "/{user}",
		"POST " + GameReportsPath, "GET " + ReportsPath, "POST " + ReportsPath + "/{id}/resolve", "POST " + RemovalPath,
	} {
		mux.Handle(pattern, begin(inner))
	}
}

// begin marks an answer as this request's own, never served from a cache.
func begin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-ID", web.NewID())
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// Operations declares the package's routes (Routes).
func (s *Service) Operations(game, site, admin Auth) func(huma.API) {
	const (
		what     = "A block holds everywhere on the site and in the game: neither of the two can write to the other (`CHAT_BLOCKED`), the blocked player does not see the blocker's presence, and in world mode's halls the two are never put at one cabinet. The game does not show its player whom they have blocked there. The blocked player is not told."
		inGame   = " A game that is in a hall then sends `blocks_changed` there, so that it holds at once."
		noPlayer = "`USER_NOT_FOUND` the player has never been here"
	)
	return func(api huma.API) {
		for _, from := range []struct {
			auth                  Auth
			path, list, set, lift string
			tag, note             string
			op                    func(op huma.Operation, write bool) huma.Operation
		}{
			{game, "/game/blocks", "listGameBlocks", "blockGamePlayer", "unblockGamePlayer", "Game", inGame, func(op huma.Operation, _ bool) huma.Operation {
				op.Security, op.Responses["401"] = operations.GameToken, operations.Unauthorized
				return op
			}},
			{site, "/me/blocks", "listMyBlocks", "blockPlayer", "unblockPlayer", "Players", "", func(op huma.Operation, write bool) huma.Operation {
				op.Description = "Requires sign-in. " + op.Description
				return operations.WithSession(op, write)
			}},
		} {
			operations.Register(api, from.op(huma.Operation{
				OperationID: from.list,
				Method:      http.MethodGet,
				Path:        from.path,
				Tags:        []string{from.tag},
				Summary:     "List the players you have blocked",
				Description: "The players the caller has blocked. " + what,
				Responses:   map[string]*huma.Response{"200": {Description: "The blocked players."}},
			}, false), s.blocks(from.auth))
			operations.Register(api, from.op(huma.Operation{
				OperationID: from.set,
				Method:      http.MethodPut,
				Path:        from.path + "/{user}",
				Tags:        []string{from.tag},
				Summary:     "Block a player",
				Description: "Blocks a player; one already blocked stays so. " + what + from.note,
				Responses: map[string]*huma.Response{
					"200": {Description: "The player is blocked."},
					"400": operations.Problem("`BLOCK_SELF` the player is the caller"),
					"404": operations.Problem(noPlayer),
				},
			}, true), s.block(from.auth, true))
			operations.Register(api, from.op(huma.Operation{
				OperationID: from.lift,
				Method:      http.MethodDelete,
				Path:        from.path + "/{user}",
				Tags:        []string{from.tag},
				Summary:     "Unblock a player",
				Description: "Lifts the caller's block of a player; one who is not blocked is no error. A block the other player has set stays." + from.note,
				Responses: map[string]*huma.Response{
					"200": {Description: "The caller does not block the player."},
					"400": operations.Problem("`BLOCK_SELF` the player is the caller"),
				},
			}, true), s.block(from.auth, false))
		}
		operations.Register(api, huma.Operation{
			OperationID:  "reportPlayer",
			Method:       http.MethodPost,
			Path:         "/game/player-reports",
			Tags:         []string{"Game"},
			MaxBodyBytes: MaxBody,
			Summary:      "Report a player",
			Description:  "Tells the site's administrator of a player who bothers others. The report is kept for them to read; nothing else happens by itself, and the player reported is not told. Reporting a player again while the first report waits replaces what it says.",
			Security:     operations.GameToken,
			Responses: map[string]*huma.Response{
				"200": {Description: "The report is kept."},
				"400": operations.Problem("`REPORT_INVALID` a value is not one its field takes (the message names it), or the player is the caller; `REQUEST_INVALID` the body is not a JSON object or has a field there is none of"),
				"401": operations.Unauthorized,
				"404": operations.Problem(noPlayer),
				"429": operations.Problem("`RATE_LIMITED` the caller has reported 20 other players within a day"),
			},
		}, s.report(game))

		const only = "Only the site's administrator may call it. "
		forbidden := operations.Problem("`FORBIDDEN` the caller is not the site's administrator")
		forbiddenWrite := operations.Problem("`FORBIDDEN` the caller is not the site's administrator, `CSRF_INVALID` the `X-CSRF-Token` header is missing or stale")
		operations.Register(api, operations.WithSession(huma.Operation{
			OperationID: "listPlayerReports",
			Method:      http.MethodGet,
			Path:        "/admin/player-reports",
			Tags:        []string{"Players"},
			Summary:     "List the reports of players",
			Description: only + "The reports players made of one another in the game: the ones that wait, oldest first, or the ones dealt with, the latest first. 20 a page.",
			Responses:   map[string]*huma.Response{"200": {Description: "A page of reports."}, "403": forbidden},
		}, false), s.reports(admin))
		operations.Register(api, operations.WithSession(huma.Operation{
			OperationID: "resolvePlayerReport",
			Method:      http.MethodPost,
			Path:        "/admin/player-reports/{id}/resolve",
			Tags:        []string{"Players"},
			Summary:     "Mark a report of a player dealt with",
			Description: only + "Nobody is told. One already dealt with stays as it was.",
			Responses: map[string]*huma.Response{
				"200": {Description: "The report is dealt with."},
				"403": forbiddenWrite,
				"404": operations.Problem("`REPORT_NOT_FOUND`"),
			},
		}, true), s.resolve(admin))
		operations.Register(api, operations.WithSession(huma.Operation{
			OperationID: "removeFromWorld",
			Method:      http.MethodPost,
			Path:        "/admin/players/{user}/world-removal",
			Tags:        []string{"Players"},
			Summary:     "Take a player out of world mode",
			Description: only + "The player leaves world mode's hall at once, if they are in one, and cannot enter one again for the minutes given. Doing it again counts from then. World mode's program keeps it in memory: a release that replaces the program ends it.",
			Responses: map[string]*huma.Response{
				"200": {Description: "The player is out."},
				"400": operations.Problem("`MINUTES_INVALID` not from 1 to 10080"),
				"403": forbiddenWrite,
				"404": operations.Problem("`WORLD_UNAVAILABLE` this server does not run world mode"),
				"502": operations.Problem("`WORLD_UNREACHABLE` world mode's program does not answer; nothing was done"),
			},
		}, true), s.remove(admin))
	}
}

func init() {
	operations.Named(Person{}, "ModerationPerson")
	// PlayerReport is the document's name for a player's plays of a period.
	operations.Named(Context{}, "PlayerComplaintContext")
	operations.Named(Report{}, "PlayerComplaint")
	operations.Describe(Person{}, "A player as the lists of blocks and reports name them.")
	operations.Describe(Context{}, "Where what a report is of happened, as the game tells it; the server does not check that the hall, the cabinet or the play exists.")
	operations.Describe(Report{}, "A player's report of another.")
}

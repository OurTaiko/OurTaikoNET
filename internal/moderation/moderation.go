// Package moderation is what players and the site's administrator can do about a player who
// bothers others: block them, report them, and take them out of world mode's halls.
//
// A block is the one of the chats (net.chat_blocks, package chat), set here without a chat: while
// it stands neither writes to the other, the blocked one does not see the blocker's presence
// (package presence), and in the halls the two are never put at one cabinet, while the
// game hides whom its player has blocked. The halls' program asks for the
// blocks of a player (package roomsapi) when they enter and when their game says they changed.
//
// A report (net.player_reports, migration 0059) is made in the game and only kept: the
// administrator reads it and marks it dealt with. Taking a player out of the halls is a step of
// its own, which cmd/world does and remembers (package worldadmin).
package moderation

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/chat"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

const (
	// MaxBody is the largest report the routes read, in bytes.
	MaxBody = 4 << 10
	// MaxDetail is a report's own words in characters; the table checks the same.
	MaxDetail = 500
	// MaxReports is how many players one player may report within ReportsWindow.
	MaxReports    = 20
	ReportsWindow = 24 * time.Hour
	// MaxRemoval is the longest a player is kept out of the halls at once, in minutes: a week.
	MaxRemoval = 7 * 24 * 60
	// PageSize is how many reports a page of the administrator's list holds.
	PageSize = 20
)

// Reasons are what a report may be of; the table checks the same.
var Reasons = []string{"behavior", "name", "appearance", "cheating", "other"}

// Person is a player as an answer names them.
type Person struct {
	ID         string `json:"id"`
	Nickname   string `json:"nickname" doc:"Empty while the account center does not answer."`
	AvatarPath string `json:"avatarPath" doc:"The avatar's path under the distribution root (see GET /distribution/source); may be empty."`
}

// Remover takes a player out of the halls and keeps them out for minutes.
type Remover interface {
	Remove(ctx context.Context, user string, minutes int) error
}

// Auth says who a request is from: a *web.Problem (401, or 403) when they may not ask. write is
// set for a request that changes something.
type Auth func(r *http.Request, write bool) (user string, err error)

// Service is the routes and what they need.
type Service struct {
	DB *pgxpool.Pool
	// People names players; one it does not name is shown without a name. Nil: nobody is named.
	People func(ctx context.Context, ids []string) map[string]Person
	// Blocked is called after a block was set or lifted, with the two players: their open chats
	// show it. Nil: nobody waits for it.
	Blocked func(users ...string)
	// World takes players out of the halls; nil where world mode is off.
	World Remover
}

func (s *Service) people(ctx context.Context, ids []string) func(id string) Person {
	var named map[string]Person
	if s.People != nil && len(ids) > 0 {
		named = s.People(ctx, ids)
	}
	return func(id string) Person {
		p := named[id]
		p.ID = id
		return p
	}
}

/* ---------- blocks ---------- */

// PlayerRef is a route's player: path parameter user.
type PlayerRef struct {
	User string `path:"user" pattern:"^[0-9a-f]{32}$" doc:"The player's account ID."`
}

type listBlocksResponse struct {
	Players []Person `json:"players" doc:"The players the caller has blocked, the latest first."`
}

func (s *Service) blocks(auth Auth) func(context.Context, *struct{}) (*operations.Answer[listBlocksResponse], error) {
	return func(ctx context.Context, _ *struct{}) (*operations.Answer[listBlocksResponse], error) {
		user, err := auth(operations.Request(ctx), false)
		if err != nil {
			return nil, err
		}
		blocked, _, err := chat.Store{DB: s.DB}.Blocks(ctx, user)
		if err != nil {
			return nil, err
		}
		person, players := s.people(ctx, blocked), make([]Person, 0, len(blocked))
		for _, id := range blocked {
			players = append(players, person(id))
		}
		return operations.With(listBlocksResponse{players}), nil
	}
}

func (s *Service) block(auth Auth, block bool) func(context.Context, *PlayerRef) (*operations.Answer[operations.OK], error) {
	return func(ctx context.Context, in *PlayerRef) (*operations.Answer[operations.OK], error) {
		user, err := auth(operations.Request(ctx), true)
		if err != nil {
			return nil, err
		}
		switch err = (chat.Store{DB: s.DB}).SetBlocked(ctx, user, in.User, block); {
		case errors.Is(err, chat.ErrSelf):
			return nil, web.NewProblem(400, "BLOCK_SELF", "不能屏蔽自己")
		case errors.Is(err, chat.ErrNoPlayer):
			return nil, errNoPlayer
		case err != nil:
			return nil, err
		}
		if s.Blocked != nil {
			s.Blocked(user, in.User)
		}
		return operations.Done()
	}
}

/* ---------- reports ---------- */

var (
	errNoPlayer = web.NewProblem(404, "USER_NOT_FOUND", "玩家不存在")
	hexID       = regexp.MustCompile(`^[0-9a-f]{32}$`)
	lobbyID     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

// Context is where what a report is of happened, as the game tells it.
type Context struct {
	Place     string `json:"place" enum:"world" doc:"Where in the game: world mode's halls."`
	LobbyID   string `json:"lobbyId,omitempty" pattern:"^[A-Za-z0-9_-]{1,64}$" doc:"The hall."`
	CabinetID int    `json:"cabinetId,omitempty" minimum:"0" maximum:"1000" doc:"The cabinet the player was at, if any."`
	MatchID   string `json:"matchId,omitempty" pattern:"^[0-9a-f]{32}$" doc:"The play under way there, if any."`
}

type reportPlayerInput struct {
	Body struct {
		UserID  string  `json:"userId" pattern:"^[0-9a-f]{32}$" doc:"The player reported."`
		Reason  string  `json:"reason" enum:"behavior,name,appearance,cheating,other" doc:"What the report is of: how they behave, their nickname or title, their player model or avatar, cheating, or something else."`
		Detail  string  `json:"detail,omitempty" maxLength:"500" doc:"The reporter's own words; optional, trimmed, at most 500 characters."`
		Context Context `json:"context"`
	}
}

func (s *Service) report(auth Auth) func(context.Context, *reportPlayerInput) (*operations.Answer[operations.OK], error) {
	return func(ctx context.Context, in *reportPlayerInput) (*operations.Answer[operations.OK], error) {
		reporter, err := auth(operations.Request(ctx), true)
		if err != nil {
			return nil, err
		}
		body := in.Body
		detail, at := strings.TrimSpace(body.Detail), body.Context
		bad := func(message string) (*operations.Answer[operations.OK], error) {
			return nil, web.NewProblem(400, "REPORT_INVALID", message)
		}
		switch {
		case !hexID.MatchString(body.UserID):
			return bad("userId must be a player's account ID")
		case body.UserID == reporter:
			return bad("a player cannot report themselves")
		case !slices.Contains(Reasons, body.Reason):
			return bad("reason must be " + strings.Join(Reasons, ", "))
		case !utf8.ValidString(detail) || strings.ContainsRune(detail, 0) || utf8.RuneCountInString(detail) > MaxDetail:
			return bad("detail must be at most 500 characters")
		case at.Place != "world":
			return bad("context.place must be world")
		case at.LobbyID != "" && !lobbyID.MatchString(at.LobbyID):
			return bad("context.lobbyId must be a hall's ID")
		case at.CabinetID < 0 || at.CabinetID > 1000:
			return bad("context.cabinetId must be from 0 to 1000")
		case at.MatchID != "" && !hexID.MatchString(at.MatchID):
			return bad("context.matchId must be a match's ID")
		}
		var known bool
		var made int
		if err = s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM net.users WHERE id=$1),
 (SELECT count(*) FROM net.player_reports WHERE reporter_id=$2 AND user_id<>$1 AND created_at>$3)`,
			body.UserID, reporter, time.Now().Add(-ReportsWindow)).Scan(&known, &made); err != nil {
			return nil, err
		}
		if !known || body.UserID == account.SystemUserID {
			return nil, errNoPlayer
		}
		if made >= MaxReports {
			return nil, web.NewProblem(429, "RATE_LIMITED", "举报过于频繁，请稍后再试")
		}
		where, err := json.Marshal(at)
		if err != nil {
			return nil, err
		}
		if _, err = s.DB.Exec(ctx, `INSERT INTO net.player_reports (id,user_id,reporter_id,reason,detail,context) VALUES ($1,$2,$3,$4,$5,$6::jsonb)
 ON CONFLICT (reporter_id,user_id) WHERE resolved_at IS NULL
 DO UPDATE SET reason=EXCLUDED.reason, detail=EXCLUDED.detail, context=EXCLUDED.context, created_at=now()`,
			web.NewID(), body.UserID, reporter, body.Reason, detail, string(where)); err != nil {
			return nil, err
		}
		return operations.Done()
	}
}

// Report is one report as the administrator reads it.
type Report struct {
	ID         string     `json:"id"`
	Player     Person     `json:"player" doc:"The player reported."`
	Reporter   Person     `json:"reporter"`
	Reason     string     `json:"reason" enum:"behavior,name,appearance,cheating,other"`
	Detail     string     `json:"detail" doc:"The reporter's own words; may be empty."`
	Context    Context    `json:"context" doc:"Where it happened."`
	CreatedAt  time.Time  `json:"createdAt" doc:"When it was made, or last made again while it waited."`
	ResolvedAt *time.Time `json:"resolvedAt" doc:"When it was marked dealt with; null while it waits."`
	ResolvedBy *Person    `json:"resolvedBy" null:"true" doc:"Who marked it dealt with; null while it waits."`
}

type listReportsInput struct {
	operations.Page
	Status string `query:"status" enum:"pending,resolved" default:"pending"`
}

type listReportsResponse struct {
	Items     []Report `json:"items"`
	Total     int      `json:"total"`
	Page      int      `json:"page"`
	PageSize  int      `json:"pageSize"`
	CanRemove bool     "json:\"canRemove\" doc:\"Whether this server runs world mode, so that `POST /admin/players/{user}/world-removal` can take a player out of its halls.\""
}

func (s *Service) reports(auth Auth) func(context.Context, *listReportsInput) (*operations.Answer[listReportsResponse], error) {
	return func(ctx context.Context, in *listReportsInput) (*operations.Answer[listReportsResponse], error) {
		if _, err := auth(operations.Request(ctx), false); err != nil {
			return nil, err
		}
		where, order := `resolved_at IS NULL`, `created_at,id`
		if in.Status == "resolved" {
			where, order = `resolved_at IS NOT NULL`, `resolved_at DESC,id`
		}
		answer := listReportsResponse{Items: []Report{}, Page: in.Page.Page, PageSize: PageSize, CanRemove: s.World != nil}
		if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM net.player_reports WHERE `+where).Scan(&answer.Total); err != nil {
			return nil, err
		}
		rows, err := s.DB.Query(ctx, `SELECT id,user_id,reporter_id,reason,detail,context,created_at,resolved_at,resolved_by
 FROM net.player_reports WHERE `+where+` ORDER BY `+order+` LIMIT $1 OFFSET $2`, PageSize, (in.Page.Page-1)*PageSize)
		if err != nil {
			return nil, err
		}
		var ids []string
		answer.Items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Report, error) {
			var r Report
			var by *string
			err := row.Scan(&r.ID, &r.Player.ID, &r.Reporter.ID, &r.Reason, &r.Detail, &r.Context, &r.CreatedAt, &r.ResolvedAt, &by)
			ids = append(ids, r.Player.ID, r.Reporter.ID)
			if by != nil {
				r.ResolvedBy = &Person{ID: *by}
				ids = append(ids, *by)
			}
			return r, err
		})
		if err != nil {
			return nil, err
		}
		person := s.people(ctx, ids)
		for i := range answer.Items {
			r := &answer.Items[i]
			r.Player, r.Reporter = person(r.Player.ID), person(r.Reporter.ID)
			if r.ResolvedBy != nil {
				*r.ResolvedBy = person(r.ResolvedBy.ID)
			}
		}
		return operations.With(answer), nil
	}
}

type reportRef struct {
	ID string `path:"id" doc:"The report's ID."`
}

func (s *Service) resolve(auth Auth) func(context.Context, *reportRef) (*operations.Answer[operations.OK], error) {
	return func(ctx context.Context, in *reportRef) (*operations.Answer[operations.OK], error) {
		admin, err := auth(operations.Request(ctx), true)
		if err != nil {
			return nil, err
		}
		// One already dealt with stays as it was.
		tag, err := s.DB.Exec(ctx, `UPDATE net.player_reports SET resolved_at=COALESCE(resolved_at,now()),
 resolved_by=CASE WHEN resolved_at IS NULL THEN $2 ELSE resolved_by END WHERE id=$1`, in.ID, admin)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() == 0 {
			return nil, web.NewProblem(404, "REPORT_NOT_FOUND", "举报不存在")
		}
		return operations.Done()
	}
}

/* ---------- taking a player out ---------- */

type removeFromWorldInput struct {
	PlayerRef
	Body struct {
		Minutes int `json:"minutes" minimum:"1" maximum:"10080" doc:"How long the player is kept out, from now; at most a week."`
	}
}

func (s *Service) remove(auth Auth) func(context.Context, *removeFromWorldInput) (*operations.Answer[operations.OK], error) {
	return func(ctx context.Context, in *removeFromWorldInput) (*operations.Answer[operations.OK], error) {
		admin, err := auth(operations.Request(ctx), true)
		if err != nil {
			return nil, err
		}
		if in.Body.Minutes < 1 || in.Body.Minutes > MaxRemoval {
			return nil, web.NewProblem(400, "MINUTES_INVALID", "时长须为 1 至 10080 分钟")
		}
		if s.World == nil {
			return nil, web.NewProblem(404, "WORLD_UNAVAILABLE", "这台服务器没有开放世界模式")
		}
		if err = s.World.Remove(ctx, in.User, in.Body.Minutes); err != nil {
			log.Printf("moderation: taking %s out of the halls: %v", in.User, err)
			return nil, web.NewProblem(502, "WORLD_UNREACHABLE", "世界模式的服务没有应答，请稍后再试")
		}
		log.Printf("moderation: %s took %s out of the halls for %d minutes", admin, in.User, in.Body.Minutes)
		return operations.Done()
	}
}

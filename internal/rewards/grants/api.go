package grants

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/rewards/rules"
	"ourtaiko.dev/net/internal/web"
)

// TxDB is a pool: what the routes read with, and begin their transactions on.
type TxDB interface {
	DB
	Begin(ctx context.Context) (pgx.Tx, error)
}

// API is the grants as the website has them, for the title managers.
type API struct {
	DB TxDB
	// Rules turns the conditions of an audience into a rule.
	Rules *rules.API
	// Manager says who a request is from when they may give (TITLE_MANAGER), answering it
	// itself when not.
	Manager func(w http.ResponseWriter, r *http.Request) (user string, ok bool)
}

var answers = web.Problems{}

// PageSize is how many grants a page has, HolderPageSize how many holders.
const (
	PageSize       = 50
	HolderPageSize = 20
)

// Routes are the managers' routes:
//
//	GET    /api/admin/rewards                    how the items stand: {items: [{kind, titleId | part, id, holders, rules, locked}]}
//	GET    /api/admin/rewards/holders            who holds an item (?kind=&titleId= or ?kind=&part=&id=, ?q=, ?page=)
//	POST   /api/admin/reward-grants/preview      {items, audience}: {players, items: [{give, skip}]}, giving nothing
//	POST   /api/admin/reward-grants              {items, audience, notify, note}: {id, players, given}
//	GET    /api/admin/reward-grants              the grants, newest first (?page=), and what the rules gave
//	GET    /api/admin/reward-grants/{id}/players whom a grant gave what
//	DELETE /api/admin/reward-grants/{id}         a grant taken back: {taken}
func (a *API) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/admin/rewards", a.summary)
	mux.HandleFunc("GET /api/admin/rewards/holders", a.holders)
	mux.HandleFunc("POST /api/admin/reward-grants/preview", a.preview)
	mux.HandleFunc("POST /api/admin/reward-grants", a.give)
	mux.HandleFunc("GET /api/admin/reward-grants", a.list)
	mux.HandleFunc("GET /api/admin/reward-grants/{id}/players", a.receivers)
	mux.HandleFunc("DELETE /api/admin/reward-grants/{id}", a.revoke)
}

// failed answers err: what cannot be as the problem it is, anything else as the server's.
func failed(w http.ResponseWriter, err error) {
	var bad *ErrInvalid
	switch {
	case errors.As(err, &bad):
		status := 422
		if bad.Code == "TITLE_NOT_FOUND" || bad.Code == "DON_ITEM_NOT_FOUND" {
			status = 404
		}
		answers.Problem(w, status, bad.Code, bad.Message)
	case errors.Is(err, ErrNotFound):
		answers.Problem(w, 404, "GRANT_NOT_FOUND", "没有这次发放")
	case errors.Is(err, ErrRevoked):
		answers.Problem(w, 409, "GRANT_REVOKED", "这次发放已经收回了")
	default:
		answers.Internal(w, err)
	}
}

func (a *API) summary(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.Manager(w, r); !ok {
		return
	}
	items, err := Summary(r.Context(), a.DB)
	if err != nil {
		failed(w, err)
		return
	}
	web.Respond(w, 200, map[string]any{"items": items})
}

func (a *API) holders(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.Manager(w, r); !ok {
		return
	}
	q := r.URL.Query()
	id, _ := strconv.Atoi(q.Get("id"))
	it := Item{Kind: q.Get("kind"), TitleID: q.Get("titleId"), Part: q.Get("part"), ID: id}
	if !it.Valid() {
		answers.Problem(w, 422, "GRANT_ITEMS_INVALID", "奖励无效或重复")
		return
	}
	page, ok := answers.Page(w, r)
	if !ok {
		return
	}
	holders, err := HoldersOf(r.Context(), a.DB, it, q.Get("q"), HolderPageSize, (page-1)*HolderPageSize)
	if err != nil {
		failed(w, err)
		return
	}
	web.Respond(w, 200, holders)
}

type giveBody struct {
	Items    []Item   `json:"items"`
	Audience Audience `json:"audience"`
	Notify   *bool    `json:"notify"`
	Note     string   `json:"note"`
}

func (a *API) rule(c rules.Condition) (rules.Rule, bool) { return a.Rules.With(rules.Rule{}, c) }

func (a *API) preview(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.Manager(w, r); !ok {
		return
	}
	var body struct {
		Items    []Item   `json:"items"`
		Audience Audience `json:"audience"`
	}
	if !answers.DecodeLimit(w, r, &body, 256<<10) {
		return
	}
	ctx := r.Context()
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		failed(w, err)
		return
	}
	defer tx.Rollback(ctx)
	if err = Check(ctx, tx, body.Items); err != nil {
		failed(w, err)
		return
	}
	players, err := Of(ctx, tx, body.Audience, a.rule)
	if err != nil {
		failed(w, err)
		return
	}
	counts, err := Preview(ctx, tx, body.Items, players)
	if err != nil {
		failed(w, err)
		return
	}
	web.Respond(w, 200, map[string]any{"players": len(players), "items": counts})
}

func (a *API) give(w http.ResponseWriter, r *http.Request) {
	by, ok := a.Manager(w, r)
	if !ok {
		return
	}
	var body giveBody
	if !answers.DecodeLimit(w, r, &body, 256<<10) {
		return
	}
	notify := body.Notify == nil || *body.Notify
	id, players, given, err := a.Give(r.Context(), by, body.Items, body.Audience, notify, body.Note)
	if err != nil {
		failed(w, err)
		return
	}
	web.Respond(w, 201, map[string]any{"id": id, "players": players, "given": given})
}

// Give makes a grant of items to an audience in one transaction, and returns its ID, how many
// players the audience was and how many got each item.
func (a *API) Give(ctx context.Context, by string, items []Item, audience Audience, notify bool, note string) (int64, int, []int, error) {
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return 0, 0, nil, err
	}
	defer tx.Rollback(ctx)
	if err = Check(ctx, tx, items); err != nil {
		return 0, 0, nil, err
	}
	players, err := Of(ctx, tx, audience, a.rule)
	if err != nil {
		return 0, 0, nil, err
	}
	id, given, err := Give(ctx, tx, Request{By: by, Items: items, Audience: audience, Players: players, Notify: notify, Note: note})
	if err != nil {
		return 0, 0, nil, err
	}
	return id, len(players), given, tx.Commit(ctx)
}

func (a *API) list(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.Manager(w, r); !ok {
		return
	}
	page, ok := answers.Page(w, r)
	if !ok {
		return
	}
	grants, total, err := List(r.Context(), a.DB, PageSize, (page-1)*PageSize)
	if err != nil {
		failed(w, err)
		return
	}
	byRule, err := RulesGiven(r.Context(), a.DB)
	if err != nil {
		failed(w, err)
		return
	}
	web.Respond(w, 200, map[string]any{"grants": grants, "total": total, "page": page, "pageSize": PageSize, "rules": byRule})
}

func (a *API) grantID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		failed(w, ErrNotFound)
	}
	return id, err == nil
}

func (a *API) receivers(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.Manager(w, r); !ok {
		return
	}
	id, ok := a.grantID(w, r)
	if !ok {
		return
	}
	players, err := Receivers(r.Context(), a.DB, id)
	if err != nil {
		failed(w, err)
		return
	}
	web.Respond(w, 200, map[string]any{"players": players})
}

func (a *API) revoke(w http.ResponseWriter, r *http.Request) {
	by, ok := a.Manager(w, r)
	if !ok {
		return
	}
	id, ok := a.grantID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		failed(w, err)
		return
	}
	defer tx.Rollback(ctx)
	taken, err := Revoke(ctx, tx, id, by)
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		failed(w, err)
		return
	}
	web.Respond(w, 200, map[string]int{"taken": taken})
}

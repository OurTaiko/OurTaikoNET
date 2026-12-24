package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/groups"
	"ourtaiko.dev/net/internal/signin"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

const defaultSessionCookie, flowCookie = "ourtaiko_profile_session", "ourtaiko_profile_oidc"

// User is someone signed in: what the account center says about them (account.User), and
// what the site itself knows.
//
// SiteAdmin is the account center's administrator of this site: they manage it, which includes
// every player's groups, and are in no group for it. Groups are the user groups the player is
// in (package groups). With Config.Groups, IsAdmin, which guards the title catalog and grants,
// is membership of TITLE_MANAGER; without, it is SiteAdmin.
type User struct {
	account.User
	SiteAdmin bool     `json:"siteAdmin"`
	Groups    []string `json:"groups"`
}

// known adds to what the account center says of a player what the site itself knows about
// them.
func (s *Server) known(ctx context.Context, who account.User) (User, error) {
	u := User{User: who, SiteAdmin: who.IsAdmin, Groups: []string{}}
	if s.Config.Groups {
		set, e := groups.Of(ctx, s.DB, u.ID)
		if e != nil {
			return u, e
		}
		u.Groups, u.IsAdmin = set.Names(), set.Has(groups.TitleManager)
	}
	return u, nil
}

// session is a signed-in browser (package signin) and its player as this part knows them.
type session struct {
	signin.Session
	User User
}

// sessions is the website's sign-in and sessions, as the players' pages have them configured.
// With one cookie name for the whole site (Config.SessionCookie), signing in here signs in
// everywhere.
func (s *Server) sessions() *signin.Sessions {
	return &signin.Sessions{DB: s.DB, SSO: s.Config.SSO, DevUserID: s.Config.DevUserID, Origin: s.Config.Origin, CookieSecure: s.Config.CookieSecure,
		Cookie: s.sessionCookie(), FlowCookie: flowCookie, DefaultReturn: "/", ErrorPage: "/?error=sso",
		Problems: answers}
}

// OpenSession records that a player has signed in with the account center and returns the
// value of their session cookie and when it ends (signin.Sessions.Open).
func (s *Server) OpenSession(ctx context.Context, user, access, refresh string, accessExpires time.Time) (string, time.Time, error) {
	return s.sessions().Open(ctx, user, access, refresh, accessExpires)
}

// devUser is the only account of a server running without an account center.
func devUser(id string) User {
	return User{User: signin.DevUser(id), SiteAdmin: true, Groups: groups.Known().Names()}
}

// current is who the request comes from. pgx.ErrNoRows: nobody is signed in.
func (s *Server) current(r *http.Request) (session, error) {
	v, e := s.sessions().Current(r)
	if e != nil {
		return session{}, e
	}
	if s.Config.SSO == nil {
		return session{Session: v, User: devUser(v.User.ID)}, nil
	}
	u, e := s.known(r.Context(), v.User)
	if e != nil {
		return session{}, e
	}
	return session{Session: v, User: u}, nil
}

func (s *Server) required(w http.ResponseWriter, r *http.Request, csrf bool) (session, bool) {
	v, e := s.signedIn(r, csrf)
	if p, ok := e.(*web.Problem); ok {
		problem(w, p.Status, p.Code, p.Message)
		return v, false
	}
	if e != nil {
		internal(w, e)
		return v, false
	}
	return v, true
}

var (
	errSignIn = web.NewProblem(http.StatusUnauthorized, "UNAUTHORIZED", "请先登录")
	errCSRF   = web.NewProblem(http.StatusForbidden, "CSRF_INVALID", "会话已更新，请刷新页面后重试")
)

// signedIn is who request r is from, as an operation's error: 401 when nobody is signed in and,
// with csrf, 403 when r lacks the session's CSRF token.
func (s *Server) signedIn(r *http.Request, csrf bool) (session, error) {
	v, e := s.current(r)
	if errors.Is(e, pgx.ErrNoRows) {
		return v, errSignIn
	}
	if e != nil {
		return v, e
	}
	if csrf && r.Header.Get("X-CSRF-Token") != v.CSRF {
		return v, errCSRF
	}
	return v, nil
}

// user is signedIn for an operation's handler.
func (s *Server) user(ctx context.Context, csrf bool) (session, error) {
	return s.signedIn(operations.Request(ctx), csrf)
}

// viewer is who an operation's request is from, "" for a visitor (or when it cannot be told).
func (s *Server) viewer(ctx context.Context) string {
	return s.Viewer(operations.Request(ctx))
}

// admin is required() for administrators of this application.
func (s *Server) admin(w http.ResponseWriter, r *http.Request) (session, bool) {
	v, ok := s.required(w, r, r.Method != "GET")
	if ok && !v.User.IsAdmin {
		problem(w, 403, "FORBIDDEN", "需要管理员权限")
		return v, false
	}
	return v, ok
}

// ruleManager is admin() as the rules ask it (package rules): the player's ID.
func (s *Server) ruleManager(w http.ResponseWriter, r *http.Request) (string, bool) {
	v, ok := s.admin(w, r)
	return v.User.ID, ok
}

// siteAdmin is required() for the site's administrator.
func (s *Server) siteAdmin(w http.ResponseWriter, r *http.Request) (session, bool) {
	v, ok := s.required(w, r, r.Method != "GET")
	if ok && !v.User.SiteAdmin {
		problem(w, 403, "FORBIDDEN", "需要管理员权限")
		return v, false
	}
	return v, ok
}

// SiteUser is the signed-in player as GET /api/me shows them.
type SiteUser struct {
	account.Shown
	SiteAdmin bool     `json:"siteAdmin" doc:"Whether the account center names the player administrator of this site."`
	Groups    []string `json:"groups" doc:"The user groups the player is in, in a fixed order; empty for most players."`
}

type getMeResponse struct {
	User      *SiteUser "json:\"user\" null:\"true\""
	CSRFToken string    "json:\"csrfToken\" doc:\"Token to send as `X-CSRF-Token` on writes; `\\\"\\\"` when nobody is signed in.\""
}

func (s *Server) me(ctx context.Context, _ *struct{}) (*operations.Answer[getMeResponse], error) {
	v, e := s.current(operations.Request(ctx))
	if errors.Is(e, pgx.ErrNoRows) {
		return operations.With(getMeResponse{}), nil
	}
	if e != nil {
		return nil, e
	}
	return operations.With(getMeResponse{&SiteUser{account.Show(v.User.User), v.User.SiteAdmin, v.User.Groups}, v.CSRF}), nil
}

// Signed is who a request is from, for a part of the site that only needs to know who asks
// (package rewards, package battle): a *web.Problem when nobody is signed in, or, with write,
// when the request may not change anything.
func (s *Server) Signed(r *http.Request, write bool) (string, error) {
	v, err := s.signedIn(r, write)
	return v.User.ID, err
}

// Administrator is Signed for what only the site's administrator may ask (package moderation):
// 403 for anyone else.
func (s *Server) Administrator(r *http.Request, write bool) (string, error) {
	v, err := s.signedIn(r, write)
	if err == nil && !v.User.SiteAdmin {
		err = web.NewProblem(http.StatusForbidden, "FORBIDDEN", "需要管理员权限")
	}
	return v.User.ID, err
}

// Viewer is who a request is from, for a part of the site that answers visitors too (package
// presence): "" for a visitor, or when it cannot be told.
func (s *Server) Viewer(r *http.Request) string {
	if v, e := s.current(r); e == nil {
		return v.User.ID
	}
	return ""
}

// TransformSchema names the groups there are (huma.SchemaTransformer).
func (SiteUser) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	if g := s.Properties["groups"]; g != nil && g.Items != nil {
		for _, name := range groups.Known().Names() {
			g.Items.Enum = append(g.Items.Enum, name)
		}
	}
	return s
}

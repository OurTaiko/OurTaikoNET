package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/rewards/rules"
	"ourtaiko.dev/net/internal/signin"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// User is someone signed in, as the account center describes them; what IsAdmin means here
// is decided by Config.Manager where one is set.
type User = account.User

// session is a signed-in browser (package signin), or a game with its token.
type session = signin.Session

// sessions is the website's sign-in and sessions, as this source has them configured.
func (s *Server) sessions() *signin.Sessions {
	src := s.source()
	return &signin.Sessions{DB: s.DB, SSO: s.Config.SSO, DevUserID: s.Config.DevUserID, Origin: s.Config.Origin, CookieSecure: s.Config.CookieSecure,
		Cookie: s.sessionCookie(), FlowCookie: src.OIDCCookie, DefaultReturn: src.DefaultReturn, ErrorPage: "/login?error=sso",
		Problems: answers}
}

// manages says whether u may do what this code calls an administrator's work: the account
// center's answer, unless Config.Manager decides it.
func (s *Server) manages(ctx context.Context, u User) (User, error) {
	if s.Config.Manager == nil {
		return u, nil
	}
	var e error
	u.IsAdmin, e = s.Config.Manager(ctx, u.ID)
	return u, e
}

// devUser is the only account of a server running without an account center.
func devUser(id string) User { return signin.DevUser(id) }

// current is who the request comes from: the game by its token on a game route, the website
// by its session anywhere else. pgx.ErrNoRows: nobody is signed in.
func (s *Server) current(r *http.Request) (session, error) {
	if isGameRequest(r) {
		return s.gameSession(r)
	}
	v, e := s.sessions().Current(r)
	if e != nil || s.Config.SSO == nil {
		return v, e
	}
	if v.User, e = s.manages(r.Context(), v.User); e != nil {
		return session{}, e
	}
	return v, nil
}

// gameSession authenticates a native client by its SSO game token. Browser
// cookies never make a game session, nor a game token a website session.
func (s *Server) gameSession(r *http.Request) (session, error) {
	var v session
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(token) != 64 {
		return v, pgx.ErrNoRows
	}
	u, e := s.GameIdentity(r.Context(), token)
	if e == nil && s.Config.SSO != nil {
		u, e = s.manages(r.Context(), u)
	}
	if e != nil {
		return v, e
	}
	v.User = u
	return v, signin.RecordActivity(r.Context(), s.DB, v.User.ID, false, rules.GameLogin)
}
func (s *Server) required(w http.ResponseWriter, r *http.Request, csrf bool) (session, bool) {
	v, e := s.signedIn(r, csrf)
	return v, !answered(w, e)
}

var (
	errSignIn = web.NewProblem(http.StatusUnauthorized, "UNAUTHORIZED", "请先登录")
	errCSRF   = web.NewProblem(http.StatusForbidden, "CSRF_INVALID", "会话已更新，请刷新页面后重试")
)

// signedIn is who request r is from, as an operation's error: 401 when nobody is signed in and,
// with csrf, 403 when a website's request lacks the session's CSRF token.
func (s *Server) signedIn(r *http.Request, csrf bool) (session, error) {
	v, e := s.current(r)
	if errors.Is(e, pgx.ErrNoRows) {
		return v, errSignIn
	}
	if e != nil {
		return v, e
	}
	// A game signs in with a token, not a cookie: there is nothing for CSRF to protect.
	if csrf && !isGameRequest(r) && r.Header.Get("X-CSRF-Token") != v.CSRF {
		return v, errCSRF
	}
	return v, nil
}

// user is signedIn for an operation's handler.
func (s *Server) user(ctx context.Context, csrf bool) (session, error) {
	return s.signedIn(operations.Request(ctx), csrf)
}

// answered answers err, a problem or an internal error, unless it is nil; it says whether it
// answered.
func answered(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	if p, ok := err.(*web.Problem); ok {
		problem(w, p.Status, p.Code, p.Message)
	} else {
		internal(w, err)
	}
	return true
}

// getSourceMeResponse is who is signed in on the source's website, if anyone.
type getSourceMeResponse struct {
	User      *account.Shown `json:"user" null:"true" doc:"Null when nobody is signed in."`
	CSRFToken string         `json:"csrfToken" doc:"The session's CSRF token; empty for a guest."`
}

func (s *Server) me(ctx context.Context, _ *struct{}) (*operations.Answer[getSourceMeResponse], error) {
	v, e := s.current(operations.Request(ctx))
	if errors.Is(e, pgx.ErrNoRows) {
		return operations.With(getSourceMeResponse{}), nil
	}
	if e != nil {
		return nil, e
	}
	shown := account.Show(v.User)
	return operations.With(getSourceMeResponse{&shown, v.CSRF}), nil
}

// Require is who a request is from, for routes outside this server (such as package rewards'):
// the game by its token on a path under /api/game/, the website by its session elsewhere.
// It answers the request itself when nobody is signed in, or, with write, when a website's
// request lacks its CSRF token.
func (s *Server) Require(w http.ResponseWriter, r *http.Request, write bool) (string, bool) {
	v, ok := s.required(w, r, write)
	return v.User.ID, ok
}

// sessionOperations declares who is signed in.
func (s *Server) sessionOperations(api huma.API) {
	operations.Register(api, huma.Operation{
		OperationID: "getSourceMe",
		Method:      http.MethodGet,
		Path:        "/me",
		Tags:        []string{"Sign-in"},
		Summary:     "Get the signed-in user in a source",
		Description: "Who the website session belongs to, as this source sees them: `isAdmin` says whether the user is a manager of this source (may edit or delete anyone's charts here and, on `official`, upload). Never answers 401: a guest gets `user: null` and an empty `csrfToken`. `csrfToken` is the value every non-GET request made with the session must send in the `X-CSRF-Token` header.",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "The signed-in user, or `user: null` for a guest"},
		},
	}, s.me)
}

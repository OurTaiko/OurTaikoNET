// Package httpapi is the OurTaikoProfile API and the server of its website.
package httpapi

import (
	"context"
	"io/fs"
	"log"
	"net/http"
	"net/netip"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/chat"
	"ourtaiko.dev/net/internal/rewards/grants"
	"ourtaiko.dev/net/internal/rewards/rules"
	"ourtaiko.dev/net/internal/web"
)

type Config struct {
	// Origin is the site's own address; a request that came to another of its addresses is
	// answered in that one (web.Origins).
	Origin       string
	CookieSecure bool
	// SSO is nil when no account center is configured; sign-in is then unavailable unless
	// DevUserID is set (local development only).
	SSO            *account.Client
	DevUserID      string
	TrustedProxies []netip.Prefix
	// Country is the country an address is in (two capital letters, "" when unknown), kept with
	// each visit (visits.go). Nil: no country is known.
	Country func(netip.Addr) string
	// The song sources whose plays are shown, in display order.
	Sources []Source
	// Groups turns user groups on (package groups): the title catalog and grants are then for
	// TITLE_MANAGER, and the account center's administrator manages players' groups under
	// /api/admin/. Without it the administrator does the titles, as on the old site.
	Groups bool
	// SessionCookie names the cookie a website session is kept in; empty is the players' site's
	// own name. OurTaikoNet gives every part the same name: one sign-in for the whole site.
	SessionCookie string
	// The built website; nil serves only the API.
	Site fs.FS
	// DonClient reads the nameplate art's catalog from the bucket (nameplate_art.go; nil:
	// http.DefaultClient; tests give their own). The 3D Don's parts are read from the database.
	DonClient *http.Client
	// Override the canonical nameplate catalog in tests or a separate distribution.
	NameplateCatalogURL string
	// Now is the clock of the visit count (visits.go); nil: time.Now. Tests move it.
	Now func() time.Time
}
type Server struct {
	DB     *pgxpool.Pool
	Config Config
	mu     sync.Mutex
	limits map[string]window
	// The site's latest activity as last read (activity.go).
	feedMu sync.Mutex
	feed   []Activity
	feedAt time.Time
	// The 3D Don's parts as last read from the database (don.go).
	donMu sync.Mutex
	don   *donCatalog
	donAt time.Time
	// The nameplate art catalog as last read (nameplate_art.go), under nameplateMu.
	nameplateMu  sync.Mutex
	nameplateArt nameplateSlot
	// The visit count (visits.go): the totals of each time zone as last read, and each
	// visitor's views this minute (under mu).
	visitMu     sync.Mutex
	visits      map[string]keptVisits
	visitLimits map[string]window
	// Who waits for news of their chats (chats.go).
	chats *chat.Hub
	// The rules that give titles and parts of the Don by themselves (package rules).
	rules *rules.API
	// What the managers give by hand (package grants).
	grants *grants.API
}
type window struct {
	since time.Time
	count int
}

func New(pool *pgxpool.Pool, cfg Config) *Server {
	s := &Server{DB: pool, Config: cfg, limits: map[string]window{}, visitLimits: map[string]window{}, visits: map[string]keptVisits{}, chats: &chat.Hub{}}
	s.rules = &rules.API{DB: pool, Manager: s.ruleManager, DonItem: s.donItemExists}
	s.grants = &grants.API{DB: pool, Rules: s.rules, Manager: s.ruleManager}
	for _, source := range cfg.Sources {
		s.rules.Sources = append(s.rules.Sources, rules.Source{ID: source.ID, Categories: source.Categories})
	}
	return s
}

func (s *Server) sessionCookie() string {
	if s.Config.SessionCookie != "" {
		return s.Config.SessionCookie
	}
	return defaultSessionCookie
}

// answers is how the players' part answers a request it cannot serve (web.Problems).
var answers = web.Problems{}

// The names this package calls them by.
var problem, internal, decode = answers.Problem, answers.Internal, answers.Decode

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { web.Respond(w, 200, map[string]bool{"ok": true}) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if e := s.DB.Ping(ctx); e != nil {
			internal(w, e)
			return
		}
		web.Respond(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /api/auth/sso/login", func(w http.ResponseWriter, r *http.Request) { s.sessions().Login(w, r) })
	mux.HandleFunc("GET /api/auth/sso/callback", func(w http.ResponseWriter, r *http.Request) { s.sessions().Callback(w, r) })
	mux.HandleFunc("GET /api/auth/account/{page}", func(w http.ResponseWriter, r *http.Request) { s.sessions().AccountRedirect(w, r) })
	mux.HandleFunc("POST /api/auth/logout", func(w http.ResponseWriter, r *http.Request) { s.sessions().Logout(w, r) })
	mux.HandleFunc("GET /api/me", s.me)
	mux.HandleFunc("PUT /api/me/nameplate", s.wearNameplate)
	mux.HandleFunc("POST /api/me/titles", s.createOwnTitle)
	mux.HandleFunc("PUT /api/me/titles/{id}", s.saveOwnTitle)
	mux.HandleFunc("DELETE /api/me/titles/{id}", s.deleteOwnTitle)
	mux.HandleFunc("GET /api/me/titles", s.myTitles)
	mux.HandleFunc("POST /api/me/titles/{id}/reviews", s.requestReview)
	mux.HandleFunc("DELETE /api/me/title-reviews/{id}", s.withdrawReview)
	mux.HandleFunc("GET /api/me/title-notices", s.titleNotices)
	mux.HandleFunc("GET /api/me/title-notices/unread", s.unreadTitleNotices)
	mux.HandleFunc("POST /api/me/title-notices/read", s.readTitleNotices)
	mux.HandleFunc("GET /api/sources", s.sources)
	mux.HandleFunc("GET /api/titles", s.titleCatalog)
	mux.HandleFunc("GET /api/title/items", s.titleItems)
	mux.HandleFunc("GET /api/nameplate/set", s.nameplateSet)
	mux.HandleFunc("GET /api/activity", s.activity)
	mux.HandleFunc("GET /api/featured-playlists", s.featuredPlaylists)
	mux.HandleFunc("PUT /api/admin/featured-playlists", s.setFeaturedPlaylists)
	mux.HandleFunc("GET /api/announcements", s.announcements)
	mux.HandleFunc("GET /api/announcements/{id}", s.announcement)
	mux.HandleFunc("GET /api/announcements/{id}/comments", s.comments().List(announcementThread))
	mux.HandleFunc("POST /api/announcements/{id}/comments", s.comments().Create(announcementThread))
	mux.HandleFunc("GET /api/comments/{id}", s.comments().One)
	mux.HandleFunc("PATCH /api/comments/{id}", s.comments().Edit)
	mux.HandleFunc("DELETE /api/comments/{id}", s.comments().Delete)
	mux.HandleFunc("PUT /api/comments/{id}/vote", s.comments().Vote)
	mux.HandleFunc("POST /api/admin/announcements", s.createAnnouncement)
	mux.HandleFunc("PUT /api/admin/announcements/{id}", s.saveAnnouncement)
	mux.HandleFunc("DELETE /api/admin/announcements/{id}", s.deleteAnnouncement)
	mux.HandleFunc("GET /api/users", s.listUsers)
	mux.HandleFunc("GET /api/users/{id}", s.userProfile)
	mux.HandleFunc("GET /api/users/{id}/nameplate", s.userNameplate)
	mux.HandleFunc("PUT /api/users/{id}/follow", s.setFollow)
	mux.HandleFunc("DELETE /api/users/{id}/follow", s.setFollow)
	mux.HandleFunc("GET /api/users/{id}/don", s.userDon)
	mux.HandleFunc("GET /api/me/don", s.myDon)
	mux.HandleFunc("PUT /api/me/don", s.wearDon)
	mux.HandleFunc("GET /api/don/catalog", s.donCatalogAnswer)
	mux.HandleFunc("GET /api/don/items", s.donItems)
	mux.HandleFunc("GET /api/me/don/items", s.myDonItems)
	mux.HandleFunc("GET /api/nameplate-art/catalog", s.nameplateArtAnswer)
	mux.HandleFunc("GET /api/nameplates", s.nameplates)
	mux.HandleFunc("GET /api/users/{id}/scores", s.userScores)
	mux.HandleFunc("GET /api/users/{id}/stats", s.playerStats)
	mux.HandleFunc("GET /api/users/{id}/report", s.playerReport)
	mux.HandleFunc("GET /api/users/{id}/titles", s.userTitles)
	mux.HandleFunc("GET /api/users/{id}/dans", s.userDans)
	mux.HandleFunc("GET /api/chats", s.listChats)
	mux.HandleFunc("POST /api/chats", s.openChat)
	mux.HandleFunc("GET /api/chats/unread", s.unreadChats)
	mux.HandleFunc("GET /api/chats/updates", s.chatUpdates)
	mux.HandleFunc("GET /api/chats/{id}", s.getChat)
	mux.HandleFunc("GET /api/chats/{id}/messages", s.chatMessages)
	mux.HandleFunc("POST /api/chats/{id}/messages", s.sendChatMessage)
	mux.HandleFunc("POST /api/chats/{id}/read", s.readChat)
	mux.HandleFunc("PUT /api/chats/{id}/block", s.blockChat)
	mux.HandleFunc("POST /api/visits", s.countVisit)
	mux.HandleFunc("GET /api/visits", s.visitSummary)
	mux.HandleFunc("GET /api/admin/visits", s.visitReport)
	mux.HandleFunc("GET /api/admin/titles", s.adminTitles)
	mux.HandleFunc("GET /api/admin/title-reviews", s.listReviews)
	mux.HandleFunc("POST /api/admin/title-reviews/{id}", s.decideReview)
	mux.HandleFunc("PUT /api/admin/titles/{id}", s.saveTitle)
	mux.HandleFunc("DELETE /api/admin/titles/{id}", s.deleteTitle)
	mux.HandleFunc("POST /api/admin/don/items", s.addDonItem)
	mux.HandleFunc("PUT /api/admin/don/locks/{part}/{id}", s.lockDonItem)
	mux.HandleFunc("POST /api/admin/don/grants", s.grantDonItem)
	mux.HandleFunc("DELETE /api/admin/don/grants", s.revokeDonItem)
	s.rules.Routes(mux)
	s.grants.Routes(mux)
	mux.HandleFunc("POST /api/admin/grants", s.grantTitle)
	mux.HandleFunc("DELETE /api/admin/grants", s.revokeTitle)
	mux.HandleFunc("GET /api/admin/groups", s.groupCatalog)
	mux.HandleFunc("GET /api/admin/users", s.groupMembers)
	mux.HandleFunc("PUT /api/admin/users/{id}/groups", s.giveGroups)
	mux.HandleFunc("POST /internal/v1/awards", s.award)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { problem(w, 404, "NOT_FOUND", "接口不存在") })
	mux.HandleFunc("/internal/", func(w http.ResponseWriter, r *http.Request) { problem(w, 404, "NOT_FOUND", "接口不存在") })
	mux.HandleFunc("/", s.site)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-ID", web.NewID())
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		api := strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/internal/")
		if api {
			w.Header().Set("Cache-Control", "no-store")
		}
		// Services call /internal/ from their servers, without an Origin; a browser always
		// sends one with a write, that of the site's address it came to (web.Origins).
		service := strings.HasPrefix(r.URL.Path, "/internal/")
		if r.Method != "GET" && r.Method != "HEAD" && ((service && r.Header.Get("Origin") != "") || (!service && r.Header.Get("Origin") != web.Origin(r.Context(), s.Config.Origin))) {
			problem(w, 403, "ORIGIN_INVALID", "请求来源无效，请从本站页面操作")
			return
		}
		// Showing a page is no write of the visitor's: it has a count of its own (visits.go).
		// Nor is having read a chat, which a page says each time a message arrives (chats.go).
		chatRead := strings.HasPrefix(r.URL.Path, "/api/chats/") && strings.HasSuffix(r.URL.Path, "/read")
		if !service && ((r.Method != "GET" && r.Method != "HEAD") || r.URL.Path == "/api/auth/sso/login") && r.URL.Path != "/api/visits" && !chatRead && !s.allow(r) {
			problem(w, 429, "RATE_LIMITED", "操作过于频繁，请稍后再试")
			return
		}
		if api {
			var finish func()
			w, finish = web.GzipJSON(w, r)
			defer finish()
		}
		defer func() {
			if e := recover(); e != nil {
				log.Printf("panic: %v", e)
				problem(w, 500, "INTERNAL_ERROR", "服务内部错误")
			}
		}()
		mux.ServeHTTP(w, r)
	})
}

// allow counts a write against its client's 40 a minute.
func (s *Server) allow(r *http.Request) bool {
	host := web.ClientIP(r, s.Config.TrustedProxies)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, v := range s.limits {
		if now.Sub(v.since) > time.Minute {
			delete(s.limits, k)
		}
	}
	limit := s.limits[host]
	if limit.since.IsZero() {
		limit.since = now
	}
	limit.count++
	s.limits[host] = limit
	return limit.count <= 40
}

// site serves the built website: a file that exists, else index.html for the page routes.
// Hashed assets are cached for a year, index.html never.
func (s *Server) site(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" && r.Method != "HEAD" {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.Config.Site == nil {
		http.NotFound(w, r)
		return
	}
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name != "" && name != "index.html" {
		if info, err := fs.Stat(s.Config.Site, name); err == nil && !info.IsDir() {
			if strings.HasPrefix(name, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "public, max-age=3600")
			}
			http.ServeFileFS(w, r, s.Config.Site, name)
			return
		}
		if path.Ext(name) != "" {
			http.NotFound(w, r)
			return
		}
	}
	page, err := fs.ReadFile(s.Config.Site, "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' https: data:; style-src 'self' 'unsafe-inline'; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
	w.Write(page)
}

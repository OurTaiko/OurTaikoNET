// Package story is the game's story mode as the server knows it: which stories there are,
// which of them a player has yet to watch, and the files they are played from.
//
// A story is made in the game's project as one folder (a scene script and the pictures and
// sounds it uses) and built there into one Unity AssetBundle per platform. The server carries
// the bundles (packs/) and hands them out; it never looks inside one. What it keeps per
// player is only the ids of the stories watched to the end (net.story_seen).
//
// The mode is a port of the story part of YataiDON's Enso Battle
// (https://github.com/Yonokid/YataiDON, GPL-3.0), where the server likewise names the scenes
// that are due and the client plays them from files it has.
//
// Routes, all for the game (Authorization: Bearer <game token>, except the bundles), named
// here without the API's version (package mount):
//
//	GET  /api/game/story?platform=osx   the stories, and which are due
//	POST /api/game/story/seen           {"ids": ["…"]}: these were watched
//	GET  /api/game/story/bundles/{id}/{platform}/{hash}   a story's bundle
package story

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"ourtaiko.dev/net/internal/api/mount"
	"ourtaiko.dev/net/internal/web"
)

// Packs is what ships with the server: catalog.json, and <story id>/<platform>.bundle for
// each platform a story was built for.
//
//go:embed all:packs
var embedded embed.FS

// Packs returns the stories that ship with the server.
func Packs() fs.FS {
	sub, err := fs.Sub(embedded, "packs")
	if err != nil {
		panic(err)
	}
	return sub
}

// Platforms are the platforms the game is built for, as it names them when it asks.
var Platforms = []string{"windows", "osx", "android", "ios"}

var validID = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)

// Bundle is one story built for one platform.
type Bundle struct {
	// URL is where the game downloads it, a path on this site under the API version the game
	// asked through. It changes with the content, so what is downloaded once is kept for good.
	URL  string `json:"url"`
	Hash string `json:"hash"`
	Size int    `json:"size"`

	content []byte
}

// Story is one story of the catalog.
type Story struct {
	ID string `json:"id"`
	// Title by language (ja, en, zh): what the game's list calls the story.
	Title map[string]string `json:"title"`

	bundles map[string]*Bundle
}

// Catalog is the stories in the order they are told.
type Catalog struct {
	stories []*Story
	byID    map[string]*Story
}

// Load reads the catalog and its bundles from packs. A story may lack the bundle of a
// platform: the game on that platform is not offered it.
func Load(packs fs.FS) (*Catalog, error) {
	text, err := fs.ReadFile(packs, "catalog.json")
	if err != nil {
		return nil, err
	}
	var file struct {
		Stories []*Story `json:"stories"`
	}
	d := json.NewDecoder(bytes.NewReader(text))
	d.DisallowUnknownFields()
	if err = d.Decode(&file); err != nil {
		return nil, fmt.Errorf("story catalog: %w", err)
	}
	c := &Catalog{byID: map[string]*Story{}}
	for _, s := range file.Stories {
		if !validID.MatchString(s.ID) || c.byID[s.ID] != nil {
			return nil, fmt.Errorf("story catalog: bad or repeated id %q", s.ID)
		}
		s.bundles = map[string]*Bundle{}
		for _, platform := range Platforms {
			content, err := fs.ReadFile(packs, s.ID+"/"+platform+".bundle")
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			sum := sha256.Sum256(content)
			hash := hex.EncodeToString(sum[:16])
			s.bundles[platform] = &Bundle{
				URL:  "/api/game/story/bundles/" + s.ID + "/" + platform + "/" + hash,
				Hash: hash, Size: len(content), content: content,
			}
		}
		c.stories = append(c.stories, s)
		c.byID[s.ID] = s
	}
	return c, nil
}

// Server answers the game's story routes.
type Server struct {
	// DB is a pool that reads net (netdb.OpenShared).
	DB *pgxpool.Pool
	// Identity is the account a game token belongs to; pgx.ErrNoRows: the token is refused.
	Identity func(ctx context.Context, token string) (userID string, err error)
	Catalog  *Catalog
}

var answers = web.Problems{}

// Handler serves /api/game/story and what is under it.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/game/story", s.list)
	mux.HandleFunc("POST /api/game/story/seen", s.markSeen)
	mux.HandleFunc("GET /api/game/story/bundles/{id}/{platform}/{hash}", s.bundle)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		answers.Problem(w, 404, "NOT_FOUND", "Not found")
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-ID", web.NewID())
		w.Header().Set("Cache-Control", "no-store")
		// The game sends no Origin; a page in a browser that got hold of a token does.
		if r.Method != "GET" && r.Method != "HEAD" && r.Header.Get("Origin") != "" {
			answers.Problem(w, 403, "ORIGIN_INVALID", "请求来源无效")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// player is the account the request's game token belongs to; false after answering.
func (s *Server) player(w http.ResponseWriter, r *http.Request) (string, bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(token) != 64 {
		answers.Problem(w, 401, "UNAUTHORIZED", "请先登录")
		return "", false
	}
	id, err := s.Identity(r.Context(), token)
	if errors.Is(err, pgx.ErrNoRows) {
		answers.Problem(w, 401, "UNAUTHORIZED", "请先登录")
		return "", false
	}
	if err != nil {
		answers.Internal(w, err)
		return "", false
	}
	return id, true
}

func (s *Server) seen(ctx context.Context, userID string) (map[string]bool, error) {
	rows, err := s.DB.Query(ctx, `SELECT story_id FROM net.story_seen WHERE user_id=$1`, userID)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		seen[id] = true
	}
	return seen, nil
}

type listedStory struct {
	ID    string            `json:"id"`
	Title map[string]string `json:"title"`
	Seen  bool              `json:"seen"`
	// Bundle is null when the story was not built for the platform asked about.
	Bundle *Bundle `json:"bundle"`
}

type listing struct {
	Stories []listedStory `json:"stories"`
	// Due are the stories to play now, in order: those not yet watched that the platform
	// has a bundle for. The event guide is opened manually.
	Due []string `json:"due"`
}

func (s *Server) listingFor(r *http.Request, userID, platform string) (listing, error) {
	seen, err := s.seen(r.Context(), userID)
	if err != nil {
		return listing{}, err
	}
	out := listing{Stories: []listedStory{}, Due: []string{}}
	for _, story := range s.Catalog.stories {
		bundle := story.bundles[platform]
		if bundle != nil {
			linked := *bundle
			linked.URL = mount.Link(r, bundle.URL)
			bundle = &linked
		}
		out.Stories = append(out.Stories, listedStory{story.ID, story.Title, seen[story.ID], bundle})
		if bundle != nil && !seen[story.ID] && story.ID != "event" {
			out.Due = append(out.Due, story.ID)
		}
	}
	return out, nil
}

func knownPlatform(platform string) bool {
	for _, p := range Platforms {
		if p == platform {
			return true
		}
	}
	return false
}

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.player(w, r)
	if !ok {
		return
	}
	platform := r.URL.Query().Get("platform")
	if !knownPlatform(platform) {
		answers.Problem(w, 400, "PLATFORM_INVALID", "platform must be one of "+strings.Join(Platforms, ", "))
		return
	}
	out, err := s.listingFor(r, userID, platform)
	if err != nil {
		answers.Internal(w, err)
		return
	}
	web.Respond(w, 200, out)
}

func (s *Server) markSeen(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.player(w, r)
	if !ok {
		return
	}
	var body struct {
		IDs []string `json:"ids"`
	}
	if !answers.Decode(w, r, &body) {
		return
	}
	if len(body.IDs) == 0 || len(body.IDs) > 100 {
		answers.Problem(w, 422, "STORY_INVALID", "ids must name between 1 and 100 stories")
		return
	}
	for _, id := range body.IDs {
		if s.Catalog.byID[id] == nil {
			answers.Problem(w, 422, "STORY_INVALID", "no such story: "+id)
			return
		}
	}
	// Watching a story again changes nothing: the first time stands.
	if _, err := s.DB.Exec(r.Context(), `INSERT INTO net.story_seen(user_id, story_id)
		SELECT $1, unnest($2::text[]) ON CONFLICT DO NOTHING`, userID, body.IDs); err != nil {
		answers.Internal(w, err)
		return
	}
	seen, err := s.seen(r.Context(), userID)
	if err != nil {
		answers.Internal(w, err)
		return
	}
	ids := []string{}
	for _, story := range s.Catalog.stories {
		if seen[story.ID] {
			ids = append(ids, story.ID)
		}
	}
	web.Respond(w, 200, map[string][]string{"seen": ids})
}

// bundle hands out a story's file. It asks for no token: the address is told only to
// players, and a bundle holds nothing a player is not shown.
func (s *Server) bundle(w http.ResponseWriter, r *http.Request) {
	var found *Bundle
	if story := s.Catalog.byID[r.PathValue("id")]; story != nil {
		found = story.bundles[r.PathValue("platform")]
	}
	if found == nil || found.Hash != r.PathValue("hash") {
		answers.Problem(w, 404, "STORY_BUNDLE_NOT_FOUND", "No such story bundle")
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("ETag", `"`+found.Hash+`"`)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(found.content))
}

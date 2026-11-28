package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/donitems"
	"ourtaiko.dev/net/internal/web"
)

// The 3D Don (OurTaikoPlay's Chara3D): each player's look is chosen on the website and kept in
// net.don_looks. The parts there are to choose from are rows of net.don_items, and the files
// every Don shares rows of net.don_base_files (migration 0034): the server reads them to check a
// choice, to tell the game which files a look needs, and to answer the catalog the website
// draws from. The files themselves are in the public bucket under 3dchara/items/, each named by
// its content (<SHA-256>.<extension>), and are never served from here.

// donFolder is where the 3D Don's files are under the distribution root (package files).
const donFolder = "3dchara/items/"

// How long the parts read from the database are used before they are read again. A part added
// through the site (addDonItem) is seen at once; one written into the table by hand within
// this long.
const donCatalogTTL = 15 * time.Second

// The seats' colours when a look has none (YataiDON chara_default_color_1/2 and the rim): 1P's
// Don, and 2P's with the first two swapped.
var donDefaultColors = map[string][3]string{
	"p1": {"#68BFC0", "#F94728", "#F9F0E1"},
	"p2": {"#F94728", "#68BFC0", "#F9F0E1"},
}

// DonLook is a player's Don. Paint is the makeup and Background what it stands in (0: none).
// Colors is body, face and rim as "#RRGGBB", or nil for the seat's.
type DonLook struct {
	Costume    bool      `json:"costume"`
	Cos        int       `json:"cos"`
	Head       int       `json:"head"`
	Body       int       `json:"body"`
	Puchi      int       `json:"puchi"`
	Paint      int       `json:"paint"`
	Background int       `json:"background"`
	Colors     *[]string `json:"colors"`
}

// DonFile is one file a look needs: its kind (cos, head, body, puchi, paint, background), number, file
// under the distribution root (package files) and content.
type DonFile struct {
	Kind            string `json:"kind"`
	ID              int    `json:"id"`
	ThreeDCharaPath string `json:"3dCharaPath"`
	Size            int64  `json:"size"`
	SHA256          string `json:"sha256"`
}

// DonAnswer is what the look endpoints answer.
type DonAnswer struct {
	Look  DonLook   `json:"look"`
	Files []DonFile `json:"files"`
}

// donFileRef is a file as the catalog names it: its path under the distribution root, its size
// and its SHA-256.
type donFileRef struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// donFile is the file of that content: the bucket names a file of the Don by its hash.
func donFile(hash, extension string, size int64) donFileRef {
	return donFileRef{Path: donFolder + hash + "." + extension, Size: size, SHA256: hash}
}

type donItem struct {
	ID   int               `json:"id"`
	Name map[string]string `json:"name"`
	File donFileRef        `json:"file"`
	Icon *donFileRef       `json:"icon,omitempty"`
}

// donCatalog is every part and shared file, as GET /api/don/catalog answers them: the shape the
// bucket's catalog.json had, which the website's renderer reads (web/src/kit/don3d/catalog.ts).
type donCatalog struct {
	Version       int                   `json:"version"`
	Base          map[string]donFileRef `json:"base"`
	DefaultColors map[string][3]string  `json:"defaultColors"`
	Items         map[string][]donItem  `json:"items"`
}

func (c *donCatalog) item(kind string, id int) (donItem, bool) {
	for _, it := range c.Items[kind] {
		if it.ID == id {
			return it, true
		}
	}
	return donItem{}, false
}

// donCatalog is the parts as last read, read again when older than donCatalogTTL.
func (s *Server) donCatalog(ctx context.Context) (*donCatalog, error) {
	s.donMu.Lock()
	defer s.donMu.Unlock()
	if s.don != nil && time.Since(s.donAt) < donCatalogTTL {
		return s.don, nil
	}
	c, err := readDonCatalog(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	s.don, s.donAt = c, time.Now()
	return c, nil
}

// forgetDonCatalog has the parts read again by whoever asks next (one was added).
func (s *Server) forgetDonCatalog() {
	s.donMu.Lock()
	s.don = nil
	s.donMu.Unlock()
}

func readDonCatalog(ctx context.Context, db interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}) (*donCatalog, error) {
	c := &donCatalog{Version: 1, Base: map[string]donFileRef{}, DefaultColors: donDefaultColors, Items: map[string][]donItem{}}
	// Every kind is answered, the ones with no part yet as an empty list.
	for _, part := range donitems.Parts {
		c.Items[part] = []donItem{}
	}
	rows, err := db.Query(ctx, `SELECT name,hash,extension,size FROM net.don_base_files`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name, hash, extension string
		var size int64
		if err = rows.Scan(&name, &hash, &extension, &size); err != nil {
			return nil, err
		}
		c.Base[name] = donFile(hash, extension, size)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows, err = db.Query(ctx, `SELECT part,item_id,name_translations,hash,extension,size,icon_hash,icon_size FROM net.don_items ORDER BY part,item_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var part, hash, extension string
		var it donItem
		var size int64
		var iconHash *string
		var iconSize *int64
		if err = rows.Scan(&part, &it.ID, &it.Name, &hash, &extension, &size, &iconHash, &iconSize); err != nil {
			return nil, err
		}
		it.File = donFile(hash, extension, size)
		if iconHash != nil && iconSize != nil {
			icon := donFile(*iconHash, "png", *iconSize)
			it.Icon = &icon
		}
		c.Items[part] = append(c.Items[part], it)
	}
	return c, rows.Err()
}

var donColor = regexp.MustCompile(`^#[0-9A-F]{6}$`)

// check says what is wrong with a look, given the catalog ("" when nothing is).
func (c *donCatalog) check(l *DonLook) string {
	if l.Colors != nil {
		if len(*l.Colors) != 3 {
			return "colors 要三种颜色"
		}
		for i, v := range *l.Colors {
			(*l.Colors)[i] = strings.ToUpper(v)
			if !donColor.MatchString((*l.Colors)[i]) {
				return "颜色要写成 #RRGGBB"
			}
		}
	}
	need := []struct {
		kind string
		id   int
	}{{"cos", l.Cos}, {"head", l.Head}, {"body", l.Body}}
	if l.Puchi != 0 {
		need = append(need, struct {
			kind string
			id   int
		}{"puchi", l.Puchi})
	}
	if l.Paint != 0 {
		need = append(need, struct {
			kind string
			id   int
		}{"paint", l.Paint})
	}
	if l.Background != 0 {
		need = append(need, struct {
			kind string
			id   int
		}{"background", l.Background})
	}
	for _, n := range need {
		if _, ok := c.item(n.kind, n.id); !ok {
			return fmt.Sprintf("没有 %s %d", n.kind, n.id)
		}
	}
	return ""
}

// files are what the game needs to draw the look: the costume, or the head and the body, and
// the puchichara, the makeup and the background.
func (c *donCatalog) files(l DonLook) []DonFile {
	var want [][2]any
	if l.Costume {
		want = append(want, [2]any{"cos", l.Cos})
	} else {
		want = append(want, [2]any{"body", l.Body}, [2]any{"head", l.Head})
	}
	if l.Puchi != 0 {
		want = append(want, [2]any{"puchi", l.Puchi})
	}
	if l.Paint != 0 {
		want = append(want, [2]any{"paint", l.Paint})
	}
	if l.Background != 0 {
		want = append(want, [2]any{"background", l.Background})
	}
	files := []DonFile{}
	for _, w := range want {
		kind, id := w[0].(string), w[1].(int)
		if it, ok := c.item(kind, id); ok {
			files = append(files, DonFile{Kind: kind, ID: id, ThreeDCharaPath: it.File.Path, Size: it.File.Size, SHA256: it.File.SHA256})
		}
	}
	return files
}

var plainDon = DonLook{Costume: true}

func (s *Server) donLook(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, user string) (DonLook, error) {
	l := DonLook{}
	var colors []string
	err := q.QueryRow(ctx, `SELECT costume, cos_id, head_id, body_id, puchi_id, paint_id, background_id, colors FROM don_looks WHERE user_id=$1`, user).
		Scan(&l.Costume, &l.Cos, &l.Head, &l.Body, &l.Puchi, &l.Paint, &l.Background, &colors)
	if errors.Is(err, pgx.ErrNoRows) {
		return plainDon, nil
	}
	if err != nil {
		return l, err
	}
	if colors != nil {
		l.Colors = &colors
	}
	return l, nil
}

// answerDon answers a look with the files it needs.
func (s *Server) answerDon(w http.ResponseWriter, r *http.Request, l DonLook) {
	c, err := s.donCatalog(r.Context())
	if err != nil {
		internal(w, err)
		return
	}
	web.Respond(w, 200, DonAnswer{Look: l, Files: c.files(l)})
}

// donCatalogAnswer is GET /api/don/catalog: every part and shared file, each file's path under
// the distribution root (package files), so that a client joins it to its own root. Readable
// from any website.
func (s *Server) donCatalogAnswer(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	c, err := s.donCatalog(r.Context())
	if err != nil {
		internal(w, err)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	web.Respond(w, 200, c)
}

// userDon is GET /api/users/{id}/don: a player's Don and its files, for the game. Readable
// from any website, like the nameplate.
func (s *Server) userDon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	id := r.PathValue("id")
	if !account.ValidSubject(id) {
		problem(w, 404, "USER_NOT_FOUND", "用户不存在")
		return
	}
	l, err := s.donLook(r.Context(), s.DB, id)
	if err != nil {
		internal(w, err)
		return
	}
	s.answerDon(w, r, l)
}

// myDon is GET /api/me/don.
func (s *Server) myDon(w http.ResponseWriter, r *http.Request) {
	v, ok := s.required(w, r, false)
	if !ok {
		return
	}
	l, err := s.donLook(r.Context(), s.DB, v.User.ID)
	if err != nil {
		internal(w, err)
		return
	}
	s.answerDon(w, r, l)
}

// wearDon is PUT /api/me/don: {costume, cos, head, body, puchi, paint, background, colors} (paint
// or background left out is 0, none). Every number must be
// in the catalog (the costume's even when wearing a head and body, and the other way round, so a
// switch back keeps what was chosen); colors null is the seat's defaults.
func (s *Server) wearDon(w http.ResponseWriter, r *http.Request) {
	v, ok := s.required(w, r, true)
	if !ok {
		return
	}
	var l DonLook
	if !decode(w, r, &l) {
		return
	}
	c, err := s.donCatalog(r.Context())
	if err != nil {
		internal(w, err)
		return
	}
	if why := c.check(&l); why != "" {
		problem(w, 422, "DON_LOOK_INVALID", why)
		return
	}
	// A locked part is worn only by those who own it (don_items.go).
	barred, err := donitems.Barred(r.Context(), s.DB, v.User.ID, l.worn())
	if err != nil {
		internal(w, err)
		return
	}
	if len(barred) > 0 {
		web.Respond(w, 403, map[string]any{"code": "DON_ITEM_LOCKED", "message": "还没有获得这件装扮", "items": barred})
		return
	}
	var colors []string
	if l.Colors != nil {
		colors = *l.Colors
	}
	_, err = s.DB.Exec(r.Context(), `INSERT INTO don_looks(user_id,costume,cos_id,head_id,body_id,puchi_id,paint_id,background_id,colors,updated_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,now())
 ON CONFLICT(user_id) DO UPDATE SET costume=EXCLUDED.costume,cos_id=EXCLUDED.cos_id,head_id=EXCLUDED.head_id,
 body_id=EXCLUDED.body_id,puchi_id=EXCLUDED.puchi_id,paint_id=EXCLUDED.paint_id,background_id=EXCLUDED.background_id,
 colors=EXCLUDED.colors,updated_at=now()`,
		v.User.ID, l.Costume, l.Cos, l.Head, l.Body, l.Puchi, l.Paint, l.Background, colors)
	if err != nil {
		internal(w, err)
		return
	}
	s.answerDon(w, r, l)
}

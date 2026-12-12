package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/donitems"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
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
	Costume    bool      "json:\"costume\" doc:\"Wear the costume (`cos`) instead of the head and body.\""
	Cos        int       `json:"cos" doc:"The costume's number in the catalog."`
	Head       int       `json:"head" doc:"The head's number in the catalog."`
	Body       int       `json:"body" doc:"The body's number in the catalog."`
	Puchi      int       `json:"puchi" doc:"The puchichara's number; 0 for none."`
	Paint      int       `json:"paint" doc:"The makeup's number; 0 for none."`
	Background int       `json:"background" doc:"The number of the background it stands in; 0 for none."`
	Colors     *[]string "json:\"colors\" nullable:\"true\" minItems:\"3\" maxItems:\"3\" doc:\"Body, face and rim as `#RRGGBB` (stored in upper case; lower case is accepted in a request), or null for the seat's default colours.\""
}

// DonFile is one file a look needs: its kind (cos, head, body, puchi, paint, background), number, file
// under the distribution root (package files) and content.
type DonFile struct {
	Kind            string `json:"kind" enum:"cos,head,body,puchi,paint,background"`
	ID              int    `json:"id" doc:"The part's number."`
	ThreeDCharaPath string `json:"3dCharaPath" doc:"The file's path under the distribution root (see GET /distribution/source)."`
	Size            int64  `json:"size" doc:"The file's size in bytes."`
	SHA256          string `json:"sha256"`
}

// DonAnswer is what the look endpoints answer.
type DonAnswer struct {
	Look  DonLook   `json:"look"`
	Files []DonFile `json:"files" doc:"What the game needs to draw the look: the costume, or the body and the head, then the puchichara, the makeup and the background where chosen. A part no longer in the catalog is left out."`
}

// donFileRef is a file as the catalog names it: its path under the distribution root, its size
// and its SHA-256.
type donFileRef struct {
	Path   string `json:"path" doc:"The file's path under the distribution root (see GET /distribution/source)."`
	Size   int64  `json:"size" doc:"The file's size in bytes."`
	SHA256 string `json:"sha256"`
}

// donFile is the file of that content: the bucket names a file of the Don by its hash.
func donFile(hash, extension string, size int64) donFileRef {
	return donFileRef{Path: donFolder + hash + "." + extension, Size: size, SHA256: hash}
}

type donItem struct {
	ID   int               `json:"id" doc:"The part's number within its kind."`
	Name map[string]string `json:"name" doc:"The part's name by language."`
	File donFileRef        `json:"file"`
	Icon *donFileRef       `json:"icon,omitempty" doc:"The part's icon (a PNG); absent when it has none."`
}

// donCatalog is every part and shared file, as GET /api/don/catalog answers them: the shape the
// bucket's catalog.json had, which the website's renderer reads (web/src/kit/don3d/catalog.ts).
type donCatalog struct {
	Version       int                   `json:"version" doc:"Always 1."`
	Base          map[string]donFileRef `json:"base" doc:"The files every Don shares, by name."`
	DefaultColors map[string][3]string  "json:\"defaultColors\" doc:\"The seats' colours when a look has none: body, face and rim as `#RRGGBB`.\""
	Items         map[string][]donItem  `json:"items" doc:"The parts of each kind, ordered by number; a kind without parts is an empty list."`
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
func (s *Server) answerDon(ctx context.Context, l DonLook) (*operations.Answer[DonAnswer], error) {
	c, err := s.donCatalog(ctx)
	if err != nil {
		return nil, err
	}
	return operations.With(DonAnswer{Look: l, Files: c.files(l)}), nil
}

// donCatalogAnswer is GET /api/don/catalog: every part and shared file, each file's path under
// the distribution root (package files), so that a client joins it to its own root. Readable
// from any website.
func (s *Server) donCatalogAnswer(ctx context.Context, _ *struct{}) (*operations.Answer[donCatalog], error) {
	operations.Header(ctx).Set("Access-Control-Allow-Origin", "*")
	c, err := s.donCatalog(ctx)
	if err != nil {
		return nil, err
	}
	operations.Header(ctx).Set("Cache-Control", "public, max-age=60")
	return operations.With(*c), nil
}

// userDon is GET /api/users/{id}/don: a player's Don and its files, for the game. Readable
// from any website, like the nameplate.
func (s *Server) userDon(ctx context.Context, in *PlayerRef) (*operations.Answer[DonAnswer], error) {
	operations.Header(ctx).Set("Access-Control-Allow-Origin", "*")
	if !account.ValidSubject(in.ID) {
		return nil, errNoUser
	}
	l, err := s.donLook(ctx, s.DB, in.ID)
	if err != nil {
		return nil, err
	}
	return s.answerDon(ctx, l)
}

// myDon is GET /api/me/don.
func (s *Server) myDon(ctx context.Context, _ *struct{}) (*operations.Answer[DonAnswer], error) {
	v, err := s.user(ctx, false)
	if err != nil {
		return nil, err
	}
	l, err := s.donLook(ctx, s.DB, v.User.ID)
	if err != nil {
		return nil, err
	}
	return s.answerDon(ctx, l)
}

// donLockedProblem is the problem of a look that wears locked parts the player does not own;
// it describes the answer of wearDon, which is a web.Problem.
type donLockedProblem struct {
	Code      string          `json:"code" enum:"DON_ITEM_LOCKED"`
	Message   string          `json:"message"`
	RequestID string          `json:"requestId"`
	Items     []donitems.Item `json:"items" doc:"The locked parts the player does not own."`
}

// wearDon is PUT /api/me/don: {costume, cos, head, body, puchi, paint, background, colors} (paint
// or background left out is 0, none). Every number must be
// in the catalog (the costume's even when wearing a head and body, and the other way round, so a
// switch back keeps what was chosen); colors null is the seat's defaults.
func (s *Server) wearDon(ctx context.Context, in *struct{ Body DonLook }) (*operations.Answer[DonAnswer], error) {
	v, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	l := in.Body
	c, err := s.donCatalog(ctx)
	if err != nil {
		return nil, err
	}
	if why := c.check(&l); why != "" {
		return nil, web.NewProblem(http.StatusUnprocessableEntity, "DON_LOOK_INVALID", why)
	}
	// A locked part is worn only by those who own it (don_items.go).
	barred, err := donitems.Barred(ctx, s.DB, v.User.ID, l.worn())
	if err != nil {
		return nil, err
	}
	if len(barred) > 0 {
		return nil, &web.Problem{Status: http.StatusForbidden, Code: "DON_ITEM_LOCKED", Message: "还没有获得这件装扮", Extra: map[string]any{"items": barred}}
	}
	var colors []string
	if l.Colors != nil {
		colors = *l.Colors
	}
	_, err = s.DB.Exec(ctx, `INSERT INTO don_looks(user_id,costume,cos_id,head_id,body_id,puchi_id,paint_id,background_id,colors,updated_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,now())
 ON CONFLICT(user_id) DO UPDATE SET costume=EXCLUDED.costume,cos_id=EXCLUDED.cos_id,head_id=EXCLUDED.head_id,
 body_id=EXCLUDED.body_id,puchi_id=EXCLUDED.puchi_id,paint_id=EXCLUDED.paint_id,background_id=EXCLUDED.background_id,
 colors=EXCLUDED.colors,updated_at=now()`,
		v.User.ID, l.Costume, l.Cos, l.Head, l.Body, l.Puchi, l.Paint, l.Background, colors)
	if err != nil {
		return nil, err
	}
	return s.answerDon(ctx, l)
}

// TransformSchema says how a colour is written (huma.SchemaTransformer).
func (DonLook) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	if c := s.Properties["colors"]; c != nil && c.Items != nil {
		c.Items.Pattern = "^#[0-9A-Fa-f]{6}$"
	}
	return s
}

// TransformSchema names the seats and the kinds of parts (huma.SchemaTransformer).
func (donCatalog) TransformSchema(r huma.Registry, s *huma.Schema) *huma.Schema {
	if c := s.Properties["defaultColors"]; c != nil {
		colors := r.Schema(reflect.TypeFor[[]string](), false, "")
		colors.MinItems, colors.MaxItems = new(3), new(3)
		c.AdditionalProperties = nil
		c.Properties = map[string]*huma.Schema{"p1": colors, "p2": colors}
		c.Required = []string{"p1", "p2"}
	}
	if items := s.Properties["items"]; items != nil {
		parts := items.AdditionalProperties
		items.AdditionalProperties = nil
		items.Properties = map[string]*huma.Schema{}
		for _, kind := range donitems.Parts {
			items.Properties[kind] = parts.(*huma.Schema)
			items.Required = append(items.Required, kind)
		}
	}
	return s
}

func init() {
	operations.Named(donItem{}, "DonCatalogItem")
	operations.Named(donitems.Item{}, "DonItemRef")
	operations.Named(donitems.Owned{}, "OwnedDonItem")
	operations.Describe(DonLook{}, "A player's Don. In a request every field may be left out (false, 0, null); in an answer all are present.")
	operations.Describe(DonFile{}, "One file a look needs.")
	operations.Describe(donFileRef{}, "A file as a catalog names it.")
	operations.Describe(donItem{}, "One part of the Don in the catalog.")
	operations.Describe(donCatalog{}, "Every part of the 3D Don and the files every Don shares.")
	operations.Describe(donitems.Item{}, "One part of the Don by its kind and number.")
	operations.Describe(donitems.Owned{}, "A part of the Don a player owns and since when.")
	operations.Describe(donLockedProblem{}, "A look wears locked parts the player does not own.")
}

// donOperations declares the players' 3D Don, its catalog and its locked parts, and the
// nameplate art.
func (s *Server) donOperations(api huma.API) {
	operations.Register(api, huma.Operation{
		OperationID: "getUserDon",
		Method:      http.MethodGet,
		Path:        "/users/{id}/don",
		Tags:        []string{"Don"},
		Summary:     "Get a player's Don",
		Description: "The player's 3D Don and the files the game needs to draw it. A player who never chose a look (or an ID no player has) answers the plain Don: costume on, every number 0, the seat's colours. Readable from any website (`Access-Control-Allow-Origin: *`).",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "The look and its files"},
			"404": operations.Problem("`USER_NOT_FOUND` (malformed ID)"),
		},
	}, s.userDon)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "getMyDon",
		Method:      http.MethodGet,
		Path:        "/me/don",
		Tags:        []string{"Don"},
		Summary:     "Get my Don",
		Description: "The signed-in player's 3D Don and the files it needs.",
		Responses:   map[string]*huma.Response{"200": {Description: "The look and its files"}},
	}, false), s.myDon)
	locked := api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[donLockedProblem](), true, "")
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "updateMyDon",
		Method:      http.MethodPut,
		Path:        "/me/don",
		Tags:        []string{"Don"},
		Summary:     "Choose my Don's look",
		Description: "The signed-in player chooses their Don. `cos`, `head` and `body` must all be in the catalog (the costume's even when wearing a head and body, and the other way round, so a switch back keeps what was chosen); `puchi`, `paint` and `background` must be in the catalog unless 0 (none). A locked part can be worn only by a player who owns it; only the parts actually worn are checked (the costume when `costume` is on, else the head and body, plus puchi, paint and background).",
		Responses: map[string]*huma.Response{
			"200": {Description: "The look as saved and its files"},
			"403": {Description: "`CSRF_INVALID` (the `X-CSRF-Token` header is missing or stale), a Problem; or `DON_ITEM_LOCKED`: a part worn is locked and not owned, a Problem that also lists the parts in `items`.",
				Content: map[string]*huma.MediaType{"application/json": {Schema: &huma.Schema{AnyOf: []*huma.Schema{{Ref: "#/components/schemas/Problem"}, locked}}}}},
			"422": operations.Problem("`DON_LOOK_INVALID` (`colors` is not three `#RRGGBB` values, or a part is not in the catalog; `message` says which)"),
		},
	}, true), s.wearDon)
	operations.Register(api, huma.Operation{
		OperationID: "getDonCatalog",
		Method:      http.MethodGet,
		Path:        "/don/catalog",
		Tags:        []string{"Don"},
		Summary:     "Get the Don catalog",
		Description: "Every part of the 3D Don and the files every Don shares, each file's path given under the distribution root. Answered with `Cache-Control: public, max-age=60`. Readable from any website (`Access-Control-Allow-Origin: *`).",
		Security:    operations.Public,
		Responses:   map[string]*huma.Response{"200": {Description: "The catalog"}},
	}, s.donCatalogAnswer)
	operations.Register(api, huma.Operation{
		OperationID: "listDonItemLocks",
		Method:      http.MethodGet,
		Path:        "/don/items",
		Tags:        []string{"Don"},
		Summary:     "List locked Don parts and their rules",
		Description: "The parts of the Don that must be owned to be worn, and the rules that give parts of the Don by themselves. Every other part may be worn by anyone.",
		Security:    operations.Public,
		Responses:   map[string]*huma.Response{"200": {Description: "Locked parts and rules"}},
	}, s.donItems)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "listMyDonItems",
		Method:      http.MethodGet,
		Path:        "/me/don/items",
		Tags:        []string{"Don"},
		Summary:     "List the Don parts I own",
		Description: "The parts of the Don the signed-in player owns, most recently acquired first.",
		Responses:   map[string]*huma.Response{"200": {Description: "The owned parts"}},
	}, false), s.myDonItems)
	operations.Register(api, huma.Operation{
		OperationID: "getNameplateArtCatalog",
		Method:      http.MethodGet,
		Path:        "/nameplate-art/catalog",
		Tags:        []string{"Nameplates"},
		Summary:     "Get the nameplate art catalog",
		Description: "The published catalog of nameplate art (PNG files), each file's path given under the distribution root. Answered with `Cache-Control: public, max-age=60`.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "The catalog"},
			"503": operations.Problem("`NAMEPLATE_CATALOG_UNAVAILABLE` (the catalog has never been read successfully)"),
		},
	}, s.nameplateArtAnswer)
}

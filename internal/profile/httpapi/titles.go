package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"ourtaiko.dev/net/internal/files"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/rewards/grants"
	"ourtaiko.dev/net/internal/rewards/rules"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// Title is one title. Layers is how a nameplate wearing it looks; Style is the band of the six
// that game versions released before the layers draw (legacyStyle). OwnerID is the player who
// made it (null for the titles the title managers make themselves).
//
// Visibility is private or public. A private title is its maker's alone: they hold it, change it
// as they like, and nobody else can be given it. A public one stands in the catalog with how it
// is obtained (Obtain, and its rules), and only title managers decide who gets it; it became
// public by a review its maker asked for (title_reviews.go), or a manager made it.
type Title struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	NameTranslations json.RawMessage "json:\"nameTranslations\" values:\"string\" doc:\"The name in other languages (`zh-Hans`, `en`, `ja`, `ko`).\""
	Description      string          `json:"description"`
	Obtain           string          `json:"obtain" doc:"How the title is obtained, in the title managers' words; set when a title is made public."`
	Style            string          "json:\"style\" doc:\"The band that game versions released before the layers draw for the title, one of the six they know (`wood`, `teal`, `wood2`, `purple`, `gold`, `rainbow`). A title saved now gets `wood`, `gold`, `purple` or `rainbow`, the nearest to its own band.\""
	Layers           Layers          `json:"layers"`
	Visibility       string          `json:"visibility" enum:"private,public"`
	OwnerID          *string         `json:"ownerId" nullable:"true" doc:"The player who made it; null for the titles the title managers make themselves."`
}

const private, public = "private", "public"

// Layers are the band, the effect over it and the icon on its end that a nameplate wears for a
// title (OurTaikoPlay's NameplateLayers): parts the site keeps (title_items). A title has a band;
// its effect and icon may be none. Each part is told three ways: IDs is its number, which is how
// a request picks it; Band, Effect and Icon name it "<type>/<name>", for the games that find its
// picture by that name; Hashes says where its picture is, nameplate/items/<hash>.otanim under
// the distribution root. EffectOverflow is the maker's choice of drawing the effect over the
// whole plate instead of cutting it to the band. Of a request only IDs and EffectOverflow are
// read.
type Layers struct {
	Band           string      "json:\"band\" doc:\"The band's name, `band/<name>`.\""
	Effect         *string     "json:\"effect\" nullable:\"true\" doc:\"The effect's name, `effect/<name>`; null for none.\""
	Icon           *string     "json:\"icon\" nullable:\"true\" doc:\"The icon's name, `icon/<name>`; null for none.\""
	EffectOverflow bool        `json:"effectOverflow" doc:"Whether the effect is drawn over the whole plate instead of being cut to the band."`
	IDs            LayerIDs    `json:"ids"`
	Hashes         LayerHashes `json:"hashes"`
}

// LayerIDs are the layers' parts by number (title_items.id), none where there is no layer.
type LayerIDs struct {
	Band   int  `json:"band"`
	Effect *int `json:"effect" nullable:"true" doc:"Null where there is no effect."`
	Icon   *int `json:"icon" nullable:"true" doc:"Null where there is no icon."`
}

// LayerHashes are the SHA-256 of each layer's file (title_items.hash), none where there is no
// layer.
type LayerHashes struct {
	Band   string  `json:"band"`
	Effect *string `json:"effect" nullable:"true"`
	Icon   *string `json:"icon" nullable:"true"`
}

// into is where a row's layerColumns go.
func (l *Layers) into() []any {
	return []any{&l.Band, &l.Effect, &l.Icon, &l.EffectOverflow, &l.IDs.Band, &l.IDs.Effect, &l.IDs.Icon, &l.Hashes.Band, &l.Hashes.Effect, &l.Hashes.Icon}
}

// layerColumns reads a row's layers as the API names them, and each part's hash. The row is
// `alias` (t a title, r a request, p a preset) and its parts are joined by layerJoins.
func layerColumns(alias string) string {
	return fmt.Sprintf(`'band/'||%[1]sb.name,'effect/'||%[1]se.name,'icon/'||%[1]si.name,%[1]s.effect_overflow,%[1]s.band_id,%[1]s.effect_id,%[1]s.icon_id,%[1]sb.hash,%[1]se.hash,%[1]si.hash`, alias)
}

// layerJoins joins the parts of the row `alias` for layerColumns: its band, and its effect and
// icon where it has them.
func layerJoins(alias string) string {
	return fmt.Sprintf(` JOIN title_items %[1]sb ON %[1]sb.id=%[1]s.band_id LEFT JOIN title_items %[1]se ON %[1]se.id=%[1]s.effect_id LEFT JOIN title_items %[1]si ON %[1]si.id=%[1]s.icon_id`, alias)
}

// wearable is whether every part picked is one a title may be made of: a part there is, of the
// layer it is picked for, cut for a player's plate (the AI plate's have another shape); and the
// style older games draw for the band.
func wearable(ctx context.Context, db queryer, ids LayerIDs) (style string, known bool, err error) {
	var band *string
	var effect, icon bool
	err = db.QueryRow(ctx, `SELECT (SELECT name FROM title_items WHERE id=$1 AND type='band' AND kind='player'),
 $2::int IS NULL OR EXISTS(SELECT 1 FROM title_items WHERE id=$2 AND type='effect' AND kind='player'),
 $3::int IS NULL OR EXISTS(SELECT 1 FROM title_items WHERE id=$3 AND type='icon' AND kind='player')`, ids.Band, ids.Effect, ids.Icon).Scan(&band, &effect, &icon)
	if err != nil || band == nil || !effect || !icon {
		return "", false, err
	}
	return legacyStyle("band/" + *band), true, nil
}

// DanBadge is a player's best result of one 段位 (五級 6 .. 24 達人; 0–5 are not offered). The
// emblem has two layers, like a song's crown: Gold (verdict 4–6) colours the text, Combo picks
// the ring: 0 銀粋, 1 金粋 (full combo), 2 虹粋 (all 良).
type DanBadge struct {
	Index      int       `json:"index" doc:"The 段位's number: 6 (五級) to 24 (達人)."`
	Verdict    int       `json:"verdict" doc:"The best verdict: 1–3 red, 4–6 gold; within each, pass, full combo, all good."`
	Gold       bool      `json:"gold" doc:"Verdict 4–6."`
	Combo      int       `json:"combo" doc:"The emblem's ring: 0 pass, 1 full combo, 2 all good."`
	AchievedAt time.Time `json:"achievedAt"`
}

// The first 段位 the game offers (五級); lower indexes exist in the numbering only.
const danFirst = 6

func (d *DanBadge) tiers() {
	d.Gold = d.Verdict >= 4
	if d.Verdict >= 1 && d.Verdict <= 6 {
		d.Combo = (d.Verdict - 1) % 3
	}
}

// Nameplate is what a player wears, as the game and the websites draw it.
type Nameplate struct {
	UserID     string    `json:"userId"`
	Nickname   string    `json:"nickname" doc:"Empty when the account center was not asked or did not answer."`
	AvatarPath string    `json:"avatarPath" doc:"The avatar's path under the distribution root (see GET /distribution/source); may be empty."`
	Title      *Title    `json:"title" null:"true" doc:"The title chosen, while the player still holds it; null for none."`
	Dan        *DanBadge `json:"dan" null:"true" doc:"The player's highest 段位; null when they have none or hide it."`
	ShowDan    bool      `json:"showDan" doc:"Whether the player shows their 段位 (true until they choose otherwise)."`
}

var titleID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// legacyStyle is the band of the six that game versions released before the layers know (wood,
// teal, wood2, purple, gold, rainbow) nearest a title's own: what such a game draws for it.
func legacyStyle(band string) string {
	for _, style := range []string{"gold", "purple", "rainbow"} {
		if band == "band/lumen-title-"+style {
			return style
		}
	}
	return "wood"
}

// A player keeps at most five private titles, looking any way they like. One that a review made
// public no longer takes a place.
const playerTitleLimit = 5

// titleColumns are a title's columns, read from titlesFrom (or titles t and its parts joined
// another way).
var titleColumns = `t.id,t.name,t.name_translations,t.description,t.obtain,t.style,` + layerColumns("t") + `,t.visibility,t.owner_id`
var titlesFrom = ` FROM titles t` + layerJoins("t")

// written reads the title a statement writes (INSERT, UPDATE or DELETE of titles, without its
// RETURNING), with its parts.
func written(statement string) string {
	return `WITH t AS (` + statement + ` RETURNING *) SELECT ` + titleColumns + ` FROM t` + layerJoins("t")
}

type rowScanner interface{ Scan(...any) error }

func scanTitle(row rowScanner, extra ...any) (Title, error) {
	var t Title
	var translations []byte
	into := append([]any{&t.ID, &t.Name, &translations, &t.Description, &t.Obtain, &t.Style}, t.Layers.into()...)
	err := row.Scan(append(append(into, &t.Visibility, &t.OwnerID), extra...)...)
	t.NameTranslations = translations
	return t, err
}

type queryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// profile looks a player up at the account center: nickname and avatar, and whether the
// account center answered. Without one, only the development user has a name.
func (s *Server) profile(ctx context.Context, id string) (account.PublicProfile, bool, bool) {
	if s.Config.SSO == nil {
		if id == s.Config.DevUserID && id != "" {
			return account.PublicProfile{Nickname: devUser(id).Nickname}, true, true
		}
		return account.PublicProfile{}, false, true
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	found, err := s.Config.SSO.Profiles(ctx, []string{id})
	if err != nil {
		return account.PublicProfile{}, false, false
	}
	p, ok := found[id]
	return p, ok, true
}

// nameplate reads what a player wears: the chosen title while they still hold it, and the
// highest 段位 unless they hide it.
func (s *Server) nameplate(ctx context.Context, db queryer, id string) (Nameplate, error) {
	plate := Nameplate{UserID: id, ShowDan: true}
	var titleID *string
	err := db.QueryRow(ctx, `SELECT title_id,show_dan FROM nameplates WHERE user_id=$1`, id).Scan(&titleID, &plate.ShowDan)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return plate, err
	}
	if titleID != nil {
		t, err := scanTitle(db.QueryRow(ctx, `SELECT `+titleColumns+titlesFrom+` JOIN user_titles u ON u.title_id=t.id AND u.user_id=$2 WHERE t.id=$1`, *titleID, id))
		if err == nil {
			plate.Title = &t
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return plate, err
		}
	}
	if plate.ShowDan {
		var d DanBadge
		err = db.QueryRow(ctx, `SELECT dan,verdict,achieved_at FROM user_dans WHERE user_id=$1 ORDER BY dan DESC LIMIT 1`, id).Scan(&d.Index, &d.Verdict, &d.AchievedAt)
		if err == nil {
			d.tiers()
			plate.Dan = &d
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return plate, err
		}
	}
	return plate, nil
}

// PlayerRef is the path's ID of a player.
type PlayerRef struct {
	ID string `path:"id" doc:"The player's account ID (32 lowercase hexadecimal digits)."`
}

// userNameplate is GET /api/users/{id}/nameplate, public: the game reads it for each
// signed-in seat. Nickname and avatar are empty while the account center does not answer.
func (s *Server) userNameplate(ctx context.Context, in *PlayerRef) (*operations.Answer[Nameplate], error) {
	operations.Header(ctx).Set("Access-Control-Allow-Origin", "*")
	if !account.ValidSubject(in.ID) {
		return nil, errNoUser
	}
	plate, err := s.nameplate(ctx, s.DB, in.ID)
	if err != nil {
		return nil, err
	}
	p, _, _ := s.profile(ctx, in.ID)
	plate.Nickname, plate.AvatarPath = p.Nickname, files.Path(p.AvatarURL)
	return operations.With(plate), nil
}

var errNoUser = web.NewProblem(http.StatusNotFound, "USER_NOT_FOUND", "用户不存在")

type listNameplatesResponse struct {
	Nameplates map[string]Nameplate `json:"nameplates" doc:"Each requested player's ID to their nameplate."`
}

// nameplates is GET /api/nameplates?ids=a,b,…: up to 100 players' titles and 段位 at once,
// for the other OurTaiko websites to draw next to the names they show (their own nicknames; this
// asks the account center nothing). Readable from any website.
func (s *Server) nameplates(ctx context.Context, in *struct {
	IDs string `query:"ids" doc:"Comma-separated account IDs, at most 100 distinct ones; empty entries and repeats are skipped."`
}) (*operations.Answer[listNameplatesResponse], error) {
	operations.Header(ctx).Set("Access-Control-Allow-Origin", "*")
	seen := map[string]bool{}
	plates := map[string]Nameplate{}
	for id := range strings.SplitSeq(in.IDs, ",") {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if !account.ValidSubject(id) || len(seen) > 100 {
			return nil, web.NewProblem(http.StatusBadRequest, "QUERY_INVALID", "需要至多 100 个用户 ID")
		}
		plate, err := s.nameplate(ctx, s.DB, id)
		if err != nil {
			return nil, err
		}
		plates[id] = plate
	}
	return operations.With(listNameplatesResponse{plates}), nil
}

// ProfileUser is the player of a profile and their totals.
type ProfileUser struct {
	ID         string `json:"id"`
	Nickname   string `json:"nickname" doc:"Empty while the account center does not answer."`
	AvatarPath string `json:"avatarPath" doc:"The avatar's path under the distribution root (see GET /distribution/source); may be empty."`
	PlayerTotals
}

type getUserResponse struct {
	Follows           Follows     `json:"follows"`
	User              ProfileUser `json:"user"`
	Nameplate         Nameplate   `json:"nameplate"`
	Sources           []Source    `json:"sources" doc:"The song sources, in display order."`
	ProfilesAvailable bool        `json:"profilesAvailable" doc:"Whether the account center answered."`
	TotalsAvailable   bool        `json:"totalsAvailable" doc:"Whether the totals could be added up; when false they are all zero or null."`
}

// userProfile is GET /api/users/{id}: who the player is, what they did on all sources together,
// their nameplate, who follows them (follows; followed is whether the viewer does) and the
// services shown. 404 when the account center knows no such active user.
// The page outlives its numbers: when they cannot be added up, totalsAvailable says so.
func (s *Server) userProfile(ctx context.Context, in *PlayerRef) (*operations.Answer[getUserResponse], error) {
	id := in.ID
	if !account.ValidSubject(id) || id == account.SystemUserID {
		return nil, errNoUser
	}
	p, found, answered := s.profile(ctx, id)
	if answered && !found && s.Config.SSO != nil {
		return nil, errNoUser
	}
	plate, err := s.nameplate(ctx, s.DB, id)
	if err != nil {
		return nil, err
	}
	plate.Nickname, plate.AvatarPath = p.Nickname, files.Path(p.AvatarURL)
	request := operations.Header(ctx).Get("X-Request-ID")
	limited, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	totals, err := s.playerTotals(limited, id)
	if err != nil {
		log.Printf("request=%s player totals: %v", request, err)
		totals = PlayerTotals{}
	}
	// Who follows them, and whether the viewer does. The page is whole without it.
	follows, followsErr := s.follows(limited, id, s.viewer(ctx))
	if followsErr != nil {
		log.Printf("request=%s follows: %v", request, followsErr)
	}
	return operations.With(getUserResponse{
		Follows:           follows,
		User:              ProfileUser{id, p.Nickname, files.Path(p.AvatarURL), totals},
		Nameplate:         plate,
		Sources:           s.sourcesAt(ctx),
		ProfilesAvailable: answered,
		TotalsAvailable:   err == nil,
	}), nil
}

// ListedTitle is a title in a list of titles: with how many players hold it, its maker's
// nickname as the site keeps it (empty without a maker, or one never seen), and whether a review
// of it is pending.
type ListedTitle struct {
	Title
	Holders   int    `json:"holders" doc:"How many players hold it."`
	OwnerName string `json:"ownerName" doc:"Its maker's nickname as the site keeps it; empty without a maker, or one never seen."`
	Pending   bool   `json:"pending" doc:"Whether a review of it is pending."`
}

var listedTitles = `SELECT ` + titleColumns + `,(SELECT count(*) FROM user_titles u WHERE u.title_id=t.id),COALESCE(o.nickname,''),
 EXISTS(SELECT 1 FROM title_reviews r WHERE r.title_id=t.id AND r.status='pending')` + titlesFrom + ` LEFT JOIN users o ON o.id=t.owner_id`

// listTitles reads the titles query gives (listedTitles and what follows it).
func listTitles(ctx context.Context, db queryer, query string, args ...any) ([]ListedTitle, error) {
	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	titles := []ListedTitle{}
	for rows.Next() {
		var t ListedTitle
		if t.Title, err = scanTitle(rows, &t.Holders, &t.OwnerName, &t.Pending); err != nil {
			return nil, err
		}
		titles = append(titles, t)
	}
	return titles, rows.Err()
}

type listTitlesResponse struct {
	Titles     []ListedTitle       `json:"titles" doc:"Every public title."`
	Rules      []rules.Listed      `json:"rules" doc:"Every reward rule (those giving titles and those giving parts of the Don), in the order they were made."`
	Categories map[string][]string `json:"categories" doc:"Each source's ID to its category IDs, which a category rule names."`
}

// titleCatalog is GET /api/titles: every public title, the managers' own first, readable from any
// website; the rules that give titles and parts of the Don by themselves (package rules); and
// each source's category IDs, what a rule of a category names. A private title is not in it: it
// is seen on its maker's nameplate and in their own list (myTitles).
func (s *Server) titleCatalog(ctx context.Context, in *struct{}) (*operations.Answer[listTitlesResponse], error) {
	operations.Header(ctx).Set("Access-Control-Allow-Origin", "*")
	titles, err := listTitles(ctx, s.DB, listedTitles+` WHERE t.visibility='public' ORDER BY t.owner_id IS NOT NULL,t.created_at,t.id`)
	if err != nil {
		return nil, err
	}
	listed, err := s.rules.List(ctx, "")
	if err != nil {
		return nil, err
	}
	return operations.With(listTitlesResponse{titles, listed, s.rules.Categories()}), nil
}

// adminTitles is GET /api/admin/titles: every title there is, private ones too (a private title
// is worn in public, so the managers see them all and may remove one), newest first.
func (s *Server) adminTitles(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.admin(w, r); !ok {
		return
	}
	titles, err := listTitles(r.Context(), s.DB, listedTitles+` ORDER BY t.created_at DESC,t.id`)
	if err != nil {
		internal(w, err)
		return
	}
	web.Respond(w, 200, map[string]any{"titles": titles})
}

type listUserTitlesResponse struct {
	Titles []HeldTitle `json:"titles"`
}

// HeldTitle is a title a player holds and what gave it.
type HeldTitle struct {
	Title       Title     `json:"title"`
	GrantedAt   time.Time `json:"grantedAt"`
	Service     string    "json:\"service\" doc:\"What gave it: `rule` (a reward rule), `admin` (a manager, by hand) or a source's name; empty when no award is recorded (a title the player made).\""
	CourseTitle string    `json:"courseTitle" doc:"The title of the 段位 course that gave it; empty otherwise."`
}

func (s *Server) userTitles(ctx context.Context, in *PlayerRef) (*operations.Answer[listUserTitlesResponse], error) {
	id := in.ID
	if !account.ValidSubject(id) {
		return nil, errNoUser
	}
	rows, err := s.DB.Query(ctx, `SELECT `+titleColumns+`,u.granted_at,COALESCE(a.service,''),COALESCE(a.course_title,'')
 FROM user_titles u JOIN titles t ON t.id=u.title_id`+layerJoins("t")+` LEFT JOIN awards a ON a.id=u.award_id
 WHERE u.user_id=$1 ORDER BY u.granted_at DESC,t.id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	held := []HeldTitle{}
	for rows.Next() {
		var h HeldTitle
		if h.Title, err = scanTitle(rows, &h.GrantedAt, &h.Service, &h.CourseTitle); err != nil {
			return nil, err
		}
		held = append(held, h)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return operations.With(listUserTitlesResponse{held}), nil
}

type listUserDansResponse struct {
	Badges  []DanBadge    `json:"badges" doc:"One badge per 段位 reached, highest first."`
	History []AwardRecord `json:"history" doc:"At most 50 attempts, newest first."`
}

// AwardRecord is one 段位 attempt that asked for awards.
type AwardRecord struct {
	Service     string          "json:\"service\" doc:\"`dans`; of attempts from before the courses were the site's, the source they were made on (`fanmade`, `official`).\""
	CourseTitle string          `json:"courseTitle" doc:"The course's title."`
	Official    bool            "json:\"official\" doc:\"Whether the course was formal (`formal` of a course: in a published formal pack) as the attempt was recorded, so that passing it gave a badge; of attempts from before the packs, whether it was marked official.\""
	Verdict     int             `json:"verdict" doc:"0 failed, 1–3 red, 4–6 gold."`
	Dan         *int            `json:"dan" nullable:"true" doc:"The 段位 the course stands for (formal courses only)."`
	Granted     json.RawMessage "json:\"granted\" values:\"any\" doc:\"What the attempt gave, returned as stored. For a 段位 attempt it is `{dan, titles}`: `dan` is null or `{index, verdict, previous, upgraded}` (the badge after the attempt, the verdict held before or null, and whether the badge went up); `titles` is always an empty array.\""
	CreatedAt   time.Time       `json:"createdAt"`
}

func (s *Server) userDans(ctx context.Context, in *PlayerRef) (*operations.Answer[listUserDansResponse], error) {
	id := in.ID
	if !account.ValidSubject(id) {
		return nil, errNoUser
	}
	badges := []DanBadge{}
	rows, err := s.DB.Query(ctx, `SELECT dan,verdict,achieved_at FROM user_dans WHERE user_id=$1 ORDER BY dan DESC`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var d DanBadge
		if err = rows.Scan(&d.Index, &d.Verdict, &d.AchievedAt); err != nil {
			rows.Close()
			return nil, err
		}
		d.tiers()
		badges = append(badges, d)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	history := []AwardRecord{}
	rows, err = s.DB.Query(ctx, `SELECT service,course_title,official,verdict,dan,granted,created_at FROM awards WHERE user_id=$1 AND service NOT IN ('admin','rule') ORDER BY created_at DESC,id DESC LIMIT 50`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var a AwardRecord
		var granted []byte
		if err = rows.Scan(&a.Service, &a.CourseTitle, &a.Official, &a.Verdict, &a.Dan, &granted, &a.CreatedAt); err != nil {
			return nil, err
		}
		a.Granted = granted
		history = append(history, a)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return operations.With(listUserDansResponse{badges, history}), nil
}

type updateMyNameplateInput struct {
	Body struct {
		TitleID *string `json:"titleId,omitempty" nullable:"true" doc:"A title the player holds; null or absent for none."`
		ShowDan *bool   `json:"showDan" nullable:"false" doc:"Whether the plate shows the player's highest 段位."`
	}
}

// wearNameplate is PUT /api/me/nameplate {titleId: string|null, showDan}: one of the
// player's own titles, or none.
func (s *Server) wearNameplate(ctx context.Context, in *updateMyNameplateInput) (*operations.Answer[Nameplate], error) {
	v, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	body := in.Body
	if body.ShowDan == nil {
		return nil, web.NewProblem(400, "REQUEST_INVALID", "需要 showDan")
	}
	if body.TitleID != nil {
		var held bool
		if err := s.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM user_titles WHERE user_id=$1 AND title_id=$2)`, v.User.ID, *body.TitleID).Scan(&held); err != nil {
			return nil, err
		}
		if !held {
			return nil, web.NewProblem(422, "TITLE_NOT_HELD", "你还没有获得这个称号")
		}
	}
	_, err = s.DB.Exec(ctx, `INSERT INTO nameplates(user_id,title_id,show_dan,updated_at) VALUES($1,$2,$3,now())
 ON CONFLICT(user_id) DO UPDATE SET title_id=EXCLUDED.title_id,show_dan=EXCLUDED.show_dan,updated_at=now()`, v.User.ID, body.TitleID, *body.ShowDan)
	if err != nil {
		return nil, err
	}
	plate, err := s.nameplate(ctx, s.DB, v.User.ID)
	if err != nil {
		return nil, err
	}
	plate.Nickname, plate.AvatarPath = v.User.Nickname, files.Path(v.User.AvatarURL)
	return operations.With(plate), nil
}

// TitleBody is a title as the website sends it.
type TitleBody struct {
	Name             string            `json:"name" maxLength:"40" doc:"Trimmed; 1 to 40 characters."`
	NameTranslations map[string]string "json:\"nameTranslations,omitempty\" doc:\"The name in other languages; keys `zh-Hans`, `en`, `ja`, `ko` only, each at most 40 characters.\""
	Description      string            `json:"description,omitempty" maxLength:"500"`
	Layers           *LayersInput      `json:"layers"`
}

// TransformSchema names the languages a name may be translated into (huma.SchemaTransformer).
func (TitleBody) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	if t := s.Properties["nameTranslations"]; t != nil {
		t.Properties, t.AdditionalProperties = map[string]*huma.Schema{}, false
		for _, language := range []string{"zh-Hans", "en", "ja", "ko"} {
			t.Properties[language] = &huma.Schema{Type: "string", MaxLength: new(40)}
		}
	}
	return s
}

// LayersInput is the parts a request picks for a title: of Layers only IDs and EffectOverflow
// are read, the rest is accepted (a title's layers as they were answered) and ignored.
type LayersInput struct {
	IDs            LayerIDsInput   `json:"ids"`
	EffectOverflow bool            `json:"effectOverflow,omitempty" doc:"Draw the effect over the whole plate. Ignored (false) without an effect."`
	Band           json.RawMessage `json:"band,omitempty" hidden:"true"`
	Effect         json.RawMessage `json:"effect,omitempty" hidden:"true"`
	Icon           json.RawMessage `json:"icon,omitempty" hidden:"true"`
	Hashes         json.RawMessage `json:"hashes,omitempty" hidden:"true"`
}

// LayerIDsInput is LayerIDs as a request picks them.
type LayerIDsInput struct {
	Band   int  `json:"band" minimum:"1" doc:"A band part cut for a player's plate."`
	Effect *int `json:"effect,omitempty" nullable:"true" doc:"An effect part cut for a player's plate, or none."`
	Icon   *int `json:"icon,omitempty" nullable:"true" doc:"An icon part cut for a player's plate, or none."`
}

// look gives the parts a request picks and whether it says which: a band at least. Whether there
// are such parts is wearable's to say. Without an effect nothing overflows.
func (b *TitleBody) look() (Layers, bool) {
	if b.Layers == nil || b.Layers.IDs.Band <= 0 {
		return Layers{}, false
	}
	ids := LayerIDs(b.Layers.IDs)
	return Layers{IDs: ids, EffectOverflow: b.Layers.EffectOverflow && ids.Effect != nil}, true
}

// wearable answers for parts no title may be made of (TITLE_PART_UNKNOWN); else it gives the
// style older games draw for them.
func (s *Server) wearable(w http.ResponseWriter, r *http.Request, db queryer, l Layers) (string, bool) {
	style, err := wearableStyle(r.Context(), db, l)
	if p, ok := err.(*web.Problem); ok {
		problem(w, p.Status, p.Code, p.Message)
	} else if err != nil {
		internal(w, err)
	}
	return style, err == nil
}

var (
	errTitleInvalid = web.NewProblem(http.StatusUnprocessableEntity, "TITLE_INVALID", "称号信息无效")
	errTitleParts   = web.NewProblem(http.StatusUnprocessableEntity, "TITLE_PART_UNKNOWN", "称号的组件不存在")
	errNoTitle      = web.NewProblem(http.StatusNotFound, "TITLE_NOT_FOUND", "称号不存在")
)

// wearableStyle is wearable as an operation's error.
func wearableStyle(ctx context.Context, db queryer, l Layers) (string, error) {
	style, known, err := wearable(ctx, db, l.IDs)
	if err == nil && !known {
		err = errTitleParts
	}
	return style, err
}

// text checks the name, its translations and the description, and gives the translations as
// stored.
func (b *TitleBody) text() ([]byte, bool) {
	b.Name = strings.TrimSpace(b.Name)
	valid := b.Name != "" && utf8.RuneCountInString(b.Name) <= 40 && utf8.RuneCountInString(b.Description) <= 500
	for language, name := range b.NameTranslations {
		if !map[string]bool{"zh-Hans": true, "en": true, "ja": true, "ko": true}[language] || utf8.RuneCountInString(name) > 40 {
			valid = false
		}
	}
	if b.NameTranslations == nil {
		b.NameTranslations = map[string]string{}
	}
	translations, _ := json.Marshal(b.NameTranslations)
	return translations, valid
}

// The longest of the texts that go with a title's review, in characters: how the title is
// obtained, what its maker asks for, what the manager replies.
const titleNoteLimit = 500

// note is such a text without the space around it, and whether it is short enough.
func note(text string) (string, bool) {
	text = strings.TrimSpace(text)
	return text, utf8.RuneCountInString(text) <= titleNoteLimit
}

// saveTitle is PUT /api/admin/titles/{id} {name, nameTranslations, description, obtain, layers}:
// a title manager makes a title of the site's own (public, without a maker), or changes a public
// title, whoever made it. A private title is its maker's to change: the managers may only remove
// one (deleteTitle).
func (s *Server) saveTitle(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.admin(w, r); !ok {
		return
	}
	id := r.PathValue("id")
	var body struct {
		TitleBody
		Obtain string `json:"obtain"`
	}
	if !decode(w, r, &body) {
		return
	}
	translations, valid := body.text()
	layers, looks := body.look()
	obtain, fits := note(body.Obtain)
	if !valid || !looks || !fits || !titleID.MatchString(id) {
		problem(w, 422, "TITLE_INVALID", "称号信息无效")
		return
	}
	style, ok := s.wearable(w, r, s.DB, layers)
	if !ok {
		return
	}
	t, err := scanTitle(s.DB.QueryRow(r.Context(), written(`INSERT INTO titles AS t(id,name,name_translations,description,obtain,style,band_id,effect_id,icon_id,effect_overflow,visibility) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'public')
 ON CONFLICT(id) DO UPDATE SET name=EXCLUDED.name,name_translations=EXCLUDED.name_translations,description=EXCLUDED.description,obtain=EXCLUDED.obtain,
 style=EXCLUDED.style,band_id=EXCLUDED.band_id,effect_id=EXCLUDED.effect_id,icon_id=EXCLUDED.icon_id,effect_overflow=EXCLUDED.effect_overflow
 WHERE t.visibility='public'`), id, body.Name, translations, body.Description, obtain, style, layers.IDs.Band, layers.IDs.Effect, layers.IDs.Icon, layers.EffectOverflow))
	if errors.Is(err, pgx.ErrNoRows) {
		problem(w, 409, "TITLE_PRIVATE", "私有称号只有它的创建者可以修改")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	web.Respond(w, 200, t)
}

// deleteTitle is DELETE /api/admin/titles/{id}: a title manager removes a title, private or
// public. The players who hold it lose it, a nameplate wearing it wears none, and its maker, if
// it is another player's, is told in 称号中心.
func (s *Server) deleteTitle(w http.ResponseWriter, r *http.Request) {
	v, ok := s.admin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback(ctx)
	t, err := scanTitle(tx.QueryRow(ctx, written(`DELETE FROM titles t WHERE t.id=$1`), r.PathValue("id")))
	if errors.Is(err, pgx.ErrNoRows) {
		problem(w, 404, "TITLE_NOT_FOUND", "称号不存在")
		return
	}
	if err == nil && t.OwnerID != nil && *t.OwnerID != v.User.ID {
		err = tellOfTitle(ctx, tx, []string{*t.OwnerID}, "title_removed", map[string]any{"title": t})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		internal(w, err)
		return
	}
	web.Respond(w, 200, map[string]bool{"ok": true})
}

type createMyTitleInput struct {
	Body TitleBody
}

// createOwnTitle is POST /api/me/titles {name, nameTranslations, description, layers}: the
// player makes a title. It is private and they hold it at once. Its id is made here.
func (s *Server) createOwnTitle(ctx context.Context, in *createMyTitleInput) (*operations.Answer[Title], error) {
	v, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	body := in.Body
	translations, valid := body.text()
	layers, looks := body.look()
	if !valid || !looks {
		return nil, errTitleInvalid
	}
	style, err := wearableStyle(ctx, s.DB, layers)
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	// A player's titles one at a time, so two requests cannot both take the last place.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('titles:'||$1,0))`, v.User.ID); err != nil {
		return nil, err
	}
	var count int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM titles WHERE owner_id=$1 AND visibility='private'`, v.User.ID).Scan(&count); err != nil {
		return nil, err
	}
	if count >= playerTitleLimit {
		return nil, web.NewProblem(409, "TITLE_LIMIT_REACHED", "每人最多 5 个私有称号")
	}
	t, err := scanTitle(tx.QueryRow(ctx, written(`INSERT INTO titles AS t(id,name,name_translations,description,style,band_id,effect_id,icon_id,effect_overflow,visibility,owner_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'private',$10)`), web.NewID(), body.Name, translations, body.Description, style, layers.IDs.Band, layers.IDs.Effect, layers.IDs.Icon, layers.EffectOverflow, v.User.ID))
	if err == nil {
		_, err = tx.Exec(ctx, `INSERT INTO user_titles(user_id,title_id) VALUES($1,$2)`, v.User.ID, t.ID)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return nil, err
	}
	return operations.With(t), nil
}

// lockOwnTitle reads the title id that maker made in order to change it, holding its row so that
// a change and a request for its review take turns. pending is whether a review of it is pending.
// pgx.ErrNoRows: the player made no such title.
func lockOwnTitle(ctx context.Context, tx pgx.Tx, id, maker string) (t Title, pending bool, err error) {
	if t, err = scanTitle(tx.QueryRow(ctx, `SELECT `+titleColumns+titlesFrom+` WHERE t.id=$1 AND t.owner_id=$2 FOR UPDATE OF t`, id, maker)); err != nil {
		return t, false, err
	}
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM title_reviews WHERE title_id=$1 AND status='pending')`, id).Scan(&pending)
	return t, pending, err
}

// TitleRef is the path's ID of a title.
type TitleRef struct {
	ID string `path:"id" doc:"The title's ID."`
}

type updateMyTitleInput struct {
	TitleRef
	Body TitleBody
}

// saveOwnTitle is PUT /api/me/titles/{id}, with the body of createOwnTitle: the maker changes a
// private title, as often as they like, but not while a review of it is pending. A public one
// changes by a review of the change (requestReview).
func (s *Server) saveOwnTitle(ctx context.Context, in *updateMyTitleInput) (*operations.Answer[Title], error) {
	v, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	body := in.Body
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	t, pending, err := lockOwnTitle(ctx, tx, in.ID, v.User.ID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, errNoTitle
	case err != nil:
		return nil, err
	case t.Visibility == public:
		return nil, web.NewProblem(409, "TITLE_PUBLIC", "公开称号要提交更改申请，由称号管理员审核")
	case pending:
		return nil, web.NewProblem(409, "TITLE_REVIEW_PENDING", "称号正在审核，撤回申请后才能修改")
	}
	translations, valid := body.text()
	layers, looks := body.look()
	if !valid || !looks {
		return nil, errTitleInvalid
	}
	style, err := wearableStyle(ctx, tx, layers)
	if err != nil {
		return nil, err
	}
	t, err = scanTitle(tx.QueryRow(ctx, written(`UPDATE titles t SET name=$2,name_translations=$3,description=$4,style=$5,band_id=$6,effect_id=$7,icon_id=$8,effect_overflow=$9 WHERE t.id=$1`),
		t.ID, body.Name, translations, body.Description, style, layers.IDs.Band, layers.IDs.Effect, layers.IDs.Icon, layers.EffectOverflow))
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return nil, err
	}
	return operations.With(t), nil
}

// deleteOwnTitle is DELETE /api/me/titles/{id}: the maker removes a private title, and with it
// a pending request for its review. A public title, which other players may hold, only a title
// manager removes.
func (s *Server) deleteOwnTitle(ctx context.Context, in *TitleRef) (*operations.Answer[operations.OK], error) {
	v, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	tag, err := s.DB.Exec(ctx, `DELETE FROM titles WHERE id=$1 AND owner_id=$2 AND visibility='private'`, in.ID, v.User.ID)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		var made bool
		if err = s.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM titles WHERE id=$1 AND owner_id=$2)`, in.ID, v.User.ID).Scan(&made); err != nil {
			return nil, err
		}
		if made {
			return nil, web.NewProblem(403, "TITLE_PUBLIC", "公开称号只有称号管理员可以删除")
		}
		return nil, errNoTitle
	}
	return operations.Done()
}

// OwnTitle is a title the player made, with the latest request for its review, if there was one.
type OwnTitle struct {
	ListedTitle
	Review *Review `json:"review" null:"true" doc:"The latest request for its review; null when there never was one."`
}

type listMyTitlesResponse struct {
	Titles []OwnTitle `json:"titles"`
	Limit  int        `json:"limit" doc:"How many private titles a player may keep (5)."`
	Used   int        `json:"used" doc:"How many private titles the player has now."`
}

// myTitles is GET /api/me/titles: the titles the player made, newest first, each with its latest
// review, and how many of their places for private titles are taken (used of limit).
func (s *Server) myTitles(ctx context.Context, in *struct{}) (*operations.Answer[listMyTitlesResponse], error) {
	v, err := s.user(ctx, false)
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	listed, err := listTitles(ctx, tx, listedTitles+` WHERE t.owner_id=$1 ORDER BY t.created_at DESC,t.id`, v.User.ID)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (r.title_id) `+reviewColumns+` FROM title_reviews r`+layerJoins("r")+` WHERE r.user_id=$1 ORDER BY r.title_id,r.created_at DESC,r.id`, v.User.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	latest := map[string]*Review{}
	for rows.Next() {
		review, err := scanReview(rows)
		if err != nil {
			return nil, err
		}
		latest[review.TitleID] = &review
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	titles, used := []OwnTitle{}, 0
	for _, t := range listed {
		if t.Visibility == private {
			used++
		}
		titles = append(titles, OwnTitle{ListedTitle: t, Review: latest[t.ID]})
	}
	return operations.With(listMyTitlesResponse{titles, playerTitleLimit, used}), nil
}

type grantBody struct {
	UserID  string `json:"userId"`
	TitleID string `json:"titleId"`
}

// grantTitle is POST /api/admin/grants {userId, titleId}: a title manager gives a public title
// by hand (events, tests). It is recorded as an award of the service "admin".
func (s *Server) grantTitle(w http.ResponseWriter, r *http.Request) {
	v, ok := s.admin(w, r)
	if !ok {
		return
	}
	var body grantBody
	if !decode(w, r, &body) {
		return
	}
	// A grant of its own (package grants).
	_, _, _, err := s.grants.Give(r.Context(), v.User.ID, []grants.Item{{Kind: grants.KindTitle, TitleID: body.TitleID}},
		grants.Audience{Kind: grants.Players, Players: []string{body.UserID}}, true, "")
	if err != nil {
		s.grantFailed(w, err)
		return
	}
	web.Respond(w, 200, map[string]bool{"ok": true})
}

func (s *Server) revokeTitle(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.admin(w, r); !ok {
		return
	}
	var body grantBody
	if !decode(w, r, &body) {
		return
	}
	tag, err := s.DB.Exec(r.Context(), `DELETE FROM user_titles WHERE user_id=$1 AND title_id=$2`, body.UserID, body.TitleID)
	if err != nil {
		internal(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		problem(w, 404, "GRANT_NOT_FOUND", "该用户没有这个称号")
		return
	}
	web.Respond(w, 200, map[string]bool{"ok": true})
}

func init() {
	operations.Named(rules.Listed{}, "RewardRule")
	operations.Named(rules.Chart{}, "RewardRuleChart")
	operations.Named(rules.Dan{}, "RewardRuleDan")
	operations.Describe(rules.Listed{}, "A rule that gives an item (a title or a part of the Don) by itself, once, to each player who meets its conditions. Which fields are set depends on `kind`; the others are null.")
	operations.Describe(rules.Chart{}, "The chart of a `chart_clear` rule.")
	operations.Describe(rules.Dan{}, "The 段位 course of a `dan_clear` rule. Nobody meets the rule while it is gone or not fixed.")
	operations.Describe(ListedTitle{}, "A title in a list of titles.")
	operations.Describe(HeldTitle{}, "A title a player holds and what gave it.")
	operations.Describe(AwardRecord{}, "One 段位 attempt that asked for awards.")
	operations.Describe(TitleItem{}, "A part titles are made of. Its file is `nameplate/items/<hash>.otanim` under the distribution root (see GET /distribution/source).")
	operations.Describe(TitlePreset{}, "A look a title's maker starts from.")
	operations.Describe(NameplateSet{}, "Everything a nameplate is drawn from.")
}

// titleOperations declares the title catalog, its parts, and the titles and 段位 players hold.
func (s *Server) titleOperations(api huma.API) {
	operations.Register(api, huma.Operation{
		OperationID: "listTitles",
		Method:      http.MethodGet,
		Path:        "/titles",
		Tags:        []string{"Titles"},
		Summary:     "List the public title catalog",
		Description: "Every public title (the title managers' own first, then by creation), the rules that give titles and parts of the Don by themselves, and each source's category IDs, which a category rule names. Private titles are not listed. Readable from any website (`Access-Control-Allow-Origin: *`).",
		Security:    operations.Public,
		Responses:   map[string]*huma.Response{"200": {Description: "The title catalog"}},
	}, s.titleCatalog)
	operations.Register(api, huma.Operation{
		OperationID: "listTitleItems",
		Method:      http.MethodGet,
		Path:        "/title/items",
		Tags:        []string{"Titles"},
		Summary:     "List title parts and presets",
		Description: "Every part a title can be made of (bands, effects, icons) and every preset look a title's maker can start from, each in the order they were added. Readable from any website (`Access-Control-Allow-Origin: *`).",
		Security:    operations.Public,
		Responses:   map[string]*huma.Response{"200": {Description: "The parts and presets"}},
	}, s.titleItems)
	operations.Register(api, huma.Operation{
		OperationID: "listUserTitles",
		Method:      http.MethodGet,
		Path:        "/users/{id}/titles",
		Tags:        []string{"Titles"},
		Summary:     "List the titles a player holds",
		Description: "The titles the player holds, most recently granted first, each with what gave it.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "The held titles"},
			"404": operations.Problem("`USER_NOT_FOUND` (malformed ID)"),
		},
	}, s.userTitles)
	operations.Register(api, huma.Operation{
		OperationID: "listUserDans",
		Method:      http.MethodGet,
		Path:        "/users/{id}/dans",
		Tags:        []string{"Players"},
		Summary:     "List a player's dan badges",
		Description: "The player's best result of each 段位 (highest first) and their latest 50 段位 attempts that asked for awards (newest first).",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "The player's badges and attempt history"},
			"404": operations.Problem("`USER_NOT_FOUND` (malformed ID)"),
		},
	}, s.userDans)
	operations.Register(api, huma.Operation{
		OperationID: "getNameplateSet",
		Method:      http.MethodGet,
		Path:        "/nameplate/set",
		Tags:        []string{"Nameplates"},
		Summary:     "Get the nameplate layout and files",
		Description: "Everything a nameplate is drawn from: the plate's layouts, and where the pictures of the plate and of every title part are. Readable from any website (`Access-Control-Allow-Origin: *`).",
		Security:    operations.Public,
		Responses:   map[string]*huma.Response{"200": {Description: "The nameplate set"}},
	}, s.nameplateSet)
}

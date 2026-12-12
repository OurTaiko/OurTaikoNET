package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5/pgconn"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/donitems"
	"ourtaiko.dev/net/internal/rewards/grants"
	"ourtaiko.dev/net/internal/rewards/rules"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// Which parts of the 3D Don must be owned to be worn, who owns them, and how they are given
// (package donitems); and adding a part to the ones there are (net.don_items).

// worn is what a look puts on: the costume, or the head and the body, and the puchichara, the
// makeup and the background.
func (l DonLook) worn() []donitems.Item {
	items := []donitems.Item{{Part: "puchi", ID: l.Puchi}, {Part: "paint", ID: l.Paint}, {Part: "background", ID: l.Background}}
	if l.Costume {
		return append(items, donitems.Item{Part: "cos", ID: l.Cos})
	}
	return append(items, donitems.Item{Part: "head", ID: l.Head}, donitems.Item{Part: "body", ID: l.Body})
}

// donItemExists says whether the catalog has a part of the Don, for a rule that gives it
// (package rules): a problem to answer when not.
func (s *Server) donItemExists(ctx context.Context, part string, id int) (int, string, string, error) {
	c, err := s.donCatalog(ctx)
	if err != nil {
		return 0, "", "", err
	}
	if _, ok := c.item(part, id); !ok {
		return 404, "DON_ITEM_NOT_FOUND", "没有这件咚酱装扮", nil
	}
	return 0, "", "", nil
}

type listDonItemLocksResponse struct {
	Locked []donitems.Item `json:"locked" doc:"The locked parts, ordered by part and number."`
	Rules  []rules.Listed  "json:\"rules\" doc:\"The rules whose `item` is `don_item`, in the order they were made.\""
}

// donItems is GET /api/don/items, public: the parts that must be owned to be worn and the
// rules that give parts.
func (s *Server) donItems(ctx context.Context, _ *struct{}) (*operations.Answer[listDonItemLocksResponse], error) {
	locked, err := donitems.Locked(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	listed, err := s.rules.List(ctx, rules.ItemDonItem)
	if err != nil {
		return nil, err
	}
	return operations.With(listDonItemLocksResponse{locked, listed}), nil
}

type listMyDonItemsResponse struct {
	Owned []donitems.Owned `json:"owned"`
}

// myDonItems is GET /api/me/don/items: the parts the player owns.
func (s *Server) myDonItems(ctx context.Context, _ *struct{}) (*operations.Answer[listMyDonItemsResponse], error) {
	v, err := s.user(ctx, false)
	if err != nil {
		return nil, err
	}
	owned, err := donitems.Of(ctx, s.DB, v.User.ID)
	if err != nil {
		return nil, err
	}
	return operations.With(listMyDonItemsResponse{owned}), nil
}

// donItemOf is the part a request names by {part} and {id}, when the catalog has it.
func (s *Server) donItemOf(w http.ResponseWriter, r *http.Request) (donitems.Item, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	it := donitems.Item{Part: r.PathValue("part"), ID: id}
	if err != nil || !it.Valid() {
		problem(w, 404, "DON_ITEM_NOT_FOUND", "没有这件咚酱装扮")
		return it, false
	}
	c, err := s.donCatalog(r.Context())
	if err != nil {
		internal(w, err)
		return it, false
	}
	if _, ok := c.item(it.Part, it.ID); !ok {
		problem(w, 404, "DON_ITEM_NOT_FOUND", "没有这件咚酱装扮")
		return it, false
	}
	return it, true
}

var donHash = regexp.MustCompile(`^[0-9a-f]{64}$`)

// A part's file by its content, as a request to add the part gives it.
type donFileBody struct {
	SHA256    string `json:"sha256"`
	Size      int64  `json:"size"`
	Extension string `json:"extension"`
}

// addDonItem is POST /api/admin/don/items {part, id?, name, file: {sha256, size, extension},
// icon?: {sha256, size}}: one more part of the Don. Its files are already in the bucket under
// their hashes (tools/3dchara: items.py names them and writes this request, publish.sh uploads them); nothing is
// uploaded here. Without id the part takes the next number of its kind. 409 DON_ITEM_EXISTS for
// a number taken; what the table's own rules refuse (a kind's extension, a background without
// an icon) is 422 DON_ITEM_INVALID.
func (s *Server) addDonItem(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.admin(w, r); !ok {
		return
	}
	var body struct {
		Part string            `json:"part"`
		ID   *int              `json:"id"`
		Name map[string]string `json:"name"`
		File donFileBody       `json:"file"`
		Icon *donFileBody      `json:"icon"`
	}
	if !decode(w, r, &body) {
		return
	}
	valid := slices.Contains(donitems.Parts, body.Part) && donHash.MatchString(body.File.SHA256) && body.File.Size > 0 &&
		(body.ID == nil || *body.ID >= 0) &&
		(body.Icon == nil || donHash.MatchString(body.Icon.SHA256) && body.Icon.Size > 0 && (body.Icon.Extension == "" || body.Icon.Extension == "png"))
	if !valid {
		problem(w, 422, "DON_ITEM_INVALID", "装扮的种类、文件哈希或大小不对")
		return
	}
	if body.Name == nil {
		body.Name = map[string]string{}
	}
	var iconHash *string
	var iconSize *int64
	if body.Icon != nil {
		iconHash, iconSize = &body.Icon.SHA256, &body.Icon.Size
	}
	// The next number is read and taken in one statement; two requests at once for the same kind
	// would collide on the key, which answers the second as taken.
	var id int
	err := s.DB.QueryRow(r.Context(), `INSERT INTO net.don_items(part,item_id,name_translations,hash,extension,size,icon_hash,icon_size)
 VALUES($1, COALESCE($2::int, (SELECT COALESCE(max(item_id),0)+1 FROM net.don_items WHERE part=$1)), $3,$4,$5,$6,$7,$8)
 RETURNING item_id`, body.Part, body.ID, body.Name, body.File.SHA256, body.File.Extension, body.File.Size, iconHash, iconSize).Scan(&id)
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "23505":
			problem(w, 409, "DON_ITEM_EXISTS", "这个编号已经有装扮了")
			return
		case "23514":
			problem(w, 422, "DON_ITEM_INVALID", "这种装扮不能是这样的文件（"+pg.ConstraintName+"）")
			return
		}
	}
	if err != nil {
		internal(w, err)
		return
	}
	s.forgetDonCatalog()
	c, err := s.donCatalog(r.Context())
	if err != nil {
		internal(w, err)
		return
	}
	item, _ := c.item(body.Part, id)
	web.Respond(w, 201, map[string]any{"part": body.Part, "item": item})
}

// lockDonItem is PUT /api/admin/don/locks/{part}/{id} {locked}: a part must be owned to be
// worn, or is anyone's again. Locking gives it to everyone wearing it: {given} says how many.
func (s *Server) lockDonItem(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.admin(w, r); !ok {
		return
	}
	it, ok := s.donItemOf(w, r)
	if !ok {
		return
	}
	var body struct {
		Locked *bool `json:"locked"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Locked == nil {
		problem(w, 400, "REQUEST_INVALID", "需要 locked")
		return
	}
	if !*body.Locked {
		if err := donitems.Unlock(r.Context(), s.DB, it); err != nil {
			internal(w, err)
			return
		}
		web.Respond(w, 200, map[string]int{"given": 0})
		return
	}
	given, err := donitems.Lock(r.Context(), s.DB, it)
	if err != nil {
		internal(w, err)
		return
	}
	web.Respond(w, 200, map[string]int{"given": given})
}

type donGrantBody struct {
	UserID string `json:"userId"`
	Part   string `json:"part"`
	ID     int    `json:"id"`
}

// grantDonItem is POST /api/admin/don/grants {userId, part, id}: an administrator gives one
// player a part: a grant of its own (package grants). {given} is false when they had it.
func (s *Server) grantDonItem(w http.ResponseWriter, r *http.Request) {
	v, ok := s.admin(w, r)
	if !ok {
		return
	}
	var body donGrantBody
	if !decode(w, r, &body) {
		return
	}
	_, _, given, err := s.grants.Give(r.Context(), v.User.ID, []grants.Item{{Kind: grants.KindDonItem, Part: body.Part, ID: body.ID}},
		grants.Audience{Kind: grants.Players, Players: []string{body.UserID}}, true, "")
	if err != nil {
		s.grantFailed(w, err)
		return
	}
	web.Respond(w, 200, map[string]bool{"given": given[0] == 1})
}

// grantFailed answers a grant of one item to one player that could not be made.
func (s *Server) grantFailed(w http.ResponseWriter, err error) {
	var bad *grants.ErrInvalid
	if !errors.As(err, &bad) {
		internal(w, err)
		return
	}
	status := 422
	if bad.Code == "TITLE_NOT_FOUND" || bad.Code == "DON_ITEM_NOT_FOUND" {
		status = 404
	}
	problem(w, status, bad.Code, bad.Message)
}

// revokeDonItem is DELETE /api/admin/don/grants {userId, part, id}: the part is taken back,
// and off the player if they wear it and it is locked.
func (s *Server) revokeDonItem(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.admin(w, r); !ok {
		return
	}
	var body donGrantBody
	if !decode(w, r, &body) {
		return
	}
	it := donitems.Item{Part: body.Part, ID: body.ID}
	if !account.ValidSubject(body.UserID) || !it.Valid() {
		problem(w, 422, "REQUEST_INVALID", "用户或装扮无效")
		return
	}
	had, err := donitems.Take(r.Context(), s.DB, body.UserID, it)
	if err != nil {
		internal(w, err)
		return
	}
	if !had {
		problem(w, 404, "GRANT_NOT_FOUND", "该用户没有这件装扮")
		return
	}
	web.Respond(w, 200, map[string]bool{"ok": true})
}

// DescribeReward adds to a reward of a Don part (kind don_item) what the catalog says of it, for
// a client that does not read the catalog (the game): its name in each language and the address
// of its picture (the mirror's for a visitor the mirror serves). Other rewards, and a part the
// catalog does not have, are answered as they are.
func (s *Server) DescribeReward(r *http.Request, kind string, data json.RawMessage) json.RawMessage {
	if kind != "don_item" {
		return data
	}
	var fields map[string]any
	var it struct {
		Part   string `json:"part"`
		ItemID int    `json:"itemId"`
	}
	if json.Unmarshal(data, &fields) != nil || json.Unmarshal(data, &it) != nil {
		return data
	}
	c, err := s.donCatalog(r.Context())
	if err != nil {
		return data
	}
	item, ok := c.item(it.Part, it.ItemID)
	if !ok {
		return data
	}
	fields["name"] = item.Name
	picture := item.Icon
	if picture == nil && (it.Part == "puchi" || it.Part == "paint") {
		picture = &item.File
	}
	if picture != nil {
		// The part's icon, a file of the 3D Don's (package files).
		fields["3dCharaPath"] = picture.Path
	}
	described, err := json.Marshal(fields)
	if err != nil {
		return data
	}
	return described
}

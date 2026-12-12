package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/groups"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// Review is a maker's request that the title managers review a title of theirs: to make a
// private one public (publish), or to change a public one (change). It holds the title as asked
// for (for publish, as it was when asked: a title does not change while its review is pending)
// and Request, what the maker tells the managers: how the title should be obtained, or what the
// change is for. A manager approves it, which copies the name, description and look onto the
// title and makes it public, or returns it; either way with a Reply. Its maker may withdraw it
// while it is pending.
type Review struct {
	ID               string          `json:"id"`
	TitleID          string          `json:"titleId"`
	UserID           string          `json:"userId" doc:"The maker who asked."`
	Kind             string          `json:"kind" enum:"publish,change"`
	Name             string          `json:"name" doc:"The title's name as asked for."`
	NameTranslations json.RawMessage `json:"nameTranslations" values:"string"`
	Description      string          `json:"description"`
	Layers           Layers          `json:"layers"`
	Request          string          `json:"request" doc:"What the maker tells the managers."`
	Status           string          `json:"status" enum:"pending,approved,returned,withdrawn"`
	Reply            string          `json:"reply" doc:"The manager's reply; empty until decided."`
	CreatedAt        time.Time       `json:"createdAt"`
	DecidedAt        *time.Time      `json:"decidedAt" nullable:"true" doc:"When it was decided or withdrawn; null while pending."`
}

// reviewColumns are a request's columns, read from title_reviews r with its parts joined
// (layerJoins).
var reviewColumns = `r.id,r.title_id,r.user_id,r.kind,r.name,r.name_translations,r.description,` + layerColumns("r") + `,r.request,r.status,r.reply,r.created_at,r.decided_at`

// into is where a row's reviewColumns go.
func (v *Review) into(translations *[]byte) []any {
	into := append([]any{&v.ID, &v.TitleID, &v.UserID, &v.Kind, &v.Name, translations, &v.Description}, v.Layers.into()...)
	return append(into, &v.Request, &v.Status, &v.Reply, &v.CreatedAt, &v.DecidedAt)
}

// requested reads the request a statement writes (INSERT or UPDATE of title_reviews, without
// its RETURNING), with its parts.
func requested(statement string) string {
	return `WITH r AS (` + statement + ` RETURNING *) SELECT ` + reviewColumns + ` FROM r` + layerJoins("r")
}

func scanReview(row rowScanner, extra ...any) (Review, error) {
	var v Review
	var translations []byte
	err := row.Scan(append(v.into(&translations), extra...)...)
	v.NameTranslations = translations
	return v, err
}

// titleManagers are the players who review titles, without except (who is acting). Without user
// groups (Config.Groups) the site's administrator does it, whom the site cannot name.
func (s *Server) titleManagers(ctx context.Context, db queryer, except string) ([]string, error) {
	if !s.Config.Groups {
		return nil, nil
	}
	members, err := groups.In(ctx, db, groups.TitleManager)
	if err != nil {
		return nil, err
	}
	managers := []string{}
	for _, id := range members {
		if id != except {
			managers = append(managers, id)
		}
	}
	return managers, nil
}

// createMyTitleReviewRequest is what a maker asks the managers: a private title as it is, or a
// public one changed to the title it gives.
type createMyTitleReviewRequest struct {
	TitleBody
	Request string `json:"request" maxLength:"500" doc:"What the maker tells the managers: how the title should be obtained, or what the change is for. Trimmed; 1 to 500 characters."`
}

// TransformSchema says that only the request is always sent (huma.SchemaTransformer).
func (createMyTitleReviewRequest) TransformSchema(r huma.Registry, s *huma.Schema) *huma.Schema {
	s = TitleBody{}.TransformSchema(r, s)
	s.Required = []string{"request"}
	return s
}

type createMyTitleReviewInput struct {
	TitleRef
	Body createMyTitleReviewRequest
}

// ReviewRef is the path's ID of a request for review.
type ReviewRef struct {
	ID string `path:"id" doc:"The review request's ID."`
}

// requestReview is POST /api/me/titles/{id}/reviews: the maker asks for a review of their title.
// Of a private one, {request}: that it be made public as it is. Of a public one, {request, name,
// nameTranslations, description, layers}: that it be changed to this. One request at a time for
// a title. The title managers are told in 称号中心.
func (s *Server) requestReview(ctx context.Context, in *createMyTitleReviewInput) (*operations.Answer[Review], error) {
	v, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	body := in.Body
	request, fits := note(body.Request)
	if !fits || request == "" {
		return nil, web.NewProblem(422, "REVIEW_INVALID", "请填写 1–500 字的申请说明")
	}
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
	case pending:
		return nil, web.NewProblem(409, "TITLE_REVIEW_PENDING", "这个称号已有一份申请在审核中")
	}
	kind, name, translations, description, layers := "publish", t.Name, []byte(t.NameTranslations), t.Description, t.Layers
	if t.Visibility == public {
		var valid, looks bool
		translations, valid = body.text()
		layers, looks = body.look()
		if !valid || !looks {
			return nil, errTitleInvalid
		}
		if _, err = wearableStyle(ctx, tx, layers); err != nil {
			return nil, err
		}
		kind, name, description = "change", body.Name, body.Description
	} else if body.Layers != nil || body.Name != "" || body.Description != "" || len(body.NameTranslations) > 0 {
		return nil, web.NewProblem(422, "REVIEW_INVALID", "私有称号按现在的样子提审；要改先修改称号")
	}
	review, err := scanReview(tx.QueryRow(ctx, requested(`INSERT INTO title_reviews AS r(id,title_id,user_id,kind,name,name_translations,description,band_id,effect_id,icon_id,effect_overflow,request)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`),
		web.NewID(), t.ID, v.User.ID, kind, name, translations, description, layers.IDs.Band, layers.IDs.Effect, layers.IDs.Icon, layers.EffectOverflow, request))
	if err != nil {
		return nil, err
	}
	managers, err := s.titleManagers(ctx, tx, v.User.ID)
	if err == nil {
		err = tellOfTitle(ctx, tx, managers, "review_requested", map[string]any{
			"review": review, "title": t, "userId": v.User.ID, "userName": v.User.Nickname})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return nil, err
	}
	return operations.With(review), nil
}

// withdrawReview is DELETE /api/me/title-reviews/{id}: the maker takes back a request that is
// still pending. Their title can be changed again.
func (s *Server) withdrawReview(ctx context.Context, in *ReviewRef) (*operations.Answer[operations.OK], error) {
	v, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	tag, err := s.DB.Exec(ctx, `UPDATE title_reviews SET status='withdrawn',decided_at=now() WHERE id=$1 AND user_id=$2 AND status='pending'`, in.ID, v.User.ID)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, web.NewProblem(404, "REVIEW_NOT_FOUND", "没有这份待审核的申请")
	}
	return operations.Done()
}

// QueuedReview is a review as the title managers see it: with who asked and who decided, by the
// nicknames the site keeps, and the title as it is now, to compare a change against.
type QueuedReview struct {
	Review
	UserName     string `json:"userName"`
	ReviewerName string `json:"reviewerName"`
	Title        Title  `json:"title"`
}

const reviewPageSize = 20

// listReviews is GET /api/admin/title-reviews?status=pending|decided&page=: the requests waiting
// for a title manager, oldest first, or the ones decided or withdrawn, newest first.
func (s *Server) listReviews(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.admin(w, r); !ok {
		return
	}
	page, ok := answers.Page(w, r)
	if !ok {
		return
	}
	var filter, order string
	switch r.URL.Query().Get("status") {
	case "", "pending":
		filter, order = `r.status='pending'`, `r.created_at,r.id`
	case "decided":
		filter, order = `r.status<>'pending'`, `r.decided_at DESC,r.id`
	default:
		problem(w, 400, "QUERY_INVALID", "status 必须为 pending / decided")
		return
	}
	ctx := r.Context()
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback(ctx)
	var total int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM title_reviews r WHERE `+filter).Scan(&total); err != nil {
		internal(w, err)
		return
	}
	rows, err := tx.Query(ctx, `SELECT `+titleColumns+`,`+reviewColumns+`,COALESCE(u.nickname,''),COALESCE(d.nickname,'')
 FROM title_reviews r`+layerJoins("r")+` JOIN titles t ON t.id=r.title_id`+layerJoins("t")+` LEFT JOIN users u ON u.id=r.user_id LEFT JOIN users d ON d.id=r.reviewer_id
 WHERE `+filter+` ORDER BY `+order+` LIMIT $1 OFFSET $2`, reviewPageSize, (page-1)*reviewPageSize)
	if err != nil {
		internal(w, err)
		return
	}
	defer rows.Close()
	items := []QueuedReview{}
	for rows.Next() {
		var q QueuedReview
		var translations []byte
		if q.Title, err = scanTitle(rows, append(q.Review.into(&translations), &q.UserName, &q.ReviewerName)...); err != nil {
			internal(w, err)
			return
		}
		q.NameTranslations = translations
		items = append(items, q)
	}
	if err = rows.Err(); err != nil {
		internal(w, err)
		return
	}
	web.Respond(w, 200, map[string]any{"items": items, "total": total, "page": page, "pageSize": reviewPageSize})
}

// decideReview is POST /api/admin/title-reviews/{id} {approve, reply, obtain}: a title manager
// approves a pending request or returns it, with a reply to its maker. Approving makes the title
// what was asked for and public, with obtain as the words the catalog gives for how it is
// obtained (the manager's, written from the request); what gives it to players (rules, grants)
// the managers set afterwards. The maker is told in 称号中心.
func (s *Server) decideReview(w http.ResponseWriter, r *http.Request) {
	v, ok := s.admin(w, r)
	if !ok {
		return
	}
	var body struct {
		Approve *bool  `json:"approve"`
		Reply   string `json:"reply"`
		Obtain  string `json:"obtain"`
	}
	if !decode(w, r, &body) {
		return
	}
	reply, replyFits := note(body.Reply)
	obtain, obtainFits := note(body.Obtain)
	if body.Approve == nil || !replyFits || !obtainFits {
		problem(w, 422, "REVIEW_INVALID", "需要 approve，回复和获取方式各至多 500 字")
		return
	}
	ctx := r.Context()
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback(ctx)
	review, err := scanReview(tx.QueryRow(ctx, `SELECT `+reviewColumns+` FROM title_reviews r`+layerJoins("r")+` WHERE r.id=$1 FOR UPDATE OF r`, r.PathValue("id")))
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		problem(w, 404, "REVIEW_NOT_FOUND", "没有这份申请")
		return
	case err != nil:
		internal(w, err)
		return
	case review.Status != "pending":
		problem(w, 409, "REVIEW_DECIDED", "这份申请已经处理过了")
		return
	}
	var t Title
	status, kind := "returned", "review_returned"
	if *body.Approve {
		status, kind = "approved", "review_approved"
		t, err = scanTitle(tx.QueryRow(ctx, written(`UPDATE titles t SET name=$2,name_translations=$3,description=$4,style=$5,band_id=$6,effect_id=$7,icon_id=$8,effect_overflow=$9,visibility='public',obtain=$10
 WHERE t.id=$1`), review.TitleID, review.Name, []byte(review.NameTranslations), review.Description,
			legacyStyle(review.Layers.Band), review.Layers.IDs.Band, review.Layers.IDs.Effect, review.Layers.IDs.Icon, review.Layers.EffectOverflow, obtain))
	} else {
		t, err = scanTitle(tx.QueryRow(ctx, `SELECT `+titleColumns+titlesFrom+` WHERE t.id=$1`, review.TitleID))
	}
	if err == nil {
		review, err = scanReview(tx.QueryRow(ctx, requested(`UPDATE title_reviews r SET status=$2,reviewer_id=$3,reply=$4,decided_at=now() WHERE r.id=$1`),
			review.ID, status, v.User.ID, reply))
	}
	if err == nil && review.UserID != v.User.ID {
		err = tellOfTitle(ctx, tx, []string{review.UserID}, kind, map[string]any{"review": review, "title": t})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		internal(w, err)
		return
	}
	web.Respond(w, 200, map[string]any{"review": review, "title": t})
}

func init() {
	operations.Named(Review{}, "TitleReview")
	operations.Describe(Review{}, "A maker's request that the title managers review a title of theirs: to make a private one public (`publish`), or to change a public one (`change`). It holds the title as asked for. A manager approves it, which copies the name, description and look onto the title and makes it public, or returns it, either way with a reply.")
	operations.Describe(OwnTitle{}, "A title the player made, with the latest request for its review.")
	operations.Describe(TitleNotice{}, "One thing a player is told about titles.")
	operations.Describe(TitleBody{}, "A title as a request gives it.")
	operations.Describe(LayersInput{}, "The parts a request picks for a title. Only `ids` and `effectOverflow` are read; the other fields of `Layers` (`band`, `effect`, `icon`, `hashes`) are accepted and ignored.")
	operations.Describe(LayerIDsInput{}, "The parts picked, by number (a title part's `id`).")
	operations.Describe(createMyTitleReviewRequest{}, "For a private title only `request` may be sent. For a public title the other fields are the title as it should become, with the rules of `TitleBody` (`name` and `layers` required).")
}

// myTitleOperations declares what a player does with the titles they make and wear.
func (s *Server) myTitleOperations(api huma.API) {
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "listMyTitles",
		Method:      http.MethodGet,
		Path:        "/me/titles",
		Tags:        []string{"Titles"},
		Summary:     "List the titles I made",
		Description: "The titles the signed-in player made, newest first, each with the latest request for its review, and how many of their places for private titles are taken.",
		Responses:   map[string]*huma.Response{"200": {Description: "The player's own titles"}},
	}, false), s.myTitles)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:   "createMyTitle",
		Method:        http.MethodPost,
		Path:          "/me/titles",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Titles"},
		Summary:       "Create a private title",
		Description:   "The signed-in player makes a title. It is private, they hold it at once, and its ID is assigned by the server. A player keeps at most five private titles; one that a review made public no longer takes a place.",
		Responses: map[string]*huma.Response{
			"201": {Description: "The title made"},
			"409": operations.Problem("`TITLE_LIMIT_REACHED` (already five private titles)"),
			"422": operations.Problem("`TITLE_INVALID` (name, translations, description or layers invalid), `TITLE_PART_UNKNOWN` (a part picked does not exist, is of another layer, or is not cut for a player's plate)"),
		},
	}, true), s.createOwnTitle)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "updateMyTitle",
		Method:      http.MethodPut,
		Path:        "/me/titles/{id}",
		Tags:        []string{"Titles"},
		Summary:     "Change a private title I made",
		Description: "The maker changes a private title of theirs, as often as they like, but not while a review of it is pending. A public title changes only by a review of the change (`POST /me/titles/{id}/reviews`).",
		Responses: map[string]*huma.Response{
			"200": {Description: "The title as changed"},
			"404": operations.Problem("`TITLE_NOT_FOUND` (no such title made by the caller)"),
			"409": operations.Problem("`TITLE_PUBLIC` (the title is public), `TITLE_REVIEW_PENDING` (a review of it is pending)"),
			"422": operations.Problem("`TITLE_INVALID`, `TITLE_PART_UNKNOWN`"),
		},
	}, true), s.saveOwnTitle)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "deleteMyTitle",
		Method:      http.MethodDelete,
		Path:        "/me/titles/{id}",
		Tags:        []string{"Titles"},
		Summary:     "Delete a private title I made",
		Description: "The maker removes a private title of theirs, and with it a pending request for its review. A public title, which other players may hold, is removed only by a title manager.",
		Responses: map[string]*huma.Response{
			"200": {Description: "Deleted"},
			"403": operations.Problem("`CSRF_INVALID` (the `X-CSRF-Token` header is missing or stale), `TITLE_PUBLIC` (the title is public)"),
			"404": operations.Problem("`TITLE_NOT_FOUND` (no such title made by the caller)"),
		},
	}, true), s.deleteOwnTitle)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:   "createMyTitleReview",
		Method:        http.MethodPost,
		Path:          "/me/titles/{id}/reviews",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Titles"},
		Summary:       "Request a review of my title",
		Description:   "The maker asks the title managers to review a title of theirs. For a private title send only `request`: it asks that the title be made public as it is (kind `publish`). For a public title send `request` with the full new `name`, `nameTranslations`, `description` and `layers`: it asks that the title be changed to this (kind `change`). One pending request at a time for a title. The title managers are notified.",
		Responses: map[string]*huma.Response{
			"201": {Description: "The request made"},
			"404": operations.Problem("`TITLE_NOT_FOUND` (no such title made by the caller)"),
			"409": operations.Problem("`TITLE_REVIEW_PENDING` (the title already has a pending request)"),
			"422": operations.Problem("`REVIEW_INVALID` (`request` empty or over 500 characters, or title fields sent for a private title), `TITLE_INVALID`, `TITLE_PART_UNKNOWN` (the change asked for a public title is invalid)"),
		},
	}, true), s.requestReview)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "withdrawMyTitleReview",
		Method:      http.MethodDelete,
		Path:        "/me/title-reviews/{id}",
		Tags:        []string{"Titles"},
		Summary:     "Withdraw a pending title review",
		Description: "The maker takes back a request for review that is still pending; its status becomes `withdrawn` and the title can be changed again.",
		Responses: map[string]*huma.Response{
			"200": {Description: "Withdrawn"},
			"404": operations.Problem("`REVIEW_NOT_FOUND` (no such pending request of the caller's)"),
		},
	}, true), s.withdrawReview)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "listMyTitleNotices",
		Method:      http.MethodGet,
		Path:        "/me/title-notices",
		Tags:        []string{"Titles"},
		Summary:     "List my title notices",
		Description: "What the signed-in player was told about titles (review requests, decisions, removals), newest first, 30 a page, with how many there are and how many are unread.",
		Responses: map[string]*huma.Response{
			"200": {Description: "One page of notices"},
			"400": operations.Problem("`QUERY_INVALID` (`page` invalid)"),
		},
	}, false), s.titleNotices)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "countMyUnreadTitleNotices",
		Method:      http.MethodGet,
		Path:        "/me/title-notices/unread",
		Tags:        []string{"Titles"},
		Summary:     "Count my unread title notices",
		Description: "How many title notices the signed-in player has not read.",
		Responses:   map[string]*huma.Response{"200": {Description: "The unread count"}},
	}, false), s.unreadTitleNotices)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "readMyTitleNotices",
		Method:      http.MethodPost,
		Path:        "/me/title-notices/read",
		Tags:        []string{"Titles"},
		Summary:     "Mark all my title notices read",
		Description: "Marks every title notice of the signed-in player as read. Takes no body.",
		Responses:   map[string]*huma.Response{"200": {Description: "Marked"}},
	}, true), s.readTitleNotices)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "updateMyNameplate",
		Method:      http.MethodPut,
		Path:        "/me/nameplate",
		Tags:        []string{"Nameplates"},
		Summary:     "Choose what my nameplate wears",
		Description: "The signed-in player wears one of the titles they hold, or none, and shows or hides their 段位.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The nameplate as now worn"},
			"400": operations.Problem("`REQUEST_INVALID` (`showDan` missing)"),
			"422": operations.Problem("`TITLE_NOT_HELD`"),
		},
	}, true), s.wearNameplate)
}

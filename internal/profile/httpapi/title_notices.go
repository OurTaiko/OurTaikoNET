package httpapi

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/web/operations"
)

// TitleNotice is one notice of 称号中心: what a player is told about titles, which the website
// shows as a chat among the player's chats. Kind says what happened and Data is what to show of
// it, as it was then:
//
//   - review_requested, to every title manager: a maker asks for a review. {review, title,
//     userId, userName}: the request, the title as it is, and who asks.
//   - review_approved and review_returned, to the maker: a manager decided their request.
//     {review, title}: the request with the manager's reply, and the title as it is now.
//   - title_removed, to the maker: a manager removed their title. {title}: as it was.
//   - model_review_requested, model_review_approved, model_review_returned and model_removed: the
//     same of a player model (player_models.go), with {model} in place of {title}.
//   - model_updated, to the creator: a manager gave their model another file. {model}: in
//     that version.
//
// Nobody is told of what they did themselves.
type TitleNotice struct {
	ID        int64           `json:"id"`
	Kind      string          "json:\"kind\" enum:\"review_requested,review_approved,review_returned,title_removed,model_review_requested,model_review_approved,model_review_returned,model_removed,model_updated\" doc:\"What happened. `review_requested` (to every title manager): a maker asks for a review. `review_approved`, `review_returned` (to the maker): a manager decided their request. `title_removed` (to the maker): a manager removed their title. `model_…`: the same of a player model. `model_updated` (to its creator): a manager gave their model another file.\""
	Data      json.RawMessage "json:\"data\" values:\"any\" doc:\"What to show, as it was then, depending on `kind`: `review_requested` → `{review: TitleReview, title: Title, userId, userName}`; `review_approved` / `review_returned` → `{review: TitleReview, title: Title}`; `title_removed` → `{title: Title}`; of a player model `{review: PlayerModelReview, model: PlayerModel}` with the same additions, `model_removed` / `model_updated` → `{model: PlayerModel}`. Stored when the notice was written and returned as it is, so older notices may differ in detail.\""
	Read      bool            `json:"read"`
	CreatedAt time.Time       `json:"createdAt"`
}

// tellOfTitle writes a notice for each of users in tx, the transaction of what it tells of.
func tellOfTitle(ctx context.Context, tx pgx.Tx, users []string, kind string, data any) error {
	if len(users) == 0 {
		return nil
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO title_notices(user_id,kind,data) SELECT u,$2,$3 FROM unnest($1::text[]) u`, users, kind, raw)
	return err
}

const titleNoticePageSize = 30

type listMyTitleNoticesResponse struct {
	Items    []TitleNotice `json:"items"`
	Total    int           `json:"total" doc:"All of the player's notices."`
	Unread   int           `json:"unread" doc:"How many of them are unread."`
	Page     int           `json:"page"`
	PageSize int           `json:"pageSize" doc:"Always 30."`
}

type countMyUnreadTitleNoticesResponse struct {
	Count int `json:"count"`
}

// titleNotices is GET /api/me/title-notices?page=: the player's notices, newest first, with how
// many there are and how many are unread.
func (s *Server) titleNotices(ctx context.Context, in *operations.Page) (*operations.Answer[listMyTitleNoticesResponse], error) {
	v, err := s.user(ctx, false)
	if err != nil {
		return nil, err
	}
	page := in.Page
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var total, unread int
	if err = tx.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE read_at IS NULL) FROM title_notices WHERE user_id=$1`, v.User.ID).Scan(&total, &unread); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT id,kind,data,read_at IS NOT NULL,created_at FROM title_notices WHERE user_id=$1 ORDER BY id DESC LIMIT $2 OFFSET $3`,
		v.User.ID, titleNoticePageSize, (page-1)*titleNoticePageSize)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []TitleNotice{}
	for rows.Next() {
		var n TitleNotice
		var data []byte
		if err = rows.Scan(&n.ID, &n.Kind, &data, &n.Read, &n.CreatedAt); err != nil {
			return nil, err
		}
		n.Data = data
		items = append(items, n)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return operations.With(listMyTitleNoticesResponse{items, total, unread, page, titleNoticePageSize}), nil
}

// unreadTitleNotices is GET /api/me/title-notices/unread: how many the player has not read.
func (s *Server) unreadTitleNotices(ctx context.Context, in *struct{}) (*operations.Answer[countMyUnreadTitleNoticesResponse], error) {
	v, err := s.user(ctx, false)
	if err != nil {
		return nil, err
	}
	var count int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM title_notices WHERE user_id=$1 AND read_at IS NULL`, v.User.ID).Scan(&count); err != nil {
		return nil, err
	}
	return operations.With(countMyUnreadTitleNoticesResponse{count}), nil
}

// readTitleNotices is POST /api/me/title-notices/read: the player has seen them all.
func (s *Server) readTitleNotices(ctx context.Context, in *struct{}) (*operations.Answer[operations.OK], error) {
	v, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	if _, err := s.DB.Exec(ctx, `UPDATE title_notices SET read_at=now() WHERE user_id=$1 AND read_at IS NULL`, v.User.ID); err != nil {
		return nil, err
	}
	return operations.Done()
}

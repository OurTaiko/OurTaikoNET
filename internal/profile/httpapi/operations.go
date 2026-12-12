package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/visits"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

func init() {
	operations.Named(visits.Summary{}, "VisitSummary")
	operations.Named(visits.Count{}, "VisitCount")
}

// Operations declares the site's routes that are typed operations (package operations).
// Handler serves them beside the routes registered with HandleFunc, and their part of
// contracts/openapi.yaml is generated from these declarations (internal/apispec).
func (s *Server) Operations(api huma.API) {
	s.playerOperations(api)
	s.titleOperations(api)
	s.myTitleOperations(api)
	s.donOperations(api)
	s.playOperations(api)
	s.chatOperations(api)
	operations.Register(api, huma.Operation{
		OperationID: "listActivity",
		Method:      http.MethodGet,
		Path:        "/activity",
		Tags:        []string{"Site"},
		Summary:     "List recent site activity",
		Description: "What the home page's community list shows, newest first: up to 20 of the latest cleared plays on published charts (one per player and chart difficulty, at most 4 of one player) and up to 10 of the latest published charts, of all sources together. The same for every visitor; refreshed about every 20 seconds.",
		Security:    operations.Public,
		Responses:   map[string]*huma.Response{"200": {Description: "The activity, newest first (at most 30 items)."}},
	}, s.listActivity)
	operations.Register(api, huma.Operation{
		OperationID: "listFeaturedPlaylists",
		Method:      http.MethodGet,
		Path:        "/featured-playlists",
		Tags:        []string{"Site"},
		Summary:     "List featured playlists",
		Description: "The playlists the home page recommends, in the order they are shown, chosen by the site administrator. Only the choice is given here; fetch each playlist from its source (`/sources/{source}/playlists/{playlistId}`).",
		Security:    operations.Public,
		Responses:   map[string]*huma.Response{"200": {Description: "The recommended playlists."}},
	}, s.listFeaturedPlaylists)
	operations.Register(api, huma.Operation{
		OperationID: "listAnnouncements",
		Method:      http.MethodGet,
		Path:        "/announcements",
		Tags:        []string{"Announcements"},
		Summary:     "List announcements",
		Description: "The site's announcements, pinned ones first and then the newest. A page past the end has no items and the true `total`.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "One page of announcements."},
			"400": operations.Problem("`QUERY_INVALID` `page` or `pageSize` out of range"),
		},
	}, s.listAnnouncements)
	operations.Register(api, huma.Operation{
		OperationID: "getAnnouncement",
		Method:      http.MethodGet,
		Path:        "/announcements/{id}",
		Tags:        []string{"Announcements"},
		Summary:     "Get an announcement",
		Description: "One announcement.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "The announcement."},
			"404": operations.Problem("`ANNOUNCEMENT_NOT_FOUND`"),
		},
	}, s.getAnnouncement)
	operations.Register(api, huma.Operation{
		OperationID: "getVisitSummary",
		Method:      http.MethodGet,
		Path:        "/visits",
		Tags:        []string{"Site"},
		Summary:     "Get visit totals",
		Description: "How much the website has been visited: page views and visitors in total and today, by the days of the time zone asked for. Refreshed about every 30 seconds.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "The totals."},
			"400": operations.Problem("`QUERY_INVALID` `tz` is not a known time zone"),
		},
	}, s.getVisitSummary)
}

type listActivityResponse struct {
	Items []Activity `json:"items"`
}

// listActivity is GET /api/activity: what the home page's community list shows. The answer
// is kept for a few seconds and given to everyone who asks meanwhile.
func (s *Server) listActivity(ctx context.Context, _ *struct{}) (*operations.Answer[listActivityResponse], error) {
	s.feedMu.Lock()
	defer s.feedMu.Unlock()
	if s.feed == nil || time.Since(s.feedAt) > activityKept {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		rows := s.recentActivity(ctx)
		// A reader who left mid-way read nothing worth keeping.
		if ctx.Err() != nil && s.feed == nil {
			return operations.With(listActivityResponse{rows}), nil
		}
		if ctx.Err() == nil {
			s.feed, s.feedAt = rows, time.Now()
		}
	}
	return operations.With(listActivityResponse{s.feed}), nil
}

type listFeaturedPlaylistsResponse struct {
	Items []FeaturedPlaylist `json:"items"`
	Max   int                `json:"max" doc:"How many playlists may be featured at most (6)."`
}

// listFeaturedPlaylists is GET /api/featured-playlists: the recommended playlists in the
// order they are shown, and how many there may be.
func (s *Server) listFeaturedPlaylists(ctx context.Context, _ *struct{}) (*operations.Answer[listFeaturedPlaylistsResponse], error) {
	rows, err := s.DB.Query(ctx, `SELECT source,playlist_id,note FROM net.featured_playlists ORDER BY position`)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[FeaturedPlaylist])
	if err != nil {
		return nil, err
	}
	return operations.With(listFeaturedPlaylistsResponse{items, maxFeaturedPlaylists}), nil
}

type listAnnouncementsInput struct {
	operations.Page
	PageSize int `query:"pageSize" minimum:"1" maximum:"50" default:"20"`
}

// listAnnouncements is GET /api/announcements: pinned ones first, then the newest, pageSize
// of them at a time.
func (s *Server) listAnnouncements(ctx context.Context, in *listAnnouncementsInput) (*operations.Answer[AnnouncementPage], error) {
	// One reading of the table, so the count and the page are of the same moment.
	rows, err := s.DB.Query(ctx, `WITH shown AS (SELECT `+announcementColumns+` FROM net.announcements)
 SELECT (SELECT count(*) FROM shown),page.* FROM (SELECT NULL) one
 LEFT JOIN LATERAL (SELECT * FROM shown ORDER BY pinned DESC,published_at DESC,id LIMIT $1 OFFSET $2) page ON true`,
		in.PageSize, (in.Page.Page-1)*in.PageSize)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	page := AnnouncementPage{Items: []Announcement{}, Page: in.Page.Page, PageSize: in.PageSize}
	for rows.Next() {
		// A page past the end is one row of the count alone.
		var (
			id, title, body *string
			pinned          *bool
			publishedAt     *time.Time
			commentCount    *int
		)
		if err = rows.Scan(&page.Total, &id, &title, &body, &pinned, &publishedAt, &commentCount); err != nil {
			return nil, err
		}
		if id != nil {
			page.Items = append(page.Items, Announcement{ID: *id, Title: *title, Body: *body, Pinned: *pinned, PublishedAt: *publishedAt, CommentCount: *commentCount})
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return operations.With(page), nil
}

// getAnnouncement is GET /api/announcements/{id}: that one.
func (s *Server) getAnnouncement(ctx context.Context, in *struct {
	ID string `path:"id"`
}) (*operations.Answer[Announcement], error) {
	rows, _ := s.DB.Query(ctx, `SELECT `+announcementColumns+` FROM net.announcements WHERE id=$1`, in.ID)
	found, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Announcement])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, web.NewProblem(http.StatusNotFound, "ANNOUNCEMENT_NOT_FOUND", "公告不存在")
	}
	if err != nil {
		return nil, err
	}
	return operations.With(found), nil
}

var errVisitZone = web.NewProblem(http.StatusBadRequest, "QUERY_INVALID", "tz 需要是时区名，例如 Asia/Shanghai")

// getVisitSummary is GET /api/visits?tz=Asia/Shanghai: the totals, today and since being of
// that time zone. Kept for visitSummaryKept and given to everyone who asks for that zone
// meanwhile.
func (s *Server) getVisitSummary(ctx context.Context, in *struct {
	TZ string "query:\"tz\" default:\"UTC\" doc:\"IANA time zone name whose days `today` and `since` go by, such as `Asia/Shanghai` (at most 64 characters; `Local` is not accepted). UTC when omitted.\""
}) (*operations.Answer[visits.Summary], error) {
	loc, err := visits.Zone(in.TZ)
	if err != nil {
		return nil, errVisitZone
	}
	s.visitMu.Lock()
	defer s.visitMu.Unlock()
	kept, ok := s.visits[loc.String()]
	if !ok || time.Since(kept.at) > visitSummaryKept {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		summary, err := s.visitStore().Summary(ctx, loc)
		if unknownZone(err) {
			return nil, errVisitZone
		}
		if err != nil {
			return nil, err
		}
		if len(s.visits) >= visitSummaryZones {
			clear(s.visits)
		}
		kept = keptVisits{summary, time.Now()}
		s.visits[loc.String()] = kept
	}
	return operations.With(kept.summary), nil
}

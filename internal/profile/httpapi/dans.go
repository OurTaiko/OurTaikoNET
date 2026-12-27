package httpapi

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/awards"
	"ourtaiko.dev/net/internal/dans"
	"ourtaiko.dev/net/internal/groups"
	"ourtaiko.dev/net/internal/netdb"
	"ourtaiko.dev/net/internal/notices"
	"ourtaiko.dev/net/internal/web/operations"
)

// danService is the awards.service of the 段位 attempts; those of before the courses were the
// site's have their source's name.
const danService = "dans"

// managesDans: the managers of either source manage the 段位 courses, and the site's
// administrator does.
func (u User) managesDans() bool {
	set, _ := groups.Parse(u.Groups)
	return u.SiteAdmin || set&(groups.FanmadeManager|groups.OfficialManager) != 0
}

// newDans is the 段位 courses with who is asking, what an attempt earns and whom a notice
// reaches taken from this part of the site. Whose scores they keep is said by the sources
// (dans.Service.Scores).
func (s *Server) newDans() *dans.Service {
	return &dans.Service{
		DB: s.DB, MixedSources: s.Config.DanMixedSources, Notices: s.notices(), Scores: map[string]dans.Scores{},
		Who: func(r *http.Request, write bool) (dans.Caller, error) {
			v, err := s.signedIn(r, write)
			return dans.Caller{ID: v.User.ID, Manager: v.User.managesDans(), SiteAdmin: v.User.SiteAdmin}, err
		},
		Visitor: s.visitor,
		Nicknames: func(ctx context.Context, ids []string) map[string]string {
			names := map[string]string{}
			for id, p := range s.profiles(ctx, ids) {
				names[id] = p.Nickname
			}
			return names
		},
		Award: func(ctx context.Context, tx pgx.Tx, request awards.Request) (json.RawMessage, error) {
			return s.Grant(ctx, tx, danService, request)
		},
	}
}

// visitor is the signed-in player of a request by the website cookie alone, "" for a guest.
func (s *Server) visitor(r *http.Request) string {
	v, err := s.sessions().Local(r)
	if err != nil {
		return ""
	}
	return v.User.ID
}

// Dans is the 段位 courses, which the sources and the game's routes answer from.
func (s *Server) Dans() *dans.Service { return s.dans }

// notices is the site as a host of notices (package notices): what happens to its 段位 courses
// and under them, kept in net.notifications.
func (s *Server) notices() *notices.Host {
	return &notices.Host{
		DB: s.DB,
		Kinds: []string{
			"comment_reply",   // someone replied to the recipient's comment
			"dan_comment",     // someone commented on the recipient's course
			"dan_upvotes",     // the recipient's course reached an upvote milestone
			"comment_upvotes", // the recipient's comment reached an upvote milestone
			"comment_removed", // a manager removed the recipient's comment
			// a chart of a course in a formal pack the recipient saved changed (sent, and the
			// setting asked, by net.dan_block_changed)
			"dan_chart_changed",
		},
		System: []string{
			"dan_change_result", // a manager decided the recipient's request to change a course
		},
		Subject: "dan_id",
		Shown:   `(n.dan_id IS NULL OR EXISTS(SELECT 1 FROM dan_courses d WHERE d.id=n.dan_id AND ` + netdb.PublishedDan + `))`,
		Joins:   ` LEFT JOIN dan_courses d ON d.id=n.dan_id`,
		Title:   `d.title`,
		Data:    `n.data`,
		User: func(ctx context.Context, write bool) (string, error) {
			return s.Signed(operations.Request(ctx), write)
		},
		Profiles: func(ctx context.Context, ids []string) map[string]notices.Profile {
			shown := map[string]notices.Profile{}
			for id, p := range s.shownProfiles(ctx, ids) {
				shown[id] = notices.Profile(p)
			}
			return shown
		},
	}
}

// RunNotificationPrune drops the site's old notices once a day (notices.Host.RunPrune).
func (s *Server) RunNotificationPrune(ctx context.Context) { s.notices().RunPrune(ctx) }

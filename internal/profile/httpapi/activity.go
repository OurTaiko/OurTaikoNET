package httpapi

import (
	"context"
	"encoding/json"
	"github.com/danielgtaylor/huma/v2"
	"log"
	"ourtaiko.dev/net/internal/files"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/account"
)

// Activity is one thing a player did that the home page tells the others: a play they
// cleared ("score") or a chart they published ("upload"), on either source.
type Activity struct {
	Kind   string         "json:\"kind\" enum:\"score,upload\" doc:\"`score`: a play the player cleared. `upload`: a chart the player published.\""
	At     time.Time      `json:"at" doc:"When the play was submitted or the chart created."`
	Source string         "json:\"source\" doc:\"The song source it happened on (`fanmade`, `official`).\""
	User   ActivityPlayer `json:"user" doc:"Who did it. For an upload, the chart's first owner."`
	Chart  ActivityChart  `json:"chart"`
	// Play is the play of a "score".
	Play *ActivityPlay "json:\"play,omitempty\" doc:\"The play; present only when `kind` is `score`.\""
}

// ActivityPlayer is who did it. Nickname and avatar are empty while the site has no copy of
// them (account, profiles.go).
type ActivityPlayer struct {
	ID         string `json:"id"`
	Nickname   string `json:"nickname" doc:"Empty while the site has no copy of the player's profile."`
	AvatarPath string "json:\"avatarPath\" doc:\"Path under the distribution root (see GET /distribution/source); `\\\"\\\"` for none.\""
}

type ActivityChart struct {
	ID                string          `json:"id" doc:"The chart's ID in its source."`
	Title             string          `json:"title"`
	TitleTranslations json.RawMessage `json:"titleTranslations" doc:"The title in other languages, by language code, as the chart stores it."`
}

// TransformSchema describes titleTranslations, kept as the chart stores it, as the object it
// is (huma.SchemaTransformer).
func (ActivityChart) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	if t := s.Properties["titleTranslations"]; t != nil {
		t.Type, t.AdditionalProperties = "object", true
	}
	return s
}

type ActivityPlay struct {
	ID          string `json:"id" doc:"The score's ID."`
	Course      string `json:"course" doc:"The course played, as the chart's difficulty names it in its source."`
	Side        string `json:"side" doc:"The side of the chart difficulty played, as its source names it."`
	Level       int    `json:"level" doc:"The difficulty's level (stars)."`
	Score       int64  `json:"score"`
	ClearStatus int    `json:"clearStatus" doc:"The play's clear status as its source gives it; always above 0 here (cleared plays only)."`
	// The chart block played: several plays of one by one player are one row, the latest.
	block int64
}

const (
	activityPlays   = 20
	activityUploads = 10
	// One player's evening of plays is not all the others get to see.
	activityPlaysEach = 4
	// How many of a source's latest plays are read to find activityPlays different ones.
	activityPlaysRead = 100
	// The answer is the same for everyone, and every visit to the home page asks.
	activityKept = 20 * time.Second
)

// sourceActivity reads one source's latest cleared plays and latest published charts, each
// newest first. Songs the official source lists without files are not uploads.
func (s *Server) sourceActivity(ctx context.Context, source Source) ([]Activity, []Activity, error) {
	schema := pgx.Identifier{source.ID}.Sanitize()
	rows, err := s.DB.Query(ctx, `SELECT sc.id,sc.user_id,sc.submitted_at,sc.score,sc.clear_status,sc.difficulty_id,d.course,d.side,d.level,c.id,c.title,c.title_translations
 FROM net.scores sc JOIN `+schema+`.chart_difficulties d ON d.id=sc.difficulty_id JOIN `+schema+`.charts c ON c.id=d.chart_id
 WHERE sc.source=$1 AND sc.clear_status>0 AND c.status='published'
 ORDER BY sc.submitted_at DESC,sc.id DESC LIMIT $2`, source.ID, activityPlaysRead)
	if err != nil {
		return nil, nil, err
	}
	plays := []Activity{}
	seen := map[string]bool{}
	var a Activity
	var p ActivityPlay
	var translations []byte
	if _, err = pgx.ForEachRow(rows, []any{&p.ID, &a.User.ID, &a.At, &p.Score, &p.ClearStatus, &p.block, &p.Course, &p.Side, &p.Level, &a.Chart.ID, &a.Chart.Title, &translations}, func() error {
		key := a.User.ID + "/" + strconv.FormatInt(p.block, 10)
		if seen[key] {
			return nil
		}
		seen[key] = true
		row, play := a, p
		row.Kind, row.Source, row.Play = "score", source.ID, &play
		row.Chart.TitleTranslations = json.RawMessage(translations)
		plays = append(plays, row)
		return nil
	}); err != nil {
		return nil, nil, err
	}
	rows, err = s.DB.Query(ctx, `SELECT c.id,c.owner_ids[1],c.published_at,c.title,c.title_translations FROM `+schema+`.charts c
 WHERE c.status='published' AND c.tja_file IS NOT NULL ORDER BY c.published_at DESC,c.id DESC LIMIT $1`, activityUploads)
	if err != nil {
		return nil, nil, err
	}
	uploads := []Activity{}
	a = Activity{}
	if _, err = pgx.ForEachRow(rows, []any{&a.Chart.ID, &a.User.ID, &a.At, &a.Chart.Title, &translations}, func() error {
		row := a
		row.Kind, row.Source = "upload", source.ID
		row.Chart.TitleTranslations = json.RawMessage(translations)
		uploads = append(uploads, row)
		return nil
	}); err != nil {
		return nil, nil, err
	}
	return plays, uploads, nil
}

// newestFirst sorts the rows by when they happened and keeps the first n.
func newestFirst(rows []Activity, n int) []Activity {
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].At.After(rows[j].At) })
	return rows[:min(n, len(rows))]
}

// recentActivity is the site's latest activity, newest first: the 20 latest cleared plays
// (one per player and chart block, four of a player at most) and the 10 latest uploads of
// all sources together. A source that cannot be read is left out.
func (s *Server) recentActivity(ctx context.Context) []Activity {
	plays, uploads := []Activity{}, []Activity{}
	for _, source := range s.Config.Sources {
		p, u, err := s.sourceActivity(ctx, source)
		if err != nil {
			log.Printf("activity on %s: %v", source.ID, err)
			continue
		}
		plays, uploads = append(plays, p...), append(uploads, u...)
	}
	shown, each := []Activity{}, map[string]int{}
	for _, play := range newestFirst(plays, len(plays)) {
		if each[play.User.ID] < activityPlaysEach && len(shown) < activityPlays {
			each[play.User.ID]++
			shown = append(shown, play)
		}
	}
	rows := newestFirst(append(shown, newestFirst(uploads, activityUploads)...), activityPlays+activityUploads)
	ids, seen := []string{}, map[string]bool{}
	for _, row := range rows {
		if !seen[row.User.ID] {
			seen[row.User.ID] = true
			ids = append(ids, row.User.ID)
		}
	}
	names := s.profiles(ctx, ids)
	for i := range rows {
		p := names[rows[i].User.ID]
		rows[i].User.Nickname, rows[i].User.AvatarPath = p.Nickname, files.Path(p.AvatarURL)
	}
	return rows
}

// profiles is what the site shows of each player: the copy it keeps of their nickname and
// avatar. A player it has nothing of is left out; so is everyone while it cannot be read.
// Without an account center only the development user has a name.
func (s *Server) profiles(ctx context.Context, ids []string) map[string]account.PublicProfile {
	if len(ids) == 0 {
		return nil
	}
	if s.Config.SSO == nil {
		names := map[string]account.PublicProfile{}
		for _, id := range ids {
			if id == s.Config.DevUserID {
				names[id] = account.PublicProfile{Nickname: devUser(id).Nickname}
			}
		}
		return names
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	names, err := s.Config.SSO.Profiles(ctx, ids)
	if err != nil {
		log.Printf("activity: players' names: %v", err)
		return nil
	}
	return names
}

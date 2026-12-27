// Package dans is 段位道場: courses of one to three chart blocks played in a row against pass
// conditions, in the format of OurTaikoPlay's .otdan.json (OurTaikoLogs DanDojo.md), and the
// packs they are shown in.
//
// A course belongs to no song source; each of its songs does, and one course may take songs of
// both (Service.MixedSources). A player makes and edits their own; the managers of either
// source edit anyone's. A fixed course's songs and conditions change only by an approved request
// (changes.go).
//
// A pack is a set of courses in an order (packs.go). A formal pack locks its courses, published
// or not: only the site's administrator changes them. Once it is published they are formal:
// passing one gives the badge of the 段位 it stands for (attempts.go). What else passing a course
// gives is given by rule (package rewards/rules), and only of a fixed course.
//
// The website and the game use it at the site's own routes (operations.go). Released games ask
// each source by itself: internal/songs/httpapi keeps those routes and answers them from here.
package dans

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"ourtaiko.dev/net/internal/awards"
	"ourtaiko.dev/net/internal/comments"
	"ourtaiko.dev/net/internal/netdb"
	"ourtaiko.dev/net/internal/notices"
	"ourtaiko.dev/net/internal/web"
)

// Service keeps the courses and packs. Its pool's search_path is net.
type Service struct {
	DB *pgxpool.Pool
	// MixedSources lets a course take songs of both sources (DAN_MIXED_SOURCES): released
	// games before the packs can only play a course of one.
	MixedSources bool
	// Who is the verified signed-in player of a request, CSRF checked for a write; its error is
	// the 401 or 403 to answer when there is none.
	Who func(r *http.Request, write bool) (Caller, error)
	// Visitor is the signed-in player by the website cookie alone, "" for a guest: only for
	// showing them what is theirs.
	Visitor func(r *http.Request) string
	// Nicknames are the public names of the given players; one it does not know is left out.
	Nicknames func(ctx context.Context, ids []string) map[string]string
	// Notices tells players of the site's own things.
	Notices *notices.Host
	// Award records what an attempt earns in the attempt's own transaction. A
	// *awards.Rejection means the attempt will never be taken and leaves the transaction
	// usable; any other error fails the request.
	Award func(ctx context.Context, tx pgx.Tx, request awards.Request) (json.RawMessage, error)
	// Scores keep the scores that come with an attempt, by song source.
	Scores map[string]Scores
}

// Caller is a signed-in player and what they may do with the courses.
type Caller struct {
	ID string
	// Manager manages the courses of others and the packs that are not formal: a manager of
	// either source, or the site's administrator.
	Manager bool
	// SiteAdmin alone manages formal packs and changes the courses in them.
	SiteAdmin bool
}

// Course is a 段位 course as the website and the game read it.
type Course struct {
	Format    int               `json:"format" const:"1" doc:"Version of the course format."`
	ID        string            `json:"id" pattern:"^[0-9a-f]{32}$"`
	Title     map[string]string "json:\"title\" doc:\"The course's name by language (`ja`, `en`, `zh`, `zh_tw`, `ko`); at least one, each at most 40 characters.\""
	Color     int               `json:"color" enum:"0,2,3,4,5,6" doc:"The dan box of the game's skin the course is drawn with."`
	Code      string            `json:"code" pattern:"^[A-Z0-9]{6}$" doc:"Six capital letters or digits, unique in the site; typed into the game to reach the course."`
	Songs     []Song            `json:"songs" minItems:"1" maxItems:"3" doc:"The songs in play order."`
	Exams     json.RawMessage   `json:"exams" schema:"[]DanExam" minItems:"1" maxItems:"4" doc:"The pass conditions."`
	Rewards   json.RawMessage   `json:"rewards" schema:"DanRewards"`
	OwnerID   string            `json:"ownerId" doc:"The account ID of the course's maker."`
	Owner     string            `json:"owner" doc:"The maker's nickname; empty when the account center could not be asked."`
	CreatedAt time.Time         `json:"createdAt"`
	UpdatedAt time.Time         `json:"updatedAt"`
	// Votes and comments as on songs; MyVote is only filled on the detail page.
	Score        int        "json:\"score\" doc:\"Equal to `upvotes`.\""
	Upvotes      int        `json:"upvotes"`
	Downvotes    int        `json:"downvotes" doc:"Number of \"何意味\" votes."`
	CommentCount int        `json:"commentCount"`
	MyVote       int        "json:\"myVote\" enum:\"1,0,-1\" doc:\"The viewer's own vote; filled only by `GET /dans/{id}` for a signed-in viewer, 0 elsewhere.\""
	FixedAt      *time.Time `json:"fixedAt" nullable:"true" doc:"When the course was fixed, null when it is not. A fixed course's songs and exams change only by an approved change request, which leaves this time as it is."`
	Packs        []PackRef  `json:"packs" doc:"The published packs the course is in, the latest released first."`
	Formal       bool       "json:\"formal\" doc:\"Whether the course is in a formal pack that is published: passing it gives the badge of `rewards.dan`.\""
	Locked       bool       `json:"locked" doc:"Whether the course is in a formal pack, published or not: nobody but the site's administrator may change anything of it, and its songs go on with their charts as they are changed."`
	Official     bool       "json:\"official\" deprecated:\"true\" doc:\"Equal to `formal`, for clients from before the packs.\""
}

// PackRef names a pack a course is in.
type PackRef struct {
	ID     string            `json:"id"`
	Title  map[string]string `json:"title" doc:"The pack's name by language."`
	Formal bool              `json:"formal"`
}

// SongChart names the block a course song plays: a chart of a source, a course and a side.
type SongChart struct {
	Source string `json:"source" enum:"fanmade,official" doc:"The song source the chart is of."`
	ID     string `json:"id" doc:"The chart's ID; empty when the song is hidden from the viewer."`
	Course string `json:"course" enum:"Easy,Normal,Hard,Oni,Edit" doc:"The difficulty course."`
	Side   string `json:"side" enum:"single,p1,p2" doc:"Which side of the course is played."`
}

// Song is a song of a course: the block the game plays, with what the website shows.
type Song struct {
	Chart    SongChart `json:"chart"`
	Title    string    `json:"title" doc:"The chart's title as it is now; empty when hidden from the viewer or the chart is gone."`
	Subtitle string    "json:\"subtitle\" doc:\"The chart's subtitle; empty as `title` is.\""
	// The chart's names in other languages, as a chart has them; the website picks one.
	TitleTranslations    map[string]string `json:"titleTranslations" doc:"The chart's title in other languages, by language code; empty when hidden from the viewer."`
	SubtitleTranslations map[string]string `json:"subtitleTranslations" doc:"The chart's subtitle in other languages, by language code; empty when hidden from the viewer."`
	Hidden               bool              `json:"hidden" doc:"Whether the maker keeps secret which chart this is. On the website routes a hidden song's chart ID and names are blanked for everyone but the owner and the managers."`
	Level                int               `json:"level" doc:"The block's level now; 0 when the block is gone."`
	Valid                bool              `json:"valid" doc:"False once the block's content changed or went, until the maker picks a block again. In a locked course and in a change request, whether the block exists with content now."`
	Available            bool              "json:\"available\" doc:\"`valid` and the chart published: what the game may challenge.\""
	ChangedAt            *time.Time        "json:\"changedAt\" nullable:\"true\" doc:\"For the site's administrator, on the website: when the block's content last changed or went while the course was locked, until they mark it seen (`POST /dans/{id}/chart-changes/seen`). Null for anyone else, and when there is nothing to look at.\""
}

// Rewards is what a course gives by itself: the 段位 it stands for, whose badge passing it gives
// while the course is formal.
type Rewards struct {
	Dan *int `json:"dan,omitempty"`
}

func (c *Course) dan() *int {
	var r Rewards
	json.Unmarshal(c.Rewards, &r)
	return r.Dan
}

// name is the course's name in the first language it has, for messages and records.
func (c *Course) name() string {
	for _, language := range []string{"ja", "zh", "en", "ko", "zh_tw"} {
		if c.Title[language] != "" {
			return c.Title[language]
		}
	}
	return ""
}

// playable: every song of the course may be challenged.
func (c *Course) playable() bool {
	return len(c.Songs) > 0 && !slices.ContainsFunc(c.Songs, func(s Song) bool { return !s.Available })
}

var (
	errNoDan   = web.NewProblem(http.StatusNotFound, "DAN_NOT_FOUND", "段位不存在")
	errLocked  = web.NewProblem(http.StatusConflict, "DAN_LOCKED", "段位已收入正式段位包，只有站点管理员可以修改")
	danID      = regexp.MustCompile(`^[0-9a-f]{32}$`)
	danPattern = regexp.MustCompile(`^[A-Z0-9]{6}$`)
)

// querier is the pool or a transaction.
type querier interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// songChart joins a row s that names a block (source, chart_id, course, side) to its chart and
// block as they are now: c, all NULL when the chart is gone.
var songChart = func() string {
	var of []string
	for _, source := range netdb.Sources {
		schema := pgx.Identifier{source}.Sanitize()
		of = append(of, `SELECT c.title,c.subtitle,c.title_translations,c.subtitle_translations,`+netdb.PublishedChart+` AS published,b.level,b.content_hash IS NOT NULL AS hashed
  FROM `+schema+`.charts c LEFT JOIN `+schema+`.chart_difficulties b ON b.chart_id=c.id AND b.course=s.course AND b.side=s.side WHERE s.source='`+source+`' AND c.id=s.chart_id`)
	}
	return ` LEFT JOIN LATERAL (` + strings.Join(of, ` UNION ALL `) + `) c ON true`
}()

// songColumns are a song as scanSong reads it, of s and its songChart; valid says whether the
// block is still the one meant.
func songColumns(valid string) string {
	return `s.source,s.chart_id,s.course,s.side,s.hidden,COALESCE(c.title,''),COALESCE(c.subtitle,''),
 COALESCE(c.title_translations,'{}'::jsonb),COALESCE(c.subtitle_translations,'{}'::jsonb),COALESCE(c.level,0),
 ` + valid + `,` + valid + ` AND COALESCE(c.published,false)`
}

func (s *Song) into() []any {
	return []any{&s.Chart.Source, &s.Chart.ID, &s.Chart.Course, &s.Chart.Side, &s.Hidden, &s.Title, &s.Subtitle, &s.TitleTranslations, &s.SubtitleTranslations, &s.Level, &s.Valid, &s.Available}
}

// load reads published courses with their songs as they are now; rest continues the condition on
// dan_courses d and may order them.
func (s *Service) load(ctx context.Context, db querier, rest string, args ...any) ([]Course, error) {
	rows, err := db.Query(ctx, `SELECT d.id,d.owner_id,d.title,d.color,d.exams,d.rewards,d.created_at,d.updated_at,d.code,d.upvotes,d.downvotes,d.comment_count,d.fixed_at,
 dan_is_formal(d.id),dan_is_locked(d.id),
 COALESCE((SELECT jsonb_agg(jsonb_build_object('id',p.id,'title',p.title,'formal',p.formal) ORDER BY p.released_on DESC,p.id)
  FROM dan_pack_courses pc JOIN dan_packs p ON p.id=pc.pack_id WHERE pc.course_id=d.id AND p.published),'[]')
 FROM dan_courses d WHERE `+netdb.PublishedDan+rest, args...)
	if err != nil {
		return nil, err
	}
	courses, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Course, error) {
		c := Course{Format: 1, Songs: []Song{}}
		err := row.Scan(&c.ID, &c.OwnerID, &c.Title, &c.Color, &c.Exams, &c.Rewards, &c.CreatedAt, &c.UpdatedAt, &c.Code, &c.Upvotes, &c.Downvotes, &c.CommentCount, &c.FixedAt,
			&c.Formal, &c.Locked, &c.Packs)
		c.Score, c.Official = c.Upvotes, c.Formal
		return c, err
	})
	if err != nil || len(courses) == 0 {
		return courses, err
	}
	ids, owners, index := make([]string, len(courses)), []string{}, map[string]int{}
	for i, c := range courses {
		ids[i], index[c.ID] = c.ID, i
		if !slices.Contains(owners, c.OwnerID) {
			owners = append(owners, c.OwnerID)
		}
	}
	// A locked course goes on with its charts as they are; any other's song is good only until
	// its block changes.
	rows, err = db.Query(ctx, `SELECT `+songColumns(`CASE WHEN dan_is_locked(s.course_id) THEN COALESCE(c.hashed,false) ELSE s.valid END`)+`,s.course_id,s.changed_at
 FROM dan_course_songs s`+songChart+` WHERE s.course_id=ANY($1) ORDER BY s.course_id,s.position`, ids)
	if err != nil {
		return nil, err
	}
	var course string
	var song Song
	if _, err = pgx.ForEachRow(rows, append(song.into(), &course, &song.ChangedAt), func() error {
		c := &courses[index[course]]
		c.Songs = append(c.Songs, song)
		song = Song{}
		return nil
	}); err != nil {
		return nil, err
	}
	names := s.Nicknames(ctx, owners)
	for i := range courses {
		courses[i].Owner = names[courses[i].OwnerID]
	}
	return courses, nil
}

// one is the published course id; its error is the 404 when there is none.
func (s *Service) one(ctx context.Context, db querier, id string) (Course, error) {
	if !danID.MatchString(id) {
		return Course{}, errNoDan
	}
	courses, err := s.load(ctx, db, ` AND d.id=$1`, id)
	if err == nil && len(courses) == 0 {
		err = errNoDan
	}
	if err != nil {
		return Course{}, err
	}
	return courses[0], nil
}

// ofSource selects the courses whose songs are all of the source $1: what a client that knows
// one source at a time can take.
const ofSource = ` AND NOT EXISTS(SELECT 1 FROM dan_course_songs s WHERE s.course_id=d.id AND s.source<>$1)`

// List is the published courses as r's website shows them: the formal ones first, then the newest.
// With a source, only those whose songs are all of it.
func (s *Service) List(ctx context.Context, r *http.Request, source string) ([]Course, error) {
	where, args := ``, []any{}
	if source != "" {
		where, args = ofSource, []any{source}
	}
	courses, err := s.load(ctx, s.DB, where+` ORDER BY dan_is_formal(d.id) DESC,d.created_at DESC,d.id DESC LIMIT 500`, args...)
	if err == nil {
		err = s.hide(r, courses)
	}
	return courses, err
}

// Get is the published course id as r's website shows it, with the viewer's own vote. With a
// source, a course that has a song of another is not found.
func (s *Service) Get(ctx context.Context, r *http.Request, id, source string) (Course, error) {
	c, err := s.one(ctx, s.DB, id)
	if err == nil && source != "" && !c.all(source) {
		err = errNoDan
	}
	if err != nil {
		return c, err
	}
	shown := []Course{c}
	if err = s.hide(r, shown); err != nil {
		return c, err
	}
	c = shown[0]
	if viewer := s.Visitor(r); viewer != "" {
		err = s.DB.QueryRow(ctx, `SELECT value FROM dan_votes WHERE dan_id=$1 AND user_id=$2`, id, viewer).Scan(&c.MyVote)
		if errors.Is(err, pgx.ErrNoRows) {
			err = nil
		}
	}
	return c, err
}

// all says whether every song of the course is of the source.
func (c *Course) all(source string) bool {
	return !slices.ContainsFunc(c.Songs, func(s Song) bool { return s.Chart.Source != source })
}

// hide blanks which chart each hidden song is (its chart and names) on the website, for
// everyone but the course's maker and the managers, who edit it. The source, course, side and
// level stay: the page shows them in the song's place. The game's routes read courses whole,
// since it plays the hidden songs. When a chart changed is for the site's administrator to see.
// The cookie alone tells the maker; what else the viewer is is asked only when a course of
// someone else has a hidden song, or any has a changed chart.
func (s *Service) hide(r *http.Request, courses []Course) error {
	visitor := s.Visitor(r)
	who, asked := Caller{}, visitor == ""
	ask := func() (err error) {
		if !asked {
			who, err = s.viewer(r)
			asked = true
		}
		return err
	}
	for i := range courses {
		c := &courses[i]
		for j := range c.Songs {
			song := &c.Songs[j]
			if song.ChangedAt != nil {
				if err := ask(); err != nil {
					return err
				}
				if !who.SiteAdmin {
					song.ChangedAt = nil
				}
			}
			if !song.Hidden || (visitor != "" && visitor == c.OwnerID) {
				continue
			}
			if err := ask(); err != nil {
				return err
			}
			if !who.Manager {
				song.Chart.ID, song.Title, song.Subtitle = "", "", ""
				song.TitleTranslations, song.SubtitleTranslations = map[string]string{}, map[string]string{}
			}
		}
	}
	return nil
}

// viewer is who r is from, nobody for a guest.
func (s *Service) viewer(r *http.Request) (Caller, error) {
	who, err := s.Who(r, false)
	var refused *web.Problem
	if errors.As(err, &refused) {
		return Caller{}, nil
	}
	return who, err
}

// forGame is courses as the game reads them: whole, but for what is the administrator's.
func forGame(courses []Course) {
	for i := range courses {
		for j := range courses[i].Songs {
			courses[i].Songs[j].ChangedAt = nil
		}
	}
}

// GameList is what a game from before the packs lists of a source: the formal courses whose
// songs are all of it, whole.
func (s *Service) GameList(ctx context.Context, source string) ([]Course, error) {
	courses, err := s.load(ctx, s.DB, ofSource+` AND dan_is_formal(d.id) ORDER BY d.created_at DESC,d.id DESC LIMIT 500`, source)
	forGame(courses)
	return courses, err
}

// ByCode is the published course a player typed the code of, whole. A course with a song that is
// not available is not found: the game only challenges courses it can play whole. With a source,
// nor is one that has a song of another.
func (s *Service) ByCode(ctx context.Context, code, source string) (Course, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if !danPattern.MatchString(code) {
		return Course{}, errNoDan
	}
	courses, err := s.load(ctx, s.DB, ` AND d.code=$1`, code)
	if err != nil {
		return Course{}, err
	}
	if len(courses) == 0 || !courses[0].playable() || (source != "" && !courses[0].all(source)) {
		return Course{}, errNoDan
	}
	forGame(courses)
	return courses[0], nil
}

// Threads are the comments under a course (package comments), kept with the site's own.
var Threads = comments.Kind{Column: "dan_id", Table: "dan_courses"}

// Thread reads the published course id as what comments hang on; its maker is told of them.
func Thread(ctx context.Context, id string, db comments.RowScanner, lock string) (comments.Thread, error) {
	t := comments.Thread{Kind: Threads}
	if !danID.MatchString(id) {
		return t, errNoDan
	}
	var owner string
	err := db.QueryRow(ctx, `SELECT d.id,d.owner_id,d.comment_count FROM dan_courses d WHERE d.id=$1 AND `+netdb.PublishedDan+` `+lock, id).Scan(&t.ID, &owner, &t.CommentCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, errNoDan
	}
	t.Owners = []string{owner}
	return t, err
}

// vote sets, changes or withdraws (0) who's vote on a course.
func (s *Service) vote(ctx context.Context, who, id string, value int) (comments.VoteResult, error) {
	result := comments.VoteResult{MyVote: value}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return result, err
	}
	defer tx.Rollback(ctx)
	// The lock also serializes the vote with a deletion.
	course, err := Thread(ctx, id, tx, comments.WriteLock)
	if err != nil {
		return result, err
	}
	if err = comments.ApplyVote(ctx, tx, "dan_votes", "dan_id", id, who, value); err != nil {
		return result, err
	}
	if err = tx.QueryRow(ctx, `SELECT upvotes,downvotes FROM dan_courses WHERE id=$1`, id).Scan(&result.Upvotes, &result.Downvotes); err != nil {
		return result, err
	}
	result.Score = result.Upvotes
	// A milestone names no voter; the maker's own vote never notifies them.
	if value == 1 && course.Owners[0] != who {
		if err = s.Notices.NotifyUpvotes(ctx, tx, notices.Notice{Recipient: course.Owners[0], Kind: "dan_upvotes", SubjectID: id}, result.Upvotes); err != nil {
			return result, err
		}
	}
	return result, tx.Commit(ctx)
}

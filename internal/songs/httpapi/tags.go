package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"ourtaiko.dev/net/internal/files"
	"ourtaiko.dev/net/internal/netdb"
	"ourtaiko.dev/net/internal/notices"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// Tags say what a song is beside its categories (migration 0031_tag_votes). The catalog
// (net.tags) is the site's, the same for both sources; each source keeps its players' votes
// (chart_tag_votes). A chart has a tag while at least one vote for it stands. A signed-in player
// adds a tag, takes their own vote back and reports a tag that does not belong; only a manager of
// the source takes a tag off a chart against its voters, by upholding a report, and that is
// remembered (tag_rejections).
//
// A manager's new tag is official at once. A player naming a tag the catalog does not have makes
// a pending one, offered to everyone like the others, which becomes official when
// tagPromotionUsers different players have used it, on whatever charts of either source. A
// pending tag nobody votes for any more is deleted.

const (
	tagPending  = "pending"
	tagOfficial = "official"
	// tagPromotionUsers is how many different players must have used a pending tag for it to
	// become official.
	tagPromotionUsers = 3
	// maxPendingTags is how many pending tags a player may have named at a time.
	maxPendingTags = 20
	// maxTagName is a tag name's length in characters; the table checks the same.
	maxTagName = 24
	// maxTagReason is a report's reason in characters; the table checks the same.
	maxTagReason = 500
)

// tagLanguages are the languages a tag may be named in: the site's. en is the name shown where
// a language has none, and the only one a player's tag has.
var tagLanguages = []string{"en", "zh-Hans", "ja", "ko"}

// Tag is one tag of the catalog with its name in each language it has, and how many published
// charts of this source have it.
type Tag struct {
	ID         string            `json:"id"`
	Names      map[string]string "json:\"names\" doc:\"The tag's name by language (`en`, `zh-Hans`, `ja`, `ko`); a player-made tag has `en` only.\""
	Status     string            `json:"status" enum:"pending,official" doc:"A pending tag was named by a player and becomes official once 3 different players have used it."`
	ChartCount int               `json:"chartCount" doc:"How many published charts of this source have the tag."`
}

// ChartTag is a tag on a chart: how many players voted for it, and whether the viewer did.
type ChartTag struct {
	ID     string            `json:"id"`
	Names  map[string]string `json:"names" doc:"The tag's name by language."`
	Status string            `json:"status" enum:"pending,official"`
	Count  int               `json:"count" doc:"How many players' votes for the tag stand on the chart."`
	Mine   bool              `json:"mine" doc:"Whether the viewer voted for it; false for a visitor."`
}

// tagTables locks the catalog for whoever adds to it or reshapes it, so that names stay apart and
// positions in step. Votes on tags that are there do not take it.
const tagTables = `SELECT pg_advisory_xact_lock(hashtext('net.tags'))`

// votesEverywhere is a subquery of the players whose vote for tag $1 stands, in every source:
// what makes a pending tag official is counted over the whole site.
var votesEverywhere = func() string {
	parts := make([]string, 0, len(netdb.Sources))
	for _, src := range netdb.Sources {
		parts = append(parts, `SELECT user_id FROM `+pgx.Identifier{src, "chart_tag_votes"}.Sanitize()+` WHERE tag_id=$1 AND vote=1`)
	}
	return strings.Join(parts, " UNION ")
}()

// tagList answers GET /tags: the official tags in the catalog's order, then the pending ones,
// oldest first.
func (s *Server) tagList(ctx context.Context, _ *struct{}) (*operations.Answer[listTagsResponse], error) {
	rows, e := s.DB.Query(ctx, `SELECT g.id,g.names,g.status,
 (SELECT count(DISTINCT v.chart_id) FROM chart_tag_votes v JOIN charts c ON c.id=v.chart_id WHERE v.tag_id=g.id AND v.vote=1 AND `+publishedChart+`)
 FROM tags g ORDER BY (g.status='official') DESC,g.position`)
	if e != nil {
		return nil, e
	}
	items, e := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Tag, error) {
		var t Tag
		return t, row.Scan(&t.ID, &t.Names, &t.Status, &t.ChartCount)
	})
	if e != nil {
		return nil, e
	}
	return operations.With(listTagsResponse{items}), nil
}

// tagQuerier is a pool or a transaction.
type tagQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func officialTag(ctx context.Context, db tagQuerier, id string) (bool, error) {
	var known bool
	e := db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tags WHERE id=$1 AND status='official')`, id).Scan(&known)
	return known, e
}

// tagsOf lists the tags on a chart, the most voted first; viewer is who Mine is of, "" for
// nobody.
func tagsOf(ctx context.Context, db tagQuerier, chart, viewer string) ([]ChartTag, error) {
	rows, e := db.Query(ctx, `SELECT g.id,g.names,g.status,count(*),COALESCE(bool_or(v.user_id=$2),false)
 FROM chart_tag_votes v JOIN tags g ON g.id=v.tag_id WHERE v.chart_id=$1 AND v.vote=1
 GROUP BY g.id ORDER BY count(*) DESC,(g.status='official') DESC,g.position`, chart, viewer)
	if e != nil {
		return nil, e
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (ChartTag, error) {
		var t ChartTag
		return t, row.Scan(&t.ID, &t.Names, &t.Status, &t.Count, &t.Mine)
	})
}

// chartTags answers GET /charts/{id}/tags: the chart's tags with their votes, and for a signed-in
// viewer which are theirs, which they have reported, and whether they decide reports.
func (s *Server) chartTags(ctx context.Context, in *ChartRef) (*operations.Answer[listChartTagsResponse], error) {
	subject, e := chartSubject(ctx, in.ID, s.DB, "")
	if e != nil {
		return nil, e
	}
	v, e := s.current(operations.Request(ctx))
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		return nil, e
	}
	signedIn := e == nil
	viewer := ""
	if signedIn {
		viewer = v.User.ID
	}
	tags, e := tagsOf(ctx, s.DB, subject.ID, viewer)
	if e != nil {
		return nil, e
	}
	reported := []string{}
	if signedIn {
		rows, e := s.DB.Query(ctx, `SELECT tag_id FROM chart_tag_reports WHERE chart_id=$1 AND user_id=$2 AND status='pending' ORDER BY tag_id`, subject.ID, viewer)
		if e == nil {
			reported, e = pgx.CollectRows(rows, pgx.RowTo[string])
		}
		if e != nil {
			return nil, e
		}
	}
	return operations.With(listChartTagsResponse{tags, reported, signedIn && v.User.IsAdmin}), nil
}

// tagName cleans a name a tag is to have: no space at either end, 1 to maxTagName characters,
// none of them a control character.
func tagName(raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > maxTagName || strings.ContainsFunc(name, unicode.IsControl) {
		return "", false
	}
	return name, true
}

// tagNamed finds the tag with the name in any of its languages, whatever the case, or the ID;
// official ones first. "" is none.
func tagNamed(ctx context.Context, tx pgx.Tx, name string) (string, error) {
	var id string
	e := tx.QueryRow(ctx, `SELECT g.id FROM tags g WHERE g.id=lower($1) OR EXISTS(SELECT 1 FROM jsonb_each_text(g.names) n WHERE lower(n.value)=lower($1))
 ORDER BY (g.status='official') DESC,g.position LIMIT 1`, name).Scan(&id)
	if errors.Is(e, pgx.ErrNoRows) {
		return "", nil
	}
	return id, e
}

// newTag adds a tag to the catalog's end. The caller holds tagTables.
func newTag(ctx context.Context, tx pgx.Tx, names map[string]string, status, by string) (string, error) {
	id := web.NewID()
	_, e := tx.Exec(ctx, `INSERT INTO tags(id,names,position,status,created_by) SELECT $1,$2,COALESCE(max(position),0)+1,$3,$4 FROM tags`, id, names, status, by)
	return id, e
}

// castVote records that by says the chart has the tag, and makes a pending tag official when
// that is its tagPromotionUsers-th player. A tag a manager took off the chart is refused (the
// answer is false), unless by is a manager, whose vote puts it back. The caller holds the chart's
// row lock.
func castVote(ctx context.Context, tx pgx.Tx, chart, tag string, by User) (bool, error) {
	// The tag's row lock orders this with the other votes that might make it official.
	var status string
	if e := tx.QueryRow(ctx, `SELECT status FROM tags WHERE id=$1 FOR UPDATE`, tag).Scan(&status); e != nil {
		return false, e
	}
	if by.IsAdmin {
		if _, e := tx.Exec(ctx, `DELETE FROM tag_rejections WHERE chart_id=$1 AND tag_id=$2`, chart, tag); e != nil {
			return false, e
		}
	} else {
		var rejected bool
		if e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tag_rejections WHERE chart_id=$1 AND tag_id=$2)`, chart, tag).Scan(&rejected); e != nil || rejected {
			return false, e
		}
	}
	if _, e := tx.Exec(ctx, `INSERT INTO chart_tag_votes(chart_id,tag_id,user_id,vote) VALUES($1,$2,$3,1)
 ON CONFLICT (chart_id,tag_id,user_id) DO UPDATE SET vote=1,updated_at=now() WHERE chart_tag_votes.vote<>1`, chart, tag, by.ID); e != nil {
		return false, e
	}
	if status == tagPending {
		if _, e := tx.Exec(ctx, `UPDATE tags SET status='official' WHERE id=$1 AND (SELECT count(*) FROM (`+votesEverywhere+`) u)>=$2`, tag, tagPromotionUsers); e != nil {
			return false, e
		}
	}
	return true, nil
}

// dropUnusedTag deletes a pending tag no vote stands for any more, anywhere.
func dropUnusedTag(ctx context.Context, tx pgx.Tx, tag string) error {
	_, e := tx.Exec(ctx, `DELETE FROM tags WHERE id=$1 AND status='pending' AND NOT EXISTS(`+votesEverywhere+`)`, tag)
	return e
}

// answerTags commits and answers with the chart's tags as they now are.
func (s *Server) answerTags(ctx context.Context, tx pgx.Tx, chart, viewer string) (*operations.Answer[ChartTagsResponse], error) {
	tags, e := tagsOf(ctx, tx, chart, viewer)
	if e == nil {
		e = tx.Commit(ctx)
	}
	if e != nil {
		return nil, e
	}
	return operations.With(ChartTagsResponse{tags}), nil
}

// ChartTagsResponse is a chart's tags after the caller's vote.
type ChartTagsResponse struct {
	Tags []ChartTag "json:\"tags\" doc:\"The chart's tags, the most voted first, with `mine` for the caller.\""
}

// TagRef is a route's tag: path parameter tag.
type TagRef struct {
	Tag string `path:"tag" doc:"The tag's ID."`
}

// ChartTagRef is a tag on a route's chart.
type ChartTagRef struct {
	ChartRef
	TagRef
}

type voteChartTagInput struct {
	ChartTagRef
	Body struct {
		Vote *int `json:"vote" required:"true" nullable:"false" enum:"1,0"`
	}
}

type addChartTagInput struct {
	ChartRef
	Body struct {
		Name string `json:"name" minLength:"1" maxLength:"24" doc:"The tag's name, trimmed; 1–24 characters, no control characters."`
	}
}

type reportChartTagInput struct {
	ChartTagRef
	Body struct {
		Reason string `json:"reason" required:"false" maxLength:"500" doc:"Optional; trimmed, at most 500 characters."`
	}
}

type decideTagReportInput struct {
	Body struct {
		ChartID string `json:"chartId" pattern:"^[0-9a-f]{32}$" doc:"The chart's ID."`
		Tag     string `json:"tag" doc:"The tag's ID."`
		Uphold  *bool  `json:"uphold" required:"true" nullable:"false" doc:"true upholds the reports; false dismisses them."`
	}
}

type decideTagReportResponse struct {
	ChartID string `json:"chartId"`
	Tag     string `json:"tag" doc:"The tag's ID."`
	Status  string `json:"status" enum:"upheld,dismissed"`
}

type createTagInput struct {
	Body struct {
		Names map[string]string `json:"names" schema:"TagNames"`
	}
}

type updateTagInput struct {
	TagRef
	Body struct {
		Names    map[string]string `json:"names" required:"false" schema:"TagNames"`
		Official *bool             "json:\"official\" required:\"false\" nullable:\"false\" const:\"true\" doc:\"Only `true` is accepted.\""
	}
}

type mergeTagInput struct {
	TagRef
	Body struct {
		Into string `json:"into" doc:"ID of the tag that stays; not the tag in the path."`
	}
}

// voteTag answers PUT /charts/{id}/tags/{tag} {"vote": 1|0}: the viewer says the chart has the
// tag, or takes that back. Nobody's vote but the viewer's own changes.
func (s *Server) voteTag(ctx context.Context, in *voteChartTagInput) (*operations.Answer[ChartTagsResponse], error) {
	v, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	body := in.Body
	if body.Vote == nil || (*body.Vote != 0 && *body.Vote != 1) {
		return nil, web.NewProblem(400, "VOTE_INVALID", "vote 必须为 1 或 0")
	}
	tag := in.Tag
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	subject, err := chartSubject(ctx, in.ID, tx, subjectWriteLock)
	if err != nil {
		return nil, err
	}
	if *body.Vote == 1 {
		var cast bool
		cast, e = castVote(ctx, tx, subject.ID, tag, v.User)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil, web.NewProblem(404, "TAG_NOT_FOUND", "标签不存在")
		}
		if e == nil && !cast {
			return nil, web.NewProblem(409, "TAG_REJECTED", "管理员已认定这首歌不属于这个标签")
		}
	} else {
		if _, e = tx.Exec(ctx, `UPDATE chart_tag_votes SET vote=0,updated_at=now() WHERE chart_id=$1 AND tag_id=$2 AND user_id=$3 AND vote=1`, subject.ID, tag, v.User.ID); e == nil {
			e = dropUnusedTag(ctx, tx, tag)
		}
	}
	if e != nil {
		return nil, e
	}
	return s.answerTags(ctx, tx, subject.ID, v.User.ID)
}

// addTag answers POST /charts/{id}/tags {"name": "…"}: the viewer says the chart has the tag of
// that name. A name no tag has makes one: official from a manager, pending from anyone else.
func (s *Server) addTag(ctx context.Context, in *addChartTagInput) (*operations.Answer[ChartTagsResponse], error) {
	v, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	body := in.Body
	name, ok := tagName(body.Name)
	if !ok {
		return nil, web.NewProblem(422, "TAG_NAME_INVALID", "标签名须为 1–"+strconv.Itoa(maxTagName)+" 个字符")
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	subject, err := chartSubject(ctx, in.ID, tx, subjectWriteLock)
	if err != nil {
		return nil, err
	}
	if _, e = tx.Exec(ctx, tagTables); e != nil {
		return nil, e
	}
	tag, e := tagNamed(ctx, tx, name)
	if e != nil {
		return nil, e
	}
	if tag == "" {
		status := tagOfficial
		if !v.User.IsAdmin {
			status = tagPending
			var pending int
			if e = tx.QueryRow(ctx, `SELECT count(*) FROM tags WHERE status='pending' AND created_by=$1`, v.User.ID).Scan(&pending); e != nil {
				return nil, e
			}
			if pending >= maxPendingTags {
				return nil, web.NewProblem(409, "TAG_LIMIT", "你创建的待定标签已达上限，等它们转正或撤回后再创建")
			}
		}
		if tag, e = newTag(ctx, tx, map[string]string{"en": name}, status, v.User.ID); e != nil {
			return nil, e
		}
	}
	cast, e := castVote(ctx, tx, subject.ID, tag, v.User)
	if e != nil {
		return nil, e
	}
	if !cast {
		return nil, web.NewProblem(409, "TAG_REJECTED", "管理员已认定这首歌不属于这个标签")
	}
	return s.answerTags(ctx, tx, subject.ID, v.User.ID)
}

// reportTag answers POST /charts/{id}/tags/{tag}/reports {"reason": "…"}: the viewer says the tag
// does not belong on the chart. Reporting again while the first waits replaces its reason; a
// report already decided stays as decided.
func (s *Server) reportTag(ctx context.Context, in *reportChartTagInput) (*struct{}, error) {
	v, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	body := in.Body
	reason := strings.TrimSpace(body.Reason)
	if utf8.RuneCountInString(reason) > maxTagReason {
		return nil, web.NewProblem(422, "REASON_TOO_LONG", "理由不能超过 "+strconv.Itoa(maxTagReason)+" 个字符")
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	// The chart's row lock orders the report with a decision on the tag.
	subject, err := chartSubject(ctx, in.ID, tx, subjectWriteLock)
	if err != nil {
		return nil, err
	}
	tag := in.Tag
	var there bool
	if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM chart_tag_votes WHERE chart_id=$1 AND tag_id=$2 AND vote=1)`, subject.ID, tag).Scan(&there); e != nil {
		return nil, e
	}
	if !there {
		return nil, web.NewProblem(404, "TAG_NOT_ON_CHART", "这首歌没有这个标签")
	}
	if _, e = tx.Exec(ctx, `INSERT INTO chart_tag_reports(chart_id,tag_id,user_id,reason) VALUES($1,$2,$3,$4)
 ON CONFLICT (chart_id,tag_id,user_id) DO UPDATE SET reason=excluded.reason WHERE chart_tag_reports.status='pending'`, subject.ID, tag, v.User.ID, reason); e == nil {
		e = tx.Commit(ctx)
	}
	if e != nil {
		return nil, e
	}
	return nil, nil
}

// tagHolder is who a request for a manager's work on tags is from, as an operation's error: 401
// or 403 for anyone but the source's managers.
func (s *Server) tagHolder(r *http.Request, csrf bool) (session, error) {
	v, e := s.signedIn(r, csrf)
	if e == nil && !v.User.IsAdmin {
		e = web.NewProblem(http.StatusForbidden, "FORBIDDEN", "只有曲库管理员可以管理标签")
	}
	return v, e
}

// The states of a report.
const (
	reportPending   = "pending"
	reportUpheld    = "upheld"
	reportDismissed = "dismissed"
)

// ReportedChart is what the queue shows of a chart.
type ReportedChart struct {
	ID                   string            `json:"id"`
	NumberID             int64             `json:"numberId" doc:"The chart's number."`
	Title                string            `json:"title"`
	Subtitle             string            `json:"subtitle"`
	TitleTranslations    map[string]string `json:"titleTranslations" doc:"The title in other languages, by language code."`
	SubtitleTranslations map[string]string `json:"subtitleTranslations" doc:"The subtitle in other languages, by language code."`
	SongCoverPath        string            `json:"songCoverPath,omitempty" doc:"The cover's path under the distribution root, see GET /distribution/source; absent when the chart has no cover."`
	CategoryIDs          []string          `json:"categoryIds" doc:"The chart's categories, as on the chart."`
}

const (
	reportPageSize = 30
	// maxReporters is how many of a group's players the queue names.
	maxReporters = 5
)

// TagReporter is a player who reported a tag, with what they said.
type TagReporter struct {
	notices.NotificationActor
	Reason string `json:"reason" doc:"The reporter's reason; may be empty."`
}

// TagReportGroup is every report of one tag on one chart, as the managers see them.
type TagReportGroup struct {
	Chart     ReportedChart `json:"chart"`
	Tag       Tag           "json:\"tag\" doc:\"The reported tag; its `chartCount` is not filled here (always 0).\""
	Status    string        `json:"status" enum:"pending,upheld,dismissed"`
	Count     int           `json:"count" doc:"Number of reports in the group."`
	Reporters []TagReporter "json:\"reporters\" maxItems:\"5\" doc:\"The first reporters, earliest first; at most 5 even when `count` is higher.\""
	// Votes is how many players' votes for the tag stand on the chart.
	Votes     int                        `json:"votes" doc:"How many players' votes for the tag stand on the chart."`
	FirstAt   time.Time                  `json:"firstAt" doc:"When the earliest report was made."`
	LastAt    time.Time                  `json:"lastAt" doc:"When the latest report was made."`
	DecidedAt *time.Time                 `json:"decidedAt" nullable:"true" doc:"When the group was last decided; null while pending."`
	DecidedBy *notices.NotificationActor `json:"decidedBy" null:"true" doc:"The manager who decided it; null while pending."`
}

type listTagsResponse struct {
	Items []Tag `json:"items"`
}

type listChartTagsResponse struct {
	Tags      []ChartTag `json:"tags"`
	Reported  []string   `json:"reported" doc:"IDs of the tags the viewer has a pending report on; empty for a visitor."`
	CanReview bool       `json:"canReview" doc:"Whether the viewer is a manager of the source, who decides tag reports."`
}

type listTagReportsInput struct {
	Status string `query:"status" enum:"pending,upheld,dismissed" default:"pending" doc:"Which reports to list."`
	operations.Page
}

type listTagReportsResponse struct {
	Items    []TagReportGroup `json:"items"`
	Total    int              `json:"total" doc:"Number of groups in that status."`
	Page     int              `json:"page"`
	PageSize int              `json:"pageSize" const:"30"`
}

// tagReports answers GET /tag-reports?status=pending|upheld|dismissed&page=n, for the source's
// managers: the reports grouped by chart and tag, waiting ones oldest first, decided ones most
// recently decided first.
func (s *Server) tagReports(ctx context.Context, in *listTagReportsInput) (*operations.Answer[listTagReportsResponse], error) {
	if _, e := s.tagHolder(operations.Request(ctx), false); e != nil {
		return nil, e
	}
	status, page := in.Status, in.Page.Page
	ordering := `min(p.created_at),p.chart_id,g.id`
	if status != reportPending {
		ordering = `max(p.decided_at) DESC,p.chart_id,g.id`
	}
	from := ` FROM chart_tag_reports p JOIN charts c ON c.id=p.chart_id JOIN tags g ON g.id=p.tag_id WHERE p.status=$1 AND ` + publishedChart
	var total int
	if e := s.DB.QueryRow(ctx, `SELECT count(*) FROM (SELECT 1`+from+` GROUP BY p.chart_id,p.tag_id) x`, status).Scan(&total); e != nil {
		return nil, e
	}
	// The decider of a group is whoever decided its latest decided report that names one.
	rows, e := s.DB.Query(ctx, `SELECT p.chart_id,g.id,g.names,g.status,count(*),min(p.created_at),max(p.created_at),
 (array_agg(p.user_id ORDER BY p.created_at))[1:`+strconv.Itoa(maxReporters)+`],(array_agg(p.reason ORDER BY p.created_at))[1:`+strconv.Itoa(maxReporters)+`],
 max(p.decided_at),(array_agg(p.decided_by ORDER BY p.decided_at DESC) FILTER (WHERE p.decided_by IS NOT NULL))[1],
 (SELECT count(*) FROM chart_tag_votes v WHERE v.chart_id=p.chart_id AND v.tag_id=g.id AND v.vote=1)`+
		from+` GROUP BY p.chart_id,g.id ORDER BY `+ordering+` LIMIT $2 OFFSET $3`, status, reportPageSize, (page-1)*reportPageSize)
	if e != nil {
		return nil, e
	}
	type row struct {
		group     TagReportGroup
		chart     string
		reporters []string
		reasons   []string
		decider   *string
	}
	found, e := pgx.CollectRows(rows, func(rw pgx.CollectableRow) (row, error) {
		var x row
		x.group.Status = status
		return x, rw.Scan(&x.chart, &x.group.Tag.ID, &x.group.Tag.Names, &x.group.Tag.Status, &x.group.Count, &x.group.FirstAt, &x.group.LastAt,
			&x.reporters, &x.reasons, &x.group.DecidedAt, &x.decider, &x.group.Votes)
	})
	if e != nil {
		return nil, e
	}
	ids, people := []string{}, []string{}
	for _, x := range found {
		if !slices.Contains(ids, x.chart) {
			ids = append(ids, x.chart)
		}
		people = append(people, x.reporters...)
		if x.decider != nil {
			people = append(people, *x.decider)
		}
	}
	charts, e := s.playlistCharts(ctx, ids)
	if e != nil {
		return nil, e
	}
	byID := map[string]ReportedChart{}
	for _, c := range charts {
		byID[c.ID] = ReportedChart{ID: c.ID, NumberID: c.NumberID, Title: c.Title, Subtitle: c.Subtitle,
			TitleTranslations: c.TitleTranslations, SubtitleTranslations: c.SubtitleTranslations, SongCoverPath: c.SongCoverPath, CategoryIDs: c.CategoryIDs}
	}
	profiles := s.profiles(ctx, people)
	actor := func(id string) notices.NotificationActor {
		p := ownerProfile(profiles, id)
		return notices.NotificationActor{ID: id, Nickname: p.Nickname, AvatarPath: files.Path(p.AvatarURL)}
	}
	items := make([]TagReportGroup, 0, len(found))
	for _, x := range found {
		x.group.Chart = byID[x.chart]
		x.group.Reporters = make([]TagReporter, 0, len(x.reporters))
		for i, id := range x.reporters {
			x.group.Reporters = append(x.group.Reporters, TagReporter{NotificationActor: actor(id), Reason: x.reasons[i]})
		}
		if x.decider != nil {
			a := actor(*x.decider)
			x.group.DecidedBy = &a
		}
		items = append(items, x.group)
	}
	return operations.With(listTagReportsResponse{items, total, page, reportPageSize}), nil
}

// decideTagReport answers POST /tag-reports/decision {"chartId","tag","uphold"}, for the source's
// managers. Upholding takes the tag off the chart, every vote for it withdrawn, and remembers it
// so no vote puts it back; dismissing leaves the chart as it is. Either answers every waiting
// report of that tag on that chart.
func (s *Server) decideTagReport(ctx context.Context, in *decideTagReportInput) (*operations.Answer[decideTagReportResponse], error) {
	v, err := s.tagHolder(operations.Request(ctx), true)
	if err != nil {
		return nil, err
	}
	body := in.Body
	if body.Uphold == nil || !validID(body.ChartID) || body.Tag == "" {
		return nil, web.NewProblem(400, "DECISION_INVALID", "缺少谱面、标签或决定")
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	subject, e := chartSubject(ctx, body.ChartID, tx, subjectWriteLock)
	if e != nil {
		return nil, e
	}
	status := reportDismissed
	if *body.Uphold {
		status = reportUpheld
		// The tag's row lock comes before its votes change, as in castVote.
		var known bool
		if e = tx.QueryRow(ctx, `SELECT true FROM tags WHERE id=$1 FOR UPDATE`, body.Tag).Scan(&known); errors.Is(e, pgx.ErrNoRows) {
			return nil, web.NewProblem(404, "TAG_NOT_FOUND", "标签不存在")
		}
		if e == nil {
			_, e = tx.Exec(ctx, `INSERT INTO tag_rejections(chart_id,tag_id,rejected_by) VALUES($1,$2,$3)
 ON CONFLICT (chart_id,tag_id) DO UPDATE SET rejected_by=excluded.rejected_by,rejected_at=now()`, subject.ID, body.Tag, v.User.ID)
		}
		if e == nil {
			_, e = tx.Exec(ctx, `UPDATE chart_tag_votes SET vote=0,updated_at=now() WHERE chart_id=$1 AND tag_id=$2 AND vote=1`, subject.ID, body.Tag)
		}
	}
	if e == nil {
		_, e = tx.Exec(ctx, `UPDATE chart_tag_reports SET status=$4,decided_by=$3,decided_at=now() WHERE chart_id=$1 AND tag_id=$2 AND status='pending'`, subject.ID, body.Tag, v.User.ID, status)
	}
	// Last: it may delete the tag, and the reports just decided with it.
	if e == nil && *body.Uphold {
		e = dropUnusedTag(ctx, tx, body.Tag)
	}
	if e == nil {
		e = tx.Commit(ctx)
	}
	if e != nil {
		return nil, e
	}
	return operations.With(decideTagReportResponse{subject.ID, body.Tag, status}), nil
}

// tagNames cleans the names a manager gives a tag: only the site's languages, en among them, each
// a tagName; empty ones are left out.
func tagNames(raw map[string]string) (map[string]string, bool) {
	names := map[string]string{}
	for language, value := range raw {
		if !slices.Contains(tagLanguages, language) {
			return nil, false
		}
		if strings.TrimSpace(value) == "" {
			continue
		}
		name, ok := tagName(value)
		if !ok {
			return nil, false
		}
		names[language] = name
	}
	_, ok := names["en"]
	return names, ok
}

// namesTaken says whether another tag than except already has one of the names.
func namesTaken(ctx context.Context, tx pgx.Tx, names map[string]string, except string) (bool, error) {
	values := make([]string, 0, len(names))
	for _, name := range names {
		values = append(values, strings.ToLower(name))
	}
	var taken bool
	e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tags g, jsonb_each_text(g.names) n WHERE g.id<>$2 AND lower(n.value)=ANY($1))`, values, except).Scan(&taken)
	return taken, e
}

func readTag(ctx context.Context, db tagQuerier, id string) (Tag, error) {
	t := Tag{ID: id}
	e := db.QueryRow(ctx, `SELECT g.names,g.status,
 (SELECT count(DISTINCT v.chart_id) FROM chart_tag_votes v JOIN charts c ON c.id=v.chart_id WHERE v.tag_id=g.id AND v.vote=1 AND `+publishedChart+`)
 FROM tags g WHERE g.id=$1`, id).Scan(&t.Names, &t.Status, &t.ChartCount)
	return t, e
}

// tagConflict tells a unique-name violation from other failures: two names differing only in
// case in one tag's languages pass namesTaken and meet the index.
func tagConflict(e error) bool {
	var pg *pgconn.PgError
	return errors.As(e, &pg) && pg.Code == "23505"
}

// createTag answers POST /tags {"names": {"en": "…", "zh-Hans": "…"}}, for the source's managers:
// a new official tag at the catalog's end.
func (s *Server) createTag(ctx context.Context, in *createTagInput) (*operations.Answer[Tag], error) {
	v, err := s.tagHolder(operations.Request(ctx), true)
	if err != nil {
		return nil, err
	}
	body := in.Body
	names, ok := tagNames(body.Names)
	if !ok {
		return nil, web.NewProblem(422, "TAG_NAME_INVALID", "需要英文名，每个名字 1–"+strconv.Itoa(maxTagName)+" 个字符")
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, tagTables); e != nil {
		return nil, e
	}
	taken, e := namesTaken(ctx, tx, names, "")
	if e != nil {
		return nil, e
	}
	if taken {
		return nil, web.NewProblem(409, "TAG_EXISTS", "已经有这个名字的标签")
	}
	id, e := newTag(ctx, tx, names, tagOfficial, v.User.ID)
	if e == nil {
		e = tx.Commit(ctx)
	}
	if e != nil {
		return nil, e
	}
	return operations.With(Tag{ID: id, Names: names, Status: tagOfficial}), nil
}

// editTag answers PATCH /tags/{tag} {"names"?, "official"?: true}, for the source's managers: new
// names for the tag, or a pending tag made official without waiting for its players.
func (s *Server) editTag(ctx context.Context, in *updateTagInput) (*operations.Answer[Tag], error) {
	if _, err := s.tagHolder(operations.Request(ctx), true); err != nil {
		return nil, err
	}
	body := in.Body
	var names map[string]string
	if body.Names != nil {
		var ok bool
		if names, ok = tagNames(body.Names); !ok {
			return nil, web.NewProblem(422, "TAG_NAME_INVALID", "需要英文名，每个名字 1–"+strconv.Itoa(maxTagName)+" 个字符")
		}
	}
	if body.Official != nil && !*body.Official {
		return nil, web.NewProblem(422, "TAG_STATUS_INVALID", "正式标签不能改回待定")
	}
	id := in.Tag
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, tagTables); e != nil {
		return nil, e
	}
	var known bool
	if e = tx.QueryRow(ctx, `SELECT true FROM tags WHERE id=$1 FOR UPDATE`, id).Scan(&known); errors.Is(e, pgx.ErrNoRows) {
		return nil, web.NewProblem(404, "TAG_NOT_FOUND", "标签不存在")
	}
	if e == nil && names != nil {
		var taken bool
		if taken, e = namesTaken(ctx, tx, names, id); e == nil && taken {
			return nil, web.NewProblem(409, "TAG_EXISTS", "已经有这个名字的标签")
		}
		if e == nil {
			_, e = tx.Exec(ctx, `UPDATE tags SET names=$2 WHERE id=$1`, id, names)
		}
	}
	if e == nil && body.Official != nil {
		_, e = tx.Exec(ctx, `UPDATE tags SET status='official' WHERE id=$1`, id)
	}
	var tag Tag
	if e == nil {
		tag, e = readTag(ctx, tx, id)
	}
	if e == nil {
		e = tx.Commit(ctx)
	}
	if tagConflict(e) {
		return nil, web.NewProblem(409, "TAG_EXISTS", "已经有这个名字的标签")
	}
	if e != nil {
		return nil, e
	}
	return operations.With(tag), nil
}

// deleteTag answers DELETE /tags/{tag}, for the source's managers: the tag leaves the catalog and
// every chart of both sources, with its votes, reports and rejections.
func (s *Server) deleteTag(ctx context.Context, in *TagRef) (*struct{}, error) {
	if _, err := s.tagHolder(operations.Request(ctx), true); err != nil {
		return nil, err
	}
	done, e := s.DB.Exec(ctx, `DELETE FROM tags WHERE id=$1`, in.Tag)
	if e != nil {
		return nil, e
	}
	if done.RowsAffected() == 0 {
		return nil, web.NewProblem(404, "TAG_NOT_FOUND", "标签不存在")
	}
	return nil, nil
}

// mergeTag answers POST /tags/{tag}/merge {"into": "<tag>"}, for the source's managers: every
// vote, report and rejection of the tag, in both sources, becomes the other tag's, and the tag is
// deleted. A player who voted for both keeps one vote; a chart the other tag was taken off stays
// without it.
func (s *Server) mergeTag(ctx context.Context, in *mergeTagInput) (*operations.Answer[Tag], error) {
	if _, err := s.tagHolder(operations.Request(ctx), true); err != nil {
		return nil, err
	}
	body := in.Body
	from := in.Tag
	if body.Into == "" || body.Into == from {
		return nil, web.NewProblem(422, "MERGE_INVALID", "要并入另一个标签")
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, tagTables); e != nil {
		return nil, e
	}
	// Both rows locked in one order, whichever way two merges name them.
	rows, e := tx.Query(ctx, `SELECT id FROM tags WHERE id IN ($1,$2) ORDER BY id FOR UPDATE`, from, body.Into)
	var locked []string
	if e == nil {
		locked, e = pgx.CollectRows(rows, pgx.RowTo[string])
	}
	if e != nil {
		return nil, e
	}
	if len(locked) != 2 {
		return nil, web.NewProblem(404, "TAG_NOT_FOUND", "标签不存在")
	}
	for _, src := range netdb.Sources {
		votes := pgx.Identifier{src, "chart_tag_votes"}.Sanitize()
		rejections := pgx.Identifier{src, "tag_rejections"}.Sanitize()
		reports := pgx.Identifier{src, "chart_tag_reports"}.Sanitize()
		for _, statement := range []string{
			`INSERT INTO ` + rejections + `(chart_id,tag_id,rejected_by,rejected_at) SELECT chart_id,$2,rejected_by,rejected_at FROM ` + rejections + ` WHERE tag_id=$1
 ON CONFLICT (chart_id,tag_id) DO NOTHING`,
			`INSERT INTO ` + votes + `(chart_id,tag_id,user_id,vote,created_at,updated_at) SELECT chart_id,$2,user_id,vote,created_at,updated_at FROM ` + votes + ` WHERE tag_id=$1
 ON CONFLICT (chart_id,tag_id,user_id) DO UPDATE SET vote=GREATEST(` + votes + `.vote,excluded.vote),updated_at=now()`,
			`INSERT INTO ` + reports + `(chart_id,tag_id,user_id,reason,created_at,status,decided_by,decided_at)
 SELECT chart_id,$2,user_id,reason,created_at,status,decided_by,decided_at FROM ` + reports + ` WHERE tag_id=$1 ON CONFLICT (chart_id,tag_id,user_id) DO NOTHING`,
		} {
			if _, e = tx.Exec(ctx, statement, from, body.Into); e != nil {
				return nil, e
			}
		}
		// Where either tag was taken off a chart, the merged one is off it.
		if _, e = tx.Exec(ctx, `UPDATE `+votes+` SET vote=0,updated_at=now() WHERE tag_id=$1 AND vote=1 AND chart_id IN (SELECT chart_id FROM `+rejections+` WHERE tag_id=$1)`, body.Into); e != nil {
			return nil, e
		}
	}
	if _, e = tx.Exec(ctx, `DELETE FROM tags WHERE id=$1`, from); e == nil {
		// The votes it took over may be what makes a pending tag official.
		_, e = tx.Exec(ctx, `UPDATE tags SET status='official' WHERE id=$1 AND status='pending' AND (SELECT count(*) FROM (`+votesEverywhere+`) u)>=$2`, body.Into, tagPromotionUsers)
	}
	var tag Tag
	if e == nil {
		tag, e = readTag(ctx, tx, body.Into)
	}
	if e == nil {
		e = tx.Commit(ctx)
	}
	if e != nil {
		return nil, e
	}
	return operations.With(tag), nil
}

// GameTag is a tag as the game's catalog names it.
type GameTag struct {
	ID    string            `json:"id"`
	Names map[string]string `json:"names" doc:"The tag's name by language."`
}

// gameTags lists the official tags in the catalog's order.
func gameTags(ctx context.Context, db tagQuerier) ([]GameTag, error) {
	rows, e := db.Query(ctx, `SELECT id,names FROM tags WHERE status='official' ORDER BY position`)
	if e != nil {
		return nil, e
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (GameTag, error) {
		var t GameTag
		return t, row.Scan(&t.ID, &t.Names)
	})
}

// tagOperations declares the tag catalog and what is read of tags.
func (s *Server) tagOperations(api huma.API) {
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:   "createTag",
		Method:        http.MethodPost,
		Path:          "/tags",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Tags"},
		Summary:       "Create an official tag",
		Description:   "Only a manager of the source. Adds an official tag at the end of the catalog (for both sources). No other tag may have any of its names, whatever the case.",
		Responses: map[string]*huma.Response{
			"201": {Description: "The new tag (`chartCount` 0)"},
			"403": operations.Problem("`FORBIDDEN` not a manager, `CSRF_INVALID`"),
			"409": operations.Problem("`TAG_EXISTS` another tag has one of the names"),
			"422": operations.Problem("`TAG_NAME_INVALID` no `en` name, an unknown language, or a name not 1–24 characters"),
		},
	}, true), s.createTag)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "updateTag",
		Method:      http.MethodPatch,
		Path:        "/tags/{tag}",
		Tags:        []string{"Tags"},
		Summary:     "Rename a tag or make it official",
		Description: "Only a manager of the source. `names`, when sent, replaces all of the tag's names; `official: true` makes a pending tag official without waiting for its players. An official tag cannot be made pending again.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The tag as saved"},
			"403": operations.Problem("`FORBIDDEN` not a manager, `CSRF_INVALID`"),
			"404": operations.Problem("`TAG_NOT_FOUND`"),
			"409": operations.Problem("`TAG_EXISTS` another tag has one of the names"),
			"422": operations.Problem("`TAG_NAME_INVALID`, `TAG_STATUS_INVALID` `official` was false"),
		},
	}, true), s.editTag)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:   "deleteTag",
		Method:        http.MethodDelete,
		Path:          "/tags/{tag}",
		DefaultStatus: http.StatusNoContent,
		Tags:          []string{"Tags"},
		Summary:       "Delete a tag",
		Description:   "Only a manager of the source. The tag leaves the catalog and every chart of both sources, with its votes, reports and rejections.",
		Responses: map[string]*huma.Response{
			"204": {Description: "Deleted"},
			"403": operations.Problem("`FORBIDDEN` not a manager, `CSRF_INVALID`"),
			"404": operations.Problem("`TAG_NOT_FOUND`"),
		},
	}, true), s.deleteTag)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "mergeTag",
		Method:      http.MethodPost,
		Path:        "/tags/{tag}/merge",
		Tags:        []string{"Tags"},
		Summary:     "Merge a tag into another",
		Description: "Only a manager of the source. Every vote, report and rejection of the tag, in both sources, becomes the other tag's, and the tag is deleted. A player who voted for both keeps one vote; a chart either tag was taken off stays without the merged tag. The votes taken over may make a pending target official.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The tag that stays, after the merge"},
			"403": operations.Problem("`FORBIDDEN` not a manager, `CSRF_INVALID`"),
			"404": operations.Problem("`TAG_NOT_FOUND` either tag"),
			"422": operations.Problem("`MERGE_INVALID` `into` empty or the same tag"),
		},
	}, true), s.mergeTag)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "decideTagReport",
		Method:      http.MethodPost,
		Path:        "/tag-reports/decision",
		Tags:        []string{"Tags"},
		Summary:     "Uphold or dismiss a tag's reports",
		Description: "Only a manager of the source. Decides every pending report of one tag on one chart. Upholding takes the tag off the chart, withdraws every vote for it and remembers the rejection, so that only a manager's vote puts it back (a pending tag left with no vote anywhere is deleted); dismissing leaves the chart as it is.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The decision"},
			"400": operations.Problem("`DECISION_INVALID` chart, tag or decision missing"),
			"403": operations.Problem("`FORBIDDEN` not a manager, `CSRF_INVALID`"),
			"404": operations.Problem("`CHART_NOT_FOUND` no published chart of that ID, `TAG_NOT_FOUND` when upholding"),
		},
	}, true), s.decideTagReport)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "addChartTag",
		Method:      http.MethodPost,
		Path:        "/charts/{id}/tags",
		Tags:        []string{"Tags"},
		Summary:     "Tag a chart by name",
		Description: "Any signed-in player votes that the chart has the tag of that name (matched against every tag's names in any language, whatever the case, or a tag ID). A name no tag has makes a new one, named in `en`: official from a manager of the source, pending from anyone else. A pending tag becomes official once 3 different players have used it anywhere on the site. A player may have at most 20 pending tags of their own making.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The chart's tags after the vote"},
			"404": operations.Problem("`CHART_NOT_FOUND`"),
			"409": operations.Problem("`TAG_LIMIT` 20 pending tags of the caller's already, `TAG_REJECTED` a manager took this tag off the chart"),
			"422": operations.Problem("`TAG_NAME_INVALID`"),
		},
	}, true), s.addTag)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "voteChartTag",
		Method:      http.MethodPut,
		Path:        "/charts/{id}/tags/{tag}",
		Tags:        []string{"Tags"},
		Summary:     "Vote for a tag on a chart",
		Description: "Any signed-in player says the chart has the tag (1) or takes their own vote back (0). A chart has a tag while at least one vote stands; a pending tag left with no vote anywhere is deleted. A tag a manager took off the chart is refused, unless the voter is a manager of the source, whose vote puts it back.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The chart's tags after the vote"},
			"400": operations.Problem("`VOTE_INVALID` vote missing or not 1 or 0"),
			"404": operations.Problem("`CHART_NOT_FOUND`, `TAG_NOT_FOUND` when voting 1"),
			"409": operations.Problem("`TAG_REJECTED` a manager took this tag off the chart"),
		},
	}, true), s.voteTag)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:   "reportChartTag",
		Method:        http.MethodPost,
		Path:          "/charts/{id}/tags/{tag}/reports",
		DefaultStatus: http.StatusNoContent,
		Tags:          []string{"Tags"},
		Summary:       "Report a tag on a chart",
		Description:   "Any signed-in player says the tag does not belong on the chart, for the source's managers to decide. Reporting again while the first report is pending replaces its reason; a report already decided stays as decided.",
		Responses: map[string]*huma.Response{
			"204": {Description: "Reported"},
			"404": operations.Problem("`CHART_NOT_FOUND`, `TAG_NOT_ON_CHART` no vote for the tag stands on the chart"),
			"422": operations.Problem("`REASON_TOO_LONG`"),
		},
	}, true), s.reportTag)
	operations.Register(api, huma.Operation{
		OperationID: "listTags",
		Method:      http.MethodGet,
		Path:        "/tags",
		Tags:        []string{"Tags"},
		Summary:     "List the tag catalog",
		Description: "Every tag of the catalog: the official ones in the catalog's order, then the pending ones, oldest first. The catalog is the same for both sources; `chartCount` counts this source's published charts.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "The catalog"},
		},
	}, s.tagList)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "listTagReports",
		Method:      http.MethodGet,
		Path:        "/tag-reports",
		Tags:        []string{"Tags"},
		Summary:     "List tag reports",
		Description: "Only a manager of the source. Reports that a tag does not belong on a chart, grouped by chart and tag, 30 groups a page: pending ones oldest first, decided ones most recently decided first. Only reports on published charts are listed.",
		Responses: map[string]*huma.Response{
			"200": {Description: "One page of report groups"},
			"400": operations.Problem("`QUERY_INVALID` unknown status, or page above 10000"),
			"403": operations.Problem("`FORBIDDEN` not a manager"),
		},
	}, false), s.tagReports)
	operations.Register(api, huma.Operation{
		OperationID: "listChartTags",
		Method:      http.MethodGet,
		Path:        "/charts/{id}/tags",
		Tags:        []string{"Tags"},
		Summary:     "List a chart's tags",
		Description: "The tags players voted onto a published chart, the most voted first. A signed-in viewer also learns which votes are theirs (`mine`), which tags they have a pending report on, and whether they decide reports.",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "The chart's tags"},
			"404": operations.Problem("`CHART_NOT_FOUND`"),
		},
	}, s.chartTags)
}

func init() {
	operations.Describe(Tag{}, "A tag of the site's catalog.")
	operations.Describe(ChartTag{}, "A tag on a chart.")
	operations.Describe(TagReportGroup{}, "Every report of one tag on one chart in one status.")
	operations.Describe(TagReporter{}, "A player who reported a tag, with what they said.")
	operations.Describe(ReportedChart{}, "What the report queue shows of a chart.")
}

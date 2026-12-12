package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// 段位 courses in the format of OurTaikoPlay's .otdan.json (OurTaikoLogs DanDojo.md): one to
// three chart blocks with conditions. The website keeps them, the game reads them from
// GET /api/game/dans and reports attempts to POST /api/game/dan-results, which records the 段位
// badge an official course earns and judges the rules that name the course (package rules:
// titles and other items are given by rule, and only of a fixed course, dan_changes.go).

const danMaxSongs = 3

// rewards.dan names the 段位 an official course stands for: 五級 (6) .. 達人 (24). The numbering
// starts at 初級 (0), but the game does not offer 0–5.
const danFirst, danLast = 6, 24

// A player publishes at most this many courses that are not official; the ones administrators
// mark official do not count.
const danCommunityLimit = 10

var danLanguages = map[string]bool{"ja": true, "en": true, "zh": true, "zh_tw": true, "ko": true}
var danExamTypes = map[string]bool{"gauge": true, "good": true, "ok": true, "bad": true, "hits": true, "score": true, "combo": true, "rolls": true}
var danCourses = map[string]bool{"Easy": true, "Normal": true, "Hard": true, "Oni": true, "Edit": true}

// DanSongChart names the block a course song plays: a chart, a course and a side.
type DanSongChart struct {
	ID     string `json:"id" doc:"The chart's ID; empty when the song is hidden from the viewer."`
	Course string `json:"course" enum:"Easy,Normal,Hard,Oni,Edit" doc:"The difficulty course."`
	Side   string `json:"side" enum:"single,p1,p2" doc:"Which side of the course is played."`
}

// DanSong is a song of a course: the block the game plays, with what the website shows.
type DanSong struct {
	Chart    DanSongChart `json:"chart"`
	Title    string       `json:"title" doc:"The chart's title as it is now; empty when hidden from the viewer or the chart is gone."`
	Subtitle string       "json:\"subtitle\" doc:\"The chart's subtitle; empty as `title` is.\""
	// The chart's names in other languages, as a chart has them; the website picks one.
	TitleTranslations    map[string]string `json:"titleTranslations" doc:"The chart's title in other languages, by language code; empty when hidden from the viewer."`
	SubtitleTranslations map[string]string `json:"subtitleTranslations" doc:"The chart's subtitle in other languages, by language code; empty when hidden from the viewer."`
	Hidden               bool              `json:"hidden" doc:"Whether the maker keeps secret which chart this is. On the website routes a hidden song's chart ID and names are blanked for everyone but the owner and the managers."`
	// The block's level; Valid is false once the block's content changed or went (the
	// chart_difficulties triggers), until the maker picks a block again. Available is Valid
	// and the chart still published: what the game may challenge.
	Level     int  `json:"level" doc:"The block's level now; 0 when the block is gone."`
	Valid     bool `json:"valid" doc:"False once the block's content changed or went, until the maker picks a block again. In a change request, whether the block asked for exists with content now."`
	Available bool "json:\"available\" doc:\"`valid` and the chart still published: what the game may challenge.\""
}

type DanCourse struct {
	Format int               `json:"format" const:"1" doc:"Version of the course format."`
	ID     string            `json:"id" pattern:"^[0-9a-f]{32}$"`
	Title  map[string]string "json:\"title\" doc:\"The course's name by language (`ja`, `en`, `zh`, `zh_tw`, `ko`); at least one, each at most 40 characters.\""
	Color  int               `json:"color" enum:"0,2,3,4,5,6" doc:"The dan box of the game's skin the course is drawn with."`
	// Six capital letters or digits, unique on this server: the game's 外伝 entry takes it.
	Code      string          `json:"code" pattern:"^[A-Z0-9]{6}$" doc:"Six capital letters or digits, unique in the source; typed into the game to reach the course."`
	Official  bool            `json:"official" doc:"Whether a manager marked the course official."`
	Songs     []DanSong       `json:"songs" minItems:"1" maxItems:"3" doc:"The songs in play order."`
	Exams     json.RawMessage `json:"exams" schema:"[]DanExam" minItems:"1" maxItems:"4" doc:"The pass conditions."`
	Rewards   json.RawMessage `json:"rewards" schema:"DanRewards"`
	OwnerID   string          `json:"ownerId" doc:"The account ID of the course's maker."`
	Owner     string          `json:"owner" doc:"The maker's nickname; empty when the account center could not be asked."`
	CreatedAt time.Time       `json:"createdAt"`
	UpdatedAt time.Time       `json:"updatedAt"`
	// Votes and comments as on songs; MyVote is only filled on the detail page.
	Score        int "json:\"score\" doc:\"Equal to `upvotes`.\""
	Upvotes      int `json:"upvotes"`
	Downvotes    int `json:"downvotes" doc:"Number of \"何意味\" votes."`
	CommentCount int `json:"commentCount"`
	MyVote       int "json:\"myVote\" enum:\"1,0,-1\" doc:\"The viewer's own vote; filled only by `GET /sources/{source}/dans/{id}` for a signed-in viewer, 0 elsewhere.\""
	// FixedAt is when the course was fixed (dan_changes.go): its songs and conditions then change
	// only by an approved request, which leaves FixedAt as it is. Null: not fixed.
	FixedAt *time.Time `json:"fixedAt" nullable:"true" doc:"When the course was fixed, null when it is not. A fixed course's songs and exams change only by an approved change request, which leaves this time as it is."`
}

// danRewards is what a course gives by itself: the 段位 it stands for, when official. The items
// given for passing it are rules' (package rules).
type danRewards struct {
	Dan *int `json:"dan,omitempty"`
}

// danInput is what the website sends to create or change a course.
type danInput struct {
	Title map[string]string `json:"title"`
	Color int               `json:"color"`
	// Optional: left empty, creation draws one and an update keeps the course's.
	Code    string          `json:"code"`
	Songs   []danSongInput  `json:"songs"`
	Exams   json.RawMessage `json:"exams"`
	Rewards json.RawMessage `json:"rewards"`
}

// Schema describes a course from the website as the document does (DanInput).
func (danInput) Schema(huma.Registry) *huma.Schema { return operations.Ref("DanInput") }

func validDanNumber(v json.RawMessage, gauge bool) (int64, bool) {
	n, err := strconv.ParseInt(string(v), 10, 64)
	return n, err == nil && n >= 0 && n <= 1_000_000_000 && (!gauge || n <= 100)
}

// validDanLine is [red] or [red, gold]; a "less" red line must leave room (above 0).
func validDanLine(v json.RawMessage, gauge, less bool) bool {
	var line []json.RawMessage
	if json.Unmarshal(v, &line) != nil || len(line) < 1 || len(line) > 2 {
		return false
	}
	for i, n := range line {
		value, ok := validDanNumber(n, gauge)
		if !ok || (i == 0 && less && value == 0) {
			return false
		}
	}
	return true
}

// cleanDanExams checks the conditions as the game reads them: a gauge exam over the course,
// at most three others, each line [red] / [red, gold] or one item (or null) per song.
func cleanDanExams(raw json.RawMessage, songs int) (json.RawMessage, bool) {
	var exams []struct {
		Type  string          `json:"type"`
		Range string          `json:"range"`
		Value json.RawMessage `json:"value"`
	}
	if json.Unmarshal(raw, &exams) != nil || len(exams) == 0 {
		return nil, false
	}
	gauges, others := 0, 0
	for _, exam := range exams {
		gauge := exam.Type == "gauge"
		less := exam.Range == "less"
		if !danExamTypes[exam.Type] || (exam.Range != "more" && !less) {
			return nil, false
		}
		if gauge {
			gauges++
		} else {
			others++
		}
		var items []json.RawMessage
		if json.Unmarshal(exam.Value, &items) != nil || len(items) == 0 {
			return nil, false
		}
		if items[0][0] == '[' || string(items[0]) == "null" {
			// One per song; the game refuses a per-song gauge.
			if gauge || len(items) != songs {
				return nil, false
			}
			set := 0
			for _, item := range items {
				if string(item) == "null" {
					continue
				}
				if !validDanLine(item, false, less) {
					return nil, false
				}
				set++
			}
			if set == 0 {
				return nil, false
			}
		} else if !validDanLine(exam.Value, gauge, less) {
			return nil, false
		}
	}
	if gauges > 1 || others > 3 {
		return nil, false
	}
	clean, _ := json.Marshal(exams)
	return clean, true
}

func cleanDanRewards(raw json.RawMessage) (json.RawMessage, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return json.RawMessage(`{}`), true
	}
	var rewards danRewards
	if json.Unmarshal(raw, &rewards) != nil || (rewards.Dan != nil && (*rewards.Dan < danFirst || *rewards.Dan > danLast)) {
		return nil, false
	}
	clean, _ := json.Marshal(rewards)
	return clean, true
}

type danSongRow struct {
	chartID      string
	course, side string
	hidden       bool
}

var danSides = map[string]bool{"single": true, "p1": true, "p2": true}

// checkDan validates a course from the website: its name and look (checkDanLook), and its songs
// and conditions (checkDanSongs).
func (s *Server) checkDan(ctx context.Context, in danInput) (map[string]string, []danSongRow, json.RawMessage, json.RawMessage, error) {
	title, rewards, err := checkDanLook(in)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	songs, exams, err := s.checkDanSongs(ctx, in.Songs, in.Exams)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	return title, songs, exams, rewards, nil
}

// checkDanLook validates what a course's maker changes even when it is fixed: its name, colour
// and rewards, and that it has 1–3 songs.
func checkDanLook(in danInput) (map[string]string, json.RawMessage, error) {
	title := map[string]string{}
	for language, text := range in.Title {
		text = strings.TrimSpace(text)
		if !danLanguages[language] || utf8.RuneCountInString(text) > 40 {
			return nil, nil, web.NewProblem(422, "DAN_INVALID", "段位名称无效")
		}
		if text != "" {
			title[language] = text
		}
	}
	// color 0–6 is the Nijiiro skin's dan box; its 1 is the same wood as 0, so it is not offered.
	if len(title) == 0 || in.Color < 0 || in.Color > 6 || in.Color == 1 || len(in.Songs) == 0 || len(in.Songs) > danMaxSongs {
		return nil, nil, web.NewProblem(422, "DAN_INVALID", "段位需要名称和 1–3 首歌曲")
	}
	rewards, ok := cleanDanRewards(in.Rewards)
	if !ok {
		return nil, nil, web.NewProblem(422, "DAN_REWARDS_INVALID", "奖励设置无效")
	}
	return title, rewards, nil
}

// danSongInput is a song of a course as the website sends it.
type danSongInput struct {
	ChartID string `json:"chartId" pattern:"^[0-9a-f]{32}$" doc:"A published chart of this source."`
	Course  string `json:"course" enum:"Easy,Normal,Hard,Oni,Edit" doc:"A course the chart has."`
	// The block's side (single, p1, p2): the maker picks one of those the course has.
	Side   string `json:"side" enum:"single,p1,p2" doc:"A side that course has on the chart."`
	Hidden bool   `json:"hidden" required:"false" default:"false" doc:"Keep secret which chart this is."`
}

// checkDanSongs validates a course's songs and conditions: 1–3 songs, each a block the chart
// has now, by course and side, and conditions the game reads.
func (s *Server) checkDanSongs(ctx context.Context, in []danSongInput, rawExams json.RawMessage) ([]danSongRow, json.RawMessage, error) {
	if len(in) == 0 || len(in) > danMaxSongs {
		return nil, nil, web.NewProblem(422, "DAN_INVALID", "段位需要名称和 1–3 首歌曲")
	}
	exams, ok := cleanDanExams(rawExams, len(in))
	if !ok {
		return nil, nil, web.NewProblem(422, "DAN_EXAMS_INVALID", "合格条件无效")
	}
	songs := []danSongRow{}
	for _, song := range in {
		chart := song.ChartID
		if !danCourses[song.Course] || !validID(chart) {
			return nil, nil, web.NewProblem(422, "DAN_INVALID", "歌曲或难度无效")
		}
		if !danSides[song.Side] {
			return nil, nil, web.NewProblem(422, "DAN_SIDE_REQUIRED", "请为每首歌选择要挑战的谱面块（单人／1P／2P）")
		}
		var hashed bool
		err := s.DB.QueryRow(ctx, `SELECT d.content_hash IS NOT NULL FROM charts c JOIN chart_difficulties d ON d.chart_id=c.id
 WHERE c.id=$1 AND `+publishedChart+` AND d.course=$2 AND d.side=$3`, chart, song.Course, song.Side).Scan(&hashed)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, web.NewProblem(422, "DAN_SONG_NOT_FOUND", "找不到歌曲或该难度的这个谱面块："+song.ChartID)
		}
		if err != nil {
			return nil, nil, err
		}
		if !hashed {
			return nil, nil, web.NewProblem(422, "DAN_SONG_NOT_FOUND", "这个谱面块还没有内容哈希，请稍后再试："+song.ChartID)
		}
		songs = append(songs, danSongRow{chartID: chart, course: song.Course, side: song.Side, hidden: song.Hidden})
	}
	return songs, exams, nil
}

const danColumns = `d.id,d.owner_id,d.title,d.color,d.official,d.exams,d.rewards,d.created_at,d.updated_at,d.code,d.upvotes,d.downvotes,d.comment_count,d.fixed_at`

// loadDans reads courses (where: a condition on dan_courses d) with their songs as they are now.
func (s *Server) loadDans(ctx context.Context, where string, args ...any) ([]DanCourse, error) {
	rows, err := s.DB.Query(ctx, `SELECT `+danColumns+` FROM dan_courses d WHERE d.status='published' AND `+where+` ORDER BY d.official DESC,d.created_at DESC,d.id DESC LIMIT 500`, args...)
	if err != nil {
		return nil, err
	}
	courses := []DanCourse{}
	index := map[string]int{}
	for rows.Next() {
		var c DanCourse
		var title, exams, rewards []byte
		if err = rows.Scan(&c.ID, &c.OwnerID, &title, &c.Color, &c.Official, &exams, &rewards, &c.CreatedAt, &c.UpdatedAt, &c.Code, &c.Upvotes, &c.Downvotes, &c.CommentCount, &c.FixedAt); err != nil {
			rows.Close()
			return nil, err
		}
		c.Format, c.Exams, c.Rewards, c.Songs, c.Score = 1, exams, rewards, []DanSong{}, c.Upvotes
		json.Unmarshal(title, &c.Title)
		index[c.ID] = len(courses)
		courses = append(courses, c)
	}
	rows.Close()
	if err = rows.Err(); err != nil || len(courses) == 0 {
		return courses, err
	}
	ids := []string{}
	for _, c := range courses {
		ids = append(ids, c.ID)
	}
	rows, err = s.DB.Query(ctx, `SELECT s.course_id,s.chart_id,s.course,s.side,s.hidden,COALESCE(c.title,''),COALESCE(c.subtitle,''),
 COALESCE(c.title_translations,'{}'::jsonb),COALESCE(c.subtitle_translations,'{}'::jsonb),
 COALESCE((SELECT b.level FROM chart_difficulties b WHERE b.chart_id=s.chart_id AND b.course=s.course AND b.side=s.side),0),
 s.valid,COALESCE(c.status='published' AND s.valid,false)
 FROM dan_course_songs s LEFT JOIN charts c ON c.id=s.chart_id
 WHERE s.course_id=ANY($1) ORDER BY s.course_id,s.position`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var course string
		var song DanSong
		if err = rows.Scan(&course, &song.Chart.ID, &song.Chart.Course, &song.Chart.Side, &song.Hidden, &song.Title, &song.Subtitle, &song.TitleTranslations, &song.SubtitleTranslations, &song.Level, &song.Valid, &song.Available); err != nil {
			return nil, err
		}
		c := &courses[index[course]]
		c.Songs = append(c.Songs, song)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	owners := []string{}
	seen := map[string]bool{}
	for _, c := range courses {
		if !seen[c.OwnerID] {
			seen[c.OwnerID] = true
			owners = append(owners, c.OwnerID)
		}
	}
	if s.Config.SSO != nil {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if names, err := s.Config.SSO.Profiles(ctx, owners); err == nil {
			for i := range courses {
				courses[i].Owner = names[courses[i].OwnerID].Nickname
			}
		}
	}
	return courses, nil
}

// listDansResponse is the source's published 段位 courses.
type listDansResponse struct {
	Dans []DanCourse `json:"dans"`
}

func (s *Server) listDans(ctx context.Context, _ *struct{}) (*operations.Answer[listDansResponse], error) {
	courses, err := s.loadDans(ctx, `true`)
	if err == nil {
		err = s.hideSongs(operations.Request(ctx), courses)
	}
	if err != nil {
		return nil, err
	}
	return operations.With(listDansResponse{courses}), nil
}

// DanRef is a route's 段位 course: path parameter id.
type DanRef struct {
	ID string `path:"id" doc:"The course's ID (32 lowercase hex digits)."`
}

func (s *Server) danDetail(ctx context.Context, in *DanRef) (*operations.Answer[DanCourse], error) {
	r := operations.Request(ctx)
	id := in.ID
	if !validID(id) {
		return nil, errNoDan
	}
	courses, err := s.loadDans(ctx, `d.id=$1`, id)
	if err != nil {
		return nil, err
	}
	if len(courses) == 0 {
		return nil, errNoDan
	}
	if err = s.hideSongs(r, courses); err != nil {
		return nil, err
	}
	if viewer := s.viewer(r); viewer != "" {
		err = s.DB.QueryRow(ctx, `SELECT value FROM dan_votes WHERE dan_id=$1 AND user_id=$2`, id, viewer).Scan(&courses[0].MyVote)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}
	return operations.With(courses[0]), nil
}

func (s *Server) saveDanSongs(ctx context.Context, tx pgx.Tx, course string, songs []danSongRow) error {
	if _, err := tx.Exec(ctx, `DELETE FROM dan_course_songs WHERE course_id=$1`, course); err != nil {
		return err
	}
	for i, song := range songs {
		if _, err := tx.Exec(ctx, `INSERT INTO dan_course_songs(course_id,position,chart_id,course,side,hidden,valid) VALUES($1,$2,$3,$4,$5,$6,true)`, course, i, song.chartID, song.course, song.side, song.hidden); err != nil {
			return err
		}
	}
	return nil
}

// createDan is POST /api/dans: any signed-in user publishes a course (not official).
func (s *Server) createDan(ctx context.Context, in *createDanInput) (*operations.Answer[DanCourse], error) {
	u, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	title, songs, exams, rewards, err := s.checkDan(ctx, in.Body)
	if err != nil {
		return nil, err
	}
	titleJSON, _ := json.Marshal(title)
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	// A player's courses one at a time, so two requests cannot both take the last place.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('dan-courses:'||$1,0))`, u.User.ID); err != nil {
		return nil, err
	}
	var count int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM dan_courses WHERE owner_id=$1 AND status='published' AND NOT official`, u.User.ID).Scan(&count); err != nil {
		return nil, err
	}
	if count >= danCommunityLimit {
		return nil, web.NewProblem(409, "DAN_LIMIT_REACHED", "每人最多发布 10 个非官方段位")
	}
	code, err := claimDanCode(ctx, tx, in.Body.Code, "")
	if err != nil {
		return nil, err
	}
	id := web.NewID()
	if _, err = tx.Exec(ctx, `INSERT INTO dan_courses(id,owner_id,title,color,code,exams,rewards) VALUES($7,$1,$2,$3,$4,$5,$6)`, u.User.ID, titleJSON, in.Body.Color, code, exams, rewards, id); err != nil {
		return nil, danCodeFailed(err)
	}
	if err = s.saveDanSongs(ctx, tx, id, songs); err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.danAnswer(ctx, id)
}

type createDanInput struct {
	Body danInput
}

// danAnswer is the course as it is now.
func (s *Server) danAnswer(ctx context.Context, id string) (*operations.Answer[DanCourse], error) {
	courses, err := s.loadDans(ctx, `d.id=$1`, id)
	if err == nil && len(courses) == 0 {
		err = errors.New("dan course " + id + " not found after saving it")
	}
	if err != nil {
		return nil, err
	}
	return operations.With(courses[0]), nil
}

// ownDan is who asks for a course that only its owner or an administrator may reach: 404
// unless it is published, 403 (refusal) for anyone else.
func (s *Server) ownDan(ctx context.Context, id string, csrf bool, refusal string) (session, error) {
	u, err := s.user(ctx, csrf)
	if err != nil {
		return u, err
	}
	var owner string
	err = pgx.ErrNoRows
	if validID(id) {
		err = s.DB.QueryRow(ctx, `SELECT owner_id FROM dan_courses WHERE id=$1 AND status='published'`, id).Scan(&owner)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return u, errNoDan
	}
	if err != nil {
		return u, err
	}
	if owner != u.User.ID && !u.User.IsAdmin {
		return u, web.NewProblem(http.StatusForbidden, "FORBIDDEN", refusal)
	}
	return u, nil
}

// ownDanChange is ownDan for a change of the course.
func (s *Server) ownDanChange(ctx context.Context, id string) (session, error) {
	return s.ownDan(ctx, id, true, "只有创建者或管理员可以修改")
}

// updateDan is PUT /api/dans/{id}: the course as its maker or a manager edits it. A fixed course
// takes its name, colour, code, rewards and which songs are hidden; its songs and conditions must be
// sent as they are (a change of them is a request, dan_changes.go).
func (s *Server) updateDan(ctx context.Context, in *updateDanInput) (*operations.Answer[DanCourse], error) {
	if _, err := s.ownDanChange(ctx, in.ID); err != nil {
		return nil, err
	}
	id := in.ID
	body, err := in.Body.Read()
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var fixed bool
	var stored []byte
	var current string
	// The row is held so that a change approved meanwhile is not undone.
	if err = tx.QueryRow(ctx, `SELECT fixed_at IS NOT NULL,exams,code FROM dan_courses WHERE id=$1 FOR UPDATE`, id).Scan(&fixed, &stored, &current); err != nil {
		return nil, err
	}
	code, err := claimDanCode(ctx, tx, body.Code, current)
	if err != nil {
		return nil, err
	}
	var title map[string]string
	var songs []danSongRow
	var exams, rewards json.RawMessage
	if fixed {
		if title, rewards, err = checkDanLook(body); err != nil {
			return nil, err
		}
		same, err := sameDanSongs(ctx, tx, id, stored, body)
		if err != nil {
			return nil, err
		}
		if !same {
			return nil, web.NewProblem(409, "DAN_FIXED", "段位已固定曲目，修改曲目或合格条件需要提交申请")
		}
		_, err = tx.Exec(ctx, `UPDATE dan_course_songs s SET hidden=COALESCE((($2::jsonb)->(s.position::int)->>'hidden')::boolean,false) WHERE s.course_id=$1`, id, danSongsJSON(body.Songs))
		if err != nil {
			return nil, err
		}
		exams = stored
	} else {
		if title, songs, exams, rewards, err = s.checkDan(ctx, body); err != nil {
			return nil, err
		}
		if err = s.saveDanSongs(ctx, tx, id, songs); err != nil {
			return nil, err
		}
	}
	titleJSON, _ := json.Marshal(title)
	if _, err = tx.Exec(ctx, `UPDATE dan_courses SET title=$2,color=$3,exams=$4,rewards=$5,code=$6,updated_at=now() WHERE id=$1`, id, titleJSON, body.Color, exams, rewards, code); err != nil {
		return nil, danCodeFailed(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.danAnswer(ctx, id)
}

type updateDanInput struct {
	DanRef
	Body operations.Late[danInput]
}

// deleteDan takes a course off the lists; its attempts stay recorded. A request to change it
// that was waiting is withdrawn, and the rules that name it give nothing any more.
func (s *Server) deleteDan(ctx context.Context, in *DanRef) (*operations.Answer[operations.OK], error) {
	if _, err := s.ownDanChange(ctx, in.ID); err != nil {
		return nil, err
	}
	if _, err := s.DB.Exec(ctx, `WITH d AS (UPDATE dan_courses SET status='deleted',updated_at=now() WHERE id=$1 RETURNING id)
 UPDATE dan_changes SET status='withdrawn',decided_at=now() WHERE course_id IN (SELECT id FROM d) AND status='pending'`, in.ID); err != nil {
		return nil, err
	}
	return operations.Done()
}

// markDanOfficial is PUT /api/dans/{id}/official {official}: administrators only.
func (s *Server) markDanOfficial(ctx context.Context, in *setDanOfficialInput) (*operations.Answer[setDanOfficialResponse], error) {
	u, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	if !u.User.IsAdmin {
		return nil, web.NewProblem(403, "FORBIDDEN", "需要管理员权限")
	}
	body, err := in.Body.Read()
	if err != nil {
		return nil, err
	}
	tag, err := s.DB.Exec(ctx, `UPDATE dan_courses SET official=$2,updated_at=now() WHERE id=$1 AND status='published'`, in.ID, body.Official)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, errNoDan
	}
	return operations.With(setDanOfficialResponse{body.Official}), nil
}

type setDanOfficialRequest struct {
	Official bool `json:"official" required:"false" default:"false"`
}

type setDanOfficialInput struct {
	DanRef
	Body operations.Late[setDanOfficialRequest]
}

type setDanOfficialResponse struct {
	Official bool `json:"official"`
}

// hideSongs blanks which chart each hidden song is (its chart and names) on the website, for
// everyone but the course's maker and the administrators, who edit it. The course, side and
// level stay: the page shows them in the song's place. The game's routes read courses whole,
// since it plays the hidden songs. The cookie alone tells the maker; whether the viewer
// administers is asked only when a course of someone else has a hidden song.
func (s *Server) hideSongs(r *http.Request, courses []DanCourse) error {
	var viewer *session
	admin, asked := false, false
	if v, e := s.sessions().Local(r); e == nil {
		viewer = &v
	}
	for i := range courses {
		c := &courses[i]
		if viewer != nil && viewer.User.ID == c.OwnerID {
			continue
		}
		for j := range c.Songs {
			song := &c.Songs[j]
			if !song.Hidden {
				continue
			}
			if viewer != nil && !asked {
				// Only the account center knows who administers: the full session asks it.
				v, e := s.current(r)
				if e != nil && !errors.Is(e, pgx.ErrNoRows) {
					return e
				}
				admin, asked = e == nil && v.User.IsAdmin, true
			}
			if admin {
				break
			}
			song.Chart.ID, song.Title, song.Subtitle = "", "", ""
			song.TitleTranslations, song.SubtitleTranslations = map[string]string{}, map[string]string{}
		}
	}
	return nil
}

// gameDans is GET /api/game/dans: the official courses for the game's list, which finds
// the songs in this server's catalog and greys a course whose chart changed (tjaHash). The
// other courses are reached by code (gameDanByCode).
func (s *Server) gameDans(ctx context.Context, _ *struct{}) (*operations.Answer[listGameDansResponse], error) {
	courses, err := s.loadDans(ctx, `d.official`)
	if err != nil {
		return nil, err
	}
	return operations.With(listGameDansResponse{courses, 1}), nil
}

type listGameDansResponse struct {
	Dans       []DanCourse `json:"dans"`
	DanVersion int         `json:"danVersion" const:"1"`
}

// gameDanByCode is GET /api/game/dans/{code}: one published course, official or not, by
// the code the game's 外伝 entry took. A course with a song that is no longer available is
// not found: the game only challenges courses it can play whole.
func (s *Server) gameDanByCode(ctx context.Context, in *getGameDanByCodeInput) (*operations.Answer[DanCourse], error) {
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if !danCodePattern.MatchString(code) {
		return nil, errNoDan
	}
	courses, err := s.loadDans(ctx, `d.code=$1`, code)
	if err != nil {
		return nil, err
	}
	if len(courses) == 0 || !danPlayable(courses[0]) {
		return nil, errNoDan
	}
	return operations.With(courses[0]), nil
}

// getGameDanByCodeInput names a course by its code. A code that is not six letters or digits
// is a course not found, not a bad request: the game asks for what a player typed.
type getGameDanByCodeInput struct {
	Code string `path:"code" doc:"Six letters or digits; case does not matter."`
}

// danPlayable: every song of the course is still the block it was set up on.
func danPlayable(c DanCourse) bool {
	for _, song := range c.Songs {
		if !song.Available {
			return false
		}
	}
	return len(c.Songs) > 0
}

var danCodePattern = regexp.MustCompile(`^[A-Z0-9]{6}$`)

const danCodeAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

// claimDanCode is the code a course is saved with: the one asked for, which must be free, or
// with none asked, current (a course's own) or else a random free one. Every code ever given
// stays taken while its course is deleted (the unique index covers them), so a code reaches
// one course only; a course that changes its code frees the old one, which another course may
// then take: players who kept the old code reach that one.
func claimDanCode(ctx context.Context, tx pgx.Tx, asked, current string) (string, error) {
	code := strings.ToUpper(strings.TrimSpace(asked))
	if current != "" && (code == "" || code == current) {
		return current, nil
	}
	if code != "" && !danCodePattern.MatchString(code) {
		return "", web.NewProblem(422, "DAN_CODE_INVALID", "段位码需为 6 位大写字母或数字")
	}
	// A random one is drawn until it is free. Two makers taking the same code at once trip the
	// unique index, which danCodeFailed answers.
	for {
		chosen := code != ""
		if !chosen {
			code = randomDanCode()
		}
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM dan_courses WHERE code=$1)`, code).Scan(&taken); err != nil {
			return "", err
		}
		if !taken {
			return code, nil
		}
		if chosen {
			return "", web.NewProblem(409, "DAN_CODE_TAKEN", "这个段位码已被使用")
		}
	}
}

// danCodeFailed is a failed save of a course: its code taken meanwhile is a conflict.
func danCodeFailed(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "dan_courses_code" {
		return web.NewProblem(409, "DAN_CODE_TAKEN", "这个段位码已被使用")
	}
	return err
}

// randomDanCode draws six characters evenly from the alphabet.
func randomDanCode() string {
	var raw [6]byte
	rand.Read(raw[:])
	code := make([]byte, 6)
	for i, b := range raw {
		code[i] = danCodeAlphabet[int(b)%len(danCodeAlphabet)]
	}
	return string(code)
}

// DanAttempt is a recorded attempt.
type DanAttempt struct {
	ID          string `json:"id"`
	CourseID    string `json:"courseId"`
	Verdict     int    `json:"verdict"`
	SongsPlayed int    `json:"songsPlayed"`
	// The scores of the songs played, in order; null where a song's score is not known.
	ScoreIDs    []*string `json:"scoreIds"`
	SubmittedAt time.Time `json:"submittedAt"`
}

// danAttemptScore is a song's score sent with its attempt (dan-results): a score as POST /game/scores takes
// it, and the hashes of the block and the audio it was played on. When either is no longer the
// chart's (its files were replaced since), the score is left out, as the game leaves such a
// score out when it uploads it alone.
type danAttemptScore struct {
	scoreSubmission
	ChartHash string `json:"chartHash,omitempty"`
	AudioHash string `json:"audioHash,omitempty"`
}

// The largest attempt: three scores, each with a recording.
const maxDanAttemptBytes = 3*maxScoreRequestBytes + 8192

// submitDanResult is POST /api/game/dan-results with an Idempotency-Key, from a signed-in
// game: {courseId, verdict 0–6, scores}, where scores are the played songs' scores in song
// order (null for a song without one). The scores are saved first and the attempt with their
// ids, in one transaction, so an attempt and its scores are there together or not at all. A
// score whose block is gone, unpublished or changed is left out (null); an invalid one refuses
// the attempt. The reply carries the saved scores. The result is trusted as single scores are.
// When OurTaikoProfile is configured it is asked for what the attempt earns; its reply is kept,
// and a retry of an attempt it did not answer asks again (profileError: Profile could not be
// reached or failed). profileRejected (Profile's error code) means it never will.
func (s *Server) submitDanResult(ctx context.Context, in *submitGameDanResultInput) (*operations.Answer[danAttemptReply], error) {
	u, err := s.user(ctx, false)
	if err != nil {
		return nil, err
	}
	reply, err := s.saveDanAttempt(ctx, u, in.Key, in.Body, true)
	if err != nil {
		return nil, err
	}
	return operations.With(reply), nil
}

type submitGameDanResultInput struct {
	Key  string `header:"Idempotency-Key" required:"true" minLength:"8" maxLength:"128" pattern:"^[\\x21-\\x7e]{8,128}$" doc:"The game's own name for this attempt, kept per player. 8–128 printable ASCII characters without spaces."`
	Body danAttemptBody
}

// Resolve refuses a missing or bad key with its own code.
func (in *submitGameDanResultInput) Resolve(huma.Context) []error {
	if !validDanAttemptKey(in.Key) {
		return []error{errDanAttemptKey}
	}
	return nil
}

var errDanAttemptKey = web.NewProblem(400, "IDEMPOTENCY_KEY_INVALID", "需要 Idempotency-Key")

// validDanAttemptKey: 8–128 printable ASCII characters without spaces.
func validDanAttemptKey(key string) bool {
	return len(key) >= 8 && len(key) <= 128 && !strings.ContainsFunc(key, func(c rune) bool { return c < 0x21 || c > 0x7e })
}

// danAttemptBody is an attempt as the game sends it: with its scores to dan-results, with the
// number of songs played to dan-attempts.
type danAttemptBody struct {
	CourseID    string             `json:"courseId"`
	Verdict     int                `json:"verdict"`
	SongsPlayed *int               `json:"songsPlayed,omitempty"`
	Scores      []*danAttemptScore `json:"scores,omitempty"`
}

// Schema describes the body as dan-results takes it (SubmitGameDanResultRequest).
func (danAttemptBody) Schema(huma.Registry) *huma.Schema {
	return operations.Ref("SubmitGameDanResultRequest")
}

// danAttemptReply is an attempt as kept, with its scores and what it earned.
type danAttemptReply struct {
	Attempt DanAttempt `json:"attempt"`
	Scores  []*Score   `json:"scores"`
	// What the attempt earned, as Profile answered; null when nothing was recorded.
	Profile         json.RawMessage `json:"profile"`
	ProfileRejected string          `json:"profileRejected,omitempty"`
	ProfileError    string          `json:"profileError,omitempty"`
}

// Schema describes the reply as the document does (SubmitGameDanResultResponse).
func (danAttemptReply) Schema(huma.Registry) *huma.Schema {
	return operations.Ref("SubmitGameDanResultResponse")
}

// danAttemptsDeprecated is when POST /game/dan-attempts was deprecated (2026-11-10 UTC), as its
// Deprecation header says.
const danAttemptsDeprecated = "@1794268800"

// Deprecated: submitDanAttempt is POST /api/game/dan-attempts {courseId, verdict,
// songsPlayed}, what games before dan-results send. They upload the songs' scores on their own
// (POST /game/scores), around the attempt; the scores are looked for by time
// (dan_attempt_scores), when the attempt comes and as each score follows it. Use
// POST /game/dan-results.
func (s *Server) submitDanAttempt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Deprecation", danAttemptsDeprecated)
	w.Header().Set("Link", `</api/game/dan-results>; rel="successor-version"`)
	u, ok := s.required(w, r, false)
	if !ok {
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if !validDanAttemptKey(key) {
		answered(w, errDanAttemptKey)
		return
	}
	var body danAttemptBody
	if !decode(w, r, &body) {
		return
	}
	reply, err := s.saveDanAttempt(r.Context(), u, key, body, false)
	if answered(w, err) {
		return
	}
	// The reply of before dan-results: no scores.
	answer := map[string]any{"attempt": reply.Attempt, "profile": reply.Profile}
	if reply.ProfileRejected != "" {
		answer["profileRejected"] = reply.ProfileRejected
	}
	if reply.ProfileError != "" {
		answer["profileError"] = reply.ProfileError
	}
	web.Respond(w, 200, answer)
}

// saveDanAttempt keeps an attempt of user's under key: with its scores (together, dan-results)
// or with the number of songs played (dan-attempts).
func (s *Server) saveDanAttempt(ctx context.Context, u session, key string, body danAttemptBody, together bool) (danAttemptReply, error) {
	var none danAttemptReply
	// Each address takes its own form: scores with dan-results, a count with dan-attempts.
	if together != (body.Scores != nil) || together == (body.SongsPlayed != nil) {
		return none, web.NewProblem(422, "DAN_ATTEMPT_INVALID", "段位成绩无效")
	}
	played := len(body.Scores)
	if !together {
		played = *body.SongsPlayed
	}
	course := body.CourseID
	if !validID(course) || body.Verdict < 0 || body.Verdict > 6 || played < 0 || played > danMaxSongs {
		return none, web.NewProblem(422, "DAN_ATTEMPT_INVALID", "段位成绩无效")
	}
	for _, score := range body.Scores {
		if score == nil {
			continue
		}
		if !score.valid() {
			return none, web.NewProblem(422, "SCORE_INVALID", "段位里的成绩无效")
		}
		score.ReplayData = normalizeScoreReplay(score.ReplayData)
		score.normalize()
	}
	courses, err := s.loadDans(ctx, `d.id=$1`, course)
	if err != nil {
		return none, err
	}
	if len(courses) == 0 {
		return none, web.NewProblem(404, "DAN_NOT_FOUND", "段位不存在")
	}
	c := courses[0]
	// An attempt without scores digests as before they were sent with it.
	digest := web.Hash(strings.Join([]string{body.CourseID, strconv.Itoa(body.Verdict), strconv.Itoa(played)}, "|"))
	if together {
		payload, _ := json.Marshal(body.Scores)
		digest = web.Hash(digest + "|" + string(payload))
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return none, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "dan:"+u.User.ID+":"+key); err != nil {
		return none, err
	}
	var a DanAttempt
	var stored string
	var granted []byte
	saved := []*Score{}
	err = tx.QueryRow(ctx, `SELECT id,course_id,verdict,songs_played,submitted_at,payload_digest,granted FROM dan_attempts WHERE user_id=$1 AND idempotency_key=$2`, u.User.ID, key).
		Scan(&a.ID, &a.CourseID, &a.Verdict, &a.ScoreIDs, &a.SubmittedAt, &stored, &granted)
	if err == nil && stored != digest {
		return none, web.NewProblem(409, "IDEMPOTENCY_CONFLICT", "同一个 Idempotency-Key 对应了不同的成绩")
	}
	fresh := errors.Is(err, pgx.ErrNoRows)
	if fresh {
		// A new attempt. The scores first; the attempt takes their ids.
		ids := make([]*string, played)
		for i, score := range body.Scores {
			if score == nil {
				continue
			}
			id, err := s.saveDanAttemptScore(ctx, tx, u.User.ID, web.Hash("dan-score:"+key+":"+strconv.Itoa(i)), score)
			if err != nil {
				return none, err
			}
			ids[i] = id
		}
		err = tx.QueryRow(ctx, `INSERT INTO dan_attempts(id,course_id,user_id,idempotency_key,payload_digest,verdict,songs_played) VALUES($1,$2,$3,$4,$5,$6,$7)
 RETURNING id,course_id,verdict,songs_played,submitted_at`, web.NewID(), course, u.User.ID, key, digest, body.Verdict, ids).Scan(&a.ID, &a.CourseID, &a.Verdict, &a.ScoreIDs, &a.SubmittedAt)
		if err == nil && !together && played > 0 {
			err = tx.QueryRow(ctx, `UPDATE dan_attempts a SET songs_played=dan_attempt_scores(a.id) WHERE a.id=$1 RETURNING songs_played`, a.ID).Scan(&a.ScoreIDs)
		}
	}
	if err != nil {
		return none, err
	}
	if a.ScoreIDs == nil {
		a.ScoreIDs = []*string{}
	}
	a.SongsPlayed = len(a.ScoreIDs)
	// The scores as the game keeps them, for an attempt that came with them.
	for _, id := range a.ScoreIDs {
		if !together {
			break
		}
		if id == nil {
			saved = append(saved, nil)
			continue
		}
		score, err := readScore(tx.QueryRow(ctx, scoreSelect+` WHERE sc.id=$1`, *id))
		if err != nil {
			return none, err
		}
		saved = append(saved, &score)
	}
	// With an Awarder, what the attempt earns is recorded in this same transaction: the
	// attempt, its scores and its award are saved together or not at all, and a failure is
	// this request's failure, which the game retries with the same key.
	var refused *ProfileRejection
	if granted == nil && s.Config.Awards != nil {
		answer, err := s.Config.Awards.Grant(ctx, tx, danAward(c, a, u.User.ID))
		if errors.As(err, &refused) {
			err = nil
		} else if err == nil {
			granted = answer
			_, err = tx.Exec(ctx, `UPDATE dan_attempts SET granted=$2 WHERE id=$1`, a.ID, granted)
		}
		if err != nil {
			return none, err
		}
	}
	if fresh {
		s.rulesAfterDanAttempt(ctx, tx, u.User.ID, a)
	}
	if err = tx.Commit(ctx); err != nil {
		return none, err
	}
	reply := danAttemptReply{Attempt: a, Scores: saved}
	if granted != nil {
		reply.Profile = json.RawMessage(granted)
	} else if refused != nil {
		// This attempt will never be taken; without profileError the game stops sending it.
		reply.ProfileRejected = refused.Code
	} else if s.Config.Awards == nil && s.Config.Profile != nil {
		answer, err := s.Config.Profile.Award(ctx, danAward(c, a, u.User.ID))
		var rejected *ProfileRejection
		if errors.As(err, &rejected) {
			// Profile will never take this attempt; without profileError the game stops sending it.
			reply.ProfileRejected = rejected.Code
		} else if err != nil {
			reply.ProfileError = err.Error()
		} else {
			if _, err = s.DB.Exec(ctx, `UPDATE dan_attempts SET granted=$2 WHERE id=$1`, a.ID, []byte(answer)); err != nil {
				return none, err
			}
			reply.Profile = answer
		}
	}
	return reply, nil
}

// saveDanAttemptScore saves a score that came with its attempt, under the key the attempt gives
// it, and returns its id; nil when the block is gone, its chart is not published, the site
// cannot score it, or the block or the audio is not what the game played.
func (s *Server) saveDanAttemptScore(ctx context.Context, tx pgx.Tx, user, key string, v *danAttemptScore) (*string, error) {
	var published, scorable bool
	var chartHash, audioHash string
	err := tx.QueryRow(ctx, `SELECT `+publishedChart+`,d.good_points IS NOT NULL,COALESCE(d.content_hash,''),COALESCE(af.sha256,'')
	 FROM chart_difficulties d JOIN charts c ON c.id=d.chart_id LEFT JOIN chart_resources af ON af.id=c.audio_file WHERE d.id=$1 FOR SHARE OF c`, v.DifficultyID).
		Scan(&published, &scorable, &chartHash, &audioHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !published || !scorable || (v.ChartHash != "" && v.ChartHash != chartHash) || (v.AudioHash != "" && v.AudioHash != audioHash) {
		return nil, nil
	}
	payload, _ := json.Marshal(v.scoreSubmission)
	var id string
	// score and score_rank are worked out by the trigger scores_shinuchi.
	err = tx.QueryRow(ctx, `INSERT INTO scores(id,user_id,difficulty_id,good,ok,bad,drumroll,max_combo,idempotency_key,payload_digest,replay_data,clear_status,adlib,mines)
	 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) RETURNING id`,
		web.NewID(), user, v.DifficultyID, *v.Good, *v.OK, *v.Bad, *v.Drumroll, *v.MaxCombo, key, web.Hash(string(payload)), v.ReplayData, v.ClearStatus, v.adLibValue(), v.Mines).Scan(&id)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// danAward is what Profile is asked to record for an attempt: the course's 段位 (official
// courses only). What else passing it gives is given by rule (rulesAfterDanAttempt).
func danAward(c DanCourse, a DanAttempt, user string) AwardRequest {
	request := AwardRequest{Key: a.ID, UserID: user, CourseID: c.ID, Official: c.Official, Verdict: a.Verdict}
	for _, language := range []string{"ja", "zh", "en", "ko", "zh_tw"} {
		if title := c.Title[language]; title != "" {
			request.CourseTitle = title
			break
		}
	}
	var rewards danRewards
	json.Unmarshal(c.Rewards, &rewards)
	if c.Official && rewards.Dan != nil {
		request.Dan = rewards.Dan
	}
	return request
}

func init() {
	operations.Describe(DanCourse{}, "A 段位道場 course, in the shape of the game's `.otdan.json`: one to three chart blocks played in a row against pass conditions.")
	operations.Describe(DanSong{}, "A song of a course, the block the game plays with what the website shows of it.")
	operations.Describe(DanSongChart{}, "The block a course song plays, a chart's course and side.")
	operations.Describe(DanChange{}, "A request to change a fixed course's songs and exams.")
	operations.Describe(DanChangeReview{}, "A change request in the managers' queue, with its course as it is now.")
	operations.Describe(danSongInput{}, "A song of a course as the website sends it.")
}

// danOperations declares the 段位 courses.
func (s *Server) danOperations(api huma.API) {
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:   "createDan",
		Method:        http.MethodPost,
		Path:          "/dans",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Dans"},
		Summary:       "Publish a dan course",
		Description:   "Any signed-in player publishes a course; it starts neither official nor fixed. A player has at most 10 published courses that are not official. Every song must name a block (chart, course and side) that a published chart of this source has now. Without `code` a random free one is drawn.",
		Responses: map[string]*huma.Response{
			"201": {Description: "The course as published"},
			"409": operations.Problem("`DAN_LIMIT_REACHED` 10 non-official courses already, `DAN_CODE_TAKEN`"),
			"422": operations.Problem("`DAN_INVALID` title, colour, song count, chart ID or course, `DAN_REWARDS_INVALID`, `DAN_EXAMS_INVALID`, `DAN_SIDE_REQUIRED` a song without a valid side, `DAN_SONG_NOT_FOUND` no such block on a published chart or the block has no content hash yet, `DAN_CODE_INVALID`"),
		},
	}, true), s.createDan)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "updateDan",
		Method:      http.MethodPut,
		Path:        "/dans/{id}",
		Tags:        []string{"Dans"},
		Summary:     "Replace a dan course",
		Description: "Only the course's owner or a manager of the source. Replaces the whole course. An empty `code` keeps the course's code; a new one must be free (the old one is released). A fixed course takes a new title, colour, code, rewards and which songs are hidden, but its songs (chart, course and side, in order) and exams must be sent exactly as they are, otherwise the answer is `DAN_FIXED`: changing them is a change request (`POST /sources/{source}/dans/{id}/changes`).",
		Responses: map[string]*huma.Response{
			"200": {Description: "The course as saved"},
			"403": operations.Problem("`FORBIDDEN` neither the owner nor a manager, `CSRF_INVALID`"),
			"404": operations.Problem("`DAN_NOT_FOUND`"),
			"409": operations.Problem("`DAN_FIXED` songs or exams differ on a fixed course, `DAN_CODE_TAKEN`"),
			"422": operations.Problem("`DAN_INVALID`, `DAN_REWARDS_INVALID`, `DAN_EXAMS_INVALID`, `DAN_SIDE_REQUIRED`, `DAN_SONG_NOT_FOUND`, `DAN_CODE_INVALID` (as on creation)"),
		},
	}, true), s.updateDan)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "deleteDan",
		Method:      http.MethodDelete,
		Path:        "/dans/{id}",
		Tags:        []string{"Dans"},
		Summary:     "Delete a dan course",
		Description: "Only the course's owner or a manager of the source. The course leaves the lists; recorded attempts stay, a pending change request is withdrawn, and its code stays taken.",
		Responses: map[string]*huma.Response{
			"200": {Description: "Deleted"},
			"403": operations.Problem("`FORBIDDEN` neither the owner nor a manager, `CSRF_INVALID`"),
			"404": operations.Problem("`DAN_NOT_FOUND`"),
		},
	}, true), s.deleteDan)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "setDanOfficial",
		Method:      http.MethodPut,
		Path:        "/dans/{id}/official",
		Tags:        []string{"Dans"},
		Summary:     "Mark a dan course official",
		Description: "Only a manager of the source. Sets or clears the course's official mark. Official courses are listed first, appear in the game's own list, do not count toward their owner's limit of 10, and award the 段位 named in `rewards.dan`.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The mark as saved"},
			"403": operations.Problem("`FORBIDDEN` not a manager, `CSRF_INVALID`"),
			"404": operations.Problem("`DAN_NOT_FOUND`"),
		},
	}, true), s.markDanOfficial)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "fixDan",
		Method:      http.MethodPost,
		Path:        "/dans/{id}/fix",
		Tags:        []string{"Dans"},
		Summary:     "Fix a dan course's songs",
		Description: "Only the course's owner or a manager of the source. Fixes the course from now: its songs and exams then change only through a change request a manager approves. Every song must be available (`available` true). Only a fixed course can be named by a reward rule, and only attempts made since it was fixed count. No request body.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The course, now fixed"},
			"403": operations.Problem("`FORBIDDEN` neither the owner nor a manager, `CSRF_INVALID`"),
			"404": operations.Problem("`DAN_NOT_FOUND`"),
			"409": operations.Problem("`DAN_FIXED` already fixed, `DAN_CHANGED` the course was edited meanwhile; reload and retry"),
			"422": operations.Problem("`DAN_NOT_PLAYABLE` a song is no longer available"),
		},
	}, true), s.fixDan)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "unfixDan",
		Method:      http.MethodDelete,
		Path:        "/dans/{id}/fix",
		Tags:        []string{"Dans"},
		Summary:     "Undo the fixing of a course",
		Description: "Only a manager of the source. The course is no longer fixed and its owner edits it freely again. A pending change request is withdrawn. Fixing it again starts anew: only attempts after the new fixing count for reward rules.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The course, no longer fixed"},
			"403": operations.Problem("`FORBIDDEN` not a manager, `CSRF_INVALID`"),
			"404": operations.Problem("`DAN_NOT_FOUND`"),
		},
	}, true), s.unfixDan)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:   "requestDanChange",
		Method:        http.MethodPost,
		Path:          "/dans/{id}/changes",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Dans"},
		Summary:       "Request a change to a fixed course",
		Description:   "Only the course's owner or a manager of the source. Asks for new songs and exams for a fixed course, with a reason; a manager then approves or returns it (`POST /sources/{source}/dan-changes/{change}/decision`). One request waits at a time, and it must differ from the course as it is.",
		Responses: map[string]*huma.Response{
			"201": {Description: "The request, now pending"},
			"403": operations.Problem("`FORBIDDEN` neither the owner nor a manager, `CSRF_INVALID`"),
			"404": operations.Problem("`DAN_NOT_FOUND`"),
			"409": operations.Problem("`DAN_NOT_FIXED` the course is not fixed, edit it directly, `DAN_CHANGE_PENDING` a request is already waiting"),
			"422": operations.Problem("`DAN_CHANGE_INVALID` reason missing or over 500 characters, `DAN_INVALID`, `DAN_EXAMS_INVALID`, `DAN_SIDE_REQUIRED`, `DAN_SONG_NOT_FOUND`, `DAN_CHANGE_EMPTY` same songs and exams as now"),
		},
	}, true), s.requestDanChange)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "withdrawDanChange",
		Method:      http.MethodDelete,
		Path:        "/dans/{id}/changes/{change}",
		Tags:        []string{"Dans"},
		Summary:     "Withdraw a pending change request",
		Description: "Only the course's owner or a manager of the source. Withdraws the course's request while it is still pending.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The request, now withdrawn"},
			"403": operations.Problem("`FORBIDDEN` neither the owner nor a manager, `CSRF_INVALID`"),
			"404": operations.Problem("`DAN_NOT_FOUND`, `DAN_CHANGE_NOT_FOUND` no pending request of that ID on this course"),
		},
	}, true), s.withdrawDanChange)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "decideDanChange",
		Method:      http.MethodPost,
		Path:        "/dan-changes/{change}/decision",
		Tags:        []string{"Dans"},
		Summary:     "Approve or return a change request",
		Description: "Only a manager of the source. Approving gives the course the songs and exams asked for, which must still be blocks published charts have; the course stays fixed from when it was (`fixedAt` does not move), so earlier attempts still count. Returning leaves the course as it is and needs a reply. Either way the course's owner gets a `dan_change_result` notification.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The request as decided (`approved` or `returned`)"},
			"403": operations.Problem("`FORBIDDEN` not a manager, `CSRF_INVALID`"),
			"404": operations.Problem("`DAN_CHANGE_NOT_FOUND` no pending request of that ID on a published course"),
			"422": operations.Problem("`DAN_CHANGE_REPLY_INVALID` reply over 500 characters, or missing when returning; when approving a request whose songs no longer hold: `DAN_INVALID`, `DAN_EXAMS_INVALID`, `DAN_SIDE_REQUIRED`, `DAN_SONG_NOT_FOUND`"),
		},
	}, true), s.decideDanChange)
	operations.Register(api, huma.Operation{
		OperationID: "listDans",
		Method:      http.MethodGet,
		Path:        "/dans",
		Tags:        []string{"Dans"},
		Summary:     "List dan courses",
		Description: "Every published 段位 course of the source, official ones first, then the newest first (at most 500). Which chart a hidden song is (`chart.id`, titles and translations) is blanked for everyone but the course's owner and the source's managers; its course, side and level stay. `myVote` is always 0 here; it is filled by the detail route only.",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "The courses"},
		},
	}, s.listDans)
	operations.Register(api, huma.Operation{
		OperationID: "getDan",
		Method:      http.MethodGet,
		Path:        "/dans/{id}",
		Tags:        []string{"Dans"},
		Summary:     "Get a dan course",
		Description: "One published course. Hidden songs are blanked as in the list, except for the course's owner and the source's managers. When signed in, `myVote` is the viewer's own vote.",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "The course"},
			"404": operations.Problem("`DAN_NOT_FOUND`"),
		},
	}, s.danDetail)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "listDanChanges",
		Method:      http.MethodGet,
		Path:        "/dans/{id}/changes",
		Tags:        []string{"Dans"},
		Summary:     "List a course's change requests",
		Description: "Only the course's owner or a manager of the source. The course's change requests in every state, newest first (at most 50).",
		Responses: map[string]*huma.Response{
			"200": {Description: "The requests"},
			"403": operations.Problem("`FORBIDDEN` neither the owner nor a manager"),
			"404": operations.Problem("`DAN_NOT_FOUND`"),
		},
	}, false), s.danChanges)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "listPendingDanChanges",
		Method:      http.MethodGet,
		Path:        "/dan-changes",
		Tags:        []string{"Dans"},
		Summary:     "List pending change requests",
		Description: "Only a manager of the source. The review queue: every pending change request of a published course, oldest first (at most 100), each with its course as it is now.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The queue"},
			"403": operations.Problem("`FORBIDDEN` not a manager"),
		},
	}, false), s.danChangeQueue)
}

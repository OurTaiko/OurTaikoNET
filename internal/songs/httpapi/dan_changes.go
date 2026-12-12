package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// Fixed 段位 courses (migration 0028_dan_lock). A course's maker fixes it; from then on its songs
// and conditions change only by a request (dan_changes) that a manager of the source approves or
// returns with a reply. An approved change is the managers' own: the course stays fixed from when
// it was fixed, and the attempts made before the change still count. Its name, colour and
// rewards, and which of its songs are hidden, stay the maker's to change (updateDan). A manager
// may undo the fixing; fixing it again starts anew. Only a fixed course is named by a rule that
// gives items for passing it (package rules, dan_clear), and only the attempts made since it was
// fixed count: what a clear of it means cannot change behind the rule's back.

// The states of a request.
const (
	danChangePending   = "pending"
	danChangeApproved  = "approved"
	danChangeReturned  = "returned"
	danChangeWithdrawn = "withdrawn"
)

// DanChange is a request to change a fixed course's songs and conditions, with the songs as they
// are asked to be (named as the charts are now).
type DanChange struct {
	ID          string          `json:"id"`
	CourseID    string          `json:"courseId" doc:"The course the request is about."`
	UserID      string          `json:"userId" doc:"The account that made the request."`
	Songs       []DanSong       `json:"songs" doc:"The songs asked for, named and levelled as their charts are now. Not blanked when hidden."`
	Exams       json.RawMessage `json:"exams" schema:"[]DanExam" doc:"The exams asked for."`
	Request     string          `json:"request" doc:"The requester's reason."`
	Status      string          `json:"status" enum:"pending,approved,returned,withdrawn"`
	ReviewerID  *string         `json:"reviewerId" nullable:"true" doc:"The manager who decided it; null until decided, and for a withdrawn request."`
	Reply       string          `json:"reply" doc:"The manager's reply; empty when none."`
	CreatedAt   time.Time       `json:"createdAt"`
	DecidedAt   *time.Time      `json:"decidedAt" nullable:"true" doc:"When it was approved, returned or withdrawn; null while pending."`
	rawSongs    []byte
	courseOwner string
}

// danSongsJSON is songs as a request keeps them.
func danSongsJSON(songs []danSongInput) []byte {
	if songs == nil {
		songs = []danSongInput{}
	}
	raw, _ := json.Marshal(songs)
	return raw
}

// sameDanSongs says whether in names the course's songs (by chart, course and side, in order)
// and conditions as they are: what a fixed course must be sent as.
func sameDanSongs(ctx context.Context, tx pgx.Tx, course string, storedExams []byte, in danInput) (bool, error) {
	rows, err := tx.Query(ctx, `SELECT chart_id,course,side FROM dan_course_songs WHERE course_id=$1 ORDER BY position`, course)
	if err != nil {
		return false, err
	}
	stored, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (danSongInput, error) {
		var s danSongInput
		return s, row.Scan(&s.ChartID, &s.Course, &s.Side)
	})
	if err != nil || len(stored) != len(in.Songs) {
		return false, err
	}
	for i, s := range stored {
		if s.ChartID != in.Songs[i].ChartID || s.Course != in.Songs[i].Course || s.Side != in.Songs[i].Side {
			return false, nil
		}
	}
	exams, ok := cleanDanExams(in.Exams, len(in.Songs))
	if !ok {
		return false, nil
	}
	var a, b any
	if json.Unmarshal(exams, &a) != nil || json.Unmarshal(storedExams, &b) != nil {
		return false, nil
	}
	return reflect.DeepEqual(a, b), nil
}

// danChangeColumns are a request's columns as scanDanChange reads them, of dan_changes c joined to
// its course d.
const danChangeColumns = `c.id,c.course_id,c.user_id,c.songs,c.exams,c.request,c.status,c.reviewer_id,c.reply,c.created_at,c.decided_at,d.owner_id`

func scanDanChange(row pgx.Row) (DanChange, error) {
	var c DanChange
	err := row.Scan(&c.ID, &c.CourseID, &c.UserID, &c.rawSongs, &c.Exams, &c.Request, &c.Status, &c.ReviewerID, &c.Reply, &c.CreatedAt, &c.DecidedAt, &c.courseOwner)
	return c, err
}

// readDanChanges reads the requests query selects (danChangeColumns) with their songs named.
func (s *Server) readDanChanges(ctx context.Context, query string, args ...any) ([]DanChange, error) {
	rows, err := s.DB.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	changes, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (DanChange, error) { return scanDanChange(row) })
	if err != nil {
		return nil, err
	}
	for i := range changes {
		if changes[i].Songs, err = s.nameDanSongs(ctx, changes[i].rawSongs); err != nil {
			return nil, err
		}
	}
	return changes, nil
}

// nameDanSongs is the songs a request keeps as a course shows them: each block with its chart's
// names and level as they are now, Valid when the block is there with content to play.
func (s *Server) nameDanSongs(ctx context.Context, raw []byte) ([]DanSong, error) {
	rows, err := s.DB.Query(ctx, `SELECT e.v->>'chartId',e.v->>'course',e.v->>'side',COALESCE((e.v->>'hidden')::boolean,false),
 COALESCE(c.title,''),COALESCE(c.subtitle,''),COALESCE(c.title_translations,'{}'::jsonb),COALESCE(c.subtitle_translations,'{}'::jsonb),
 COALESCE(b.level,0),COALESCE(b.content_hash IS NOT NULL,false),COALESCE(c.status='published' AND b.content_hash IS NOT NULL,false)
 FROM jsonb_array_elements($1::jsonb) WITH ORDINALITY e(v,n)
 LEFT JOIN charts c ON c.id=e.v->>'chartId'
 LEFT JOIN chart_difficulties b ON b.chart_id=c.id AND b.course=e.v->>'course' AND b.side=e.v->>'side'
 ORDER BY e.n`, raw)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (DanSong, error) {
		var song DanSong
		err := row.Scan(&song.Chart.ID, &song.Chart.Course, &song.Chart.Side, &song.Hidden, &song.Title, &song.Subtitle,
			&song.TitleTranslations, &song.SubtitleTranslations, &song.Level, &song.Valid, &song.Available)
		return song, err
	})
}

// danReviewerOf is who a request for a manager's work on 段位 changes is from, as an
// operation's error: 401 or 403 for anyone but the source's managers.
func (s *Server) danReviewerOf(r *http.Request, csrf bool) (session, error) {
	v, e := s.signedIn(r, csrf)
	if e == nil && !v.User.IsAdmin {
		e = web.NewProblem(http.StatusForbidden, "FORBIDDEN", "只有曲库管理员可以处理段位修改申请")
	}
	return v, e
}

// fixDan is POST /api/dans/{id}/fix, by the course's maker or a manager: the course is fixed from
// now. Every song must be playable: a course that cannot be played is not worth fixing.
func (s *Server) fixDan(ctx context.Context, in *DanRef) (*operations.Answer[DanCourse], error) {
	if _, err := s.ownDanChange(ctx, in.ID); err != nil {
		return nil, err
	}
	id := in.ID
	courses, err := s.loadDans(ctx, `d.id=$1`, id)
	if err == nil && len(courses) == 0 {
		err = errNoDan
	}
	if err != nil {
		return nil, err
	}
	if courses[0].FixedAt != nil {
		return nil, web.NewProblem(409, "DAN_FIXED", "段位已经固定了曲目")
	}
	if !danPlayable(courses[0]) {
		return nil, web.NewProblem(422, "DAN_NOT_PLAYABLE", "段位里有无法游玩的歌曲，请先修改曲目")
	}
	tag, err := s.DB.Exec(ctx, `UPDATE dan_courses SET fixed_at=now(),updated_at=now() WHERE id=$1 AND fixed_at IS NULL AND updated_at=$2`, id, courses[0].UpdatedAt)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		// Changed between the reading and the fixing: what was checked is not what would be fixed.
		return nil, web.NewProblem(409, "DAN_CHANGED", "段位刚刚被修改过，请刷新后重试")
	}
	return s.danAnswer(ctx, id)
}

// unfixDan is DELETE /api/dans/{id}/fix, by a manager: the course is no longer fixed, and its
// maker changes it freely. A request waiting is withdrawn. The rules that name it give nothing
// until it is fixed again, and then count only the attempts since.
func (s *Server) unfixDan(ctx context.Context, in *DanRef) (*operations.Answer[DanCourse], error) {
	if _, err := s.danReviewerOf(operations.Request(ctx), true); err != nil {
		return nil, err
	}
	var found bool
	err := s.DB.QueryRow(ctx, `WITH d AS (UPDATE dan_courses SET fixed_at=NULL,updated_at=now() WHERE id=$1 AND status='published' RETURNING id),
 w AS (UPDATE dan_changes SET status='withdrawn',decided_at=now() WHERE course_id IN (SELECT id FROM d) AND status='pending')
 SELECT EXISTS(SELECT 1 FROM d)`, in.ID).Scan(&found)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, errNoDan
	}
	return s.danAnswer(ctx, in.ID)
}

type listDanChangesResponse struct {
	Changes []DanChange `json:"changes"`
}

type listPendingDanChangesResponse struct {
	Changes []DanChangeReview `json:"changes"`
}

// danChanges is GET /api/dans/{id}/changes, for the course's maker or a manager: its requests,
// newest first.
func (s *Server) danChanges(ctx context.Context, in *DanRef) (*operations.Answer[listDanChangesResponse], error) {
	id, err := s.ownDanRead(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	changes, err := s.readDanChanges(ctx, `SELECT `+danChangeColumns+` FROM dan_changes c JOIN dan_courses d ON d.id=c.course_id
 WHERE c.course_id=$1 ORDER BY c.created_at DESC,c.id LIMIT 50`, id)
	if err != nil {
		return nil, err
	}
	return operations.With(listDanChangesResponse{changes}), nil
}

// ownDanRead is ownDan for an operation that changes nothing: the course, as an error 404
// unless it is published and 403 unless the caller is its maker or a manager.
func (s *Server) ownDanRead(ctx context.Context, id string) (string, error) {
	_, err := s.ownDan(ctx, id, false, "只有创建者或管理员可以查看")
	return id, err
}

// requestDanChange is POST /api/dans/{id}/changes {songs, exams, request}, by the maker of a fixed
// course or a manager: the songs and conditions it should have, and why. One waits at a time.
func (s *Server) requestDanChange(ctx context.Context, in *requestDanChangeInput) (*operations.Answer[DanChange], error) {
	u, err := s.ownDanChange(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	id := in.ID
	body, err := in.Body.Read()
	if err != nil {
		return nil, err
	}
	body.Request = strings.TrimSpace(body.Request)
	if body.Request == "" || utf8.RuneCountInString(body.Request) > 500 {
		return nil, web.NewProblem(422, "DAN_CHANGE_INVALID", "请用 1–500 字说明修改的理由")
	}
	songs, exams, err := s.checkDanSongs(ctx, body.Songs, body.Exams)
	if err != nil {
		return nil, err
	}
	kept := make([]danSongInput, len(songs))
	for i, song := range songs {
		kept[i] = danSongInput{ChartID: song.chartID, Course: song.course, Side: song.side, Hidden: song.hidden}
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var fixed bool
	var stored []byte
	if err = tx.QueryRow(ctx, `SELECT fixed_at IS NOT NULL,exams FROM dan_courses WHERE id=$1 FOR SHARE`, id).Scan(&fixed, &stored); err != nil {
		return nil, err
	}
	if !fixed {
		return nil, web.NewProblem(409, "DAN_NOT_FIXED", "段位没有固定曲目，可以直接修改")
	}
	same, err := sameDanSongs(ctx, tx, id, stored, danInput{Songs: kept, Exams: exams})
	if err != nil {
		return nil, err
	}
	if same {
		return nil, web.NewProblem(422, "DAN_CHANGE_EMPTY", "申请的曲目和合格条件与现在相同")
	}
	change := web.NewID()
	_, err = tx.Exec(ctx, `INSERT INTO dan_changes(id,course_id,user_id,songs,exams,request) VALUES($1,$2,$3,$4,$5,$6)`, change, id, u.User.ID, danSongsJSON(kept), exams, body.Request)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "dan_changes_pending" {
		return nil, web.NewProblem(409, "DAN_CHANGE_PENDING", "已有一个等待审核的修改申请")
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return nil, err
	}
	return s.danChangeAnswer(ctx, change)
}

type danChangeRequest struct {
	Songs   []danSongInput  `json:"songs" schema:"[]DanSongInput" minItems:"1" maxItems:"3"`
	Exams   json.RawMessage `json:"exams" schema:"[]DanExam" minItems:"1" maxItems:"4"`
	Request string          `json:"request" minLength:"1" maxLength:"500" doc:"Why the change is asked for; 1–500 characters after trimming."`
}

type requestDanChangeInput struct {
	DanRef
	Body operations.Late[danChangeRequest]
}

// DanChangeRef names a request to change a course.
type DanChangeRef struct {
	Change string `path:"change" doc:"The change request's ID."`
}

// danChangeAnswer is the request as it is now.
func (s *Server) danChangeAnswer(ctx context.Context, id string) (*operations.Answer[DanChange], error) {
	changes, err := s.readDanChanges(ctx, `SELECT `+danChangeColumns+` FROM dan_changes c JOIN dan_courses d ON d.id=c.course_id WHERE c.id=$1`, id)
	if err == nil && len(changes) == 0 {
		err = errors.New("dan change " + id + " not found after saving it")
	}
	if err != nil {
		return nil, err
	}
	return operations.With(changes[0]), nil
}

// withdrawDanChange is DELETE /api/dans/{id}/changes/{change}, by the course's maker or a
// manager: a request waiting is withdrawn.
func (s *Server) withdrawDanChange(ctx context.Context, in *withdrawDanChangeInput) (*operations.Answer[DanChange], error) {
	if _, err := s.ownDanChange(ctx, in.ID); err != nil {
		return nil, err
	}
	tag, err := s.DB.Exec(ctx, `UPDATE dan_changes SET status='withdrawn',decided_at=now() WHERE id=$1 AND course_id=$2 AND status='pending'`, in.Change, in.ID)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, errNoDanChange
	}
	return s.danChangeAnswer(ctx, in.Change)
}

type withdrawDanChangeInput struct {
	DanRef
	DanChangeRef
}

var errNoDanChange = web.NewProblem(http.StatusNotFound, "DAN_CHANGE_NOT_FOUND", "没有等待审核的这个申请")

// DanChangeReview is a request in the managers' queue, with its course as it is now.
type DanChangeReview struct {
	DanChange
	Course DanCourse `json:"course"`
}

// danChangeQueue is GET /api/dan-changes, for managers: the requests waiting, oldest first, each
// with its course as it is now.
func (s *Server) danChangeQueue(ctx context.Context, _ *struct{}) (*operations.Answer[listPendingDanChangesResponse], error) {
	if _, err := s.danReviewerOf(operations.Request(ctx), false); err != nil {
		return nil, err
	}
	changes, err := s.readDanChanges(ctx, `SELECT `+danChangeColumns+` FROM dan_changes c JOIN dan_courses d ON d.id=c.course_id
 WHERE c.status='pending' AND d.status='published' ORDER BY c.created_at,c.id LIMIT 100`)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, c := range changes {
		ids = append(ids, c.CourseID)
	}
	courses, err := s.loadDans(ctx, `d.id=ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	byID := map[string]DanCourse{}
	for _, c := range courses {
		byID[c.ID] = c
	}
	queue := []DanChangeReview{}
	for _, c := range changes {
		if course, ok := byID[c.CourseID]; ok {
			queue = append(queue, DanChangeReview{DanChange: c, Course: course})
		}
	}
	return operations.With(listPendingDanChangesResponse{queue}), nil
}

// decideDanChange is POST /api/dan-changes/{change}/decision {approve, reply}, by a manager.
// Approving it gives the course the songs and conditions asked for, which must still be blocks
// the charts have; the course stays fixed from when it was (fixed_at does not move), so the
// attempts before still count for its rules. Returning it needs a reply. Either way the
// course's maker is told.
func (s *Server) decideDanChange(ctx context.Context, req *decideDanChangeInput) (*operations.Answer[DanChange], error) {
	v, err := s.danReviewerOf(operations.Request(ctx), true)
	if err != nil {
		return nil, err
	}
	in, err := req.Body.Read()
	if err != nil {
		return nil, err
	}
	in.Reply = strings.TrimSpace(in.Reply)
	if utf8.RuneCountInString(in.Reply) > 500 || (!in.Approve && in.Reply == "") {
		return nil, web.NewProblem(422, "DAN_CHANGE_REPLY_INVALID", "退回申请需要 1–500 字的回复")
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	id := req.Change
	change, err := scanDanChange(tx.QueryRow(ctx, `SELECT `+danChangeColumns+` FROM dan_changes c JOIN dan_courses d ON d.id=c.course_id
 WHERE c.id=$1 AND c.status='pending' AND d.status='published' FOR UPDATE OF c,d`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNoDanChange
	}
	if err != nil {
		return nil, err
	}
	status := danChangeReturned
	if in.Approve {
		status = danChangeApproved
		var asked []danSongInput
		if err = json.Unmarshal(change.rawSongs, &asked); err != nil {
			return nil, err
		}
		songs, exams, err := s.checkDanSongs(ctx, asked, change.Exams)
		if err != nil {
			return nil, err
		}
		if err = s.saveDanSongs(ctx, tx, change.CourseID, songs); err != nil {
			return nil, err
		}
		if _, err = tx.Exec(ctx, `UPDATE dan_courses SET exams=$2,updated_at=now() WHERE id=$1`, change.CourseID, exams); err != nil {
			return nil, err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE dan_changes SET status=$2,reviewer_id=$3,reply=$4,decided_at=now() WHERE id=$1`, id, status, v.User.ID, in.Reply); err != nil {
		return nil, err
	}
	err = notify(ctx, tx, Notice{Recipient: change.courseOwner, Kind: "dan_change_result", Actor: v.User.ID, DanID: change.CourseID,
		Data: map[string]any{"approved": in.Approve, "reply": in.Reply}})
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return nil, err
	}
	return s.danChangeAnswer(ctx, id)
}

type decideDanChangeRequest struct {
	Approve bool   `json:"approve" required:"false" default:"false" doc:"true approves the request; false returns it."`
	Reply   string `json:"reply" required:"false" maxLength:"500" doc:"Words for the owner, trimmed; required (1–500 characters) when returning."`
}

type decideDanChangeInput struct {
	DanChangeRef
	Body operations.Late[decideDanChangeRequest]
}

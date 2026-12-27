package dans

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"ourtaiko.dev/net/internal/notices"
	"ourtaiko.dev/net/internal/web"
)

// Fixed courses. A course's maker fixes it; from then on its songs and conditions change only by
// a request (dan_changes) that a manager approves or returns with a reply. An approved change is
// the managers' own: the course stays fixed from when it was fixed, and the attempts made before
// the change still count. Its name, colour and rewards, and which of its songs are hidden, stay
// the maker's to change (update). A manager may undo the fixing; fixing it again starts anew.
// Only a fixed course is named by a rule that gives items for passing it (package rules,
// dan_clear), and only the attempts made since it was fixed count: what a clear of it means
// cannot change behind the rule's back. A locked course takes no request: the site's
// administrator changes it.

// Change is a request to change a fixed course's songs and conditions, with the songs as they
// are asked to be (named as the charts are now).
type Change struct {
	ID         string          `json:"id"`
	CourseID   string          `json:"courseId" doc:"The course the request is about."`
	UserID     string          `json:"userId" doc:"The account that made the request."`
	Songs      []Song          `json:"songs" doc:"The songs asked for, named and levelled as their charts are now. Not blanked when hidden."`
	Exams      json.RawMessage `json:"exams" schema:"[]DanExam" doc:"The exams asked for."`
	Request    string          `json:"request" doc:"The requester's reason."`
	Status     string          `json:"status" enum:"pending,approved,returned,withdrawn"`
	ReviewerID *string         `json:"reviewerId" nullable:"true" doc:"The manager who decided it; null until decided, and for a withdrawn request."`
	Reply      string          `json:"reply" doc:"The manager's reply; empty when none."`
	CreatedAt  time.Time       `json:"createdAt"`
	DecidedAt  *time.Time      `json:"decidedAt" nullable:"true" doc:"When it was approved, returned or withdrawn; null while pending."`
}

// ChangeReview is a request in the managers' queue, with its course as it is now.
type ChangeReview struct {
	Change
	Course Course `json:"course"`
}

var errNoChange = web.NewProblem(http.StatusNotFound, "DAN_CHANGE_NOT_FOUND", "没有等待审核的这个申请")

// readChanges reads the requests c of the courses d that rest selects, with their songs named.
func (s *Service) readChanges(ctx context.Context, rest string, args ...any) ([]Change, error) {
	rows, err := s.DB.Query(ctx, `SELECT c.id,c.course_id,c.user_id,c.songs,c.exams,c.request,c.status,c.reviewer_id,c.reply,c.created_at,c.decided_at
 FROM dan_changes c JOIN dan_courses d ON d.id=c.course_id `+rest, args...)
	if err != nil {
		return nil, err
	}
	asked := []json.RawMessage{}
	changes, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Change, error) {
		var c Change
		var songs json.RawMessage
		err := row.Scan(&c.ID, &c.CourseID, &c.UserID, &songs, &c.Exams, &c.Request, &c.Status, &c.ReviewerID, &c.Reply, &c.CreatedAt, &c.DecidedAt)
		asked = append(asked, songs)
		return c, err
	})
	if err != nil {
		return nil, err
	}
	for i := range changes {
		if changes[i].Songs, err = s.nameSongs(ctx, asked[i]); err != nil {
			return nil, err
		}
	}
	return changes, nil
}

// nameSongs is the songs a request keeps as a course shows them, Valid when the block is there
// with content to play.
func (s *Service) nameSongs(ctx context.Context, raw json.RawMessage) ([]Song, error) {
	rows, err := s.DB.Query(ctx, `SELECT `+songColumns(`COALESCE(c.hashed,false)`)+`
 FROM (SELECT v->>'source' AS source,v->>'chartId' AS chart_id,v->>'course' AS course,v->>'side' AS side,COALESCE((v->>'hidden')::boolean,false) AS hidden,n
  FROM jsonb_array_elements($1::jsonb) WITH ORDINALITY e(v,n)) s`+songChart+` ORDER BY s.n`, raw)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Song, error) {
		var song Song
		return song, row.Scan(song.into()...)
	})
}

// changesOf is a course's requests, newest first.
func (s *Service) changesOf(ctx context.Context, id string) ([]Change, error) {
	return s.readChanges(ctx, `WHERE c.course_id=$1 ORDER BY c.created_at DESC,c.id LIMIT 50`, id)
}

func (s *Service) oneChange(ctx context.Context, id string) (Change, error) {
	changes, err := s.readChanges(ctx, `WHERE c.id=$1`, id)
	if err == nil && len(changes) == 0 {
		err = errNoChange
	}
	if err != nil {
		return Change{}, err
	}
	return changes[0], nil
}

// request asks for the songs and conditions a fixed course should have, and says why. One waits
// at a time.
func (s *Service) request(ctx context.Context, who Caller, id string, in ChangeInput) (Change, error) {
	reason := strings.TrimSpace(in.Request)
	if reason == "" || utf8.RuneCountInString(reason) > 500 {
		return Change{}, web.NewProblem(422, "DAN_CHANGE_INVALID", "请用 1–500 字说明修改的理由")
	}
	change := web.NewID()
	err := s.change(ctx, who, id, func(tx pgx.Tx, h held) error {
		if h.locked {
			return errLocked
		}
		if !h.fixed {
			return web.NewProblem(409, "DAN_NOT_FIXED", "段位没有固定曲目，可以直接修改")
		}
		stored, err := storedSongs(ctx, tx, id)
		if err != nil {
			return err
		}
		exams, err := s.checkSongs(ctx, tx, in.Songs, in.Exams, stored)
		if err != nil {
			return err
		}
		if same(stored, h.exams, in.Songs, exams) {
			return web.NewProblem(422, "DAN_CHANGE_EMPTY", "申请的曲目和合格条件与现在相同")
		}
		_, err = tx.Exec(ctx, `INSERT INTO dan_changes(id,course_id,user_id,songs,exams,request) VALUES($1,$2,$3,$4,$5,$6)`, change, id, who.ID, songsJSON(in.Songs), exams, reason)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "dan_changes_pending" {
			return web.NewProblem(409, "DAN_CHANGE_PENDING", "已有一个等待审核的修改申请")
		}
		return err
	})
	if err != nil {
		return Change{}, err
	}
	return s.oneChange(ctx, change)
}

// withdrawOne takes back a request of the course that is waiting.
func (s *Service) withdrawOne(ctx context.Context, id, change string) (Change, error) {
	tag, err := s.DB.Exec(ctx, `UPDATE dan_changes SET status='withdrawn',decided_at=now() WHERE id=$1 AND course_id=$2 AND status='pending'`, change, id)
	if err != nil {
		return Change{}, err
	}
	if tag.RowsAffected() == 0 {
		return Change{}, errNoChange
	}
	return s.oneChange(ctx, change)
}

// queue is the requests waiting, oldest first, each with its course as it is now.
func (s *Service) queue(ctx context.Context) ([]ChangeReview, error) {
	changes, err := s.readChanges(ctx, `WHERE c.status='pending' AND d.status='published' ORDER BY c.created_at,c.id LIMIT 100`)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, c := range changes {
		ids = append(ids, c.CourseID)
	}
	courses, err := s.load(ctx, s.DB, ` AND d.id=ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	byID := map[string]Course{}
	for _, c := range courses {
		byID[c.ID] = c
	}
	queue := []ChangeReview{}
	for _, c := range changes {
		if course, ok := byID[c.CourseID]; ok {
			queue = append(queue, ChangeReview{c, course})
		}
	}
	return queue, nil
}

// decide approves or returns a request. Approving it gives the course the songs and conditions
// asked for, which must still be blocks the charts have; the course stays fixed from when it was
// (fixed_at does not move), so the attempts before still count for its rules. Returning it needs
// a reply. Either way the course's maker is told.
func (s *Service) decide(ctx context.Context, who Caller, change string, in DecisionInput) (Change, error) {
	reply := strings.TrimSpace(in.Reply)
	if utf8.RuneCountInString(reply) > 500 || (!in.Approve && reply == "") {
		return Change{}, web.NewProblem(422, "DAN_CHANGE_REPLY_INVALID", "退回申请需要 1–500 字的回复")
	}
	var course string
	err := s.DB.QueryRow(ctx, `SELECT course_id FROM dan_changes WHERE id=$1`, change).Scan(&course)
	if errors.Is(err, pgx.ErrNoRows) {
		return Change{}, errNoChange
	}
	if err != nil {
		return Change{}, err
	}
	err = s.change(ctx, who, course, func(tx pgx.Tx, h held) error {
		var asked []SongInput
		var exams json.RawMessage
		err := tx.QueryRow(ctx, `SELECT songs,exams FROM dan_changes WHERE id=$1 AND status='pending' FOR UPDATE`, change).Scan(&asked, &exams)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoChange
		}
		if err != nil {
			return err
		}
		status := "returned"
		if in.Approve {
			status = "approved"
			stored, err := storedSongs(ctx, tx, course)
			if err != nil {
				return err
			}
			if exams, err = s.checkSongs(ctx, tx, asked, exams, stored); err != nil {
				return err
			}
			if err = saveSongs(ctx, tx, course, asked); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `UPDATE dan_courses SET exams=$2,updated_at=now() WHERE id=$1`, course, exams); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE dan_changes SET status=$2,reviewer_id=$3,reply=$4,decided_at=now() WHERE id=$1`, change, status, who.ID, reply); err != nil {
			return err
		}
		return s.Notices.Notify(ctx, tx, notices.Notice{Recipient: h.owner, Kind: "dan_change_result", Actor: who.ID, SubjectID: course,
			Data: map[string]any{"approved": in.Approve, "reply": reply}})
	})
	if errors.Is(err, errNoDan) {
		// Its course was deleted, and the request withdrawn with it.
		err = errNoChange
	}
	if err != nil {
		return Change{}, err
	}
	return s.oneChange(ctx, change)
}

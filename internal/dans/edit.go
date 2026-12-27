package dans

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/web"
)

// playerLimit is how many published courses a player may have outside the formal packs.
const playerLimit = 20

const (
	refuseChange = "只有创建者或管理员可以修改"
	refuseRead   = "只有创建者或管理员可以查看"
)

// own checks that who may reach the course id as its maker or a manager does: 404 unless it is
// published, 403 (refusal) for anyone else.
func (s *Service) own(ctx context.Context, who Caller, id, refusal string) error {
	var owner string
	err := pgx.ErrNoRows
	if danID.MatchString(id) {
		err = s.DB.QueryRow(ctx, `SELECT owner_id FROM dan_courses WHERE id=$1 AND status='published'`, id).Scan(&owner)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return errNoDan
	}
	if err == nil && owner != who.ID && !who.Manager {
		err = web.NewProblem(http.StatusForbidden, "FORBIDDEN", refusal)
	}
	return err
}

// held is a course whose row the transaction holds, as it is kept.
type held struct {
	id, owner, code string
	exams           json.RawMessage
	fixed, locked   bool
}

// packLock makes the changes of packs, and the administrator's of the courses in formal ones,
// one at a time: each is checked against all the formal packs there are.
func packLock(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('dan-packs',0))`)
	return err
}

// hold locks the published course id for a change by who, and refuses anyone but the site's
// administrator one that is locked by a formal pack. The row is held before the packs are looked
// at: a pack takes the rows of its courses first (savePack), so none can lock the course
// meanwhile.
func hold(ctx context.Context, tx pgx.Tx, who Caller, id string) (held, error) {
	h := held{id: id}
	if who.SiteAdmin {
		if err := packLock(ctx, tx); err != nil {
			return h, err
		}
	}
	err := tx.QueryRow(ctx, `SELECT owner_id,code,exams,fixed_at IS NOT NULL FROM dan_courses WHERE id=$1 AND status='published' FOR UPDATE`, id).Scan(&h.owner, &h.code, &h.exams, &h.fixed)
	if errors.Is(err, pgx.ErrNoRows) {
		return h, errNoDan
	}
	if err != nil {
		return h, err
	}
	if err = tx.QueryRow(ctx, `SELECT dan_is_locked($1)`, id).Scan(&h.locked); err != nil {
		return h, err
	}
	if h.locked && !who.SiteAdmin {
		return h, errLocked
	}
	return h, nil
}

// change makes a change of the course id by who in one transaction that holds it (hold).
func (s *Service) change(ctx context.Context, who Caller, id string, do func(tx pgx.Tx, h held) error) error {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	h, err := hold(ctx, tx, who, id)
	if err != nil {
		return err
	}
	if err = do(tx, h); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// saveSongs gives the course its songs, just checked. That a chart changed (changed_at) stays
// noted of a song that stays, until it is marked seen.
func saveSongs(ctx context.Context, tx pgx.Tx, course string, songs []SongInput) error {
	if _, err := tx.Exec(ctx, `DELETE FROM dan_course_songs WHERE course_id=$1 AND position>=$2`, course, len(songs)); err != nil {
		return err
	}
	for i, song := range songs {
		if _, err := tx.Exec(ctx, `INSERT INTO dan_course_songs AS o(course_id,position,source,chart_id,course,side,hidden,valid) VALUES($1,$2,$3,$4,$5,$6,$7,true)
 ON CONFLICT (course_id,position) DO UPDATE SET source=excluded.source,chart_id=excluded.chart_id,course=excluded.course,side=excluded.side,hidden=excluded.hidden,valid=true,
  changed_at=CASE WHEN (o.source,o.chart_id,o.course,o.side)=(excluded.source,excluded.chart_id,excluded.course,excluded.side) THEN o.changed_at END`,
			course, i, song.Source, song.ChartID, song.Course, song.Side, song.Hidden); err != nil {
			return err
		}
	}
	return nil
}

// withdraw takes back the requests to change the courses that are waiting.
func withdraw(ctx context.Context, tx pgx.Tx, courses ...string) error {
	_, err := tx.Exec(ctx, `UPDATE dan_changes SET status='withdrawn',decided_at=now() WHERE course_id=ANY($1) AND status='pending'`, courses)
	return err
}

// create publishes a course of who's: neither fixed nor in a pack.
func (s *Service) create(ctx context.Context, who Caller, in Input) (Course, error) {
	title, rewards, err := checkLook(in)
	if err != nil {
		return Course{}, err
	}
	exams, err := s.checkSongs(ctx, s.DB, in.Songs, in.Exams, nil)
	if err != nil {
		return Course{}, err
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return Course{}, err
	}
	defer tx.Rollback(ctx)
	// A player's courses one at a time, so two requests cannot both take the last place.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('dan-courses:'||$1,0))`, who.ID); err != nil {
		return Course{}, err
	}
	var count int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM dan_courses WHERE owner_id=$1 AND status='published' AND NOT dan_is_locked(id)`, who.ID).Scan(&count); err != nil {
		return Course{}, err
	}
	if count >= playerLimit {
		return Course{}, web.NewProblem(409, "DAN_LIMIT_REACHED", "每人最多发布 20 个未收入正式段位包的段位")
	}
	code, err := claimCode(ctx, tx, in.Code, "")
	if err != nil {
		return Course{}, err
	}
	id := web.NewID()
	if _, err = tx.Exec(ctx, `INSERT INTO dan_courses(id,owner_id,title,color,code,exams,rewards) VALUES($1,$2,$3,$4,$5,$6,$7)`, id, who.ID, title, in.Color, code, exams, rewards); err != nil {
		return Course{}, codeFailed(err)
	}
	if err = saveSongs(ctx, tx, id, in.Songs); err != nil {
		return Course{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Course{}, err
	}
	return s.one(ctx, s.DB, id)
}

// update is the course as its maker or a manager edits it. A fixed course takes its name,
// colour, code, rewards and which songs are hidden; its songs and conditions must be sent as
// they are (a change of them is a request, changes.go). A locked course is the site
// administrator's alone, who changes all of it: it keeps standing for a 段位 no other course of
// its formal packs stands for, and songs that are not touched are not checked again.
func (s *Service) update(ctx context.Context, who Caller, id string, in Input) (Course, error) {
	err := s.change(ctx, who, id, func(tx pgx.Tx, h held) error {
		title, rewards, err := checkLook(in)
		if err != nil {
			return err
		}
		stored, err := storedSongs(ctx, tx, id)
		if err != nil {
			return err
		}
		exams, unchanged := h.exams, same(stored, h.exams, in.Songs, in.Exams)
		switch {
		case unchanged && (h.fixed || h.locked):
			_, err = tx.Exec(ctx, `UPDATE dan_course_songs s SET hidden=(($2::jsonb)->(s.position::int)->>'hidden')::boolean WHERE s.course_id=$1`, id, songsJSON(in.Songs))
		case h.fixed && !h.locked:
			return web.NewProblem(409, "DAN_FIXED", "段位已固定曲目，修改曲目或合格条件需要提交申请")
		default:
			if exams, err = s.checkSongs(ctx, tx, in.Songs, in.Exams, stored); err == nil {
				err = saveSongs(ctx, tx, id, in.Songs)
			}
		}
		if err != nil {
			return err
		}
		code, err := claimCode(ctx, tx, in.Code, h.code)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE dan_courses SET title=$2,color=$3,exams=$4,rewards=$5,code=$6,updated_at=now() WHERE id=$1`, id, title, in.Color, exams, rewards, code); err != nil {
			return codeFailed(err)
		}
		if h.locked {
			return checkRanks(ctx, tx, id)
		}
		return nil
	})
	if err != nil {
		return Course{}, err
	}
	return s.one(ctx, s.DB, id)
}

// seen marks the changes of the course's charts up to a time as seen by the site's
// administrator: one that came after what they were shown stays.
func (s *Service) seen(ctx context.Context, id string, until time.Time) (Course, error) {
	if _, err := s.one(ctx, s.DB, id); err != nil {
		return Course{}, err
	}
	if _, err := s.DB.Exec(ctx, `UPDATE dan_course_songs SET changed_at=NULL WHERE course_id=$1 AND changed_at<=$2`, id, until); err != nil {
		return Course{}, err
	}
	return s.one(ctx, s.DB, id)
}

// checkRanks refuses a course that stands for no 段位, or for one that another course of a
// formal pack it is in stands for.
func checkRanks(ctx context.Context, tx pgx.Tx, course string) error {
	var ranked, taken bool
	if err := tx.QueryRow(ctx, `SELECT d.rewards ? 'dan',EXISTS(SELECT 1 FROM dan_pack_courses pc JOIN dan_packs p ON p.id=pc.pack_id AND p.formal
  JOIN dan_pack_courses oc ON oc.pack_id=p.id AND oc.course_id<>d.id JOIN dan_courses o ON o.id=oc.course_id
  WHERE pc.course_id=d.id AND o.rewards->'dan'=d.rewards->'dan')
 FROM dan_courses d WHERE d.id=$1`, course).Scan(&ranked, &taken); err != nil {
		return err
	}
	if !ranked {
		return web.NewProblem(422, "DAN_PACK_RANK_REQUIRED", "正式段位包里的段位必须选择段级")
	}
	if taken {
		return web.NewProblem(422, "DAN_PACK_RANK_TAKEN", "所在的正式段位包里已有相同段级的段位")
	}
	return nil
}

// remove takes a course off the lists and out of its packs; its attempts stay recorded. A
// request to change it that was waiting is withdrawn, and the rules that name it give nothing
// any more.
func (s *Service) remove(ctx context.Context, who Caller, id string) error {
	return s.change(ctx, who, id, func(tx pgx.Tx, h held) error {
		if _, err := tx.Exec(ctx, `UPDATE dan_courses SET status='deleted',updated_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		if err := withdraw(ctx, tx, id); err != nil {
			return err
		}
		return leavePacks(ctx, tx, id)
	})
}

// leavePacks takes a course that is no longer published or fixed out of every pack.
func leavePacks(ctx context.Context, tx pgx.Tx, id string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM dan_pack_courses WHERE course_id=$1`, id); err != nil {
		return err
	}
	return unlocked(ctx, tx, []string{id})
}

// unlocked settles the songs of the courses that no formal pack locks any more: from now on each
// is good while its block stays as it is at this moment, as when its maker picked it.
func unlocked(ctx context.Context, tx pgx.Tx, courses []string) error {
	_, err := tx.Exec(ctx, `UPDATE dan_course_songs SET valid=now_there.hashed,changed_at=NULL
 FROM (SELECT s.course_id AS course,s.position AS at,COALESCE(c.hashed,false) AS hashed FROM dan_course_songs s`+songChart+` WHERE s.course_id=ANY($1)) now_there
 WHERE course_id=now_there.course AND position=now_there.at AND NOT dan_is_locked(course_id)`, courses)
	return err
}

// fix fixes the course from now. Every song must be playable: a course that cannot be played is
// not worth fixing.
func (s *Service) fix(ctx context.Context, who Caller, id string) (Course, error) {
	err := s.change(ctx, who, id, func(tx pgx.Tx, h held) error {
		if h.fixed {
			return web.NewProblem(409, "DAN_FIXED", "段位已经固定了曲目")
		}
		c, err := s.one(ctx, tx, id)
		if err != nil {
			return err
		}
		if !c.playable() {
			return web.NewProblem(422, "DAN_NOT_PLAYABLE", "段位里有无法游玩的歌曲，请先修改曲目")
		}
		_, err = tx.Exec(ctx, `UPDATE dan_courses SET fixed_at=now(),updated_at=now() WHERE id=$1`, id)
		return err
	})
	if err != nil {
		return Course{}, err
	}
	return s.one(ctx, s.DB, id)
}

// unfix undoes the fixing: the course's maker changes it freely again, so it leaves its packs. A
// request waiting is withdrawn. The rules that name it give nothing until it is fixed again, and
// then count only the attempts since.
func (s *Service) unfix(ctx context.Context, who Caller, id string) (Course, error) {
	if !danID.MatchString(id) {
		return Course{}, errNoDan
	}
	err := s.change(ctx, who, id, func(tx pgx.Tx, h held) error {
		if _, err := tx.Exec(ctx, `UPDATE dan_courses SET fixed_at=NULL,updated_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		if err := withdraw(ctx, tx, id); err != nil {
			return err
		}
		return leavePacks(ctx, tx, id)
	})
	if err != nil {
		return Course{}, err
	}
	return s.one(ctx, s.DB, id)
}

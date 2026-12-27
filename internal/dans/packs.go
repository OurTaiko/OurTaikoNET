package dans

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/web"
)

// Pack is a set of courses shown together, in an order.
type Pack struct {
	ID          string            `json:"id" pattern:"^[0-9a-f]{32}$"`
	Title       map[string]string "json:\"title\" doc:\"The pack's name by language (`ja`, `en`, `zh`, `zh_tw`, `ko`); at least one, each at most 40 characters.\""
	Description map[string]string `json:"description" doc:"What the pack is, by language; may be empty, each at most 200 characters."`
	Formal      bool              "json:\"formal\" doc:\"A formal pack locks its courses, published or not. Once published, passing one of them gives the badge of its `rewards.dan`.\""
	Published   bool              `json:"published" doc:"False: only those who manage packs see it, and it gives no badges."`
	ReleasedOn  string            `json:"releasedOn" format:"date" doc:"The day it was released, YYYY-MM-DD; packs are listed the latest first."`
	CreatedAt   time.Time         `json:"createdAt"`
	UpdatedAt   time.Time         `json:"updatedAt"`
	Dans        []Course          `json:"dans" maxItems:"30" doc:"The courses in the pack's order."`
}

const maxPackCourses = 30

var errNoPack = web.NewProblem(http.StatusNotFound, "DAN_PACK_NOT_FOUND", "段位包不存在")

func packInvalid(message string) error { return web.NewProblem(422, "DAN_PACK_INVALID", message) }

// packs reads the packs p that where selects, the latest released first, each with its courses
// whole.
func (s *Service) packs(ctx context.Context, where string, args ...any) ([]Pack, error) {
	rows, err := s.DB.Query(ctx, `SELECT p.id,p.title,p.description,p.formal,p.published,p.released_on::text,p.created_at,p.updated_at,
 ARRAY(SELECT pc.course_id FROM dan_pack_courses pc WHERE pc.pack_id=p.id ORDER BY pc.position)
 FROM dan_packs p WHERE `+where+` ORDER BY p.released_on DESC,p.id`, args...)
	if err != nil {
		return nil, err
	}
	members, all := [][]string{}, []string{}
	packs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Pack, error) {
		p := Pack{Dans: []Course{}}
		var ids []string
		err := row.Scan(&p.ID, &p.Title, &p.Description, &p.Formal, &p.Published, &p.ReleasedOn, &p.CreatedAt, &p.UpdatedAt, &ids)
		members, all = append(members, ids), append(all, ids...)
		return p, err
	})
	if err != nil {
		return nil, err
	}
	courses, err := s.load(ctx, s.DB, ` AND d.id=ANY($1)`, all)
	if err != nil {
		return nil, err
	}
	byID := map[string]Course{}
	for _, c := range courses {
		byID[c.ID] = c
	}
	for i, ids := range members {
		for _, id := range ids {
			if c, ok := byID[id]; ok {
				// Each pack's own: what one viewer may not see is blanked in place (hide).
				c.Songs = slices.Clone(c.Songs)
				packs[i].Dans = append(packs[i].Dans, c)
			}
		}
	}
	return packs, nil
}

// PublishedPacks is what the game shows: every published pack, its hidden songs with their names.
func (s *Service) PublishedPacks(ctx context.Context) ([]Pack, error) {
	packs, err := s.packs(ctx, `p.published`)
	for _, p := range packs {
		forGame(p.Dans)
	}
	return packs, err
}

// shownPacks is the packs as r's website shows them; the ones not published only to managers.
// With an ID, that one.
func (s *Service) shownPacks(ctx context.Context, r *http.Request, id string) ([]Pack, error) {
	var who Caller
	if s.Visitor(r) != "" {
		var err error
		if who, err = s.viewer(r); err != nil {
			return nil, err
		}
	}
	packs, err := s.packs(ctx, `(p.published OR $1) AND ($2='' OR p.id=$2)`, who.Manager, id)
	if err != nil {
		return nil, err
	}
	for i := range packs {
		if err = s.hide(r, packs[i].Dans); err != nil {
			return nil, err
		}
	}
	return packs, nil
}

// PackInput is a pack as a manager sends it: the whole of it.
type PackInput struct {
	Title       map[string]string `json:"title" doc:"The name by language; keys from ja, en, zh, zh_tw, ko, each at most 40 characters. Values are trimmed, empty ones dropped; at least one must remain."`
	Description map[string]string `json:"description" required:"false" doc:"What the pack is, by language, each at most 200 characters; may be left out."`
	Formal      bool              `json:"formal" required:"false" default:"false" doc:"Only the site's administrator saves a formal pack, or one that was formal."`
	Published   bool              `json:"published" required:"false" default:"false"`
	ReleasedOn  string            `json:"releasedOn" format:"date" doc:"YYYY-MM-DD."`
	Dans        []string          `json:"dans" maxItems:"30" doc:"The IDs of its courses, in the pack's order."`
}

// savePack makes a pack (id empty) or replaces one with what in says.
//
// Ordinary packs are the managers', formal ones the site administrator's alone, as is making one
// formal or no longer. Every course must be published. An ordinary pack takes fixed courses. A
// formal pack takes at most one course for each 段位 and none without; a course must be playable
// as it enters, is fixed if it was not, and a request to change it is withdrawn. A course that
// leaves the last formal pack it was in is its maker's again, still fixed.
func (s *Service) savePack(ctx context.Context, who Caller, id string, in PackInput) (Pack, error) {
	title, ok := cleanTexts(in.Title, 40)
	if !ok || len(title) == 0 {
		return Pack{}, packInvalid("段位包需要名称，每种语言最多 40 字")
	}
	description, ok := cleanTexts(in.Description, 200)
	if !ok {
		return Pack{}, packInvalid("段位包的简介每种语言最多 200 字")
	}
	released, err := time.Parse(time.DateOnly, in.ReleasedOn)
	if err != nil {
		return Pack{}, packInvalid("段位包需要发布日期（YYYY-MM-DD）")
	}
	if len(in.Dans) > maxPackCourses {
		return Pack{}, packInvalid("一个段位包最多 30 个段位")
	}
	seen := map[string]bool{}
	for _, course := range in.Dans {
		if seen[course] {
			return Pack{}, packInvalid("同一个段位只能放一次")
		}
		seen[course] = true
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return Pack{}, err
	}
	defer tx.Rollback(ctx)
	if err = packLock(ctx, tx); err != nil {
		return Pack{}, err
	}
	before := []string{}
	if id == "" {
		if in.Formal && !who.SiteAdmin {
			return Pack{}, errFormal
		}
		id = web.NewID()
	} else if before, err = heldPack(ctx, tx, who, id, in.Formal); err != nil {
		return Pack{}, err
	}
	// The rows of the courses that enter and that leave are held, in one order and before
	// anything else is written, so that nobody edits one of them meanwhile (hold) and no chart of
	// theirs changes (net.dan_block_changed).
	if _, err = tx.Exec(ctx, `SELECT 1 FROM dan_courses WHERE id=ANY($1) ORDER BY id FOR UPDATE`, append(slices.Clone(before), in.Dans...)); err != nil {
		return Pack{}, err
	}
	// What a course is before this pack takes it: whether another formal pack locks it already,
	// and whether it can be played.
	entering, err := s.load(ctx, tx, ` AND d.id=ANY($1)`, in.Dans)
	if err != nil {
		return Pack{}, err
	}
	if len(entering) != len(in.Dans) {
		return Pack{}, packInvalid("段位包里有不存在或已删除的段位")
	}
	if err = checkEntering(entering, before, in.Formal); err != nil {
		return Pack{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO dan_packs(id,title,description,formal,published,released_on,updated_by) VALUES($1,$2,$3,$4,$5,$6,$7)
 ON CONFLICT (id) DO UPDATE SET title=excluded.title,description=excluded.description,formal=excluded.formal,published=excluded.published,released_on=excluded.released_on,
  updated_by=excluded.updated_by,updated_at=now()`,
		id, title, description, in.Formal, in.Published, released, who.ID); err != nil {
		return Pack{}, err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM dan_pack_courses WHERE pack_id=$1`, id); err != nil {
		return Pack{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO dan_pack_courses(pack_id,position,course_id) SELECT $1,n-1,c FROM unnest($2::text[]) WITH ORDINALITY e(c,n)`, id, in.Dans); err != nil {
		return Pack{}, err
	}
	if in.Formal {
		if _, err = tx.Exec(ctx, `UPDATE dan_courses SET fixed_at=now(),updated_at=now() WHERE id=ANY($1) AND fixed_at IS NULL`, in.Dans); err != nil {
			return Pack{}, err
		}
		if err = withdraw(ctx, tx, in.Dans...); err != nil {
			return Pack{}, err
		}
	}
	if err = unlocked(ctx, tx, before); err != nil {
		return Pack{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Pack{}, err
	}
	packs, err := s.packs(ctx, `p.id=$1`, id)
	if err == nil && len(packs) == 0 {
		err = errNoPack
	}
	if err != nil {
		return Pack{}, err
	}
	return packs[0], nil
}

var errFormal = web.NewProblem(http.StatusForbidden, "FORBIDDEN", "只有站点管理员可以管理正式段位包")

// heldPack locks the pack id for a change by who and gives the courses that are formal by it now
// (none, of a pack that is not formal). A change of a formal pack, or of one into a formal one
// (formal), is the site administrator's.
func heldPack(ctx context.Context, tx pgx.Tx, who Caller, id string, formal bool) ([]string, error) {
	var was bool
	var courses []string
	err := tx.QueryRow(ctx, `SELECT p.formal,ARRAY(SELECT pc.course_id FROM dan_pack_courses pc WHERE pc.pack_id=p.id AND p.formal) FROM dan_packs p WHERE p.id=$1 FOR UPDATE`, id).Scan(&was, &courses)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNoPack
	}
	if err == nil && (was || formal) && !who.SiteAdmin {
		err = errFormal
	}
	return courses, err
}

// checkEntering says whether the courses may be a pack's; before are those it already had as a
// formal pack.
func checkEntering(courses []Course, before []string, formal bool) error {
	ranks := map[int]string{}
	for _, c := range courses {
		if !formal {
			if c.FixedAt == nil {
				return web.NewProblem(422, "DAN_PACK_NOT_FIXED", fmt.Sprintf("「%s」还没有固定曲目，不能放进段位包", c.name()))
			}
			continue
		}
		rank := c.dan()
		if rank == nil {
			return web.NewProblem(422, "DAN_PACK_RANK_REQUIRED", fmt.Sprintf("「%s」没有选择段级，不能放进正式段位包", c.name()))
		}
		if other, ok := ranks[*rank]; ok {
			return web.NewProblem(422, "DAN_PACK_RANK_TAKEN", fmt.Sprintf("「%s」和「%s」的段级相同，一个正式段位包里每个段级最多一个", other, c.name()))
		}
		ranks[*rank] = c.name()
		if !slices.Contains(before, c.ID) && !c.playable() {
			return web.NewProblem(422, "DAN_PACK_NOT_PLAYABLE", fmt.Sprintf("「%s」里有无法游玩的歌曲，不能放进正式段位包", c.name()))
		}
	}
	return nil
}

// deletePack deletes a pack; its courses stay. Those of a formal pack are their makers' again.
func (s *Service) deletePack(ctx context.Context, who Caller, id string) error {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = packLock(ctx, tx); err != nil {
		return err
	}
	courses, err := heldPack(ctx, tx, who, id, false)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `SELECT 1 FROM dan_courses WHERE id=ANY($1) ORDER BY id FOR UPDATE`, courses); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM dan_packs WHERE id=$1`, id); err != nil {
		return err
	}
	if err = unlocked(ctx, tx, courses); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

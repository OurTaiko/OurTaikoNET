// Package grants is what the managers give by hand (net.reward_grants): titles and parts of the
// 3D Don, several at once, to the players they name, to every player there is, to the holders of
// an item or to the players who meet a condition now. Each act of giving is one grant, so that it
// can be looked back at (who got what, from whom, why) and taken back as a whole.
//
// A grant gives each of its items to each player of its audience who does not hold it: one award
// of the service "admin" per player and item, bound to the grant (awards.grant_id), from which
// the item's own table (user_titles, user_don_items) is written. A player who holds an item is
// passed over and gets no award for it. What a player is given is then told to them as a reward
// by the database's triggers (package rewards), unless the grant says not to (notify).
//
// A grant is for the players there are when it is made. Whoever comes later is given nothing by
// it: that is a rule's work (package rules).
//
// Taking a grant back removes what its awards gave from those who still have it by that award,
// and nothing else: not what a passed-over player held before, nor an item taken from a player
// and given them again some other way since. The grant and its awards stay as the record.
//
// Every statement names its schemas: the callers' connections differ in search_path.
package grants

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/donitems"
	"ourtaiko.dev/net/internal/files"
	"ourtaiko.dev/net/internal/rewards/rules"
)

// Service is the awards.service of what the managers give.
const Service = "admin"

// The kinds of item (as package rules has them).
const (
	KindTitle   = rules.ItemTitle
	KindDonItem = rules.ItemDonItem
)

// The limits of one grant.
const (
	MaxItems   = 20
	MaxPlayers = 500
	MaxNote    = 200
)

// Item is something a grant gives: a title by its ID, or a part of the 3D Don by its kind and
// number.
type Item struct {
	Kind    string `json:"kind"`
	TitleID string `json:"titleId,omitempty"`
	Part    string `json:"part,omitempty"`
	ID      int    `json:"id,omitempty"`
}

// Valid says whether i names one item of a kind there is. It does not look at whether the item
// exists.
func (i Item) Valid() bool {
	switch i.Kind {
	case KindTitle:
		return i.TitleID != "" && i.Part == "" && i.ID == 0
	case KindDonItem:
		return i.TitleID == "" && (donitems.Item{Part: i.Part, ID: i.ID}).Valid()
	}
	return false
}

// Key names the item as package rules does: "title:<id>" or "don:<part>:<number>".
func (i Item) Key() string {
	if i.Kind == KindTitle {
		return "title:" + i.TitleID
	}
	return "don:" + i.Part + ":" + strconv.Itoa(i.ID)
}

// held is how an item is held: its table (alias h) and the condition that a row of it is this
// item's, with the item's arguments from $first; the columns that say whose it is and since
// when; and the insert of the players of CTE a (user_id and the award's id).
type held struct {
	table, is, since string
	args             []any
	insert           string
	granted          string
}

func (i Item) held(first int) held {
	p := func(n int) string { return "$" + strconv.Itoa(first+n) }
	if i.Kind == KindTitle {
		return held{
			table: `net.user_titles`, is: `h.title_id=` + p(0) + `::text`, since: `h.granted_at`, args: []any{i.TitleID},
			insert:  `INSERT INTO net.user_titles(user_id,title_id,award_id) SELECT a.user_id,` + p(0) + `::text,a.id FROM a`,
			granted: `jsonb_build_object('titles',jsonb_build_array(` + p(0) + `::text))`,
		}
	}
	return held{
		table: `net.user_don_items`, is: `h.part=` + p(0) + `::text AND h.item_id=` + p(1) + `::int`, since: `h.acquired_at`, args: []any{i.Part, i.ID},
		insert:  `INSERT INTO net.user_don_items(user_id,part,item_id,award_id) SELECT a.user_id,` + p(0) + `::text,` + p(1) + `::int,a.id FROM a`,
		granted: `jsonb_build_object('donItems',jsonb_build_array(jsonb_build_object('part',` + p(0) + `::text,'id',` + p(1) + `::int)))`,
	}
}

// The audiences of a grant.
const (
	Players   = "players"
	Everyone  = "everyone"
	Holders   = "holders"
	Condition = "condition"
)

// Audience is whom a grant is for: the Players named, Everyone there is, the Holders of Item, or
// those who meet Condition now.
type Audience struct {
	Kind      string           `json:"kind"`
	Players   []string         `json:"players,omitempty"`
	Item      *Item            `json:"item,omitempty"`
	Condition *rules.Condition `json:"condition,omitempty"`
}

// detail is what the grant keeps of its audience (reward_grants.audience_detail): the item or
// the condition. The players named are kept by the awards.
func (a Audience) detail() []byte {
	out := map[string]any{}
	switch a.Kind {
	case Holders:
		out["item"] = a.Item
	case Condition:
		out["condition"] = a.Condition
	}
	b, _ := json.Marshal(out)
	return b
}

// DB is a pool or a transaction.
type DB interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// ErrInvalid is a request for a grant that cannot be: its message says why, in the site's own
// words.
type ErrInvalid struct{ Code, Message string }

func (e *ErrInvalid) Error() string { return e.Code + ": " + e.Message }

func invalid(code, message string) error { return &ErrInvalid{code, message} }

// Check says whether items may be given together: one to MaxItems of them, each one valid and
// there, none twice. A title must be public (a private one is its maker's alone).
func Check(ctx context.Context, db DB, items []Item) error {
	if len(items) == 0 || len(items) > MaxItems {
		return invalid("GRANT_ITEMS_INVALID", "一次发放 1 到 20 个奖励")
	}
	seen := map[string]bool{}
	for _, it := range items {
		if !it.Valid() || seen[it.Key()] {
			return invalid("GRANT_ITEMS_INVALID", "奖励无效或重复")
		}
		seen[it.Key()] = true
		var ok bool
		var err error
		if it.Kind == KindTitle {
			var visibility string
			err = db.QueryRow(ctx, `SELECT visibility FROM net.titles WHERE id=$1 FOR SHARE`, it.TitleID).Scan(&visibility)
			if errors.Is(err, pgx.ErrNoRows) {
				return invalid("TITLE_NOT_FOUND", "称号不存在")
			}
			if err == nil && visibility != "public" {
				return invalid("TITLE_PRIVATE", "私有称号不能发放给其他玩家")
			}
		} else {
			err = db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM net.don_items WHERE part=$1 AND item_id=$2)`, it.Part, it.ID).Scan(&ok)
			if err == nil && !ok {
				return invalid("DON_ITEM_NOT_FOUND", "没有这件咚酱装扮")
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Of lists the players an audience is now, by ID. cond turns a condition into a rule (the
// rules' API knows the sources' categories). The built-in account is no player.
func Of(ctx context.Context, db DB, a Audience, cond func(rules.Condition) (rules.Rule, bool)) ([]string, error) {
	ids := func(sql string, args ...any) ([]string, error) {
		rows, err := db.Query(ctx, sql, args...)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowTo[string])
	}
	switch a.Kind {
	case Players:
		if len(a.Players) == 0 || len(a.Players) > MaxPlayers || a.Item != nil || a.Condition != nil {
			return nil, invalid("GRANT_AUDIENCE_INVALID", "选择 1 到 500 位玩家")
		}
		named := slices.Clone(a.Players)
		slices.Sort(named)
		named = slices.Compact(named)
		for _, id := range named {
			if !account.ValidSubject(id) || id == account.SystemUserID {
				return nil, invalid("USER_INVALID", "用户 ID 无效")
			}
		}
		// A player the site has not heard of yet may be named: Give makes their row, as the
		// tables' own triggers do for whoever is first seen in them.
		return named, nil
	case Everyone:
		if len(a.Players) > 0 || a.Item != nil || a.Condition != nil {
			return nil, invalid("GRANT_AUDIENCE_INVALID", "发放对象无效")
		}
		return ids(`SELECT id FROM net.users WHERE id<>$1 ORDER BY id`, account.SystemUserID)
	case Holders:
		if len(a.Players) > 0 || a.Item == nil || !a.Item.Valid() || a.Condition != nil {
			return nil, invalid("GRANT_AUDIENCE_INVALID", "发放对象无效")
		}
		h := a.Item.held(1)
		return ids(`SELECT h.user_id FROM `+h.table+` h WHERE `+h.is+` AND h.user_id<>'`+account.SystemUserID+`' ORDER BY h.user_id`, h.args...)
	case Condition:
		if len(a.Players) > 0 || a.Item != nil || a.Condition == nil {
			return nil, invalid("GRANT_AUDIENCE_INVALID", "发放对象无效")
		}
		rule, ok := cond(*a.Condition)
		if !ok {
			return nil, invalid("RULE_INVALID", "发放条件无效")
		}
		met, err := rules.Meeting(ctx, db, rule)
		return slices.DeleteFunc(met, func(id string) bool { return id == account.SystemUserID }), err
	}
	return nil, invalid("GRANT_AUDIENCE_INVALID", "发放对象无效")
}

// Count is what a grant would do with one item: how many of the players would be given it, and
// how many hold it already and would be passed over.
type Count struct {
	Give int `json:"give"`
	Skip int `json:"skip"`
}

// Preview counts, for each of items, the players who would be given it. It gives nothing.
func Preview(ctx context.Context, db DB, items []Item, players []string) ([]Count, error) {
	counts := make([]Count, len(items))
	for n, it := range items {
		h := it.held(2)
		err := db.QueryRow(ctx, `SELECT count(*)::int FROM `+h.table+` h WHERE h.user_id=ANY($1::text[]) AND `+h.is,
			append([]any{players}, h.args...)...).Scan(&counts[n].Skip)
		if err != nil {
			return nil, err
		}
		counts[n].Give = len(players) - counts[n].Skip
	}
	return counts, nil
}

// Request is a grant to make.
type Request struct {
	// By is the manager who gives (or the name of whatever does).
	By       string
	Items    []Item
	Audience Audience
	// Players is the audience as Of listed it.
	Players []string
	Notify  bool
	Note    string
}

// Give makes a grant and returns its ID and how many players got each of its items. Call it in
// a transaction, after Check: the grant and what it gives are one act.
func Give(ctx context.Context, db DB, q Request) (int64, []int, error) {
	if len([]rune(q.Note)) > MaxNote {
		return 0, nil, invalid("GRANT_NOTE_INVALID", "说明最多 200 个字")
	}
	items, _ := json.Marshal(q.Items)
	var id int64
	// given is written once the items are: the count of an item is how many awards gave it.
	err := db.QueryRow(ctx, `INSERT INTO net.reward_grants(created_by,note,audience,audience_detail,items,given,players,notify)
 VALUES($1,$2,$3,$4,$5,(SELECT COALESCE(jsonb_agg(0),'[]') FROM jsonb_array_elements($5::jsonb)),$6,$7) RETURNING id`,
		q.By, q.Note, q.Audience.Kind, q.Audience.detail(), items, len(q.Players), q.Notify).Scan(&id)
	if err != nil {
		return 0, nil, err
	}
	var known int
	if err = db.QueryRow(ctx, `WITH new AS (INSERT INTO net.users(id) SELECT unnest($1::text[]) ON CONFLICT DO NOTHING RETURNING 1) SELECT count(*)::int FROM new`, q.Players).Scan(&known); err != nil {
		return 0, nil, err
	}
	given := make([]int, len(q.Items))
	for n, it := range q.Items {
		h := it.held(5)
		err = db.QueryRow(ctx, `WITH a AS (INSERT INTO net.awards(service,request_key,user_id,granted,grant_id)
  SELECT '`+Service+`','grant:'||$1::bigint||':'||$2::int||':'||u.id,u.id,`+h.granted+`||jsonb_build_object('by',$4::text),$1
  FROM net.users u WHERE u.id=ANY($3::text[]) AND NOT EXISTS(SELECT 1 FROM `+h.table+` h WHERE h.user_id=u.id AND `+h.is+`)
  ON CONFLICT(service,request_key) DO NOTHING RETURNING id,user_id),
 t AS (`+h.insert+` ON CONFLICT DO NOTHING RETURNING 1)
 SELECT count(*)::int FROM t`, append([]any{id, n, q.Players, q.By}, h.args...)...).Scan(&given[n])
		if err != nil {
			return 0, nil, err
		}
	}
	counts, _ := json.Marshal(given)
	var same int64
	err = db.QueryRow(ctx, `UPDATE net.reward_grants SET given=$2 WHERE id=$1 RETURNING id`, id, counts).Scan(&same)
	return id, given, err
}

// ErrNotFound is a grant there is not, ErrRevoked one taken back already.
var (
	ErrNotFound = errors.New("grants: no such grant")
	ErrRevoked  = errors.New("grants: taken back already")
)

// Revoke takes a grant back: whatever its awards gave is taken from those who still have it by
// them (a part of the Don off its player too, as donitems.Take does), and a reward of it nobody
// saw goes with it (the tables' triggers). It returns how many items were taken. Call it in a
// transaction.
func Revoke(ctx context.Context, db interface {
	DB
	donitems.DB
}, id int64, by string) (int, error) {
	var revoked bool
	err := db.QueryRow(ctx, `SELECT revoked_at IS NOT NULL FROM net.reward_grants WHERE id=$1 FOR UPDATE`, id).Scan(&revoked)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return 0, ErrNotFound
	case err != nil:
		return 0, err
	case revoked:
		return 0, ErrRevoked
	}
	rows, err := db.Query(ctx, `SELECT id FROM net.awards WHERE grant_id=$1`, id)
	if err != nil {
		return 0, err
	}
	awards, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return 0, err
	}
	var titles int
	if err = db.QueryRow(ctx, `WITH gone AS (DELETE FROM net.user_titles h WHERE h.award_id=ANY($1::bigint[]) RETURNING 1) SELECT count(*)::int FROM gone`, awards).Scan(&titles); err != nil {
		return 0, err
	}
	parts, err := donitems.TakeAwarded(ctx, db, awards)
	if err != nil {
		return 0, err
	}
	var same int64
	err = db.QueryRow(ctx, `UPDATE net.reward_grants SET revoked_at=now(),revoked_by=$2 WHERE id=$1 RETURNING id`, id, by).Scan(&same)
	return titles + parts, err
}

// Person is a player as the managers' lists name them: by the nickname and avatar the site
// keeps (net.users); a name not kept yet is empty.
type Person struct {
	ID       string `json:"id"`
	Nickname string `json:"nickname"`
	// AvatarPath is the avatar as a path under the distribution root (package files).
	AvatarPath string `json:"avatarPath"`
}

// kept makes the avatar the site keeps (an address) the path the website asks for.
func (p *Person) kept() { p.AvatarPath = files.Path(p.AvatarPath) }

// Grant is one grant as the managers look back at it. CreatedBy.ID is the manager's ID or, for
// what a migration gave, its name.
type Grant struct {
	ID        int64           `json:"id"`
	CreatedBy Person          `json:"createdBy"`
	CreatedAt string          `json:"createdAt"`
	Note      string          `json:"note"`
	Audience  string          `json:"audience"`
	Detail    json.RawMessage `json:"audienceDetail"`
	Items     json.RawMessage `json:"items"`
	Given     json.RawMessage `json:"given"`
	Players   int             `json:"players"`
	Notify    bool            `json:"notify"`
	RevokedAt *string         `json:"revokedAt"`
}

const stamp = `'YYYY-MM-DD"T"HH24:MI:SS"Z"'`

// List is a page of the grants, newest first, and how many there are.
func List(ctx context.Context, db DB, limit, offset int) ([]Grant, int, error) {
	rows, err := db.Query(ctx, `SELECT g.id,g.created_by,COALESCE(u.nickname,''),COALESCE(u.avatar_url,''),to_char(g.created_at AT TIME ZONE 'UTC',`+stamp+`),
 g.note,g.audience,g.audience_detail,g.items,g.given,g.players,g.notify,to_char(g.revoked_at AT TIME ZONE 'UTC',`+stamp+`),count(*) OVER()
 FROM net.reward_grants g LEFT JOIN net.users u ON u.id=g.created_by ORDER BY g.created_at DESC,g.id DESC LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	grants, total := []Grant{}, 0
	for rows.Next() {
		var g Grant
		if err = rows.Scan(&g.ID, &g.CreatedBy.ID, &g.CreatedBy.Nickname, &g.CreatedBy.AvatarPath, &g.CreatedAt, &g.Note, &g.Audience,
			&g.Detail, &g.Items, &g.Given, &g.Players, &g.Notify, &g.RevokedAt, &total); err != nil {
			return nil, 0, err
		}
		g.CreatedBy.kept()
		grants = append(grants, g)
	}
	if err = rows.Err(); err == nil && len(grants) == 0 && offset > 0 {
		err = db.QueryRow(ctx, `SELECT count(*)::int FROM net.reward_grants`).Scan(&total)
	}
	return grants, total, err
}

// Receiver is a player a grant gave something: which of its items (by their place in the
// grant), and which of those they still have by it.
type Receiver struct {
	Person
	Items []int `json:"items"`
	Kept  []int `json:"kept"`
}

// Receivers lists whom a grant gave what, by nickname.
func Receivers(ctx context.Context, db DB, id int64) ([]Receiver, error) {
	var there bool
	if err := db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM net.reward_grants WHERE id=$1)`, id).Scan(&there); err != nil {
		return nil, err
	}
	if !there {
		return nil, ErrNotFound
	}
	// An award's place in the grant is the third part of its key (Give). The awards from before
	// there were grants (migration 0037) each gave their grant's one item.
	const place = `CASE WHEN a.request_key LIKE 'grant:%' THEN split_part(a.request_key,':',3)::int ELSE 0 END`
	rows, err := db.Query(ctx, `SELECT a.user_id,COALESCE(u.nickname,''),COALESCE(u.avatar_url,''),
 array_agg(`+place+` ORDER BY a.id),
 COALESCE(array_agg(`+place+` ORDER BY a.id) FILTER (WHERE
  EXISTS(SELECT 1 FROM net.user_titles h WHERE h.award_id=a.id) OR EXISTS(SELECT 1 FROM net.user_don_items h WHERE h.award_id=a.id)),'{}')
 FROM net.awards a JOIN net.users u ON u.id=a.user_id
 WHERE a.grant_id=$1
 GROUP BY a.user_id,u.nickname,u.avatar_url ORDER BY lower(COALESCE(u.nickname,'')),a.user_id`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Receiver, error) {
		var r Receiver
		var items, kept []int32
		err := row.Scan(&r.ID, &r.Nickname, &r.AvatarPath, &items, &kept)
		r.kept()
		for _, n := range items {
			r.Items = append(r.Items, int(n))
		}
		r.Kept = []int{}
		for _, n := range kept {
			r.Kept = append(r.Kept, int(n))
		}
		return r, err
	})
}

// The ways a player came to hold an item (Holder.How).
const (
	ByGrant = "grant" // a manager gave it (Grant says which grant)
	ByRule  = "rule"  // a rule gave it (Rule says which)
	ByDan   = "dan"   // a 段位 course gave it
	ByLock  = "lock"  // they wore the part when it was locked
	Unknown = "other" // nothing says: a title its maker holds, what was given before awards were kept
)

// Holder is a player who holds an item, and how they came to.
type Holder struct {
	Person
	Since   string `json:"since"`
	How     string `json:"how"`
	GrantID *int64 `json:"grantId"`
	// Audience and Note are the grant's, when a grant gave it.
	Audience *string `json:"audience"`
	Note     *string `json:"note"`
	RuleID   *int64  `json:"ruleId"`
	// Wearing: the player has the part on now (false for a title: who shows one is their own
	// matter, and changes with a click).
	Wearing bool `json:"wearing"`
}

// HolderPage is a page of an item's holders, how many there are (of those the search finds), and
// how many of all of them have it on.
type HolderPage struct {
	Holders  []Holder `json:"holders"`
	Total    int      `json:"total"`
	PageSize int      `json:"pageSize"`
	Wearing  int      `json:"wearing"`
}

// HoldersOf lists who holds it, newest first; text narrows it to nicknames that contain it.
func HoldersOf(ctx context.Context, db DB, it Item, text string, limit, offset int) (HolderPage, error) {
	page := HolderPage{Holders: []Holder{}, PageSize: limit}
	h := it.held(1)
	n := len(h.args)
	arg := func(k int) string { return "$" + strconv.Itoa(n+k) }
	wearing := `false`
	if it.Kind == KindDonItem {
		// Worn takes the part and its number as $1 and $2, which is where held put them.
		wearing = `h.user_id IN (` + donitems.Worn + `)`
	}
	rows, err := db.Query(ctx, `SELECT h.user_id,COALESCE(u.nickname,''),COALESCE(u.avatar_url,''),to_char(`+h.since+` AT TIME ZONE 'UTC',`+stamp+`),
 CASE WHEN a.id IS NULL THEN CASE WHEN `+strconv.FormatBool(it.Kind == KindDonItem)+` THEN '`+ByLock+`' ELSE '`+Unknown+`' END
  WHEN a.service='`+Service+`' THEN '`+ByGrant+`' WHEN a.service='`+rules.Service+`' THEN '`+ByRule+`' ELSE '`+ByDan+`' END,
 a.grant_id,g.audience,g.note,CASE WHEN a.service='`+rules.Service+`' THEN (a.granted->>'rule')::bigint END,`+wearing+`,
 count(*) OVER(),(SELECT count(*) FROM `+h.table+` h WHERE `+h.is+` AND `+wearing+`)
 FROM `+h.table+` h JOIN net.users u ON u.id=h.user_id LEFT JOIN net.awards a ON a.id=h.award_id LEFT JOIN net.reward_grants g ON g.id=a.grant_id
 WHERE `+h.is+` AND (`+arg(1)+`='' OR position(lower(`+arg(1)+`) in lower(COALESCE(u.nickname,'')))>0)
 ORDER BY `+h.since+` DESC,h.user_id LIMIT `+arg(2)+` OFFSET `+arg(3), append(slices.Clone(h.args), text, limit, offset)...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var o Holder
		if err = rows.Scan(&o.ID, &o.Nickname, &o.AvatarPath, &o.Since, &o.How, &o.GrantID, &o.Audience, &o.Note, &o.RuleID, &o.Wearing, &page.Total, &page.Wearing); err != nil {
			return page, err
		}
		o.kept()
		page.Holders = append(page.Holders, o)
	}
	if err = rows.Err(); err != nil || len(page.Holders) > 0 {
		return page, err
	}
	// Nobody on this page: the counts are still asked for.
	err = db.QueryRow(ctx, `SELECT (SELECT count(*) FROM `+h.table+` h JOIN net.users u ON u.id=h.user_id WHERE `+h.is+`
  AND (`+arg(1)+`='' OR position(lower(`+arg(1)+`) in lower(COALESCE(u.nickname,'')))>0))::int,
 (SELECT count(*) FROM `+h.table+` h WHERE `+h.is+` AND `+wearing+`)::int`, append(slices.Clone(h.args), text)...).Scan(&page.Total, &page.Wearing)
	return page, err
}

// Standing is how an item stands: how many hold it and how many rules give it; for a part of
// the Don, whether it is locked.
type Standing struct {
	Item
	Holders int  `json:"holders"`
	Rules   int  `json:"rules"`
	Locked  bool `json:"locked"`
}

// Summary lists how the items stand: every public title, and the parts of the Don that are
// locked, held or given by a rule (the others are anyone's and nothing is kept of them).
func Summary(ctx context.Context, db DB) ([]Standing, error) {
	rows, err := db.Query(ctx, `SELECT '`+KindTitle+`',t.id,'',0,
  (SELECT count(*) FROM net.user_titles h WHERE h.title_id=t.id)::int,
  (SELECT count(*) FROM net.reward_rules r WHERE r.title_id=t.id)::int,false
 FROM net.titles t WHERE t.visibility='public'
 UNION ALL
 SELECT '`+KindDonItem+`','',i.part,i.item_id,
  (SELECT count(*) FROM net.user_don_items h WHERE h.part=i.part AND h.item_id=i.item_id)::int,
  (SELECT count(*) FROM net.reward_rules r WHERE r.don_part=i.part AND r.don_item=i.item_id)::int,
  EXISTS(SELECT 1 FROM net.don_item_locks k WHERE k.part=i.part AND k.item_id=i.item_id)
 FROM (SELECT part,item_id FROM net.don_item_locks UNION SELECT part,item_id FROM net.user_don_items
  UNION SELECT don_part,don_item FROM net.reward_rules WHERE don_part IS NOT NULL) i
 ORDER BY 1,2,3,4`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Standing, error) {
		var s Standing
		err := row.Scan(&s.Kind, &s.TitleID, &s.Part, &s.ID, &s.Holders, &s.Rules, &s.Locked)
		return s, err
	})
}

// RuleGiven is what one rule has given so far: how many players, from when to when. The rule
// may be gone since (rules only give; what one gave stays).
type RuleGiven struct {
	RuleID int64           `json:"ruleId"`
	Kind   string          `json:"kind"`
	Item   json.RawMessage `json:"item"`
	Count  int             `json:"count"`
	First  string          `json:"first"`
	Last   string          `json:"last"`
	Gone   bool            `json:"gone"`
}

// RulesGiven lists what the rules have given, the one that gave last first.
func RulesGiven(ctx context.Context, db DB) ([]RuleGiven, error) {
	rows, err := db.Query(ctx, `SELECT g.rule,g.kind,g.item,g.given,to_char(g.first AT TIME ZONE 'UTC',`+stamp+`),to_char(g.last AT TIME ZONE 'UTC',`+stamp+`),
 NOT EXISTS(SELECT 1 FROM net.reward_rules r WHERE r.id=g.rule)
 FROM (SELECT (a.granted->>'rule')::bigint AS rule,COALESCE(min(a.granted->>'kind'),'') AS kind,
  CASE WHEN min(a.granted->'titles'->>0) IS NOT NULL THEN jsonb_build_object('kind','`+KindTitle+`','titleId',min(a.granted->'titles'->>0))
   ELSE jsonb_build_object('kind','`+KindDonItem+`','part',min(a.granted->'donItems'->0->>'part'),'id',min((a.granted->'donItems'->0->>'id')::int)) END AS item,
  count(*)::int AS given,min(a.created_at) AS first,max(a.created_at) AS last
  FROM net.awards a WHERE a.service='`+rules.Service+`' AND a.granted ? 'rule'
  GROUP BY (a.granted->>'rule')::bigint) g ORDER BY g.last DESC,g.rule DESC`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (RuleGiven, error) {
		var g RuleGiven
		err := row.Scan(&g.RuleID, &g.Kind, &g.Item, &g.Count, &g.First, &g.Last, &g.Gone)
		return g, err
	})
}

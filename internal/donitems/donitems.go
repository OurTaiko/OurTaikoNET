// Package donitems keeps which parts of the 3D Don each player owns, and which parts must be
// owned to be worn (net.user_don_items, net.don_item_locks; migration 0011).
//
// Every part may be worn by anyone unless it is locked. Locking a part gives it to everyone who
// wears it at that moment, so nobody's Don changes; taking a part back from a player takes it off
// them. The parts themselves are in the public catalog, which this package does not read: the
// caller checks that a part exists. Number 0 of a part (none, or the piece taken off) is never
// locked or owned.
//
// Statements name their schema: callers' connections differ in search_path.
package donitems

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// The parts, as the catalog names them.
var Parts = []string{"cos", "head", "body", "puchi", "paint", "background"}

// Item is one part of the Don by its number.
type Item struct {
	Part string `json:"part" enum:"cos,head,body,puchi,paint,background"`
	ID   int    `json:"id" minimum:"1"`
}

// Valid says whether an item can be locked or owned: a known part and a number above 0.
func (i Item) Valid() bool {
	if i.ID <= 0 {
		return false
	}
	for _, p := range Parts {
		if p == i.Part {
			return true
		}
	}
	return false
}

// Owned is an item a player owns and since when.
type Owned struct {
	Item
	AcquiredAt time.Time `json:"acquiredAt"`
}

// DB is a pool, a connection or a transaction.
type DB interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Locked is every part that must be owned to be worn.
func Locked(ctx context.Context, db DB) ([]Item, error) {
	rows, err := db.Query(ctx, `SELECT part,item_id FROM net.don_item_locks ORDER BY part,item_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Item])
}

// Of is what a player owns, newest first.
func Of(ctx context.Context, db DB, user string) ([]Owned, error) {
	rows, err := db.Query(ctx, `SELECT part,item_id,acquired_at FROM net.user_don_items WHERE user_id=$1 ORDER BY acquired_at DESC,part,item_id`, user)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Owned, error) {
		var o Owned
		err := row.Scan(&o.Part, &o.ID, &o.AcquiredAt)
		return o, err
	})
}

// Barred is which of the items a player may not wear: locked ones they do not own. Items that are
// not Valid (none, taken off) are never barred.
func Barred(ctx context.Context, db DB, user string, items []Item) ([]Item, error) {
	barred := []Item{}
	for _, it := range items {
		if !it.Valid() {
			continue
		}
		var no bool
		err := db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM net.don_item_locks WHERE part=$2 AND item_id=$3)
 AND NOT EXISTS(SELECT 1 FROM net.user_don_items WHERE user_id=$1 AND part=$2 AND item_id=$3)`, user, it.Part, it.ID).Scan(&no)
		if err != nil {
			return nil, err
		}
		if no {
			barred = append(barred, it)
		}
	}
	return barred, nil
}

// Worn is SQL for the players wearing part $1 number $2 of net.don_looks (one column, user_id): a
// costume is worn when costume is on, a head and a body when it is off.
const Worn = `SELECT l.user_id FROM net.don_looks l WHERE CASE $1::text
 WHEN 'cos' THEN l.costume AND l.cos_id=$2 WHEN 'head' THEN NOT l.costume AND l.head_id=$2
 WHEN 'body' THEN NOT l.costume AND l.body_id=$2 WHEN 'puchi' THEN l.puchi_id=$2
 WHEN 'paint' THEN l.paint_id=$2 WHEN 'background' THEN l.background_id=$2 ELSE false END`

// Lock makes an item one that must be owned, giving it to everyone wearing it now, and returns how
// many were given it. Locking a locked item does nothing.
func Lock(ctx context.Context, db DB, it Item) (int, error) {
	if !it.Valid() {
		return 0, errors.New("donitems: not an item")
	}
	var given int
	err := db.QueryRow(ctx, `WITH l AS (INSERT INTO net.don_item_locks(part,item_id) VALUES($1,$2) ON CONFLICT DO NOTHING RETURNING 1),
 g AS (INSERT INTO net.user_don_items(user_id,part,item_id) SELECT w.user_id,$1,$2 FROM (`+Worn+`) w WHERE EXISTS(SELECT 1 FROM l)
  ON CONFLICT DO NOTHING RETURNING 1)
 SELECT count(*) FROM g`, it.Part, it.ID).Scan(&given)
	return given, err
}

// Unlock makes an item anyone's again. Those who own it keep it.
func Unlock(ctx context.Context, db DB, it Item) error {
	_, err := db.Exec(ctx, `DELETE FROM net.don_item_locks WHERE part=$1 AND item_id=$2`, it.Part, it.ID)
	return err
}

// Take takes an item back from a player, and off them if they wear it and it is locked. It
// returns whether they had it.
func Take(ctx context.Context, db DB, user string, it Item) (bool, error) {
	n, err := take(ctx, db, `d.user_id=$1 AND d.part=$2 AND d.item_id=$3`, user, it.Part, it.ID)
	return n > 0, err
}

// TakeAwarded takes back every item the awards gave (user_don_items.award_id), each off its
// player as Take does, and returns how many were taken. An item a player got some other way
// since (the award's was taken back and it was given again) is not one of them.
func TakeAwarded(ctx context.Context, db DB, awards []int64) (int, error) {
	return take(ctx, db, `d.award_id=ANY($1::bigint[])`, awards)
}

// take removes the owned items where says (of a row d of net.user_don_items) and returns how
// many there were. Each is taken off its player if they wear it and it is locked: the piece back
// to number 0 (none, or taken off).
func take(ctx context.Context, db DB, where string, args ...any) (int, error) {
	off := func(column, part string) string {
		return column + `=CASE WHEN EXISTS(SELECT 1 FROM gone g JOIN net.don_item_locks k ON k.part=g.part AND k.item_id=g.item_id
  WHERE g.user_id=l.user_id AND g.part='` + part + `' AND g.item_id=l.` + column + `) THEN 0 ELSE l.` + column + ` END`
	}
	var n int
	err := db.QueryRow(ctx, `WITH gone AS (DELETE FROM net.user_don_items d WHERE `+where+` RETURNING d.user_id,d.part,d.item_id),
 off AS (UPDATE net.don_looks l SET `+off("cos_id", "cos")+`, `+off("head_id", "head")+`, `+off("body_id", "body")+`,
  `+off("puchi_id", "puchi")+`, `+off("paint_id", "paint")+`, `+off("background_id", "background")+`, updated_at=now()
  WHERE EXISTS(SELECT 1 FROM gone g JOIN net.don_item_locks k ON k.part=g.part AND k.item_id=g.item_id WHERE g.user_id=l.user_id)
  RETURNING 1)
 SELECT count(*)::int FROM gone`, args...).Scan(&n)
	return n, err
}

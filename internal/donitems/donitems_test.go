package donitems

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"ourtaiko.dev/net/db"
	"ourtaiko.dev/net/internal/netdb/netdbtest"
)

const (
	wearer  = "0000000000000000000000000000aaaa"
	other   = "0000000000000000000000000000bbbb"
	nothing = "0000000000000000000000000000cccc"
)

// Locking, owning, giving and taking back a part of the Don, and what that does to rewards and
// to what players wear.
func TestPartsAreLockedOwnedGivenAndTakenBack(t *testing.T) {
	pool := netdbtest.NewShared(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO net.users(id) VALUES ($1),($2),($3)`, wearer, other, nothing)
	// The wearer has costume 7 on and the puchichara 3; the other has costume 7 stored but wears a
	// head and a body.
	exec(`INSERT INTO net.don_looks(user_id,costume,cos_id,head_id,body_id,puchi_id) VALUES ($1,true,7,0,0,3),($2,false,7,4,5,0)`, wearer, other)
	cos7, puchi3 := Item{"cos", 7}, Item{"puchi", 3}

	// Nothing is locked: anyone may wear anything, and none and taken-off are never items.
	if barred, err := Barred(ctx, pool, nothing, []Item{cos7, puchi3, {"cos", 0}, {"paint", 0}}); err != nil || len(barred) != 0 {
		t.Fatal(barred, err)
	}
	if (Item{"cos", 0}).Valid() || (Item{"hat", 1}).Valid() || !cos7.Valid() {
		t.Fatal("Valid")
	}

	// Locking gives the part to whoever wears it now, not to whoever only stored it; again does nothing.
	if n, err := Lock(ctx, pool, cos7); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if n, err := Lock(ctx, pool, cos7); err != nil || n != 0 {
		t.Fatal("locked twice", n, err)
	}
	// Beside the two parts published locked (background 1 and puchichara 10000: migrations 0035, 0036).
	if locked, err := Locked(ctx, pool); err != nil || len(locked) != 3 || locked[0] != (Item{"background", 1}) || locked[1] != cos7 || locked[2] != (Item{"puchi", 10000}) {
		t.Fatal(locked, err)
	}
	for user, barred := range map[string]int{wearer: 0, other: 1, nothing: 1} {
		got, err := Barred(ctx, pool, user, []Item{cos7})
		if err != nil || len(got) != barred {
			t.Fatal(user, got, err)
		}
	}
	// Given on locking: nothing new to tell.
	var rewards int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM net.rewards`).Scan(&rewards); err != nil || rewards != 0 {
		t.Fatal("a reward for wearing it already", rewards, err)
	}

	// Given by an administrator: an award, and a reward that names the part.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	given, err := Give(ctx, tx, other, cos7, "admin", "grant-1", map[string]any{"by": wearer})
	if err != nil || !given {
		t.Fatal(given, err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var kind, part, service string
	var item int
	if err = pool.QueryRow(ctx, `SELECT kind,data->>'part',(data->>'itemId')::int,data->>'service' FROM net.rewards WHERE user_id=$1`, other).Scan(&kind, &part, &item, &service); err != nil {
		t.Fatal(err)
	}
	if kind != "don_item" || part != "cos" || item != 7 || service != "admin" {
		t.Fatal(kind, part, item, service)
	}
	if owned, err := Of(ctx, pool, other); err != nil || len(owned) != 1 || owned[0].Item != cos7 {
		t.Fatal(owned, err)
	}

	// Taken back before it was seen: the reward goes; taken back from the wearer of a locked part:
	// off them too. A part they do not have is not taken.
	if had, err := Take(ctx, pool, other, cos7); err != nil || !had {
		t.Fatal(had, err)
	}
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM net.rewards`).Scan(&rewards); err != nil || rewards != 0 {
		t.Fatal("the unseen reward stayed", rewards, err)
	}
	if had, err := Take(ctx, pool, wearer, cos7); err != nil || !had {
		t.Fatal(had, err)
	}
	var cos, puchi int
	if err = pool.QueryRow(ctx, `SELECT cos_id,puchi_id FROM net.don_looks WHERE user_id=$1`, wearer).Scan(&cos, &puchi); err != nil || cos != 0 || puchi != 3 {
		t.Fatal("not taken off", cos, puchi, err)
	}
	if had, err := Take(ctx, pool, nothing, cos7); err != nil || had {
		t.Fatal(had, err)
	}

	// Unlocked, it is anyone's again.
	if err = Unlock(ctx, pool, cos7); err != nil {
		t.Fatal(err)
	}
	if barred, err := Barred(ctx, pool, nothing, []Item{cos7}); err != nil || len(barred) != 0 {
		t.Fatal(barred, err)
	}
}

// A background is a part like the others: locking it gives it to whoever stands in it, and taking
// it back takes it away from behind them, leaving the rest of the look.
func TestABackgroundIsLockedAndTakenLikeAnyPart(t *testing.T) {
	pool := netdbtest.NewShared(t)
	ctx := context.Background()
	const wearer, other = "background-wearer", "background-other"
	if _, err := pool.Exec(ctx, `INSERT INTO net.users(id) VALUES ($1),($2)`, wearer, other); err != nil {
		t.Fatal(err)
	}
	// Two more backgrounds than the published one, as an administrator would add them.
	if _, err := pool.Exec(ctx, `INSERT INTO net.don_items(part,item_id,hash,extension,size,icon_hash,icon_size)
 SELECT 'background',n,repeat('a',64),'glb',1,repeat('b',64),1 FROM generate_series(2,3) n`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO net.don_looks(user_id,costume,cos_id,background_id) VALUES ($1,true,7,2),($2,true,7,3)`, wearer, other); err != nil {
		t.Fatal(err)
	}
	shop := Item{"background", 2}
	if !shop.Valid() || (Item{"background", 0}).Valid() {
		t.Fatal("Valid")
	}
	if n, err := Lock(ctx, pool, shop); err != nil || n != 1 {
		t.Fatal("locking gives it to the one wearing it", n, err)
	}
	for user, barred := range map[string]int{wearer: 0, other: 1} {
		if got, err := Barred(ctx, pool, user, []Item{shop}); err != nil || len(got) != barred {
			t.Fatal(user, got, err)
		}
	}
	if had, err := Take(ctx, pool, wearer, shop); err != nil || !had {
		t.Fatal(had, err)
	}
	var cos, background int
	if err := pool.QueryRow(ctx, `SELECT cos_id, background_id FROM net.don_looks WHERE user_id=$1`, wearer).Scan(&cos, &background); err != nil || cos != 7 || background != 0 {
		t.Fatal("taken from behind them only", cos, background, err)
	}
	if err := pool.QueryRow(ctx, `SELECT background_id FROM net.don_looks WHERE user_id=$1`, other).Scan(&background); err != nil || background != 3 {
		t.Fatal("another background is left", background, err)
	}
}

// Migration 0036 locks the puchichara Wiš'adel and gives it to the players there are, as the
// site locks and gives: nobody who wears it loses it, the others are told of a reward, the
// built-in account is no player, and a second run gives nothing again. A fresh database has no
// players when its migrations run, so here it is undone, players are made and it is run again.
func TestWisadelIsLockedAndGivenToThePlayersThereWere(t *testing.T) {
	pool := netdbtest.NewShared(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	wisadel := Item{"puchi", 10000}
	if locked, err := Locked(ctx, pool); err != nil || len(locked) != 2 || locked[1] != wisadel {
		t.Fatal("locked by the migration", locked, err)
	}
	migrations, err := db.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	var migration string
	for _, m := range migrations {
		if m.Version == 36 {
			migration = m.SQL
		}
	}
	if migration == "" {
		t.Fatal("no migration 36")
	}

	const system = "00000000000000000000000000000000"
	exec(`DELETE FROM net.don_item_locks WHERE part='puchi' AND item_id=10000`)
	// The built-in account is there already (migration 0012).
	exec(`INSERT INTO net.users(id) VALUES ($1),($2),($3)`, wearer, other, nothing)
	// The wearer has it on; the other wears another puchichara; the third never dressed a Don.
	exec(`INSERT INTO net.don_looks(user_id,costume,cos_id,puchi_id) VALUES ($1,true,7,10000),($2,true,7,3)`, wearer, other)
	for range 2 {
		if _, err := pool.Exec(ctx, migration, pgx.QueryExecModeSimpleProtocol); err != nil {
			t.Fatal(err)
		}
	}

	for _, user := range []string{wearer, other, nothing} {
		if barred, err := Barred(ctx, pool, user, []Item{wisadel}); err != nil || len(barred) != 0 {
			t.Fatal("every player there was may wear it", user, barred, err)
		}
	}
	if barred, err := Barred(ctx, pool, system, []Item{wisadel}); err != nil || len(barred) != 1 {
		t.Fatal("the built-in account is no player", barred, err)
	}
	var puchi int
	if err := pool.QueryRow(ctx, `SELECT puchi_id FROM net.don_looks WHERE user_id=$1`, wearer).Scan(&puchi); err != nil || puchi != 10000 {
		t.Fatal("the wearer keeps it on", puchi, err)
	}
	// The wearer had it already: nothing to tell. The two others are told once each, as of an
	// administrator's grant.
	rows, err := pool.Query(ctx, `SELECT user_id FROM net.rewards WHERE kind='don_item' AND data->>'part'='puchi'
 AND (data->>'itemId')::int=10000 AND data->>'service'='admin' ORDER BY user_id`)
	if err != nil {
		t.Fatal(err)
	}
	told, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(told) != 2 || told[0] != other || told[1] != nothing {
		t.Fatal("rewards", told, err)
	}
	var awards int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM net.awards WHERE service='admin' AND granted->'donItems'->0->>'part'='puchi'`).Scan(&awards); err != nil || awards != 2 {
		t.Fatal("one award for each player given it", awards, err)
	}
	// A player who comes later has to be given it.
	exec(`INSERT INTO net.users(id) VALUES ('0000000000000000000000000000dddd')`)
	if barred, err := Barred(ctx, pool, "0000000000000000000000000000dddd", []Item{wisadel}); err != nil || len(barred) != 1 {
		t.Fatal("a later player", barred, err)
	}
}

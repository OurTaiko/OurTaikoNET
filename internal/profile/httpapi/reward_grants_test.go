package httpapi

import (
	"context"
	"ourtaiko.dev/net/internal/apidoc"
	"slices"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5"

	"ourtaiko.dev/net/db"
	"ourtaiko.dev/net/internal/rewards/grants"
)

const third = "0000000000000000000000000000cafe"

// What the managers give by hand: several items at once to every player there is, counted
// before it is given, looked back at, and taken back as a whole.
func TestAGrantIsCountedGivenListedAndTakenBack(t *testing.T) {
	pool := testDB(t)
	testDonItems(t, pool)
	ctx := context.Background()
	app := New(pool, Config{Origin: origin, DevUserID: player})
	c := &client{t: t, handler: apidoc.Site(t, app.Handler())}
	c.signIn()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	count := func(sql string, args ...any) (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	exec(`INSERT INTO net.users(id) VALUES ($1),($2) ON CONFLICT DO NOTHING`, other, third)
	exec(`INSERT INTO net.titles(id,name,style,visibility,owner_id) VALUES ('event','Event','wood','public',NULL),('mine','Mine','wood','private',$1)`, third)

	// The player wears the puchichara, which is then locked: theirs already. The other player
	// wears the background, which is anyone's.
	c.json("PUT", "/api/me/don", `{"costume":true,"cos":30,"head":0,"body":0,"puchi":1}`, 200, nil)
	c.json("PUT", "/api/admin/don/locks/puchi/1", `{"locked":true}`, 200, nil)
	exec(`INSERT INTO net.don_looks(user_id,costume,cos_id,background_id) VALUES ($1,true,0,1)`, other)

	const three = `[{"kind":"don_item","part":"puchi","id":1},{"kind":"don_item","part":"background","id":1},{"kind":"title","titleId":"event"}]`

	// What cannot be given: nothing, the same item twice, an item there is not, a private title,
	// none of a part; and to whom: nobody, a kind of audience there is not, an ID that is none.
	for body, status := range map[string]int{
		`{"items":[],"audience":{"kind":"everyone"}}`: 422,
		`{"items":[{"kind":"title","titleId":"event"},{"kind":"title","titleId":"event"}],"audience":{"kind":"everyone"}}`:           422,
		`{"items":[{"kind":"title","titleId":"nope"}],"audience":{"kind":"everyone"}}`:                                               404,
		`{"items":[{"kind":"title","titleId":"mine"}],"audience":{"kind":"everyone"}}`:                                               422,
		`{"items":[{"kind":"don_item","part":"cos","id":99}],"audience":{"kind":"everyone"}}`:                                        404,
		`{"items":[{"kind":"don_item","part":"puchi","id":0}],"audience":{"kind":"everyone"}}`:                                       422,
		`{"items":[{"kind":"title","titleId":"event"}],"audience":{"kind":"players","players":[]}}`:                                  422,
		`{"items":[{"kind":"title","titleId":"event"}],"audience":{"kind":"players","players":["x"]}}`:                               422,
		`{"items":[{"kind":"title","titleId":"event"}],"audience":{"kind":"friends"}}`:                                               422,
		`{"items":[{"kind":"title","titleId":"event"}],"audience":{"kind":"everyone","players":["` + other + `"]}}`:                  422,
		`{"items":[{"kind":"title","titleId":"event"}],"audience":{"kind":"condition","condition":{"kind":"site_login","count":3}}}`: 422,
	} {
		c.json("POST", "/api/admin/reward-grants/preview", body, status, nil)
	}
	guest := &client{t: t, handler: apidoc.Site(t, app.Handler())}
	guest.json("POST", "/api/admin/reward-grants/preview", `{"items":`+three+`,"audience":{"kind":"everyone"}}`, 401, nil)
	guest.json("GET", "/api/admin/reward-grants", "", 401, nil)

	// Counted first: three players (the built-in account is none); one holds the puchichara.
	var preview struct {
		Players int
		Items   []grants.Count
	}
	c.json("POST", "/api/admin/reward-grants/preview", `{"items":`+three+`,"audience":{"kind":"everyone"}}`, 200, &preview)
	if preview.Players != 3 || !slices.Equal(preview.Items, []grants.Count{{Give: 2, Skip: 1}, {Give: 3}, {Give: 3}}) {
		t.Fatalf("preview %+v", preview)
	}
	if n := count(`SELECT count(*) FROM net.reward_grants`); n != 0 {
		t.Fatal("a preview gave", n)
	}

	// Given: as counted, each player told of each item they got.
	var made struct {
		ID      int64
		Players int
		Given   []int
	}
	c.json("POST", "/api/admin/reward-grants", `{"items":`+three+`,"audience":{"kind":"everyone"},"note":"开业纪念"}`, 201, &made)
	if made.Players != 3 || !slices.Equal(made.Given, []int{2, 3, 3}) {
		t.Fatalf("made %+v", made)
	}
	if n := count(`SELECT count(*) FROM net.rewards WHERE user_id=$1`, other); n != 3 {
		t.Fatal("the other player is told of three items, not", n)
	}
	if n := count(`SELECT count(*) FROM net.rewards WHERE user_id=$1 AND kind='don_item' AND data->>'part'='puchi'`, player); n != 0 {
		t.Fatal("told of the puchichara they had")
	}
	// A note too long is refused; given again, nothing is: everyone holds everything.
	long := make([]rune, 201)
	for i := range long {
		long[i] = '长'
	}
	c.json("POST", "/api/admin/reward-grants", `{"items":`+three+`,"audience":{"kind":"everyone"},"note":"`+string(long)+`"}`, 422, nil)
	c.json("POST", "/api/admin/reward-grants/preview", `{"items":`+three+`,"audience":{"kind":"everyone"}}`, 200, &preview)
	if !slices.Equal(preview.Items, []grants.Count{{Skip: 3}, {Skip: 3}, {Skip: 3}}) {
		t.Fatalf("everyone holds everything %+v", preview)
	}

	// Without telling: owned, and no reward.
	c.json("PUT", "/api/admin/don/locks/paint/2", `{"locked":true}`, 200, nil)
	var quiet struct {
		ID    int64
		Given []int
	}
	c.json("POST", "/api/admin/reward-grants", `{"items":[{"kind":"don_item","part":"paint","id":2}],"audience":{"kind":"players","players":["`+other+`","`+third+`"]},"notify":false}`, 201, &quiet)
	if !slices.Equal(quiet.Given, []int{2}) || count(`SELECT count(*) FROM net.rewards WHERE data->>'part'='paint'`) != 0 {
		t.Fatalf("given without telling %+v", quiet)
	}
	if n := count(`SELECT count(*) FROM net.user_don_items WHERE part='paint' AND item_id=2`); n != 2 {
		t.Fatal(n)
	}

	// To the holders of an item, and to those who meet a condition now: the player alone has
	// signed in on the website.
	exec(`INSERT INTO net.titles(id,name,style,visibility) VALUES ('second','Second','wood','public'),('seen','Seen','wood','public')`)
	c.json("POST", "/api/admin/reward-grants/preview", `{"items":[{"kind":"title","titleId":"second"}],"audience":{"kind":"holders","item":{"kind":"don_item","part":"paint","id":2}}}`, 200, &preview)
	if preview.Players != 2 || preview.Items[0].Give != 2 {
		t.Fatalf("the holders of the makeup %+v", preview)
	}
	c.json("POST", "/api/admin/reward-grants", `{"items":[{"kind":"title","titleId":"seen"}],"audience":{"kind":"condition","condition":{"kind":"site_login"}}}`, 201, &quiet)
	if !slices.Equal(quiet.Given, []int{1}) || count(`SELECT count(*) FROM net.user_titles WHERE title_id='seen' AND user_id=$1`, player) != 1 {
		t.Fatalf("those seen on the website %+v", quiet)
	}

	// How the items stand, and who holds one and how they came to.
	var summary struct{ Items []grants.Standing }
	c.json("GET", "/api/admin/rewards", "", 200, &summary)
	stands := map[string]grants.Standing{}
	for _, s := range summary.Items {
		stands[s.Key()] = s
	}
	if s := stands["don:puchi:1"]; s.Holders != 3 || !s.Locked {
		t.Fatalf("the puchichara stands %+v", s)
	}
	if s := stands["don:background:1"]; s.Holders != 3 || s.Locked {
		t.Fatalf("the background stands %+v", s)
	}
	if s := stands["title:event"]; s.Holders != 3 {
		t.Fatalf("the title stands %+v", s)
	}
	var held grants.HolderPage
	c.json("GET", "/api/admin/rewards/holders?kind=don_item&part=puchi&id=1", "", 200, &held)
	if held.Total != 3 || held.Wearing != 1 || len(held.Holders) != 3 {
		t.Fatalf("holders %+v", held)
	}
	for _, h := range held.Holders {
		switch h.ID {
		case player:
			if h.How != grants.ByLock || !h.Wearing || h.GrantID != nil {
				t.Fatalf("the wearer %+v", h)
			}
		default:
			if h.How != grants.ByGrant || h.Wearing || h.GrantID == nil || *h.GrantID != made.ID || *h.Audience != grants.Everyone || *h.Note != "开业纪念" {
				t.Fatalf("a player given it %+v", h)
			}
		}
	}
	c.json("GET", "/api/admin/rewards/holders?kind=title&titleId=event&q=nobody-is-called-this", "", 200, &held)
	if held.Total != 0 || len(held.Holders) != 0 {
		t.Fatalf("nobody of that name %+v", held)
	}
	c.json("GET", "/api/admin/rewards/holders?kind=hat", "", 422, nil)

	// Looked back at: the grants, newest first, each with what it gave to how many.
	var history struct {
		Grants []grants.Grant
		Total  int
		Rules  []grants.RuleGiven
	}
	c.json("GET", "/api/admin/reward-grants", "", 200, &history)
	if history.Total != 3 || len(history.Grants) != 3 || history.Grants[2].ID != made.ID || history.Grants[2].Note != "开业纪念" ||
		string(history.Grants[2].Given) != `[2,3,3]` || history.Grants[2].CreatedBy.ID != player || history.Grants[2].RevokedAt != nil || history.Grants[1].Notify {
		t.Fatalf("history %+v", history)
	}
	var who struct{ Players []grants.Receiver }
	c.json("GET", "/api/admin/reward-grants/"+strconv.FormatInt(made.ID, 10)+"/players", "", 200, &who)
	if len(who.Players) != 3 {
		t.Fatalf("receivers %+v", who)
	}
	for _, p := range who.Players {
		want := []int{0, 1, 2}
		if p.ID == player {
			want = []int{1, 2}
		}
		if !slices.Equal(p.Items, want) || !slices.Equal(p.Kept, want) {
			t.Fatalf("receiver %+v", p)
		}
	}
	c.json("GET", "/api/admin/reward-grants/999999/players", "", 404, nil)

	// Taken back as a whole: gone from everyone it gave, the background off the one standing in
	// it only if it is locked (it is not), the rewards nobody saw with it; and what the wearer
	// of the puchichara had before stays.
	exec(`UPDATE net.don_looks SET puchi_id=1 WHERE user_id=$1`, other)
	var taken struct{ Taken int }
	c.json("DELETE", "/api/admin/reward-grants/"+strconv.FormatInt(made.ID, 10), "", 200, &taken)
	if taken.Taken != 8 {
		t.Fatal("two puchichara, three backgrounds, three titles, not", taken.Taken)
	}
	if n := count(`SELECT count(*) FROM net.user_don_items WHERE part='puchi' AND item_id=1`); n != 1 {
		t.Fatal("the one who had it before keeps it", n)
	}
	var puchi, background int
	if err := pool.QueryRow(ctx, `SELECT puchi_id,background_id FROM net.don_looks WHERE user_id=$1`, other).Scan(&puchi, &background); err != nil || puchi != 0 || background != 1 {
		t.Fatal("the locked puchichara off, the background (anyone's) on", puchi, background, err)
	}
	if n := count(`SELECT count(*) FROM net.rewards WHERE user_id=$1`, other); n != 0 {
		t.Fatal("rewards of what was taken back", n)
	}
	c.json("DELETE", "/api/admin/reward-grants/"+strconv.FormatInt(made.ID, 10), "", 409, nil)
	c.json("DELETE", "/api/admin/reward-grants/999999", "", 404, nil)
	c.json("GET", "/api/admin/reward-grants", "", 200, &history)
	if history.Grants[2].RevokedAt == nil {
		t.Fatal("the grant stays, taken back")
	}
	c.json("GET", "/api/admin/reward-grants/"+strconv.FormatInt(made.ID, 10)+"/players", "", 200, &who)
	if len(who.Players) != 3 || len(who.Players[0].Kept) != 0 {
		t.Fatalf("who it had given is still told, and that they keep none of it %+v", who)
	}

	// One player given one item the old way is a grant too.
	c.json("POST", "/api/admin/grants", `{"userId":"`+third+`","titleId":"second"}`, 200, nil)
	c.json("POST", "/api/admin/don/grants", `{"userId":"`+third+`","part":"puchi","id":1}`, 200, nil)
	c.json("GET", "/api/admin/reward-grants", "", 200, &history)
	if history.Total != 5 || history.Grants[0].Audience != grants.Players || history.Grants[0].Players != 1 {
		t.Fatalf("history %+v", history.Grants[0])
	}

	// What a rule would do, before it is made: the player has been seen and holds the title.
	var would struct{ Meeting, Giving int }
	c.json("POST", "/api/admin/titles/seen/rules/preview", `{"kind":"site_login"}`, 200, &would)
	if would.Meeting != 1 || would.Giving != 0 {
		t.Fatalf("a rule for a title its one player holds %+v", would)
	}
	c.json("POST", "/api/admin/titles/second/rules/preview", `{"kind":"site_login"}`, 200, &would)
	if would.Meeting != 1 || would.Giving != 1 {
		t.Fatalf("a rule for a title they do not hold %+v", would)
	}
	c.json("POST", "/api/admin/don/items/paint/2/rules/preview", `{"kind":"site_login"}`, 200, &would)
	if would.Giving != 1 || count(`SELECT count(*) FROM net.reward_rules`) != 0 {
		t.Fatalf("a preview makes no rule %+v", would)
	}
	c.json("POST", "/api/admin/titles/mine/rules/preview", `{"kind":"site_login"}`, 422, nil)
	c.json("POST", "/api/admin/don/items/paint/9/rules/preview", `{"kind":"site_login"}`, 404, nil)
	c.json("POST", "/api/admin/titles/second/rules/preview", `{"kind":"site_login","count":2}`, 422, nil)
	// What rules gave is looked back at by rule.
	c.json("POST", "/api/admin/titles/second/rules", `{"kind":"site_login"}`, 201, nil)
	c.json("GET", "/api/admin/reward-grants", "", 200, &history)
	if len(history.Rules) != 1 || history.Rules[0].Count != 1 || history.Rules[0].Gone || string(history.Rules[0].Item) != `{"kind":"title","titleId":"second"}` {
		t.Fatalf("what the rules gave %+v", history.Rules)
	}
	c.json("GET", "/api/admin/rewards/holders?kind=title&titleId=second", "", 200, &held)
	if held.Total != 2 {
		t.Fatalf("holders of the second title %+v", held)
	}
	for _, h := range held.Holders {
		if (h.ID == player) != (h.How == grants.ByRule && h.RuleID != nil) {
			t.Fatalf("how the second title was got %+v", h)
		}
	}
}

// Migration 0037 makes grants of what the managers gave before there were any: migration
// 0036's awards one grant to everyone, each other award a grant of its own.
func TestAwardsFromBeforeGrantsBecomeGrants(t *testing.T) {
	pool := testDB(t)
	testDonItems(t, pool)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO net.users(id) VALUES ($1),($2)`, player, other)
	exec(`INSERT INTO net.titles(id,name,style,visibility) VALUES ('event','Event','wood','public')`)
	// As 0036 wrote them, and as the grant routes did.
	exec(`INSERT INTO net.awards(service,request_key,user_id,granted) VALUES
 ('admin','migration-0036:'||$1,$1,'{"by":"migration 0036","donItems":[{"part":"puchi","id":1}]}'),
 ('admin','migration-0036:'||$2,$2,'{"by":"migration 0036","donItems":[{"part":"puchi","id":1}]}'),
 ('admin','a1',$1,jsonb_build_object('titles',jsonb_build_array('event'),'by',$2::text)),
 ('admin','a2',$2,'{"donItems":[{"part":"paint","id":2}]}'),
 ('rule','7:'||$1,$1,'{"rule":7,"titles":["event"]}')`, player, other)
	migrations, err := db.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations {
		if m.Version == 37 {
			for range 2 {
				exec(m.SQL, pgx.QueryExecModeSimpleProtocol)
			}
		}
	}
	rows, err := pool.Query(ctx, `SELECT g.audience||' '||g.created_by||' '||g.items::text||' '||g.given::text||' '||g.players||' '||(SELECT count(*) FROM net.awards a WHERE a.grant_id=g.id)
 FROM net.reward_grants g ORDER BY g.id`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var line string
		if err = rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		got = append(got, line)
	}
	want := []string{
		`everyone migration 0036 [{"id": 10000, "kind": "don_item", "part": "puchi"}] [2] 2 2`,
		`players ` + other + ` [{"kind": "title", "titleId": "event"}] [1] 1 1`,
		`players  [{"id": 2, "kind": "don_item", "part": "paint"}] [1] 1 1`,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("grants\n got %q\nwant %q", got, want)
	}
	var free int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM net.awards WHERE grant_id IS NULL`).Scan(&free); err != nil || free != 1 {
		t.Fatal("what a rule gave is no grant", free, err)
	}
}

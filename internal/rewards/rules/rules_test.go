package rules

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"ourtaiko.dev/net/internal/netdb/netdbtest"
)

var alice, bob = strings.Repeat("a", 32), strings.Repeat("b", 32)

// world is a shared database with two players and a public title "t", and add makes fanmade
// charts: each of the given category bits, with an Oni block, first owned by owner.
func world(t *testing.T) (*pgxpool.Pool, func(id string, flags int, owners ...string) int64) {
	t.Helper()
	pool := netdbtest.NewShared(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO net.users(id) VALUES($1),($2)`, alice, bob); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO net.titles(id,name,style,visibility) VALUES('t','T','wood','public')`); err != nil {
		t.Fatal(err)
	}
	add := func(id string, flags int, owners ...string) int64 {
		t.Helper()
		var slot int64
		err := pool.QueryRow(ctx, `WITH f AS (INSERT INTO fanmade.chart_resources(storage_key,original_filename,sha256,byte_size,extension)
 VALUES($1||'.tja','a.tja',repeat('1',64),1,'tja'),($1||'.ogg','a.ogg',repeat('2',64),1,'ogg') RETURNING id),
 c AS (INSERT INTO fanmade.charts(id,owner_ids,title,bpm,duration,category_flags,tja_file,audio_file)
  SELECT $1,$3::text[],'Song',120,10,$2,min(id),max(id) FROM f RETURNING id)
 INSERT INTO fanmade.chart_difficulties(chart_id,course,side,level,content_hash,good_points,ok_points,long_hit_points,kiwami_threshold,scoring_version)
 SELECT id,'Oni','single',8,'v2:'||encode(sha256(id::bytea),'hex'),1000,500,100,1000000,1 FROM c RETURNING id`, id, flags, owners).Scan(&slot)
		if err != nil {
			t.Fatal(err)
		}
		return slot
	}
	return pool, add
}

// judgeAll judges every rule for every player, as making each of them again would.
func judgeAll(ctx context.Context, db DB) (int, error) {
	rules, err := read(ctx, db, `true`)
	if err != nil {
		return 0, err
	}
	return backfillAll(ctx, db, rules)
}

func clear(t *testing.T, pool *pgxpool.Pool, user string, slot int64) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `INSERT INTO fanmade.scores(id,user_id,difficulty_id,good,ok,bad,score,drumroll,max_combo,payload_digest,clear_status)
 VALUES(md5(random()::text),$1,$2,10,0,0,0,0,10,encode(sha256(random()::text::bytea),'hex'),1)`, user, slot); err != nil {
		t.Fatal(err)
	}
}

func rule(t *testing.T, pool *pgxpool.Pool, columns, values string) Rule {
	t.Helper()
	r, err := Scan(pool.QueryRow(context.Background(), `INSERT INTO net.reward_rules AS r(item,title_id,`+columns+`) VALUES('title','t',`+values+`) RETURNING `+Columns))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func holders(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT user_id FROM net.user_titles WHERE title_id='t' ORDER BY user_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

func expect(t *testing.T, pool *pgxpool.Pool, want ...string) {
	t.Helper()
	if got := holders(t, pool); !slices.Equal(got, append([]string{}, want...)) {
		t.Fatalf("held by %v, want %v", got, want)
	}
}

// A player who holds the item already does not use the rule up: once they lose it, the rule
// gives it again. A rule that gave it once does not.
func TestAHolderDoesNotUseARuleUp(t *testing.T) {
	pool, _ := world(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `UPDATE net.users SET seen_on_site_at=now() WHERE id IN ($1,$2)`, alice, bob); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `WITH a AS (INSERT INTO net.awards(service,request_key,user_id,granted) VALUES('admin','hand',$1,'{}') RETURNING id)
 INSERT INTO net.user_titles(user_id,title_id,award_id) SELECT $1,'t',id FROM a`, alice); err != nil {
		t.Fatal(err)
	}
	r := rule(t, pool, `kind`, `'site_login'`)
	if n, err := Backfill(ctx, pool, r); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	var awards int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM net.awards WHERE service='rule' AND user_id=$1`, alice).Scan(&awards); err != nil || awards != 0 {
		t.Fatal("the rule was used up on a holder", awards, err)
	}
	// Taken back by hand: the rule gives it now, once.
	if _, err := pool.Exec(ctx, `DELETE FROM net.user_titles WHERE user_id=$1`, alice); err != nil {
		t.Fatal(err)
	}
	if got, err := Seen(ctx, pool, SiteLogin, alice); err != nil || !slices.Equal(got, []string{"title:t"}) {
		t.Fatal(got, err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM net.user_titles WHERE user_id=$1`, alice); err != nil {
		t.Fatal(err)
	}
	if n, err := judgeAll(ctx, pool); err != nil || n != 0 {
		t.Fatal("given again", n, err)
	}
	expect(t, pool, bob)
}

// The sign-in rules go by where each player was seen.
func TestSignInRulesGoByWhereAPlayerWasSeen(t *testing.T) {
	pool, _ := world(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `UPDATE net.users SET seen_in_game_at=now() WHERE id=$1`, bob); err != nil {
		t.Fatal(err)
	}
	site := rule(t, pool, `kind`, `'site_login'`)
	if n, err := Backfill(ctx, pool, site); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	game := rule(t, pool, `kind`, `'game_login'`)
	if n, err := Backfill(ctx, pool, game); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	expect(t, pool, bob)
	// Seen only judges a player seen there.
	if got, err := Seen(ctx, pool, SiteLogin, alice); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}

// What changes in a source's charts is judged for everyone: a chart that leaves a category, a
// collaborator joining a chart (every owner of a chart counts it as an upload, not only the first).
func TestChangesOfChartsAreJudgedForEveryone(t *testing.T) {
	pool, add := world(t)
	ctx := context.Background()
	a := add(strings.Repeat("1", 32), 1, bob)
	add(strings.Repeat("2", 32), 1, bob)
	add(strings.Repeat("3", 32), 4, alice)
	clear(t, pool, alice, a)
	// Every chart of category 1; two charts of the source.
	all := rule(t, pool, `kind,source,category_flag,clear`, `'category_clear','fanmade',1,1`)
	if n, err := Backfill(ctx, pool, all); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	// The second chart of the category goes to another: alice has cleared all of it.
	if _, err := pool.Exec(ctx, `UPDATE fanmade.charts SET category_flags=4 WHERE id=$1`, strings.Repeat("2", 32)); err != nil {
		t.Fatal(err)
	}
	if n, err := ChartsChanged(ctx, pool, "fanmade"); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	expect(t, pool, alice)

	if _, err := pool.Exec(ctx, `DELETE FROM net.user_titles`); err != nil {
		t.Fatal(err)
	}
	uploads := rule(t, pool, `kind,count`, `'charts_uploaded',3`)
	if n, err := Backfill(ctx, pool, uploads); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	// Bob joins alice's chart as a collaborator: three charts are his.
	if _, err := pool.Exec(ctx, `UPDATE fanmade.charts SET owner_ids=array_append(owner_ids,$1) WHERE id=$2`, bob, strings.Repeat("3", 32)); err != nil {
		t.Fatal(err)
	}
	if n, err := ChartsChanged(ctx, pool, "fanmade"); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	expect(t, pool, bob)
	if _, err := ChartsChanged(ctx, pool, "elsewhere"); err == nil {
		t.Fatal("an unknown source was judged")
	}
}

// Valid takes exactly the rules the table takes, so a rule the API lets through is never refused
// by the database, and one it refuses would have been.
func TestValidIsWhatTheTableTakes(t *testing.T) {
	pool, add := world(t)
	ctx := context.Background()
	add(strings.Repeat("1", 32), 1, bob)
	str := func(s string) *string { return &s }
	num := func(n int) *int { return &n }
	title, part := Rule{Item: ItemTitle, TitleID: str("t")}, Rule{Item: ItemDonItem, DonPart: str("paint"), DonItem: num(2)}
	conditions := []Rule{
		{Kind: SiteLogin}, {Kind: GameLogin}, {Kind: SiteLogin, Count: num(1)}, {Kind: GameLogin, Source: str("fanmade")},
		{Kind: ChartClear, Source: str("fanmade"), ChartID: str(strings.Repeat("1", 32)), Clear: num(1)},
		{Kind: ChartClear, Source: str("fanmade"), ChartID: str(strings.Repeat("1", 32)), Clear: num(3), Courses: []string{"Oni"}},
		{Kind: ChartClear, Source: str("fanmade"), ChartID: str(strings.Repeat("1", 32)), Clear: num(1), Courses: []string{"Easy", "Normal", "Hard", "Oni"}},
		{Kind: ChartClear, Source: str("fanmade"), ChartID: str(strings.Repeat("1", 32)), Clear: num(1), Courses: []string{"Easy", "Normal", "Hard", "Oni", "Edit"}},
		{Kind: ChartClear, Source: str("fanmade"), Clear: num(1)},
		{Kind: ChartClear, Source: str("fanmade"), ChartID: str(strings.Repeat("1", 32)), Clear: num(1), Count: num(2)},
		{Kind: CategoryClear, Source: str("official"), CategoryFlag: num(4), Clear: num(2)},
		{Kind: CategoryClear, Source: str("fanmade"), CategoryFlag: num(1), Clear: num(1), Count: num(3), Courses: []string{"Easy", "Edit"}},
		{Kind: CategoryClear, Source: str("fanmade"), CategoryFlag: num(3), Clear: num(1)},
		{Kind: CategoryClear, Source: str("fanmade"), CategoryFlag: num(1)},
		{Kind: CategoryClear, Source: str("fanmade"), CategoryFlag: num(1), Clear: num(4)},
		{Kind: ChartsUploaded, Count: num(1)},
		{Kind: ChartsUploaded},
		{Kind: ChartsUploaded, Count: num(1), Clear: num(1)},
		{Kind: ChartsUploaded, Source: str("fanmade"), Count: num(1)},
		{Kind: DanClear, Source: str("fanmade"), DanID: str(strings.Repeat("d", 32)), Clear: num(1)},
		{Kind: DanClear, Source: str("official"), DanID: str(strings.Repeat("d", 32)), Clear: num(6)},
		{Kind: DanClear, Source: str("fanmade"), DanID: str(strings.Repeat("d", 32)), Clear: num(7)},
		{Kind: DanClear, Source: str("fanmade"), DanID: str(strings.Repeat("d", 32))},
		{Kind: DanClear, Source: str("fanmade"), Clear: num(1)},
		{Kind: DanClear, DanID: str(strings.Repeat("d", 32)), Clear: num(1)},
		{Kind: DanClear, Source: str("fanmade"), DanID: str(strings.Repeat("d", 32)), Clear: num(1), Courses: []string{"Oni"}},
		{Kind: DanClear, Source: str("fanmade"), DanID: str(strings.Repeat("d", 32)), Clear: num(1), Count: num(1)},
		{Kind: DanClear, Source: str("fanmade"), DanID: str(strings.Repeat("d", 32)), ChartID: str(strings.Repeat("1", 32)), Clear: num(1)},
		{Kind: ChartClear, Source: str("fanmade"), ChartID: str(strings.Repeat("1", 32)), DanID: str(strings.Repeat("d", 32)), Clear: num(1)},
		{Kind: SiteLogin, DanID: str(strings.Repeat("d", 32))},
		{Kind: BattleBoss, Series: str("enso_battle"), Stage: num(1)},
		{Kind: BattleBoss, Series: str(strings.Repeat("a", 32)), Stage: num(99)},
		{Kind: BattleBoss, Series: str("enso_battle"), Stage: num(0)},
		{Kind: BattleBoss, Series: str("enso_battle"), Stage: num(100)},
		{Kind: BattleBoss, Series: str("Enso"), Stage: num(1)},
		{Kind: BattleBoss, Series: str("enso-battle"), Stage: num(1)},
		{Kind: BattleBoss, Series: str(""), Stage: num(1)},
		{Kind: BattleBoss, Series: str(strings.Repeat("a", 33)), Stage: num(1)},
		{Kind: BattleBoss, Stage: num(1)},
		{Kind: BattleBoss, Series: str("enso_battle")},
		{Kind: BattleBoss, Series: str("enso_battle"), Stage: num(1), Source: str("fanmade")},
		{Kind: BattleBoss, Series: str("enso_battle"), Stage: num(1), Clear: num(1)},
		{Kind: BattleBoss, Series: str("enso_battle"), Stage: num(1), Count: num(1)},
		{Kind: BattleBoss, Series: str("enso_battle"), Stage: num(1), Courses: []string{"Oni"}},
		{Kind: ChartsUploaded, Count: num(1), Courses: []string{"Hard"}},
		{Kind: SiteLogin, Courses: []string{"Easy"}},
		{Kind: BattleBoss, Series: str("enso_battle"), Stage: num(1), DanID: str(strings.Repeat("d", 32))},
		{Kind: SiteLogin, Series: str("enso_battle")},
		{Kind: GameLogin, Stage: num(1)},
		{Kind: ChartsUploaded, Count: num(1), Series: str("enso_battle"), Stage: num(1)},
		{Kind: ChartClear, Source: str("fanmade"), ChartID: str(strings.Repeat("1", 32)), Clear: num(1), Stage: num(1)},
	}
	items := []Rule{title, part,
		{Item: ItemTitle, DonPart: str("paint"), DonItem: num(2)},
		{Item: ItemDonItem, TitleID: str("t")},
		{Item: ItemDonItem, TitleID: str("t"), DonPart: str("paint"), DonItem: num(2)},
	}
	for i, item := range items {
		for j, c := range conditions {
			r := c
			// The set as it is named, whether or not a rule keeps one like it.
			var courses *int
			for _, name := range r.Courses {
				if courses == nil {
					courses = new(int)
				}
				*courses |= 1 << slices.Index(Courses, name)
			}
			r.Item, r.TitleID, r.DonPart, r.DonItem = item.Item, item.TitleID, item.DonPart, item.DonItem
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			_, err = tx.Exec(ctx, `INSERT INTO net.reward_rules(item,title_id,don_part,don_item,kind,source,chart_id,dan_id,category_flag,course_flags,clear,count,series,stage)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`, r.Item, r.TitleID, r.DonPart, r.DonItem, r.Kind, r.Source, r.ChartID, r.DanID, r.CategoryFlag, courses, r.Clear, r.Count, r.Series, r.Stage)
			tx.Rollback(ctx)
			if taken := err == nil; taken != r.Valid() {
				t.Errorf("item %d, conditions %d: table takes it %v, Valid %v (%v)", i, j, taken, r.Valid(), err)
			}
		}
	}
}

// A rule names its courses each once and from the lowest, and never all of them: that is any
// course, and is kept as none. So the same courses are always the same rule.
func TestARuleKeepsItsCoursesOneWay(t *testing.T) {
	for _, c := range []struct {
		named, kept []string
		known       bool
	}{
		{nil, []string{}, true},
		{[]string{"Oni"}, []string{"Oni"}, true},
		{[]string{"Edit", "Oni", "Edit"}, []string{"Oni", "Edit"}, true},
		{[]string{"Edit", "Hard", "Easy", "Oni", "Normal"}, []string{}, true},
		{[]string{"Oni", "Ura"}, nil, false},
		{[]string{"oni"}, nil, false},
	} {
		kept, known := CanonicalCourses(c.named)
		if known != c.known || (known && !slices.Equal(kept, c.kept)) || (known && kept == nil) {
			t.Errorf("%v is kept as %v (%v), want %v (%v)", c.named, kept, known, c.kept, c.known)
		}
	}
	for _, c := range []struct {
		courses []string
		flags   int
		valid   bool
	}{
		{nil, 0, true}, {[]string{}, 0, true},
		{[]string{"Easy"}, 1, true}, {[]string{"Oni"}, 8, true}, {[]string{"Oni", "Edit"}, 24, true}, {[]string{"Easy", "Hard", "Edit"}, 21, true},
		{[]string{"Edit", "Oni"}, 0, false}, {[]string{"Oni", "Oni"}, 0, false}, {[]string{"Ura"}, 0, false},
		{[]string{"Easy", "Normal", "Hard", "Oni", "Edit"}, 0, false},
	} {
		flags, valid := Rule{Courses: c.courses}.courseFlags()
		if valid != c.valid || (flags == nil) != (c.flags == 0) || (flags != nil && *flags != c.flags) {
			t.Errorf("%v: flags %v, valid %v", c.courses, flags, valid)
		}
	}
}

// A rule counts the scores on the courses it names and no others: one for Oni is not met on
// Edit, though Edit is the higher. One that names none counts any course. A category rule
// without a count asks for every chart that has one of its courses.
func TestARuleCountsOnlyItsCourses(t *testing.T) {
	pool, add := world(t)
	ctx := context.Background()
	both, plain := strings.Repeat("1", 32), strings.Repeat("2", 32)
	oni := add(both, 1, bob)
	plainOni := add(plain, 1, bob)
	var edit int64
	if err := pool.QueryRow(ctx, `INSERT INTO fanmade.chart_difficulties(chart_id,course,side,level,content_hash,good_points,ok_points,long_hit_points,kiwami_threshold,scoring_version)
 VALUES($1,'Edit','single',10,'v2:'||repeat('e',64),1000,500,100,1000000,1) RETURNING id`, both).Scan(&edit); err != nil {
		t.Fatal(err)
	}
	// Alice cleared the first chart on Edit alone; bob both charts on Oni.
	clear(t, pool, alice, edit)
	clear(t, pool, bob, oni)
	clear(t, pool, bob, plainOni)
	str := func(s string) *string { return &s }
	num := func(n int) *int { return &n }
	chart := func(courses ...string) Rule {
		return Rule{Kind: ChartClear, Source: str("fanmade"), ChartID: &both, Clear: num(1), Courses: courses}
	}
	category := func(count *int, courses ...string) Rule {
		return Rule{Kind: CategoryClear, Source: str("fanmade"), CategoryFlag: num(1), Clear: num(1), Count: count, Courses: courses}
	}
	for _, c := range []struct {
		name string
		rule Rule
		want []string
	}{
		{"any course", chart(), []string{alice, bob}},
		{"Oni alone", chart("Oni"), []string{bob}},
		{"Edit alone", chart("Edit"), []string{alice}},
		{"Oni or Edit", chart("Oni", "Edit"), []string{alice, bob}},
		{"a course the chart has not", chart("Easy", "Hard"), []string{}},
		{"one chart of the category on Edit", category(num(1), "Edit"), []string{alice}},
		{"two charts of the category on Oni", category(num(2), "Oni"), []string{bob}},
		{"two charts of the category on any course", category(num(2)), []string{bob}},
		// Every chart that has the course: one has Edit, both have Oni.
		{"every chart of the category that has Edit", category(nil, "Edit"), []string{alice}},
		{"every chart of the category that has Oni", category(nil, "Oni"), []string{bob}},
		// No chart has it: nobody has cleared at least one.
		{"every chart of the category that has Easy", category(nil, "Easy"), []string{}},
	} {
		got, err := Meeting(ctx, pool, c.rule)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: met by %v, want %v (%v)", c.name, got, c.want, err)
		}
	}
	// A score judges the rule as it is kept: the title for Oni alone is not alice's.
	rule(t, pool, `kind,source,chart_id,clear,course_flags`, `'chart_clear','fanmade','`+both+`',1,8`)
	if got, err := Played(ctx, pool, "fanmade", alice, both); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	if got, err := Played(ctx, pool, "fanmade", bob, both); err != nil || !slices.Equal(got, []string{"title:t"}) {
		t.Fatal(got, err)
	}
	expect(t, pool, bob)
}

// The same rule twice is refused by the table.
func TestARuleIsMadeOnce(t *testing.T) {
	pool, _ := world(t)
	rule(t, pool, `kind,source,category_flag,clear`, `'category_clear','fanmade',1,1`)
	_, err := pool.Exec(context.Background(), `INSERT INTO net.reward_rules(item,title_id,kind,source,category_flag,clear) VALUES('title','t','category_clear','fanmade',1,1)`)
	if err == nil || !strings.Contains(fmt.Sprint(err), "reward_rules_once") {
		t.Fatal(err)
	}
	// The same conditions for other courses are another rule.
	courses := `INSERT INTO net.reward_rules(item,title_id,kind,source,category_flag,clear,course_flags) VALUES('title','t','category_clear','fanmade',1,1,$1)`
	for _, flags := range []int{8, 24} {
		if _, err = pool.Exec(context.Background(), courses, flags); err != nil {
			t.Fatal(flags, err)
		}
	}
	if _, err = pool.Exec(context.Background(), courses, 8); err == nil || !strings.Contains(fmt.Sprint(err), "reward_rules_once") {
		t.Fatal(err)
	}
	// A boss rule is the same rule only with the same series and stage.
	boss := `INSERT INTO net.reward_rules(item,title_id,kind,series,stage) VALUES('title','t','battle_boss',$1,$2)`
	for _, c := range []struct {
		series string
		stage  int
	}{{"enso_battle", 2}, {"enso_battle", 3}, {"little", 2}} {
		if _, err = pool.Exec(context.Background(), boss, c.series, c.stage); err != nil {
			t.Fatal(c, err)
		}
	}
	if _, err = pool.Exec(context.Background(), boss, "enso_battle", 2); err == nil || !strings.Contains(fmt.Sprint(err), "reward_rules_once") {
		t.Fatal(err)
	}
}

// What a rule gave stays given: no longer meeting the rule (a chart added to the category, the
// score retired, the chart deleted), the rule made harder or deleted, and judging the rules again
// take nothing back. Only a manager takes an item back, by hand.
func TestWhatARuleGaveStaysGiven(t *testing.T) {
	pool, add := world(t)
	ctx := context.Background()
	a := add(strings.Repeat("1", 32), 1, bob)
	clear(t, pool, alice, a)
	all := rule(t, pool, `kind,source,category_flag,clear`, `'category_clear','fanmade',1,1`)
	if n, err := Backfill(ctx, pool, all); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	expect(t, pool, alice)
	pass := func() {
		t.Helper()
		if _, err := ChartsChanged(ctx, pool, "fanmade"); err != nil {
			t.Fatal(err)
		}
		if _, err := judgeAll(ctx, pool); err != nil {
			t.Fatal(err)
		}
		expect(t, pool, alice)
	}
	// Another chart in the category: alice no longer has all of it.
	add(strings.Repeat("2", 32), 1, bob)
	pass()
	// Her score retired, then the chart deleted.
	if _, err := pool.Exec(ctx, `UPDATE fanmade.scores SET is_latest=false`); err != nil {
		t.Fatal(err)
	}
	pass()
	if _, err := pool.Exec(ctx, `DELETE FROM fanmade.scores; DELETE FROM fanmade.charts WHERE id='`+strings.Repeat("1", 32)+`'`); err != nil {
		t.Fatal(err)
	}
	pass()
	// The rule made harder, then deleted.
	if _, err := pool.Exec(ctx, `UPDATE net.reward_rules SET clear=3,count=50 WHERE id=$1`, all.ID); err != nil {
		t.Fatal(err)
	}
	pass()
	if _, err := pool.Exec(ctx, `DELETE FROM net.reward_rules`); err != nil {
		t.Fatal(err)
	}
	pass()
}

// keep keeps user's 演奏バトル save in series with beaten as its mask of bosses beaten, as package
// battle would.
func keep(t *testing.T, pool *pgxpool.Pool, user, series string, beaten int) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `INSERT INTO net.battle_progress(user_id,series,state) VALUES($1,$2,jsonb_build_object('stage',1,'beaten',$3::int))
 ON CONFLICT(user_id,series) DO UPDATE SET state=EXCLUDED.state,revision=net.battle_progress.revision+1`, user, series, beaten); err != nil {
		t.Fatal(err)
	}
}

// A boss rule is met by a save in its series whose mask has its stage's bit: another stage or
// another series is not it. Making the rule gives to those who beat the boss already; a save
// gives to its player, once.
func TestABossBeatenInASaveMeetsItsRule(t *testing.T) {
	pool, _ := world(t)
	ctx := context.Background()
	keep(t, pool, alice, "enso_battle", 1<<2|1<<5)
	keep(t, pool, bob, "enso_battle", 1<<3)
	keep(t, pool, bob, "little", 1<<2)
	r := rule(t, pool, `kind,series,stage`, `'battle_boss','enso_battle',2`)
	if n, err := Backfill(ctx, pool, r); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	expect(t, pool, alice)
	if got, err := BattleSaved(ctx, pool, bob, "enso_battle"); err != nil || len(got) != 0 {
		t.Fatal("stage 3 met stage 2", got, err)
	}
	if got, err := BattleSaved(ctx, pool, bob, "little"); err != nil || len(got) != 0 {
		t.Fatal("another series met it", got, err)
	}
	// Bob beats stage 2's boss.
	keep(t, pool, bob, "enso_battle", 1<<3|1<<2)
	if got, err := BattleSaved(ctx, pool, bob, "enso_battle"); err != nil || !slices.Equal(got, []string{"title:t"}) {
		t.Fatal(got, err)
	}
	if got, err := BattleSaved(ctx, pool, bob, "enso_battle"); err != nil || len(got) != 0 {
		t.Fatal("given twice", got, err)
	}
	expect(t, pool, alice, bob)
	// A stage past the mask's bits is never met, and is no error.
	far := rule(t, pool, `kind,series,stage`, `'battle_boss','enso_battle',99`)
	if n, err := Backfill(ctx, pool, far); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if _, err := BattleSaved(ctx, pool, bob, "Enso"); err == nil {
		t.Fatal("a series that cannot be was judged")
	}
	if _, err := BattleSaved(ctx, pool, "", "enso_battle"); err == nil {
		t.Fatal("nobody was judged")
	}
}

// The reward of what a rule gave says what earned it (data.earned): the rule, its kind and, for a
// boss, the series and stage. A reward no rule gave has none.
func TestARewardSaysWhichBossEarnedIt(t *testing.T) {
	pool, _ := world(t)
	ctx := context.Background()
	keep(t, pool, alice, "enso_battle", 1<<2)
	title := rule(t, pool, `kind,series,stage`, `'battle_boss','enso_battle',2`)
	var part int64
	if err := pool.QueryRow(ctx, `INSERT INTO net.reward_rules(item,don_part,don_item,kind,series,stage) VALUES('don_item','paint',2,'battle_boss','enso_battle',2) RETURNING id`).Scan(&part); err != nil {
		t.Fatal(err)
	}
	if got, err := BattleSaved(ctx, pool, alice, "enso_battle"); err != nil || !slices.Equal(got, []string{"title:t", "don:paint:2"}) {
		t.Fatal(got, err)
	}
	earned := func(kind string) string {
		t.Helper()
		var data string
		if err := pool.QueryRow(ctx, `SELECT data->>'earned' FROM net.rewards WHERE user_id=$1 AND kind=$2`, alice, kind).Scan(&data); err != nil {
			t.Fatal(kind, err)
		}
		return data
	}
	for kind, id := range map[string]int64{"title": title.ID, "don_item": part} {
		if got, want := earned(kind), fmt.Sprintf(`{"kind": "battle_boss", "rule": %d, "stage": 2, "series": "enso_battle"}`, id); got != want {
			t.Errorf("%s: earned %s, want %s", kind, got, want)
		}
	}
	for _, kind := range []string{"title", "don_item"} {
		var data string
		if err := pool.QueryRow(ctx, `SELECT data::text FROM net.rewards WHERE user_id=$1 AND kind=$2`, alice, kind).Scan(&data); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: data %s", kind, data)
	}
	// Given by hand: no earned at all.
	if _, err := pool.Exec(ctx, `INSERT INTO net.titles(id,name,style,visibility) VALUES('h','H','wood','public')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `WITH a AS (INSERT INTO net.awards(service,request_key,user_id,granted) VALUES('admin','hand',$1,'{"titles":["h"]}') RETURNING id)
 INSERT INTO net.user_titles(user_id,title_id,award_id) SELECT $1,'h',id FROM a`, bob); err != nil {
		t.Fatal(err)
	}
	var has bool
	if err := pool.QueryRow(ctx, `SELECT data ? 'earned' FROM net.rewards WHERE user_id=$1 AND data->'title'->>'id'='h'`, bob).Scan(&has); err != nil || has {
		t.Fatal("a reward by hand says it was earned", has, err)
	}
}

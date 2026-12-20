package httpapi

import (
	"context"
	"fmt"
	"ourtaiko.dev/net/internal/apidoc"
	"slices"
	"strings"
	"testing"

	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/rewards/rules"
)

// The administrators of the titles say what gives a title by itself; everyone can read it.
func TestAdministratorsKeepTheRulesOfTitles(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	app := New(pool, Config{Origin: origin, DevUserID: player, Sources: []Source{{ID: "fanmade", Categories: map[string]int{"game": 1, "pop": 4}}, {ID: "official", Categories: map[string]int{"namco": 1}}}})
	c := &client{t: t, handler: apidoc.Site(t, app.Handler())}
	c.json("POST", "/api/admin/titles/first/rules", `{"kind":"site_login"}`, 401, nil)
	c.signIn()
	c.json("PUT", "/api/admin/titles/first", `{"name":"はじめまして",`+c.look("lumen-title-wood", "", "", false)+`}`, 200, nil)
	c.json("POST", "/api/admin/titles/none/rules", `{"kind":"site_login"}`, 404, nil)

	// A rule gives its title at once to those who meet it: the administrator is signed in.
	var made struct {
		Rule    rules.Listed
		Granted int
	}
	c.json("POST", "/api/admin/titles/first/rules", `{"kind":"site_login"}`, 201, &made)
	if made.Granted != 1 || made.Rule.ID == 0 || made.Rule.Kind != "site_login" || made.Rule.Item != rules.ItemTitle || *made.Rule.TitleID != "first" {
		t.Fatal(made)
	}
	// The same rule again is the one there is.
	c.json("POST", "/api/admin/titles/first/rules", `{"kind":"site_login"}`, 409, nil)
	var held struct{ Titles []HeldTitle }
	c.json("GET", "/api/users/"+player+"/titles", "", 200, &held)
	if len(held.Titles) != 1 || held.Titles[0].Title.ID != "first" || held.Titles[0].Service != "rule" {
		t.Fatal(held)
	}
	// What a rule gave is not a 段位 attempt.
	var dans struct{ History []AwardRecord }
	c.json("GET", "/api/users/"+player+"/dans", "", 200, &dans)
	if len(dans.History) != 0 {
		t.Fatal(dans)
	}

	// Each kind has its own fields, and nothing else.
	for _, body := range []string{
		`{"kind":"nothing"}`,
		`{"kind":"site_login","count":2}`,
		`{"kind":"game_login","source":"fanmade"}`,
		`{"kind":"chart_clear","source":"fanmade","clear":1}`,
		`{"kind":"chart_clear","source":"fanmade","chartId":"x","clear":4}`,
		`{"kind":"chart_clear","source":"elsewhere","chartId":"x","clear":1}`,
		`{"kind":"category_clear","source":"fanmade","clear":1}`,
		`{"kind":"category_clear","source":"fanmade","category":"namco","clear":1}`,
		`{"kind":"category_clear","source":"fanmade","category":"game","clear":1,"courses":["Ura"]}`,
		`{"kind":"category_clear","source":"fanmade","category":"game","clear":1,"count":0}`,
		`{"kind":"charts_uploaded"}`,
		`{"kind":"charts_uploaded","count":3,"clear":1}`,
		// Players upload to the fanmade source alone: an upload rule names no source.
		`{"kind":"charts_uploaded","source":"fanmade","count":3}`,
	} {
		c.json("POST", "/api/admin/titles/first/rules", body, 422, nil)
	}
	// A chart has to be there, published.
	c.json("POST", "/api/admin/titles/first/rules", `{"kind":"chart_clear","source":"fanmade","chartId":"missing","clear":1}`, 422, nil)
	const chart = "cccccccccccccccccccccccccccccccc"
	if _, err := pool.Exec(ctx, `INSERT INTO fanmade.chart_resources(storage_key,original_filename,sha256,byte_size,extension) VALUES('k1','a.tja',repeat('a',64),1,'tja'),('k2','a.ogg',repeat('b',64),1,'ogg')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO fanmade.charts(id,owner_ids,title,title_translations,bpm,duration,tja_file,audio_file)
 SELECT $1,ARRAY[$2::text],'さいたま2000','{"en":"Saitama 2000"}',120,10,(SELECT id FROM fanmade.chart_resources WHERE storage_key='k1'),(SELECT id FROM fanmade.chart_resources WHERE storage_key='k2')`, chart, player); err != nil {
		t.Fatal(err)
	}
	c.json("POST", "/api/admin/titles/first/rules", fmt.Sprintf(`{"kind":"chart_clear","source":"fanmade","chartId":%q,"courses":["Edit","Oni","Oni"],"clear":2}`, chart), 201, &made)
	if made.Granted != 0 || made.Rule.Chart == nil || made.Rule.Chart.Title != "さいたま2000" || made.Rule.Chart.Gone || !slices.Equal(made.Rule.Courses, []string{"Oni", "Edit"}) || *made.Rule.Clear != 2 {
		t.Fatal(made)
	}
	c.json("POST", "/api/admin/titles/first/rules", `{"kind":"category_clear","source":"fanmade","category":"pop","clear":1,"count":10}`, 201, &made)
	if made.Rule.Category == nil || *made.Rule.Category != "pop" || *made.Rule.Count != 10 {
		t.Fatal(made)
	}
	// A rule's conditions change; its item does not.
	category := made.Rule.ID
	path := fmt.Sprintf("/api/admin/rules/%d", category)
	guestEdit := &client{t: t, handler: apidoc.Site(t, app.Handler())}
	guestEdit.json("PUT", path, `{"kind":"category_clear","source":"fanmade","category":"pop","clear":1,"count":5}`, 401, nil)
	c.json("PUT", path, `{"kind":"category_clear","source":"fanmade","category":"pop","clear":1,"count":0}`, 422, nil)
	c.json("PUT", "/api/admin/rules/999999", `{"kind":"site_login"}`, 404, nil)
	c.json("PUT", path, `{"kind":"site_login"}`, 409, nil)
	c.json("PUT", path, `{"kind":"category_clear","source":"fanmade","category":"game","clear":2,"count":5}`, 200, &made)
	if made.Rule.ID != category || *made.Rule.Category != "game" || *made.Rule.Count != 5 || *made.Rule.Clear != 2 || *made.Rule.TitleID != "first" {
		t.Fatal(made)
	}
	// The player has one chart there already.
	c.json("POST", "/api/admin/titles/first/rules", `{"kind":"charts_uploaded","count":1}`, 201, &made)
	if made.Granted != 0 {
		t.Fatal("the title was held already", made)
	}
	last := made.Rule.ID

	// A private title, its maker's alone, takes no rules.
	var own Title
	c.json("POST", "/api/me/titles", `{"name":"わたしの",`+c.look("lumen-title-wood", "", "", false)+`}`, 201, &own)
	c.json("POST", "/api/admin/titles/"+own.ID+"/rules", `{"kind":"site_login"}`, 422, nil)

	// Anyone reads the rules with the catalog.
	guest := &client{t: t, handler: apidoc.Site(t, app.Handler())}
	var catalog struct {
		Titles     []Title
		Rules      []rules.Listed
		Categories map[string][]string
	}
	guest.json("GET", "/api/titles", "", 200, &catalog)
	// With the categories a rule may name, in the order of their bits.
	if fmt.Sprint(catalog.Categories) != "map[fanmade:[game pop] official:[namco]]" {
		t.Fatal(catalog.Categories)
	}
	if len(catalog.Rules) != 4 || catalog.Rules[1].Chart.ID != chart || !strings.Contains(string(catalog.Rules[1].Chart.TitleTranslations), "Saitama 2000") {
		t.Fatal(catalog.Rules)
	}

	// Removing a rule leaves what it gave; removing the title removes its rules.
	guest.json("DELETE", fmt.Sprintf("/api/admin/rules/%d", last), "", 401, nil)
	c.json("DELETE", fmt.Sprintf("/api/admin/rules/%d", last), "", 200, nil)
	c.json("DELETE", fmt.Sprintf("/api/admin/rules/%d", last), "", 404, nil)
	c.json("DELETE", "/api/admin/rules/x", "", 404, nil)
	c.json("GET", "/api/users/"+player+"/titles", "", 200, &held)
	if len(held.Titles) != 2 || held.Titles[0].Title.ID != own.ID || held.Titles[1].Title.ID != "first" {
		t.Fatal(held)
	}
	c.json("DELETE", "/api/admin/titles/first", "", 200, nil)
	guest.json("GET", "/api/titles", "", 200, &catalog)
	if len(catalog.Rules) != 0 {
		t.Fatal(catalog.Rules)
	}
}

// The built-in account owns the charts the site imported but has uploaded nothing: no rule gives
// it a title.
func TestTheBuiltInAccountEarnsNoUploadTitles(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	app := New(pool, Config{Origin: origin, DevUserID: player, Sources: []Source{{ID: "fanmade", Categories: map[string]int{"game": 1}}}})
	c := &client{t: t, handler: apidoc.Site(t, app.Handler())}
	c.signIn()
	if _, err := pool.Exec(ctx, `INSERT INTO fanmade.chart_resources(storage_key,original_filename,sha256,byte_size,extension) VALUES(repeat('a',64)||'.tja','a.tja',repeat('a',64),1,'tja'),(repeat('b',64)||'.ogg','a.ogg',repeat('b',64),1,'ogg')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO fanmade.charts(id,owner_ids,title,bpm,duration,demo_end,tja_file,audio_file,category_flags)
 SELECT repeat('c',32),ARRAY[$1::text],'Song',120,10,10,(SELECT id FROM fanmade.chart_resources WHERE extension='tja'),(SELECT id FROM fanmade.chart_resources WHERE extension='ogg'),1`, account.SystemUserID); err != nil {
		t.Fatal(err)
	}
	c.json("PUT", "/api/admin/titles/first", `{"name":"はじめまして",`+c.look("lumen-title-wood", "", "", false)+`}`, 200, nil)
	var made struct{ Granted int }
	c.json("POST", "/api/admin/titles/first/rules", `{"kind":"charts_uploaded","count":1}`, 201, &made)
	if made.Granted != 0 {
		t.Fatal(made)
	}
}

// A 段位 course is named only once it is fixed: what passing it means cannot change behind the
// rule's back. Its verdict goes up to 6 (gold, all good).
func TestARuleNamesAFixedDanCourse(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	app := New(pool, Config{Origin: origin, DevUserID: player, Sources: []Source{{ID: "fanmade"}, {ID: "official"}}})
	c := &client{t: t, handler: apidoc.Site(t, app.Handler())}
	c.signIn()
	c.json("PUT", "/api/admin/titles/first", `{"name":"はじめまして",`+c.look("lumen-title-wood", "", "", false)+`}`, 200, nil)
	var made struct {
		Rule    rules.Listed
		Granted int
	}
	const dan = "dddddddddddddddddddddddddddddddd"
	if _, err := pool.Exec(ctx, `INSERT INTO fanmade.dan_courses(id,owner_id,title,exams,code) VALUES($1,$2,'{"ja":"十段"}','[]','DAN001')`, dan, player); err != nil {
		t.Fatal(err)
	}
	danRule := func(clear int) string {
		return fmt.Sprintf(`{"kind":"dan_clear","source":"fanmade","danId":%q,"clear":%d}`, dan, clear)
	}
	var problemBody struct{ Code string }
	c.json("POST", "/api/admin/titles/first/rules", danRule(4), 422, &problemBody)
	if problemBody.Code != "RULE_DAN_NOT_FIXED" {
		t.Fatal(problemBody)
	}
	c.json("POST", "/api/admin/titles/first/rules", fmt.Sprintf(`{"kind":"dan_clear","source":"official","danId":%q,"clear":4}`, dan), 422, &problemBody)
	if problemBody.Code != "RULE_DAN_NOT_FOUND" {
		t.Fatal(problemBody)
	}
	if _, err := pool.Exec(ctx, `UPDATE fanmade.dan_courses SET fixed_at=now() WHERE id=$1`, dan); err != nil {
		t.Fatal(err)
	}
	c.json("POST", "/api/admin/titles/first/rules", danRule(7), 422, nil)
	c.json("POST", "/api/admin/titles/first/rules", fmt.Sprintf(`{"kind":"dan_clear","source":"fanmade","danId":%q,"clear":4,"courses":["Oni"]}`, dan), 422, nil)
	c.json("POST", "/api/admin/titles/first/rules", danRule(6), 201, &made)
	if made.Rule.Dan == nil || made.Rule.Dan.Code != "DAN001" || !made.Rule.Dan.Fixed || made.Rule.Dan.Gone || !strings.Contains(string(made.Rule.Dan.Title), "十段") || *made.Rule.Clear != 6 {
		t.Fatal(made)
	}
}

// A rule names a 演奏バトル series and the stage whose boss is to be beaten; making it gives to the
// players whose save there has that boss beaten already.
func TestARuleNamesABossOfABattleSeries(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	app := New(pool, Config{Origin: origin, DevUserID: player, Sources: []Source{{ID: "fanmade"}}})
	c := &client{t: t, handler: apidoc.Site(t, app.Handler())}
	c.signIn()
	c.json("PUT", "/api/admin/titles/first", `{"name":"はじめまして",`+c.look("lumen-title-wood", "", "", false)+`}`, 200, nil)
	if _, err := pool.Exec(ctx, `INSERT INTO net.battle_progress(user_id,series,state) VALUES($1,'enso_battle','{"beaten":4}')`, player); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{"kind":"battle_boss","series":"enso_battle"}`,
		`{"kind":"battle_boss","stage":2}`,
		`{"kind":"battle_boss","series":"enso_battle","stage":0}`,
		`{"kind":"battle_boss","series":"enso_battle","stage":100}`,
		`{"kind":"battle_boss","series":"Enso Battle","stage":2}`,
		`{"kind":"battle_boss","series":"enso_battle","stage":2,"source":"fanmade"}`,
		`{"kind":"site_login","series":"enso_battle"}`,
	} {
		c.json("POST", "/api/admin/titles/first/rules", body, 422, nil)
	}
	var preview struct{ Meeting, Giving int }
	c.json("POST", "/api/admin/titles/first/rules/preview", `{"kind":"battle_boss","series":"enso_battle","stage":2}`, 200, &preview)
	if preview.Meeting != 1 || preview.Giving != 1 {
		t.Fatal(preview)
	}
	var made struct {
		Rule    rules.Listed
		Granted int
	}
	c.json("POST", "/api/admin/titles/first/rules", `{"kind":"battle_boss","series":"enso_battle","stage":3}`, 201, &made)
	if made.Granted != 0 || made.Rule.Kind != rules.BattleBoss || *made.Rule.Series != "enso_battle" || *made.Rule.Stage != 3 {
		t.Fatal(made)
	}
	c.json("PUT", fmt.Sprintf("/api/admin/rules/%d", made.Rule.ID), `{"kind":"battle_boss","series":"enso_battle","stage":2}`, 200, &made)
	if made.Granted != 1 || *made.Rule.Stage != 2 {
		t.Fatal(made)
	}
	c.json("POST", "/api/admin/titles/first/rules", `{"kind":"battle_boss","series":"enso_battle","stage":2}`, 409, nil)
	// Another kind leaves no series or stage behind.
	c.json("PUT", fmt.Sprintf("/api/admin/rules/%d", made.Rule.ID), `{"kind":"game_login"}`, 200, &made)
	if made.Rule.Series != nil || made.Rule.Stage != nil {
		t.Fatal(made)
	}
}

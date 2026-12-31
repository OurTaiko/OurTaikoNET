package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"ourtaiko.dev/net/internal/apidoc"

	"ourtaiko.dev/net/internal/web"
)

func TestCategoriesFlow(t *testing.T) {
	pool := testDB(t, Fanmade)
	ctx := context.Background()
	const origin = "http://localhost"
	token := strings.Repeat("a", 64)
	gameToken := strings.Repeat("b", 64)
	otherToken := strings.Repeat("c", 64)
	if _, err := pool.Exec(ctx, `INSERT INTO test_sso_users(id,username,password_hash) VALUES('89b6ef3a5cb57b6e04f74711d15a8a5f','testd46774d30dd1','unused'),('9b893bc6d9422c93536ff0df503b81e9','test9b893bc6d942','unused');`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO test_sessions(token_hash,user_id,csrf_token,expires_at) VALUES($1,'89b6ef3a5cb57b6e04f74711d15a8a5f','csrf',now()+interval '1 day'),($2,'89b6ef3a5cb57b6e04f74711d15a8a5f','csrf',now()+interval '1 day'),($3,'9b893bc6d9422c93536ff0df503b81e9','csrf',now()+interval '1 day')`, web.Hash(token), web.Hash("game:"+gameToken), web.Hash(otherToken)); err != nil {
		t.Fatal(err)
	}
	handler := asWebsite(apidoc.Source(t, testServer(t, pool, Config{Origin: origin, Storage: t.TempDir()}).Handler()))
	call := func(method, path, body, actor string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if strings.Contains(path, "/game/") {
			if actor != "" {
				r.Header.Set("Authorization", "Bearer "+actor)
			}
		} else {
			r.Header.Set("Origin", origin)
			r.Header.Set("X-CSRF-Token", "csrf")
			r.AddCookie(&http.Cookie{Name: "ourtaiko_session", Value: actor})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	audio, err := os.ReadFile("../../kit/audio/testdata/cbr.mp3")
	if err != nil {
		t.Fatal(err)
	}
	post := func(selection, key string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		tf, _ := form.CreateFormFile("tja", "chart.tja")
		tf.Write([]byte("TITLE:Category Test\nBPM:120\nWAVE:cbr.mp3\nCOURSE:Oni\nLEVEL:5\n#START\n1000,\n#END\n"))
		af, _ := form.CreateFormFile("audio", "cbr.mp3")
		af.Write(audio)
		if selection != "" {
			form.WriteField("categoryIds", selection)
		}
		form.Close()
		r := httptest.NewRequest("POST", "/api/charts", &body)
		r.Header.Set("Content-Type", form.FormDataContentType())
		r.Header.Set("Origin", origin)
		r.Header.Set("X-CSRF-Token", "csrf")
		r.Header.Set("Idempotency-Key", key)
		r.AddCookie(&http.Cookie{Name: "ourtaiko_session", Value: token})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	decodeChart := func(w *httptest.ResponseRecorder, status int) Chart {
		t.Helper()
		var c Chart
		if w.Code != status || json.Unmarshal(w.Body.Bytes(), &c) != nil {
			t.Fatalf("wanted %d: %d %s", status, w.Code, w.Body.String())
		}
		return c
	}
	w := call("GET", "/api/categories", "", "")
	var catalog struct{ Items []Category }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &catalog) != nil || len(catalog.Items) != 8 {
		t.Fatal(w.Body.String())
	}
	wantCatalog := []Category{
		{ID: "game", Title: "Non-Rhythm Game", Genre: "GAME"}, {ID: "vocaloid", Title: "Vocaloid", Genre: "VOCALOID"},
		{ID: "pop", Title: "Pop", Genre: "J-POP"}, {ID: "classics", Title: "Classics", Genre: "CLASSICAL"},
		{ID: "variety", Title: "Variety", Genre: "VARIETY"}, {ID: "anime", Title: "Anime", Genre: "ANIME"},
		{ID: "rhythm-game", Title: "Rhythm Game", Genre: "NAMCO"}, {ID: "kids", Title: "Kids", Genre: "CHILDREN"},
	}
	// The names in other languages are TestCategoryNamesAreTheWebsites'.
	for i, category := range catalog.Items {
		if category.TitleTranslations["zh"] == "" {
			t.Fatal("no Chinese name", category)
		}
		catalog.Items[i].TitleTranslations = nil
	}
	// No chart is published yet: every count is 0.
	if !reflect.DeepEqual(catalog.Items, wantCatalog) {
		t.Fatal("catalog metadata/order changed", catalog)
	}
	defaultIDs := []string{}
	for _, raw := range []string{"", "[]", "null"} {
		c := decodeChart(post(raw, web.NewID()), 201)
		defaultIDs = append(defaultIDs, c.ID)
		if !reflect.DeepEqual(c.CategoryIDs, []string{"variety"}) {
			t.Fatal("default", c.CategoryIDs)
		}
	}
	key := web.NewID()
	c := decodeChart(post(`["pop","anime","game","pop"]`, key), 201)
	if !reflect.DeepEqual(c.CategoryIDs, []string{"anime", "game", "pop"}) {
		t.Fatal(c.CategoryIDs)
	}
	var flags int32
	if err = pool.QueryRow(ctx, `SELECT category_flags FROM charts WHERE id=$1`, c.ID).Scan(&flags); err != nil || flags != 37 {
		t.Fatal("multi-category storage", flags, err)
	}
	retry := decodeChart(post(`["game","pop","anime"]`, key), 200)
	if retry.ID != c.ID {
		t.Fatal("duplicate upload")
	}
	if w = post(`["classics"]`, key); w.Code != 409 {
		t.Fatal("category change reused upload key", w.Code, w.Body.String())
	}
	for _, raw := range []string{`"game"`, `["missing"]`, `[null]`, `[1]`, `{}`} {
		if w = post(raw, web.NewID()); w.Code != 422 {
			t.Fatal("invalid category accepted", raw, w.Code, w.Body.String())
		}
	}
	// Deliberately disagree with ID order and include a timestamp tie.
	sort.Strings(defaultIDs)
	if _, err = pool.Exec(ctx, `UPDATE charts SET published_at=CASE WHEN id=$1 THEN '2024-01-01'::timestamptz WHEN id=$2 THEN '2020-01-01'::timestamptz ELSE '2022-01-01'::timestamptz END`, c.ID, defaultIDs[1]); err != nil {
		t.Fatal(err)
	}
	if w = call("GET", "/api/game/bootstrap", "", gameToken); w.Code != 404 {
		t.Fatal("bootstrap has been removed", w.Code, w.Body.String())
	}
	// The catalog is the same list for a guest and an account, nothing personal.
	w = call("GET", "/api/game/catalog", "", gameToken)
	var songList map[string]json.RawMessage
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &songList) != nil || w.Header().Get("Deprecation") != "" || songList["charts"] == nil || songList["categories"] == nil || songList["scores"] != nil || songList["user"] != nil {
		t.Fatal("catalog must carry the songs and nothing personal", w.Body.String())
	}
	// Game clients signed in at the SSO trade their account for a session of this service.
	var sso map[string]string
	if json.Unmarshal(songList["sso"], &sso) != nil || sso["service"] != "fanmade" || !strings.HasPrefix(sso["issuer"], "http://127.0.0.1:") || len(sso) != 2 {
		t.Fatal("catalog must name this service at the SSO", string(songList["sso"]))
	}
	var summary struct {
		ChartCount int
		Charts     []Chart
		Categories []Category
	}
	if err = json.Unmarshal(w.Body.Bytes(), &summary); err != nil || summary.ChartCount != 4 || len(summary.Charts) != 4 || len(summary.Categories) != 8 {
		t.Fatal("server total must count unique charts", w.Body.String(), err)
	}
	wantCounts := map[string]int{"game": 1, "pop": 1, "variety": 3, "classics": 0, "vocaloid": 0, "anime": 1}
	for _, category := range summary.Categories {
		if category.ID == "anime" && (category.Title != "Anime" || category.Genre != "ANIME") {
			t.Fatal("game Anime metadata", category)
		}
		if category.ChartCount != wantCounts[category.ID] {
			t.Fatal("category count", category)
		}
	}
	// The website's catalog counts the same published charts, and its list filters by
	// category, and by a course and star level that hold for the same block.
	w = call("GET", "/api/categories", "", "")
	var site struct {
		ChartCount int
		Items      []Category
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &site) != nil || site.ChartCount != 4 || len(site.Items) != 8 {
		t.Fatal("website catalog counts", w.Body.String())
	}
	for _, category := range site.Items {
		if category.ChartCount != wantCounts[category.ID] {
			t.Fatal("website category count", category)
		}
	}
	listTotal := func(query string) int {
		t.Helper()
		w := call("GET", "/api/charts?"+query, "", "")
		var list struct{ Total int }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil {
			t.Fatal(query, w.Code, w.Body.String())
		}
		return list.Total
	}
	for id, want := range wantCounts {
		if got := listTotal("category=" + id); got != want {
			t.Fatal("category filter", id, got)
		}
	}
	for query, want := range map[string]int{"course=Oni&level=5": 4, "course=Oni": 4, "level=5": 4, "course=Easy": 0, "level=6": 0, "category=pop&course=Oni": 1} {
		if got := listTotal(query); got != want {
			t.Fatal("block filter", query, got)
		}
	}
	for _, query := range []string{"category=missing", "course=Tower", "course=oni", "level=0", "level=11", "level=x"} {
		if w = call("GET", "/api/charts?"+query, "", ""); w.Code != 400 {
			t.Fatal("invalid filter accepted", query, w.Code)
		}
	}
	// A category's songs as the game assembles them: the catalog filtered by categoryIds.
	categoryCharts := func(id string) []Chart {
		t.Helper()
		w := call("GET", "/api/game/catalog", "", gameToken)
		var result struct{ Charts []Chart }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		charts := []Chart{}
		for _, chart := range result.Charts {
			if slices.Contains(chart.CategoryIDs, id) {
				charts = append(charts, chart)
			}
		}
		return charts
	}
	seen := map[string]bool{}
	gotIDs := []string{}
	for _, chart := range summary.Charts {
		if seen[chart.ID] {
			t.Fatal("catalog charts must be unique", chart.ID)
		}
		seen[chart.ID] = true
		gotIDs = append(gotIDs, chart.ID)
	}
	if !reflect.DeepEqual(gotIDs, []string{c.ID, defaultIDs[2], defaultIDs[0], defaultIDs[1]}) {
		t.Fatal("newest uploads first, descending ID for equal timestamps", gotIDs)
	}
	for _, id := range []string{"game", "pop", "anime"} {
		charts := categoryCharts(id)
		if len(charts) != 1 || charts[0].ID != c.ID {
			t.Fatal(id, charts)
		}
	}
	if len(categoryCharts("classics")) != 0 {
		t.Fatal("empty category")
	}
	guest := call("GET", "/api/game/catalog", "", "")
	authed := call("GET", "/api/game/catalog", "", gameToken)
	var guestData, authData map[string]json.RawMessage
	if guest.Code != 200 || authed.Code != 200 || json.Unmarshal(guest.Body.Bytes(), &guestData) != nil || json.Unmarshal(authed.Body.Bytes(), &authData) != nil {
		t.Fatal("guest catalog", guest.Code, guest.Body.String())
	}
	if !reflect.DeepEqual(guestData, authData) {
		t.Fatal("guest must receive the same public catalog", guest.Body.String(), authed.Body.String())
	}
	if guest := decodeChart(call("GET", "/api/charts/"+c.ID+"?by=id", "", ""), 200); guest.ID != c.ID {
		t.Fatal("guest chart detail", guest)
	}
	for _, kind := range []string{"tja", "audio"} {
		w := call("GET", "/api/charts/"+c.ID+"/"+kind, "", "")
		if w.Code != 200 || w.Body.Len() == 0 {
			t.Fatal("guest download", kind, w.Code, w.Body.String())
		}
	}
	if w = call("GET", "/api/game/categories/game/charts", "", gameToken); w.Code != 404 {
		t.Fatal("the per-category list has been removed", w.Code, w.Body.String())
	}
	path := "/api/charts/" + c.ID
	if w = call("PATCH", path, `{"categoryIds":["classics"]}`, otherToken); w.Code != 403 {
		t.Fatal("nonowner changed categories")
	}
	if w = call("PATCH", path, `{"title":"Should roll back","categoryIds":["missing"]}`, token); w.Code != 422 {
		t.Fatal("invalid category patch")
	}
	after := decodeChart(call("GET", path+"?by=id", "", ""), 200)
	if after.Title != c.Title || !reflect.DeepEqual(after.CategoryIDs, c.CategoryIDs) {
		t.Fatal("partial invalid patch")
	}
	// An existing score must remain attached to the same song after reclassification.
	// The site works the score out from the counts (scores_shinuchi); it must survive the edits.
	var stored int
	if err = pool.QueryRow(ctx, `INSERT INTO scores(id,user_id,difficulty_id,good,ok,bad,score,drumroll,max_combo,payload_digest) VALUES('score','89b6ef3a5cb57b6e04f74711d15a8a5f',test_slot($1,'Oni'),1,0,0,1000,0,1,repeat('a',64))
 RETURNING score`, c.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	after = decodeChart(call("PATCH", path, `{"categoryIds":["classics","vocaloid"]}`, token), 200)
	if err = pool.QueryRow(ctx, `SELECT category_flags FROM charts WHERE id=$1`, c.ID).Scan(&flags); err != nil || flags != 10 {
		t.Fatal("category edit must replace, not accumulate bits", flags, err)
	}
	if after.ID != c.ID || after.TJAHash != c.TJAHash || after.AudioHash != c.AudioHash {
		t.Fatal("classification changed content identity")
	}
	if len(categoryCharts("game")) != 0 || len(categoryCharts("pop")) != 0 || len(categoryCharts("anime")) != 0 || len(categoryCharts("classics")) != 1 {
		t.Fatal("membership replacement failed")
	}
	after = decodeChart(call("PATCH", path, `{"title":"Renamed"}`, token), 200)
	if !reflect.DeepEqual(after.CategoryIDs, []string{"classics", "vocaloid"}) {
		t.Fatal("omitted PATCH categories reset selection")
	}
	after = decodeChart(call("PATCH", path, `{"categoryIds":["anime"]}`, token), 200)
	if !reflect.DeepEqual(after.CategoryIDs, []string{"anime"}) || len(categoryCharts("anime")) != 1 || len(categoryCharts("classics")) != 0 {
		t.Fatal("editing into Anime failed", after.CategoryIDs)
	}
	if after.ID != c.ID || after.TJAHash != c.TJAHash || after.AudioHash != c.AudioHash {
		t.Fatal("Anime classification changed content identity")
	}
	after = decodeChart(call("PATCH", path, `{"categoryIds":[]}`, token), 200)
	if !reflect.DeepEqual(after.CategoryIDs, []string{"variety"}) {
		t.Fatal("empty PATCH default")
	}
	var points int
	if err = pool.QueryRow(ctx, `SELECT score FROM scores WHERE id='score' AND difficulty_id=test_slot($1,'Oni')`, c.ID).Scan(&points); err != nil || points != stored {
		t.Fatal("lost score", err)
	}
	if w = call("DELETE", path, "", token); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, chart := range categoryCharts("variety") {
		if chart.ID == c.ID {
			t.Fatal("deleted chart leaked")
		}
	}
	w = call("GET", "/api/game/catalog", "", gameToken)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &summary) != nil || summary.ChartCount != 3 {
		t.Fatal("deleted chart counted", w.Body.String())
	}
	for _, chart := range summary.Charts {
		if chart.ID == c.ID {
			t.Fatal("deleted chart leaked through the catalog")
		}
	}
	for _, category := range summary.Categories {
		if category.ChartCount != len(categoryCharts(category.ID)) {
			t.Fatal("count differs from refreshed list", category)
		}
	}
}

// The game and the website call a category the same in the website's languages; in English the
// game keeps the title it always had.
func TestCategoryNamesAreTheWebsites(t *testing.T) {
	for folder, src := range map[string]*Source{"fanmade": Fanmade, "official": Official} {
		want := map[string]map[string]string{}
		for _, category := range src.Categories {
			want[category.ID] = map[string]string{"en": category.Title}
		}
		for language, file := range map[string]string{"ja": "ja", "ko": "ko", "zh": "zh-Hans"} {
			var words struct{ Categories map[string]string }
			websiteWords(t, "sources/"+folder+"/locales/"+file+".json", &words)
			for id, name := range words.Categories {
				if want[id] == nil {
					t.Fatalf("%s: the website names %s, which is no category", folder, id)
				}
				want[id][language] = name
			}
		}
		for _, category := range src.Categories {
			if !maps.Equal(category.TitleTranslations, want[category.ID]) {
				t.Errorf("%s %s: %v, the website's %v", folder, category.ID, category.TitleTranslations, want[category.ID])
			}
		}
	}
}

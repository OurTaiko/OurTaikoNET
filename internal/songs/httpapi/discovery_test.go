package httpapi

import (
	"net/url"
	"strings"
	"testing"

	"ourtaiko.dev/net/internal/kit/constants"
)

// discoveryParams is the chart list's filters as a query gives them.
func discoveryParams(q url.Values) DiscoveryParams {
	return DiscoveryParams{MinBpm: q.Get("minBpm"), MaxBpm: q.Get("maxBpm"), MinDuration: q.Get("minDuration"), MaxDuration: q.Get("maxDuration"),
		MinConstant: q.Get("minConstant"), MaxConstant: q.Get("maxConstant"), MinNotes: q.Get("minNotes"), MaxNotes: q.Get("maxNotes"),
		Focus: q.Get("focus"), Recent: q.Get("recent"), Played: q.Get("played"), Following: q.Get("following"), Newcomer: q.Get("newcomer")}
}

func TestDiscoveryFilters(t *testing.T) {
	for _, raw := range []string{"minBpm=0", "maxBpm=-3", "minBpm=+Inf", "minBpm=NaN", "maxBpm=1.2345", "minConstant=1e2", "minConstant=9.12", "maxConstant=15.6", "minConstant=10&maxConstant=9.9", "minBpm=180&maxBpm=179.999", "focus=unknown",
		"minDuration=0", "maxDuration=1.5", "minDuration=90&maxDuration=60", "minNotes=-1", "maxNotes=123456", "minNotes=900&maxNotes=500", "recent=day", "played=all"} {
		params, _ := url.ParseQuery(raw)
		if _, ok := readDiscoveryFilters(discoveryParams(params)); ok {
			t.Errorf("accepted %s", raw)
		}
	}
	for _, raw := range []string{"", "minBpm=134.895&maxBpm=134.895", "minConstant=0&maxConstant=15.5", "maxConstant=0", "focus=handspeed", "minBpm=87.5&focus=complex",
		"minDuration=60&maxDuration=120", "minNotes=500&maxNotes=900", "recent=week", "recent=year", "played=unplayed", "played=unag"} {
		params, _ := url.ParseQuery(raw)
		if _, ok := readDiscoveryFilters(discoveryParams(params)); !ok {
			t.Errorf("refused %s", raw)
		}
	}
}

func TestDiscoveryMatchesSameBlockAndRoute(t *testing.T) {
	bothSources(t, func(t *testing.T, w interactionWorld) {
		ctx := t.Context()
		oni := w.slot(t, w.song, "Oni")
		hard := w.slot(t, w.song, "Hard")
		exec := func(sql string, args ...any) {
			t.Helper()
			if _, err := w.s.DB.Exec(ctx, sql, args...); err != nil {
				t.Fatal(err)
			}
		}
		exec(`UPDATE charts SET bpm=85.00004577636719 WHERE id=$1`, w.song)
		exec(`UPDATE chart_difficulties SET level=9, branching=true, content_hash='v1:'||repeat('a',64) WHERE id=$1`, oni)
		exec(`UPDATE chart_difficulties SET content_hash='v1:'||repeat('b',64) WHERE id=$1`, hard)
		exec(`INSERT INTO constants_calibrations(version,params,rating_version,constants_version,route_count) VALUES (1,'{}',1,$1,3)`, constants.Version)
		insert := func(hash, route string, notes int, main, burst, rhythm float64) {
			exec(`INSERT INTO difficulty_constants(content_hash,route,constants_version,note_count,raw_stamina,raw_handspeed,raw_burst,raw_complex,raw_complex_ratio,raw_rhythm,raw_rhythm_ratio,calibration_version,sub_constant_1,main_constant,sub_constant_2,stamina,handspeed,burst,complex,rhythm)
 VALUES($1,$2,$3,$7,1,1,1,1,1,1,1,1,1,$4,1,1,1,$5,1,$6)`, "v1:"+strings.Repeat(hash, 64), route, constants.Version, main, burst, rhythm, notes)
		}
		insert("a", "master", 900, 11.47, 12, 10)
		insert("a", "normal", 400, 9, 7, 10)
		insert("b", "unbranched", 300, 8, 9, 9)
		check := func(q string, total int) {
			t.Helper()
			var page struct {
				Total int
				Items []Chart
			}
			if code := w.c.do("", "GET", "/api/charts?pageSize=1&"+q, "", &page); code != 200 || page.Total != total || len(page.Items) != total || total > 0 && page.Items[0].ID != w.song {
				t.Fatalf("%s: status %d total %d items %d", q, code, page.Total, len(page.Items))
			}
		}
		check("minBpm=85&maxBpm=85", 1)
		// Asked for them, the list carries each block's routes, as the chart's own page does.
		var listed struct{ Items []Chart }
		w.c.do("", "GET", "/api/charts?q=Song&with=constants", "", &listed)
		rated := map[string]int{}
		for _, d := range listed.Items[0].Difficulties {
			rated[d.Course] = len(d.Constants)
		}
		if rated["Oni"] != 2 || rated["Hard"] != 1 {
			t.Fatalf("constants in the list: %v", rated)
		}
		if code := w.c.do("", "GET", "/api/charts?with=everything", "", nil); code != 400 {
			t.Fatalf("an unknown with: %d", code)
		}
		check("course=Oni&level=9&minConstant=11.5&maxConstant=11.5&focus=burst", 1)
		check("minConstant=0&order=level", 1)
		check("course=Oni&maxConstant=8", 0)
		check("course=Hard&minConstant=9", 0)
		check("level=5&focus=rhythm", 1)
		check("level=9&minConstant=11&focus=rhythm", 0)
		check("maxConstant=9&focus=rhythm", 1)
		check("minBpm=100&focus=burst", 0)
		// The note count is a route's, with its rating.
		check("minNotes=900&maxNotes=900&focus=burst", 1)
		check("course=Hard&minNotes=301", 0)
		check("minNotes=350&maxNotes=450&minConstant=11", 0)
		// The length as written (whole seconds) and when it was published.
		exec(`UPDATE charts SET duration=95.9, created_at=now()-interval '10 days', published_at=now()-interval '10 days' WHERE id=$1`, w.song)
		check("minDuration=95&maxDuration=95", 1)
		check("minDuration=96", 0)
		check("recent=month&q=Song", 1)
		check("recent=week&q=Song", 0)
		exec(`UPDATE difficulty_constants SET constants_version=constants_version+1`)
		check("minConstant=0", 0)
		check("course=Oni", 1)
	})
}

func TestDiscoveryByWhatTheViewerHasYetToDo(t *testing.T) {
	// Fanmade charts have files; an official one registered without them cannot be played.
	w := interactionWorldOf(t, Fanmade)
	ctx := t.Context()
	oni := w.slot(t, w.song, "Oni")
	hard := w.slot(t, w.song, "Hard")
	w.slot(t, w.other, "Oni")
	alice := testUsers["alice"].ID
	play := func(id string, block int64, clear int, latest bool) {
		t.Helper()
		if _, err := w.s.DB.Exec(ctx, `INSERT INTO scores(id,user_id,difficulty_id,good,ok,bad,score,drumroll,max_combo,payload_digest,clear_status,is_latest)
 VALUES($1,$2,$3,1,0,0,1000,0,1,repeat('a',64),$4,$5)`, id, alice, block, clear, latest); err != nil {
			t.Fatal(err)
		}
	}
	total := func(user, q string) int {
		t.Helper()
		var page struct{ Total int }
		if code := w.c.do(user, "GET", "/api/charts?"+q, "", &page); code != 200 {
			t.Fatalf("%s: status %d", q, code)
		}
		return page.Total
	}
	if code := w.c.do("", "GET", "/api/charts?played=unplayed", "", nil); code != 401 {
		t.Fatalf("a played filter without a viewer: %d", code)
	}
	if n := total("alice", "played=unplayed"); n != 2 {
		t.Fatalf("nothing played yet: %d", n)
	}
	play("full", oni, 2, true)
	play("old", hard, 3, false)
	for q, want := range map[string]int{
		"played=unplayed":             2, // Song's Hard has no play of its current files
		"played=unplayed&course=Oni":  1,
		"played=uncleared&course=Oni": 1,
		"played=unfc&course=Oni":      1,
		"played=unag&course=Oni":      2,
		"played=unag&course=Hard":     1,
		"played=unplayed&course=Edit": 0,
	} {
		if n := total("alice", q); n != want {
			t.Errorf("%s: %d, want %d", q, n, want)
		}
	}
	// Another player's plays are their own.
	if n := total("bob", "played=unplayed&course=Oni"); n != 2 {
		t.Errorf("bob: %d", n)
	}
	// A random order is a draw from the same charts.
	if n := total("alice", "order=random&played=unfc&course=Oni"); n != 1 {
		t.Errorf("random: %d", n)
	}
}

func TestSearchByRelevance(t *testing.T) {
	bothSources(t, func(t *testing.T, w interactionWorld) {
		// Newer charts that only contain the keyword must not come before the one named so.
		w.addChart(t, strings.Repeat("1", 32), "Song of the East")
		w.addChart(t, strings.Repeat("2", 32), "Another Song")
		w.addChart(t, strings.Repeat("3", 32), "東方")
		if _, err := w.s.DB.Exec(t.Context(), `UPDATE charts SET title_translations='{"en":"song"}' WHERE id=$1`, strings.Repeat("3", 32)); err != nil {
			t.Fatal(err)
		}
		titles := func(q string) string {
			t.Helper()
			var page struct{ Items []Chart }
			if code := w.c.do("", "GET", "/api/charts?order=relevance&q="+q, "", &page); code != 200 {
				t.Fatalf("%s: status %d", q, code)
			}
			out := []string{}
			for _, c := range page.Items {
				out = append(out, c.Title)
			}
			return strings.Join(out, "|")
		}
		// Exact (the title, or a translation whatever its case), then by how it begins, then the rest.
		if got := titles("song"); got != "東方|Song|Song of the East|Another Song" {
			t.Fatalf("by relevance: %s", got)
		}
		if got := titles(""); !strings.Contains(got, "Other") {
			t.Fatalf("without a keyword every chart is there: %s", got)
		}
	})
}

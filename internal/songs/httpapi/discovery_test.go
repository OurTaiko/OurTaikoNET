package httpapi

import (
	"net/url"
	"strings"
	"testing"

	"ourtaiko.dev/net/internal/kit/constants"
)

func TestDiscoveryFilters(t *testing.T) {
	for _, raw := range []string{"minBpm=0", "maxBpm=-3", "minBpm=+Inf", "minBpm=NaN", "maxBpm=1.2345", "minConstant=1e2", "minConstant=9.12", "maxConstant=15.6", "minConstant=10&maxConstant=9.9", "minBpm=180&maxBpm=179.999", "focus=unknown"} {
		params, _ := url.ParseQuery(raw)
		if _, ok := readDiscoveryFilters(params); ok {
			t.Errorf("accepted %s", raw)
		}
	}
	for _, raw := range []string{"", "minBpm=134.895&maxBpm=134.895", "minConstant=0&maxConstant=15.5", "maxConstant=0", "focus=handspeed", "minBpm=87.5&focus=complex"} {
		params, _ := url.ParseQuery(raw)
		if _, ok := readDiscoveryFilters(params); !ok {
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
		insert := func(hash, route string, main, burst, rhythm float64) {
			exec(`INSERT INTO difficulty_constants(content_hash,route,constants_version,note_count,raw_stamina,raw_handspeed,raw_burst,raw_complex,raw_complex_ratio,raw_rhythm,raw_rhythm_ratio,calibration_version,sub_constant_1,main_constant,sub_constant_2,stamina,handspeed,burst,complex,rhythm)
 VALUES($1,$2,$3,100,1,1,1,1,1,1,1,1,1,$4,1,1,1,$5,1,$6)`, "v1:"+strings.Repeat(hash, 64), route, constants.Version, main, burst, rhythm)
		}
		insert("a", "master", 11.47, 12, 10)
		insert("a", "normal", 9, 7, 10)
		insert("b", "unbranched", 8, 9, 9)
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
		check("course=Oni&level=9&minConstant=11.5&maxConstant=11.5&focus=burst", 1)
		check("minConstant=0&order=level", 1)
		check("course=Oni&maxConstant=8", 0)
		check("course=Hard&minConstant=9", 0)
		check("level=5&focus=rhythm", 1)
		check("level=9&minConstant=11&focus=rhythm", 0)
		check("maxConstant=9&focus=rhythm", 1)
		check("minBpm=100&focus=burst", 0)
		exec(`UPDATE difficulty_constants SET constants_version=constants_version+1`)
		check("minConstant=0", 0)
		check("course=Oni", 1)
	})
}

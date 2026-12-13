package httpapi

import (
	"regexp"
	"strconv"

	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/kit/constants"
)

// discoveryFilters are the chart list's optional filters by what a chart is like and what the
// viewer has done on it. Absent bounds are open; "" is no filter.
type discoveryFilters struct {
	minBPM, maxBPM, minConstant, maxConstant     *float64
	minDuration, maxDuration, minNotes, maxNotes *float64
	focus                                        string
	// recent keeps charts published within a week, a month or a year.
	recent string
	// played keeps charts with a block the viewer has not yet played, cleared, full-comboed or
	// played all good: the least clear_status of the plays that would rule the block out.
	played string
	// following keeps charts of the players the viewer follows.
	following bool
	// newcomer keeps charts whose uploader has published newcomerCharts charts at most.
	newcomer bool
}

// newcomerCharts is how many charts a maker may have published and still be a newcomer.
const newcomerCharts = 3

var bpmNumber = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,3})?$`)
var constantNumber = regexp.MustCompile(`^[0-9]+(\.[0-9])?$`)
var wholeNumber = regexp.MustCompile(`^[0-9]{1,5}$`)

var recentSpans = map[string]string{"week": "7 days", "month": "30 days", "year": "365 days"}

// playedBelow maps a played filter to the clear_status a play must reach to rule a block out.
var playedBelow = map[string]int{"unplayed": 0, "uncleared": 1, "unfc": 2, "unag": 3}

// DiscoveryParams are discoveryFilters as the chart list's query gives them. The bounds stay
// text: their form is part of what is checked (a BPM has at most three decimals, a constant one).
type DiscoveryParams struct {
	MinBpm      string `query:"minBpm" pattern:"^[0-9]+(\\.[0-9]{1,3})?$" doc:"Lowest BPM, inclusive; a positive number with up to three decimals. Charts with unknown BPM (0) never match a BPM bound."`
	MaxBpm      string "query:\"maxBpm\" pattern:\"^[0-9]+(\\\\.[0-9]{1,3})?$\" doc:\"Highest BPM, inclusive; same form as `minBpm`, and not below it.\""
	MinDuration string `query:"minDuration" pattern:"^[0-9]{1,5}$" doc:"Shortest audio length in whole seconds, inclusive (positive, at most five digits). Compared with the length rounded down."`
	MaxDuration string "query:\"maxDuration\" pattern:\"^[0-9]{1,5}$\" doc:\"Longest audio length in whole seconds, inclusive; not below `minDuration`.\""
	MinConstant string `query:"minConstant" pattern:"^[0-9]+(\\.[0-9])?$" doc:"Lowest main difficulty constant of a rated route of the block, inclusive; 0–15.5 with at most one decimal. Blocks not rated yet never match."`
	MaxConstant string "query:\"maxConstant\" pattern:\"^[0-9]+(\\\\.[0-9])?$\" doc:\"Highest main difficulty constant, inclusive; same form as `minConstant`, and not below it.\""
	MinNotes    string `query:"minNotes" pattern:"^[0-9]{1,5}$" doc:"Lowest note count (don and ka notes of a rated route of the block), inclusive; positive, at most five digits."`
	MaxNotes    string "query:\"maxNotes\" pattern:\"^[0-9]{1,5}$\" doc:\"Highest note count, inclusive; not below `minNotes`.\""
	Focus       string `query:"focus" enum:"stamina,handspeed,burst,rhythm,complex" doc:"Only charts with a block whose strongest rated dimension (on one route) is this one."`
	Recent      string "query:\"recent\" enum:\"week,month,year\" doc:\"Only charts published within the last 7 (`week`), 30 (`month`) or 365 (`year`) days.\""
	Played      string "query:\"played\" enum:\"unplayed,uncleared,unfc,unag\" doc:\"Requires a session. Only playable charts with a block on which the viewer's latest-files plays have not yet reached a state: `unplayed` (no play), `uncleared` (no clear), `unfc` (no full combo), `unag` (no all-good).\""
	Following   string "query:\"following\" enum:\"yes\" doc:\"Requires a session. `yes` keeps only charts owned by a player the viewer follows.\""
	Newcomer    string "query:\"newcomer\" enum:\"yes\" doc:\"`yes` keeps only charts whose uploader (first owner) has at most 3 published charts. Never matches on the official source, whose charts belong to the system account.\""
}

func readDiscoveryFilters(q DiscoveryParams) (discoveryFilters, bool) {
	f := discoveryFilters{focus: q.Focus, recent: q.Recent, played: q.Played}
	switch f.focus {
	case "", "stamina", "handspeed", "burst", "rhythm", "complex":
	default:
		return f, false
	}
	if _, known := recentSpans[f.recent]; f.recent != "" && !known {
		return f, false
	}
	if _, known := playedBelow[f.played]; f.played != "" && !known {
		return f, false
	}
	for value, set := range map[*string]*bool{&q.Following: &f.following, &q.Newcomer: &f.newcomer} {
		switch *value {
		case "":
		case "yes":
			*set = true
		default:
			return f, false
		}
	}
	// Missing bounds are open. A main constant of zero is a real rating; the others are positive.
	for _, b := range []struct {
		raw     string
		dst     **float64
		pattern *regexp.Regexp
		zero    bool
		most    float64
	}{
		{q.MinBpm, &f.minBPM, bpmNumber, false, 0}, {q.MaxBpm, &f.maxBPM, bpmNumber, false, 0},
		{q.MinConstant, &f.minConstant, constantNumber, true, 15.5}, {q.MaxConstant, &f.maxConstant, constantNumber, true, 15.5},
		{q.MinDuration, &f.minDuration, wholeNumber, false, 0}, {q.MaxDuration, &f.maxDuration, wholeNumber, false, 0},
		{q.MinNotes, &f.minNotes, wholeNumber, false, 0}, {q.MaxNotes, &f.maxNotes, wholeNumber, false, 0},
	} {
		raw := b.raw
		if raw == "" {
			continue
		}
		if !b.pattern.MatchString(raw) {
			return f, false
		}
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || (!b.zero && v <= 0) || (b.most > 0 && v > b.most) {
			return f, false
		}
		*b.dst = &v
	}
	ordered := func(lo, hi *float64) bool { return lo == nil || hi == nil || *lo <= *hi }
	return f, ordered(f.minBPM, f.maxBPM) && ordered(f.minConstant, f.maxConstant) &&
		ordered(f.minDuration, f.maxDuration) && ordered(f.minNotes, f.maxNotes)
}

// The list and count use the same predicate, before pagination. Keep the ordinary query
// free of rating and score lookups. Only compare the displayed precision, never round stored
// data. viewer is whose plays a played filter, and whose follows a following filter, go by.
func (f discoveryFilters) match(args *[]any, viewer string) (where, block string) {
	bind := func(value any) string {
		*args = append(*args, value)
		return "$" + strconv.Itoa(len(*args))
	}
	bounds := func(column string, lo, hi *float64) string {
		var clause string
		if lo != nil {
			clause += " AND " + column + ">=" + bind(*lo) + "::float8"
		}
		if hi != nil {
			clause += " AND " + column + "<=" + bind(*hi) + "::float8"
		}
		return clause
	}
	if f.minBPM != nil || f.maxBPM != nil {
		where = " AND c.bpm>0" + bounds("round(c.bpm::numeric,3)", f.minBPM, f.maxBPM)
	}
	// The length as it is written: whole seconds, the rest dropped.
	if f.minDuration != nil || f.maxDuration != nil {
		where += " AND c.duration>0" + bounds("floor(c.duration)", f.minDuration, f.maxDuration)
	}
	if f.recent != "" {
		where += " AND c.published_at>=now()-interval '" + recentSpans[f.recent] + "'"
	}
	if f.following {
		where += ` AND EXISTS(SELECT 1 FROM net.follows fw WHERE fw.follower_id=` + bind(viewer) + ` AND fw.followee_id=ANY(c.owner_ids))`
	}
	// The uploader is the first owner; the charts counted are those on show. The official
	// source's charts are the system user's, who is nobody's newcomer.
	if f.newcomer {
		where += ` AND c.owner_ids[1]<>` + bind(account.SystemUserID) + ` AND (SELECT count(*) FROM charts n
 WHERE n.owner_ids @> ARRAY[c.owner_ids[1]] AND n.status='published')<=` + bind(newcomerCharts) + `::int`
	}
	const course = `d.chart_id=c.id AND ($4='' OR d.course=$4)`
	block = course + ` AND ($5::int=0 OR d.level=$5)`
	rated := f.minConstant != nil || f.maxConstant != nil || f.minNotes != nil || f.maxNotes != nil || f.focus != ""
	if !rated && f.played == "" {
		return where + ` AND (($4='' AND $5::int=0) OR EXISTS(SELECT 1 FROM chart_difficulties d WHERE ` + block + `))`, course
	}
	if rated {
		// A block cannot borrow a second block's rating, nor a branch another route's focus.
		block += ` AND EXISTS(SELECT 1 FROM difficulty_constants k
 WHERE k.content_hash=d.content_hash AND k.constants_version=` + bind(constants.Version) + `
 AND k.calibration_version IS NOT NULL` + bounds("round(k.main_constant::numeric,1)", f.minConstant, f.maxConstant) +
			bounds("k.note_count", f.minNotes, f.maxNotes)
		if f.focus != "" {
			block += ` AND greatest(k.stamina,k.handspeed,k.burst,k.rhythm,k.complex)>0
 AND greatest(k.stamina,k.handspeed,k.burst,k.rhythm,k.complex)=
 CASE ` + bind(f.focus) + `::text WHEN 'stamina' THEN k.stamina WHEN 'handspeed' THEN k.handspeed
 WHEN 'burst' THEN k.burst WHEN 'rhythm' THEN k.rhythm WHEN 'complex' THEN k.complex END`
		}
		block += ")"
	}
	if f.played != "" {
		// Only what can be played, and only plays of the block's current files.
		where += ` AND c.tja_file IS NOT NULL`
		block += ` AND NOT EXISTS(SELECT 1 FROM scores sc WHERE sc.difficulty_id=d.id AND sc.user_id=` + bind(viewer) +
			` AND sc.is_latest AND sc.clear_status>=` + bind(playedBelow[f.played]) + `::int)`
	}
	return where + " AND EXISTS(SELECT 1 FROM chart_difficulties d WHERE " + block + ")", block
}

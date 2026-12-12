package httpapi

import (
	"net/url"
	"regexp"
	"strconv"

	"ourtaiko.dev/net/internal/kit/constants"
)

type discoveryFilters struct {
	minBPM, maxBPM, minConstant, maxConstant *float64
	focus                                    string
}

var bpmNumber = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,3})?$`)
var constantNumber = regexp.MustCompile(`^[0-9]+(\.[0-9])?$`)

func readDiscoveryFilters(q url.Values) (discoveryFilters, bool) {
	f := discoveryFilters{focus: q.Get("focus")}
	switch f.focus {
	case "", "stamina", "handspeed", "burst", "rhythm", "complex":
	default:
		return f, false
	}
	// Missing bounds are open. A main constant of zero is a real rating.
	for _, b := range []struct {
		key   string
		dst   **float64
		tempo bool
	}{
		{"minBpm", &f.minBPM, true}, {"maxBpm", &f.maxBPM, true},
		{"minConstant", &f.minConstant, false}, {"maxConstant", &f.maxConstant, false},
	} {
		raw := q.Get(b.key)
		if raw == "" {
			continue
		}
		pattern := constantNumber
		if b.tempo {
			pattern = bpmNumber
		}
		if !pattern.MatchString(raw) {
			return f, false
		}
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || (b.tempo && v <= 0) || (!b.tempo && v > 15.5) {
			return f, false
		}
		*b.dst = &v
	}
	ordered := func(lo, hi *float64) bool { return lo == nil || hi == nil || *lo <= *hi }
	return f, ordered(f.minBPM, f.maxBPM) && ordered(f.minConstant, f.maxConstant)
}

// The list and count use the same predicate, before pagination. Keep the ordinary query
// free of rating lookups. Only compare the displayed precision, never round stored data.
func (f discoveryFilters) match(args *[]any) (where, block string) {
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
	const course = `d.chart_id=c.id AND ($4='' OR d.course=$4)`
	block = course + ` AND ($5::int=0 OR d.level=$5)`
	if f.minConstant == nil && f.maxConstant == nil && f.focus == "" {
		return where + ` AND (($4='' AND $5::int=0) OR EXISTS(SELECT 1 FROM chart_difficulties d WHERE ` + block + `))`, course
	}
	// A block cannot borrow a second block's rating, nor a branch another route's focus.
	block += ` AND EXISTS(SELECT 1 FROM difficulty_constants k
 WHERE k.content_hash=d.content_hash AND k.constants_version=` + bind(constants.Version) + `
 AND k.calibration_version IS NOT NULL` + bounds("round(k.main_constant::numeric,1)", f.minConstant, f.maxConstant)
	if f.focus != "" {
		block += ` AND greatest(k.stamina,k.handspeed,k.burst,k.rhythm,k.complex)>0
 AND greatest(k.stamina,k.handspeed,k.burst,k.rhythm,k.complex)=
 CASE ` + bind(f.focus) + `::text WHEN 'stamina' THEN k.stamina WHEN 'handspeed' THEN k.handspeed
 WHEN 'burst' THEN k.burst WHEN 'rhythm' THEN k.rhythm WHEN 'complex' THEN k.complex END`
	}
	block += ")"
	return where + " AND EXISTS(SELECT 1 FROM chart_difficulties d WHERE " + block + ")", block
}

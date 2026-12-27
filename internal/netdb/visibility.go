package netdb

// What the public may see of a song source. A source's own pages and the totals added up over all
// sources must agree, so the rules are written once. c is a chart, m a comment and d a 段位 course.
const (
	// PublishedChart selects the charts that are on show.
	PublishedChart = `c.status='published'`
	// LiveChart selects the charts that are not deleted: those on show, and the drafts and hidden
	// charts their owners and the source's managers still find (internal/songs/httpapi/status.go).
	LiveChart = `c.status<>'deleted'`
	// PublishedDan selects the 段位 courses that are on show.
	PublishedDan = `d.status='published'`
	// LiveComment selects the comments that are neither deleted nor removed.
	LiveComment = `m.deleted_at IS NULL AND m.removed_at IS NULL`
)

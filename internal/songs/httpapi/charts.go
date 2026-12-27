package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/kit/audio"
	"ourtaiko.dev/net/internal/kit/constants"
	"ourtaiko.dev/net/internal/kit/tja"
	"ourtaiko.dev/net/internal/netdb"
	"ourtaiko.dev/net/internal/notices"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// Chart is one song, the same on both song sources. Its JSON has the fields of the chart's
// own source: see MarshalJSON.
type Chart struct {
	ID string `json:"id" pattern:"^[0-9a-f]{32}$" doc:"The chart's ID."`
	// NumberID is the chart's short number, also accepted by GET /charts/{id}.
	NumberID int64 "json:\"numberId\" doc:\"The chart's short number, also accepted by `GET /sources/{source}/charts/{id}`.\""
	// NijiiroID is the song's Nijiiro ID, unique among charts and found by
	// GET /charts/{id}?by=nijiiro; null when unknown.
	NijiiroID *int32 "json:\"nijiiroId\" nullable:\"true\" doc:\"The song's Nijiiro ID, unique among the source's charts and found with `?by=nijiiro`; null when unknown. Only official charts can be given one.\""
	// OfficialID is null when unknown. Official source only.
	OfficialID *string                     "json:\"officialId\" required:\"false\" nullable:\"true\" doc:\"Official source only. The official game's song identifier (letters, digits, `.`, `_`, `-`, at most 64); null when unknown.\""
	OwnerIDs   []string                    "json:\"ownerIds\" doc:\"User IDs of the chart's owners, the uploader first. Every official chart is owned by the system account `00000000000000000000000000000000`.\""
	Owners     []notices.NotificationActor "json:\"owners\" doc:\"The owners in the order of `ownerIds`, with names and avatars. The system account has an empty nickname; a user whose profile cannot be read is shown as a placeholder name.\""
	// Deprecated: original author only; authorization uses OwnerIDs.
	OwnerID string "json:\"ownerId\" deprecated:\"true\" doc:\"The first owner (the uploader) only; use `ownerIds`.\""
	// Author is who uploaded the chart, AuthorAvatarPath their avatar's file (package files),
	// empty when they have none or SSO is unavailable.
	Author           string `json:"author" doc:"The uploader's nickname; empty for the system account."`
	AuthorAvatarPath string `json:"authorAvatarPath" doc:"The uploader's avatar, a path under the distribution root, see GET /distribution/source; empty when they have none."`
	Description      string `json:"description" doc:"The uploader's notes on the chart, at most 4000 bytes; may contain line breaks."`
	// Votes and comments; MyVote is only filled for the signed-in detail view.
	Score        int "json:\"score\" doc:\"The chart's vote score; equal to `upvotes`.\""
	Upvotes      int `json:"upvotes"`
	Downvotes    int "json:\"downvotes\" doc:\"Number of \\\"what?\\\" votes (`-1`); they take nothing off the score.\""
	CommentCount int `json:"commentCount"`
	// PlayCount is how many scores the chart has, over all its blocks; the scores of replaced
	// files count too.
	PlayCount int       `json:"playCount" doc:"How many scores the chart has over all its blocks, including scores of replaced files."`
	MyVote    int       `json:"myVote" enum:"-1,0,1" doc:"The signed-in viewer's vote; filled only when a single chart is answered to a website session, otherwise 0."`
	CreatedAt time.Time `json:"createdAt" doc:"When the chart was uploaded."`
	// PublishedAt is when the chart was first published; nil for a draft.
	PublishedAt *time.Time `json:"publishedAt" nullable:"true" doc:"When the chart was first published; null for a draft."`
	// Status is what the chart is (status.go): anyone but its owners and the source's managers
	// only ever finds published ones.
	Status string "json:\"status\" enum:\"published,draft,hidden,hidden-by-admin\" doc:\"`published`: on show. `draft`: not yet published. `hidden`: withdrawn from show by an owner or a manager. `hidden-by-admin`: withdrawn from show by a manager, and only a manager brings it back. Only a chart's owners and the source's managers ever find one that is not published, on the website only.\""
	// UpdateAt is when the chart or anything about it last changed.
	UpdateAt    time.Time `json:"updateAt" doc:"When the chart or anything about it last changed."`
	Duration    float64   `json:"duration" doc:"Length of the audio in seconds; 0 for a song without files."`
	DemoEnd     float64   "json:\"demoEnd\" doc:\"End of the preview range in seconds (after `demoStart`, at most 1215; may lie past the end of the audio).\""
	CategoryIDs []string  "json:\"categoryIds\" doc:\"IDs of the chart's categories (`GET /sources/{source}/categories`); sorted by ID on `fanmade`, in catalog order on `official`.\""
	// Tags are the IDs of the official tags players put on the chart (tags.go), the most voted
	// first. Its pending tags are told by GET /charts/{id}/tags alone.
	Tags []string `json:"tags" doc:"IDs of the official tags players put on the chart, the most voted first."`
	// EventID is the event the chart was entered in when it was uploaded (GET /events names
	// it); left out when it is in none.
	EventID   string `json:"eventId,omitempty" doc:"The event the chart was entered in when it was uploaded; left out when it is in none."`
	TJAName   string `json:"tjaName" doc:"The TJA's uploaded file name; empty for a song without files."`
	AudioName string `json:"audioName" doc:"The audio's uploaded file name; empty for a song without files."`
	// The stored file's hash: object key and download check, not the chart's identity (that is
	// each block's chartHash). Not in the JSON; the resource manifest carries it as sha256.
	TJAHash string `json:"-"`
	// TJASize is the stored TJA's size in bytes. Official source only.
	TJASize   int64  `json:"tjaSize" required:"false" doc:"Official source only. Size of the stored TJA in bytes; 0 for a song without files."`
	AudioHash string `json:"audioHash" doc:"SHA-256 (hex) of the stored audio; empty for a song without files."`
	AudioSize int64  `json:"audioSize" doc:"Size of the stored audio in bytes."`
	CoverHash string `json:"coverHash,omitempty" doc:"SHA-256 (hex) of the stored cover (WebP); left out when the chart has no cover."`
	// SongCoverPath is the cover's file (package files), the only way a cover is read.
	SongCoverPath string `json:"songCoverPath,omitempty" doc:"The cover's file, a path under the distribution root, see GET /distribution/source; left out when the chart has no cover."`
	// HasFiles is false for a song registered without a TJA and audio, which only the
	// official source accepts: it has no blocks, no duration, and the file fields are empty.
	// Official source only.
	HasFiles bool `json:"hasFiles" required:"false" doc:"Official source only. False for a song registered without a TJA and audio."`
	// PreviewPath is where the song-select clip is stored, AudioPreview the range of the
	// whole audio that stands for it. Fanmade source only.
	PreviewPath  string        `json:"previewPath,omitempty" doc:"Fanmade source only. The song-select preview clip (Ogg), a path under the distribution root, see GET /distribution/source; left out until the clip has been cut."`
	AudioPreview *AudioPreview `json:"audioPreview,omitempty"`
	TJAKey       string        `json:"-"`
	AudioKey     string        `json:"-"`
	// Background movie (BGMOVIE), transcoded; empty when the chart has none.
	MovieHash string `json:"movieHash,omitempty" doc:"SHA-256 (hex) of the stored background movie (BGMOVIE, H.264 MP4 without sound); left out when the chart has none."`
	// ScenePreset is the stage preset the chart's TJA names (SCENEPRESET), which the game plays
	// it on before any folder's; empty for none. PATCH /charts/{id} changes it in the file.
	ScenePreset string `json:"scenePreset" doc:"The stage preset the chart's TJA names (SCENEPRESET), which the game plays it on; empty for none."`
	MovieSize   int64  `json:"movieSize,omitempty" doc:"Size of the stored movie in bytes; left out when the chart has none."`
	MovieKey    string `json:"-"`
	// Background image (BGIMAGE), stored as WebP; empty when the chart has none.
	BackgroundHash string `json:"bgimageHash,omitempty" doc:"SHA-256 (hex) of the stored background image (BGIMAGE, WebP); left out when the chart has none."`
	BackgroundSize int64  `json:"bgimageSize,omitempty" doc:"Size of the stored background image in bytes; left out when the chart has none."`
	BackgroundKey  string `json:"-"`
	// Lyric file (LYRICS), stored as UTF-8; empty when the chart has none. LyricsFormat is its
	// extension (lrc, srt, vtt, ass or ssa), which says how the game reads it.
	LyricsHash   string `json:"lyricsHash,omitempty" doc:"SHA-256 (hex) of the stored lyric file (LYRICS, UTF-8 text); left out when the chart has none."`
	LyricsSize   int64  `json:"lyricsSize,omitempty" doc:"Size of the stored lyric file in bytes; left out when the chart has none."`
	LyricsFormat string `json:"lyricsFormat,omitempty" enum:"lrc,srt,vtt,ass,ssa" doc:"The lyric file's format; left out when the chart has none."`
	LyricsKey    string `json:"-"`
	// Only in an upload's own response: optional files that were left out.
	FailedFiles []fileFailure `json:"failedFiles,omitempty" doc:"Only in the answer of an upload or file replacement itself, the optional files that could not be used and were left out."`
	tja.Metadata
	// official is whether the chart was read from the official source.
	official bool
}

// MarshalJSON writes the fields of the chart's own source. A Fanmade chart goes without
// officialId, hasFiles and tjaSize; an official one without previewPath and audioPreview.
// A field declared here hides the chart's field of the same JSON name, and is itself left
// out because it is empty.
func (c Chart) MarshalJSON() ([]byte, error) {
	type fields Chart // the same fields without this method
	type absent *struct{}
	if c.official {
		return json.Marshal(struct {
			fields
			PreviewPath  absent `json:"previewPath,omitempty"`
			AudioPreview absent `json:"audioPreview,omitempty"`
		}{fields: fields(c)})
	}
	return json.Marshal(struct {
		fields
		OfficialID absent `json:"officialId,omitempty"`
		HasFiles   absent `json:"hasFiles,omitempty"`
		TJASize    absent `json:"tjaSize,omitempty"`
	}{fields: fields(c)})
}

// AudioPreview describes the original audio stream, not a transcoded excerpt.
// Times are in seconds; SHA-256 and byte size remain Chart.AudioHash/AudioSize.
type AudioPreview struct {
	// Path is the audio's file (package files).
	Path            string  `json:"path" doc:"The full audio's file, a path under the distribution root, see GET /distribution/source."`
	ContentType     string  "json:\"contentType\" doc:\"`audio/ogg` or `audio/mpeg`.\""
	StartSeconds    float64 `json:"startSeconds"`
	DurationSeconds float64 `json:"durationSeconds" doc:"At most 15, less when the audio ends sooner."`
}

func audioPreview(c Chart) *AudioPreview {
	if c.Duration <= 0 || math.IsNaN(c.Duration) || math.IsInf(c.Duration, 0) {
		return nil
	}
	start := c.DemoStart
	if start < 0 || start >= c.Duration || math.IsNaN(start) || math.IsInf(start, 0) {
		start = 0
	}
	return &AudioPreview{
		ContentType:     audio.MediaType(c.AudioName),
		StartSeconds:    start,
		DurationSeconds: math.Min(15, c.Duration-start),
	}
}

const publishedChart = netdb.PublishedChart

// liveChart is a chart that is not deleted: what its owners and the source's managers still
// find and change, whatever its status.
const liveChart = netdb.LiveChart

// playableChart is a published chart with files: what the game can play.
const playableChart = publishedChart + ` AND c.tja_file IS NOT NULL`

// Blocks are listed Easy to Edit, each as single, p1, p2.
const slotOrder = `array_position(ARRAY['Easy','Normal','Hard','Oni','Edit'],d.course),array_position(ARRAY['single','p1','p2'],d.side)`

// chartSelect reads charts for readChart. A song without files (official source) has empty
// file fields.
const chartSelect = `SELECT c.id,c.number_id,c.nijiiro_id,c.official_id,c.owner_ids,c.description,c.created_at,c.published_at,c.status,c.update_at,c.duration,c.demo_end,c.category_flags,
 COALESCE(tf.original_filename,''),COALESCE(af.original_filename,''),COALESCE(tf.sha256,''),COALESCE(tf.byte_size,0),COALESCE(af.sha256,''),COALESCE(af.byte_size,0),COALESCE(tf.storage_key,''),COALESCE(af.storage_key,''),
 COALESCE(cf.sha256,''),COALESCE(pf.storage_key,''),
 c.title,c.subtitle,c.bpm,c.offset_seconds,c.demo_start,COALESCE(af.sha256||'.'||af.extension,''),c.title_translations,c.subtitle_translations,
 COALESCE((SELECT jsonb_agg(jsonb_build_object('id',d.id,'course',d.course,'side',d.side,'level',d.level,'maker',d.maker,'branching',d.branching,'chartHash',d.content_hash) ORDER BY ` + slotOrder + `) FROM chart_difficulties d WHERE d.chart_id=c.id),'[]'),
 COALESCE((SELECT upvotes FROM chart_stats WHERE chart_id=c.id),0),COALESCE((SELECT downvotes FROM chart_stats WHERE chart_id=c.id),0),COALESCE((SELECT comment_count FROM chart_stats WHERE chart_id=c.id),0),
 (SELECT count(*) FROM scores sc JOIN chart_difficulties d ON d.id=sc.difficulty_id WHERE d.chart_id=c.id),
 c.movie_offset,COALESCE(mf.sha256,''),COALESCE(mf.byte_size,0),COALESCE(mf.storage_key,''),
 COALESCE(bf.sha256,''),COALESCE(bf.byte_size,0),COALESCE(bf.storage_key,''),COALESCE(cf.storage_key,''),COALESCE(c.scene_preset,''),
 COALESCE(lf.sha256,''),COALESCE(lf.byte_size,0),COALESCE(lf.extension,''),COALESCE(lf.storage_key,''),
 ARRAY(SELECT v.tag_id FROM chart_tag_votes v JOIN tags g ON g.id=v.tag_id WHERE v.chart_id=c.id AND v.vote=1 AND g.status='official'
   GROUP BY v.tag_id,g.position ORDER BY count(*) DESC,g.position),
 COALESCE((SELECT ce.event_id FROM chart_events ce WHERE ce.chart_id=c.id),'')
 FROM charts c LEFT JOIN chart_resources tf ON tf.id=c.tja_file LEFT JOIN chart_resources af ON af.id=c.audio_file
 LEFT JOIN chart_resources cf ON cf.id=c.cover_file LEFT JOIN chart_resources pf ON pf.id=c.preview_file
 LEFT JOIN chart_resources mf ON mf.id=c.movie_file LEFT JOIN chart_resources bf ON bf.id=c.bgimage_file
 LEFT JOIN chart_resources lf ON lf.id=c.lyric_file `

// readChart reads a row of chartSelect.
func (s *Server) readChart(row pgx.Row) (Chart, error) {
	c := Chart{official: s.source().Official}
	var difficulties []byte
	var flags CategoryFlags
	var coverKey string
	e := row.Scan(&c.ID, &c.NumberID, &c.NijiiroID, &c.OfficialID, &c.OwnerIDs, &c.Description, &c.CreatedAt, &c.PublishedAt, &c.Status, &c.UpdateAt, &c.Duration, &c.DemoEnd, &flags,
		&c.TJAName, &c.AudioName, &c.TJAHash, &c.TJASize, &c.AudioHash, &c.AudioSize, &c.TJAKey, &c.AudioKey, &c.CoverHash, &c.PreviewPath,
		&c.Title, &c.Subtitle, &c.BPM, &c.Offset, &c.DemoStart, &c.Wave, &c.TitleTranslations, &c.SubtitleTranslations, &difficulties,
		&c.Upvotes, &c.Downvotes, &c.CommentCount, &c.PlayCount, &c.MovieOffset, &c.MovieHash, &c.MovieSize, &c.MovieKey,
		&c.BackgroundHash, &c.BackgroundSize, &c.BackgroundKey, &coverKey, &c.ScenePreset,
		&c.LyricsHash, &c.LyricsSize, &c.LyricsFormat, &c.LyricsKey, &c.Tags, &c.EventID)
	if e == nil {
		c.SongCoverPath = s.filePath(coverKey)
		c.OwnerID = c.OwnerIDs[0]
		c.Score = c.Upvotes
		c.HasFiles = c.TJAKey != ""
		c.CategoryIDs = s.source().categoryIDs(flags)
		e = json.Unmarshal(difficulties, &c.Difficulties)
		c.Maker = difficultyMakers(c.Difficulties)
		if c.AudioPreview = audioPreview(c); c.AudioPreview != nil {
			c.AudioPreview.Path = s.filePath(c.AudioKey)
		}
		c.PreviewPath = s.filePath(c.PreviewPath)
	}
	return c, e
}

func (s *Server) readCharts(rows pgx.Rows) ([]Chart, error) {
	defer rows.Close()
	items := []Chart{}
	for rows.Next() {
		c, e := s.readChart(rows)
		if e != nil {
			return nil, e
		}
		items = append(items, c)
	}
	return items, rows.Err()
}

// chartID checks the {id} path value; chart IDs are 32 lowercase hex digits, as Fanmade's.
func chartID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !validID(id) {
		problem(w, 404, "CHART_NOT_FOUND", "谱面不存在或已删除")
		return "", false
	}
	return id, true
}

// ChartRef is a route's chart: path parameter id.
type ChartRef struct {
	ID string `path:"id" doc:"The chart's ID (32 lowercase hex digits)."`
}

// errChartGone is CHART_NOT_FOUND as the routes of a chart's own say it.
var errChartGone = web.NewProblem(http.StatusNotFound, "CHART_NOT_FOUND", "谱面不存在或已删除")

// validID reports whether id has the form of every random ID here (charts, courses,
// playlists): 32 lowercase hex digits.
func validID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func (s *Server) chart(ctx context.Context, id string) (Chart, error) {
	return s.chartWhere(ctx, "c.id", id)
}

// chartWhere reads the chart, not deleted, whose column (c.id, c.number_id or c.nijiiro_id) is
// value, whatever its status: a route that shows it to anyone asks mayRead first.
func (s *Server) chartWhere(ctx context.Context, column string, value any) (Chart, error) {
	c, e := s.readChart(s.DB.QueryRow(ctx, chartSelect+` WHERE `+column+`=$1 AND `+liveChart, value))
	if e == nil {
		items := []Chart{c}
		s.chartNames(ctx, items)
		c = items[0]
	}
	return c, e
}

// keywordClause matches a chart whose title, subtitle, any translation,
// official ID (where the source has one) or any block's maker contains the keyword q; number is
// keywordNumber(q). An empty keyword matches every chart.
func keywordClause(q, number string) string {
	return `(` + q + `='' OR c.title ILIKE '%'||` + q + `||'%' OR c.subtitle ILIKE '%'||` + q + `||'%' OR c.official_id ILIKE '%'||` + q + `||'%'
 OR c.nijiiro_id=` + number + ` OR c.number_id=` + number + `
 OR EXISTS(SELECT 1 FROM chart_difficulties dm WHERE dm.chart_id=c.id AND dm.maker ILIKE '%'||` + q + `||'%')
 OR EXISTS(SELECT 1 FROM jsonb_each_text(c.title_translations) t WHERE t.value ILIKE '%'||` + q + `||'%')
 OR EXISTS(SELECT 1 FROM jsonb_each_text(c.subtitle_translations) t WHERE t.value ILIKE '%'||` + q + `||'%'))`
}

// keywordNumber lets a number also find the chart with that Nijiiro ID or
// number ID; -1 matches none.
func keywordNumber(q string) int64 {
	if n, e := strconv.ParseInt(q, 10, 64); e == nil && n > 0 {
		return n
	}
	return -1
}

// How many charts a page of the chart list has when the client does not say, on both sources,
// and the most a client can ask for.
const (
	defaultChartPageSize = 24
	maxChartPageSize     = 100
)

// ChartFilters are the chart list's query parameters, on GET /charts and GET /me/charts.
type ChartFilters struct {
	operations.Page
	PageSize int    `query:"pageSize" minimum:"1" maximum:"100" default:"24" doc:"Charts per page."`
	Q        string "query:\"q\" maxLength:\"200\" doc:\"Keyword, trimmed, at most 200 bytes. Matches (case-insensitive substring) the title, subtitle, any translation of either, the official ID, or any block's maker. A positive whole number also matches the chart with that number ID or Nijiiro ID.\""
	Category string "query:\"category\" doc:\"Only charts in this category (an ID from `GET /sources/{source}/categories`).\""
	Tag      string `query:"tag" doc:"Only charts carrying this official tag (tag ID) with at least one upvote for it."`
	Event    string `query:"event" doc:"Only charts entered in this event (event ID of this source)."`
	Course   string `query:"course" enum:"Easy,Normal,Hard,Oni,Edit" doc:"Only charts that have a block of this course."`
	Level    int    "query:\"level\" minimum:\"1\" maximum:\"10\" doc:\"Only charts that have a block of this star level (on the `course` block, when both are given).\""
	Nijiiro  string "query:\"nijiiro\" enum:\"yes,no\" doc:\"`yes`: only charts with a Nijiiro ID; `no`: only charts without one.\""
	Files    string "query:\"files\" enum:\"yes,no\" doc:\"`yes`: only charts that have a TJA and audio; `no`: only songs registered without files (these exist on the official source only).\""
	With     string "query:\"with\" enum:\"constants\" doc:\"`constants` adds each block's difficulty constants (`difficulties[].constants`) to the items.\""
	Order    string "query:\"order\" enum:\"default,nijiiro,title,bpm,level,updated,hot,top,comments,relevance,random\" default:\"default\" doc:\"Sort order. `default`: newest published first. `nijiiro`: Nijiiro ID ascending, charts without one last. `title`: title A–Z (case-insensitive). `bpm`: BPM descending. `level`: highest star level descending (among the blocks matching the block filters). `updated`: most recently changed first. `hot`: upvotes weighed logarithmically against age (a tenfold of upvotes equals one week). `top`: most upvotes first. `comments`: most comments first. `relevance`: for a keyword search, a chart named exactly as `q` first, then one whose name begins with it (title or any title translation), then by upvotes. `random`: a fresh random draw on every request (not stable across pages).\""
	DiscoveryParams
}

// listChartsInput is GET /charts's: the filters, and whose charts.
type listChartsInput struct {
	Owner string `query:"owner" pattern:"^[0-9a-f]{32}$" doc:"Only charts this user is an owner of (user ID, 32 lowercase hex digits)."`
	ChartFilters
}

// listChartsResponse is one page of the chart list, on GET /charts and GET /me/charts.
type listChartsResponse struct {
	Items    []Chart `json:"items"`
	Total    int     `json:"total" doc:"Number of charts matching the filters, over all pages."`
	Page     int     `json:"page" doc:"The page answered."`
	PageSize int     `json:"pageSize" doc:"The page size used."`
}

// listMyChartsInput is GET /me/charts's: the filters, and which of the user's charts by status.
type listMyChartsInput struct {
	Status string "query:\"status\" enum:\"published,draft,hidden,hidden-by-admin,all\" default:\"published\" doc:\"Only the user's charts of this status; `all` for every one that is not deleted.\""
	ChartFilters
}

func (s *Server) list(ctx context.Context, in *listChartsInput) (*operations.Answer[listChartsResponse], error) {
	return s.search(ctx, &in.ChartFilters, in.Owner, []string{statusPublished})
}

func (s *Server) mine(ctx context.Context, in *listMyChartsInput) (*operations.Answer[listChartsResponse], error) {
	u, err := s.user(ctx, false)
	if err != nil {
		return nil, err
	}
	statuses := []string{in.Status}
	if in.Status == "all" {
		statuses = []string{statusPublished, statusDraft, statusHidden, statusHiddenByAdmin}
	}
	return s.search(ctx, &in.ChartFilters, u.User.ID, statuses)
}

// chartOperations declares the source's songs.
func (s *Server) chartOperations(api huma.API) {
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "updateChart",
		Method:      http.MethodPatch,
		Path:        "/charts/{id}",
		Tags:        []string{"Charts"},
		Summary:     "Edit a chart's metadata",
		Description: "Only the chart's owners and the source's managers may call it. Changes what the site says of a chart; omitted fields keep their value. The chart's blocks and scores are untouched. `movieOffset` and `scenePreset` are also rewritten in the stored TJA (so `tjaSize` and the TJA's hash in the resource manifest change); changing the preview range re-cuts the preview clip. Answers the chart as `GET /sources/{source}/charts/{id}` does.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The chart after the change"},
			"403": operations.Problem("`CSRF_INVALID` (missing or stale `X-CSRF-Token`), `FORBIDDEN` (neither an owner nor a manager)"),
			"404": operations.Problem("`CHART_NOT_FOUND`"),
			"409": operations.Problem("`NIJIIRO_ID_TAKEN` (another chart has this Nijiiro ID)"),
			"422": operations.Problem("`METADATA_INVALID` (title, subtitle or BPM), `METADATA_LOCKED` (BPM on a chart with files; preview range or scene preset on a song without files), `DESCRIPTION_INVALID`, `CATEGORIES_INVALID`, `IDENTIFIER_INVALID` (malformed, or any identifier on the fanmade source), `PREVIEW_RANGE_INVALID`, `TJA_MOVIE_OFFSET_INVALID`, `MOVIE_NOT_FOUND` (`movieOffset` on a chart without a movie), `SCENE_PRESET_INVALID`, `TRANSLATIONS_INVALID`, `MAKERS_INVALID`"),
		},
	}, true), s.editMetadata)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "deleteChart",
		Method:      http.MethodDelete,
		Path:        "/charts/{id}",
		Tags:        []string{"Charts"},
		Summary:     "Delete a chart",
		Description: "Only the chart's owners and the source's managers may call it. The chart stops being shown everywhere (lists, detail, files, leaderboards); its Nijiiro ID becomes free again.",
		Responses: map[string]*huma.Response{
			"200": {Description: "Deleted"},
			"403": operations.Problem("`CSRF_INVALID`, `FORBIDDEN` (neither an owner nor a manager)"),
			"404": operations.Problem("`CHART_NOT_FOUND`"),
		},
	}, true), s.remove)
	operations.Register(api, huma.Operation{
		OperationID: "getChart",
		Method:      http.MethodGet,
		Path:        "/charts/{id}",
		Tags:        []string{"Charts"},
		Summary:     "Get one chart",
		Description: "A published chart in its detail form: every block carries its difficulty constants once rated, and `myVote` is the signed-in viewer's vote. `{id}` is the chart's ID, its number ID or, with `by=nijiiro`, its Nijiiro ID. A chart that is not published (a draft, a hidden chart) is found only by its owners and the source's managers, with a website session; to anyone else it does not exist.",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "The chart"},
			"400": operations.Problem("`QUERY_INVALID` (`by` is not one of its values)"),
			"404": operations.Problem("`CHART_NOT_FOUND` (no such chart the caller may read, or `{id}` does not have the form `by` asks for)"),
		},
	}, s.detail)
	operations.Register(api, huma.Operation{
		OperationID: "listCharts",
		Method:      http.MethodGet,
		Path:        "/charts",
		Tags:        []string{"Charts"},
		Summary:     "List and search published charts",
		Description: "Pages the source's published charts. Every filter and order exists on both sources. All filters combine with AND. The block filters (`course`, `level`, `minConstant`, `maxConstant`, `minNotes`, `maxNotes`, `focus`, `played`) must all hold on one and the same block (course × side) of a chart. Items are the list form of a chart: `myVote` is always 0 and blocks carry `constants` only with `with=constants`. Anyone may call it; `played` and `following` need a website session.",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "One page of charts"},
			"400": operations.Problem("`QUERY_INVALID` (a parameter is out of range, not one of its values, names an unknown category, tag or event, or a min bound exceeds its max)"),
			"401": operations.Problem("`UNAUTHORIZED` (`played` or `following` was given without a website session)"),
		},
	}, s.list)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "listMyCharts",
		Method:      http.MethodGet,
		Path:        "/me/charts",
		Tags:        []string{"Charts"},
		Summary:     "List the signed-in user's charts",
		Description: "The charts the signed-in user is an owner of, the published ones unless `status` says otherwise. Takes every query parameter of `GET /sources/{source}/charts` except `owner` (which is ignored), with the same meaning, validation and answer; a draft, which was never published, comes first in the newest-first orders.",
		Responses: map[string]*huma.Response{
			"200": {Description: "One page of the user's charts"},
			"400": operations.Problem("`QUERY_INVALID` (as on `GET /sources/{source}/charts`)"),
		},
	}, false), s.mine)
}

func init() {
	operations.Describe(Chart{}, "One song of a source with its chart blocks. The same object is answered by every route that answers a single chart, and (without `myVote`, and without block constants unless asked) as a list item. The two sources differ in three places: a `fanmade` chart never has `officialId`, `hasFiles` and `tjaSize`; an `official` chart never has `previewPath` and `audioPreview`. On `official` a song may be registered without files (`hasFiles: false`): it has no blocks, `duration` 0, and empty file fields.")
	operations.Describe(AudioPreview{}, "Fanmade source only. The range of the chart's whole audio that stands for a preview, for clients that play it from the original file: `demoStart` (0 when outside the audio) for at most 15 seconds. Left out when the chart has no audio.")
	operations.Named(fileFailure{}, "FileFailure")
	operations.Describe(fileFailure{}, "An optional file that was left out of a published chart.")
	operations.Describe(notices.NotificationActor{}, "A user as shown beside something they did or own.")
	operations.Describe(tja.Difficulty{}, "One chart block: a slot of course × side, as the arcade keeps a single, a 1P and a 2P chart per course.")
	operations.Named(constants.Shown{}, "DifficultyConstants")
	operations.Describe(constants.Shown{}, "One route's published difficulty constants, each on a scale of 0–15.5.")
}

// search pages the chart list, pageSize charts at a time. Filters: keyword, owner, category, tag,
// event, BPM, length, when it was published, course, star level, main constant, note count, focus
// and what the viewer has yet to do on the same block (discoveryFilters), whether it has a
// Nijiiro ID, and whether it has files. Every filter and order is there on both sources; which
// of them a source's website offers is the website's business.
// statuses are the statuses of the charts listed: published alone, but for an owner's own list.
func (s *Server) search(ctx context.Context, in *ChartFilters, owner string, statuses []string) (*operations.Answer[listChartsResponse], error) {
	invalid := func(message string) error { return web.NewProblem(http.StatusBadRequest, "QUERY_INVALID", message) }
	q := strings.TrimSpace(in.Q)
	if len(q) > 200 {
		return nil, invalid("搜索内容过长")
	}
	page, pageSize := in.Page.Page, in.PageSize
	var flag CategoryFlags
	if id := in.Category; id != "" {
		var ok bool
		if flag, ok = s.source().categoryFlag(id); !ok {
			return nil, invalid("分类不存在")
		}
	}
	tag := in.Tag
	if tag != "" {
		known, e := officialTag(ctx, s.DB, tag)
		if e != nil {
			return nil, e
		}
		if !known {
			return nil, invalid("标签不存在")
		}
	}
	event := in.Event
	if event != "" {
		known, e := knownEvent(ctx, s.DB, s.source().schema(), event)
		if e != nil {
			return nil, e
		}
		if !known {
			return nil, invalid("活动不存在")
		}
	}
	course, level, mapped, files := in.Course, in.Level, in.Nijiiro, in.Files
	filters, ok := readDiscoveryFilters(in.DiscoveryParams)
	if !ok {
		return nil, invalid("BPM、主定数、时长、音符数范围，或谱面倾向、发布时间、游玩状态、关注或新人筛选无效")
	}
	var viewer string
	if filters.played != "" || filters.following {
		if viewer = s.viewer(operations.Request(ctx)); viewer == "" {
			return nil, errSignIn
		}
	}
	args := []any{q, owner, int(flag), course, level, mapped, keywordNumber(q), files, tag, event, statuses}
	discovery, block := filters.match(&args, viewer)
	ordering := ` ORDER BY c.published_at DESC,c.id DESC`
	switch in.Order {
	case "", "default":
	case "nijiiro":
		ordering = ` ORDER BY c.nijiiro_id ASC NULLS LAST,c.id ASC`
	case "title":
		ordering = ` ORDER BY lower(c.title) ASC,c.id ASC`
	case "bpm":
		ordering = ` ORDER BY c.bpm DESC,c.id ASC`
	case "level":
		ordering = ` ORDER BY (SELECT max(d.level) FROM chart_difficulties d WHERE ` + block + `) DESC NULLS LAST,c.id ASC`
	case "updated":
		ordering = ` ORDER BY c.update_at DESC,c.id DESC`
	// Reddit's "hot" at this site's pace: the upvotes count logarithmically against age, so every
	// tenfold (9 upvotes over none) keeps a chart as high as one a week newer.
	case "hot":
		ordering = ` ORDER BY log(1+` + chartScoreSQL + `)+extract(epoch FROM COALESCE(c.published_at,c.created_at))/604800 DESC,c.published_at DESC,c.id DESC`
	case "top":
		ordering = ` ORDER BY ` + chartScoreSQL + ` DESC,c.published_at DESC,c.id DESC`
	case "comments":
		ordering = ` ORDER BY COALESCE((SELECT comment_count FROM chart_stats WHERE chart_id=c.id),0) DESC,c.published_at DESC,c.id DESC`
	// For a search by name: a chart named exactly as the keyword first, then one whose name
	// begins with it, in the origin title or any translation; the most liked first among equals.
	case "relevance":
		const names = `(SELECT c.title AS name UNION ALL SELECT t.value FROM jsonb_each_text(c.title_translations) t)`
		ordering = ` ORDER BY CASE WHEN $1='' THEN 0
 WHEN EXISTS(SELECT 1 FROM ` + names + ` n WHERE lower(n.name)=lower($1)) THEN 0
 WHEN EXISTS(SELECT 1 FROM ` + names + ` n WHERE starts_with(lower(n.name),lower($1))) THEN 1 ELSE 2 END,` + chartScoreSQL + ` DESC,c.published_at DESC,c.id DESC`
	// A fresh draw each time: for picking a chart, not for paging through them.
	case "random":
		ordering = ` ORDER BY random()`
	}
	where := ` WHERE c.status=ANY($11::text[]) AND ` + keywordClause("$1", "$7") + `
 AND ($2='' OR c.owner_ids @> ARRAY[$2::text])
 AND ($3::int=0 OR (c.category_flags & $3::int)<>0)
 AND ($6='' OR (c.nijiiro_id IS NOT NULL)=($6='yes'))
 AND ($8='' OR (c.tja_file IS NOT NULL)=($8='yes'))
 AND ($9='' OR EXISTS(SELECT 1 FROM chart_tag_votes v WHERE v.chart_id=c.id AND v.tag_id=$9 AND v.vote=1))
 AND ($10='' OR EXISTS(SELECT 1 FROM chart_events ce WHERE ce.chart_id=c.id AND ce.event_id=$10))` + discovery
	var total int
	if e := s.DB.QueryRow(ctx, `SELECT count(*) FROM charts c`+where, args...).Scan(&total); e != nil {
		return nil, e
	}
	paging := " LIMIT $" + strconv.Itoa(len(args)+1) + " OFFSET $" + strconv.Itoa(len(args)+2)
	rows, e := s.DB.Query(ctx, chartSelect+where+ordering+paging, append(args, pageSize, (page-1)*pageSize)...)
	if e != nil {
		return nil, e
	}
	items, e := s.readCharts(rows)
	if e != nil {
		return nil, e
	}
	s.chartNames(ctx, items)
	// A list is the smaller form, without constants, unless it is asked for them
	// (with=constants): the website's list mode writes each block's constant beside it.
	if in.With == "constants" {
		if e = addConstants(ctx, s.DB, items); e != nil {
			return nil, e
		}
	}
	return operations.With(listChartsResponse{items, total, page, pageSize}), nil
}

// nijiiroID reads a Nijiiro ID as text: a positive int4 without leading zeros.
func nijiiroID(raw string) (int32, bool) {
	n, e := strconv.ParseInt(raw, 10, 32)
	return int32(n), e == nil && n > 0 && raw[0] != '0' && raw[0] != '+'
}

// getChartInput names a chart in one of three ways.
type getChartInput struct {
	ID string "path:\"id\" doc:\"Chart ID (32 lowercase hex digits), number ID (positive integer without leading zero) or Nijiiro ID, as `by` says.\""
	By string "query:\"by\" enum:\"number,id,nijiiro\" doc:\"What `{id}` is. Without it the form decides: 32 lowercase hex digits are an ID, anything else is read as a number ID.\""
}

// detail answers GET /charts/{id}: by=number looks {id} up as the chart's number, by=id as its
// ID, by=nijiiro as its Nijiiro ID, and without by its form decides between ID and number.
func (s *Server) detail(ctx context.Context, in *getChartInput) (*operations.Answer[Chart], error) {
	raw, column := in.ID, ""
	var value any = raw
	by := in.By
	if by == "" {
		// Without by, the form tells: an ID has 32 hex digits, a number at most 19.
		by = "number"
		if validID(raw) {
			by = "id"
		}
	}
	switch by {
	case "number":
		if n, e := strconv.ParseInt(raw, 10, 64); e == nil && n > 0 && raw[0] != '0' {
			column, value = "c.number_id", n
		}
	case "id":
		column = "c.id"
	case "nijiiro":
		if n, ok := nijiiroID(raw); ok {
			column, value = "c.nijiiro_id", n
		}
	}
	e := pgx.ErrNoRows
	var c Chart
	if column != "" {
		c, e = s.chartWhere(ctx, column, value)
	}
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, errChartGone
	}
	if e == nil {
		e = s.readable(operations.Request(ctx), c)
	}
	if e != nil {
		return nil, e
	}
	if e = s.addDetail(operations.Request(ctx), &c); e != nil {
		return nil, e
	}
	return operations.With(c), nil
}

// respondChart answers a request with one chart. Every route that answers with a single chart
// ends here, reads and writes alike, so a client can take any of those answers as the chart:
// they are the representation GET /charts/{id} gives (TestChartAnswersMatchDetail), plus an
// upload's own failedFiles. Lists and the game catalog have their own, smaller form.
func (s *Server) respondChart(w http.ResponseWriter, r *http.Request, status int, c Chart) {
	if e := s.addDetail(r, &c); e != nil {
		internal(w, e)
		return
	}
	web.Respond(w, status, c)
}

// addConstants gives every block of the charts its difficulty constants, in one read.
func addConstants(ctx context.Context, db constants.DB, charts []Chart) error {
	var ids []int64
	for _, c := range charts {
		for _, d := range c.Difficulties {
			ids = append(ids, d.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	shown, e := constants.ForBlocks(ctx, db, ids)
	if e != nil {
		return e
	}
	for _, c := range charts {
		for i := range c.Difficulties {
			c.Difficulties[i].Constants = shown[c.Difficulties[i].ID]
		}
	}
	return nil
}

// addDetail adds what a single chart has and a list's do not: the difficulty constants (a list
// has them only when asked, with=constants) and the viewer's vote.
func (s *Server) addDetail(r *http.Request, c *Chart) error {
	charts := []Chart{*c}
	if e := addConstants(r.Context(), s.DB, charts); e != nil {
		return e
	}
	c.Difficulties = charts[0].Difficulties
	var e error
	if viewer := s.viewer(r); viewer != "" {
		e = s.DB.QueryRow(r.Context(), `SELECT value FROM chart_votes WHERE chart_id=$1 AND user_id=$2`, c.ID, viewer).Scan(&c.MyVote)
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
	}
	return nil
}

// canManage: a song's owners and whoever manages this source may change or delete it.
func canManage(u User, c Chart) bool {
	return u.IsAdmin || c.hasOwner(u.ID)
}

// notManaged is how a change of chart c is refused to someone who may not manage it: FORBIDDEN
// with message when they can see the chart, and CHART_NOT_FOUND, as if there were none, when it
// is not published.
func notManaged(c Chart, message string) error {
	if c.Status != statusPublished {
		return errChartGone
	}
	return web.NewProblem(http.StatusForbidden, "FORBIDDEN", message)
}

// managed answers a request to change a chart: the signed-in user and the chart the path names,
// whatever its status, when the user may manage it.
func (s *Server) managed(w http.ResponseWriter, r *http.Request) (session, Chart, bool) {
	u, c, e := s.managedChart(r, r.PathValue("id"))
	return u, c, !answered(w, e)
}

// managedChart is managed as an operation's error, for the chart of that ID.
func (s *Server) managedChart(r *http.Request, id string) (session, Chart, error) {
	u, e := s.signedIn(r, true)
	if e != nil {
		return u, Chart{}, e
	}
	c, e := s.chart(r.Context(), id)
	if errors.Is(e, pgx.ErrNoRows) {
		return u, c, errChartGone
	}
	if e == nil && !canManage(u.User, c) {
		e = notManaged(c, "只有所有者或管理员可以修改谱面")
	}
	return u, c, e
}

// remove answers DELETE /charts/{id}, for the chart's owners and the source's managers. The chart
// is only marked deleted: no reader shows it, while its files, scores and all that refers to it
// stay, and setting its status back to published brings it back whole (README, "Deleting a
// chart").
func (s *Server) remove(ctx context.Context, in *ChartRef) (*operations.Answer[operations.OK], error) {
	u, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	c, e := s.chart(ctx, in.ID)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, web.NewProblem(404, "CHART_NOT_FOUND", "谱面不存在")
	}
	if e != nil {
		return nil, e
	}
	if !canManage(u.User, c) {
		return nil, notManaged(c, "只有所有者或管理员可以删除谱面")
	}
	// The row lock waits for a score being submitted, which holds the row FOR SHARE.
	tag, e := s.DB.Exec(ctx, `UPDATE charts c SET status='deleted' WHERE c.id=$1 AND `+liveChart, c.ID)
	if e != nil {
		return nil, e
	}
	if tag.RowsAffected() == 0 {
		return nil, web.NewProblem(404, "CHART_NOT_FOUND", "谱面不存在")
	}
	s.rulesAfterChartChange(ctx)
	return operations.Done()
}

// playlistCharts reads published charts in the order of ids.
func (s *Server) playlistCharts(ctx context.Context, ids []string) ([]Chart, error) {
	rows, e := s.DB.Query(ctx, chartSelect+` JOIN unnest($1::text[]) WITH ORDINALITY listed(id,ord) ON listed.id=c.id WHERE `+publishedChart+` ORDER BY listed.ord`, ids)
	if e != nil {
		return nil, e
	}
	charts, e := s.readCharts(rows)
	if e != nil {
		return nil, e
	}
	s.chartNames(ctx, charts)
	return charts, nil
}

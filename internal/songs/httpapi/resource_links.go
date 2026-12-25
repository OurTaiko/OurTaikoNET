package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/kit/audio"
	"ourtaiko.dev/net/internal/kit/objectstore"
	"ourtaiko.dev/net/internal/kit/video"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// resourceLink is one stored file a client downloads, and how it checks it: Path is the file
// under the distribution root (package files), joined by the client to the root it reads from.
type resourceLink struct {
	Path        string `json:"path" doc:"The file's path under the distribution root, see GET /distribution/source."`
	SHA256      string `json:"sha256" doc:"SHA-256 (hex) of the file."`
	Size        int64  `json:"size" doc:"Size in bytes."`
	ContentType string `json:"contentType" doc:"The file's media type."`
	// Format is how a lyric file is read: lrc, srt, vtt, ass or ssa (Path ends in it too, but
	// an address a client is given may not).
	Format string "json:\"format,omitempty\" enum:\"lrc,srt,vtt,ass,ssa\" doc:\"Only on `lyrics`, how the lyric file is read.\""
}

// filePath is the file stored at key as clients name it (package files): its path under the
// distribution root, the source's folder there and the key. "" for no key.
func (s *Server) filePath(key string) string {
	if key == "" {
		return ""
	}
	if remote, ok := s.Config.Objects.(*objectstore.S3); ok {
		return remote.Prefix + key
	}
	return s.source().Folder + key
}

// ChartResources are a chart's files by role.
type ChartResources struct {
	TJA     *resourceLink "json:\"tja\" required:\"true\" doc:\"The stored TJA (`application/octet-stream`).\""
	Audio   *resourceLink "json:\"audio\" required:\"true\" doc:\"The full audio (`audio/ogg` or `audio/mpeg`).\""
	Cover   *resourceLink "json:\"cover,omitempty\" doc:\"The cover (`image/webp`).\""
	Preview *resourceLink "json:\"preview,omitempty\" doc:\"The song-select preview clip (`audio/ogg`); absent until it has been cut.\""
	BgImage *resourceLink "json:\"bgimage,omitempty\" doc:\"The background image (`image/webp`).\""
	Movie   *resourceLink "json:\"movie,omitempty\" doc:\"The background movie (`video/mp4`).\""
	Lyrics  *resourceLink "json:\"lyrics,omitempty\" doc:\"The lyric file (`text/plain; charset=utf-8`), with `format`.\""
}

// role is where the file of that kind goes.
func (r *ChartResources) role(kind string) **resourceLink {
	switch kind {
	case "tja":
		return &r.TJA
	case "audio":
		return &r.Audio
	case "cover":
		return &r.Cover
	case "preview":
		return &r.Preview
	case "bgimage":
		return &r.BgImage
	case "movie":
		return &r.Movie
	}
	return &r.Lyrics
}

// getChartResourcesResponse is a chart's file manifest.
type getChartResourcesResponse struct {
	ChartID   string         `json:"chartId"`
	Resources ChartResources "json:\"resources\" doc:\"The chart's files by role. `tja` and `audio` are always there; the others only when the chart has them.\""
	// Beside the files rather than in them: released games read only the kinds they know there.
	AudioLevel     *AudioLevel     `json:"audioLevel,omitempty" doc:"How loud the audio is; left out until it has been measured, minutes after an upload at most."`
	MeasuredOffset *MeasuredOffset `json:"measuredOffset,omitempty" doc:"How far the TJA's OFFSET is from the audio; left out until it has been measured, minutes after the chart's files changed at most."`
}

// resourceLinks lists a chart's current files, each with what a client checks it by. A client
// reads them from its own root (package files) and never sends its API credentials there.
func (s *Server) resourceLinks(ctx context.Context, in *ChartRef) (*operations.Answer[getChartResourcesResponse], error) {
	// One snapshot: every key, hash and size is of one committed upload, even if a
	// replacement commits while the list is being put together.
	tx, e := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	c, e := s.readChart(tx.QueryRow(ctx, chartSelect+` WHERE c.id=$1 AND `+liveChart, in.ID))
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, web.NewProblem(404, "CHART_NOT_FOUND", "谱面不存在或已删除")
	}
	if e == nil {
		e = s.readable(operations.Request(ctx), c)
	}
	if e != nil {
		return nil, e
	}
	if !c.HasFiles {
		return nil, web.NewProblem(404, "CHART_FILES_MISSING", "该乐曲尚未上传谱面文件")
	}
	var resources ChartResources
	add := func(kind, key, name, media, digest string, size int64) error {
		link := &resourceLink{Path: s.filePath(key), SHA256: digest, Size: size, ContentType: media}
		*resources.role(kind) = link
		return nil
	}
	// stored reads the files a chart read does not carry: its cover and preview clip.
	stored := func(kind, column, name, media string) error {
		var key, digest string
		var size int64
		e := tx.QueryRow(ctx, `SELECT f.storage_key,f.sha256,f.byte_size FROM charts c JOIN chart_resources f ON f.id=c.`+column+` WHERE c.id=$1`, c.ID).Scan(&key, &digest, &size)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		return add(kind, key, name, media, digest, size)
	}
	e = add("tja", c.TJAKey, c.TJAName, "application/octet-stream", c.TJAHash, c.TJASize)
	if e == nil {
		e = add("audio", c.AudioKey, c.AudioName, audio.MediaType(c.AudioName), c.AudioHash, c.AudioSize)
	}
	if e == nil {
		e = stored("cover", "cover_file", "cover.webp", "image/webp")
	}
	// A chart waiting for its preview clip to be cut has none yet.
	if e == nil {
		e = stored("preview", "preview_file", "preview.ogg", "audio/ogg")
	}
	if e == nil && c.BackgroundKey != "" {
		e = add("bgimage", c.BackgroundKey, c.BackgroundHash+".webp", "image/webp", c.BackgroundHash, c.BackgroundSize)
	}
	if e == nil && c.MovieKey != "" {
		e = add("movie", c.MovieKey, c.MovieHash+"."+video.Extension, video.MediaType, c.MovieHash, c.MovieSize)
	}
	// The game reads a lyric file by its format.
	if e == nil && c.LyricsKey != "" {
		e = add("lyrics", c.LyricsKey, c.LyricsHash+"."+c.LyricsFormat, lyricsMediaType, c.LyricsHash, c.LyricsSize)
		resources.Lyrics.Format = c.LyricsFormat
	}
	answer := getChartResourcesResponse{ChartID: c.ID, Resources: resources}
	if e == nil {
		answer.AudioLevel, answer.MeasuredOffset, e = measurements(ctx, tx, c.TJAHash, c.AudioHash)
	}
	if e == nil {
		e = tx.Commit(ctx)
	}
	if e != nil {
		return nil, e
	}
	return operations.With(answer), nil
}

// withCoverPaths fills each playlist's SongListCoverPath.
func (s *Server) withCoverPaths(playlists []Playlist) {
	for i := range playlists {
		playlists[i].SongListCoverPath = s.filePath(playlists[i].coverKey)
	}
}

// resourceOperations declares a chart's file manifest.
func (s *Server) resourceOperations(api huma.API) {
	operations.Register(api, huma.Operation{
		OperationID: "getChartResources",
		Method:      http.MethodGet,
		Path:        "/charts/{id}/resources",
		Tags:        []string{"Chart files"},
		Summary:     "Get a chart's resource manifest",
		Description: "The chart's current files, each with its path under the distribution root, SHA-256, size and media type, read in one snapshot (all of one committed upload), and what the server has measured of its audio. A client downloads them from the distribution root and never sends its API credentials there.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "The manifest"},
			"404": operations.Problem("`CHART_NOT_FOUND`, `CHART_FILES_MISSING` (a song registered without files)"),
		},
	}, s.resourceLinks)
}

func init() {
	operations.Named(resourceLink{}, "ResourceLink")
	operations.Describe(resourceLink{}, "One stored file a client downloads, and what it checks it by.")
}

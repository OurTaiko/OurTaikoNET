package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"ourtaiko.dev/net/internal/kit/cover"
	"ourtaiko.dev/net/internal/kit/tja"
	"ourtaiko.dev/net/internal/kit/video"
	"ourtaiko.dev/net/internal/web/operations"
)

// Operations declares the routes of a source that are typed operations (package operations).
// Handler serves them beside the routes registered with HandleFunc, and their part of
// contracts/openapi.yaml is generated from these declarations (internal/apispec), under
// /sources/{source}.
func (s *Server) Operations(api huma.API) {
	s.commentOperations(api)
	s.gameOperations(api)
	s.playlistEditOperations(api)
	s.voteOperations(api)
	s.sessionOperations(api)
	s.danOperations(api)
	s.playlistOperations(api)
	s.notificationOperations(api)
	s.scoreOperations(api)
	s.collaborationOperations(api)
	s.resourceOperations(api)
	s.versionOperations(api)
	s.tagOperations(api)
	s.eventOperations(api)
	s.categoryOperations(api)
	s.chartOperations(api)
	s.statusOperations(api)
	s.removalOperations(api)
	s.ownerOperations(api)
	operations.Register(api, huma.Operation{
		OperationID: "getUploadRules",
		Method:      http.MethodGet,
		Path:        "/upload-rules",
		Tags:        []string{"Uploads"},
		Summary:     "Get the upload limits",
		Description: "The limits and formats an upload is judged by, for a client to check files before sending them. `validationVersion` names the TJA rules in force; it is also in every error of a source route.",
		Security:    operations.Public,
		Responses:   map[string]*huma.Response{"200": {Description: "The rules"}},
	}, func(context.Context, *struct{}) (*operations.Answer[getUploadRulesResponse], error) {
		return operations.With(uploadRules), nil
	})
}

// getUploadRulesResponse is named as the document names an operation's answer: its
// operationId and Response.
type getUploadRulesResponse struct {
	ValidationVersion string      "json:\"validationVersion\" doc:\"The version of the TJA rules uploads are judged by, for example `tja-v13`.\""
	MaxTjaBytes       int         `json:"maxTjaBytes" doc:"Largest TJA, in bytes (2 MiB)."`
	MaxAudioBytes     int         `json:"maxAudioBytes" doc:"Largest audio, in bytes (100 MiB)."`
	MaxCoverBytes     int         `json:"maxCoverBytes" doc:"Largest cover or background image, in bytes (8 MiB)."`
	CoverExtensions   []string    "json:\"coverExtensions\" doc:\"`.jpg`, `.png`, `.webp` (`.jpeg` is accepted too).\""
	Encodings         []string    "json:\"encodings\" doc:\"`utf-8`.\""
	AudioCodecs       []string    "json:\"audioCodecs\" doc:\"`vorbis`, `mp3`.\""
	AudioExtensions   []string    "json:\"audioExtensions\" doc:\"`.ogg`, `.mp3`.\""
	MaxMovieBytes     int         `json:"maxMovieBytes" doc:"Largest movie upload, in bytes (64 MiB)."`
	MovieExtensions   []string    "json:\"movieExtensions\" doc:\"`.mp4`, `.webm`, `.mov`.\""
	MovieOutput       movieOutput `json:"movieOutput" doc:"What a movie is stored as; an upload within these limits is not re-encoded."`
}

// movieOutput is what a movie is stored as.
type movieOutput struct {
	Codec     string "json:\"codec\" doc:\"`h264`.\""
	Extension string "json:\"extension\" doc:\"`.mp4`.\""
	MaxWidth  int    `json:"maxWidth" doc:"The widest the stored movie is, in pixels; a wider one is scaled down."`
	MaxHeight int    `json:"maxHeight" doc:"The tallest the stored movie is, in pixels."`
	MaxFps    int    `json:"maxFps" doc:"The most frames a second the stored movie has."`
	MaxKbps   int    `json:"maxKbps" doc:"The stored movie's highest bitrate, in kbit/s."`
	Audio     bool   `json:"audio" doc:"Always false; the sound track is dropped."`
}

// uploadRules is GET /api/upload-rules's answer: the limits tja, cover and video judge files by.
var uploadRules = func() getUploadRulesResponse {
	var a getUploadRulesResponse
	b := &a
	b.ValidationVersion, b.MaxTjaBytes, b.MaxAudioBytes, b.MaxCoverBytes = tja.Version, tja.MaxTJA, tja.MaxAudio, cover.MaxBytes
	b.CoverExtensions, b.Encodings = []string{".jpg", ".png", ".webp"}, []string{"utf-8"}
	b.AudioCodecs, b.AudioExtensions = []string{"vorbis", "mp3"}, []string{".ogg", ".mp3"}
	b.MaxMovieBytes, b.MovieExtensions = video.MaxBytes, []string{".mp4", ".webm", ".mov"}
	o := &b.MovieOutput
	o.Codec, o.Extension, o.MaxWidth, o.MaxHeight, o.MaxFps, o.MaxKbps = "h264", "."+video.Extension, video.MaxWidth, video.MaxHeight, video.MaxFPS, video.MaxKbps
	return a
}()

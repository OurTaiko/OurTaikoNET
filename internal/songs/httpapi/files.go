package httpapi

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/kit/objectstore"
	"ourtaiko.dev/net/internal/kit/tja"
	"ourtaiko.dev/net/internal/kit/tjatitles"
	"ourtaiko.dev/net/internal/kit/video"
)

// readableFile resolves one file role of a chart the request may read (mayRead). It does not
// read the whole chart: a player asks here on every seek, and the uploader lookup a full read
// makes would make playback wait for an unrelated service.
func (s *Server) readableFile(w http.ResponseWriter, r *http.Request, column string) (key, name, digest string, ok bool) {
	var stored struct{ key, name, digest *string }
	var c Chart
	err := s.DB.QueryRow(r.Context(), `SELECT c.status,c.owner_ids,f.storage_key,f.original_filename,f.sha256 FROM charts c LEFT JOIN chart_resources f ON f.id=c.`+column+` WHERE c.id=$1 AND `+liveChart, r.PathValue("id")).Scan(&c.Status, &c.OwnerIDs, &stored.key, &stored.name, &stored.digest)
	if errors.Is(err, pgx.ErrNoRows) {
		problem(w, 404, "CHART_NOT_FOUND", "谱面不存在或已删除")
		return "", "", "", false
	}
	if err == nil {
		err = s.readable(r, c)
	}
	if answered(w, err) {
		return "", "", "", false
	}
	if stored.key == nil {
		problem(w, 404, "RESOURCE_NOT_FOUND", "该谱面没有这个文件")
		return "", "", "", false
	}
	return *stored.key, *stored.name, *stored.digest, true
}

// serveObject sends a stored file, or redirects to its CDN address when S3
// has a public base URL. Objects are content-addressed, but the chart-ID
// address is revalidated so deletion and replacement take effect.
func (s *Server) serveObject(w http.ResponseWriter, r *http.Request, key, name, digest, contentType, disposition string) {
	if remote, ok := s.Config.Objects.(*objectstore.S3); ok {
		target, err := remote.PublicURL(key)
		if err != nil {
			internal(w, err)
			return
		}
		if target != "" {
			if disposition == "attachment" {
				u, _ := url.Parse(target)
				q := u.Query()
				q.Set("response-content-disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
				u.RawQuery = q.Encode()
				target = u.String()
			}
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
	}
	f, err := s.Config.Objects.Open(r.Context(), key)
	if err != nil {
		internal(w, err)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": name}))
	w.Header().Set("ETag", `"`+digest+`"`)
	w.Header().Set("Cache-Control", "public, no-cache, no-transform")
	// Seekable file: GET/HEAD, ranges and conditional requests come from the standard library.
	http.ServeContent(w, r, name, time.Time{}, f)
}

func (s *Server) downloadTJA(w http.ResponseWriter, r *http.Request) {
	if key, name, digest, ok := s.readableFile(w, r, "tja_file"); ok {
		s.serveObject(w, r, key, name, digest, "application/octet-stream", "attachment")
	}
}

// streamMovie sends the chart's background movie (BGMOVIE).
func (s *Server) streamMovie(w http.ResponseWriter, r *http.Request) {
	if key, _, digest, ok := s.readableFile(w, r, "movie_file"); ok {
		s.serveObject(w, r, key, digest+"."+video.Extension, digest, video.MediaType, "inline")
	}
}

// streamBackground sends the chart's background image (BGIMAGE).
func (s *Server) streamBackground(w http.ResponseWriter, r *http.Request) {
	if key, _, digest, ok := s.readableFile(w, r, "bgimage_file"); ok {
		s.serveObject(w, r, key, digest+".webp", digest, "image/webp", "inline")
	}
}

// lyricsMediaType is how a lyric file is sent: every format the game reads is UTF-8 text.
const lyricsMediaType = "text/plain; charset=utf-8"

// streamLyrics sends the chart's lyric file (LYRICS) under its stored name, whose extension
// says its format.
func (s *Server) streamLyrics(w http.ResponseWriter, r *http.Request) {
	if key, name, digest, ok := s.readableFile(w, r, "lyric_file"); ok {
		s.serveObject(w, r, key, digest+filepath.Ext(name), digest, lyricsMediaType, "inline")
	}
}

// streamPreview sends the game's song-select preview clip.
func (s *Server) streamPreview(w http.ResponseWriter, r *http.Request) {
	if key, _, digest, ok := s.readableFile(w, r, "preview_file"); ok {
		s.serveObject(w, r, key, "preview.ogg", digest, "audio/ogg", "inline")
	}
}

// downloadPackage builds a ZIP per request from the stored TJA, with the site's title and
// subtitle in its headers, the stored audio, and the movie and lyric file if there are. They
// go in under the names the stored TJA declares; a file awaiting rekeying still declares its
// uploaded name.
func (s *Server) downloadPackage(w http.ResponseWriter, r *http.Request) {
	c, e := s.readChart(s.DB.QueryRow(r.Context(), chartSelect+` WHERE c.id=$1 AND `+liveChart, r.PathValue("id")))
	if errors.Is(e, pgx.ErrNoRows) {
		problem(w, 404, "CHART_NOT_FOUND", "谱面不存在或已删除")
		return
	}
	if e == nil {
		e = s.readable(r, c)
	}
	if answered(w, e) {
		return
	}
	if !c.HasFiles {
		problem(w, 404, "CHART_FILES_MISSING", "该乐曲尚未上传谱面文件")
		return
	}
	tf, e := s.Config.Objects.Open(r.Context(), c.TJAKey)
	if e != nil {
		internal(w, e)
		return
	}
	stored, e := io.ReadAll(io.LimitReader(tf, tja.MaxTJA+1))
	tf.Close()
	if e != nil {
		internal(w, e)
		return
	}
	// The package names the chart as the site does, whatever the uploaded file says.
	chartText := tjatitles.WithTitles(stored, c.Title, c.Subtitle, c.TitleTranslations, c.SubtitleTranslations)
	af, e := s.Config.Objects.Open(r.Context(), c.AudioKey)
	if e != nil {
		internal(w, e)
		return
	}
	defer af.Close()
	entries := []struct {
		name string
		file io.Reader
	}{{c.TJAName, bytes.NewReader(chartText)}, {tja.WaveName(stored), af}}
	if c.MovieKey != "" {
		mf, e := s.Config.Objects.Open(r.Context(), c.MovieKey)
		if e != nil {
			internal(w, e)
			return
		}
		defer mf.Close()
		entries = append(entries, struct {
			name string
			file io.Reader
		}{tja.MovieName(stored), mf})
	}
	if names := tja.LyricFiles(stored); c.LyricsKey != "" && len(names) > 0 {
		lf, e := s.Config.Objects.Open(r.Context(), c.LyricsKey)
		if e != nil {
			internal(w, e)
			return
		}
		defer lf.Close()
		entries = append(entries, struct {
			name string
			file io.Reader
		}{names[0], lf})
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": strings.TrimSuffix(c.TJAName, filepath.Ext(c.TJAName)) + ".zip"}))
	z := zip.NewWriter(w)
	for _, f := range entries {
		dst, e := z.CreateHeader(&zip.FileHeader{Name: f.name, Method: zip.Store})
		if e != nil {
			return
		}
		if _, e = io.Copy(dst, f.file); e != nil {
			return
		}
	}
	z.Close()
}

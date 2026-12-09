package tja

import (
	"bytes"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// MaxLyrics is the largest lyric file a chart may carry.
const MaxLyrics = 1024 * 1024

// lyricExtensions are the lyric formats the game reads.
var lyricExtensions = []string{"lrc", "srt", "vtt", "ass", "ssa"}

// LyricExtension is a lyric file name's format, in lower case: lrc, srt, vtt, ass or ssa; ""
// for a name of another kind.
func LyricExtension(name string) string {
	extension := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	if slices.Contains(lyricExtensions, extension) {
		return extension
	}
	return ""
}

// LyricFiles are the lyric files a TJA names, as the game reads them (TJAParser
// SongInfo.Lyrics): the first LYRICS or LYRICFILE (OpenTaiko's name) header before the first
// #START that names any, split at commas; each as written, which may be a path.
func LyricFiles(data []byte) []string {
	for _, raw := range strings.Split(string(data), "\n") {
		s := strings.TrimSpace(strings.SplitN(strings.TrimSuffix(raw, "\r"), "//", 2)[0])
		if strings.HasPrefix(s, "#START") {
			break
		}
		key, value, found := strings.Cut(s, ":")
		if key = strings.TrimSpace(key); !found || !strings.EqualFold(key, "LYRICS") && !strings.EqualFold(key, "LYRICFILE") {
			continue
		}
		var files []string
		for _, file := range strings.Split(value, ",") {
			if file = strings.TrimSpace(file); file != "" {
				files = append(files, file)
			}
		}
		if len(files) > 0 {
			return files
		}
	}
	return nil
}

// SetLyrics points a stored TJA's lyrics at name: LYRICS names it and a LYRICFILE is emptied,
// so the game reads that one file; an empty name clears both. A file naming no lyrics and
// given none is returned unchanged. It fails as SetSongHeader does.
func SetLyrics(data []byte, name string) ([]byte, bool) {
	data, ok := SetSongHeader(data, "LYRICFILE", "")
	if !ok {
		return nil, false
	}
	return SetSongHeader(data, "LYRICS", name)
}

// NormalizeLyrics checks that a lyric file is UTF-8 text of at most MaxLyrics and returns it
// without a BOM. The website converts other encodings, as it does a TJA's, before it uploads.
func NormalizeLyrics(data []byte) ([]byte, bool) {
	data = bytes.TrimPrefix(data, []byte("\uFEFF"))
	if len(data) == 0 || len(data) > MaxLyrics || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 || bytes.Contains(data, []byte("\uFFFD")) {
		return nil, false
	}
	return data, true
}

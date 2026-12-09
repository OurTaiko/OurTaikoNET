package tja

import (
	"slices"
	"testing"
)

// The lyric files are those of the first LYRICS or LYRICFILE header naming any, as the game
// reads them.
func TestLyricFiles(t *testing.T) {
	for _, c := range []struct {
		text string
		want []string
	}{
		{"TITLE:A\nWAVE:a.ogg\n#START\n#END\n", nil},
		{"LYRICS:song.lrc\n", []string{"song.lrc"}},
		{"lyricfile: a.vtt , b.vtt ,\n", []string{"a.vtt", "b.vtt"}},
		{"LYRICS:\nLYRICFILE: , \nLYRICS:sub\\song.ass // note\nLYRICS:late.lrc\n", []string{"sub\\song.ass"}},
		{"COURSE:Oni\n#START\nLYRICS:in.lrc\n#END\n", nil},
	} {
		if got := LyricFiles([]byte(c.text)); !slices.Equal(got, c.want) {
			t.Errorf("%q: got %q want %q", c.text, got, c.want)
		}
	}
}

// SetLyrics leaves LYRICS naming the stored file and LYRICFILE empty, so the game reads that
// file alone; a chart without lyrics keeps its bytes.
func TestSetLyrics(t *testing.T) {
	for _, c := range []struct{ text, name, want string }{
		{"TITLE:A\r\nWAVE:a.ogg\r\nLYRICFILE:x.lrc\r\n", "h.lrc", "TITLE:A\r\nWAVE:a.ogg\r\nLYRICS:h.lrc\r\nLYRICFILE:\r\n"},
		{"WAVE:a.ogg\nlyrics:a.ass,b.ass\n", "h.ass", "WAVE:a.ogg\nLYRICS:h.ass\n"},
		{"WAVE:a.ogg\nLYRICS:a.ass\n", "", "WAVE:a.ogg\nLYRICS:\n"},
		{"WAVE:a.ogg\n", "", "WAVE:a.ogg\n"},
	} {
		got, ok := SetLyrics([]byte(c.text), c.name)
		if !ok || string(got) != c.want {
			t.Errorf("%q with %q: got %q %v want %q", c.text, c.name, got, ok, c.want)
		}
		if names := LyricFiles(got); c.name != "" && !slices.Equal(names, []string{c.name}) {
			t.Errorf("%q: the game would read %q", got, names)
		}
	}
	if _, ok := SetLyrics([]byte("TITLE:A\n"), "h.lrc"); ok {
		t.Error("added LYRICS to a file without WAVE")
	}
}

func TestLyricFormatsAndText(t *testing.T) {
	for name, want := range map[string]string{"a.LRC": "lrc", "b.srt": "srt", "c.vtt": "vtt", "d.ass": "ass", "e.ssa": "ssa", "f.txt": "", "lrc": ""} {
		if got := LyricExtension(name); got != want {
			t.Errorf("%s: %q want %q", name, got, want)
		}
	}
	if text, ok := NormalizeLyrics([]byte("\uFEFF[00:01.00]歌")); !ok || string(text) != "[00:01.00]歌" {
		t.Errorf("BOM not dropped: %q %v", text, ok)
	}
	for _, bad := range [][]byte{nil, []byte("\uFEFF"), {0x82, 0xa0}, []byte("a\x00b"), make([]byte, MaxLyrics+1)} {
		if _, ok := NormalizeLyrics(bad); ok {
			t.Errorf("took %q", bad[:min(len(bad), 8)])
		}
	}
}

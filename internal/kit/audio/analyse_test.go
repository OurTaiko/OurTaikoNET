package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The reference levels of BS.1770: a full-scale 997 Hz sine in one channel is -3.01 LUFS.
func TestLoudness(t *testing.T) {
	sine := func(rate, channels int, amplitude, seconds float64) Level {
		m := newLoudnessMeter(rate, channels)
		frame := make([]float32, channels)
		for i := range int(float64(rate) * seconds) {
			for c := range frame {
				frame[c] = float32(amplitude * math.Sin(2*math.Pi*997*float64(i)/float64(rate)))
			}
			m.frame(frame)
		}
		return m.level()
	}
	for _, rate := range []int{44100, 48000} {
		// A mono file plays on both speakers: as loud as the same in two channels.
		for channels := 1; channels <= 2; channels++ {
			if l := sine(rate, channels, 1, 3); math.Abs(l.Loudness) > 0.05 || math.Abs(l.Peak-1) > 0.001 {
				t.Errorf("%d Hz, %d channels: %+v, want 0 LUFS", rate, channels, l)
			}
		}
	}
	if l := sine(44100, 2, 0.1, 3); math.Abs(l.Loudness+20) > 0.05 || math.Abs(l.Peak-0.1) > 0.001 {
		t.Errorf("a tenth of it: %+v, want -20 LUFS", l)
	}
	// Louder than full scale is clipped, as it is played.
	if l := sine(44100, 2, 4, 3); l.Peak != 1 {
		t.Errorf("over full scale: %+v", l)
	}
	for name, l := range map[string]Level{"silent": sine(44100, 2, 0, 3), "short": sine(44100, 2, 1, 0.35)} {
		if !math.IsNaN(l.Loudness) {
			t.Errorf("%s: %+v, want no loudness", name, l)
		}
	}
}

// Where a click 0.5 s into the original is heard in the game: where it was in a file that says
// its encoder's delay, that delay (576 samples of LAME's) later in one that does not. The files
// are made by the ffmpeg under test, whose own idea of an MP3's start must not matter.
func TestAnalyseStartsWhereTheGameDoes(t *testing.T) {
	const rate, click, encoderDelay, frame = 44100, 22050, 576, 1152
	dir := t.TempDir()
	pcm := make([]byte, 4*rate)
	for i := range 40 {
		binary.LittleEndian.PutUint32(pcm[4*(click+i):], math.Float32bits(0.8))
	}
	encode := func(name string, args ...string) []byte {
		t.Helper()
		path := filepath.Join(dir, name)
		cmd := exec.Command("ffmpeg", append(append([]string{"-v", "error", "-f", "f32le", "-ar", "44100", "-ac", "1", "-i", "pipe:0", "-ac", "2"}, args...), path)...)
		cmd.Stdin = bytes.NewReader(pcm)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	tagged := encode("tagged.mp3", "-c:a", "libmp3lame", "-b:a", "192k", "-id3v2_version", "0")
	plain := encode("plain.mp3", "-c:a", "libmp3lame", "-b:a", "192k", "-id3v2_version", "0", "-write_xing", "0")
	name := bytes.Index(tagged[:1000], []byte("Lav"))
	if name < 0 {
		t.Fatal("no encoder in the Info header")
	}
	renamed := func(by string) []byte {
		b := bytes.Clone(tagged)
		copy(b[name:name+9], by+"\x00\x00\x00\x00\x00\x00\x00\x00\x00")
		return b
	}
	// The frame of a VBRI header, before the same frames; unpadded, at 192 kbit/s.
	vbri := func(delay uint16) []byte {
		b := make([]byte, 144000*192/rate)
		copy(b, plain[:4])
		b[2] &^= 2
		copy(b[36:], "VBRI\x00\x01")
		binary.BigEndian.PutUint16(b[42:], delay)
		binary.BigEndian.PutUint32(b[46:], uint32(len(b)+len(plain)))
		binary.BigEndian.PutUint32(b[50:], uint32(len(plain)/len(b)))
		return append(b, plain...)
	}
	for _, c := range []struct {
		name string
		data []byte
		late int
	}{
		{"song.ogg", encode("song.ogg", "-c:a", "libvorbis"), 0},
		{"tagged.mp3", tagged, 0},
		{"unknown encoder.mp3", renamed("Other"), 0},
		{"no encoder.mp3", renamed(""), encoderDelay},
		{"plain.mp3", plain, encoderDelay},
		{"vbri.mp3", vbri(1105), encoderDelay + decoderDelay + frame - 1105},
		{"vbri without delay.mp3", vbri(0), encoderDelay + frame},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			path, mono := filepath.Join(dir, "audio"), filepath.Join(dir, "mono.wav")
			if err := os.WriteFile(path, c.data, 0o600); err != nil {
				t.Fatal(err)
			}
			level, err := Analyse(context.Background(), path, c.name, mono)
			if err != nil {
				t.Fatal(err)
			}
			if level.Peak < 0.5 || level.Peak > 1 {
				t.Error("peak", level.Peak)
			}
			wav, err := os.ReadFile(mono)
			if err != nil {
				t.Fatal(err)
			}
			wav = wav[bytes.Index(wav, []byte("data"))+8:]
			loudest, at := float32(0), 0
			for i := 0; i+4 <= len(wav); i += 4 {
				if v := math.Float32frombits(binary.LittleEndian.Uint32(wav[i:])); v > loudest {
					loudest, at = v, i/4
				}
			}
			want := float64(click+20+c.late) / rate * 1000
			if got := float64(at) / AnalysisRate * 1000; math.Abs(got-want) > 1 {
				t.Errorf("the click is at %.1f ms, want %.1f", got, want)
			}
		})
	}
}

func TestAnalyseRejectsWhatIsNotAudio(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "audio")
	if err := os.WriteFile(path, []byte("not audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Analyse(context.Background(), path, "a.ogg", filepath.Join(dir, "mono.wav")); err == nil {
		t.Fatal("measured")
	}
}

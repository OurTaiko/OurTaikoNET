package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

func TestValidateAudio(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is required")
		}
	}
	for _, name := range []string{"cbr.mp3", "raw.mp3", "vbr.mp3", "cover.mp3", "vorbis.ogg", "cover.ogg"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("testdata", name))
			if err != nil {
				t.Fatal(err)
			}
			// The upload staging file and game cache do not preserve extensions.
			path := filepath.Join(t.TempDir(), "audio.ogg")
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			duration, err := Validate(context.Background(), path, name)
			if err != nil || duration < .4 || duration > 1 {
				t.Fatalf("duration=%f err=%v", duration, err)
			}
			wrong := "fake.ogg"
			if filepath.Ext(name) == ".ogg" {
				wrong = "fake.mp3"
			}
			if _, err := Validate(context.Background(), path, wrong); err == nil {
				t.Fatal("accepted mismatched extension")
			}
			if err := os.WriteFile(path, data[:len(data)-11], 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Validate(context.Background(), path, name); err == nil {
				t.Fatal("accepted truncated audio")
			}
		})
	}
}

// A track may be of any length: what bounds it is the size of its file. Only the start of a long
// one is written for measuring the offset, or that file would grow with it.
func TestLongAudio(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is required")
		}
	}
	const length = 1300
	path := filepath.Join(t.TempDir(), "long.ogg")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "anullsrc=r=8000:cl=mono", "-t", strconv.Itoa(length), "-c:a", "libvorbis", path).CombinedOutput(); err != nil {
		t.Skip("ffmpeg with libvorbis is needed:", err, string(out))
	}
	duration, err := Validate(context.Background(), path, "long.ogg")
	if err != nil || math.Abs(duration-length) > 1 {
		t.Fatalf("duration=%f err=%v", duration, err)
	}
	mono := filepath.Join(t.TempDir(), "mono.wav")
	if _, err := Analyse(context.Background(), path, "long.ogg", mono); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(mono)
	if err != nil {
		t.Fatal(err)
	}
	// 32-bit samples, and a header.
	if want := int64(OffsetSpan * AnalysisRate * 4); info.Size() < want || info.Size() > want+1024 {
		t.Fatalf("%d bytes of mono, want %d", info.Size(), want)
	}
}

// An Ogg page may name any position; the length is then what is decoded.
func TestAudioLengthMisstated(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is required")
		}
	}
	data, err := os.ReadFile("testdata/vorbis.ogg")
	if err != nil {
		t.Fatal(err)
	}
	page := data[bytes.LastIndex(data, []byte("OggS")):]
	binary.LittleEndian.PutUint64(page[6:], binary.LittleEndian.Uint64(page[6:])+1<<32)
	clear(page[22:26])
	var crc uint32
	for _, b := range page {
		crc = crc<<8 ^ crcTable[byte(crc>>24)^b]
	}
	binary.LittleEndian.PutUint32(page[22:], crc)
	path := filepath.Join(t.TempDir(), "misstated.ogg")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if duration, err := Validate(context.Background(), path, "misstated.ogg"); err != nil || duration < .4 || duration > 1 {
		t.Fatalf("duration=%f err=%v", duration, err)
	}
	if err := Preview(context.Background(), path, filepath.Join(t.TempDir(), "preview.ogg"), 0, 15, .5); err != nil {
		t.Fatal(err)
	}
}

func TestRejectFakeMP3(t *testing.T) {
	for _, data := range [][]byte{nil, []byte("ID3fake"), {'I', 'D', '3', 4, 0, 0, 127, 127, 127, 127}, {255, 251, 144, 0}} {
		path := filepath.Join(t.TempDir(), "audio")
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if err := checkMP3(path); err == nil {
			t.Fatal("accepted malformed MP3")
		}
	}
}

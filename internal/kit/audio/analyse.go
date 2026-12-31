package audio

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strconv"
	"strings"
)

// AnalysisRate is the sample rate of the mono track Analyse writes, the one OTOffset reads.
const AnalysisRate = 16000

// OffsetSpan is how much of a track, in seconds from its start, Analyse writes to be measured
// against. The file and the memory OTOffset takes to read it grow with it, and the first notes tell
// where a chart is as well as all of them: over ESE's 20 songs of more than 3 minutes, the start
// gave the confidence the whole track does, and an offset within 1 ms of its. A chart with too few notes
// in it is Unreliable, which corrects nothing.
const OffsetSpan = 3 * 60

// Analyse decodes a track once, as the game plays it, for what the game would otherwise have to
// decode all of it to know: it returns how loud the track is and writes it to mono, a WAV file
// at AnalysisRate with the channels averaged, for chartoffset to measure a chart against: the first
// OffsetSpan of the track. The name says the format, as Validate's does. An MP3 starts where the
// game's starts (mp3Lead).
func Analyse(ctx context.Context, path, originalName, mono string) (Level, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*decodeTimeout)
	defer cancel()
	rate, channels, err := layout(ctx, path)
	if err != nil {
		return Level{}, err
	}
	args := []string{"-nostdin", "-v", "error", "-threads", "1", "-protocol_whitelist", "file"}
	start := ""
	if MediaType(originalName) == "audio/mpeg" {
		lead, err := mp3Lead(path)
		if err != nil {
			return Level{}, err
		}
		args = append(args, "-flags2", "+skip_manual")
		if lead >= 0 {
			start = fmt.Sprintf("atrim=start_sample=%d,", lead)
		} else {
			start = fmt.Sprintf("adelay=delays=%dS:all=1,", -lead)
		}
	}
	average := make([]string, channels)
	for c := range average {
		average[c] = fmt.Sprintf("%.9f*c%d", 1/float64(channels), c)
	}
	args = append(args, "-i", path,
		"-filter_complex", fmt.Sprintf("[0:a:0]%sasetpts=N/SR/TB,asplit[all][mix];[mix]pan=mono|c0=%s,atrim=end=%d,aresample=%d[mono]", start, strings.Join(average, "+"), OffsetSpan, AnalysisRate),
		"-map", "[all]", "-ar", strconv.Itoa(rate), "-ac", strconv.Itoa(channels), "-c:a", "pcm_f32le", "-f", "f32le", "pipe:1",
		"-map", "[mono]", "-c:a", "pcm_f32le", "-map_metadata", "-1", "-f", "wav", "-n", mono)
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return Level{}, err
	}
	if err = cmd.Start(); err != nil {
		return Level{}, err
	}
	level, readErr := measure(out, rate, channels)
	if readErr != nil {
		cancel() // Nothing reads what it writes any more.
	}
	if err = cmd.Wait(); readErr != nil {
		return Level{}, readErr
	}
	if err != nil {
		return Level{}, fmt.Errorf("audio analysis failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return level, nil
}

// layout is the track's sample rate and channel count.
func layout(ctx context.Context, path string) (rate, channels int, err error) {
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-select_streams", "a:0", "-show_entries", "stream=sample_rate,channels", "-of", "json", path).Output()
	if err != nil {
		return 0, 0, fmt.Errorf("audio probe failed: %w", err)
	}
	var p struct {
		Streams []struct {
			SampleRate string `json:"sample_rate"`
			Channels   int    `json:"channels"`
		} `json:"streams"`
	}
	if json.Unmarshal(out, &p) != nil || len(p.Streams) != 1 {
		return 0, 0, fmt.Errorf("invalid audio probe response")
	}
	rate, err = strconv.Atoi(p.Streams[0].SampleRate)
	if err != nil || rate <= 0 || p.Streams[0].Channels <= 0 {
		return 0, 0, fmt.Errorf("invalid audio layout")
	}
	return rate, p.Streams[0].Channels, nil
}

// measure reads interleaved 32-bit little-endian float samples to their end.
func measure(in io.Reader, rate, channels int) (Level, error) {
	meter := newLoudnessMeter(rate, channels)
	reader := bufio.NewReaderSize(in, 1<<16)
	raw, frame := make([]byte, 4*channels), make([]float32, channels)
	for {
		if _, err := io.ReadFull(reader, raw); errors.Is(err, io.EOF) {
			return meter.level(), nil
		} else if err != nil {
			return Level{}, err
		}
		for c := range frame {
			frame[c] = math.Float32frombits(binary.LittleEndian.Uint32(raw[4*c:]))
		}
		meter.frame(frame)
	}
}

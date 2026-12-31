// Package chartoffset runs OTOffset's command-line tool (github.com/OurTaiko/OTOffset), which
// measures how far a TJA's OFFSET is from its own audio: the same code the game measures with
// when a player turns on the automatic correction (its AutoOffset), built into the container
// image at the tag the game references.
package chartoffset

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Version is the version of the measurement, OTOffset v0.1.0 being 1: raise it with a tag that
// measures otherwise (Dockerfile, OTOFFSET_REF; the game's Packages/manifest.json), and every
// chart is measured again (songs' RunMeasurementBackfill).
const Version = 1

// Confidence is how far a measurement is to be believed. The game corrects a chart only by a
// High one.
type Confidence string

const (
	High       Confidence = "high"
	Medium     Confidence = "medium"
	Unreliable Confidence = "unreliable"
)

// Result is one chart's measurement.
type Result struct {
	// DeltaMs is how many milliseconds later than written the notes are in the audio, to a tenth;
	// NaN, and Unreliable, when nothing could be measured.
	DeltaMs    float64
	Confidence Confidence
	// Reason is why the tool could not read the chart or its audio; empty when it could.
	Reason string
}

// CLI runs the otoffset executable.
type CLI struct {
	Bin     string        // path or name of the executable; "otoffset" when empty
	Timeout time.Duration // per run; a minute when zero
}

// env keeps the tool's .NET runtime small and quiet. What audio.Analyse writes (audio.OffsetSpan)
// needs far less than this limit on its heap.
var env = []string{"DOTNET_GCHeapHardLimit=0x20000000", "DOTNET_TieredPGO=0", "DOTNET_gcServer=0"}

// Check fails when the tool cannot be run. A server calls it at startup so that a missing or
// broken tool is found then.
func (c CLI) Check(ctx context.Context) error {
	_, err := c.run(ctx, "--help")
	return err
}

// Measure measures a TJA file against its audio, a WAV file as audio.Analyse writes it. A chart
// the tool cannot measure is a Result too, Unreliable: measuring it again would say the same.
func (c CLI) Measure(ctx context.Context, tja, wav string) (Result, error) {
	out, err := c.run(ctx, "--tsv", "--audio", wav, tja)
	// It exits with 1 after a line that says what was wrong with the file.
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1 && len(out) > 0) {
		return Result{}, err
	}
	return parse(string(out))
}

// parse reads the tool's line: the file, the confidence and the milliseconds, then what the
// confidence was judged by; or the file, "error" and the message.
func parse(line string) (Result, error) {
	fields := strings.Split(strings.TrimRight(line, "\r\n"), "\t")
	if len(fields) < 3 {
		return Result{}, fmt.Errorf("otoffset: unexpected output %q", line)
	}
	if fields[1] == "error" {
		return Result{DeltaMs: math.NaN(), Confidence: Unreliable, Reason: fields[2]}, nil
	}
	result := Result{DeltaMs: math.NaN(), Confidence: Confidence(strings.ToLower(fields[1]))}
	switch result.Confidence {
	case High, Medium, Unreliable:
	default:
		return Result{}, fmt.Errorf("otoffset: unknown confidence %q", fields[1])
	}
	if fields[2] == "" {
		result.Confidence = Unreliable
		return result, nil
	}
	delta, err := strconv.ParseFloat(fields[2], 64)
	if err != nil {
		return Result{}, fmt.Errorf("otoffset: %w", err)
	}
	result.DeltaMs = delta + 0 // no negative zero
	return result, nil
}

func (c CLI) run(ctx context.Context, args ...string) ([]byte, error) {
	bin, timeout := c.Bin, c.Timeout
	if bin == "" {
		bin = "otoffset"
	}
	if timeout == 0 {
		timeout = time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("otoffset: %w", ctx.Err())
	}
	if err != nil {
		return stdout.Bytes(), fmt.Errorf("otoffset: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

package chartoffset

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A click on every note, 30 ms late: what the tool in the image must find, and say in the form
// this package reads.
func TestMeasure(t *testing.T) {
	const rate, late = 16000, 0.030
	dir := t.TempDir()
	samples := make([]float32, rate*34)
	random := rand.New(rand.NewPCG(1, 2))
	for note := range 128 {
		start := int((float64(note)*0.25 + late) * rate)
		for i := range 800 {
			samples[start+i] = float32((random.Float64()*2 - 1) * math.Exp(-float64(i)/120))
		}
	}
	var wav bytes.Buffer
	size := uint32(4 * len(samples))
	wav.WriteString("RIFF")
	for _, v := range []any{36 + size, []byte("WAVEfmt "), uint32(16), uint16(3), uint16(1), uint32(rate), uint32(4 * rate), uint16(4), uint16(32), []byte("data"), size, samples} {
		binary.Write(&wav, binary.LittleEndian, v)
	}
	write := func(name string, data []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	audio := write("mono.wav", wav.Bytes())
	cli := CLI{Bin: os.Getenv("OTOFFSET_BIN")}
	if err := cli.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	head := "TITLE:x\nBPM:120\nWAVE:a.ogg\nOFFSET:0\nCOURSE:Oni\nLEVEL:5\n"
	result, err := cli.Measure(context.Background(), write("chart.tja", []byte(head+"#START\n"+strings.Repeat("11121112,\n", 16)+"#END\n")), audio)
	if err != nil || result.Confidence != High || math.Abs(result.DeltaMs-late*1000) > 3 {
		t.Errorf("%+v %v, want 30 ms, high", result, err)
	}
	// Nothing to measure is an answer, not a failure.
	result, err = cli.Measure(context.Background(), write("empty.tja", []byte(head+"#START\n0,\n#END\n")), audio)
	if err != nil || result.Confidence != Unreliable || !math.IsNaN(result.DeltaMs) {
		t.Errorf("without notes: %+v %v", result, err)
	}
	if _, err = (CLI{Bin: filepath.Join(dir, "none")}).Measure(context.Background(), audio, audio); err == nil {
		t.Error("a missing tool measured")
	}
}

func TestParse(t *testing.T) {
	for line, want := range map[string]Result{
		"a.tja\tHigh\t-4.2\t1.71\t\n":     {DeltaMs: -4.2, Confidence: High},
		"a.tja\tMedium\t29.5\t1.2\n":      {DeltaMs: 29.5, Confidence: Medium},
		"a.tja\tUnreliable\t\t\t\n":       {DeltaMs: math.NaN(), Confidence: Unreliable},
		"a.tja\terror\tline 3: no BPM.\n": {DeltaMs: math.NaN(), Confidence: Unreliable, Reason: "line 3: no BPM."},
	} {
		got, err := parse(line)
		if err != nil || got.Confidence != want.Confidence || got.Reason != want.Reason || (got.DeltaMs != want.DeltaMs && !(math.IsNaN(got.DeltaMs) && math.IsNaN(want.DeltaMs))) {
			t.Errorf("%q: %+v %v", line, got, err)
		}
	}
	for _, line := range []string{"", "a.tja\tHigh", "a.tja\tSure\t1.0", "a.tja\tHigh\tone"} {
		if got, err := parse(line); err == nil {
			t.Errorf("%q: %+v", line, got)
		}
	}
}

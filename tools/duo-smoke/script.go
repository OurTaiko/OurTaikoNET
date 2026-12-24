package main

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"strings"
	"time"

	pb "ourtaiko.dev/net/internal/duo/duopb"
)

// strike is one input: judged chart time and PlayRecord's type.
type strike struct {
	ms   float64
	kind byte
}

// block is what the tool reads of a difficulty in the song's chart_json.
type block struct {
	ID     int64  `json:"id"`
	Course string `json:"course"`
	Side   string `json:"side"`
	Level  int32  `json:"level"`
	Hash   string `json:"chartHash"`
}

var courseOrder = map[string]int{"Easy": 0, "Normal": 1, "Hard": 2, "Oni": 3, "Edit": 4}

// chooseBlock is what a seat plays of a song: -course when it has it, else its hardest; its
// single-play block, else the seat's own.
func chooseBlock(chart []byte, seat pb.Seat) (b block, seconds float64, err error) {
	var c struct {
		Duration     float64 `json:"duration"`
		Difficulties []block `json:"difficulties"`
	}
	if err = json.Unmarshal(chart, &c); err != nil {
		return b, 0, fmt.Errorf("chart_json: %w", err)
	}
	own := map[pb.Seat]string{pb.Seat_SEAT_1P: "p1", pb.Seat_SEAT_2P: "p2"}[seat]
	best := -1
	for _, d := range c.Difficulties {
		order, known := courseOrder[d.Course]
		if !known || d.Side != "single" && d.Side != own {
			continue
		}
		rank := order * 2
		if d.Course == *course {
			rank += 100
		}
		if d.Side == "single" {
			rank++
		}
		if rank > best {
			b, best = d, rank
		}
	}
	if best < 0 {
		return b, 0, fmt.Errorf("the song has no block for %v", seat)
	}
	return b, c.Duration, nil
}

// script is what to play on a block, in the order it is judged, and when the play ends.
func script(b block, seconds float64) (strikes []strike, end float64, err error) {
	end = seconds * 1000
	switch {
	case *record != "":
		strikes, err = readRecord(*record)
	case *tja != "":
		strikes, err = readTJA(*tja, b)
	}
	if err != nil {
		return nil, 0, err
	}
	if *length > 0 {
		end = float64(*length) / float64(time.Millisecond)
	} else if n := len(strikes); n > 0 {
		end = max(end, strikes[n-1].ms+2000)
	}
	if *record == "" && *tja == "" {
		for ms := 0.0; ms < end; ms += float64(*every) / float64(time.Millisecond) {
			strikes = append(strikes, strike{ms, byte(rand.IntN(4))})
		}
	}
	for i, s := range strikes {
		if s.ms > end {
			strikes = strikes[:i]
			break
		}
	}
	return strikes, end, nil
}

func readRecord(path string) ([]strike, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var r struct {
		Inputs [][2]float64 `json:"inputs"`
	}
	if err = json.Unmarshal(raw, &r); err != nil || len(r.Inputs) == 0 {
		return nil, fmt.Errorf("%s is no PlayRecord with inputs: %v", path, err)
	}
	strikes := make([]strike, 0, len(r.Inputs))
	for _, in := range r.Inputs {
		strikes = append(strikes, strike{in[0], byte(in[1])})
	}
	return strikes, nil
}

// readTJA is the don and ka notes of a block of the file, struck nearly in time. Of a chart
// with branches it is the normal route's.
func readTJA(path string, b block) ([]strike, error) {
	bin := *parser
	if bin == "" {
		bin = "tjaparser"
	}
	out, err := exec.Command(bin, "inspect", path).Output()
	if err != nil {
		return nil, fmt.Errorf("%s inspect %s: %w", bin, path, err)
	}
	var file struct {
		Blocks []struct {
			Course string `json:"name"`
			Side   string `json:"side"`
			// Seconds; the notes' ms are from #START, without it.
			Offset float64 `json:"offset"`
			Notes  map[string]struct {
				Ms    []float64 `json:"ms"`
				Kinds []int     `json:"kinds"`
			} `json:"notes"`
		} `json:"blocks"`
	}
	if err = json.Unmarshal(out, &file); err != nil {
		return nil, err
	}
	for _, found := range file.Blocks {
		if !strings.EqualFold(found.Course, b.Course) || found.Side != b.Side {
			continue
		}
		notes, ok := found.Notes["unbranched"]
		if !ok {
			notes = found.Notes["normal"]
		}
		var strikes []strike
		for i, ms := range notes.Ms {
			if rand.Float64() < *miss {
				continue
			}
			// Kinds are 1 don, 2 ka, 3 large don, 4 large ka; the hands take turns.
			kind := byte(1 + i%2)
			if notes.Kinds[i]%2 == 0 {
				kind = byte(i % 2 * 3)
			}
			strikes = append(strikes, strike{ms - found.Offset*1000 + (rand.Float64()*2-1)**spread, kind})
		}
		return strikes, nil
	}
	return nil, fmt.Errorf("%s has no block %s %s", path, b.Course, b.Side)
}

package httpapi

import (
	"context"
	"errors"
	"log"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/kit/audio"
	"ourtaiko.dev/net/internal/kit/chartoffset"
)

// AudioLevel is how loud a chart's audio is, for the game to set the music's gain without
// decoding the track first.
type AudioLevel struct {
	MeterVersion int      `json:"meterVersion" doc:"Version of the measurement. A client that measures by itself uses a level only of its own version."`
	Peak         float64  `json:"peak" minimum:"0" maximum:"1" doc:"Sample peak, 0 to 1."`
	Loudness     *float64 `json:"loudness,omitempty" doc:"Integrated loudness in LUFS (ITU-R BS.1770-4); left out for a track that is silent or under 400 ms."`
}

// MeasuredOffset is how far a chart's OFFSET is from its own audio.
type MeasuredOffset struct {
	AnalyzerVersion int      `json:"analyzerVersion" doc:"Version of the measurement: 1 is OTOffset v0.1.0."`
	DeltaMs         *float64 `json:"deltaMs,omitempty" doc:"How many milliseconds later than written the notes are in the audio (negative: earlier); the corrected OFFSET is the written one minus deltaMs / 1000. Left out when nothing could be measured."`
	Confidence      string   `json:"confidence" enum:"high,medium,unreliable" doc:"How far to believe it. The game corrects a chart only by a high one."`
}

// measuring lets one track be analysed at a time in the whole program, whichever source it is
// of: it takes a processor for a second or two, on a server that also answers requests.
var measuring sync.Mutex

// unmeasured is a chart whose current files lack a measurement, or have one of another version.
type unmeasured struct {
	id         string
	tja, audio storedFile
}

const unmeasuredCharts = `SELECT c.id,tf.storage_key,tf.original_filename,tf.sha256,tf.byte_size,af.storage_key,af.original_filename,af.sha256,af.byte_size
 FROM charts c JOIN chart_resources tf ON tf.id=c.tja_file JOIN chart_resources af ON af.id=c.audio_file
 WHERE ` + liveChart + ` AND (NOT EXISTS(SELECT 1 FROM audio_levels l WHERE l.audio_sha256=af.sha256 AND l.meter_version=$1)
  OR NOT EXISTS(SELECT 1 FROM chart_offsets o WHERE o.tja_sha256=tf.sha256 AND o.audio_sha256=af.sha256 AND o.analyzer_version=$2))`

func (s *Server) unmeasured(ctx context.Context, more string, args ...any) ([]unmeasured, error) {
	rows, err := s.DB.Query(ctx, unmeasuredCharts+more, append([]any{audio.MeterVersion, chartoffset.Version}, args...)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (u unmeasured, err error) {
		err = row.Scan(&u.id, &u.tja.key, &u.tja.name, &u.tja.sha, &u.tja.size, &u.audio.key, &u.audio.name, &u.audio.sha, &u.audio.size)
		return
	})
}

// measure measures a chart's files, unless they are, and stores what they are found to be.
// source is a local copy of the audio, or "" to read the stored one. It holds no lock on the
// chart: the rows are of the files' content, so they are right whatever becomes of the chart
// meanwhile.
func (s *Server) measure(parent context.Context, id, source string) error {
	ctx, cancel := context.WithTimeout(parent, 15*time.Minute)
	defer cancel()
	charts, err := s.unmeasured(ctx, ` AND c.id=$3`, id)
	if err != nil || len(charts) == 0 {
		return err
	}
	u := charts[0]
	dir, err := os.MkdirTemp(s.Config.Storage, "measure-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if source == "" {
		source = filepath.Join(dir, "audio")
		if err = s.fetch(ctx, u.audio.key, u.audio.sha, u.audio.size, source); err != nil {
			return err
		}
	}
	chart := filepath.Join(dir, "chart.tja")
	if err = s.fetch(ctx, u.tja.key, u.tja.sha, u.tja.size, chart); err != nil {
		return err
	}
	level, offset, err := analyse(ctx, s.Config.Offsets, source, u.audio.name, chart, filepath.Join(dir, "mono.wav"))
	if err != nil {
		return err
	}
	if offset.Reason != "" {
		log.Printf("offset of chart %s cannot be measured: %s", u.id, offset.Reason)
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(ctx, `INSERT INTO audio_levels(audio_sha256,meter_version,peak,loudness) VALUES($1,$2,$3,$4)
 ON CONFLICT(audio_sha256) DO UPDATE SET meter_version=EXCLUDED.meter_version,peak=EXCLUDED.peak,loudness=EXCLUDED.loudness,measured_at=now()`,
		u.audio.sha, audio.MeterVersion, level.Peak, number(level.Loudness)); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO chart_offsets(tja_sha256,audio_sha256,analyzer_version,delta_ms,confidence) VALUES($1,$2,$3,$4,$5)
 ON CONFLICT(tja_sha256,audio_sha256) DO UPDATE SET analyzer_version=EXCLUDED.analyzer_version,delta_ms=EXCLUDED.delta_ms,confidence=EXCLUDED.confidence,measured_at=now()`,
		u.tja.sha, u.audio.sha, chartoffset.Version, number(offset.DeltaMs), offset.Confidence); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func analyse(ctx context.Context, offsets chartoffset.CLI, source, name, chart, mono string) (level audio.Level, offset chartoffset.Result, err error) {
	measuring.Lock()
	defer measuring.Unlock()
	if level, err = audio.Analyse(ctx, source, name, mono); err != nil {
		return
	}
	offset, err = offsets.Measure(ctx, chart, mono)
	return
}

// number is a measurement as it is stored and sent: nil for one that says nothing.
func number(v float64) *float64 {
	if math.IsNaN(v) {
		return nil
	}
	return &v
}

// measureAfter measures a chart once a request that changed its files has committed. The change
// stands either way; a failure is logged and left to the backfill.
func (s *Server) measureAfter(ctx context.Context, id, source string) {
	if err := s.measure(context.WithoutCancel(ctx), id, source); err != nil {
		log.Printf("measurement of chart %s pending: %v", id, err)
	}
}

// BackfillMeasurements measures every chart whose files are not measured by the current
// versions, newest first; a failure is logged and retried on the next pass. It leaves as much
// time between charts as each took, so that going over a whole source, which is hours, takes no
// more than half a processor from what else the server does.
func (s *Server) BackfillMeasurements(ctx context.Context) error {
	charts, err := s.unmeasured(ctx, ` ORDER BY c.created_at DESC,c.id`)
	if err != nil || len(charts) == 0 {
		return err
	}
	log.Printf("measurement backfill: %d charts", len(charts))
	failed := 0
	for _, u := range charts {
		started := time.Now()
		if err := s.measure(ctx, u.id, ""); err != nil && ctx.Err() == nil {
			failed++
			log.Printf("measurement of chart %s failed: %v", u.id, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Since(started)):
		}
	}
	log.Printf("measurement backfill: %d charts done, %d failed", len(charts)-failed, failed)
	return nil
}

// RunMeasurementBackfill runs BackfillMeasurements at start-up and every five minutes.
func (s *Server) RunMeasurementBackfill(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		if err := s.BackfillMeasurements(ctx); err != nil && ctx.Err() == nil {
			log.Printf("measurement backfill pending: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// measurements reads what is known of a chart's current files; nil for what is not measured yet.
func measurements(ctx context.Context, tx pgx.Tx, tjaSHA, audioSHA string) (*AudioLevel, *MeasuredOffset, error) {
	level, offset := &AudioLevel{}, &MeasuredOffset{}
	err := tx.QueryRow(ctx, `SELECT meter_version,peak,loudness FROM audio_levels WHERE audio_sha256=$1`, audioSHA).Scan(&level.MeterVersion, &level.Peak, &level.Loudness)
	if errors.Is(err, pgx.ErrNoRows) {
		level, err = nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	err = tx.QueryRow(ctx, `SELECT analyzer_version,delta_ms,confidence FROM chart_offsets WHERE tja_sha256=$1 AND audio_sha256=$2`, tjaSHA, audioSHA).Scan(&offset.AnalyzerVersion, &offset.DeltaMs, &offset.Confidence)
	if errors.Is(err, pgx.ErrNoRows) {
		offset, err = nil, nil
	}
	return level, offset, err
}

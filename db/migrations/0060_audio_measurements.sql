-- What the server measures of a song's files so that the game need not decode the whole track to
-- know it (songs' measurements.go). Rows are of the files' content, not of a chart: new files have
-- rows of their own and nothing here goes stale, and both sources share them.

-- How loud a track is (audio.Level), by the version of the measurement (audio.MeterVersion).
CREATE TABLE IF NOT EXISTS net.audio_levels (
    audio_sha256 text NOT NULL PRIMARY KEY CONSTRAINT audio_levels_sha256 CHECK (audio_sha256 ~ '^[0-9a-f]{64}$'),
    meter_version integer NOT NULL,
    peak double precision NOT NULL CONSTRAINT audio_levels_peak CHECK (peak BETWEEN 0 AND 1),
    loudness double precision,
    measured_at timestamptz NOT NULL DEFAULT now()
);

-- How far a stored TJA's OFFSET is from its audio (chartoffset.Result), by the version of the
-- measurement (chartoffset.Version).
CREATE TABLE IF NOT EXISTS net.chart_offsets (
    tja_sha256 text NOT NULL CONSTRAINT chart_offsets_tja_sha256 CHECK (tja_sha256 ~ '^[0-9a-f]{64}$'),
    audio_sha256 text NOT NULL CONSTRAINT chart_offsets_audio_sha256 CHECK (audio_sha256 ~ '^[0-9a-f]{64}$'),
    analyzer_version integer NOT NULL,
    delta_ms double precision,
    confidence text NOT NULL CONSTRAINT chart_offsets_confidence CHECK (confidence IN ('high', 'medium', 'unreliable')),
    measured_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tja_sha256, audio_sha256),
    CONSTRAINT chart_offsets_delta CHECK (delta_ms IS NOT NULL OR confidence = 'unreliable')
);

COMMENT ON TABLE net.audio_levels IS 'How loud each audio file is, for the game''s music gain.';
COMMENT ON COLUMN net.audio_levels.peak IS 'Sample peak, 0 to 1.';
COMMENT ON COLUMN net.audio_levels.loudness IS 'Integrated loudness in LUFS (ITU-R BS.1770-4); null for a silent track or one under 400 ms.';
COMMENT ON TABLE net.chart_offsets IS 'How far each stored TJA''s OFFSET is from its audio, as OTOffset measures it.';
COMMENT ON COLUMN net.chart_offsets.delta_ms IS 'How many milliseconds later than written the notes are in the audio; null when nothing could be measured.';

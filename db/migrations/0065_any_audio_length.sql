-- A chart's audio may be of any length: what bounds it is the size of its file. Until now a track
-- was 20 minutes at most, which internal/kit/audio checks no more, and neither does the database.
-- The release before still refuses longer uploads by itself and reads such charts as any other.

ALTER TABLE fanmade.charts
    DROP CONSTRAINT IF EXISTS charts_duration_check,
    ADD CONSTRAINT charts_duration_check CHECK (duration > 0 AND duration < 'Infinity');
ALTER TABLE official.charts
    DROP CONSTRAINT IF EXISTS charts_duration_check,
    ADD CONSTRAINT charts_duration_check CHECK (duration >= 0 AND duration < 'Infinity' AND (tja_file IS NULL OR duration > 0));

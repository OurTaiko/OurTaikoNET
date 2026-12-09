-- A chart's lyric file: the one file its TJA names with LYRICS (or OpenTaiko's LYRICFILE), a
-- .lrc, .srt, .vtt, .ass or .ssa the game shows during play. It is stored as UTF-8 under its
-- content (sha256.extension) and the stored TJA's LYRICS names it so, as BGIMAGE names the
-- background image. NULL when the chart has none.

ALTER TABLE fanmade.charts ADD COLUMN IF NOT EXISTS lyric_file bigint
    CONSTRAINT charts_lyric_file_fkey REFERENCES fanmade.chart_resources(id);
CREATE INDEX IF NOT EXISTS charts_lyric_file ON fanmade.charts USING btree (lyric_file);
COMMENT ON COLUMN fanmade.charts.lyric_file IS 'The lyric file the chart''s TJA names (LYRICS), stored as UTF-8; NULL for none.';

-- A changed file touches the charts that use it, and a file a chart lets go of is retired,
-- the lyric file as the others.
CREATE OR REPLACE FUNCTION fanmade.chart_resources_touch_charts() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path TO 'fanmade', 'net'
    AS $$
BEGIN
  IF NEW IS DISTINCT FROM OLD THEN
    UPDATE fanmade.charts SET update_at = greatest(update_at, clock_timestamp())
     WHERE NEW.id IN (tja_file, audio_file, cover_file, movie_file, bgimage_file, lyric_file);
  END IF;
  RETURN NULL;
END;
$$;
CREATE OR REPLACE FUNCTION fanmade.retire_chart_files() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path TO 'fanmade', 'net'
    AS $$
BEGIN
 INSERT INTO retired_files(storage_key) SELECT storage_key FROM chart_resources
  WHERE id IN (OLD.tja_file,OLD.audio_file,OLD.cover_file,OLD.preview_file,OLD.movie_file,OLD.bgimage_file,OLD.lyric_file)
   AND (TG_OP='DELETE' OR NOT id=ANY(array_remove(ARRAY[NEW.tja_file,NEW.audio_file,NEW.cover_file,NEW.preview_file,NEW.movie_file,NEW.bgimage_file,NEW.lyric_file],NULL)))
  ON CONFLICT DO NOTHING;
 RETURN NULL;
END;
$$;
DROP TRIGGER IF EXISTS charts_retire_files ON fanmade.charts;
CREATE TRIGGER charts_retire_files AFTER DELETE OR UPDATE OF tja_file, audio_file, cover_file, preview_file, movie_file, bgimage_file, lyric_file ON fanmade.charts FOR EACH ROW EXECUTE FUNCTION fanmade.retire_chart_files();

ALTER TABLE official.charts ADD COLUMN IF NOT EXISTS lyric_file bigint
    CONSTRAINT charts_lyric_file_fkey REFERENCES official.chart_resources(id) ON DELETE RESTRICT;
CREATE INDEX IF NOT EXISTS charts_lyric_file ON official.charts USING btree (lyric_file);
COMMENT ON COLUMN official.charts.lyric_file IS 'The lyric file the chart''s TJA names (LYRICS), stored as UTF-8; NULL for none.';

-- A changed file touches the charts that use it, and a file a chart lets go of is retired,
-- the lyric file as the others.
CREATE OR REPLACE FUNCTION official.chart_resources_touch_charts() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path TO 'official', 'net'
    AS $$
BEGIN
  IF NEW IS DISTINCT FROM OLD THEN
    UPDATE official.charts SET update_at = greatest(update_at, clock_timestamp())
     WHERE NEW.id IN (tja_file, audio_file, cover_file, movie_file, bgimage_file, lyric_file);
  END IF;
  RETURN NULL;
END;
$$;
CREATE OR REPLACE FUNCTION official.retire_chart_files() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path TO 'official', 'net'
    AS $$
BEGIN
 INSERT INTO retired_files(storage_key) SELECT storage_key FROM chart_resources
  WHERE id IN (OLD.tja_file,OLD.audio_file,OLD.cover_file,OLD.preview_file,OLD.movie_file,OLD.bgimage_file,OLD.lyric_file)
   AND (TG_OP='DELETE' OR NOT id=ANY(array_remove(ARRAY[NEW.tja_file,NEW.audio_file,NEW.cover_file,NEW.preview_file,NEW.movie_file,NEW.bgimage_file,NEW.lyric_file],NULL)))
  ON CONFLICT DO NOTHING;
 RETURN NULL;
END;
$$;
DROP TRIGGER IF EXISTS charts_retire_files ON official.charts;
CREATE TRIGGER charts_retire_files AFTER DELETE OR UPDATE OF tja_file, audio_file, cover_file, preview_file, movie_file, bgimage_file, lyric_file ON official.charts FOR EACH ROW EXECUTE FUNCTION official.retire_chart_files();

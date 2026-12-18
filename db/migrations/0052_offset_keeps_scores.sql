-- A block whose OFFSET alone changed keeps its scores.
--
-- content_hash covers OFFSET (a note's time is counted from the audio's start), so correcting
-- OFFSET in a chart's file used to retire every score of its blocks, though each block plays
-- exactly as before, only earlier or later against the audio. TJAParser (v0.25.0, inspect) now
-- gives each block two more values: the OFFSET in force for it, and the hash it would have were
-- that OFFSET 0. Two contents of a slot with the same hash_without_offset differ by OFFSET only.
--
-- The retire trigger then tells the two changes apart. Another hash_without_offset is another
-- chart: scores stop being the latest and 段位 songs turn invalid, as before. The same one is
-- the same chart moved: scores stay the latest, 段位 songs stay valid, and the recorded inputs of
-- the slot's current scores move with the notes (a note's time is its place in the block minus
-- OFFSET, so every time moves by old OFFSET − new OFFSET), so each recording still plays as it
-- was played. Scores of content replaced earlier keep their recordings: their file is gone.
--
-- Both columns are NULL until the block is read with a tool that gives them (the server fills
-- the stored charts' after it starts); until then a change of content_hash retires as before.
--
-- A writer that does not know the two columns changes content_hash and leaves them: the release
-- before this one while it still answers, or a statement written by hand. They would then
-- describe the content that went, and say of any new content that it only moved. Another
-- content_hash with the same hash without OFFSET at the same OFFSET cannot be, so such a write
-- is known by it, and the row forgets the two (chart_difficulties_forget_offset): its scores
-- are retired, and the server reads the block's file again.
--
-- offset_us is OFFSET in microseconds, the grid TJAParser keeps chart times on (a thousandth of
-- a millisecond), so the difference of two is exact.

DO $$
DECLARE
  src text;
BEGIN
  FOREACH src IN ARRAY ARRAY['fanmade', 'official'] LOOP
    EXECUTE format($sql$
      ALTER TABLE %1$I.chart_difficulties
          ADD COLUMN IF NOT EXISTS hash_without_offset text,
          ADD COLUMN IF NOT EXISTS offset_us bigint,
          DROP CONSTRAINT IF EXISTS chart_difficulties_hash_without_offset_check,
          ADD CONSTRAINT chart_difficulties_hash_without_offset_check CHECK (
              hash_without_offset ~ '^v[0-9]+:[0-9a-f]{64}$' AND (hash_without_offset IS NULL) = (offset_us IS NULL));
      COMMENT ON COLUMN %1$I.chart_difficulties.hash_without_offset IS 'The content hash the block would have were its OFFSET 0 (TJAParser inspect hashWithoutOffset); NULL until read by a tool that gives it.';
      COMMENT ON COLUMN %1$I.chart_difficulties.offset_us IS 'The OFFSET in force for the block, in microseconds; NULL with hash_without_offset.';
    $sql$, src);
  END LOOP;
END $$;

-- A recording with every input delta_us microseconds later (earlier when negative): inputs are
-- [chart time in milliseconds, key], in the order the game judged them. Anything else in the
-- recording, the player's own audio and visual offsets among it, stays.
CREATE OR REPLACE FUNCTION net.shift_replay(replay jsonb, delta_us bigint) RETURNS jsonb
    LANGUAGE sql IMMUTABLE
    AS $$
 SELECT CASE WHEN delta_us = 0 OR jsonb_typeof(replay -> 'inputs') IS DISTINCT FROM 'array' THEN replay
  ELSE jsonb_set(replay, '{inputs}', COALESCE((
    SELECT jsonb_agg(jsonb_build_array(trim_scale((input ->> 0)::numeric + delta_us::numeric / 1000), input -> 1) ORDER BY place)
     FROM jsonb_array_elements(replay -> 'inputs') WITH ORDINALITY AS played(input, place)), '[]'::jsonb))
  END
$$;

DO $$
DECLARE
  src text;
BEGIN
  FOREACH src IN ARRAY ARRAY['fanmade', 'official'] LOOP
    EXECUTE format($sql$
      CREATE OR REPLACE FUNCTION %1$I.chart_difficulties_forget_offset() RETURNS trigger
          LANGUAGE plpgsql
          SET search_path TO %1$L, 'net'
          AS $f$
      BEGIN
       NEW.hash_without_offset := NULL;
       NEW.offset_us := NULL;
       RETURN NEW;
      END $f$;
      DROP TRIGGER IF EXISTS chart_difficulties_forget_offset ON %1$I.chart_difficulties;
      CREATE TRIGGER chart_difficulties_forget_offset BEFORE UPDATE OF content_hash ON %1$I.chart_difficulties
          FOR EACH ROW WHEN (old.content_hash IS DISTINCT FROM new.content_hash AND old.hash_without_offset IS NOT NULL
              AND new.hash_without_offset IS NOT DISTINCT FROM old.hash_without_offset AND new.offset_us IS NOT DISTINCT FROM old.offset_us)
          EXECUTE FUNCTION %1$I.chart_difficulties_forget_offset();

      CREATE OR REPLACE FUNCTION %1$I.chart_difficulties_retire_scores() RETURNS trigger
          LANGUAGE plpgsql
          SET search_path TO %1$L, 'net'
          AS $f$
      BEGIN
       -- The same block at another OFFSET: its scores stay, their recordings move with the notes.
       IF NEW.hash_without_offset = OLD.hash_without_offset THEN
        UPDATE scores SET replay_data=net.shift_replay(replay_data, OLD.offset_us - NEW.offset_us)
         WHERE is_latest AND difficulty_id=NEW.id AND replay_data IS NOT NULL;
        RETURN NULL;
       END IF;
       UPDATE scores SET is_latest=false WHERE is_latest AND difficulty_id=NEW.id;
       UPDATE dan_course_songs SET valid=false WHERE chart_id=NEW.chart_id AND course=NEW.course AND side=NEW.side;
       RETURN NULL;
      END $f$;
    $sql$, src);
  END LOOP;
END $$;

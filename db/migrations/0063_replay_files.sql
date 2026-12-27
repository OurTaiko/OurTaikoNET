-- A recording and the files it was made on belong together, and neither changes afterwards.
--
-- Until now a recording was shown over its chart's files as they were by then. Replaced files were
-- deleted, and with them went every recording made on them. A score with a recording now names the
-- TJA and the audio it was made on from the moment it is inserted. A file a score names is in use
-- as one a chart names is (internal/songs/httpapi, objects.go, referencedFile), so the recording
-- can be watched as it was played whatever becomes of the chart, and the two scores of a match
-- name the same files.
--
-- With that a corrected OFFSET needs no rule of its own. Since 0052 it kept a block's scores and
-- rewrote their recordings to follow the notes; now it is a change of what the block plays like
-- any other (content_hash covers it): the scores stop being the latest, and their recordings stay
-- watchable as they were made.
--
-- chart_difficulties.hash_without_offset and offset_us, which told such a change apart, are read
-- and written by nothing from this release on. They stay for the release before it, which still
-- reads them, with the trigger that empties them when content_hash changes
-- (chart_difficulties_forget_offset); a later migration can drop the three.
--
-- Scores of the latest files get theirs here: their recordings have been moved with every OFFSET
-- until now, so they fit the files the chart has. Scores retired before this keep NULL: their files
-- are gone.

ALTER TABLE net.scores
    ADD COLUMN IF NOT EXISTS replay_tja_file bigint,
    ADD COLUMN IF NOT EXISTS replay_audio_file bigint;
ALTER TABLE net.scores
    DROP CONSTRAINT IF EXISTS scores_replay_files,
    ADD CONSTRAINT scores_replay_files CHECK (
        (replay_tja_file IS NULL) = (replay_audio_file IS NULL)
        AND (replay_tja_file IS NULL OR replay_data IS NOT NULL));

COMMENT ON COLUMN net.scores.replay_tja_file IS 'The TJA the recording was made on (chart_resources of the score''s source), kept for it. NULL without a recording, and for a score retired before files were kept.';
COMMENT ON COLUMN net.scores.replay_audio_file IS 'The audio the recording was made on; NULL with replay_tja_file.';

-- chart_resources is each source's own, so what refers to it is each partition's.
DO $$
DECLARE
  src text;
BEGIN
  FOREACH src IN ARRAY ARRAY['fanmade', 'official'] LOOP
    EXECUTE format($sql$
      UPDATE %1$I.scores sc SET replay_tja_file=c.tja_file, replay_audio_file=c.audio_file
       FROM %1$I.chart_difficulties d JOIN %1$I.charts c ON c.id=d.chart_id
       WHERE d.id=sc.difficulty_id AND sc.is_latest AND sc.replay_data IS NOT NULL AND sc.replay_tja_file IS NULL
        AND c.tja_file IS NOT NULL AND c.audio_file IS NOT NULL;

      ALTER TABLE %1$I.scores
          DROP CONSTRAINT IF EXISTS scores_replay_tja_file_fkey,
          DROP CONSTRAINT IF EXISTS scores_replay_audio_file_fkey,
          ADD CONSTRAINT scores_replay_tja_file_fkey FOREIGN KEY (replay_tja_file) REFERENCES %1$I.chart_resources (id),
          ADD CONSTRAINT scores_replay_audio_file_fkey FOREIGN KEY (replay_audio_file) REFERENCES %1$I.chart_resources (id);
      CREATE INDEX IF NOT EXISTS scores_replay_tja_file ON %1$I.scores (replay_tja_file) WHERE replay_tja_file IS NOT NULL;
      CREATE INDEX IF NOT EXISTS scores_replay_audio_file ON %1$I.scores (replay_audio_file) WHERE replay_audio_file IS NOT NULL;

      -- A score is of its chart's files when it comes in (is_latest); whoever inserts it holds the
      -- chart's row against a replacement. A chart without files has none to name.
      CREATE OR REPLACE FUNCTION %1$I.scores_name_replay_files() RETURNS trigger
          LANGUAGE plpgsql
          SET search_path TO %1$L, 'net'
          AS $f$
      BEGIN
       SELECT c.tja_file, c.audio_file INTO NEW.replay_tja_file, NEW.replay_audio_file
        FROM chart_difficulties d JOIN charts c ON c.id=d.chart_id
        WHERE d.id=NEW.difficulty_id AND c.tja_file IS NOT NULL AND c.audio_file IS NOT NULL;
       RETURN NEW;
      END $f$;
      DROP TRIGGER IF EXISTS scores_name_replay_files ON %1$I.scores;
      CREATE TRIGGER scores_name_replay_files BEFORE INSERT ON %1$I.scores
          FOR EACH ROW WHEN (new.is_latest AND new.replay_data IS NOT NULL)
          EXECUTE FUNCTION %1$I.scores_name_replay_files();

      -- The files of a deleted score are queued as a chart's are (retire_chart_files); the cleaner
      -- deletes those that nothing else refers to.
      CREATE OR REPLACE FUNCTION %1$I.retire_replay_files() RETURNS trigger
          LANGUAGE plpgsql
          SET search_path TO %1$L, 'net'
          AS $f$
      BEGIN
       INSERT INTO retired_files(storage_key) SELECT storage_key FROM chart_resources
        WHERE id IN (OLD.replay_tja_file, OLD.replay_audio_file)
        ON CONFLICT DO NOTHING;
       RETURN NULL;
      END $f$;
      DROP TRIGGER IF EXISTS scores_retire_replay_files ON %1$I.scores;
      CREATE TRIGGER scores_retire_replay_files AFTER DELETE ON %1$I.scores
          FOR EACH ROW WHEN (old.replay_tja_file IS NOT NULL)
          EXECUTE FUNCTION %1$I.retire_replay_files();

      -- As in 0061, whatever changed of the block's content.
      CREATE OR REPLACE FUNCTION %1$I.chart_difficulties_retire_scores() RETURNS trigger
          LANGUAGE plpgsql
          SET search_path TO %1$L, 'net'
          AS $f$
      BEGIN
       UPDATE scores SET is_latest=false WHERE is_latest AND difficulty_id=NEW.id;
       PERFORM net.dan_block_changed(%1$L, NEW.chart_id, NEW.course, NEW.side);
       RETURN NULL;
      END $f$;

      COMMENT ON COLUMN %1$I.chart_difficulties.hash_without_offset IS 'Unused since 0063; kept for the release before it.';
      COMMENT ON COLUMN %1$I.chart_difficulties.offset_us IS 'Unused since 0063; kept for the release before it.';
    $sql$, src);
  END LOOP;
END $$;

-- Only the retire trigger used it.
DROP FUNCTION IF EXISTS net.shift_replay(jsonb, bigint);

-- A chart's updates: each time its files are replaced (PUT /charts/{id}/files) the source keeps
-- a row, with what its owner wrote about the change and whether plays stopped being of the
-- latest files (a block's notes or the audio changed, or a block went). A chart as first
-- published is version 1 and has no row; its first update is version 2.
--
-- Players are shown these on the chart's page, so that a score that left the leaderboard has
-- its reason beside it.

DO $$
DECLARE
  src text;
BEGIN
  FOREACH src IN ARRAY ARRAY['fanmade', 'official'] LOOP
    EXECUTE format($sql$
      CREATE TABLE IF NOT EXISTS %1$I.chart_versions (
          chart_id text NOT NULL REFERENCES %1$I.charts (id) ON DELETE CASCADE,
          version integer NOT NULL CONSTRAINT chart_versions_version CHECK (version >= 2),
          -- The owner's own words about the change; may be empty.
          note text NOT NULL DEFAULT '' CONSTRAINT chart_versions_note CHECK (octet_length(note) <= 1000),
          -- Whether plays of the chart stopped being of its latest files with this update.
          scores_reset boolean NOT NULL DEFAULT false,
          -- Who replaced the files: an owner or a manager. The account center's ID.
          created_by text,
          created_at timestamptz NOT NULL DEFAULT now(),
          PRIMARY KEY (chart_id, version)
      );
      COMMENT ON TABLE %1$I.chart_versions IS 'One row for each time a chart''s files were replaced: the version it became (2 for the first update), its owner''s note, and whether plays stopped being of the latest files.';
    $sql$, src);
  END LOOP;
END $$;

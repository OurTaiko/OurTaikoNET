-- A chart is published, a draft, hidden by its owners, hidden by the source's managers, or
-- deleted (README, "A chart's status").
--
-- draft: uploaded but not yet published; it has never been on show. hidden: published once,
-- withdrawn from show by an owner or a manager, and brought back by either. hidden-by-admin:
-- withdrawn by a manager, and only a manager brings it back. Only a published chart is on show,
-- to the website's visitors and to the game alike; the chart's owners and the source's managers
-- still find the others that are not deleted on the website.
--
-- published_at is when a chart was first published (NULL for a draft, which never was); the
-- chart list's newest-first orders by it, so a draft published later is new when it is. Every
-- chart there was is backfilled with when it was uploaded, which is when it was published. It
-- defaults to now(), so that the release before, which knows no drafts, inserts as it did.
--
-- 'hidden' was in the constraint since the baseline, from Fanmade's old server, where a manager
-- set it by hand: a chart hidden so is hidden by the managers now.

DO $$
DECLARE
  src text;
BEGIN
  FOREACH src IN ARRAY ARRAY['fanmade', 'official'] LOOP
    EXECUTE format($sql$
      ALTER TABLE %1$I.charts ADD COLUMN IF NOT EXISTS published_at timestamptz;
      UPDATE %1$I.charts SET published_at = created_at WHERE published_at IS NULL AND status <> 'draft';
      -- A chart is published as it is inserted unless it is a draft, which the insert says.
      ALTER TABLE %1$I.charts ALTER COLUMN published_at SET DEFAULT now();
      ALTER TABLE %1$I.charts DROP CONSTRAINT IF EXISTS charts_status_check;
      ALTER TABLE %1$I.charts ADD CONSTRAINT charts_status_check
        CHECK (status IN ('published', 'draft', 'hidden', 'hidden-by-admin', 'deleted'));
      UPDATE %1$I.charts SET status = 'hidden-by-admin' WHERE status = 'hidden';
      -- A draft was never published; a chart that is on show or hidden was.
      ALTER TABLE %1$I.charts DROP CONSTRAINT IF EXISTS charts_published_at;
      ALTER TABLE %1$I.charts ADD CONSTRAINT charts_published_at
        CHECK (CASE status WHEN 'draft' THEN published_at IS NULL WHEN 'deleted' THEN true ELSE published_at IS NOT NULL END);
      DROP INDEX IF EXISTS %1$I.charts_published_recent;
      CREATE INDEX charts_published_recent ON %1$I.charts (published_at DESC, id DESC) WHERE status = 'published';
      COMMENT ON COLUMN %1$I.charts.status IS 'published: on show. draft: not yet published, shown only to its owners and the source''s managers. hidden: withdrawn from show by an owner or a manager. hidden-by-admin: withdrawn from show by a manager; only a manager brings it back. deleted: deleted by an owner or manager; kept whole, shown nowhere.';
      COMMENT ON COLUMN %1$I.charts.published_at IS 'When the chart was first published; NULL while it is a draft.';
    $sql$, src);
  END LOOP;
END $$;

-- Events: what the site holds for a time and players take part in.
--
-- An event is the site's (net.events) and of one source, whose managers keep it. The only kind
-- there is yet is a charting event, which a player enters with a chart of that source as they
-- upload it (chart_events of that source); a chart is entered in at most one event, and only
-- when it is new.
--
-- An event may ask something of whoever enters (requirements). What each requirement means is
-- the server's to say (internal/songs/httpapi/events.go); the table only keeps to the ones
-- there are:
--
--   bilibili_account   the player's OurTaiko account has a bilibili account bound to it
--                      (the account center's socialAccounts)
--
-- An event is open from starts_at to ends_at; either may be left out for no limit on that side.
--
-- An entry keeps the platform accounts the event asked for as its uploader had them bound then
-- (chart_events.accounts: {"bilibili": "<UID>"}), for the event's holders to tell who entered.

CREATE TABLE IF NOT EXISTS net.events (
    id text PRIMARY KEY CONSTRAINT events_id CHECK (id ~ '^[a-z0-9][a-z0-9-]{0,31}$'),
    kind text NOT NULL CONSTRAINT events_kind CHECK (kind IN ('charting')),
    -- The source whose charts enter the event.
    source text NOT NULL CONSTRAINT events_source CHECK (source IN ('fanmade', 'official')),
    -- One name, as its holders wrote it; not translated.
    name text NOT NULL CONSTRAINT events_name CHECK (name = btrim(name) AND char_length(name) BETWEEN 1 AND 80),
    -- The holders' own words, Markdown as the website reads it.
    description text NOT NULL DEFAULT '' CONSTRAINT events_description CHECK (char_length(description) <= 4000),
    requirements text[] NOT NULL DEFAULT '{}'
        CONSTRAINT events_requirements CHECK (requirements <@ ARRAY['bilibili_account']::text[]),
    starts_at timestamptz,
    ends_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT events_period CHECK (starts_at < ends_at)
);

COMMENT ON TABLE net.events IS 'The site''s events. A charting event is entered with a new chart of its source (chart_events of that source) by a player who meets its requirements, while it is open (starts_at to ends_at, either NULL for no limit). The source''s managers keep its events.';

-- The first event: 2026-12-04 00:00 to 2027-01-01 00:00, UTC+8.
INSERT INTO net.events (id, kind, source, name, requirements, starts_at, ends_at) VALUES
    ('ni-xie-wo-ping-3', 'charting', 'fanmade', '你写我评第三期', ARRAY['bilibili_account'],
     '2026-12-04 00:00:00+08', '2027-01-01 00:00:00+08')
ON CONFLICT (id) DO NOTHING;

-- The same table in each source.
DO $$
DECLARE
  src text;
BEGIN
  FOREACH src IN ARRAY ARRAY['fanmade', 'official'] LOOP
    EXECUTE format($sql$
      CREATE TABLE IF NOT EXISTS %1$I.chart_events (
          chart_id text PRIMARY KEY REFERENCES %1$I.charts (id) ON DELETE CASCADE,
          event_id text NOT NULL REFERENCES net.events (id),
          -- Who entered it: the chart's uploader.
          entered_by text REFERENCES net.users (id) ON DELETE SET NULL,
          -- The platform accounts the event asked for, as the uploader had them bound then.
          accounts jsonb NOT NULL DEFAULT '{}' CONSTRAINT chart_events_accounts CHECK (jsonb_typeof(accounts) = 'object'),
          entered_at timestamptz NOT NULL DEFAULT now()
      );
      CREATE INDEX IF NOT EXISTS chart_events_event ON %1$I.chart_events (event_id, chart_id);
      COMMENT ON TABLE %1$I.chart_events IS 'The event (net.events) a chart was entered in when it was uploaded; a chart is in one event at most. accounts is the platform accounts the event asked of its uploader, by platform.';
    $sql$, src);
  END LOOP;
END $$;

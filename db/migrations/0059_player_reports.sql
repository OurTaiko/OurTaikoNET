-- A player's report of another, from the game (package moderation): the site's administrator reads
-- it and marks it dealt with. One player has one waiting report of another; reporting them again
-- replaces what it says.
CREATE TABLE IF NOT EXISTS net.player_reports (
    id text NOT NULL PRIMARY KEY,
    user_id text NOT NULL REFERENCES net.users (id) ON DELETE CASCADE,
    reporter_id text NOT NULL REFERENCES net.users (id) ON DELETE CASCADE,
    reason text NOT NULL CONSTRAINT player_reports_reason CHECK (reason IN ('behavior', 'name', 'appearance', 'cheating', 'other')),
    detail text NOT NULL DEFAULT '' CONSTRAINT player_reports_detail CHECK (char_length(detail) <= 500),
    context jsonb NOT NULL CONSTRAINT player_reports_context CHECK (jsonb_typeof(context) = 'object'),
    created_at timestamptz NOT NULL DEFAULT now(),
    resolved_by text REFERENCES net.users (id) ON DELETE SET NULL,
    resolved_at timestamptz,
    CONSTRAINT player_reports_other CHECK (user_id <> reporter_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS player_reports_waiting ON net.player_reports (reporter_id, user_id) WHERE resolved_at IS NULL;
CREATE INDEX IF NOT EXISTS player_reports_queue ON net.player_reports (resolved_at, created_at);

COMMENT ON TABLE net.player_reports IS 'Players'' reports of one another, for the site''s administrator (package moderation).';
COMMENT ON COLUMN net.player_reports.user_id IS 'The player reported.';
COMMENT ON COLUMN net.player_reports.context IS 'Where it happened, as package moderation''s Context writes it.';
COMMENT ON COLUMN net.player_reports.resolved_at IS 'When the administrator marked it dealt with; null while it waits.';

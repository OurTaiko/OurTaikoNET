-- A player's progress in the game's 演奏バトル (the RPG mode), kept so that it follows them to
-- another device (internal/battle). The game works the progress out itself and sends all of it;
-- the server checks its shape and keeps it, one document a player in each series (a series is a
-- campaign of its own, named by the game). revision counts the writes: a write names the revision
-- it was made from and is refused when another came first.
CREATE TABLE IF NOT EXISTS net.battle_progress (
    user_id text NOT NULL REFERENCES net.users (id) ON DELETE CASCADE,
    series text NOT NULL CONSTRAINT battle_progress_series CHECK (series ~ '^[a-z0-9_]{1,32}$'),
    state jsonb NOT NULL CONSTRAINT battle_progress_state CHECK (jsonb_typeof(state) = 'object'),
    revision bigint NOT NULL DEFAULT 1 CONSTRAINT battle_progress_revision CHECK (revision >= 1),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, series)
);

COMMENT ON TABLE net.battle_progress IS 'Each player''s 演奏バトル progress in each series, as the game last saved it (package battle).';
COMMENT ON COLUMN net.battle_progress.series IS 'The series'' id, as the game names it; each is kept apart.';
COMMENT ON COLUMN net.battle_progress.state IS 'The progress, as package battle''s State writes it.';
COMMENT ON COLUMN net.battle_progress.revision IS 'How many times it was written; a write is made from the revision it names.';

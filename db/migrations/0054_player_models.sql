-- The people who strike the drum in a recorded play's virtual hands (the chart player's, OTView):
-- each player may have one of their own instead of the person who comes with the player.
--
-- A model is a .glb file, named by its content: hash is its SHA-256, its ID here and its name in
-- the store (player-models/<hash>.glb). The person who comes with the player is no row: a player who chose
-- nobody (users.player_model null) is played by them.
--
-- Like a title, a model a player uploads is private: theirs alone to use, to describe and to
-- delete, and one of the three such models a player may keep. To have it used by others its
-- creator asks for a review (net.player_model_reviews), which the title managers decide; an
-- approved model is public: anyone may use it, it no longer takes one of its creator's places,
-- and from then on only a manager changes or removes it. What a private model looks like is seen
-- by whoever watches its creator's plays.

CREATE TABLE IF NOT EXISTS net.player_models (
    hash text PRIMARY KEY CONSTRAINT player_models_hash CHECK (hash ~ '^[0-9a-f]{64}$'),
    size bigint NOT NULL CONSTRAINT player_models_size CHECK (size > 0),
    creator_id text NOT NULL REFERENCES net.users (id),
    visibility text NOT NULL CONSTRAINT player_models_visibility CHECK (visibility IN ('private', 'public')),
    name text NOT NULL CONSTRAINT player_models_name CHECK (char_length(name) BETWEEN 1 AND 40),
    description text NOT NULL DEFAULT ''
        CONSTRAINT player_models_description CHECK (char_length(description) <= 500),
    created_at timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz,
    CONSTRAINT player_models_published CHECK ((visibility = 'public') = (published_at IS NOT NULL))
);
CREATE INDEX IF NOT EXISTS player_models_creator ON net.player_models (creator_id);
CREATE INDEX IF NOT EXISTS player_models_public ON net.player_models (published_at DESC) WHERE visibility = 'public';

CREATE OR REPLACE TRIGGER player_models_ensure_player BEFORE INSERT OR UPDATE OF creator_id ON net.player_models
    FOR EACH ROW EXECUTE FUNCTION net.ensure_player('creator_id');

COMMENT ON TABLE net.player_models IS 'The people players uploaded to strike the drum in virtual hands. The file is player-models/<hash>.glb under the distribution root. How many players use one is counted from net.users.player_model.';
COMMENT ON COLUMN net.player_models.hash IS 'SHA-256 of the file: the model''s ID and its file''s name.';
COMMENT ON COLUMN net.player_models.visibility IS 'private: its creator''s alone, one of the three a player may keep. public: anyone may use it. A model becomes public by an approved review.';
COMMENT ON COLUMN net.player_models.published_at IS 'When a review made it public; null while private.';

-- Who strikes in a player's own plays. Null: the person who comes with the player. A model that
-- is removed leaves whoever used it with that one again.
ALTER TABLE net.users
    ADD COLUMN IF NOT EXISTS player_model text
        CONSTRAINT users_player_model REFERENCES net.player_models (hash) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS users_player_model ON net.users (player_model) WHERE player_model IS NOT NULL;
COMMENT ON COLUMN net.users.player_model IS 'The model who strikes the drum in the player''s recorded plays (net.player_models): their own, or a public one. Null: the person who comes with the player.';

-- A request to make a private model public. While one is pending its model does not change.
CREATE TABLE IF NOT EXISTS net.player_model_reviews (
    id text PRIMARY KEY CONSTRAINT player_model_reviews_id CHECK (id ~ '^[0-9a-f]{32}$'),
    model_hash text NOT NULL REFERENCES net.player_models (hash) ON DELETE CASCADE,
    user_id text NOT NULL REFERENCES net.users (id) ON DELETE CASCADE,
    request text NOT NULL CONSTRAINT player_model_reviews_request CHECK (char_length(request) BETWEEN 1 AND 500),
    status text NOT NULL DEFAULT 'pending'
        CONSTRAINT player_model_reviews_status CHECK (status IN ('pending', 'approved', 'returned', 'withdrawn')),
    reviewer_id text REFERENCES net.users (id) ON DELETE SET NULL,
    reply text NOT NULL DEFAULT '' CONSTRAINT player_model_reviews_reply CHECK (char_length(reply) <= 500),
    created_at timestamptz NOT NULL DEFAULT now(),
    decided_at timestamptz,
    CONSTRAINT player_model_reviews_decided CHECK ((status = 'pending') = (decided_at IS NULL))
);
-- One request at a time for a model.
CREATE UNIQUE INDEX IF NOT EXISTS player_model_reviews_pending ON net.player_model_reviews (model_hash) WHERE status = 'pending';
CREATE INDEX IF NOT EXISTS player_model_reviews_queue ON net.player_model_reviews (status, created_at, id);
CREATE INDEX IF NOT EXISTS player_model_reviews_model ON net.player_model_reviews (model_hash, created_at DESC);

COMMENT ON TABLE net.player_model_reviews IS 'A creator''s request that the title managers make their model public. One pending request per model. Its notices are among net.title_notices.';
COMMENT ON COLUMN net.player_model_reviews.request IS 'What the creator tells the managers: where the model comes from, and that it may be given to others.';

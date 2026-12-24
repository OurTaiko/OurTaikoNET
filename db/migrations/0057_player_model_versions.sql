-- A player model (0054_player_models) can be given another file, and the files it had stay: each
-- is a version of it, kept in the store and here, and may still be chosen. Whoever uses a version
-- keeps it when a newer one comes, until they choose another themselves.
--
-- A model is now two things. net.player_models is what stays the same: its ID (hash, the SHA-256
-- of the file it was added with), who made it, what it is called. net.player_model_versions has a
-- row for every file, the first one too, by the SHA-256 of that file, and it is one of these that
-- a player chooses (users.player_model).
--
-- The creator of a private model adds a version at once. A public one changes by a review: the
-- new file waits with the request (net.player_model_reviews, kind update) and becomes a version
-- when a title manager approves it. A title manager adds one to any model at once.

ALTER TABLE net.player_models
    ADD COLUMN IF NOT EXISTS version integer NOT NULL DEFAULT 1
        CONSTRAINT player_models_version CHECK (version > 0);
COMMENT ON COLUMN net.player_models.hash IS 'The model''s ID: the SHA-256 of the file it was added with, its first version.';
COMMENT ON COLUMN net.player_models.size IS 'The size of its first version.';
COMMENT ON COLUMN net.player_models.version IS 'The number of its newest version (net.player_model_versions).';

CREATE TABLE IF NOT EXISTS net.player_model_versions (
    hash text PRIMARY KEY CONSTRAINT player_model_versions_hash CHECK (hash ~ '^[0-9a-f]{64}$'),
    model_hash text NOT NULL REFERENCES net.player_models (hash) ON DELETE CASCADE,
    number integer NOT NULL CONSTRAINT player_model_versions_number CHECK (number > 0),
    size bigint NOT NULL CONSTRAINT player_model_versions_size CHECK (size > 0),
    visibility text NOT NULL
        CONSTRAINT player_model_versions_visibility CHECK (visibility IN ('private', 'public')),
    note text NOT NULL DEFAULT '' CONSTRAINT player_model_versions_note CHECK (char_length(note) <= 500),
    uploader_id text NOT NULL REFERENCES net.users (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT player_model_versions_model UNIQUE (model_hash, number)
);
COMMENT ON TABLE net.player_model_versions IS 'Every file a player model has had, the newest too. The file is player-models/<hash>.glb under the distribution root and stays there until the model is deleted.';
COMMENT ON COLUMN net.player_model_versions.hash IS 'SHA-256 of the file: the version''s ID and its file''s name.';
COMMENT ON COLUMN net.player_model_versions.model_hash IS 'The model, by its ID.';
COMMENT ON COLUMN net.player_model_versions.visibility IS 'public: anyone may use it. A version that was replaced before its model was made public was never reviewed and stays private.';
COMMENT ON COLUMN net.player_model_versions.note IS 'What whoever uploaded it says is new; empty for the first.';
COMMENT ON COLUMN net.player_model_versions.uploader_id IS 'The model''s creator, or the manager who updated it.';

-- A model has its first version from the moment it is added, and its newest version is public
-- once the model is. This holds for the release before this one too, which knows no versions and
-- still answers while this change is made.
CREATE OR REPLACE FUNCTION net.player_model_version() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO net.player_model_versions (hash, model_hash, number, size, visibility, uploader_id, created_at)
        VALUES (NEW.hash, NEW.hash, NEW.version, NEW.size, NEW.visibility, NEW.creator_id, NEW.created_at);
    ELSE
        UPDATE net.player_model_versions SET visibility = NEW.visibility
        WHERE model_hash = NEW.hash AND number = NEW.version;
    END IF;
    RETURN NULL;
END $$;
CREATE OR REPLACE TRIGGER player_models_version AFTER INSERT OR UPDATE OF visibility ON net.player_models
    FOR EACH ROW EXECUTE FUNCTION net.player_model_version();

INSERT INTO net.player_model_versions (hash, model_hash, number, size, visibility, uploader_id, created_at)
SELECT hash, hash, version, size, visibility, creator_id, created_at FROM net.player_models
ON CONFLICT DO NOTHING;

-- Who strikes in a player's plays is a version of a model.
ALTER TABLE net.users DROP CONSTRAINT IF EXISTS users_player_model;
ALTER TABLE net.users ADD CONSTRAINT users_player_model
    FOREIGN KEY (player_model) REFERENCES net.player_model_versions (hash) ON DELETE SET NULL;
COMMENT ON COLUMN net.users.player_model IS 'Who strikes the drum in the player''s recorded plays: a version of a model (net.player_model_versions), their own or a public one. A newer version does not take its place. Null: the person who comes with the player.';

-- What a request asks: that a private model be made public as it is (publish), or that a public
-- one be given another file (update).
ALTER TABLE net.player_model_reviews
    ADD COLUMN IF NOT EXISTS kind text NOT NULL DEFAULT 'publish'
        CONSTRAINT player_model_reviews_kind CHECK (kind IN ('publish', 'update')),
    ADD COLUMN IF NOT EXISTS file_hash text
        CONSTRAINT player_model_reviews_file_hash CHECK (file_hash ~ '^[0-9a-f]{64}$'),
    ADD COLUMN IF NOT EXISTS file_size bigint
        CONSTRAINT player_model_reviews_file_size CHECK (file_size > 0);
ALTER TABLE net.player_model_reviews DROP CONSTRAINT IF EXISTS player_model_reviews_file;
ALTER TABLE net.player_model_reviews ADD CONSTRAINT player_model_reviews_file
    CHECK ((kind = 'update') = (file_hash IS NOT NULL) AND (kind = 'update') = (file_size IS NOT NULL));
-- A file waits for one review at a time.
CREATE UNIQUE INDEX IF NOT EXISTS player_model_reviews_file_pending ON net.player_model_reviews (file_hash) WHERE status = 'pending';

COMMENT ON TABLE net.player_model_reviews IS 'A creator''s request that the title managers make their model public, or give their public model another file. One pending request per model. Its notices are among net.title_notices.';
COMMENT ON COLUMN net.player_model_reviews.file_hash IS 'SHA-256 of the file an update asks for. It is in the store while the request is pending, and as a version once it is approved; that of a request returned or withdrawn is deleted.';
COMMENT ON COLUMN net.player_model_reviews.request IS 'What the creator tells the managers: where the model comes from and that it may be given to others, or what is new in an update, which becomes the version''s note.';

-- The lists of player models (0054_player_models) show a picture of each. A model is a 3D file of
-- up to 8 MB, too much to fetch for every card of a page, and this server cannot draw one. So the
-- browser that uploads a file draws its picture, with the same code that plays it, and sends the
-- two together. The files there are already have none until they are given one by hand.
--
-- A picture is of one file, so every version has its own, and one that waits for a review too.

ALTER TABLE net.player_model_versions
    ADD COLUMN IF NOT EXISTS thumbnail text
        CONSTRAINT player_model_versions_thumbnail CHECK (thumbnail ~ '^[0-9a-f]{64}-[0-9a-f]{16}\.webp$');
ALTER TABLE net.player_model_reviews
    ADD COLUMN IF NOT EXISTS thumbnail text
        CONSTRAINT player_model_reviews_thumbnail CHECK (thumbnail ~ '^[0-9a-f]{64}-[0-9a-f]{16}\.webp$'),
    DROP CONSTRAINT IF EXISTS player_model_reviews_thumbnail_file,
    ADD CONSTRAINT player_model_reviews_thumbnail_file CHECK (thumbnail IS NULL OR kind = 'update');

COMMENT ON COLUMN net.player_model_versions.thumbnail IS 'The file of its picture, player-models/<thumbnail> under the distribution root: the hash of the model''s file, then the first 16 digits of the picture''s own SHA-256, so that another picture has another address. NULL: none was drawn yet.';
COMMENT ON COLUMN net.player_model_reviews.thumbnail IS 'The picture of the file an update asks for, as in net.player_model_versions. The version has it too once the request is approved.';

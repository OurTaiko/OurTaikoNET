-- The story scenes a player has watched in the game (internal/story). Which stories exist is
-- not in the database: they ship with the server, and an id here that the server no longer
-- carries is simply not asked about. user_id is the account center's id; a player who has
-- only ever opened the story mode need not be in net.users.
CREATE TABLE IF NOT EXISTS net.story_seen (
    user_id text NOT NULL,
    story_id text NOT NULL,
    seen_at timestamp with time zone NOT NULL DEFAULT now(),
    CONSTRAINT story_seen_pkey PRIMARY KEY (user_id, story_id),
    CONSTRAINT story_seen_story_id CHECK (story_id ~ '^[a-z0-9_]{1,64}$')
);

COMMENT ON TABLE net.story_seen IS 'Story scenes each player has watched to the end in the game.';

-- When each player was last seen at the game or the website (package presence). Whether a player
-- is there now, and what they are doing, lives in the site's memory and is not kept: it is of
-- the moment. This is what is left of it afterwards, written when a player leaves and every few
-- minutes while they stay, so that their page can say "last seen three hours ago". Nothing is
-- written of a player who shows their presence to nobody (game_settings, presenceVisibility).
--
-- Like the other tables about players here (follows, user_titles), the IDs are the account
-- center's and are not tied to net.users, which holds only players the site has seen.
CREATE TABLE IF NOT EXISTS net.player_presence (
    user_id text PRIMARY KEY,
    last_seen_at timestamptz NOT NULL,
    last_client text NOT NULL CONSTRAINT player_presence_client CHECK (last_client IN ('game', 'web'))
);

COMMENT ON TABLE net.player_presence IS 'When each player was last seen at the game or the website (package presence).';
COMMENT ON COLUMN net.player_presence.last_seen_at IS 'The latest moment the player was known to be there: a report of theirs, or their leaving.';
COMMENT ON COLUMN net.player_presence.last_client IS 'Where they were then: game or web.';

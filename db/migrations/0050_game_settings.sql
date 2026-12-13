-- A player's own settings for the game (OurTaikoPlay), kept on their account so that they follow
-- them to any device (internal/gamesettings). The game reads them and lets each one stand in
-- for the device's default; the website is where a player changes them. settings holds only
-- what the player has set: a setting that is not there follows the device.
CREATE TABLE IF NOT EXISTS net.game_settings (
    user_id text PRIMARY KEY REFERENCES net.users (id) ON DELETE CASCADE,
    settings jsonb NOT NULL DEFAULT '{}' CONSTRAINT game_settings_object CHECK (jsonb_typeof(settings) = 'object'),
    updated_at timestamptz NOT NULL DEFAULT now()
);

COMMENT ON TABLE net.game_settings IS 'Each player''s own settings for the game, where they have set any (package gamesettings).';
COMMENT ON COLUMN net.game_settings.settings IS 'The settings the player has set, as package gamesettings'' Settings writes them; one left out follows the device.';
COMMENT ON COLUMN net.game_settings.updated_at IS 'When the player last changed a setting.';

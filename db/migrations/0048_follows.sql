-- Players follow one another, chart makers above all: a follower is told when someone they
-- follow publishes a chart (each source's notifications, kind followed_chart) and can list the
-- charts of those they follow (the chart list's following filter).
--
-- Like the other tables about players here (user_titles, user_dans), the IDs are the account
-- center's and are not tied to net.users, which holds only players the site has seen.

CREATE TABLE IF NOT EXISTS net.follows (
    follower_id text NOT NULL,
    followee_id text NOT NULL,
    created_at timestamp with time zone NOT NULL DEFAULT now(),
    PRIMARY KEY (follower_id, followee_id),
    CONSTRAINT follows_not_self CHECK (follower_id <> followee_id)
);
COMMENT ON TABLE net.follows IS 'Who follows whom: follower_id is told of what followee_id publishes.';

-- A player's followers, for counting them and for telling them.
CREATE INDEX IF NOT EXISTS follows_followee ON net.follows (followee_id);

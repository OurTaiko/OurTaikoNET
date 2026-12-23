-- Two players on one machine: which two scores are of one play.
--
-- Each player's score is still their own, sent under their own account; the game gives both the
-- same match_id, a name it makes up for that one play, and each its seat. The two scores are the
-- whole of a match (it has nothing of its own to keep), so it is two columns of a score and not
-- a table. A score of a match whose other score has not arrived, or is gone, keeps its own two.
--
-- match_id is what lets a score join a match: no answer of the API and no log gives it, so that
-- nobody can put a score of theirs beside a stranger's. Both columns NULL: the score is of no
-- known match, as every score from before this and every one of a game that does not say.
--
-- What two scores of a match must have in common (one song, two players) is checked by the
-- server as it links them (internal/songs/httpapi, linkMatch), under a lock of the match; the
-- index keeps each seat to one score whoever writes. The release before this one neither reads
-- nor writes the columns.

ALTER TABLE net.scores
    ADD COLUMN IF NOT EXISTS match_id text
        CONSTRAINT scores_match_id_check CHECK (match_id ~ '^[0-9a-f]{32}$'),
    ADD COLUMN IF NOT EXISTS match_seat smallint
        CONSTRAINT scores_match_seat_check CHECK (match_seat IN (1, 2));
ALTER TABLE net.scores
    DROP CONSTRAINT IF EXISTS scores_match_whole,
    ADD CONSTRAINT scores_match_whole CHECK ((match_id IS NULL) = (match_seat IS NULL));
-- source is what the table is partitioned by: a unique index of all of it has to name it.
CREATE UNIQUE INDEX IF NOT EXISTS scores_match ON net.scores (source, match_id, match_seat) WHERE match_id IS NOT NULL;

COMMENT ON COLUMN net.scores.match_id IS 'The two-player play on one machine the score is of: the same on both players'' scores, made up by the game. Never given out. NULL for a score of no known match.';
COMMENT ON COLUMN net.scores.match_seat IS 'The player''s seat in that play: 1 (1P) or 2 (2P). NULL with match_id.';

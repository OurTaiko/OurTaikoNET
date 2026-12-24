-- Two players on two machines: whether the play match_id names was of one machine or of two.
--
-- What differs is how a recording of it is shown (on two machines nothing is played jointly) and
-- what the site calls it. The two scores of a match are of the same kind; that is checked as they
-- are linked (internal/songs/httpapi, linkMatch), like the rest of what they have in common.
--
-- false with no match, too, and not NULL as match_id and match_seat are: the release before this
-- one still answers while this change is made, and links the plays of one machine without naming
-- the column. Those must be kept, and as what they are. The matches from before are all of one
-- machine, so the default is right for them as well.

ALTER TABLE net.scores
    ADD COLUMN IF NOT EXISTS match_remote boolean NOT NULL DEFAULT false;
ALTER TABLE net.scores
    DROP CONSTRAINT IF EXISTS scores_match_remote_check,
    ADD CONSTRAINT scores_match_remote_check CHECK (NOT match_remote OR match_id IS NOT NULL);

COMMENT ON COLUMN net.scores.match_id IS 'The two-player play the score is of: the same on both players'' scores, made up for that one play. Never given out. NULL for a score of no known match.';
COMMENT ON COLUMN net.scores.match_remote IS 'The match was played on two machines; false for one on one machine, and for a score of no match.';

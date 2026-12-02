-- Comments, charts and courses are ranked by their upvotes alone: a 何意味 is no bad mark. What
-- weighed it against the upvotes is gone from the program since the release before this one.
DROP FUNCTION IF EXISTS fanmade.comment_confidence(integer, integer);
DROP FUNCTION IF EXISTS fanmade.comment_controversy(integer, integer);
DROP FUNCTION IF EXISTS official.comment_confidence(integer, integer);
DROP FUNCTION IF EXISTS official.comment_controversy(integer, integer);
DROP FUNCTION IF EXISTS net.comment_confidence(integer, integer);
DROP FUNCTION IF EXISTS net.comment_controversy(integer, integer);

DROP INDEX IF EXISTS fanmade.chart_stats_score;
DROP INDEX IF EXISTS fanmade.dan_courses_score;
DROP INDEX IF EXISTS official.chart_stats_score;
DROP INDEX IF EXISTS official.dan_courses_score;

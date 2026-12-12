-- A deleted chart stays in the database: deleting sets charts.status to 'deleted' and leaves the
-- chart's files, scores, comments, votes and the rest as they are, so that it can be brought back
-- by setting the status to 'published' again (README, "Deleting a chart").
--
-- It no longer holds its Nijiiro ID, which another chart may take. Bringing a chart back whose ID
-- was taken meanwhile is refused by the index until its nijiiro_id is cleared.

DROP INDEX IF EXISTS fanmade.charts_nijiiro_id;
CREATE UNIQUE INDEX charts_nijiiro_id ON fanmade.charts (nijiiro_id) WHERE nijiiro_id IS NOT NULL AND status <> 'deleted';
DROP INDEX IF EXISTS official.charts_nijiiro_id;
CREATE UNIQUE INDEX charts_nijiiro_id ON official.charts (nijiiro_id) WHERE nijiiro_id IS NOT NULL AND status <> 'deleted';

COMMENT ON COLUMN fanmade.charts.status IS 'published: on show. deleted: deleted by an owner or manager; kept whole, shown nowhere. hidden: withdrawn from show.';
COMMENT ON COLUMN official.charts.status IS 'published: on show. deleted: deleted by an owner or manager; kept whole, shown nowhere. hidden: withdrawn from show.';

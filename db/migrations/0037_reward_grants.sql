-- What the managers give by hand becomes something they can look back at.
--
-- A manager's grant was one award of the service admin for one player and one item: nothing
-- said which awards were one act, so a grant to many players could only be a migration (0036),
-- and what was given could neither be listed nor taken back as a whole. Now:
--
--   reward_grants   one row per act of giving: who gave, what (titles and parts of the 3D Don,
--                   several at once), to whom (the players named, every player there was, the
--                   holders of an item, or the players who met a condition then), a note for the
--                   managers, whether the players are told, and when it was taken back.
--   awards.grant_id the grant an award of the service admin is part of: one award per player
--                   and item given. A player who held an item already got no award for it.
--
-- A grant with notify off gives without telling: the two functions that make a reward of a
-- title or a part given (0010, 0011, last written in 0029 and 0011) leave it out.
--
-- The awards the managers gave before become grants: migration 0036's are one grant to every
-- player, each other one a grant of its own.
CREATE TABLE IF NOT EXISTS net.reward_grants (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    note text NOT NULL DEFAULT '' CONSTRAINT reward_grants_note CHECK (char_length(note) <= 200),
    audience text NOT NULL CONSTRAINT reward_grants_audience CHECK (audience IN ('players', 'everyone', 'holders', 'condition')),
    audience_detail jsonb NOT NULL DEFAULT '{}' CONSTRAINT reward_grants_audience_detail CHECK (jsonb_typeof(audience_detail) = 'object'),
    items jsonb NOT NULL CONSTRAINT reward_grants_items CHECK (jsonb_typeof(items) = 'array' AND jsonb_array_length(items) BETWEEN 1 AND 20),
    given jsonb NOT NULL CONSTRAINT reward_grants_given CHECK (jsonb_typeof(given) = 'array'),
    players integer NOT NULL CONSTRAINT reward_grants_players CHECK (players >= 0),
    notify boolean NOT NULL DEFAULT true,
    revoked_at timestamptz,
    revoked_by text,
    CONSTRAINT reward_grants_given_each CHECK (jsonb_array_length(given) = jsonb_array_length(items)),
    CONSTRAINT reward_grants_revoked CHECK ((revoked_at IS NULL) = (revoked_by IS NULL))
);

COMMENT ON TABLE net.reward_grants IS 'One act of a manager giving items to players (package grants). Its awards (awards.grant_id) say who got what; taking it back removes what those awards gave and keeps the row.';
COMMENT ON COLUMN net.reward_grants.created_by IS 'The manager''s user ID, or the name of the migration that gave.';
COMMENT ON COLUMN net.reward_grants.audience IS 'Whom it was for: players (named one by one), everyone (every player there was), holders (of the item in audience_detail), condition (those who met the rule conditions in audience_detail then).';
COMMENT ON COLUMN net.reward_grants.items IS 'What was given, in order: {kind: title, titleId} or {kind: don_item, part, id}.';
COMMENT ON COLUMN net.reward_grants.given IS 'How many players got each of items, in the same order. A player who held one already is not counted.';
COMMENT ON COLUMN net.reward_grants.players IS 'How many players the audience was when it was given.';
COMMENT ON COLUMN net.reward_grants.notify IS 'False: the players are not told (no reward is made of what it gives).';

CREATE INDEX IF NOT EXISTS reward_grants_newest ON net.reward_grants (created_at DESC, id DESC);

ALTER TABLE net.awards ADD COLUMN IF NOT EXISTS grant_id bigint REFERENCES net.reward_grants (id) ON DELETE SET NULL;
COMMENT ON COLUMN net.awards.grant_id IS 'The managers'' grant this award is part of (reward_grants); none for what services and rules gave.';
CREATE INDEX IF NOT EXISTS awards_grant ON net.awards (grant_id) WHERE grant_id IS NOT NULL;

-- A title or a part given in a grant that does not tell makes no reward.
CREATE OR REPLACE FUNCTION net.reward_title() RETURNS trigger LANGUAGE plpgsql SET search_path = net AS $$
BEGIN
  INSERT INTO rewards(user_id, kind, data)
  SELECT NEW.user_id, 'title', jsonb_build_object(
    'title', jsonb_build_object('id', t.id, 'name', t.name, 'nameTranslations', t.name_translations,
      'description', t.description, 'obtain', t.obtain, 'style', t.style,
      'visibility', t.visibility, 'ownerId', t.owner_id,
      'layers', jsonb_build_object(
      'band', (SELECT 'band/' || name FROM net.title_items WHERE id = t.band_id),
      'effect', (SELECT 'effect/' || name FROM net.title_items WHERE id = t.effect_id),
      'icon', (SELECT 'icon/' || name FROM net.title_items WHERE id = t.icon_id),
      'effectOverflow', t.effect_overflow,
      'hashes', jsonb_build_object(
        'band', (SELECT hash FROM net.title_items WHERE id = t.band_id),
        'effect', (SELECT hash FROM net.title_items WHERE id = t.effect_id),
        'icon', (SELECT hash FROM net.title_items WHERE id = t.icon_id)))),
    'service', a.service, 'courseTitle', a.course_title)
  FROM titles t LEFT JOIN awards a ON a.id = NEW.award_id
  WHERE t.id = NEW.title_id AND t.owner_id IS DISTINCT FROM NEW.user_id
    AND NOT EXISTS (SELECT 1 FROM reward_grants g WHERE g.id = a.grant_id AND NOT g.notify);
  RETURN NULL;
END $$;

CREATE OR REPLACE FUNCTION net.reward_don_item() RETURNS trigger LANGUAGE plpgsql SET search_path = net AS $$
BEGIN
  -- Given because it was worn when locked: nothing new to tell.
  IF NEW.award_id IS NULL THEN
    RETURN NULL;
  END IF;
  INSERT INTO rewards(user_id, kind, data)
  SELECT NEW.user_id, 'don_item', jsonb_build_object('part', NEW.part, 'itemId', NEW.item_id,
    'service', a.service, 'courseTitle', a.course_title)
  FROM awards a WHERE a.id = NEW.award_id
    AND NOT EXISTS (SELECT 1 FROM reward_grants g WHERE g.id = a.grant_id AND NOT g.notify);
  RETURN NULL;
END $$;

-- What the managers gave before, as grants.
DO $$
DECLARE
  g bigint;
  a record;
  n integer;
BEGIN
  SELECT count(*) INTO n FROM net.awards WHERE service = 'admin' AND grant_id IS NULL AND request_key LIKE 'migration-0036:%';
  IF n > 0 THEN
    INSERT INTO net.reward_grants (created_by, created_at, audience, items, given, players)
    SELECT 'migration 0036', min(created_at), 'everyone',
           '[{"kind":"don_item","part":"puchi","id":10000}]', jsonb_build_array(n),
           (SELECT count(*) FROM net.users WHERE id <> '00000000000000000000000000000000')
    FROM net.awards WHERE service = 'admin' AND grant_id IS NULL AND request_key LIKE 'migration-0036:%'
    RETURNING id INTO g;
    UPDATE net.awards SET grant_id = g WHERE service = 'admin' AND grant_id IS NULL AND request_key LIKE 'migration-0036:%';
  END IF;

  FOR a IN
    SELECT w.id, w.created_at, COALESCE(w.granted ->> 'by', '') AS giver,
           COALESCE((SELECT jsonb_agg(jsonb_build_object('kind', 'title', 'titleId', t)) FROM jsonb_array_elements_text(
               CASE WHEN jsonb_typeof(w.granted -> 'titles') = 'array' THEN w.granted -> 'titles' ELSE '[]' END) t), '[]')
           || COALESCE((SELECT jsonb_agg(jsonb_build_object('kind', 'don_item', 'part', d ->> 'part', 'id', (d ->> 'id')::integer)) FROM jsonb_array_elements(
               CASE WHEN jsonb_typeof(w.granted -> 'donItems') = 'array' THEN w.granted -> 'donItems' ELSE '[]' END) d), '[]') AS items
    FROM net.awards w WHERE w.service = 'admin' AND w.grant_id IS NULL ORDER BY w.id
  LOOP
    CONTINUE WHEN jsonb_array_length(a.items) = 0;
    INSERT INTO net.reward_grants (created_by, created_at, audience, items, given, players)
    SELECT a.giver, a.created_at, 'players', a.items,
           (SELECT jsonb_agg(1) FROM jsonb_array_elements(a.items)), 1
    RETURNING id INTO g;
    UPDATE net.awards SET grant_id = g WHERE id = a.id;
  END LOOP;
END $$;

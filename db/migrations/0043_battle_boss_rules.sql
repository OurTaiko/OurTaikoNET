-- A rule may give an item for beating a boss in the game's 演奏バトル (internal/rewards/rules):
-- a battle_boss rule names a series (as net.battle_progress does) and a stage, and a player whose
-- save in that series has the stage's bit in its mask of bosses beaten (state.beaten, bit n is
-- stage n's) meets it. The server learns of a beaten boss when the game saves (package battle),
-- and judges the series' rules then.
--
-- A reward also says what earned it, when a rule gave it: data.earned is the award's granted
-- without the items (titles, donItems), as {rule, kind, …} with what the kind names (a
-- battle_boss rule's series and stage). A reward that no rule gave has no earned.

ALTER TABLE net.reward_rules
    ADD COLUMN IF NOT EXISTS series text,
    ADD COLUMN IF NOT EXISTS stage integer;
ALTER TABLE net.reward_rules
    DROP CONSTRAINT IF EXISTS reward_rules_kind_check,
    ADD CONSTRAINT reward_rules_kind_check CHECK (kind IN ('chart_clear', 'category_clear', 'dan_clear', 'site_login', 'game_login', 'charts_uploaded', 'battle_boss')),
    DROP CONSTRAINT IF EXISTS reward_rules_shape,
    ADD CONSTRAINT reward_rules_shape CHECK (CASE kind
        WHEN 'chart_clear' THEN source IS NOT NULL AND chart_id IS NOT NULL AND dan_id IS NULL AND category_flag IS NULL AND clear IS NOT NULL AND clear <= 3 AND count IS NULL AND series IS NULL AND stage IS NULL
        WHEN 'category_clear' THEN source IS NOT NULL AND chart_id IS NULL AND dan_id IS NULL AND category_flag IS NOT NULL AND clear IS NOT NULL AND clear <= 3 AND series IS NULL AND stage IS NULL
        WHEN 'dan_clear' THEN source IS NOT NULL AND chart_id IS NULL AND dan_id IS NOT NULL AND category_flag IS NULL AND course IS NULL AND clear IS NOT NULL AND count IS NULL AND series IS NULL AND stage IS NULL
        WHEN 'charts_uploaded' THEN source IS NULL AND chart_id IS NULL AND dan_id IS NULL AND category_flag IS NULL AND course IS NULL AND clear IS NULL AND count IS NOT NULL AND series IS NULL AND stage IS NULL
        WHEN 'battle_boss' THEN source IS NULL AND chart_id IS NULL AND dan_id IS NULL AND category_flag IS NULL AND course IS NULL AND clear IS NULL AND count IS NULL
            AND series IS NOT NULL AND series ~ '^[a-z0-9_]{1,32}$' AND stage IS NOT NULL AND stage BETWEEN 1 AND 99
        ELSE source IS NULL AND chart_id IS NULL AND dan_id IS NULL AND category_flag IS NULL AND course IS NULL AND clear IS NULL AND count IS NULL AND series IS NULL AND stage IS NULL
    END);
DROP INDEX IF EXISTS net.reward_rules_once;
CREATE UNIQUE INDEX reward_rules_once ON net.reward_rules
    (item, title_id, don_part, don_item, kind, source, chart_id, dan_id, category_flag, course, clear, count, series, stage) NULLS NOT DISTINCT;
CREATE INDEX IF NOT EXISTS reward_rules_series ON net.reward_rules (series) WHERE series IS NOT NULL;
COMMENT ON COLUMN net.reward_rules.series IS 'The 演奏バトル series of a battle_boss rule, as net.battle_progress names it.';
COMMENT ON COLUMN net.reward_rules.stage IS 'The stage of a battle_boss rule, 1–99: met by a save in the series whose state.beaten has bit stage set.';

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
    || CASE WHEN a.service = 'rule' THEN jsonb_build_object('earned', a.granted - 'titles' - 'donItems') ELSE '{}' END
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
    || CASE WHEN a.service = 'rule' THEN jsonb_build_object('earned', a.granted - 'titles' - 'donItems') ELSE '{}' END
  FROM awards a WHERE a.id = NEW.award_id
    AND NOT EXISTS (SELECT 1 FROM reward_grants g WHERE g.id = a.grant_id AND NOT g.notify);
  RETURN NULL;
END $$;

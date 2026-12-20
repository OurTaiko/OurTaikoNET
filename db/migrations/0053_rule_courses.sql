-- A chart or category rule names the courses that count, one by one (internal/rewards/rules).
-- Until now a rule named the lowest course that counted (course), so one could not ask for Oni
-- without also taking Edit. course_flags is the set: bit n is the nth course from the lowest
-- (1 Easy, 2 Normal, 4 Hard, 8 Oni, 16 Edit). No set (null) is any course; a rule never names
-- all five, which is the same.
--
-- The rules made before keep their meaning: "Oni or higher" becomes Oni and Edit, "Easy or
-- higher" any course. So do the conditions earlier grants keep to be asked again
-- (reward_grants.audience_detail), whose "course" becomes the list "courses".
--
-- Two rules that now say the same (one for any course, one for Easy or higher) are one rule
-- (reward_rules_once): the older is kept, and what the other gave stays given.
--
-- The column course goes. The earlier changes of this table name it (0025, 0028, 0043), so they
-- no longer apply over this one as it is: a database said to be behind them is first given the
-- column back, as it had it then, and this change takes it away again.

ALTER TABLE net.reward_rules
    ADD COLUMN IF NOT EXISTS course_flags integer CONSTRAINT reward_rules_course_flags CHECK (course_flags BETWEEN 1 AND 30);

-- The index and the shape that go by course are made again below, by course_flags.
DROP INDEX IF EXISTS net.reward_rules_once;
ALTER TABLE net.reward_rules
    DROP CONSTRAINT IF EXISTS reward_rules_shape;

-- Applied again over itself, there is no course to read.
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM information_schema.columns
             WHERE table_schema = 'net' AND table_name = 'reward_rules' AND column_name = 'course') THEN
    UPDATE net.reward_rules
    SET course_flags = NULLIF(31 & ~((1 << (array_position(ARRAY['Easy', 'Normal', 'Hard', 'Oni', 'Edit'], course) - 1)) - 1), 31)
    WHERE course IS NOT NULL;
  END IF;
END $$;
ALTER TABLE net.reward_rules
    DROP COLUMN IF EXISTS course;

DELETE FROM net.reward_rules r USING net.reward_rules k
WHERE k.id < r.id
  AND (k.item, k.title_id, k.don_part, k.don_item, k.kind, k.source, k.chart_id, k.dan_id, k.category_flag, k.course_flags, k.clear, k.count, k.series, k.stage)
      IS NOT DISTINCT FROM
      (r.item, r.title_id, r.don_part, r.don_item, r.kind, r.source, r.chart_id, r.dan_id, r.category_flag, r.course_flags, r.clear, r.count, r.series, r.stage);

ALTER TABLE net.reward_rules
    ADD CONSTRAINT reward_rules_shape CHECK (CASE kind
        WHEN 'chart_clear' THEN source IS NOT NULL AND chart_id IS NOT NULL AND dan_id IS NULL AND category_flag IS NULL AND clear IS NOT NULL AND clear <= 3 AND count IS NULL AND series IS NULL AND stage IS NULL
        WHEN 'category_clear' THEN source IS NOT NULL AND chart_id IS NULL AND dan_id IS NULL AND category_flag IS NOT NULL AND clear IS NOT NULL AND clear <= 3 AND series IS NULL AND stage IS NULL
        WHEN 'dan_clear' THEN source IS NOT NULL AND chart_id IS NULL AND dan_id IS NOT NULL AND category_flag IS NULL AND course_flags IS NULL AND clear IS NOT NULL AND count IS NULL AND series IS NULL AND stage IS NULL
        WHEN 'charts_uploaded' THEN source IS NULL AND chart_id IS NULL AND dan_id IS NULL AND category_flag IS NULL AND course_flags IS NULL AND clear IS NULL AND count IS NOT NULL AND series IS NULL AND stage IS NULL
        WHEN 'battle_boss' THEN source IS NULL AND chart_id IS NULL AND dan_id IS NULL AND category_flag IS NULL AND course_flags IS NULL AND clear IS NULL AND count IS NULL
            AND series IS NOT NULL AND series ~ '^[a-z0-9_]{1,32}$' AND stage IS NOT NULL AND stage BETWEEN 1 AND 99
        ELSE source IS NULL AND chart_id IS NULL AND dan_id IS NULL AND category_flag IS NULL AND course_flags IS NULL AND clear IS NULL AND count IS NULL AND series IS NULL AND stage IS NULL
    END);
CREATE UNIQUE INDEX reward_rules_once ON net.reward_rules
    (item, title_id, don_part, don_item, kind, source, chart_id, dan_id, category_flag, course_flags, clear, count, series, stage) NULLS NOT DISTINCT;
COMMENT ON COLUMN net.reward_rules.course_flags IS 'The courses that count for a chart_clear or category_clear rule: bit n is the nth of Easy, Normal, Hard, Oni, Edit (1, 2, 4, 8, 16). Null: any course; never all five.';

UPDATE net.reward_grants g
SET audience_detail = jsonb_set(g.audience_detail #- '{condition,course}', '{condition,courses}',
    CASE WHEN c.place > 1 THEN to_jsonb((ARRAY['Easy', 'Normal', 'Hard', 'Oni', 'Edit'])[c.place:5]) ELSE '[]'::jsonb END)
FROM (SELECT id, array_position(ARRAY['Easy', 'Normal', 'Hard', 'Oni', 'Edit'], audience_detail #>> '{condition,course}') AS place
      FROM net.reward_grants) c
WHERE c.id = g.id AND g.audience_detail -> 'condition' ? 'course';

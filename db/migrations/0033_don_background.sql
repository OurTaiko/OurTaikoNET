-- The background a player's 3D Don stands in: a still model from the bucket's
-- 3dchara/background/<id>.glb, in the Don's own space, with any costume. 0: none. Like the other
-- numbers it is the catalog's, checked when it is chosen. And `background` joins the parts that
-- can be locked, owned and given by a rule: the three checks that list the parts (made unnamed
-- in 0009 and 0011, so found here by the column they are on) are made again with it.
ALTER TABLE net.don_looks ADD COLUMN IF NOT EXISTS background_id integer NOT NULL DEFAULT 0 CHECK (background_id >= 0);

COMMENT ON COLUMN net.don_looks.background_id IS 'Background (3dchara/background/<id>.glb); 0: none.';

DO $$
DECLARE
  t record;
  c record;
BEGIN
  FOR t IN SELECT * FROM (VALUES ('net.reward_rules', 'don_part'), ('net.don_item_locks', 'part'), ('net.user_don_items', 'part')) AS v(tbl, col) LOOP
    FOR c IN SELECT k.conname FROM pg_constraint k
             JOIN pg_attribute a ON a.attrelid = k.conrelid AND a.attnum = ANY (k.conkey)
             WHERE k.conrelid = t.tbl::regclass AND k.contype = 'c' AND cardinality(k.conkey) = 1 AND a.attname = t.col
               AND pg_get_constraintdef(k.oid) LIKE '%''paint''%' LOOP
      EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I', t.tbl, c.conname);
    END LOOP;
    EXECUTE format('ALTER TABLE %s ADD CONSTRAINT %I CHECK (%I IN (''cos'', ''head'', ''body'', ''puchi'', ''paint'', ''background''))',
      t.tbl, split_part(t.tbl, '.', 2) || '_' || t.col || '_parts', t.col);
  END LOOP;
END $$;

-- The puchichara Wiš'adel (puchi 10000) becomes a part that must be owned, and every player
-- there is when this runs is given it: afterwards it is for those players, and for whoever an
-- administrator or a rule gives it to.
--
-- Done as the site does it (internal/donitems), in that order, so nobody loses the one they wear:
--   1. Lock: whoever wears it now owns it, with nothing to tell them (no award).
--   2. Give: every other player is given it as an administrator's grant is: an award of the
--      service admin, from which the reward they are shown follows (0011). The award's key is
--      the player's, so running this again gives nothing twice. `by` names this migration where a
--      grant made in the site names the administrator.
-- The built-in account (all zeros) owns the official charts and is no player.
WITH locked AS (
    INSERT INTO net.don_item_locks (part, item_id) VALUES ('puchi', 10000)
    ON CONFLICT DO NOTHING RETURNING 1
)
INSERT INTO net.user_don_items (user_id, part, item_id)
SELECT l.user_id, 'puchi', 10000 FROM net.don_looks l
WHERE l.puchi_id = 10000 AND EXISTS (SELECT 1 FROM locked)
ON CONFLICT DO NOTHING;

WITH given AS (
    INSERT INTO net.awards (service, request_key, user_id, granted)
    SELECT 'admin', 'migration-0036:' || u.id, u.id,
           '{"by":"migration 0036","donItems":[{"part":"puchi","id":10000}]}'::jsonb
    FROM net.users u
    WHERE u.id <> '00000000000000000000000000000000'
      AND NOT EXISTS (SELECT 1 FROM net.user_don_items o
                      WHERE o.user_id = u.id AND o.part = 'puchi' AND o.item_id = 10000)
    ON CONFLICT (service, request_key) DO NOTHING
    RETURNING id, user_id
)
INSERT INTO net.user_don_items (user_id, part, item_id, award_id)
SELECT user_id, 'puchi', 10000, id FROM given
ON CONFLICT DO NOTHING;

-- The first background of the 3D Don: the Maogu flagship store's door (猫鼓旗舰店), background 1,
-- and locked from its first moment, so only those it is given to wear it. A part added through
-- the site (POST /api/admin/don/items) is anyone's until it is locked; this one must never be.
--
-- Its two files (the model and its icon) must be in the bucket under their hashes before this
-- runs (tools/3dchara/publish.sh), like those of 0034.
INSERT INTO net.don_items (part, item_id, name_translations, hash, extension, size, icon_hash, icon_size) VALUES
    ('background', 1, '{"zh":"猫鼓旗舰店","ja":"猫鼓旗艦店","en":"Maogu Flagship Store"}',
     '3f283a9ab83dee1700fb90af475d82d330fd38f4ed7aa3f3219b3b7717f7c05e', 'glb', 202692,
     '8fea3bb381ed184b5076aaa0a58564434b31bd7cd32bc4484a4ba42619924128', 4466)
ON CONFLICT (part, item_id) DO NOTHING;

-- Locking as donitems.Lock does it: whoever wears the part already (only a development database
-- can have one) keeps it.
WITH locked AS (
    INSERT INTO net.don_item_locks (part, item_id) VALUES ('background', 1)
    ON CONFLICT DO NOTHING RETURNING 1
)
INSERT INTO net.user_don_items (user_id, part, item_id)
SELECT l.user_id, 'background', 1 FROM net.don_looks l
WHERE l.background_id = 1 AND EXISTS (SELECT 1 FROM locked)
ON CONFLICT DO NOTHING;

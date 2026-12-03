-- Twelve more of the arcade's titles, from a newer nameplate set than the one 0029_title_items was
-- written from: the April Fools' titles of 2026, PlayX4, the 25th birthday and tsurispi.
--
-- Their fifteen new parts are in the bucket already (nameplate/items/<hash>.otanim). Parts that
-- look the same are one row: PlayX4 wears the bands of wec, and aprilfool2026_04 the effect of
-- aprilfool2026_02.
INSERT INTO net.title_items (type, name, kind, source, hash) VALUES
    ('band', 'lumen-title-aprilfool2026', 'player', 'arcade', '5ade8439de988f91c1cf273fb04f743d72e7ceb4f089c950a1ef1ca55bec60a8'),
    ('band', 'lumen-title-aprilfool2026_02', 'player', 'arcade', 'dada3342512a0de9c73bd567fb30a1443a0c394b476fee3caca575bfeaf8f592'),
    ('band', 'lumen-title-25th_birth', 'player', 'arcade', 'de33115e490dfe788808c80a237bb35eb673ace383b0efeb526ee961c85a69ed'),
    ('band', 'lumen-title-tsurispi', 'player', 'arcade', 'a6cc1a5820f4e0c409e46be871e14057fb67bfa2fa99c5b633b9caf1ffea8fed'),
    ('effect', 'lumen-title-aprilfool2026_02', 'player', 'arcade', 'debbbc35b891ed103660beab663473be242c99efb5d846921091741235b74dfa'),
    ('effect', 'lumen-title-aprilfool2026_03', 'player', 'arcade', '8c72051de772241d695419612d02f799a7e2a7492a1342e22ad3425a07a8f047'),
    ('effect', 'lumen-title-aprilfool2026_05', 'player', 'arcade', 'e5e2c6f822b29b74e53313b7a92c299da31a16ca49027b6fb5a0521c54ed9910'),
    ('icon', 'lumen-title-aprilfool2026', 'player', 'arcade', '696218f9aa2878d6fda65cdeb0823e6039647d4567bb5851047ca4a87a7f69a3'),
    ('icon', 'lumen-title-aprilfool2026-2', 'player', 'arcade', 'cc7566ebd446809357b057ffe676631b20a498bb9785b1951f78707fbcb571fe'),
    ('icon', 'lumen-title-aprilfool2026_05', 'player', 'arcade', '5881dd0c6ad062f2cfeb8be043430b27feb404ead47de2a15f515a0f444b63fd'),
    ('icon', 'lumen-title-playx4', 'player', 'arcade', '0560f070f724c07041d6cdd206a88808569dd3b284950e9281f2198341f538aa'),
    ('icon', 'lumen-title-playx4_04', 'player', 'arcade', '2402fd9745c05b0c1b2849ce44ff0393fe88d68fd5a7bdcc7f4a150a5b067b97'),
    ('icon', 'lumen-title-playx4_05', 'player', 'arcade', '402918e9099af12cc8ed2c21a9d3bec75b862e8b474450a0f4a580b30df9da49'),
    ('icon', 'lumen-title-25th_birth', 'player', 'arcade', 'cdd5b583fd225b3da2742abf802a5881e806a5e0dfa9c1d8a91fcbc04940187b'),
    ('icon', 'lumen-title-tsurispi', 'player', 'arcade', '59bfb93211c09939ad01d056f526fb3eeb6b21222dcbf6737b62bbd1dbeee5ef')
ON CONFLICT (type, name) DO NOTHING;

INSERT INTO net.title_presets (kind, name, band_id, effect_id, icon_id, effect_overflow)
SELECT 'player', v.name, net.title_item_id('band', v.band), net.title_item_id('effect', v.effect),
       net.title_item_id('icon', v.icon), v.overflow
FROM (VALUES
    (1, 'aprilfool2026_01', 'lumen-title-aprilfool2026', NULL, 'lumen-title-aprilfool2026', false),
    (2, 'aprilfool2026_02', 'lumen-title-aprilfool2026_02', 'lumen-title-aprilfool2026_02', 'lumen-title-aprilfool2026', true),
    (3, 'aprilfool2026_03', 'lumen-title-aprilfool2026', 'lumen-title-aprilfool2026_03', 'lumen-title-aprilfool2026-2', true),
    (4, 'aprilfool2026_04', 'lumen-title-aprilfool2026_02', 'lumen-title-aprilfool2026_02', 'lumen-title-aprilfool2026-2', true),
    (5, 'aprilfool2026_05', 'lumen-title-aprilfool2026', 'lumen-title-aprilfool2026_05', 'lumen-title-aprilfool2026_05', true),
    (6, 'playx4_01', 'lumen-title-wec', NULL, 'lumen-title-playx4', false),
    (7, 'playx4_02', 'lumen-title-wec', NULL, 'lumen-title-playx4', false),
    (8, 'playx4_03', 'lumen-title-wec', NULL, 'lumen-title-playx4', false),
    (9, 'playx4_04', 'lumen-title-wec', NULL, 'lumen-title-playx4_04', false),
    (10, 'playx4_05', 'lumen-title-wec_05', NULL, 'lumen-title-playx4_05', false),
    (11, '25th_birth', 'lumen-title-25th_birth', NULL, 'lumen-title-25th_birth', false),
    (12, 'tsurispi', 'lumen-title-tsurispi', NULL, 'lumen-title-tsurispi', false)
) AS v (position, name, band, effect, icon, overflow)
ORDER BY v.position
ON CONFLICT (kind, name) DO NOTHING;

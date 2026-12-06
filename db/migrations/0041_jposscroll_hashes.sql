-- TJAParser 0.19 reads #JPOSSCROLL differently: a move the next one interrupts keeps its whole
-- distance (OurTaikoPlay issue 190). The hash algorithm is still v2, so the server does not read
-- its charts again; of the published charts the two blocks below are the ones whose reading
-- changed, checked against every chart of both sources on 2026-12-05. Each gets the hash 0.19
-- gives its stored file, unless the file has been replaced since (the old hash no longer there).
-- The notes are the same, so the constants go with the block.
WITH renewed(chart_id, course, side, old_hash, new_hash) AS (VALUES
  ('fc6fe447499743c6aaaf59182be8ee3a', 'Edit', 'single',
   'v2:c0568ff8529a59d13f1582dcc1f50013429f7486f9a60868499427bd0aecd078',
   'v2:756ed228484fe5ea6a79cd94f660877923770d35c6b9dac4cc6dcb763af55cc8'),
  ('08c697342280a5661afebcda7e60c70f', 'Oni', 'single',
   'v2:8a05fc2a07e35d0245c14a3174116c9d5c01a60137df1ef6bb6d6292a5d962a3',
   'v2:ac71682e85088ecd9e0259cf49898817ed9fc9407a766c6c45350ecf2a6f0213')
), changed AS (
  UPDATE fanmade.chart_difficulties d SET content_hash = r.new_hash FROM renewed r
   WHERE d.chart_id = r.chart_id AND d.course = r.course AND d.side = r.side AND d.content_hash = r.old_hash
  RETURNING r.old_hash, r.new_hash
)
INSERT INTO fanmade.difficulty_constants(content_hash, route, constants_version, note_count, raw_stamina, raw_handspeed, raw_burst,
  raw_complex, raw_complex_ratio, raw_rhythm, raw_rhythm_ratio, calibration_version, sub_constant_1, main_constant, sub_constant_2,
  stamina, handspeed, burst, complex, rhythm)
SELECT c.new_hash, k.route, k.constants_version, k.note_count, k.raw_stamina, k.raw_handspeed, k.raw_burst,
  k.raw_complex, k.raw_complex_ratio, k.raw_rhythm, k.raw_rhythm_ratio, k.calibration_version, k.sub_constant_1, k.main_constant, k.sub_constant_2,
  k.stamina, k.handspeed, k.burst, k.complex, k.rhythm
 FROM changed c JOIN fanmade.difficulty_constants k ON k.content_hash = c.old_hash
ON CONFLICT (content_hash, route) DO NOTHING;

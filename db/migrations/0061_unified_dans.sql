-- 段位 courses are the site's, and packs of them give the badges.
--
-- Each source kept 段位 courses of its own, and a course could only take its source's songs. Now
-- there is one set of courses for the whole site, in net; what is of a source is the song, so
-- each song of a course names its source (dan_course_songs.source). The two sources' courses move
-- here with their songs, votes, change requests, attempts, comments (with their votes) and
-- notices, IDs and codes as they were, and the sources' own tables of them are dropped.
--
-- A course is no longer marked official. Courses are gathered in packs (dan_packs), and passing a
-- course gives the badge of its 段位 (rewards.dan) when it is in a formal pack that is published.
-- A formal pack still being prepared gives nothing yet, but locks its courses already. The official
-- source's courses marked official, with a 段位 to their name, become the first formal pack, so
-- no badge stops being given.
--
-- A course of a formal pack goes on with its charts as they are: when one is replaced the course
-- does not turn invalid, the change is marked for the site's administrator (changed_at) and told
-- to whoever saved the pack last. Any other course's song turns invalid, as before.
--
-- This is the exception to db/README.md's rule that the release before must be able to live with
-- a change: the release before reads the tables dropped here. deploy/publish.sh stops it before
-- this one starts and applies the change, so nothing writes them meanwhile, and going back to that
-- release needs the database from before (its backup).

-- ---------- the courses ----------

CREATE TABLE net.dan_courses (
    id text PRIMARY KEY CONSTRAINT dan_courses_id_format CHECK (id ~ '^[0-9a-f]{32}$'),
    owner_id text NOT NULL REFERENCES net.users (id),
    title jsonb NOT NULL CONSTRAINT dan_courses_title_check CHECK (jsonb_typeof(title) = 'object' AND title <> '{}'),
    color smallint NOT NULL DEFAULT 0 CONSTRAINT dan_courses_color_check CHECK (color BETWEEN 0 AND 7),
    code text NOT NULL CONSTRAINT dan_courses_code_check CHECK (code ~ '^[A-Z0-9]{6}$'),
    exams jsonb NOT NULL CONSTRAINT dan_courses_exams_check CHECK (jsonb_typeof(exams) = 'array'),
    rewards jsonb NOT NULL DEFAULT '{}' CONSTRAINT dan_courses_rewards_check CHECK (jsonb_typeof(rewards) = 'object'),
    status text NOT NULL DEFAULT 'published' CONSTRAINT dan_courses_status_check CHECK (status IN ('published', 'deleted')),
    fixed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    upvotes integer NOT NULL DEFAULT 0 CONSTRAINT dan_courses_upvotes_check CHECK (upvotes >= 0),
    downvotes integer NOT NULL DEFAULT 0 CONSTRAINT dan_courses_downvotes_check CHECK (downvotes >= 0),
    comment_count integer NOT NULL DEFAULT 0 CONSTRAINT dan_courses_comment_count_check CHECK (comment_count >= 0)
);
COMMENT ON TABLE net.dan_courses IS '段位 courses, the whole site''s (package dans). A deleted one keeps its row, for its attempts and its code.';
COMMENT ON COLUMN net.dan_courses.rewards IS '{"dan": 6–24}: the 段位 the course stands for, whose badge passing it gives while it is in a published formal pack (net.dan_is_formal); {} for none.';
COMMENT ON COLUMN net.dan_courses.fixed_at IS 'When the course was fixed, by its maker, a manager or a formal pack taking it. NULL: not fixed, its maker changes it freely. Once fixed its songs and exams change only by an approved dan_changes request, which leaves fixed_at as it is; a dan_clear rule counts the attempts made since.';

CREATE TABLE net.dan_course_songs (
    course_id text NOT NULL REFERENCES net.dan_courses (id) ON DELETE CASCADE,
    position smallint NOT NULL CONSTRAINT dan_course_songs_position_check CHECK (position BETWEEN 0 AND 2),
    source text NOT NULL CONSTRAINT dan_course_songs_source_check CHECK (source IN ('fanmade', 'official')),
    chart_id text NOT NULL,
    course text NOT NULL CONSTRAINT dan_course_songs_course_check CHECK (course IN ('Easy', 'Normal', 'Hard', 'Oni', 'Edit')),
    side text NOT NULL CONSTRAINT dan_course_songs_side_check CHECK (side IN ('single', 'p1', 'p2')),
    hidden boolean NOT NULL DEFAULT false,
    valid boolean NOT NULL DEFAULT true,
    changed_at timestamptz,
    PRIMARY KEY (course_id, position)
);
COMMENT ON TABLE net.dan_course_songs IS 'A course''s songs in play order: each a block (course, side) of a chart of a song source.';
COMMENT ON COLUMN net.dan_course_songs.valid IS 'False once the block''s content changed or went (net.dan_block_changed), until a block is picked again. Not read while the course is locked (net.dan_is_locked): its song then stands as long as the block is there.';
COMMENT ON COLUMN net.dan_course_songs.changed_at IS 'When the block last changed or went while the course was locked; NULL: it did not, or the site''s administrator, who is shown it, has marked it seen.';

CREATE TABLE net.dan_votes (
    dan_id text NOT NULL REFERENCES net.dan_courses (id) ON DELETE CASCADE,
    user_id text NOT NULL REFERENCES net.users (id),
    value smallint NOT NULL CONSTRAINT dan_votes_value_check CHECK (value IN (-1, 1)),
    voted_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (dan_id, user_id)
);

CREATE TABLE net.dan_changes (
    id text PRIMARY KEY CONSTRAINT dan_changes_id CHECK (id ~ '^[0-9a-f]{32}$'),
    course_id text NOT NULL REFERENCES net.dan_courses (id) ON DELETE CASCADE,
    user_id text NOT NULL REFERENCES net.users (id) ON DELETE CASCADE,
    songs jsonb NOT NULL CONSTRAINT dan_changes_songs CHECK (jsonb_typeof(songs) = 'array'),
    exams jsonb NOT NULL CONSTRAINT dan_changes_exams CHECK (jsonb_typeof(exams) = 'array'),
    request text NOT NULL CONSTRAINT dan_changes_request CHECK (char_length(request) BETWEEN 1 AND 500),
    status text NOT NULL DEFAULT 'pending'
        CONSTRAINT dan_changes_status CHECK (status IN ('pending', 'approved', 'returned', 'withdrawn')),
    reviewer_id text REFERENCES net.users (id) ON DELETE SET NULL,
    reply text NOT NULL DEFAULT '' CONSTRAINT dan_changes_reply CHECK (char_length(reply) <= 500),
    created_at timestamptz NOT NULL DEFAULT now(),
    decided_at timestamptz,
    CONSTRAINT dan_changes_decided CHECK ((status = 'pending') = (decided_at IS NULL))
);
COMMENT ON TABLE net.dan_changes IS 'A request to change the songs and exams of a fixed 段位 course, as they are asked to be (songs: [{source, chartId, course, side, hidden}]). A manager of either source approves it, which copies them onto the course (it stays fixed from when it was), or returns it with a reply. One pending request per course.';

-- ---------- the packs ----------

CREATE TABLE net.dan_packs (
    id text PRIMARY KEY CONSTRAINT dan_packs_id_format CHECK (id ~ '^[0-9a-f]{32}$'),
    title jsonb NOT NULL CONSTRAINT dan_packs_title CHECK (jsonb_typeof(title) = 'object' AND title <> '{}'),
    description jsonb NOT NULL DEFAULT '{}' CONSTRAINT dan_packs_description CHECK (jsonb_typeof(description) = 'object'),
    formal boolean NOT NULL DEFAULT false,
    published boolean NOT NULL DEFAULT false,
    released_on date NOT NULL DEFAULT CURRENT_DATE,
    updated_by text REFERENCES net.users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX dan_packs_listed ON net.dan_packs (released_on DESC, id);
COMMENT ON TABLE net.dan_packs IS 'Sets of 段位 courses shown together, listed the latest released first.';
COMMENT ON COLUMN net.dan_packs.formal IS 'The pack''s courses are locked: only the site''s administrator changes them, or the pack. Once the pack is published, passing one gives the badge of its 段位.';
COMMENT ON COLUMN net.dan_packs.published IS 'False: shown to those who manage packs only, and gives no badges. Its courses are published on their own.';
COMMENT ON COLUMN net.dan_packs.updated_by IS 'Who saved the pack last; of a formal pack, who is told when a chart of its courses changes. NULL: made by the migration.';

CREATE TABLE net.dan_pack_courses (
    pack_id text NOT NULL REFERENCES net.dan_packs (id) ON DELETE CASCADE,
    position smallint NOT NULL CONSTRAINT dan_pack_courses_position CHECK (position BETWEEN 0 AND 29),
    course_id text NOT NULL REFERENCES net.dan_courses (id) ON DELETE CASCADE,
    PRIMARY KEY (pack_id, position),
    CONSTRAINT dan_pack_courses_once UNIQUE (pack_id, course_id)
);
CREATE INDEX dan_pack_courses_course ON net.dan_pack_courses (course_id);
COMMENT ON TABLE net.dan_pack_courses IS 'The courses of a pack in its order. A course in a pack is published and fixed; in a formal pack no two stand for the same 段位.';

CREATE FUNCTION net.dan_is_locked(course text) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
 SELECT EXISTS (SELECT 1 FROM net.dan_pack_courses pc JOIN net.dan_packs p ON p.id = pc.pack_id WHERE pc.course_id = course AND p.formal)
$$;
COMMENT ON FUNCTION net.dan_is_locked(text) IS 'Whether the course is in a formal pack, published or not: nobody but the site''s administrator changes it then, and its songs go on as their charts are.';
CREATE FUNCTION net.dan_is_formal(course text) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
 SELECT EXISTS (SELECT 1 FROM net.dan_pack_courses pc JOIN net.dan_packs p ON p.id = pc.pack_id WHERE pc.course_id = course AND p.formal AND p.published)
$$;
COMMENT ON FUNCTION net.dan_is_formal(text) IS 'Whether the course is in a formal pack that is published: passing it gives its badge.';

-- ---------- comments and notices of the site ----------

-- A comment of the site hangs on an announcement or on a 段位 course.
ALTER TABLE net.comments
    ALTER COLUMN announcement_id DROP NOT NULL,
    ADD COLUMN dan_id text REFERENCES net.dan_courses (id) ON DELETE CASCADE,
    ADD CONSTRAINT comments_thread CHECK ((announcement_id IS NULL) <> (dan_id IS NULL));

CREATE OR REPLACE FUNCTION net.count_comment() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path TO 'net'
    AS $$
DECLARE delta integer; rec comments;
BEGIN
 IF TG_OP='INSERT' THEN delta:=1; rec:=NEW; ELSE delta:=-1; rec:=OLD; END IF;
 IF rec.parent_id IS NOT NULL THEN
  UPDATE comments SET reply_count=reply_count+delta WHERE id=rec.parent_id;
 END IF;
 IF rec.dan_id IS NOT NULL THEN
  UPDATE dan_courses SET comment_count=comment_count+delta WHERE id=rec.dan_id;
 ELSE
  UPDATE announcements SET comment_count=comment_count+delta WHERE id=rec.announcement_id;
 END IF;
 RETURN NULL;
END $$;

CREATE TABLE net.notifications (
    id text PRIMARY KEY,
    recipient_id text NOT NULL REFERENCES net.users (id),
    kind text NOT NULL CONSTRAINT notifications_kind_check CHECK (kind ~ '^[a-z][a-z_]{0,39}$'),
    actor_id text REFERENCES net.users (id),
    dan_id text REFERENCES net.dan_courses (id) ON DELETE CASCADE,
    comment_id text REFERENCES net.comments (id) ON DELETE CASCADE,
    data jsonb NOT NULL DEFAULT '{}' CONSTRAINT notifications_data_check CHECK (jsonb_typeof(data) = 'object'),
    dedupe_key text,
    created_at timestamptz NOT NULL DEFAULT now(),
    read_at timestamptz,
    CONSTRAINT notifications_check CHECK (actor_id IS NULL OR actor_id <> recipient_id)
);
COMMENT ON TABLE net.notifications IS 'What the site tells a player of its own things, the 段位 courses (package notices); each source keeps its own beside its charts.';
CREATE TABLE net.notification_mutes (
    user_id text NOT NULL REFERENCES net.users (id),
    kind text NOT NULL CONSTRAINT notification_mutes_kind_check CHECK (kind ~ '^[a-z][a-z_]{0,39}$'),
    PRIMARY KEY (user_id, kind)
);

-- ---------- moving ----------

-- Both sources' attempts were partitions of net.dan_attempts; one table keeps them now. What an
-- attempt played says its source, song by song.
ALTER TABLE net.dan_attempts RENAME TO dan_attempts_by_source;
CREATE TABLE net.dan_attempts (
    id text NOT NULL,
    course_id text NOT NULL,
    user_id text NOT NULL,
    idempotency_key text NOT NULL,
    payload_digest text NOT NULL,
    verdict smallint NOT NULL CONSTRAINT dan_attempts_verdict_check CHECK (verdict BETWEEN 0 AND 6),
    songs_played text[] NOT NULL CONSTRAINT dan_attempts_songs_played_check CHECK (cardinality(songs_played) BETWEEN 0 AND 3),
    granted jsonb,
    submitted_at timestamptz NOT NULL DEFAULT now()
);
COMMENT ON TABLE net.dan_attempts IS 'What players made of 段位 courses. granted: what the attempt earned (Profile.Grant), NULL when nothing was recorded.';
COMMENT ON COLUMN net.dan_attempts.songs_played IS 'The scores of the songs played, in order, each in its song''s source (net.scores); NULL where a song''s score is not known.';

-- A code reaches one course of the site. No two published courses share one; a deleted course
-- that has another's gives it up.
DO $$
DECLARE
  r record;
  fresh text;
BEGIN
  FOR r IN SELECT f.code, f.id AS fanmade, o.id AS official, f.status AS fanmade_status, o.status AS official_status
             FROM fanmade.dan_courses f JOIN official.dan_courses o USING (code) LOOP
    IF r.fanmade_status = 'published' AND r.official_status = 'published' THEN
      RAISE EXCEPTION 'two published 段位 courses have the code %: % (fanmade) and % (official)', r.code, r.fanmade, r.official;
    END IF;
    LOOP
      fresh := upper(substr(md5(random()::text), 1, 6));
      EXIT WHEN NOT EXISTS (SELECT 1 FROM fanmade.dan_courses WHERE code = fresh) AND NOT EXISTS (SELECT 1 FROM official.dan_courses WHERE code = fresh);
    END LOOP;
    IF r.official_status = 'deleted' THEN
      UPDATE official.dan_courses SET code = fresh WHERE id = r.official;
    ELSE
      UPDATE fanmade.dan_courses SET code = fresh WHERE id = r.fanmade;
    END IF;
  END LOOP;
END $$;

-- The counts come along with the rows, so the trigger that keeps them waits.
ALTER TABLE net.comments DISABLE TRIGGER comments_count;
ALTER TABLE net.comment_votes DISABLE TRIGGER comment_votes_count;
DO $$
DECLARE
  src text;
BEGIN
  FOREACH src IN ARRAY ARRAY['fanmade', 'official'] LOOP
    EXECUTE format($sql$
      INSERT INTO net.dan_courses (id, owner_id, title, color, code, exams, rewards, status, fixed_at, created_at, updated_at, upvotes, downvotes, comment_count)
      SELECT id, owner_id, title, color, code, exams, rewards, status, fixed_at, created_at, updated_at, upvotes, downvotes, comment_count FROM %1$I.dan_courses;

      INSERT INTO net.dan_course_songs (course_id, position, source, chart_id, course, side, hidden, valid)
      SELECT course_id, position, %1$L, chart_id, course, side, hidden, valid FROM %1$I.dan_course_songs;

      INSERT INTO net.dan_votes (dan_id, user_id, value, voted_at)
      SELECT dan_id, user_id, value, voted_at FROM %1$I.dan_votes;

      INSERT INTO net.dan_changes (id, course_id, user_id, songs, exams, request, status, reviewer_id, reply, created_at, decided_at)
      SELECT id, course_id, user_id,
             COALESCE((SELECT jsonb_agg(jsonb_build_object('source', %1$L::text) || e.song ORDER BY e.n) FROM jsonb_array_elements(songs) WITH ORDINALITY e(song, n)), '[]'),
             exams, request, status, reviewer_id, reply, created_at, decided_at
      FROM %1$I.dan_changes;

      INSERT INTO net.comments (id, dan_id, parent_id, root_id, depth, author_id, body, created_at, edited_at, deleted_at, removed_at, upvotes, downvotes, reply_count)
      SELECT id, dan_id, parent_id, root_id, depth, author_id, body, created_at, edited_at, deleted_at, removed_at, upvotes, downvotes, reply_count
      FROM %1$I.comments WHERE dan_id IS NOT NULL;

      INSERT INTO net.comment_votes (comment_id, user_id, value, voted_at)
      SELECT v.comment_id, v.user_id, v.value, v.voted_at FROM %1$I.comment_votes v JOIN %1$I.comments m ON m.id = v.comment_id WHERE m.dan_id IS NOT NULL;

      INSERT INTO net.notifications (id, recipient_id, kind, actor_id, dan_id, comment_id, data, dedupe_key, created_at, read_at)
      SELECT id, recipient_id, kind, actor_id, dan_id, comment_id, data, regexp_replace(dedupe_key, '^dan_upvotes:dan', 'dan_upvotes:'), created_at, read_at FROM %1$I.notifications WHERE dan_id IS NOT NULL;

      -- (A milestone was told of under dan_upvotes:dan<ID>:<upvotes>, to tell it from a song's.)
      -- The site tells of the courses and of the comments under them: a kind muted in either
      -- source stays muted.
      INSERT INTO net.notification_mutes (user_id, kind)
      SELECT user_id, kind FROM %1$I.notification_mutes WHERE kind IN ('comment_reply', 'dan_comment', 'dan_upvotes', 'comment_upvotes', 'comment_removed')
      ON CONFLICT DO NOTHING;
    $sql$, src);
  END LOOP;
END $$;
ALTER TABLE net.comments ENABLE TRIGGER comments_count;
ALTER TABLE net.comment_votes ENABLE TRIGGER comment_votes_count;

-- A game names its attempts itself, once per source until now. Should a player have used one name
-- in both, the official source's takes the source's name in front.
INSERT INTO net.dan_attempts (id, course_id, user_id, idempotency_key, payload_digest, verdict, songs_played, granted, submitted_at)
SELECT a.id, a.course_id, a.user_id,
       CASE WHEN a.source = 'official' AND EXISTS (SELECT 1 FROM net.dan_attempts_by_source f
         WHERE f.source = 'fanmade' AND f.user_id = a.user_id AND f.idempotency_key = a.idempotency_key) THEN 'official:' ELSE '' END || a.idempotency_key,
       a.payload_digest, a.verdict, a.songs_played, a.granted, a.submitted_at
FROM net.dan_attempts_by_source a;

-- Nothing is dropped before every row is seen to be here.
DO $$
DECLARE
  r record;
  before bigint;
  after bigint;
BEGIN
  FOR r IN SELECT * FROM (VALUES
      ('dan_courses', 'true'), ('dan_course_songs', 'true'), ('dan_votes', 'true'), ('dan_changes', 'true'), ('dan_attempts', 'true'),
      ('comments', 'dan_id IS NOT NULL'), ('notifications', 'dan_id IS NOT NULL'),
      ('comment_votes', 'comment_id IN (SELECT id FROM %1$I.comments WHERE dan_id IS NOT NULL)')) t(name, moved) LOOP
    EXECUTE format('SELECT (SELECT count(*) FROM fanmade.%1$I WHERE ' || replace(r.moved, '%1$I', 'fanmade')
      || ') + (SELECT count(*) FROM official.%1$I WHERE ' || replace(r.moved, '%1$I', 'official') || ')', r.name) INTO before;
    EXECUTE format('SELECT count(*) FROM net.%1$I WHERE ' || replace(r.moved, '%1$I', 'net'), r.name) INTO after;
    IF before <> after THEN
      RAISE EXCEPTION 'moving the 段位 courses: net.% has % rows, the sources had %', r.name, after, before;
    END IF;
  END LOOP;
END $$;

-- ---------- the first formal pack ----------

-- The official source's courses marked official and with a 段位 to their name (2026's fourteen, 初段
-- to 達人), from the lowest. A formal pack has one course for each 段位: should two share one, the
-- older is taken. Its courses are fixed, with no request waiting. Without such a course there is
-- no pack.
DO $$
DECLARE
  pack text := replace(gen_random_uuid()::text, '-', '');
BEGIN
  INSERT INTO net.dan_packs (id, title, formal, published, released_on)
  VALUES (pack, '{"ja": "段位道場 2026", "zh": "段位道场 2026", "zh_tw": "段位道場 2026", "en": "Dan-i Dojo 2026", "ko": "단위도장 2026"}', true, true, '2026-10-23');
  INSERT INTO net.dan_pack_courses (pack_id, position, course_id)
  SELECT pack, row_number() OVER (ORDER BY dan) - 1, id
  FROM (SELECT DISTINCT ON ((rewards ->> 'dan')::int) id, (rewards ->> 'dan')::int AS dan FROM official.dan_courses
        WHERE official AND status = 'published' AND jsonb_typeof(rewards -> 'dan') = 'number'
        ORDER BY (rewards ->> 'dan')::int, created_at, id) d;
  IF NOT FOUND THEN
    DELETE FROM net.dan_packs WHERE id = pack;
  END IF;
  UPDATE net.dan_courses SET fixed_at = now() WHERE fixed_at IS NULL AND id IN (SELECT course_id FROM net.dan_pack_courses);
  UPDATE net.dan_changes SET status = 'withdrawn', decided_at = now() WHERE status = 'pending' AND course_id IN (SELECT course_id FROM net.dan_pack_courses);
END $$;

-- ---------- what the sources give up ----------

-- What a chart's change does to the courses with it, called by both sources' triggers.
--
-- The courses' rows are held first, in the order of their IDs, as whoever changes a course or puts
-- it in or out of a pack holds them before its songs (internal/dans, hold and savePack): neither
-- waits for the other half-way. All of the chart's courses are held at its first block, since the
-- blocks of a chart change one after another in one transaction. Whether a course is locked is
-- asked in a statement of its own after that: a statement sees what was committed when it began,
-- so one that also waited for the rows would still see the pack a course has just left.
CREATE FUNCTION net.dan_block_changed(block_source text, block_chart text, block_course text, block_side text) RETURNS void
    LANGUAGE plpgsql
    SET search_path TO 'net'
    AS $$
BEGIN
 PERFORM 1 FROM dan_courses c
  WHERE EXISTS (SELECT 1 FROM dan_course_songs s WHERE s.course_id = c.id AND s.source = block_source AND s.chart_id = block_chart)
  ORDER BY c.id FOR NO KEY UPDATE OF c;
 UPDATE dan_course_songs s
  SET valid = s.valid AND l.locked, changed_at = CASE WHEN l.locked THEN now() ELSE s.changed_at END
  FROM (SELECT c.id, dan_is_locked(c.id) AS locked FROM dan_courses c) l
  WHERE l.id = s.course_id AND s.source = block_source AND s.chart_id = block_chart AND s.course = block_course AND s.side = block_side;
 -- Whoever saved the formal pack last hears of it, once a day for a song, unless they turned that off.
 INSERT INTO notifications (id, recipient_id, kind, dan_id, data, dedupe_key)
 SELECT DISTINCT ON (p.updated_by, s.course_id, s.position) replace(gen_random_uuid()::text, '-', ''), p.updated_by, 'dan_chart_changed', s.course_id,
        jsonb_build_object('packId', p.id, 'song', s.position + 1, 'source', s.source, 'chartId', s.chart_id),
        'dan_chart_changed:' || s.course_id || ':' || s.position || ':' || CURRENT_DATE
 FROM dan_course_songs s JOIN dan_pack_courses pc ON pc.course_id = s.course_id JOIN dan_packs p ON p.id = pc.pack_id
 WHERE p.formal AND p.updated_by IS NOT NULL
   AND NOT EXISTS (SELECT 1 FROM notification_mutes m WHERE m.user_id = p.updated_by AND m.kind = 'dan_chart_changed')
   AND s.source = block_source AND s.chart_id = block_chart AND s.course = block_course AND s.side = block_side
 ORDER BY p.updated_by, s.course_id, s.position, p.released_on DESC, p.id
 ON CONFLICT (recipient_id, dedupe_key) WHERE dedupe_key IS NOT NULL DO NOTHING;
END $$;

DO $$
DECLARE
  src text;
BEGIN
  FOREACH src IN ARRAY ARRAY['fanmade', 'official'] LOOP
    EXECUTE format($sql$
      CREATE OR REPLACE FUNCTION %1$I.count_comment() RETURNS trigger
          LANGUAGE plpgsql
          SET search_path TO %1$L, 'net'
          AS $f$
      DECLARE delta integer; rec comments;
      BEGIN
       IF TG_OP='INSERT' THEN delta:=1; rec:=NEW; ELSE delta:=-1; rec:=OLD; END IF;
       IF rec.parent_id IS NOT NULL THEN
        UPDATE comments SET reply_count=reply_count+delta WHERE id=rec.parent_id;
       END IF;
       IF EXISTS(SELECT 1 FROM charts WHERE id=rec.chart_id) THEN
        INSERT INTO chart_stats(chart_id,comment_count) VALUES(rec.chart_id,greatest(delta,0))
        ON CONFLICT(chart_id) DO UPDATE SET comment_count=chart_stats.comment_count+delta;
       END IF;
       RETURN NULL;
      END $f$;

      CREATE OR REPLACE FUNCTION %1$I.chart_difficulties_invalidate_dan_songs() RETURNS trigger
          LANGUAGE plpgsql
          SET search_path TO %1$L, 'net'
          AS $f$
      BEGIN
       PERFORM net.dan_block_changed(%1$L, OLD.chart_id, OLD.course, OLD.side);
       RETURN NULL;
      END $f$;

      CREATE OR REPLACE FUNCTION %1$I.chart_difficulties_retire_scores() RETURNS trigger
          LANGUAGE plpgsql
          SET search_path TO %1$L, 'net'
          AS $f$
      BEGIN
       -- The same block at another OFFSET: its scores stay, their recordings move with the notes.
       IF NEW.hash_without_offset = OLD.hash_without_offset THEN
        UPDATE scores SET replay_data=net.shift_replay(replay_data, OLD.offset_us - NEW.offset_us)
         WHERE is_latest AND difficulty_id=NEW.id AND replay_data IS NOT NULL;
        RETURN NULL;
       END IF;
       UPDATE scores SET is_latest=false WHERE is_latest AND difficulty_id=NEW.id;
       PERFORM net.dan_block_changed(%1$L, NEW.chart_id, NEW.course, NEW.side);
       RETURN NULL;
      END $f$;

      DELETE FROM %1$I.notifications WHERE dan_id IS NOT NULL;
      ALTER TABLE %1$I.notifications DROP COLUMN dan_id;
      DELETE FROM %1$I.notification_mutes WHERE kind IN ('dan_comment', 'dan_upvotes');
      DELETE FROM %1$I.comments WHERE dan_id IS NOT NULL;
      ALTER TABLE %1$I.comments DROP COLUMN dan_id, ALTER COLUMN chart_id SET NOT NULL;

      DROP TABLE %1$I.dan_votes, %1$I.dan_changes, %1$I.dan_course_songs;
      DROP FUNCTION %1$I.count_dan_vote(), %1$I.dan_attempt_scores(text);
    $sql$, src);
  END LOOP;
END $$;
DROP TABLE net.dan_attempts_by_source;
DROP TABLE fanmade.dan_courses, official.dan_courses;

-- ---------- indexes and triggers of the new tables ----------

CREATE UNIQUE INDEX dan_courses_code ON net.dan_courses (code);
CREATE INDEX dan_courses_listed ON net.dan_courses (created_at DESC, id DESC) WHERE status = 'published';
CREATE INDEX dan_courses_owner ON net.dan_courses (owner_id) WHERE status = 'published';
CREATE INDEX dan_course_songs_block ON net.dan_course_songs (source, chart_id, course, side);
CREATE INDEX dan_votes_user ON net.dan_votes (user_id);
CREATE UNIQUE INDEX dan_changes_pending ON net.dan_changes (course_id) WHERE status = 'pending';
CREATE INDEX dan_changes_queue ON net.dan_changes (status, created_at, id);
CREATE INDEX dan_changes_course ON net.dan_changes (course_id, created_at DESC);
ALTER TABLE net.dan_attempts
    ADD CONSTRAINT dan_attempts_pkey PRIMARY KEY (id),
    ADD CONSTRAINT dan_attempts_once UNIQUE (user_id, idempotency_key),
    ADD CONSTRAINT dan_attempts_course_id_fkey FOREIGN KEY (course_id) REFERENCES net.dan_courses (id),
    ADD CONSTRAINT dan_attempts_user_id_fkey FOREIGN KEY (user_id) REFERENCES net.users (id);
CREATE INDEX dan_attempts_course ON net.dan_attempts (course_id, submitted_at DESC);
CREATE INDEX dan_attempts_player_recent ON net.dan_attempts (user_id, submitted_at DESC, id DESC);
CREATE INDEX comments_dan_roots ON net.comments (dan_id, created_at DESC) WHERE parent_id IS NULL AND dan_id IS NOT NULL;
CREATE UNIQUE INDEX notifications_dedupe ON net.notifications (recipient_id, dedupe_key) WHERE dedupe_key IS NOT NULL;
CREATE INDEX notifications_recipient ON net.notifications (recipient_id, created_at DESC, id);
CREATE INDEX notifications_unread ON net.notifications (recipient_id) WHERE read_at IS NULL;
CREATE INDEX notifications_comment ON net.notifications (comment_id) WHERE comment_id IS NOT NULL;

CREATE FUNCTION net.count_dan_vote() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path TO 'net'
    AS $$
DECLARE target text; up integer:=0; down integer:=0;
BEGIN
 IF TG_OP IN ('UPDATE','DELETE') THEN
  target:=OLD.dan_id;
  IF OLD.value=1 THEN up:=up-1; ELSE down:=down-1; END IF;
 END IF;
 IF TG_OP IN ('INSERT','UPDATE') THEN
  target:=NEW.dan_id;
  IF NEW.value=1 THEN up:=up+1; ELSE down:=down+1; END IF;
 END IF;
 UPDATE dan_courses SET upvotes=upvotes+up,downvotes=downvotes+down WHERE id=target;
 RETURN NULL;
END $$;
CREATE TRIGGER dan_votes_count AFTER INSERT OR DELETE OR UPDATE OF value ON net.dan_votes FOR EACH ROW EXECUTE FUNCTION net.count_dan_vote();

-- The scores of an attempt whose game uploads its songs' scores on their own (POST
-- /game/dan-attempts), found by time: a song's latest between the player's attempt before and
-- half a minute after this one, an hour back at most.
CREATE FUNCTION net.dan_attempt_scores(attempt text) RETURNS text[]
    LANGUAGE sql STABLE
    SET search_path TO 'net'
    AS $$
 SELECT COALESCE(array_agg(m.id ORDER BY g.position), '{}')
 FROM dan_attempts a
 CROSS JOIN LATERAL generate_series(0, cardinality(a.songs_played) - 1) g(position)
 LEFT JOIN LATERAL (
  SELECT sc.id FROM dan_course_songs s
  JOIN LATERAL (
   SELECT b.id FROM fanmade.chart_difficulties b WHERE s.source = 'fanmade' AND b.chart_id = s.chart_id AND b.course = s.course
   UNION ALL
   SELECT b.id FROM official.chart_difficulties b WHERE s.source = 'official' AND b.chart_id = s.chart_id AND b.course = s.course
  ) d ON true
  JOIN scores sc ON sc.source = s.source AND sc.difficulty_id = d.id AND sc.user_id = a.user_id
  WHERE s.course_id = a.course_id AND s.position = g.position
   AND sc.submitted_at <= a.submitted_at + interval '30 seconds'
   AND sc.submitted_at > GREATEST(a.submitted_at - interval '1 hour',
    COALESCE((SELECT max(b.submitted_at) FROM dan_attempts b WHERE b.user_id = a.user_id AND b.submitted_at < a.submitted_at) + interval '30 seconds', '-infinity'))
  ORDER BY sc.submitted_at DESC, sc.id LIMIT 1
 ) m ON true
 WHERE a.id = attempt
$$;

-- ---------- the rules ----------

-- A dan_clear rule names a course alone.
ALTER TABLE net.reward_rules DROP CONSTRAINT reward_rules_shape;
UPDATE net.reward_rules SET source = NULL WHERE kind = 'dan_clear';
ALTER TABLE net.reward_rules ADD CONSTRAINT reward_rules_shape CHECK (CASE kind
    WHEN 'chart_clear' THEN source IS NOT NULL AND chart_id IS NOT NULL AND dan_id IS NULL AND category_flag IS NULL AND clear IS NOT NULL AND clear <= 3 AND count IS NULL AND series IS NULL AND stage IS NULL
    WHEN 'category_clear' THEN source IS NOT NULL AND chart_id IS NULL AND dan_id IS NULL AND category_flag IS NOT NULL AND clear IS NOT NULL AND clear <= 3 AND series IS NULL AND stage IS NULL
    WHEN 'dan_clear' THEN source IS NULL AND chart_id IS NULL AND dan_id IS NOT NULL AND category_flag IS NULL AND course_flags IS NULL AND clear IS NOT NULL AND count IS NULL AND series IS NULL AND stage IS NULL
    WHEN 'charts_uploaded' THEN source IS NULL AND chart_id IS NULL AND dan_id IS NULL AND category_flag IS NULL AND course_flags IS NULL AND clear IS NULL AND count IS NOT NULL AND series IS NULL AND stage IS NULL
    WHEN 'battle_boss' THEN source IS NULL AND chart_id IS NULL AND dan_id IS NULL AND category_flag IS NULL AND course_flags IS NULL AND clear IS NULL AND count IS NULL AND series IS NOT NULL AND series ~ '^[a-z0-9_]{1,32}$' AND stage IS NOT NULL AND stage BETWEEN 1 AND 99
    ELSE source IS NULL AND chart_id IS NULL AND dan_id IS NULL AND category_flag IS NULL AND course_flags IS NULL AND clear IS NULL AND count IS NULL AND series IS NULL AND stage IS NULL
END);
DROP INDEX net.reward_rules_dan;
CREATE INDEX reward_rules_dan ON net.reward_rules (dan_id) WHERE dan_id IS NOT NULL;
COMMENT ON COLUMN net.reward_rules.dan_id IS 'The 段位 course (net.dan_courses) of a dan_clear rule. Only a fixed course is met (dan_courses.fixed_at), by the attempts made since it was fixed; clear is then the verdict, 1–6.';

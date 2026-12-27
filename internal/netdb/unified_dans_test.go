package netdb_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"ourtaiko.dev/net/internal/netdb"
	"ourtaiko.dev/net/internal/netdb/netdbtest"
)

// 0061 makes the two sources' 段位 courses the site's: what the sources kept of them is there
// afterwards, row by row, what is of a chart stays with its source, and the official source's
// courses marked official are a formal pack.
func TestTheSourcesDansBecomeTheSites(t *testing.T) {
	ctx := context.Background()
	pool, url := netdbtest.NewAt(t, "", 60)
	seedSourceDans(t, pool)

	// What a table held of the courses in both sources, with the names it has now, and the same
	// afterwards. Codes, fixed_at and a request's status change for some, looked at further down.
	both := func(sql string) string {
		return fmt.Sprintf(sql, "fanmade") + ` UNION ALL ` + fmt.Sprintf(sql, "official")
	}
	kept := []struct{ name, before, after string }{
		{"courses", both(`SELECT to_jsonb(d)-'official'-'code'-'fixed_at' AS v FROM %s.dan_courses d`), `SELECT to_jsonb(d)-'code'-'fixed_at' FROM net.dan_courses d`},
		{"codes", both(`SELECT to_jsonb(code) AS v FROM %s.dan_courses WHERE status='published'`), `SELECT to_jsonb(code) FROM net.dan_courses WHERE status='published'`},
		{"songs", both(`SELECT to_jsonb(s)||jsonb_build_object('source',split_part(s.tableoid::regclass::text,'.',1)) AS v FROM %s.dan_course_songs s`), `SELECT to_jsonb(s)-'changed_at' FROM net.dan_course_songs s`},
		{"votes", both(`SELECT to_jsonb(v) AS v FROM %s.dan_votes v`), `SELECT to_jsonb(v) FROM net.dan_votes v`},
		{"changes", both(`SELECT to_jsonb(c)-'songs'-'status'-'decided_at' AS v FROM %s.dan_changes c`), `SELECT to_jsonb(c)-'songs'-'status'-'decided_at' FROM net.dan_changes c`},
		{"attempts", both(`SELECT to_jsonb(a)-'source'-'idempotency_key' AS v FROM %s.dan_attempts a`), `SELECT to_jsonb(a)-'idempotency_key' FROM net.dan_attempts a`},
		{"comments", both(`SELECT to_jsonb(m)-'chart_id' AS v FROM %s.comments m WHERE m.dan_id IS NOT NULL`), `SELECT to_jsonb(m)-'announcement_id' FROM net.comments m WHERE m.dan_id IS NOT NULL`},
		{"comment votes", both(`SELECT to_jsonb(v) AS v FROM %[1]s.comment_votes v JOIN %[1]s.comments m ON m.id=v.comment_id WHERE m.dan_id IS NOT NULL`),
			`SELECT to_jsonb(v) FROM net.comment_votes v JOIN net.comments m ON m.id=v.comment_id WHERE m.dan_id IS NOT NULL`},
		{"notices", both(`SELECT to_jsonb(n)-'chart_id'-'collaboration_id'-'dedupe_key' AS v FROM %s.notifications n WHERE n.dan_id IS NOT NULL`), `SELECT to_jsonb(n)-'dedupe_key' FROM net.notifications n`},
		{"chart comments", both(`SELECT to_jsonb(m)-'dan_id' AS v FROM %s.comments m WHERE m.chart_id IS NOT NULL`), both(`SELECT to_jsonb(m) AS v FROM %s.comments m`)},
		{"chart notices", both(`SELECT to_jsonb(n)-'dan_id' AS v FROM %s.notifications n WHERE n.dan_id IS NULL`), both(`SELECT to_jsonb(n) AS v FROM %s.notifications n`)},
	}
	read := func(sql string) string {
		t.Helper()
		var rows string
		if err := pool.QueryRow(ctx, `SELECT COALESCE(string_agg(v::text,E'\n' ORDER BY v::text),'') FROM (`+sql+`) x(v)`).Scan(&rows); err != nil {
			t.Fatal(sql, err)
		}
		return rows
	}
	before := make([]string, len(kept))
	for i, k := range kept {
		if before[i] = read(k.before); before[i] == "" {
			t.Fatalf("nothing to move of the %s", k.name)
		}
	}

	if _, err := netdb.MigrateTo(ctx, url, 61); err != nil {
		t.Fatal(err)
	}

	for i, k := range kept {
		if after := read(k.after); after != before[i] {
			t.Errorf("%s\nbefore:\n%s\nafter:\n%s", k.name, before[i], after)
		}
	}
	one := func(want, sql string) {
		t.Helper()
		var got string
		if err := pool.QueryRow(ctx, `SELECT COALESCE((`+sql+`)::text,'')`).Scan(&got); err != nil || got != want {
			t.Errorf("%s\n got %s %v\nwant %s", sql, got, err, want)
		}
	}
	// The pack: the two official courses with a 段位 from the lower, the older of the two that
	// share one; not the one without, the deleted one, nor fanmade's official one.
	one(`{e1,e2}`, `SELECT array_agg(right(course_id,2) ORDER BY position) FROM net.dan_pack_courses`)
	one(`t t 2026-10-23 段位道場 2026`, `SELECT concat_ws(' ',formal,published,released_on,title->>'ja') FROM net.dan_packs`)
	// It fixed the one that was not and took back the request that waited; nothing else moved.
	one(`e1 0,e2 8,f1 9,f2 8`, `SELECT string_agg(right(id,2)||' '||extract(day FROM now()-fixed_at),',' ORDER BY id) FROM net.dan_courses WHERE fixed_at IS NOT NULL`)
	one(`e2 withdrawn,f1 approved,f1 pending`, `SELECT string_agg(right(course_id,2)||' '||status,',' ORDER BY course_id,status) FROM net.dan_changes`)
	one(`[{"side": "single", "course": "Oni", "hidden": true, "source": "official", "chartId": "c2"}]`, `SELECT songs FROM net.dan_changes WHERE right(course_id,2)='e2'`)
	// The two attempts under one name are both there, the deleted course gave up its code.
	one(`official:same-key-1,same-key-1`, `SELECT string_agg(idempotency_key,',' ORDER BY idempotency_key) FROM net.dan_attempts WHERE idempotency_key LIKE '%same-key-1'`)
	one(`f1`, `SELECT right(id,2) FROM net.dan_courses WHERE code='AAAAAA'`)
	one(`6`, `SELECT count(DISTINCT code) FROM net.dan_courses`)
	one(`dan_upvotes:000000000000000000000000000000f1:5`, `SELECT dedupe_key FROM net.notifications WHERE id='fn2'`)
	// A kind muted in either source stays muted, and the sources have the courses' no more.
	one(`{"a comment_reply","a dan_upvotes","b dan_comment"}`, `SELECT array_agg(left(user_id,1)||' '||kind ORDER BY user_id,kind) FROM net.notification_mutes`)
	one(`{"a chart_comment","a comment_reply"}`, `SELECT array_agg(left(user_id,1)||' '||kind ORDER BY kind) FROM (SELECT * FROM fanmade.notification_mutes UNION ALL SELECT * FROM official.notification_mutes) m`)
	one(`dan_clear - f1,chart_clear fanmade -`, `SELECT string_agg(concat_ws(' ',kind,COALESCE(source,'-'),COALESCE(right(dan_id,2),'-')),',' ORDER BY id) FROM net.reward_rules`)
	one(``, `SELECT string_agg(c.oid::regclass::text,' ') FROM pg_class c WHERE c.relnamespace::regnamespace::text IN ('fanmade','official') AND c.relname LIKE '%dan%' AND c.relkind IN ('r','p','v')`)

	// The counts are kept from here on as before.
	if _, err := pool.Exec(ctx, `DELETE FROM net.comments WHERE body='third';
INSERT INTO net.dan_votes(dan_id,user_id,value) VALUES (lpad('f1',32,'0'),repeat('c',32),1)`); err != nil {
		t.Fatal(err)
	}
	one(`2 2 0`, `SELECT concat_ws(' ',comment_count,upvotes,(SELECT reply_count FROM net.comments WHERE id='fm2')) FROM net.dan_courses WHERE right(id,2)='f1'`)
}

// seedSourceDans gives a database of version 60 courses in both sources, with everything the
// sources kept of them.
func seedSourceDans(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO net.users(id) VALUES (repeat('a',32)),(repeat('b',32)),(repeat('c',32));
INSERT INTO net.titles(id,name,style,visibility) VALUES('t','T','wood','public');
INSERT INTO net.reward_rules(item,title_id,kind,source,dan_id,clear) VALUES('title','t','dan_clear','fanmade',lpad('f1',32,'0'),4);
INSERT INTO net.reward_rules(item,title_id,kind,source,chart_id,clear) VALUES('title','t','chart_clear','fanmade','c1',1);`)
	// Each source's IDs begin with a letter of their own: f for fanmade, e for official.
	for source, letter := range map[string]string{"fanmade": "f", "official": "e"} {
		exec(strings.NewReplacer("SRC", source, "IDx", letter).Replace(`
INSERT INTO SRC.chart_resources(storage_key,original_filename,sha256,byte_size,extension) VALUES
 (repeat('1',64)||'.tja','a.tja',repeat('1',64),10,'tja'),(repeat('2',64)||'.ogg','a.ogg',repeat('2',64),10,'ogg');
INSERT INTO SRC.charts(id,owner_ids,title,bpm,duration,demo_end,tja_file,audio_file) SELECT md5('IDxchart'),ARRAY[repeat('a',32)],'Song',120,60,10,min(id),max(id) FROM SRC.chart_resources;
INSERT INTO SRC.dan_courses(id,owner_id,title,color,code,exams,rewards,official,fixed_at,created_at,updated_at) VALUES
 (lpad('IDx1',32,'0'),repeat('a',32),'{"ja":"一"}',2,'AAAAA'||CASE 'IDx' WHEN 'f' THEN 'A' ELSE '1' END,'[{"type":"gauge"}]','{"dan":11}',true,CASE 'IDx' WHEN 'f' THEN now()-interval '9 days' END,now()-interval '20 days',now()-interval '10 days'),
 (lpad('IDx2',32,'0'),repeat('b',32),'{"zh":"二"}',3,'BBBB2'||upper('IDx'),'[{"type":"gauge"}]','{"dan":20}',true,now()-interval '8 days',now()-interval '19 days',now()-interval '8 days'),
 (lpad('IDx3',32,'0'),repeat('b',32),'{"en":"Three"}',0,CASE 'IDx' WHEN 'f' THEN 'CCCCCC' ELSE 'AAAAAA' END,'[]','{"dan":12}',true,NULL,now()-interval '18 days',now()-interval '7 days');
UPDATE SRC.dan_courses SET status='deleted' WHERE right(id,2)='IDx3';
INSERT INTO SRC.dan_course_songs(course_id,position,chart_id,course,side,hidden,valid) VALUES
 (lpad('IDx1',32,'0'),0,md5('IDxchart'),'Oni','single',false,true),(lpad('IDx1',32,'0'),1,'gone','Edit','p1',true,false),(lpad('IDx2',32,'0'),0,md5('IDxchart'),'Hard','p2',false,true);
INSERT INTO SRC.dan_votes(dan_id,user_id,value,voted_at) VALUES (lpad('IDx1',32,'0'),repeat('b',32),1,now()-interval '3 days'),(lpad('IDx1',32,'0'),repeat('a',32),-1,now());
INSERT INTO SRC.dan_attempts(id,course_id,user_id,idempotency_key,payload_digest,verdict,songs_played,granted,submitted_at) VALUES
 ('IDxattempt1',lpad('IDx1',32,'0'),repeat('b',32),'same-key-1',repeat('0',64),4,ARRAY['s1',NULL,'s3'],'{"granted":{"dan":{"index":11}}}',now()-interval '2 days'),
 ('IDxattempt2',lpad('IDx2',32,'0'),repeat('c',32),'IDx-key-2',repeat('1',64),0,'{}',NULL,now()-interval '1 day');
INSERT INTO SRC.comments(id,dan_id,parent_id,root_id,depth,author_id,body,created_at) VALUES
 ('IDxm1',lpad('IDx1',32,'0'),NULL,'IDxm1',0,repeat('b',32),'first',now()-interval '5 hours'),
 ('IDxm2',lpad('IDx1',32,'0'),'IDxm1','IDxm1',1,repeat('a',32),'second',now()-interval '4 hours');
INSERT INTO SRC.comments(id,chart_id,root_id,depth,author_id,body) VALUES ('IDxc1',md5('IDxchart'),'IDxc1',0,repeat('b',32),'of the chart');
UPDATE SRC.comments SET body='',deleted_at=now() WHERE id='IDxm1';
INSERT INTO SRC.comment_votes(comment_id,user_id,value) VALUES ('IDxm2',repeat('a',32),1),('IDxm2',repeat('b',32),-1),('IDxc1',repeat('b',32),1);
INSERT INTO SRC.notifications(id,recipient_id,kind,actor_id,dan_id,comment_id,data,dedupe_key) VALUES
 ('IDxn1',repeat('a',32),'dan_comment',repeat('b',32),lpad('IDx1',32,'0'),'IDxm2','{}',NULL),
 ('IDxn2',repeat('a',32),'dan_upvotes',NULL,lpad('IDx1',32,'0'),NULL,'{"upvotes":5}','dan_upvotes:dan'||lpad('IDx1',32,'0')||':5');
INSERT INTO SRC.notifications(id,recipient_id,kind,actor_id,chart_id,comment_id) VALUES ('IDxn3',repeat('a',32),'chart_comment',repeat('b',32),md5('IDxchart'),'IDxc1');`))
	}
	exec(`INSERT INTO fanmade.comments(id,dan_id,parent_id,root_id,depth,author_id,body) VALUES ('fm3',lpad('f1',32,'0'),'fm2','fm1',2,repeat('c',32),'third');
INSERT INTO fanmade.dan_changes(id,course_id,user_id,songs,exams,request,status,reviewer_id,reply,decided_at) VALUES
 (repeat('1',32),lpad('f1',32,'0'),repeat('a',32),'[]','[]','more','approved',repeat('b',32),'ok',now()),
 (repeat('2',32),lpad('f1',32,'0'),repeat('a',32),'[{"chartId":"c1","course":"Oni","side":"single","hidden":false}]','[]','again','pending',NULL,'',NULL);
INSERT INTO official.dan_changes(id,course_id,user_id,songs,exams,request) VALUES
 (repeat('3',32),lpad('e2',32,'0'),repeat('b',32),'[{"chartId":"c2","course":"Oni","side":"single","hidden":true}]','[]','please');
INSERT INTO fanmade.notification_mutes(user_id,kind) VALUES (repeat('a',32),'comment_reply'),(repeat('a',32),'chart_comment'),(repeat('b',32),'dan_comment');
INSERT INTO official.notification_mutes(user_id,kind) VALUES (repeat('b',32),'dan_comment'),(repeat('a',32),'dan_upvotes');`)
}

// What a chart's change does to the courses with it: a song of any course turns invalid, one of a
// course in a formal pack, published or not, stays and is marked, and whoever saved that pack is told once a day.
func TestAChartsChangeReachesItsDans(t *testing.T) {
	ctx := context.Background()
	pool := netdbtest.NewShared(t)
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO net.users(id) VALUES (repeat('a',32)),(repeat('b',32));
INSERT INTO net.dan_courses(id,owner_id,title,code,exams,fixed_at) SELECT lpad(n::text,32,'0'),repeat('a',32),'{"ja":"x"}','CODE0'||n,'[]',now() FROM generate_series(1,3) n;
INSERT INTO net.dan_packs(id,title,formal,updated_by) VALUES (repeat('1',32),'{"ja":"formal"}',true,repeat('b',32)),(repeat('2',32),'{"ja":"other"}',false,repeat('a',32));
INSERT INTO net.dan_pack_courses(pack_id,position,course_id) VALUES (repeat('1',32),0,lpad('1',32,'0')),(repeat('2',32),0,lpad('2',32,'0'));`)
	for _, source := range netdb.Sources {
		exec(strings.ReplaceAll(`
INSERT INTO SRC.chart_resources(storage_key,original_filename,sha256,byte_size,extension) VALUES
 (repeat('1',64)||'.tja','a.tja',repeat('1',64),10,'tja'),(repeat('2',64)||'.ogg','a.ogg',repeat('2',64),10,'ogg');
INSERT INTO SRC.charts(id,owner_ids,title,bpm,duration,demo_end,tja_file,audio_file) SELECT repeat('c',32),ARRAY[repeat('a',32)],'Song',120,60,10,min(id),max(id) FROM SRC.chart_resources;
INSERT INTO SRC.chart_difficulties(chart_id,course,side,level,content_hash) VALUES (repeat('c',32),'Oni','single',8,'v2:'||repeat('0',64)),(repeat('c',32),'Oni','p1',8,'v2:'||repeat('0',64));`, "SRC", source))
	}
	// Courses 1 to 3 on the official chart; course 3 has fanmade's of the same ID beside it.
	exec(`INSERT INTO net.dan_course_songs(course_id,position,source,chart_id,course,side) SELECT lpad(n::text,32,'0'),0,'official',repeat('c',32),'Oni','single' FROM generate_series(1,3) n;
INSERT INTO net.dan_course_songs(course_id,position,source,chart_id,course,side) VALUES (lpad('3',32,'0'),1,'fanmade',repeat('c',32),'Oni','single');`)
	songs := func() string {
		t.Helper()
		var s string
		if err := pool.QueryRow(ctx, `SELECT string_agg(concat_ws(' ',right(course_id,1),position,valid,changed_at IS NOT NULL),', ' ORDER BY course_id,position)||' | '||
 (SELECT count(*) FROM net.notifications WHERE kind='dan_chart_changed' AND recipient_id=repeat('b',32)) FROM net.dan_course_songs`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	exec(`UPDATE official.chart_difficulties SET content_hash='v2:'||repeat('1',64) WHERE side='p1'`)
	if got := songs(); got != "1 0 t f, 2 0 t f, 3 0 t f, 3 1 t f | 0" {
		t.Fatal("another side:", got)
	}
	exec(`UPDATE official.chart_difficulties SET content_hash='v2:'||repeat('1',64) WHERE side='single'`)
	if got := songs(); got != "1 0 t t, 2 0 f f, 3 0 f f, 3 1 t f | 1" {
		t.Fatal("new content:", got)
	}
	exec(`DELETE FROM official.chart_difficulties; DELETE FROM fanmade.chart_difficulties`)
	if got := songs(); got != "1 0 t t, 2 0 f f, 3 0 f f, 3 1 f f | 1" {
		t.Fatal("gone:", got)
	}
}

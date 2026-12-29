package httpapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"ourtaiko.dev/net/internal/apidoc"
	"ourtaiko.dev/net/internal/notices"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/comments"
	"ourtaiko.dev/net/internal/web"
)

func TestChartVotes(t *testing.T) { bothSources(t, testChartVotes) }

func testChartVotes(t *testing.T, w interactionWorld) {
	c, song := w.c, w.chart(w.song)
	var v VoteResult
	if code := c.do("", "PUT", song+"/vote", `{"value":1}`, nil); code != 401 {
		t.Fatal("guest vote", code)
	}
	for _, body := range []string{`{"value":2}`, `{}`, `{"value":"1"}`} {
		if code := c.do("alice", "PUT", song+"/vote", body, nil); code != 400 {
			t.Fatal("invalid vote accepted", body, code)
		}
	}
	for _, path := range []string{"/api/charts/999999/vote", "/api/charts/song/vote"} {
		if code := c.do("alice", "PUT", path, `{"value":1}`, nil); code != 404 {
			t.Fatal("missing chart", path, code)
		}
	}
	c.do("alice", "PUT", song+"/vote", `{"value":1}`, &v)
	c.do("alice", "PUT", song+"/vote", `{"value":1}`, &v)
	c.do("bob", "PUT", song+"/vote", `{"value":1}`, &v)
	if v.Score != 2 || v.Upvotes != 2 || v.MyVote != 1 {
		t.Fatalf("repeated vote counted twice: %+v", v)
	}
	c.do("bob", "PUT", song+"/vote", `{"value":-1}`, &v)
	if v.Score != 1 || v.Upvotes != 1 || v.Downvotes != 1 || v.MyVote != -1 {
		t.Fatalf("changed vote: %+v", v)
	}
	c.do("bob", "PUT", song+"/vote", `{"value":0}`, &v)
	if v.Score != 1 || v.Downvotes != 0 || v.MyVote != 0 {
		t.Fatalf("withdrawn vote: %+v", v)
	}
	var chart Chart
	c.do("alice", "GET", song+"?by=id", "", &chart)
	if chart.Score != 1 || chart.MyVote != 1 || chart.Upvotes != 1 {
		t.Fatalf("detail: %+v %+v", chart.Score, chart.MyVote)
	}
	c.do("", "GET", song+"?by=id", "", &chart)
	if chart.MyVote != 0 || chart.Score != 1 {
		t.Fatal("guest detail", chart.MyVote)
	}
	// "top" puts the voted older chart first; the default order is newest first.
	for order, first := range map[string]string{"": w.other, "top": w.song, "hot": w.song, "comments": w.other} {
		var list struct{ Items []Chart }
		if code := c.do("", "GET", "/api/charts?order="+order, "", &list); code != 200 || len(list.Items) != 2 || list.Items[0].ID != first {
			t.Fatal("order", order, code, list.Items)
		}
	}
	// "hot": one upvote outweighs two days but not three, and a 何意味 takes nothing off.
	hot := func(first, about string) {
		t.Helper()
		var list struct{ Items []Chart }
		if code := c.do("", "GET", "/api/charts?order=hot", "", &list); code != 200 || len(list.Items) != 2 || list.Items[0].ID != first {
			t.Fatal(about, code, list.Items)
		}
	}
	c.do("bob", "PUT", song+"/vote", `{"value":-1}`, nil)
	hot(w.song, "hot after a 何意味")
	if _, err := w.s.DB.Exec(context.Background(), `UPDATE charts SET created_at=created_at-interval '1 day',published_at=published_at-interval '1 day' WHERE id=$1`, w.song); err != nil {
		t.Fatal(err)
	}
	hot(w.other, "hot after a day more")
}

func TestCommentThreads(t *testing.T) { bothSources(t, testCommentThreads) }

func testCommentThreads(t *testing.T, w interactionWorld) {
	c, s, song := w.c, w.s, w.chart(w.song)
	ctx := context.Background()
	post := func(user, chart, body string, parent string) Comment {
		t.Helper()
		payload := map[string]any{"body": body}
		if parent != "" {
			payload["parentId"] = parent
		}
		raw, _ := json.Marshal(payload)
		var out Comment
		if code := c.do(user, "POST", chart+"/comments", string(raw), &out); code != 201 {
			t.Fatal("post", body, code)
		}
		return out
	}
	if code := c.do("", "POST", song+"/comments", `{"body":"hi"}`, nil); code != 401 {
		t.Fatal("guest comment", code)
	}
	for _, body := range []string{`{"body":"   "}`, `{"body":"a\u0000b"}`, `{"body":"` + strings.Repeat("长", 10001) + `"}`} {
		if code := c.do("alice", "POST", song+"/comments", body, nil); code != 400 {
			t.Fatal("invalid body accepted", len(body), code)
		}
	}
	long := post("alice", song, strings.Repeat("长", 10000), "")
	if long.Score != 1 || long.MyVote != 1 || long.Author != "alice" || long.ChartID != w.song {
		t.Fatalf("own comment not self-upvoted: %+v", long)
	}
	top := post("alice", song, " First\r\nline ", "")
	if top.Body != "First\nline" || top.Depth != 0 {
		t.Fatalf("body not normalized: %q", top.Body)
	}
	reply := post("bob", song, "reply", top.ID)
	deep := post("owner", song, "deeper", reply.ID)
	if deep.Depth != 2 || *deep.ParentID != reply.ID {
		t.Fatalf("nested reply: %+v", deep)
	}
	if code := c.do("bob", "POST", w.chart(w.other)+"/comments", `{"body":"x","parentId":"`+top.ID+`"}`, nil); code != 404 {
		t.Fatal("reply across charts", code)
	}
	// Bob's 何意味 takes nothing off the long comment; the owner's upvote puts the first ahead.
	var v VoteResult
	c.do("bob", "PUT", "/api/comments/"+long.ID+"/vote", `{"value":-1}`, &v)
	if v.Score != 1 || v.Upvotes != 1 || v.Downvotes != 1 {
		t.Fatalf("comment vote without separate counts: %+v", v)
	}
	c.do("owner", "PUT", "/api/comments/"+top.ID+"/vote", `{"value":1}`, &v)
	if v.Score != 2 || v.MyVote != 1 {
		t.Fatalf("comment vote: %+v", v)
	}
	var page CommentPage
	c.do("bob", "GET", song+"/comments", "", &page)
	if page.Total != 2 || page.CommentCount != 4 || len(page.Items) != 2 || page.Items[0].ID != top.ID {
		t.Fatalf("best page: %+v", page)
	}
	if got := page.Items[0]; len(got.Replies) != 1 || got.Replies[0].ID != reply.ID || len(got.Replies[0].Replies) != 1 || got.Replies[0].Replies[0].Author != "owner" || got.Replies[0].MyVote != 1 {
		t.Fatalf("tree: %+v", got.Replies)
	}
	if got := page.Items[1]; got.MyVote != -1 || got.Upvotes != 1 || got.Downvotes != 1 || got.Score != 1 {
		t.Fatalf("viewer's downvote not reported: %+v", got)
	}
	for sort, first := range map[string]string{"new": top.ID, "old": long.ID, "top": top.ID, "controversial": long.ID} {
		c.do("", "GET", song+"/comments?sort="+sort, "", &page)
		if page.Items[0].ID != first {
			t.Fatal("sort", sort)
		}
	}
	if code := c.do("", "GET", song+"/comments?sort=hot", "", nil); code != 400 {
		t.Fatal("unknown sort", code)
	}
	var chart Chart
	c.do("", "GET", song+"?by=id", "", &chart)
	if chart.CommentCount != 4 {
		t.Fatal("chart comment count", chart.CommentCount)
	}

	// Permalink of the middle reply contains its subtree only.
	var thread struct{ Item Comment }
	c.do("", "GET", "/api/comments/"+reply.ID, "", &thread)
	if thread.Item.ID != reply.ID || thread.Item.ChartID != w.song || len(thread.Item.Replies) != 1 || thread.Item.Replies[0].ID != deep.ID {
		t.Fatalf("permalink: %+v", thread.Item)
	}

	// Editing: only the author, and the edit is marked.
	if code := c.do("alice", "PATCH", "/api/comments/"+reply.ID, `{"body":"hijack"}`, nil); code != 403 {
		t.Fatal("edit by another user", code)
	}
	var edited Comment
	c.do("bob", "PATCH", "/api/comments/"+reply.ID, `{"body":"reply, edited"}`, &edited)
	if edited.Body != "reply, edited" || edited.EditedAt == nil {
		t.Fatalf("edit: %+v", edited)
	}

	// Notifications: alice got bob's reply; owner got alice's top-level comments.
	var unread map[string]int
	c.do("alice", "GET", "/api/me/notifications/unread", "", &unread)
	if unread["count"] != 1 {
		t.Fatal("alice unread", unread)
	}
	var notes notices.NotificationPage
	c.do("owner", "GET", "/api/me/notifications", "", &notes)
	if notes.Total != 2 || notes.Unread != 2 || notes.Items[0].Kind != "chart_comment" || notes.Items[0].Read ||
		notes.Items[0].Actor == nil || notes.Items[0].Actor.Nickname != "alice" || notes.Items[0].Chart.ID != w.song || notes.Items[0].Comment.ID != top.ID {
		t.Fatalf("owner notifications: %+v", notes)
	}
	if code := c.do("owner", "POST", "/api/me/notifications/read", `{}`, nil); code != 200 {
		t.Fatal("mark all read", code)
	}
	c.do("owner", "GET", "/api/me/notifications/unread", "", &unread)
	if unread["count"] != 0 {
		t.Fatal("still unread", unread)
	}

	// Deleting a comment with replies keeps an anonymous placeholder.
	if code := c.do("alice", "DELETE", "/api/comments/"+reply.ID, "", nil); code != 403 {
		t.Fatal("delete by another user", code)
	}
	c.do("bob", "DELETE", "/api/comments/"+reply.ID, "", nil)
	c.do("", "GET", song+"/comments?sort=new", "", &page)
	placeholder := page.Items[0].Replies[0]
	if !placeholder.Deleted || placeholder.Body != "" || placeholder.AuthorID != "" || placeholder.Author != "" || len(placeholder.Replies) != 1 {
		t.Fatalf("placeholder: %+v", placeholder)
	}
	if code := c.do("alice", "POST", song+"/comments", `{"body":"x","parentId":"`+reply.ID+`"}`, nil); code != 409 {
		t.Fatal("reply to deleted comment", code)
	}
	if code := c.do("alice", "PUT", "/api/comments/"+reply.ID+"/vote", `{"value":1}`, nil); code != 409 {
		t.Fatal("vote on deleted comment", code)
	}
	c.do("alice", "GET", "/api/me/notifications/unread", "", &unread)
	if unread["count"] != 0 {
		t.Fatal("notice of a deleted reply", unread)
	}
	// An administrator removes the last reply; the empty placeholder above goes too.
	var removed map[string]bool
	c.do("admin", "DELETE", "/api/comments/"+deep.ID, "", &removed)
	if !removed["purged"] {
		t.Fatal("leaf not purged")
	}
	var n int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM comments WHERE id=ANY($1)`, []string{reply.ID, deep.ID}).Scan(&n); err != nil || n != 0 {
		t.Fatal("placeholder chain kept", n, err)
	}
	c.do("", "GET", song+"/comments", "", &page)
	if page.CommentCount != 2 || page.Items[0].ReplyCount != 0 {
		t.Fatalf("counters after purge: %+v", page)
	}
	// Removal by an administrator keeps replies under a "removed" placeholder.
	post("bob", song, "under", long.ID)
	c.do("admin", "DELETE", "/api/comments/"+long.ID, "", nil)
	c.do("alice", "GET", "/api/me/notifications?filter=unread", "", &notes)
	if notes.Total != 2 || notes.Items[0].Kind != "comment_removed" || notes.Items[0].Actor != nil || notes.Items[0].Chart.ID != w.song || notes.Items[1].Kind != "comment_reply" {
		t.Fatalf("removal notice: %+v", notes)
	}
	c.do("", "GET", song+"/comments?sort=old", "", &page)
	if !page.Items[0].Removed || page.Items[0].Body != "" {
		t.Fatalf("removed placeholder: %+v", page.Items[0])
	}

	// History lists live comments only.
	alice := testUsers["alice"].ID
	var history CommentList
	c.do("", "GET", "/api/users/"+alice+"/comments", "", &history)
	if history.Total != 1 || history.Items[0].ID != top.ID || history.Items[0].ChartID != w.song {
		t.Fatalf("history: %+v", history)
	}

	// A deleted chart keeps its comments and votes, which are shown no more.
	if code := c.do("owner", "DELETE", song, "", nil); code != 200 {
		t.Fatal("delete chart", code)
	}
	if c.do("", "GET", "/api/users/"+alice+"/comments", "", &history); history.Total != 0 {
		t.Fatalf("history of a deleted chart: %+v", history)
	}
	if code := c.do("", "GET", song+"/comments", "", nil); code != 404 {
		t.Fatal("comments of a deleted chart", code)
	}
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM comments`).Scan(&n); err != nil || n == 0 {
		t.Fatal("comments lost with a deleted chart", n, err)
	}
	// They go when its row does.
	purge(t, s, w.song)
	for _, table := range []string{"comments", "comment_votes", "chart_votes", "chart_stats"} {
		if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&n); err != nil || n != 0 {
			t.Fatal(table, "left after chart deletion", n, err)
		}
	}
}

func TestCommentBurstLimit(t *testing.T) { bothSources(t, testCommentBurstLimit) }

func testCommentBurstLimit(t *testing.T, w interactionWorld) {
	for i := 0; i < comments.Burst; i++ {
		if code := w.c.do("alice", "POST", w.chart(w.song)+"/comments", `{"body":"spam"}`, nil); code != 201 {
			t.Fatal("comment", i, code)
		}
	}
	if code := w.c.do("alice", "POST", w.chart(w.song)+"/comments", `{"body":"spam"}`, nil); code != 429 {
		t.Fatal("burst not limited", code)
	}
}

// Concurrent votes on the same chart and comment neither deadlock nor drift.
func TestConcurrentVotes(t *testing.T) { bothSources(t, testConcurrentVotes) }

func testConcurrentVotes(t *testing.T, w interactionWorld) {
	c := w.c
	var comment Comment
	if code := c.do("owner", "POST", w.chart(w.song)+"/comments", `{"body":"vote here"}`, &comment); code != 201 {
		t.Fatal("comment", code)
	}
	var wg sync.WaitGroup
	codes := make(chan int, 64)
	for _, user := range []string{"owner", "alice", "bob", "admin"} {
		for _, path := range []string{w.chart(w.song) + "/vote", "/api/comments/" + comment.ID + "/vote"} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for _, value := range []string{"1", "-1", "0", "-1"} {
					codes <- c.do(user, "PUT", path, `{"value":`+value+`}`, nil)
				}
			}()
		}
	}
	wg.Wait()
	close(codes)
	for code := range codes {
		if code != 200 {
			t.Fatal("concurrent vote", code)
		}
	}
	var up, down, cup, cdown int
	ctx := context.Background()
	if err := w.s.DB.QueryRow(ctx, `SELECT upvotes,downvotes FROM chart_stats WHERE chart_id=$1`, w.song).Scan(&up, &down); err != nil || up != 0 || down != 4 {
		t.Fatal("chart tally", up, down, err)
	}
	if err := w.s.DB.QueryRow(ctx, `SELECT upvotes,downvotes FROM comments WHERE id=$1`, comment.ID).Scan(&cup, &cdown); err != nil || cup != 0 || cdown != 4 {
		t.Fatal("comment tally", cup, cdown, err)
	}
}

func TestNotificationCenter(t *testing.T) { bothSources(t, testNotificationCenter) }

func testNotificationCenter(t *testing.T, w interactionWorld) {
	c, s, song := w.c, w.s, w.chart(w.song)
	ctx := context.Background()
	var comment Comment
	c.do("alice", "POST", song+"/comments", `{"body":"hello"}`, &comment)
	var notes notices.NotificationPage
	c.do("owner", "GET", "/api/me/notifications", "", &notes)
	if len(notes.Items) != 1 {
		t.Fatal("no notice", notes)
	}
	path := "/api/me/notifications/" + notes.Items[0].ID
	// Only the recipient can see or change a notice.
	if code := c.do("bob", "PATCH", path, `{"read":true}`, nil); code != 404 {
		t.Fatal("foreign mark", code)
	}
	if code := c.do("bob", "DELETE", path, "", nil); code != 404 {
		t.Fatal("foreign dismiss", code)
	}
	c.do("owner", "PATCH", path, `{"read":true}`, nil)
	c.do("owner", "GET", "/api/me/notifications?filter=unread", "", &notes)
	if notes.Total != 0 || notes.Unread != 0 {
		t.Fatal("read notice listed as unread", notes)
	}
	c.do("owner", "PATCH", path, `{"read":false}`, nil)
	c.do("owner", "GET", "/api/me/notifications?filter=unread", "", &notes)
	if notes.Total != 1 {
		t.Fatal("marked unread again", notes)
	}
	if code := c.do("owner", "DELETE", path, "", nil); code != 200 {
		t.Fatal("dismiss", code)
	}
	c.do("owner", "GET", "/api/me/notifications", "", &notes)
	if notes.Total != 0 {
		t.Fatal("dismissed notice listed", notes)
	}

	// Muting a kind stops new notices of that kind only.
	if code := c.do("owner", "PUT", "/api/me/notification-settings", `{"nope":false}`, nil); code != 400 {
		t.Fatal("unknown kind accepted", code)
	}
	var settings struct{ Items []notices.NotificationSetting }
	c.do("owner", "PUT", "/api/me/notification-settings", `{"chart_comment":false}`, &settings)
	if len(settings.Items) != len(w.s.notices().Kinds) || settings.Items[1].Kind != "chart_comment" || settings.Items[1].Enabled || !settings.Items[0].Enabled {
		t.Fatalf("settings: %+v", settings)
	}
	c.do("bob", "POST", song+"/comments", `{"body":"muted"}`, nil)
	c.do("owner", "GET", "/api/me/notifications", "", &notes)
	if notes.Total != 0 {
		t.Fatal("muted kind delivered", notes)
	}
	c.do("owner", "PUT", "/api/me/notification-settings", `{"chart_comment":true}`, &settings)
	if !settings.Items[1].Enabled {
		t.Fatal("not re-enabled")
	}

	// The fifth upvote (the author's own counts as on Reddit) notifies once,
	// even when a vote is withdrawn and cast again; it names no voter.
	if _, err := s.DB.Exec(ctx, `INSERT INTO users(id) VALUES('77777777777777777777777777777777')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(ctx, `INSERT INTO comment_votes(comment_id,user_id,value) VALUES($1,'77777777777777777777777777777777',1)`, comment.ID); err != nil {
		t.Fatal(err)
	}
	for _, vote := range []struct{ user, value string }{{"owner", "1"}, {"bob", "1"}, {"admin", "1"}, {"bob", "0"}, {"bob", "1"}} {
		if code := c.do(vote.user, "PUT", "/api/comments/"+comment.ID+"/vote", `{"value":`+vote.value+`}`, nil); code != 200 {
			t.Fatal("vote", code)
		}
	}
	c.do("alice", "GET", "/api/me/notifications", "", &notes)
	if notes.Total != 1 || notes.Items[0].Kind != "comment_upvotes" || notes.Items[0].Data["upvotes"] != float64(5) || notes.Items[0].Comment.Excerpt != "hello" || notes.Items[0].Actor != nil {
		t.Fatalf("milestone: %+v", notes)
	}

	// Hiding the chart hides its notices, and so does deleting it.
	if _, err := s.DB.Exec(ctx, `UPDATE charts SET status='hidden' WHERE id=$1`, w.song); err != nil {
		t.Fatal(err)
	}
	var unread map[string]int
	c.do("alice", "GET", "/api/me/notifications/unread", "", &unread)
	if unread["count"] != 0 {
		t.Fatal("notice of a hidden chart", unread)
	}
	if _, err := s.DB.Exec(ctx, `UPDATE charts SET status='published' WHERE id=$1`, w.song); err != nil {
		t.Fatal(err)
	}
	c.do("owner", "DELETE", song, "", nil)
	if c.do("alice", "GET", "/api/me/notifications/unread", "", &unread); unread["count"] != 0 {
		t.Fatal("notice of a deleted chart", unread)
	}
	if c.do("alice", "GET", "/api/me/notifications", "", &notes); notes.Total != 0 {
		t.Fatalf("notices of a deleted chart: %+v", notes)
	}
}

func TestNotificationPrune(t *testing.T) { bothSources(t, testNotificationPrune) }

func testNotificationPrune(t *testing.T, w interactionWorld) {
	ctx := context.Background()
	alice := testUsers["alice"].ID
	_, err := w.s.DB.Exec(ctx, `INSERT INTO notifications(id,recipient_id,kind,created_at,read_at) VALUES
	 ('old-read',$1,'chart_upvotes',now()-interval '100 days',now()-interval '91 days'),
	 ('recent-read',$1,'chart_upvotes',now()-interval '100 days',now()-interval '10 days'),
	 ('old-unread',$1,'chart_upvotes',now()-interval '400 days',NULL),
	 ('unread',$1,'chart_upvotes',now()-interval '200 days',NULL)`, alice)
	if err != nil {
		t.Fatal(err)
	}
	if err = w.s.notices().Prune(ctx); err != nil {
		t.Fatal(err)
	}
	rows, _ := w.s.DB.Query(ctx, `SELECT id FROM notifications ORDER BY id`)
	kept, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || strings.Join(kept, ",") != "recent-read,unread" {
		t.Fatal("pruned", kept, err)
	}
}

// GET /charts/{id}: by=number finds the chart's number, by=id its ID, by=nijiiro its Nijiiro
// ID; without by the form decides between the first two.
func TestChartDetailBy(t *testing.T) { bothSources(t, testChartDetailBy) }

func testChartDetailBy(t *testing.T, w interactionWorld) {
	c, s := w.c, w.s
	ctx := context.Background()
	var song, other Chart
	if code := c.do("", "GET", w.chart(w.song)+"?by=id", "", &song); code != 200 || song.ID != w.song || song.NumberID <= 0 {
		t.Fatal("by=id", code, song.ID, song.NumberID)
	}
	// A new chart takes the next number.
	c.do("", "GET", w.chart(w.other)+"?by=id", "", &other)
	if other.NumberID != song.NumberID+1 {
		t.Fatal("numbers", song.NumberID, other.NumberID)
	}
	number := w.chart(strconv.FormatInt(song.NumberID, 10))
	for _, path := range []string{number, number + "?by=number"} {
		var found Chart
		if code := c.do("", "GET", path, "", &found); code != 200 || found.ID != w.song || found.NumberID != song.NumberID {
			t.Fatal("by number", path, code, found.ID)
		}
	}
	// Without by, a value in the form of an ID (32 hex digits, even all digits) is an ID,
	// anything else a number.
	for _, id := range []string{"0123456789abcdef0123456789abcdef", "12345678901234567890123456789012"} {
		w.addChart(t, id, "Hex")
		var found Chart
		if code := c.do("", "GET", w.chart(id), "", &found); code != 200 || found.ID != id {
			t.Fatal("ID without by", id, code, found.ID)
		}
		if code := c.do("", "GET", w.chart(id)+"?by=number", "", nil); code != 404 {
			t.Fatal("ID by number", id, code)
		}
	}
	for path, want := range map[string]int{
		w.chart(w.song):                200, // without by, the form tells
		w.chart(w.song) + "?by=number": 404,
		number + "?by=id":              404, // a number is not an ID
		w.chart("song"):                404, // neither an ID's form nor a number
		w.chart("0"):                   404,
		w.chart("01"):                  404,
		w.chart("99999999"):            404,
		w.chart(w.song) + "?by=title":  400,
		w.chart(w.song) + "?by=id&x=1": 200,
	} {
		if code := c.do("", "GET", path, "", nil); code != want {
			t.Fatal(path, code, "want", want)
		}
	}
	// by=nijiiro reads {id} as the Nijiiro ID, which is another number than the chart's own:
	// Other takes Song's number as its Nijiiro ID.
	setNijiiro := func(id string) error {
		_, err := s.DB.Exec(ctx, `UPDATE charts SET nijiiro_id=$2 WHERE id=$1`, id, song.NumberID)
		return err
	}
	if err := setNijiiro(w.other); err != nil {
		t.Fatal(err)
	}
	var mapped Chart
	if code := c.do("", "GET", number+"?by=nijiiro", "", &mapped); code != 200 || mapped.ID != w.other || mapped.NijiiroID == nil || int64(*mapped.NijiiroID) != song.NumberID {
		t.Fatal("by=nijiiro", code, mapped.ID)
	}
	if code := c.do("", "GET", number, "", &mapped); code != 200 || mapped.ID != w.song || mapped.NijiiroID != nil {
		t.Fatal("number beside a Nijiiro ID", code, mapped.ID)
	}
	for path, want := range map[string]int{
		w.chart("99999999") + "?by=nijiiro":    404,
		w.chart("0") + "?by=nijiiro":           404,
		w.chart("01") + "?by=nijiiro":          404,
		w.chart("99999999999") + "?by=nijiiro": 404, // past int4
		w.chart(w.other) + "?by=nijiiro":       404,
	} {
		if code := c.do("", "GET", path, "", nil); code != want {
			t.Fatal(path, code, "want", want)
		}
	}
	// A Nijiiro ID names one chart: the index refuses a second.
	if err := setNijiiro(w.song); !nijiiroConflict(err) {
		t.Fatal("shared Nijiiro ID", err)
	}
	taken := `{"nijiiroId":` + strconv.FormatInt(song.NumberID, 10) + `}`
	if !s.source().Official {
		// Only the official source's songs are given one: no request sets or clears it here.
		for _, body := range []string{taken, `{"nijiiroId":7}`, `{"nijiiroId":null}`} {
			if code := c.do("owner", "PATCH", w.chart(w.other), body, nil); code != 422 {
				t.Fatal("PATCH", body, code)
			}
		}
		if code := c.do("", "GET", number+"?by=nijiiro", "", &mapped); code != 200 || mapped.ID != w.other {
			t.Fatal("Nijiiro ID after refused edits", code, mapped.ID)
		}
		return
	}
	// On the official source an edit sets it, and refuses one another chart has.
	if code := c.do("owner", "PATCH", w.chart(w.song), taken, nil); code != 409 {
		t.Fatal("taken Nijiiro ID", code)
	}
	// Its own chart keeps it, and a cleared one is free again.
	if code := c.do("owner", "PATCH", w.chart(w.other), taken, nil); code != 200 {
		t.Fatal("own Nijiiro ID", code)
	}
	if code := c.do("owner", "PATCH", w.chart(w.other), `{"nijiiroId":null}`, nil); code != 200 {
		t.Fatal("clear Nijiiro ID", code)
	}
	if code := c.do("owner", "PATCH", w.chart(w.song), taken, &mapped); code != 200 || mapped.NijiiroID == nil || int64(*mapped.NijiiroID) != song.NumberID {
		t.Fatal("freed Nijiiro ID", code)
	}
}

// An administrator deleting someone's public playlist tells its owner.
func TestPlaylistRemovedNotice(t *testing.T) {
	w := interactionWorldOf(t, Official)
	c := w.c
	var p struct{ ID string }
	if code := c.do("alice", "POST", "/api/playlists", `{"name":"Mix","public":true}`, &p); code != 201 {
		t.Fatal("create playlist", code)
	}
	if code := c.do("admin", "DELETE", "/api/playlists/"+p.ID, "", nil); code != 200 {
		t.Fatal("admin delete", code)
	}
	var notes notices.NotificationPage
	c.do("alice", "GET", "/api/me/notifications", "", &notes)
	if notes.Total != 1 || notes.Items[0].Kind != "playlist_removed" || notes.Items[0].Data["name"] != "Mix" || notes.Items[0].Actor != nil {
		t.Fatalf("notice %+v", notes)
	}
}

// Only administrators upload; an owner who is not one may still manage their charts.
func TestUploadPermission(t *testing.T) {
	w := interactionWorldOf(t, Official)
	for name, want := range map[string]bool{"owner": false, "admin": true, "alice": false} {
		if code := w.c.do(name, "POST", "/api/charts", "", nil); (code == 403) == want {
			t.Fatalf("%s upload status %d", name, code)
		}
	}
}

// Playlists have 32-hex IDs (R052) through creation, items, order, favorites and detail.
func TestPlaylistIDs(t *testing.T) {
	w := interactionWorldOf(t, Official)
	c := w.c
	var p Playlist
	if code := c.do("owner", "POST", "/api/playlists", `{"name":"P","public":true}`, &p); code != 201 || !validID(p.ID) {
		t.Fatal("create", code, p.ID)
	}
	path := "/api/playlists/" + p.ID
	for _, chart := range []string{w.song, w.other} {
		if code := c.do("owner", "PUT", path+"/items/"+chart, "", nil); code != 201 {
			t.Fatal("add", chart, code)
		}
	}
	if code := c.do("owner", "PUT", path+"/order", `{"chartIds":["`+w.other+`","`+w.song+`"]}`, nil); code != 200 {
		t.Fatal("order", code)
	}
	var detail Playlist
	if code := c.do("", "GET", path, "", &detail); code != 200 || len(detail.Charts) != 2 || detail.Charts[0].ID != w.other {
		t.Fatal("detail", code, detail.Charts)
	}
	if code := c.do("alice", "PUT", path+"/favorite", "", nil); code != 200 {
		t.Fatal("favorite", code)
	}
	var mine MyPlaylists
	if code := c.do("alice", "GET", "/api/me/playlists", "", &mine); code != 200 || len(mine.Favorites) != 1 || mine.Favorites[0].ID != p.ID {
		t.Fatal("favorites", code, mine.Favorites)
	}
	if code := c.do("owner", "PATCH", path, `{"name":"Q"}`, &detail); code != 200 || detail.ID != p.ID || detail.Name != "Q" {
		t.Fatal("edit", code, detail.ID)
	}
	for _, other := range []string{"1", "0123456789ABCDEF0123456789ABCDEF", web.NewID()} {
		if code := c.do("", "GET", "/api/playlists/"+other, "", nil); code != 404 {
			t.Fatal("missing playlist", other, code)
		}
	}
	if code := c.do("owner", "DELETE", path+"/items/"+w.song, "", nil); code != 200 {
		t.Fatal("remove", code)
	}
	if code := c.do("owner", "DELETE", path, "", nil); code != 200 {
		t.Fatal("delete", code)
	}
}

// gameCalls signs alice in to the game: her token, and requests as the game sends them, with a
// token or ("") without one.
func gameCalls(t *testing.T, w interactionWorld) (string, func(bearer, method, path, body string, out any) int) {
	t.Helper()
	token := web.NewID() + web.NewID()
	if _, err := w.s.DB.Exec(context.Background(), `INSERT INTO test_sessions(token_hash,user_id,csrf_token,expires_at) VALUES($1,$2,'',now()+interval '1 day')`,
		web.Hash("game:"+token), testUsers["alice"].ID); err != nil {
		t.Fatal(err)
	}
	handler := apidoc.Source(t, w.s.Handler())
	return token, func(bearer, method, path, body string, out any) int {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		if out != nil && rec.Code < 300 {
			if e := json.Unmarshal(rec.Body.Bytes(), out); e != nil {
				t.Fatal(e)
			}
		}
		return rec.Code
	}
}

func TestGameChartVote(t *testing.T) { bothSources(t, testGameChartVote) }

// The game's own two calls: a player's vote on a chart, read and given with the game's token.
func testGameChartVote(t *testing.T, w interactionWorld) {
	token, call := gameCalls(t, w)
	path := "/api/game/charts/" + w.song + "/vote"
	var mine struct{ MyVote *int }
	if code := call("", "GET", path, "", nil); code != 401 {
		t.Fatal("guest read", code)
	}
	if code := call("", "PUT", path, `{"value":1}`, nil); code != 401 {
		t.Fatal("guest vote", code)
	}
	if code := call(token, "GET", "/api/game/charts/999999/vote", "", nil); code != 404 {
		t.Fatal("missing chart", code)
	}
	if code := call(token, "GET", path, "", &mine); code != 200 || mine.MyVote == nil || *mine.MyVote != 0 {
		t.Fatal("no vote yet", code, mine.MyVote)
	}
	var v VoteResult
	if code := call(token, "PUT", path, `{"value":-1}`, &v); code != 200 || v.MyVote != -1 || v.Downvotes != 1 {
		t.Fatalf("game vote: %d %+v", code, v)
	}
	if code := call(token, "GET", path, "", &mine); code != 200 || *mine.MyVote != -1 {
		t.Fatal("vote read back", code, *mine.MyVote)
	}
	// The website shows the same vote.
	var chart Chart
	w.c.do("alice", "GET", w.chart(w.song)+"?by=id", "", &chart)
	if chart.MyVote != -1 || chart.Downvotes != 1 {
		t.Fatalf("website: %+v %+v", chart.MyVote, chart.Downvotes)
	}
}

func TestGamePlaylistItems(t *testing.T) { bothSources(t, testGamePlaylistItems) }

// The game's own two calls: which of a player's playlists have a chart, and adding it to one.
func testGamePlaylistItems(t *testing.T, w interactionWorld) {
	token, call := gameCalls(t, w)
	var mine, theirs Playlist
	if code := w.c.do("alice", "POST", "/api/playlists", `{"name":"Mine"}`, &mine); code != 201 {
		t.Fatal("create", code)
	}
	if code := w.c.do("owner", "POST", "/api/playlists", `{"name":"Theirs","public":true}`, &theirs); code != 201 {
		t.Fatal("create", code)
	}
	list, item := "/api/game/me/playlists?chart="+w.song, "/api/game/playlists/"+mine.ID+"/items/"
	if code := call("", "GET", list, "", nil); code != 401 {
		t.Fatal("guest read", code)
	}
	if code := call("", "PUT", item+w.song, "", nil); code != 401 {
		t.Fatal("guest addition", code)
	}
	// contains reads the list, which has the empty playlist too, and nobody else's.
	contains := func() bool {
		t.Helper()
		var own MyPlaylists
		if code := call(token, "GET", list, "", &own); code != 200 || len(own.Owned) != 1 || own.Owned[0].ID != mine.ID || own.Owned[0].ContainsChart == nil {
			t.Fatalf("own playlists: %d %+v", code, own)
		}
		return *own.Owned[0].ContainsChart
	}
	if contains() {
		t.Fatal("an empty playlist has the chart")
	}
	var added addPlaylistItemResponse
	if code := call(token, "PUT", item+w.song, "", &added); code != 201 || !added.Added || added.ItemCount != 1 {
		t.Fatalf("addition: %d %+v", code, added)
	}
	if !contains() {
		t.Fatal("the added chart is not in the playlist")
	}
	if code := call(token, "PUT", item+w.song, "", &added); code != 200 || added.Added || added.ItemCount != 1 {
		t.Fatalf("repeated addition: %d %+v", code, added)
	}
	if code := call(token, "PUT", item+"999999", "", nil); code != 404 {
		t.Fatal("missing chart", code)
	}
	if code := call(token, "PUT", "/api/game/playlists/"+theirs.ID+"/items/"+w.song, "", nil); code != 403 {
		t.Fatal("someone else's playlist", code)
	}
}

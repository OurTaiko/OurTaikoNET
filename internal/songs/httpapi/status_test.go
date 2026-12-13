package httpapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"ourtaiko.dev/net/internal/web"
)

// A chart that is not published is there for its owners and the source's managers alone: anyone
// else, the chart list and the game find nothing, as for a deleted chart, while its owners read
// it, its files and its versions, find it in their own list, and change it as any other.
func TestChartStatusVisibility(t *testing.T) { bothSources(t, testChartStatusVisibility) }

func testChartStatusVisibility(t *testing.T, w interactionWorld) {
	c, s, ctx := w.c, w.s, context.Background()
	for _, status := range []string{"draft", "hidden", "hidden-by-admin"} {
		t.Run(status, func(t *testing.T) {
			if _, e := s.DB.Exec(ctx, `UPDATE charts SET status=$2,published_at=CASE WHEN $2='draft' THEN NULL ELSE now() END WHERE id=$1`, w.song, status); e != nil {
				t.Fatal(e)
			}
			resetRateLimit(s)
			paths := []string{w.chart(w.song), w.chart(w.song) + "/versions"}
			if !s.source().Official {
				paths = append(paths, w.chart(w.song)+"/resources", w.chart(w.song)+"/tja")
			}
			// The test's files are not stored: a TJA that is found fails to be read.
			for _, path := range paths {
				for user, finds := range map[string]bool{"": false, "alice": false, "owner": true, "admin": true} {
					if code := c.do(user, "GET", path, "", nil); (code != 404) != finds {
						t.Fatal(path, "as", user, code)
					}
				}
			}
			var chart Chart
			if code := c.do("owner", "GET", w.chart(w.song), "", &chart); code != 200 || chart.Status != status || (chart.PublishedAt == nil) != (status == "draft") {
				t.Fatal(code, chart.Status, chart.PublishedAt)
			}
			// The lists of everyone, and the owner's own unless asked.
			var list struct {
				Items []Chart
				Total int
			}
			for user, path := range map[string]string{"": "/api/charts", "owner": "/api/me/charts", "admin": "/api/charts?q=Song"} {
				if code := c.do(user, "GET", path, "", &list); code != 200 {
					t.Fatal(path, code, list.Total)
				}
				for _, item := range list.Items {
					if item.ID == w.song {
						t.Fatal(path, "lists it")
					}
				}
			}
			if code := c.do("owner", "GET", "/api/me/charts?status="+status, "", &list); code != 200 || list.Total != 1 || list.Items[0].ID != w.song || list.Items[0].Status != status {
				t.Fatal(code, list)
			}
			if code := c.do("owner", "GET", "/api/me/charts?status=all", "", &list); code != 200 || list.Total != 2 {
				t.Fatal(code, list)
			}
			if code := c.do("alice", "GET", "/api/me/charts?status=all", "", &list); code != 200 || list.Total != 0 {
				t.Fatal(code, list)
			}
			// Changed by its owner as any other; to anyone else it is not there.
			if code := c.do("alice", "PATCH", w.chart(w.song), `{"description":"Mine"}`, nil); code != 404 {
				t.Fatal("stranger's edit", code)
			}
			if code := c.do("alice", "DELETE", w.chart(w.song), `{}`, nil); code != 404 {
				t.Fatal("stranger's delete", code)
			}
			if code := c.do("owner", "PATCH", w.chart(w.song), `{"description":"`+status+`"}`, &chart); code != 200 || chart.Description != status || chart.Status != status {
				t.Fatal("owner's edit", code, chart.Status)
			}
			// Nothing to vote, comment or play on.
			if code := c.do("alice", "PUT", w.chart(w.song)+"/vote", `{"value":1}`, nil); code != 404 {
				t.Fatal("vote", code)
			}
			if code := c.do("alice", "GET", w.chart(w.song)+"/leaderboard", "", nil); code != 404 {
				t.Fatal("leaderboard", code)
			}
		})
	}
}

// A draft is published once, by an owner or a manager; a published chart is hidden and brought
// back by either, unless a manager hid it so that only a manager does.
func TestChartStatusChanges(t *testing.T) { bothSources(t, testChartStatusChanges) }

func testChartStatusChanges(t *testing.T, w interactionWorld) {
	c, s, ctx := w.c, w.s, context.Background()
	alice, owner := testUsers["alice"].ID, testUsers["owner"].ID
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := s.DB.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	exec(`UPDATE charts SET status='draft',published_at=NULL,created_at=now()-interval '3 days' WHERE id=$1`, w.song)
	exec(`INSERT INTO net.follows(follower_id,followee_id) VALUES($1,$2)`, alice, owner)
	path := w.chart(w.song) + "/status"
	set := func(user, status string, want int) Chart {
		t.Helper()
		resetRateLimit(s)
		var chart Chart
		if code := c.do(user, "PUT", path, `{"status":"`+status+`"}`, &chart); code != want {
			t.Fatal(user, status, code)
		}
		return chart
	}
	told := func() (n int) {
		t.Helper()
		if e := s.DB.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE recipient_id=$1 AND kind='followed_chart' AND chart_id=$2`, alice, w.song).Scan(&n); e != nil {
			t.Fatal(e)
		}
		return
	}

	set("", "published", 401)
	set("alice", "published", 404)
	set("owner", "hidden", 409)
	set("owner", "draft", 422)
	set("owner", "deleted", 422)
	if code := c.do("owner", "PUT", path, `{"status":"published","eventId":"no-such-event"}`, nil); code != 422 {
		t.Fatal("unknown event", code)
	}
	if told() != 0 {
		t.Fatal("followers told of a draft")
	}
	// Published now, and new now: first in the list, whenever it was uploaded.
	if chart := set("owner", "published", 200); chart.Status != "published" || chart.PublishedAt == nil || !chart.PublishedAt.After(chart.CreatedAt) {
		t.Fatal(chart.Status, chart.PublishedAt, chart.CreatedAt)
	}
	var list struct{ Items []Chart }
	if code := c.do("", "GET", "/api/charts", "", &list); code != 200 || len(list.Items) != 2 || list.Items[0].ID != w.song {
		t.Fatal("newest first", code, list.Items)
	}
	if told() != 1 {
		t.Fatal("followers not told")
	}
	published := set("owner", "published", 200).PublishedAt
	set("owner", "draft", 422)
	if code := c.do("owner", "PUT", path, `{"status":"hidden","eventId":"no-such-event"}`, nil); code != 422 {
		t.Fatal("event without publishing", code)
	}

	// Hidden by an owner: anyone of the owners and managers brings it back.
	set("alice", "hidden", 403)
	set("owner", "hidden", 200)
	if code := c.do("", "GET", w.chart(w.song), "", nil); code != 404 {
		t.Fatal("hidden chart shown", code)
	}
	set("alice", "published", 404)
	if chart := set("admin", "published", 200); !chart.PublishedAt.Equal(*published) {
		t.Fatal("published again at", chart.PublishedAt, published)
	}
	set("owner", "hidden", 200)
	set("owner", "published", 200)
	if told() != 1 {
		t.Fatal("followers told again")
	}

	// Hidden by a manager: only a manager changes it, though its owner still finds it.
	set("owner", "hidden-by-admin", 403)
	set("admin", "hidden-by-admin", 200)
	for _, status := range []string{"published", "hidden", "hidden-by-admin"} {
		set("owner", status, 403)
	}
	var chart Chart
	if code := c.do("owner", "GET", w.chart(w.song), "", &chart); code != 200 || chart.Status != "hidden-by-admin" {
		t.Fatal(code, chart.Status)
	}
	set("admin", "hidden", 200)
	set("owner", "published", 200)

	// A deleted chart has no status to change.
	if code := c.do("owner", "DELETE", w.chart(w.song), `{}`, nil); code != 200 {
		t.Fatal("delete", code)
	}
	set("admin", "published", 404)
}

// An upload kept as a draft is not on show until it is published, and enters no event until
// then; publishing it is when it enters one.
func TestUploadDraft(t *testing.T) {
	world := interactionWorldOf(t, Fanmade)
	c, s := world.c, world.s
	ctx := context.Background()
	alice := testUsers["alice"].ID
	if _, err := s.DB.Exec(ctx, `UPDATE net.events SET starts_at=NULL,ends_at=NULL WHERE id=$1`, testEvent); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(ctx, `UPDATE test_sso_users SET social_accounts='[{"provider":"bilibili","id":"4279"}]' WHERE id=$1`, alice); err != nil {
		t.Fatal(err)
	}
	send := func(fields map[string]string) (int, string) {
		w := sendChartForm(t, c, "POST", "/api/charts", "Draft", fields, web.NewID())
		return w.Code, w.Body.String()
	}
	if code, body := send(map[string]string{"status": "hidden"}); code != 422 || !strings.Contains(body, "STATUS_INVALID") {
		t.Fatal(code, body)
	}
	if code, body := send(map[string]string{"status": "draft", "eventId": testEvent}); code != 422 || !strings.Contains(body, "EVENT_INVALID") {
		t.Fatal(code, body)
	}
	code, body := send(map[string]string{"status": "draft"})
	var draft Chart
	if err := json.Unmarshal([]byte(body), &draft); code != 201 || err != nil || draft.Status != "draft" || draft.PublishedAt != nil {
		t.Fatal(code, body)
	}
	if code := c.do("", "GET", world.chart(draft.ID), "", nil); code != 404 {
		t.Fatal("draft shown", code)
	}
	var event Event
	if code := c.do("alice", "GET", "/api/events/"+testEvent, "", &event); code != 200 || event.Entered || event.EntryCount != 0 {
		t.Fatal(code, event)
	}
	resetRateLimit(s)
	var published Chart
	if code := c.do("alice", "PUT", world.chart(draft.ID)+"/status", `{"status":"published","eventId":"`+testEvent+`"}`, &published); code != 200 || published.Status != "published" || published.EventID != testEvent {
		t.Fatal(code, published.Status, published.EventID)
	}
	if code := c.do("alice", "GET", "/api/events/"+testEvent, "", &event); code != 200 || !event.Entered || event.EntryCount != 1 {
		t.Fatal(code, event)
	}
}

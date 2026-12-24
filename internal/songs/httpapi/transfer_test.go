package httpapi

import (
	"context"
	"slices"
	"testing"
)

// A manager gives a fanmade chart to another user: they take the uploader's place, the
// collaborators stay, and the former uploader owns it no more. Nobody else may, and an official
// chart, the built-in account's, is given to no one.
func TestTransferChart(t *testing.T) { bothSources(t, testTransferChart) }

func testTransferChart(t *testing.T, w interactionWorld) {
	c, s, ctx := w.c, w.s, context.Background()
	owner, alice, bob := testUsers["owner"].ID, testUsers["alice"].ID, testUsers["bob"].ID
	path := w.chart(w.song) + "/owner"
	owners := func() (ids []string) {
		t.Helper()
		if e := s.DB.QueryRow(ctx, `SELECT owner_ids FROM charts WHERE id=$1`, w.song).Scan(&ids); e != nil {
			t.Fatal(e)
		}
		return
	}
	give := func(user, to string, want int) Chart {
		t.Helper()
		resetRateLimit(s)
		var chart Chart
		if code := c.do(user, "PUT", path, `{"userId":"`+to+`"}`, &chart); code != want {
			t.Fatal(user, to, code)
		}
		return chart
	}

	before := owners()
	give("", alice, 401)
	give("alice", alice, 403)
	give("owner", alice, 403)
	if code := c.do("admin", "PUT", w.chart("missing")+"/owner", `{"userId":"`+alice+`"}`, nil); code != 404 {
		t.Fatal("missing chart", code)
	}
	if s.source().Official {
		give("admin", alice, 409)
		if !slices.Equal(owners(), before) {
			t.Fatal("official chart given away", owners())
		}
		return
	}
	give("admin", "nobody", 400)
	give("admin", "00000000000000000000000000000000", 400)
	give("admin", "ffffffffffffffffffffffffffffffff", 404)
	give("admin", owner, 409)
	if !slices.Equal(owners(), []string{owner}) {
		t.Fatal("refused transfers changed the owners", owners())
	}

	// The new owner takes the uploader's place and manages the chart; the former one does not.
	if chart := give("admin", alice, 200); !slices.Equal(chart.OwnerIDs, []string{alice}) || chart.OwnerID != alice || len(chart.Owners) != 1 {
		t.Fatalf("after the transfer: %+v", chart.OwnerIDs)
	}
	if code := c.do("owner", "PATCH", w.chart(w.song), `{"description":"mine"}`, nil); code != 403 {
		t.Fatal("former owner still edits", code)
	}
	if code := c.do("alice", "PATCH", w.chart(w.song), `{"description":"mine"}`, nil); code != 200 {
		t.Fatal("new owner cannot edit", code)
	}
	var list struct{ Items []Chart }
	for user, has := range map[string]bool{"owner": false, "alice": true} {
		if code := c.do(user, "GET", "/api/me/charts?status=all", "", &list); code != 200 || slices.ContainsFunc(list.Items, func(c Chart) bool { return c.ID == w.song }) != has {
			t.Fatal(user, "lists it wrongly", code)
		}
	}

	// Collaborators stay in their order; one the chart is given to moves to the front.
	if _, e := s.DB.Exec(ctx, `UPDATE charts SET owner_ids=$2 WHERE id=$1`, w.song, []string{alice, owner, bob}); e != nil {
		t.Fatal(e)
	}
	if chart := give("admin", bob, 200); !slices.Equal(chart.OwnerIDs, []string{bob, owner}) {
		t.Fatal("given to a collaborator", chart.OwnerIDs)
	}
	if chart := give("admin", alice, 200); !slices.Equal(chart.OwnerIDs, []string{alice, owner}) {
		t.Fatal("given to someone else", chart.OwnerIDs)
	}

	// A chart that is not published is given all the same, and is not there for anyone else.
	if _, e := s.DB.Exec(ctx, `UPDATE charts SET status='hidden' WHERE id=$1`, w.song); e != nil {
		t.Fatal(e)
	}
	give("bob", bob, 404)
	give("alice", bob, 403)
	if chart := give("admin", bob, 200); !slices.Equal(chart.OwnerIDs, []string{bob, owner}) || chart.Status != "hidden" {
		t.Fatal("hidden chart", chart.OwnerIDs, chart.Status)
	}

	// A deleted chart is given to no one.
	if code := c.do("bob", "DELETE", w.chart(w.song), `{}`, nil); code != 200 {
		t.Fatal("delete", code)
	}
	give("admin", alice, 404)
}

package httpapi

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
)

// A manager names a fanmade chart's owners: the list replaces the one it had, so whoever is
// left out owns it no more and whoever is added owns it at once. Nobody else may, and an
// official chart, the built-in account's, keeps its owner.
func TestSetChartOwners(t *testing.T) { bothSources(t, testSetChartOwners) }

func testSetChartOwners(t *testing.T, w interactionWorld) {
	c, s, ctx := w.c, w.s, context.Background()
	owner, alice, bob := testUsers["owner"].ID, testUsers["alice"].ID, testUsers["bob"].ID
	const system, stranger = "00000000000000000000000000000000", "ffffffffffffffffffffffffffffffff"
	path := w.chart(w.song) + "/owners"
	owners := func() (ids []string) {
		t.Helper()
		if e := s.DB.QueryRow(ctx, `SELECT owner_ids FROM charts WHERE id=$1`, w.song).Scan(&ids); e != nil {
			t.Fatal(e)
		}
		return
	}
	set := func(user string, want int, to ...string) Chart {
		t.Helper()
		resetRateLimit(s)
		body, _ := json.Marshal(map[string][]string{"userIds": to})
		var chart Chart
		if code := c.do(user, "PUT", path, string(body), &chart); code != want {
			t.Fatal(user, to, code)
		}
		return chart
	}

	before := owners()
	set("", 401, alice)
	set("alice", 403, alice)
	set("owner", 403, alice)
	if code := c.do("admin", "PUT", w.chart("missing")+"/owners", `{"userIds":["`+alice+`"]}`, nil); code != 404 {
		t.Fatal("missing chart", code)
	}
	if s.source().Official {
		set("admin", 409, alice)
		if !slices.Equal(owners(), before) {
			t.Fatal("official chart given away", owners())
		}
		return
	}
	set("admin", 400)
	set("admin", 400, "nobody")
	set("admin", 400, alice, system)
	set("admin", 400, alice, bob, alice)
	set("admin", 404, alice, stranger)
	if !slices.Equal(owners(), []string{owner}) {
		t.Fatal("refused changes changed the owners", owners())
	}
	// The owners it has: nothing to change.
	if chart := set("admin", 200, owner); !slices.Equal(chart.OwnerIDs, []string{owner}) {
		t.Fatal("unchanged", chart.OwnerIDs)
	}

	// Given to someone else: they manage the chart, and the former owner does not.
	if chart := set("admin", 200, alice); !slices.Equal(chart.OwnerIDs, []string{alice}) || chart.OwnerID != alice || len(chart.Owners) != 1 {
		t.Fatalf("after the change: %+v", chart.OwnerIDs)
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

	// Several owners, in the order named: added without an invitation, and put in another order.
	if chart := set("admin", 200, bob, alice, owner); !slices.Equal(chart.OwnerIDs, []string{bob, alice, owner}) || chart.OwnerID != bob || len(chart.Owners) != 3 {
		t.Fatal("several owners", chart.OwnerIDs)
	}
	if code := c.do("owner", "PATCH", w.chart(w.song), `{"description":"ours"}`, nil); code != 200 {
		t.Fatal("added owner cannot edit", code)
	}
	if chart := set("admin", 200, owner, bob); !slices.Equal(owners(), []string{owner, bob}) || chart.OwnerID != owner {
		t.Fatal("reordered and removed", owners())
	}

	// A chart that is not published is changed all the same, and is not there for anyone else.
	if _, e := s.DB.Exec(ctx, `UPDATE charts SET status='hidden' WHERE id=$1`, w.song); e != nil {
		t.Fatal(e)
	}
	set("alice", 404, alice)
	set("bob", 403, bob)
	if chart := set("admin", 200, alice); !slices.Equal(chart.OwnerIDs, []string{alice}) || chart.Status != "hidden" {
		t.Fatal("hidden chart", chart.OwnerIDs, chart.Status)
	}

	// A deleted chart has no owners to name.
	if code := c.do("alice", "DELETE", w.chart(w.song), `{}`, nil); code != 200 {
		t.Fatal("delete", code)
	}
	set("admin", 404, bob)
}

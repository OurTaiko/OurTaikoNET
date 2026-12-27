package httpapi

import (
	"testing"

	"ourtaiko.dev/net/internal/notices"
)

func TestChartsOfFollowedPlayers(t *testing.T) {
	bothSources(t, func(t *testing.T, w interactionWorld) {
		ctx := t.Context()
		owner, alice, bob := testUsers["owner"].ID, testUsers["alice"].ID, testUsers["bob"].ID
		exec := func(sql string, args ...any) {
			t.Helper()
			if _, err := w.s.DB.Exec(ctx, sql, args...); err != nil {
				t.Fatal(err)
			}
		}
		// Bob made a chart of his own; alice follows the owner, and bob follows nobody.
		w.addChart(t, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "Bob's")
		exec(`UPDATE charts SET owner_ids=ARRAY[$1::text] WHERE id='bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb'`, bob)
		exec(`INSERT INTO net.follows(follower_id,followee_id) VALUES($1,$2)`, alice, owner)
		total := func(user, q string) int {
			t.Helper()
			var page struct{ Total int }
			if code := w.c.do(user, "GET", "/api/charts?"+q, "", &page); code != 200 {
				t.Fatalf("%s: status %d", q, code)
			}
			return page.Total
		}
		if code := w.c.do("", "GET", "/api/charts?following=yes", "", nil); code != 401 {
			t.Fatalf("following without a viewer: %d", code)
		}
		if code := w.c.do("alice", "GET", "/api/charts?following=all", "", nil); code != 400 {
			t.Fatalf("an unknown following: %d", code)
		}
		if n := total("alice", "following=yes"); n != 2 {
			t.Errorf("the owner's two charts: %d", n)
		}
		if n := total("bob", "following=yes"); n != 0 {
			t.Errorf("bob follows nobody: %d", n)
		}
		if n := total("alice", "following=yes&q=Other"); n != 1 {
			t.Errorf("with a keyword: %d", n)
		}
		// A co-owner they follow counts too.
		exec(`UPDATE charts SET owner_ids=ARRAY[$1::text,$2::text] WHERE id='bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb'`, bob, owner)
		if n := total("alice", "following=yes"); n != 3 {
			t.Errorf("a chart they co-own: %d", n)
		}

		// A new chart of the owner's is news to alice, once, and to nobody else; not to someone
		// who muted the kind.
		exec(`INSERT INTO net.follows(follower_id,followee_id) VALUES($1,$2)`, bob, owner)
		exec(`INSERT INTO notification_mutes(user_id,kind) VALUES($1,'followed_chart')`, bob)
		for range 2 {
			if err := notifyFollowers(ctx, w.s.DB, owner, w.song); err != nil {
				t.Fatal(err)
			}
		}
		var inbox notices.NotificationPage
		w.c.do("alice", "GET", "/api/me/notifications", "", &inbox)
		if len(inbox.Items) != 1 || inbox.Items[0].Kind != "followed_chart" || inbox.Items[0].Chart == nil || inbox.Items[0].Chart.ID != w.song ||
			inbox.Items[0].Actor == nil || inbox.Items[0].Actor.ID != owner {
			t.Fatalf("alice's inbox: %+v", inbox.Items)
		}
		w.c.do("bob", "GET", "/api/me/notifications", "", &inbox)
		if len(inbox.Items) != 0 {
			t.Fatalf("bob muted it: %+v", inbox.Items)
		}
		w.c.do("owner", "GET", "/api/me/notifications", "", &inbox)
		if len(inbox.Items) != 0 {
			t.Fatalf("the owner is not told of their own chart: %+v", inbox.Items)
		}
	})
}

func TestChartsOfNewMakers(t *testing.T) {
	w := interactionWorldOf(t, Fanmade)
	bob := testUsers["bob"].ID
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := w.s.DB.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	total := func(q string) int {
		t.Helper()
		var page struct{ Total int }
		if code := w.c.do("", "GET", "/api/charts?"+q, "", &page); code != 200 {
			t.Fatalf("%s: status %d", q, code)
		}
		return page.Total
	}
	// The owner has two charts, bob one: both are newcomers.
	w.addChart(t, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "Bob's")
	exec(`UPDATE charts SET owner_ids=ARRAY[$1::text] WHERE id='bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb'`, bob)
	if n := total("newcomer=yes"); n != 3 {
		t.Fatalf("everyone is new: %d", n)
	}
	// With a fourth chart the owner is one no more; a deleted chart does not count.
	w.addChart(t, "11111111111111111111111111111111", "Third")
	w.addChart(t, "22222222222222222222222222222222", "Fourth")
	if n := total("newcomer=yes"); n != 1 {
		t.Fatalf("only bob is new: %d", n)
	}
	exec(`UPDATE charts SET status='deleted' WHERE id='22222222222222222222222222222222'`)
	if n := total("newcomer=yes"); n != 4 {
		t.Fatalf("three charts on show again: %d", n)
	}
	// A chart of the system user's is nobody's first.
	exec(`UPDATE charts SET owner_ids=ARRAY[$1::text] WHERE id='bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb'`, "00000000000000000000000000000000")
	if n := total("newcomer=yes"); n != 3 {
		t.Fatalf("without the system user's: %d", n)
	}
	if code := w.c.do("", "GET", "/api/charts?newcomer=1", "", nil); code != 400 {
		t.Fatalf("an unknown newcomer: %d", code)
	}
}

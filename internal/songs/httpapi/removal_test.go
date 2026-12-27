package httpapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/notices"
)

// A manager removes a chart for breaking a rule: it is deleted, and its owners are told which
// on the site and by mail. A plain deletion, and a refused removal, tell nobody.
func TestChartRemovedForARule(t *testing.T) { bothSources(t, testChartRemovedForARule) }

func testChartRemovedForARule(t *testing.T, w interactionWorld) {
	c, s, ctx := w.c, w.s, context.Background()
	owner, alice, admin := testUsers["owner"].ID, testUsers["alice"].ID, testUsers["admin"].ID
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := s.DB.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	mails := func() map[string]map[string]account.MailText {
		t.Helper()
		rows, e := s.DB.Query(ctx, `SELECT user_id,texts FROM net.mails`)
		if e != nil {
			t.Fatal(e)
		}
		defer rows.Close()
		all := map[string]map[string]account.MailText{}
		for rows.Next() {
			var user string
			var texts map[string]account.MailText
			if e = rows.Scan(&user, &texts); e != nil {
				t.Fatal(e)
			}
			all[user] = texts
		}
		return all
	}
	removal := w.chart(w.song) + "/removal"
	status := func() (v string) {
		t.Helper()
		if e := s.DB.QueryRow(ctx, `SELECT status FROM charts WHERE id=$1`, w.song).Scan(&v); e != nil {
			t.Fatal(e)
		}
		return
	}

	for _, refused := range []struct {
		user, body string
		want       int
	}{
		{"", `{"reason":"official_content"}`, 401},
		{"alice", `{"reason":"official_content"}`, 403},
		// Its owner deletes it, but does not remove it as a manager.
		{"owner", `{"reason":"official_content"}`, 403},
		{"admin", `{}`, 422},
		{"admin", `{"reason":"ugly"}`, 422},
		{"admin", `{"reason":"other","note":"  "}`, 422},
		{"admin", `{"reason":"other","note":"` + strings.Repeat("字", 501) + `"}`, 422},
	} {
		if code := c.do(refused.user, "POST", removal, refused.body, nil); code != refused.want {
			t.Fatalf("%+v: %d", refused, code)
		}
	}
	if status() != "published" || len(mails()) != 0 {
		t.Fatal("a refused removal did something", status(), mails())
	}

	// Two owners and the manager, who is one too.
	exec(`UPDATE charts SET title=E'Saitama\t2000',owner_ids=ARRAY[$2,$3,$4] WHERE id=$1`, w.song, owner, alice, admin)
	exec(`UPDATE net.users SET nickname='PydeVNy' WHERE id=$1`, owner)
	exec(`UPDATE net.users SET nickname='' WHERE id=$1`, alice)
	if code := c.do("admin", "POST", removal, `{"reason":"official_content","note":" Same as the arcade chart. "}`, nil); code != 200 {
		t.Fatal(code)
	}
	if status() != "deleted" || c.do("", "GET", w.chart(w.song), "", nil) != 404 {
		t.Fatal("not deleted", status())
	}
	if code := c.do("admin", "POST", removal, `{"reason":"official_content"}`, nil); code != 404 {
		t.Fatal("removed twice", code)
	}
	sent := mails()
	if len(sent) != 2 || sent[admin] != nil {
		t.Fatalf("%+v", sent)
	}
	for _, language := range []string{"en", "zh-hans", "ja", "ko"} {
		text := sent[owner][language]
		if !strings.Contains(text.Subject, "Saitama 2000") || !strings.Contains(text.Body, "PydeVNy") || !strings.Contains(text.Body, "Same as the arcade chart.") || !strings.Contains(text.Body, "http://localhost") {
			t.Fatalf("%s: %+v", language, text)
		}
	}
	if english := sent[owner]["en"].Body; !strings.HasPrefix(english, "Hi PydeVNy,\n\n") || !strings.Contains(english, "Bandai Namco") {
		t.Fatal(english)
	}
	if english := sent[alice]["en"].Body; !strings.HasPrefix(english, "Your chart “Saitama 2000”") {
		t.Fatal(english)
	}
	for user, want := range map[string]int{"owner": 1, "alice": 1, "admin": 0} {
		var notes notices.NotificationPage
		c.do(user, "GET", "/api/me/notifications", "", &notes)
		if notes.Total != want || notes.Unread != want {
			t.Fatalf("%s: %+v", user, notes)
		}
		if want == 1 {
			n := notes.Items[0]
			if n.Kind != "chart_removed" || n.Actor != nil || n.Chart != nil || n.Data["reason"] != "official_content" || n.Data["note"] != "Same as the arcade chart." || n.Data["title"] != "Saitama\t2000" {
				t.Fatalf("%+v", n)
			}
		}
	}

	exec(`DELETE FROM net.mails`)
	exec(`UPDATE charts SET status='published' WHERE id=$1`, w.song)
	if code := c.do("admin", "DELETE", w.chart(w.song), `{}`, nil); code != 200 || len(mails()) != 0 {
		t.Fatal("a plain deletion wrote", code, mails())
	}
}

// Every reason has its words in every language, and the longest mail is one the account center
// takes (its MAX_SUBJECT and MAX_BODY, and 32 KiB for the request).
func TestRemovalMailWords(t *testing.T) {
	if len(removalTexts) != 4 {
		t.Fatal(len(removalTexts))
	}
	for _, reason := range removalReasonIDs {
		texts := removalMail(strings.Repeat("名", 40), "a\r\nb "+strings.Repeat("長", 5000), reason, strings.Repeat("注", maxRemovalNote), "https://net.ourtaiko.org")
		for language, text := range texts {
			if removalTexts[language].reasons[reason] == "" || !strings.Contains(text.Body, removalTexts[language].reasons[reason]) {
				t.Error("no words for", reason, "in", language)
			}
			if strings.ContainsAny(text.Subject, "\r\n") || strings.Contains(text.Subject+text.Body, "%!") || utf8.RuneCountInString(text.Subject) > 200 || utf8.RuneCountInString(text.Body) > 4000 {
				t.Error(reason, language, text)
			}
		}
		if raw, e := json.Marshal(texts); e != nil || len(raw) > 30<<10 {
			t.Error(reason, len(raw), e)
		}
	}
}

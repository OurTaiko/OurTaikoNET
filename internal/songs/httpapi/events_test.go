package httpapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"ourtaiko.dev/net/db"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/web"
)

// The event the site comes with (migration 0038_events): a charting event of Fanmade that asks
// for a bound bilibili account.
const testEvent = "ni-xie-wo-ping-3"

// entryRequests numbers the uploads of sendEntry: a fresh client address for each keeps the
// per-address write limit out of the way.
var entryRequests atomic.Int32

// sendEntry uploads a chart of that title as alice, entered in event unless it is "", under
// that idempotency key.
func sendEntry(t *testing.T, c testClient, method, path, title, event, key string) *httptest.ResponseRecorder {
	t.Helper()
	fields := map[string]string{}
	if event != "" {
		fields["eventId"] = event
	}
	return sendChartForm(t, c, method, path, title, fields, key)
}

// sendChartForm is sendEntry with the form's other fields as given.
func sendChartForm(t *testing.T, c testClient, method, path, title string, fields map[string]string, key string) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	out, _ := form.CreateFormFile("tja", "chart.tja")
	_, _ = out.Write([]byte("TITLE:" + title + "\nBPM:120\nWAVE:vorbis.ogg\nCOURSE:Oni\nLEVEL:5\n#START\n1000,\n#END\n"))
	if method == "POST" {
		audio, err := os.ReadFile("../../kit/audio/testdata/vorbis.ogg")
		if err != nil {
			t.Fatal(err)
		}
		out, _ = form.CreateFormFile("audio", "vorbis.ogg")
		_, _ = out.Write(audio)
	}
	for name, value := range fields {
		_ = form.WriteField(name, value)
	}
	_ = form.Close()
	r := httptest.NewRequest(method, path, &body)
	r.Header.Set("Content-Type", form.FormDataContentType())
	r.Header.Set("Origin", "http://localhost")
	r.Header.Set("X-CSRF-Token", "csrf")
	r.Header.Set("Idempotency-Key", key)
	n := entryRequests.Add(1)
	r.RemoteAddr = fmt.Sprintf("10.8.%d.%d:1234", n>>8&255, n&255)
	r.AddCookie(&http.Cookie{Name: c.cookie, Value: c.tokens["alice"]})
	w := httptest.NewRecorder()
	c.handler.ServeHTTP(w, r)
	return w
}

// A player enters a charting event with a new chart, when they meet what the event asks and
// while it is open; what they meet is the account center's to say, asked anew each time.
func TestUploadEntersEvent(t *testing.T) {
	world := interactionWorldOf(t, Fanmade)
	c, s := world.c, world.s
	ctx := context.Background()
	alice := testUsers["alice"].ID
	send := func(method, path, title, event string) *httptest.ResponseRecorder {
		return sendEntry(t, c, method, path, title, event, web.NewID())
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.DB.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	count := func(sql string, args ...any) (n int) {
		t.Helper()
		if err := s.DB.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	// The source's one event as user ("" for a visitor) finds it.
	event := func(user string) Event {
		t.Helper()
		var list struct{ Items []Event }
		if code := c.do(user, "GET", "/api/events", "", &list); code != 200 || len(list.Items) != 1 || list.Items[0].ID != testEvent {
			t.Fatal(user, code, list)
		}
		return list.Items[0]
	}
	refused := func(w *httptest.ResponseRecorder, status int, code string) {
		t.Helper()
		if w.Code != status || !strings.Contains(w.Body.String(), code) {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	charts := count(`SELECT count(*) FROM charts`)
	// The event the site comes with has its own dates; here it is open until the test says not.
	exec(`UPDATE net.events SET starts_at=NULL,ends_at=NULL WHERE id=$1`, testEvent)

	// Nobody meets the requirement before binding an account, a visitor least of all.
	for _, user := range []string{"", "alice"} {
		if v := event(user); v.Kind != "charting" || v.Name != "你写我评第三期" || !v.Open || v.Eligible ||
			len(v.Requirements) != 1 || v.Requirements[0] != (EventRequirement{Kind: requireBilibili}) {
			t.Fatalf("%q: %+v", user, v)
		}
	}
	// The upload is judged by the server, whatever the page showed.
	refused(send("POST", "/api/charts", "Unbound", testEvent), 403, "EVENT_REQUIREMENTS_UNMET")
	refused(send("POST", "/api/charts", "Nowhere", "no-such-event"), 422, "EVENT_INVALID")

	// Binding an account at the account center is seen at once, by alice alone.
	exec(`UPDATE test_sso_users SET social_accounts='[{"provider":"bilibili","id":"4279"}]' WHERE id=$1`, alice)
	if v := event("alice"); !v.Eligible || !v.Requirements[0].Met {
		t.Fatalf("%+v", v)
	}
	if v := event("bob"); v.Eligible {
		t.Fatalf("%+v", v)
	}

	// An event that is over, or has not begun, takes no chart.
	exec(`UPDATE net.events SET starts_at=now()-interval '2 days',ends_at=now()-interval '1 day' WHERE id=$1`, testEvent)
	if v := event("alice"); v.Open || !v.Eligible {
		t.Fatalf("%+v", v)
	}
	refused(send("POST", "/api/charts", "Late", testEvent), 409, "EVENT_CLOSED")
	exec(`UPDATE net.events SET starts_at=now()+interval '1 day',ends_at=NULL WHERE id=$1`, testEvent)
	refused(send("POST", "/api/charts", "Early", testEvent), 409, "EVENT_CLOSED")
	if count(`SELECT count(*) FROM charts`) != charts || count(`SELECT (SELECT count(*) FROM upload_requests)+(SELECT count(*) FROM chart_events)`) != 0 {
		t.Fatal("a refused entry stored data")
	}

	// Entered while it is open, the chart says so and the list finds it by its event.
	exec(`UPDATE net.events SET starts_at=now()-interval '1 day',ends_at=now()+interval '1 day' WHERE id=$1`, testEvent)
	w := send("POST", "/api/charts", "Entered", testEvent)
	if w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := send("POST", "/api/charts", "Plain", ""); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	var entered, by, uid string
	if err := s.DB.QueryRow(ctx, `SELECT chart_id,entered_by,accounts->>'bilibili' FROM chart_events WHERE event_id=$1`, testEvent).Scan(&entered, &by, &uid); err != nil || by != alice || uid != "4279" {
		t.Fatal(err, by, uid)
	}
	var chart struct {
		Title   string
		EventID string `json:"eventId"`
	}
	if code := c.do("", "GET", world.chart(entered), "", &chart); code != 200 || chart.Title != "Entered" || chart.EventID != testEvent {
		t.Fatal(code, chart)
	}
	type chartList struct {
		Items []struct{ ID, EventID string }
		Total int
	}
	var list, all chartList
	if code := c.do("", "GET", "/api/charts?event="+testEvent, "", &list); code != 200 || list.Total != 1 || len(list.Items) != 1 || list.Items[0].ID != entered {
		t.Fatal(code, list)
	}
	if code := c.do("", "GET", "/api/charts", "", &all); code != 200 || all.Total != charts+2 {
		t.Fatal(code, all)
	}
	for _, item := range all.Items {
		if (item.EventID != "") != (item.ID == entered) {
			t.Fatal("event of", item)
		}
	}
	if code := c.do("", "GET", "/api/charts?event=no-such-event", "", nil); code != 400 {
		t.Fatal(code)
	}

	// The event counts its entry, and its holders alone are told who entered with which account.
	var detail Event
	if code := c.do("", "GET", "/api/events/"+testEvent, "", &detail); code != 200 || detail.EntryCount != 1 || detail.ID != testEvent {
		t.Fatal(code, detail)
	}
	if code := c.do("", "GET", "/api/events/"+testEvent+"/entries", "", nil); code != 401 {
		t.Fatal(code)
	}
	if code := c.do("alice", "GET", "/api/events/"+testEvent+"/entries", "", nil); code != 403 {
		t.Fatal(code)
	}
	var entries struct{ Items []EventEntry }
	if code := c.do("admin", "GET", "/api/events/"+testEvent+"/entries", "", &entries); code != 200 || len(entries.Items) != 1 {
		t.Fatal(code, entries)
	}
	if entry := entries.Items[0]; entry.Chart.ID != entered || entry.Chart.Title != "Entered" || entry.Player == nil || entry.Player.ID != alice ||
		entry.Accounts["bilibili"] != "4279" || entry.EnteredAt.IsZero() {
		t.Fatalf("%+v", entry)
	}
	// The account kept is the one entered with, whatever is bound afterwards.
	exec(`UPDATE test_sso_users SET social_accounts='[]' WHERE id=$1`, alice)
	if code := c.do("admin", "GET", "/api/events/"+testEvent+"/entries", "", &entries); code != 200 || entries.Items[0].Accounts["bilibili"] != "4279" {
		t.Fatal(code, entries)
	}
	// An event with entries stays.
	if code := c.do("admin", "DELETE", "/api/events/"+testEvent, "", nil); code != 409 {
		t.Fatal(code)
	}

	// Only a new chart enters: new files for a chart there is do not.
	refused(send("PUT", world.chart(entered)+"/files", "Entered", testEvent), 400, "UPLOAD_FILES_INVALID")
	// The entry goes with its chart.
	exec(`DELETE FROM charts WHERE id=$1`, entered)
	if count(`SELECT count(*) FROM chart_events`) != 0 {
		t.Fatal("entry outlived its chart")
	}
}

// An event that takes one chart of each uploader refuses their second while the first is
// entered, and takes another once it is deleted.
func TestEventTakesOneChartOfEachUploader(t *testing.T) {
	world := interactionWorldOf(t, Fanmade)
	c, s := world.c, world.s
	ctx := context.Background()
	alice, bob := testUsers["alice"].ID, testUsers["bob"].ID
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.DB.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	count := func(sql string, args ...any) (n int) {
		t.Helper()
		if err := s.DB.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	event := func(user string) (v Event) {
		t.Helper()
		if code := c.do(user, "GET", "/api/events/"+testEvent, "", &v); code != 200 {
			t.Fatal(user, code)
		}
		return
	}
	send := func(title, event, key string) *httptest.ResponseRecorder {
		t.Helper()
		return sendEntry(t, c, "POST", "/api/charts", title, event, key)
	}
	exec(`UPDATE net.events SET starts_at=NULL,ends_at=NULL WHERE id=$1`, testEvent)
	exec(`UPDATE test_sso_users SET social_accounts='[{"provider":"bilibili","id":"4279"}]' WHERE id=$1`, alice)
	// Another player's entry is not alice's.
	exec(`INSERT INTO chart_events(chart_id,event_id,entered_by) VALUES($1,$2,$3)`, world.other, testEvent, bob)
	if v := event("alice"); !v.SingleEntry || v.Entered {
		t.Fatalf("%+v", v)
	}

	first := web.NewID()
	if w := send("First", testEvent, first); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	for user, entered := range map[string]bool{"": false, "alice": true, "bob": true, "owner": false} {
		if v := event(user); v.Entered != entered {
			t.Fatalf("%q: %+v", user, v)
		}
	}
	// The same request sent again is the same entry, not a second.
	if w := send("First", testEvent, first); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	charts := count(`SELECT count(*) FROM charts`)
	if w := send("Second", testEvent, web.NewID()); w.Code != 409 || !strings.Contains(w.Body.String(), "EVENT_ALREADY_ENTERED") {
		t.Fatal(w.Code, w.Body.String())
	}
	if count(`SELECT count(*) FROM charts`) != charts || count(`SELECT count(*) FROM chart_events WHERE entered_by=$1`, alice) != 1 {
		t.Fatal("a refused entry stored data")
	}
	// One accepted before the first was published is refused as it is to be published itself.
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = enterEvent(ctx, tx, world.song, testEvent, alice, nil); !errors.Is(err, errEventEntered) {
		t.Fatal(err)
	}
	if err = tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	// A chart of no event is published as ever.
	if w := send("Plain", "", web.NewID()); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}

	// The entry of a deleted chart is kept but counts for nothing, and alice may enter another.
	var firstID string
	if err = s.DB.QueryRow(ctx, `SELECT id FROM charts WHERE title='First'`).Scan(&firstID); err != nil {
		t.Fatal(err)
	}
	if code := c.do("alice", "DELETE", world.chart(firstID), `{}`, nil); code != 200 {
		t.Fatal(code)
	}
	if v := event("alice"); v.Entered || v.EntryCount != 1 {
		t.Fatalf("%+v", v)
	}
	if w := send("Third", testEvent, web.NewID()); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}

	// An event that is not held so takes as many as they send.
	exec(`UPDATE net.events SET single_entry=false WHERE id=$1`, testEvent)
	if w := send("Fourth", testEvent, web.NewID()); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	if n := count(`SELECT count(*) FROM chart_events WHERE entered_by=$1`, alice); n != 3 {
		t.Fatal(n)
	}
}

// Migration 0046 holds 你写我评第三期 to one chart of each uploader: who had entered several
// keeps the first entered, and the charts stay.
func TestMigrationWithdrawsSecondEntries(t *testing.T) {
	world := interactionWorldOf(t, Fanmade)
	pool := world.s.DB
	ctx := context.Background()
	alice, bob := testUsers["alice"].ID, testUsers["bob"].ID
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`ALTER TABLE net.events DROP COLUMN single_entry`)
	exec(`INSERT INTO net.events(id,kind,source,name) VALUES('another','charting','fanmade','Another')`)
	for _, entry := range []struct {
		chart, event string
		by           any
		day          int
	}{
		// The IDs run against the time of entry, which alone decides.
		{"a3", testEvent, alice, 1}, {"a2", testEvent, alice, 2}, {"a1", testEvent, alice, 3},
		{"b1", testEvent, bob, 2},
		{"x1", testEvent, nil, 1}, {"x2", testEvent, nil, 2},
		{"o1", "another", alice, 1}, {"o2", "another", alice, 2},
	} {
		world.addChart(t, entry.chart, entry.chart)
		exec(`INSERT INTO chart_events(chart_id,event_id,entered_by,entered_at) VALUES($1,$2,$3,timestamptz '2026-12-03 00:00+00'+$4*interval '1 day')`, entry.chart, entry.event, entry.by, entry.day)
	}
	migrations, err := db.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	found := slices.IndexFunc(migrations, func(m db.Migration) bool { return m.Name == "event_single_entry" })
	if found < 0 {
		t.Fatal("migration not found")
	}
	for range 2 {
		exec(migrations[found].SQL)
		var kept, held string
		var charts int
		if err = pool.QueryRow(ctx, `SELECT (SELECT string_agg(chart_id,' ' ORDER BY chart_id) FROM chart_events),
 (SELECT string_agg(id,' ') FROM net.events WHERE single_entry),(SELECT count(*) FROM charts WHERE length(id)=2)`).Scan(&kept, &held, &charts); err != nil {
			t.Fatal(err)
		}
		if kept != "a3 b1 o1 o2 x1 x2" || held != testEvent || charts != 8 {
			t.Fatal(kept, held, charts)
		}
	}
}

// An event is of one source: the other neither lists it nor takes charts for it.
func TestEventsAreOfTheirSource(t *testing.T) {
	world := interactionWorldOf(t, Official)
	var list struct{ Items []Event }
	if code := world.c.do("admin", "GET", "/api/events", "", &list); code != 200 || len(list.Items) != 0 {
		t.Fatal(code, list)
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("title", "Song")
	_ = form.WriteField("eventId", testEvent)
	_ = form.Close()
	r := httptest.NewRequest("POST", "/api/charts", &body)
	r.Header.Set("Content-Type", form.FormDataContentType())
	r.Header.Set("Origin", "http://localhost")
	r.Header.Set("X-CSRF-Token", "csrf")
	r.Header.Set("Idempotency-Key", web.NewID())
	r.AddCookie(&http.Cookie{Name: world.c.cookie, Value: world.c.tokens["admin"]})
	w := httptest.NewRecorder()
	world.c.handler.ServeHTTP(w, r)
	if w.Code != 422 || !strings.Contains(w.Body.String(), "EVENT_INVALID") {
		t.Fatal(w.Code, w.Body.String())
	}
	if code := world.c.do("", "GET", "/api/charts?event="+testEvent, "", nil); code != 400 {
		t.Fatal(code)
	}
}

func TestMeetsOnlyKnownRequirements(t *testing.T) {
	bound := User{SocialAccounts: []account.SocialAccount{{Provider: "bilibili", ID: "4279"}}}
	if !meets(bound, requireBilibili) || meets(User{}, requireBilibili) || meets(User{SocialAccounts: []account.SocialAccount{{Provider: "other", ID: "1"}}}, requireBilibili) {
		t.Fatal("bilibili_account")
	}
	if meets(bound, "something_new") {
		t.Fatal("an unknown requirement was met")
	}
}

// The source's managers keep its events: make one, say everything of it anew, and delete one
// nothing was entered in.
func TestManagersKeepEvents(t *testing.T) {
	world := interactionWorldOf(t, Fanmade)
	c := world.c
	const made = `{"id":"spring-cup","name":" Spring Cup ","description":"Line one\r\nLine two","startsAt":"2027-03-01T00:00:00+08:00","endsAt":"2027-04-01T00:00:00+08:00","requirements":["bilibili_account","bilibili_account"],"singleEntry":true}`
	if code := c.do("", "POST", "/api/events", made, nil); code != 401 {
		t.Fatal(code)
	}
	if code := c.do("alice", "POST", "/api/events", made, nil); code != 403 {
		t.Fatal(code)
	}
	var event Event
	if code := c.do("admin", "POST", "/api/events", made, &event); code != 201 {
		t.Fatal(code)
	}
	if event.ID != "spring-cup" || event.Kind != "charting" || event.Name != "Spring Cup" || event.Description != "Line one\nLine two" || event.Open ||
		event.StartsAt == nil || event.EndsAt == nil || !event.StartsAt.Before(*event.EndsAt) ||
		len(event.Requirements) != 1 || event.Requirements[0].Kind != requireBilibili || !event.SingleEntry || event.EntryCount != 0 {
		t.Fatalf("%+v", event)
	}
	if code := c.do("admin", "POST", "/api/events", made, nil); code != 409 {
		t.Fatal(code)
	}
	for name, body := range map[string]string{
		"id":          `{"id":"Spring Cup","name":"x"}`,
		"name":        `{"id":"other","name":"  "}`,
		"period":      `{"id":"other","name":"x","startsAt":"2027-04-01T00:00:00Z","endsAt":"2027-03-01T00:00:00Z"}`,
		"requirement": `{"id":"other","name":"x","requirements":["something_new"]}`,
	} {
		if code := c.do("admin", "POST", "/api/events", body, nil); code != 422 {
			t.Fatal(name, code)
		}
	}
	var list struct{ Items []Event }
	if code := c.do("", "GET", "/api/events", "", &list); code != 200 || len(list.Items) != 2 {
		t.Fatal(code, list)
	}

	// Saving says the whole event: what is left out is taken away.
	const saved = `{"name":"Spring Cup 2027","description":"","startsAt":null,"endsAt":null,"requirements":[]}`
	if code := c.do("alice", "PUT", "/api/events/spring-cup", saved, nil); code != 403 {
		t.Fatal(code)
	}
	if code := c.do("admin", "PUT", "/api/events/spring-cup", saved, &event); code != 200 {
		t.Fatal(code)
	}
	if event.Name != "Spring Cup 2027" || event.Description != "" || event.StartsAt != nil || event.EndsAt != nil || !event.Open || len(event.Requirements) != 0 || event.SingleEntry || !event.Eligible {
		t.Fatalf("%+v", event)
	}
	if code := c.do("admin", "PUT", "/api/events/no-such-event", saved, nil); code != 404 {
		t.Fatal(code)
	}
	if code := c.do("", "GET", "/api/events/no-such-event", "", nil); code != 404 {
		t.Fatal(code)
	}
	// The other source's managers do not keep it.
	other := interactionWorldOf(t, Official)
	if code := other.c.do("admin", "GET", "/api/events/"+testEvent, "", nil); code != 404 {
		t.Fatal(code)
	}

	if code := c.do("alice", "DELETE", "/api/events/spring-cup", "", nil); code != 403 {
		t.Fatal(code)
	}
	if code := c.do("admin", "DELETE", "/api/events/spring-cup", "", nil); code != 204 {
		t.Fatal(code)
	}
	if code := c.do("admin", "DELETE", "/api/events/spring-cup", "", nil); code != 404 {
		t.Fatal(code)
	}
}

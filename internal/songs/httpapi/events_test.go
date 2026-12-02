package httpapi

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/web"
)

// The event the site comes with (migration 0038_events): a charting event of Fanmade that asks
// for a bound bilibili account.
const testEvent = "ni-xie-wo-ping-3"

// A player enters a charting event with a new chart, when they meet what the event asks and
// while it is open; what they meet is the account center's to say, asked anew each time.
func TestUploadEntersEvent(t *testing.T) {
	world := interactionWorldOf(t, Fanmade)
	c, s := world.c, world.s
	ctx := context.Background()
	alice := testUsers["alice"].ID
	audio, err := os.ReadFile("../../kit/audio/testdata/vorbis.ogg")
	if err != nil {
		t.Fatal(err)
	}
	requests := 0
	// Uploads a chart of that title as alice, entered in event unless it is "".
	send := func(method, path, title, event string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		out, _ := form.CreateFormFile("tja", "chart.tja")
		_, _ = out.Write([]byte("TITLE:" + title + "\nBPM:120\nWAVE:vorbis.ogg\nCOURSE:Oni\nLEVEL:5\n#START\n1000,\n#END\n"))
		if method == "POST" {
			out, _ = form.CreateFormFile("audio", "vorbis.ogg")
			_, _ = out.Write(audio)
		}
		if event != "" {
			_ = form.WriteField("eventId", event)
		}
		_ = form.Close()
		r := httptest.NewRequest(method, path, &body)
		r.Header.Set("Content-Type", form.FormDataContentType())
		r.Header.Set("Origin", "http://localhost")
		r.Header.Set("X-CSRF-Token", "csrf")
		r.Header.Set("Idempotency-Key", web.NewID())
		// A fresh client address per request keeps the per-address write limit out of the way.
		requests++
		r.RemoteAddr = fmt.Sprintf("10.8.%d.%d:1234", requests>>8&255, requests&255)
		r.AddCookie(&http.Cookie{Name: c.cookie, Value: c.tokens["alice"]})
		w := httptest.NewRecorder()
		c.handler.ServeHTTP(w, r)
		return w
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
	const made = `{"id":"spring-cup","name":" Spring Cup ","description":"Line one\r\nLine two","startsAt":"2027-03-01T00:00:00+08:00","endsAt":"2027-04-01T00:00:00+08:00","requirements":["bilibili_account","bilibili_account"]}`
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
		len(event.Requirements) != 1 || event.Requirements[0].Kind != requireBilibili || event.EntryCount != 0 {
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
	if event.Name != "Spring Cup 2027" || event.Description != "" || event.StartsAt != nil || event.EndsAt != nil || !event.Open || len(event.Requirements) != 0 || !event.Eligible {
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

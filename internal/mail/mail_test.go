package mail_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/mail"
	"ourtaiko.dev/net/internal/netdb/netdbtest"
)

var player = strings.Repeat("a", 32)

func texts(subject string) mail.Texts {
	return mail.Texts{"en": {Subject: subject, Body: "body"}, "zh-hans": {Subject: "主题", Body: "正文"}}
}

// A queued mail is sent once, as it was written, and what fails is tried again later under the
// same ID, until the account center takes it or says that it never will.
func TestQueuedMailIsSentOnce(t *testing.T) {
	ctx, db := context.Background(), netdbtest.NewShared(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO net.users(id) VALUES($1)`, player)
	type call struct {
		id, player string
		texts      mail.Texts
	}
	var calls []call
	var answer error
	sender := mail.Sender{DB: db, Send: func(_ context.Context, id, player string, texts mail.Texts) error {
		calls = append(calls, call{id, player, texts})
		return answer
	}}
	run := func(want int) {
		t.Helper()
		calls = nil
		if err := sender.SendDue(ctx); err != nil {
			t.Fatal(err)
		}
		if len(calls) != want {
			t.Fatalf("asked %d times, want %d", len(calls), want)
		}
	}
	state := func() (sent bool, failure string, attempts, seconds int) {
		t.Helper()
		if err := db.QueryRow(ctx, `SELECT sent_at IS NOT NULL,COALESCE(failure,''),attempts,round(extract(epoch FROM next_attempt_at-now()))::int
 FROM net.mails ORDER BY created_at DESC LIMIT 1`).Scan(&sent, &failure, &attempts, &seconds); err != nil {
			t.Fatal(err)
		}
		return
	}

	// One whose transaction is taken back was never queued.
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = mail.Queue(ctx, tx, player, texts("never")); err != nil {
		t.Fatal(err)
	}
	if err = tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	run(0)

	// The account center away, busy, or not yet told that the site may send mails.
	if err = mail.Queue(ctx, db, player, texts("one")); err != nil {
		t.Fatal(err)
	}
	var id string
	for n, failure := range []error{errors.New("away"), &account.Error{Status: 503}, &account.Error{Status: 403}, &account.Error{Status: 429}} {
		answer = failure
		run(1)
		if id != "" && calls[0].id != id {
			t.Fatal("tried again under another ID")
		}
		id = calls[0].id
		if sent, gave, attempts, seconds := state(); sent || gave != "" || attempts != n+1 || seconds < 60<<n-5 || seconds > 60<<n+5 {
			t.Fatal(n, sent, gave, attempts, seconds)
		}
		// Not before its time.
		run(0)
		exec(`UPDATE net.mails SET next_attempt_at=now()`)
	}
	answer = nil
	run(1)
	if calls[0].id != id || calls[0].player != player || !reflect.DeepEqual(calls[0].texts, texts("one")) {
		t.Fatalf("%+v", calls[0])
	}
	if sent, gave, attempts, _ := state(); !sent || gave != "" || attempts != 5 {
		t.Fatal(sent, gave, attempts)
	}
	exec(`UPDATE net.mails SET next_attempt_at=now()`)
	run(0)

	// What the account center refuses for good is not asked again, and does not hold up others.
	for _, status := range []int{400, 404, 409} {
		if err = mail.Queue(ctx, db, player, texts("refused")); err != nil {
			t.Fatal(err)
		}
		answer = &account.Error{Status: status}
		run(1)
		if sent, gave, _, _ := state(); sent || gave == "" {
			t.Fatal(status, sent, gave)
		}
		run(0)
	}

	// Nor is one that has failed for days.
	if err = mail.Queue(ctx, db, player, texts("late")); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE net.mails SET attempts=60 WHERE sent_at IS NULL AND failure IS NULL`)
	answer = errors.New("away")
	run(1)
	if _, gave, _, seconds := state(); gave != "" || seconds < 3590 || seconds > 3610 {
		t.Fatal(gave, seconds)
	}
	exec(`UPDATE net.mails SET attempts=77,next_attempt_at=now() WHERE sent_at IS NULL AND failure IS NULL`)
	run(1)
	if sent, gave, _, _ := state(); sent || gave != "away" {
		t.Fatal(sent, gave)
	}
}

func TestMailNeedsEnglish(t *testing.T) {
	if err := mail.Queue(context.Background(), nil, player, mail.Texts{"ja": {Subject: "s", Body: "b"}}); err == nil {
		t.Fatal("queued without English")
	}
}

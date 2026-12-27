// Package mail is what the site writes to players' email (net.mails, migration 0062).
//
// The site knows no player's address: the account center does, and sends the mail for it
// (account.Client.SendMail). It may be away or slow, and what a mail tells of must neither wait
// for it nor go untold because of it. So a mail is first queued, in the transaction of what it
// tells of, and Run sends what is queued, trying again until the account center has taken it.
// The mail's ID is the account center's too, which sends one ID once however often it is asked.
package mail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/web"
)

const (
	// every is how often the queue is looked at.
	every = 15 * time.Second
	// The wait after a failed attempt doubles from firstWait to longestWait; after giveUp
	// attempts (about three days) the mail is not tried again.
	firstWait   = time.Minute
	longestWait = time.Hour
	giveUp      = 78
)

// Texts is a mail in each language it is written in, by the account center's code of it
// (zh-hans, en, ja, ko). English must be there.
type Texts = map[string]account.MailText

// Execer is the pool or a transaction.
type Execer interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

// Queue has a mail sent to the player once the caller's transaction is committed.
func Queue(ctx context.Context, db Execer, player string, texts Texts) error {
	if _, ok := texts["en"]; !ok {
		return errors.New("mail: no English text")
	}
	raw, err := json.Marshal(texts)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `INSERT INTO net.mails(id,user_id,texts) VALUES($1,$2,$3)`, web.NewID(), player, raw)
	return err
}

// Sender sends what is queued. One runs at a time: the site is one process.
type Sender struct {
	DB *pgxpool.Pool
	// Send is account.Client.SendMail.
	Send func(ctx context.Context, id, player string, texts Texts) error
}

// Run sends queued mails until ctx ends.
func (s Sender) Run(ctx context.Context) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		if err := s.SendDue(ctx); err != nil && ctx.Err() == nil {
			log.Printf("mail: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// SendDue tries every mail that is due once.
func (s Sender) SendDue(ctx context.Context) error {
	for {
		var id, player string
		var texts Texts
		var attempts int
		err := s.DB.QueryRow(ctx, `SELECT id,user_id,texts,attempts FROM net.mails
 WHERE sent_at IS NULL AND failure IS NULL AND next_attempt_at<=now() ORDER BY next_attempt_at,id LIMIT 1`).Scan(&id, &player, &texts, &attempts)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		sent := s.Send(ctx, id, player, texts)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		attempts++
		switch {
		case sent == nil:
			_, err = s.DB.Exec(ctx, `UPDATE net.mails SET sent_at=now(),attempts=$2 WHERE id=$1`, id, attempts)
		case refused(sent) || attempts >= giveUp:
			log.Printf("mail: %s to player %s not sent: %v", id, player, sent)
			_, err = s.DB.Exec(ctx, `UPDATE net.mails SET failure=$3,attempts=$2 WHERE id=$1`, id, attempts, sent.Error())
		default:
			log.Printf("mail: %s to player %s pending, attempt %d: %v", id, player, attempts, sent)
			_, err = s.DB.Exec(ctx, `UPDATE net.mails SET next_attempt_at=now()+$3::interval,attempts=$2 WHERE id=$1`, id, attempts, fmt.Sprintf("%d seconds", int(wait(attempts).Seconds())))
		}
		if err != nil {
			return err
		}
	}
}

// wait is how long after its nth failed attempt a mail is tried again.
func wait(attempts int) time.Duration {
	d := firstWait
	for n := 1; n < attempts && d < longestWait; n++ {
		d *= 2
	}
	return min(d, longestWait)
}

// refused is whether err is the account center saying that this mail cannot be sent, now or
// later: the request itself (400), a player it does not have (404) or one without a confirmed
// address (409). Anything else may pass: it is away, has too many mails for the player, or has
// not been told that this service may send any.
func refused(err error) bool {
	var answer *account.Error
	if !errors.As(err, &answer) {
		return false
	}
	switch answer.Status {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusConflict:
		return true
	}
	return false
}

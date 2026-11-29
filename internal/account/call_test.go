package account_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ourtaiko.dev/net/internal/account"
)

// The account center is behind a proxy, so a connection it cuts while replacing a worker
// arrives as the proxy's 502 rather than as a cut connection. That is asked once more too.
func TestAConnectionCutBehindTheProxyIsAskedAgain(t *testing.T) {
	ctx := context.Background()
	sso := newCenter(t)
	don := strings.Repeat("a", 32)
	sso.set(don, "Don")
	cutFar := func(times int) {
		sso.mu.Lock()
		defer sso.mu.Unlock()
		sso.signed, sso.cutFar = don, times
	}
	client := &account.Client{Config: account.Config{Issuer: sso.URL, ServiceID: "net"}, HTTP: sso.Client()}

	cutFar(1)
	if u, err := client.Identity(ctx, "web", "token"); err != nil || u.Nickname != "Don" {
		t.Fatal(u, err)
	}
	if sso.count() != 2 {
		t.Fatal("asked", sso.count())
	}

	// Cut twice running, it is the failure it looks like, and is not asked a third time.
	cutFar(2)
	var answer *account.Error
	if _, err := client.Identity(ctx, "web", "token"); !errors.As(err, &answer) || answer.Status != http.StatusBadGateway {
		t.Fatal(err)
	}
	if sso.count() != 4 {
		t.Fatal("asked", sso.count())
	}

	// An answer of the account center's own is its answer: it is not asked again.
	if _, _, err := client.ByUsername(ctx, "don"); !errors.As(err, &answer) || answer.Status != http.StatusNotFound {
		t.Fatal(err)
	}
	if sso.count() != 5 {
		t.Fatal("asked", sso.count())
	}
}

// A question whose asker gave up (a visitor who left the page) ends as given up. It is not
// the account center failing, and is not asked again.
func TestAQuestionGivenUpIsNotTheAccountCenterFailing(t *testing.T) {
	asked := make(chan struct{}, 2)
	sso := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The server notices a caller that left only once it has read what the caller sent.
		io.Copy(io.Discard, r.Body)
		asked <- struct{}{}
		<-r.Context().Done()
	}))
	t.Cleanup(sso.Close)
	client := &account.Client{Config: account.Config{Issuer: sso.URL, ServiceID: "net"}, HTTP: sso.Client()}

	ctx, giveUp := context.WithCancel(context.Background())
	go func() {
		<-asked
		giveUp()
	}()
	if _, err := client.Identity(ctx, "web", "token"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(asked) != 0 {
		t.Fatal("a question nobody waits for was asked again")
	}
}

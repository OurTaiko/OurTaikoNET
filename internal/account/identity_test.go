package account

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// introspector stands in for the account center's introspection: the tokens it vouches for,
// until when, and how often it was asked.
type introspector struct {
	*httptest.Server
	mu      sync.Mutex
	asked   int
	tokens  map[string]string    // access token: user ID
	expires map[string]time.Time // access token: when it ends ("" in the answer when unset)
}

func newIntrospector(t *testing.T) *introspector {
	s := &introspector{tokens: map[string]string{}, expires: map[string]time.Time{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			AccessToken string `json:"accessToken"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.asked++
		id, ok := s.tokens[in.AccessToken]
		if !ok || !strings.HasSuffix(r.URL.Path, "/introspect") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		answer := map[string]any{"user": map[string]any{"id": id, "nickname": "Don", "socialAccounts": []any{map[string]string{"provider": "bilibili", "id": "1"}}}}
		if at, ok := s.expires[in.AccessToken]; ok {
			answer["expiresAt"] = at.UTC().Format("2006-01-02T15:04:05.999999-07:00")
		}
		json.NewEncoder(w).Encode(answer)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *introspector) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.asked
}

func (s *introspector) vouch(token, id string, until time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens[token] = id
	s.expires[token] = until
}

func (s *introspector) drop(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.tokens, token)
}

// Every signed-in request asks who its token belongs to. The account center is asked once for
// a token and the answer is reused for a short while, never past the token's own end; another
// token, or the same token as another kind, is its own question.
func TestIdentityIsAskedOnceForAWhile(t *testing.T) {
	ctx := context.Background()
	sso := newIntrospector(t)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	client := &Client{Config: Config{Issuer: sso.URL, ServiceID: "net"}, HTTP: sso.Client(), now: func() time.Time { return now }}
	don, katsu := strings.Repeat("a", 32), strings.Repeat("b", 32)
	sso.vouch("don-token", don, now.Add(time.Hour))
	sso.vouch("katsu-token", katsu, now.Add(10*time.Second))
	who := func(kind, token string) User {
		t.Helper()
		u, err := client.Identity(ctx, kind, token)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}

	for range 3 {
		if u := who("web", "don-token"); u.ID != don || u.Nickname != "Don" {
			t.Fatal(u)
		}
	}
	if sso.count() != 1 {
		t.Fatal("asked", sso.count())
	}
	// What a caller does with its answer is not what the next caller is told.
	u := who("web", "don-token")
	u.SocialAccounts[0].ID = "changed"
	if u = who("web", "don-token"); u.SocialAccounts[0].ID != "1" {
		t.Fatal(u.SocialAccounts)
	}

	// Another token, and the same token as a game token, are asked about.
	who("web", "katsu-token")
	if sso.count() != 2 {
		t.Fatal("asked", sso.count())
	}
	if _, err := client.Identity(ctx, "game", "don-token"); err != nil {
		t.Fatal(err)
	}
	if sso.count() != 3 {
		t.Fatal("asked", sso.count())
	}

	// A token that ends sooner than the reuse would is asked about again once it has ended.
	now = now.Add(11 * time.Second)
	who("web", "katsu-token")
	if sso.count() != 4 {
		t.Fatal("asked", sso.count())
	}
	who("web", "don-token")
	if sso.count() != 4 {
		t.Fatal("asked", sso.count())
	}
	// And every answer is asked again after the reuse ends.
	now = now.Add(identityReuse)
	who("web", "don-token")
	if sso.count() != 5 {
		t.Fatal("asked", sso.count())
	}

	// A token the account center does not vouch for is no one, and is asked about each time.
	for range 2 {
		if _, err := client.Identity(ctx, "web", "nobody"); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal(err)
		}
	}
	if sso.count() != 7 {
		t.Fatal("asked", sso.count())
	}

	// A token forgotten (signed out) is asked about again: withdrawn, it is no one at once.
	client.Forget("web", "don-token")
	sso.drop("don-token")
	if _, err := client.Identity(ctx, "web", "don-token"); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal(err)
	}
	if sso.count() != 8 {
		t.Fatal("asked", sso.count())
	}
}

// An answer that does not say when its token ends is not reused.
func TestIdentityWithoutAnEndIsNotReused(t *testing.T) {
	sso := newIntrospector(t)
	client := &Client{Config: Config{Issuer: sso.URL, ServiceID: "net"}, HTTP: sso.Client()}
	sso.mu.Lock()
	sso.tokens["token"] = strings.Repeat("a", 32)
	sso.mu.Unlock()
	for range 2 {
		if _, err := client.Identity(context.Background(), "web", "token"); err != nil {
			t.Fatal(err)
		}
	}
	if sso.count() != 2 {
		t.Fatal("asked", sso.count())
	}
}

// The reused answers are bounded: past the bound, answers that ended go first, then any.
func TestIdentityReuseIsBounded(t *testing.T) {
	sso := newIntrospector(t)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	client := &Client{Config: Config{Issuer: sso.URL, ServiceID: "net"}, HTTP: sso.Client(), now: func() time.Time { return now }}
	id := strings.Repeat("a", 32)
	for i := range identityReuseBound + 5 {
		token := "token-" + strconv.Itoa(i)
		sso.vouch(token, id, now.Add(time.Hour))
		if _, err := client.Identity(context.Background(), "web", token); err != nil {
			t.Fatal(err)
		}
	}
	client.identityMu.Lock()
	defer client.identityMu.Unlock()
	if n := len(client.identities); n > identityReuseBound {
		t.Fatal("kept", n)
	}
}

package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ourtaiko.dev/net/internal/apidoc"
	"ourtaiko.dev/net/internal/duo"
	"ourtaiko.dev/net/internal/multiplay"
	"ourtaiko.dev/net/internal/multiplay/roomsapi"
	"ourtaiko.dev/net/internal/netdb/netdbtest"
)

// Remote two-player play is off unless configured; then the site tells the game about it and
// answers its questions on an address of its own, whether Multi-Enso is on or not.
func TestTheSiteAnswersRemoteTwoPlayerPlay(t *testing.T) {
	_, url := netdbtest.NewURL(t, "fanmade")
	ctx := context.Background()
	dev := strings.Repeat("a", 32)
	open := func(d Duo) *App {
		t.Helper()
		a, err := New(ctx, Config{DatabaseURL: url, Origin: "https://net.example", OtherOrigins: []string{"https://cn.example"}, StorageDir: t.TempDir(), DevUserID: dev, Duo: d})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(a.Close)
		if err = a.startDuo(); err != nil {
			t.Fatal(err)
		}
		return a
	}
	ask := func(a *App, host string) (int, string) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/v2/game/duo", nil)
		r.Host = host
		apidoc.Whole(t, a.Handler()).ServeHTTP(w, r)
		return w.Code, strings.TrimSpace(w.Body.String())
	}

	off := open(Duo{})
	if status, body := ask(off, "net.example"); status != 404 || !strings.Contains(body, `"code":"DUO_UNAVAILABLE"`) || off.DuoAPIAddr() != "" {
		t.Fatalf("%d %s, listening on %q", status, body, off.DuoAPIAddr())
	}

	on := open(Duo{InternalAddr: "127.0.0.1:0"})
	defer on.StopRooms()
	for host, want := range map[string]string{"net.example": "https://net.example", "cn.example": "https://cn.example", "other.example": "https://net.example"} {
		if status, body := ask(on, host); status != 200 || body != `{"url":"`+want+`","protocol":1,"maxProtocol":1}` {
			t.Fatalf("at %s: %d %s", host, status, body)
		}
	}
	named := open(Duo{InternalAddr: "127.0.0.1:0", PublicURL: "http://127.0.0.1:50062"})
	defer named.StopRooms()
	if status, body := ask(named, "cn.example"); status != 200 || !strings.Contains(body, `"url":"http://127.0.0.1:50062"`) {
		t.Fatalf("%d %s", status, body)
	}

	client := roomsapi.NewClient("http://" + on.DuoAPIAddr())
	asking, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := client.Get(asking, "fanmade", strings.Repeat("0", 32)); !errors.Is(err, multiplay.ErrChartNotFound) {
		t.Fatalf("a chart nobody has: %v", err)
	}
	if _, err := client.Authenticate(asking, strings.Repeat("0", 64)); !errors.Is(err, multiplay.ErrUnauthenticated) {
		t.Fatalf("a session nobody has: %v", err)
	}
	// The session tools/duo-smoke makes up for a player is the one this site gives the game.
	login := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/v1/sources/fanmade/game/login", strings.NewReader(`{"username":"dev","password":"dev"}`))
	r.Header.Set("Content-Type", "application/json")
	on.Handler().ServeHTTP(login, r)
	var session struct {
		AccessToken string `json:"accessToken"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &session); err != nil || session.AccessToken != duo.DevSession(dev) {
		t.Fatalf("%d %s", login.Code, login.Body.String())
	}
}

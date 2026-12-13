package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/apidoc"
	"ourtaiko.dev/net/internal/netdb/netdbtest"
)

// A player's settings for the game are part of the site: the website changes them with its
// session, and the game reads them with the token the sources take, under the API's version.
func TestTheGameReadsTheSettingsThePlayerSetOnTheWebsite(t *testing.T) {
	_, url := netdbtest.NewURL(t, "fanmade")
	ctx := context.Background()
	issuer, _ := accountCenter(t)
	sso, err := account.New(account.Config{Issuer: issuer, ServiceID: "net", ServiceKey: strings.Repeat("k", 64), ClientID: "net", ClientSecret: "secret", RedirectURL: "http://localhost/api/v1/auth/sso/callback", EncryptionKey: strings.Repeat("b", 64)})
	if err != nil {
		t.Fatal(err)
	}
	a, err := New(ctx, Config{DatabaseURL: url, Origin: "http://localhost", StorageDir: t.TempDir(), SSO: sso})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	h := apidoc.Whole(t, a.Handler())
	player := strings.Repeat("7", 32)
	cookie, _, err := a.Players.OpenSession(ctx, player, "tok:"+player, "refresh", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	send := func(method, path, body, how, csrf string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = "net.ourtaiko.org"
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		switch how {
		case "web":
			r.AddCookie(&http.Cookie{Name: SessionCookie, Value: cookie})
			r.Header.Set("X-CSRF-Token", csrf)
			r.Header.Set("Origin", "http://localhost")
		case "game":
			r.Header.Set("Authorization", "Bearer "+gameTokenPrefix+player)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	answer := func(w *httptest.ResponseRecorder) string { return strings.TrimSpace(w.Body.String()) }
	var me struct {
		CSRFToken string `json:"csrfToken"`
	}
	if w := send("GET", "/api/v2/me", "", "web", ""); json.Unmarshal(w.Body.Bytes(), &me) != nil || me.CSRFToken == "" {
		t.Fatal(w.Code, w.Body.String())
	}
	const game, site = "/api/v2/game/settings", "/api/v2/me/game-settings"

	// Each route takes its own sign-in and no other; a guest has no settings.
	for _, ask := range [][3]string{{"GET", game, ""}, {"GET", game, "web"}, {"GET", site, ""}, {"GET", site, "game"}, {"PATCH", site, ""}, {"PATCH", site, "game"}} {
		body := ""
		if ask[0] == "PATCH" {
			body = `{"scoreTableCourses":"oni"}`
		}
		if w := send(ask[0], ask[1], body, ask[2], me.CSRFToken); w.Code != 401 || !strings.Contains(w.Body.String(), "UNAUTHORIZED") {
			t.Fatal(ask, w.Code, w.Body.String())
		}
	}
	// Nothing set: both read that everything follows the device.
	for _, ask := range [][2]string{{game, "game"}, {site, "web"}} {
		if w := send("GET", ask[0], "", ask[1], ""); w.Code != 200 || answer(w) != `{"settings":{}}` {
			t.Fatal(ask, w.Code, w.Body.String())
		}
	}
	// The website changes them with its CSRF token; the game has no route that does.
	const change = `{"scoreTableCourses":"hard","playOptions":{"speed":20,"doron":false,"abekobe":false,"random":"detarame","neiro":0}}`
	if w := send("PATCH", site, change, "web", "wrong"); w.Code != 403 || !strings.Contains(w.Body.String(), "CSRF_INVALID") {
		t.Fatal("without the CSRF token", w.Code, w.Body.String())
	}
	if w := send("PATCH", game, change, "game", ""); w.Code == 200 {
		t.Fatal("the game changed the settings", w.Body.String())
	}
	if w := send("PATCH", site, change, "web", me.CSRFToken); w.Code != 200 || answer(w) != `{"settings":`+change+`}` {
		t.Fatal("the change", w.Code, w.Body.String())
	}
	if w := send("GET", game, "", "game", ""); w.Code != 200 || answer(w) != `{"settings":`+change+`}` || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("the game's read", w.Code, w.Body.String(), w.Header())
	}
	// A setting cleared follows the device again: the game no longer reads it.
	if w := send("PATCH", site, `{"playOptions":null}`, "web", me.CSRFToken); w.Code != 200 || answer(w) != `{"settings":{"scoreTableCourses":"hard"}}` {
		t.Fatal("the clearing", w.Code, w.Body.String())
	}
	if w := send("GET", game, "", "game", ""); answer(w) != `{"settings":{"scoreTableCourses":"hard"}}` {
		t.Fatal("after the clearing", w.Body.String())
	}
	if w := send("PATCH", site, `{"scoreTableCourses":"edit"}`, "web", me.CSRFToken); w.Code != 400 || !strings.Contains(w.Body.String(), "GAME_SETTINGS_INVALID") {
		t.Fatal("a value there is none of", w.Code, w.Body.String())
	}
}

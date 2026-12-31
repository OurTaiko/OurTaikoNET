package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ourtaiko.dev/net/internal/apidoc"

	"ourtaiko.dev/net/internal/web"
)

func TestGameSessionIsolation(t *testing.T) {
	pool := testDB(t, Fanmade)
	_, err := pool.Exec(context.Background(), `INSERT INTO test_sso_users(id,username,password_hash) VALUES('abd722b06b5255372acb7511472ff700','gameuser','unused')`)
	if err != nil {
		t.Fatal(err)
	}
	app := testServer(t, pool, Config{Origin: "http://localhost:5173"})
	handler := apidoc.Source(t, app.Handler())
	call := func(method, path, body, token, origin, cookie string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: "ourtaiko_session", Value: cookie})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	token := seedGameSession(t, app, "abd722b06b5255372acb7511472ff700")
	scores := call("GET", "/api/game/scores", "", token, "", "")
	if scores.Code != 200 || !strings.Contains(scores.Body.String(), `"scores":[]`) {
		t.Fatal(scores.Code, scores.Body.String())
	}
	for _, c := range []struct {
		method, path, body, token, origin, cookie string
		status                                    int
	}{
		{"GET", "/api/game/bootstrap", "", token, "", "", 404},
		{"GET", "/api/game/catalog", "", "", "", token, 200},
		{"GET", "/api/game/scores", "", "invalid", "", "", 401},
		{"GET", "/api/me/charts", "", token, "", "", 401},
		{"GET", "/api/me/charts", "", "", "", token, 401},
		{"POST", "/api/game/login", `{"username":"gameuser","password":"test-password"}`, "", "", "", 404},
		{"POST", "/api/game/scores", "{}", token, "https://evil.test", "", 403},
		{"POST", "/api/game/scores", "{}", "", "", "", 401},
		{"GET", "/api/game/scores", "", "", "", "", 401},
		{"GET", "/api/game/scores", "", token, "", "", 200},
		{"GET", "/api/game/playlists", "", "", "", "", 401},
		{"GET", "/api/game/playlists", "", token, "", "", 200},
		{"GET", "/api/game/catalog", "", "", "", "", 200},
		{"GET", "/api/game/catalog", "", "invalid", "", "", 200},
		{"POST", "/api/game/scores", "{}", token, "", "", 422},
	} {
		if w := call(c.method, c.path, c.body, c.token, c.origin, c.cookie); w.Code != c.status {
			t.Errorf("%s: want %d got %d %s", c.path, c.status, w.Code, w.Body.String())
		}
	}
	webToken := seedWebSession(t, app, "abd722b06b5255372acb7511472ff700")
	for _, cookie := range []string{"", token, webToken} {
		w := call("GET", "/api/game/catalog", "", "", "", cookie)
		var guest struct {
			User       *User
			Scores     []Score
			Categories []Category
			GenreFrame *int `json:"genreFrame"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &guest) != nil || guest.User != nil || guest.Scores != nil || len(guest.Categories) == 0 {
			t.Fatal("catalog must expose the songs without identity or scores", w.Code, w.Body.String())
		}
		if guest.GenreFrame == nil || *guest.GenreFrame != 10 {
			t.Fatal("catalog must name Fanmade's own folder board (genreFrame 10)", w.Body.String())
		}
		if w = call("POST", "/api/game/scores", "{}", "", "", cookie); w.Code != 401 {
			t.Fatal("guest score submission accepted", w.Code, w.Body.String())
		}
	}
	if w := call("GET", "/api/game/scores", "", webToken, "", ""); w.Code != 401 {
		t.Fatal("browser token accepted as native token")
	}
	if _, err = pool.Exec(context.Background(), `UPDATE test_sessions SET expires_at=now()-interval '1 second' WHERE token_hash=$1`, web.Hash("game:"+token)); err != nil {
		t.Fatal(err)
	}
	if w := call("GET", "/api/game/scores", "", token, "", ""); w.Code != 401 {
		t.Fatal("expired token must request reauthentication", w.Code, w.Body.String())
	}
}

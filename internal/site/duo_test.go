package site

import (
	"net/http/httptest"
	"strings"
	"testing"

	"ourtaiko.dev/net/internal/apidoc"
)

func TestTheGameIsToldWhereRemoteTwoPlayerPlayIs(t *testing.T) {
	sources := []Source{{"fanmade", "OurTaiko Fanmade", echo("fanmade")}}
	ask := func(options ...Option) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		apidoc.Whole(t, Handler(sources, echo("players"), options...)).ServeHTTP(w, httptest.NewRequest("GET", "/api/game/duo", nil))
		return w
	}
	on := ask(WithDuo(Duo{URL: "https://net.example", Protocol: 1, MaxProtocol: 2}))
	if on.Code != 200 || strings.TrimSpace(on.Body.String()) != `{"url":"https://net.example","protocol":1,"maxProtocol":2}` {
		t.Fatalf("%d %s", on.Code, on.Body.String())
	}
	// A server without the service says so itself, whatever it says of Multi-Enso.
	off := ask(WithMultiplay(Multiplay{URL: "https://net.example"}))
	if off.Code != 404 || !strings.Contains(off.Body.String(), `"code":"DUO_UNAVAILABLE"`) {
		t.Fatalf("%d %s", off.Code, off.Body.String())
	}
	// Switching it on or off is seen at once.
	for _, w := range []*httptest.ResponseRecorder{on, off} {
		if got := w.Header().Get("Cache-Control"); got != "no-store" {
			t.Fatalf("%d: cache control %q", w.Code, got)
		}
	}
}

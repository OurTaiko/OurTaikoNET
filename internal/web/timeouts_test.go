package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A body that keeps arriving is read past the server's ReadTimeout, and answered past its
// WriteTimeout, when the handler takes it with IdleBody; without, the same body is cut off.
func TestIdleBodyOutlastsRequestTimeouts(t *testing.T) {
	for _, idle := range []bool{true, false} {
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if idle {
				IdleBody(w, r)
			}
			data, err := io.ReadAll(r.Body)
			if err != nil {
				w.WriteHeader(400)
				return
			}
			_, _ = w.Write(data)
		}))
		srv.Config.ReadTimeout = 300 * time.Millisecond
		srv.Config.WriteTimeout = 300 * time.Millisecond
		srv.Start()
		// Ten pieces 100 ms apart: a second in all, steady throughout.
		body, send := io.Pipe()
		go func() {
			for range 10 {
				time.Sleep(100 * time.Millisecond)
				if _, err := send.Write([]byte("0123456789")); err != nil {
					return
				}
			}
			send.Close()
		}()
		res, err := http.Post(srv.URL, "application/octet-stream", body)
		got := ""
		if err == nil {
			data, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if res.StatusCode == 200 {
				got = string(data)
			}
		}
		srv.Close()
		if want := strings.Repeat("0123456789", 10); idle && got != want {
			t.Fatalf("idle body was cut off: %q %v", got, err)
		} else if !idle && got == want {
			t.Fatal("a body over ReadTimeout arrived without IdleBody; the test proves nothing")
		}
	}
}

package worldadmin

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestTheHallsAreAsTheProgramLastDescribedThem(t *testing.T) {
	var asked atomic.Int32
	answer, code := `{"draining":false,"lobbies":[{"id":"main","name":"Hall","capacity":30,"players":[{"userId":"a","nickname":"A"}]}]}`, 200
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		w.WriteHeader(code)
		io.WriteString(w, answer)
	}))
	defer s.Close()
	now := time.Now()
	c := NewClient(s.URL + "/")
	c.now = func() time.Time { return now }
	ctx := context.Background()

	code = 503
	if got := c.Status(ctx); len(got.Lobbies) != 0 {
		t.Fatal("before it ever answered", got)
	}
	code, now = 200, now.Add(StatusLife)
	for range 3 {
		if got := c.Status(ctx); len(got.Lobbies) != 1 || got.Lobbies[0].Capacity != 30 || len(got.Lobbies[0].Players) != 1 {
			t.Fatal(got)
		}
	}
	if asked.Load() != 2 {
		t.Fatal("asked again within StatusLife", asked.Load())
	}
	// Away, it is as it last was, and is not asked at every request.
	code, now = 503, now.Add(StatusLife)
	for range 3 {
		if got := c.Status(ctx); len(got.Lobbies) != 1 {
			t.Fatal(got)
		}
	}
	if asked.Load() != 3 {
		t.Fatal(asked.Load())
	}
}

func TestAPlayerIsTakenOut(t *testing.T) {
	var got string
	code := 200
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = r.Method + " " + r.URL.Path + " " + string(body)
		w.WriteHeader(code)
	}))
	defer s.Close()
	c := NewClient(s.URL)
	if err := c.Remove(context.Background(), "a", 30); err != nil || got != `POST /remove {"userId":"a","minutes":30}` {
		t.Fatal(got, err)
	}
	code = 500
	if err := c.Remove(context.Background(), "a", 30); err == nil {
		t.Fatal("a failure passed over")
	}
}

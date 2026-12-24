// Package worldadmin is what the site asks of world mode's program (cmd/world) at its admin
// address, which only the containers on their private network reach: who is in the halls, and to
// take a player out of them. The other way, what that program asks of the site, is package
// internal/multiplay/roomsapi.
package worldadmin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	// StatusTimeout is how long the program may take to say who is there: a game waits for it.
	StatusTimeout = time.Second
	// StatusLife is how long what it said stands before it is asked again.
	StatusLife = 3 * time.Second

	removeTimeout  = 5 * time.Second
	maxAnswerBytes = 1 << 20
)

// Status is what GET /status answers: the halls and who is in each.
type Status struct {
	Draining bool    `json:"draining"`
	Lobbies  []Lobby `json:"lobbies"`
}

// Lobby is one hall.
type Lobby struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Capacity int      `json:"capacity"`
	Players  []Player `json:"players"`
}

// Player is a player in a hall.
type Player struct {
	UserID string `json:"userId"`
}

// Client asks the program at one address. Safe for concurrent use.
type Client struct {
	base string
	http *http.Client
	now  func() time.Time

	mu    sync.Mutex
	last  Status
	asked time.Time
	// down is set while the program does not answer, so that it is logged once.
	down bool
}

// NewClient asks the program at base (http://host:port).
func NewClient(base string) *Client {
	return &Client{base: strings.TrimRight(base, "/"), http: &http.Client{}, now: time.Now}
}

// Status is the halls as the program last described them, at most StatusLife ago while it
// answers. While it does not (it is being replaced) they are as they last were, and none
// before it has ever answered: the caller tells the game where the service is either way.
func (c *Client) Status(ctx context.Context) Status {
	// One question at a time: whoever comes meanwhile waits for its answer, StatusTimeout at most.
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.asked.IsZero() && c.now().Sub(c.asked) < StatusLife {
		return c.last
	}
	// The answer is for everyone who asks: one of them leaving does not end the question.
	status, err := c.status(context.WithoutCancel(ctx))
	c.asked = c.now()
	if err == nil {
		c.last = status
	} else if !c.down {
		log.Printf("worldadmin: who is in the halls: %v", err)
	}
	c.down = err != nil
	return c.last
}

func (c *Client) status(ctx context.Context) (status Status, err error) {
	ctx, cancel := context.WithTimeout(ctx, StatusTimeout)
	defer cancel()
	body, err := c.do(ctx, http.MethodGet, "/status", nil)
	if err != nil {
		return status, err
	}
	return status, json.Unmarshal(body, &status)
}

// Remove takes a player out of the halls and keeps them out for minutes. A player who is in none
// is kept out all the same. The program remembers it only as long as it runs.
func (c *Client) Remove(ctx context.Context, user string, minutes int) error {
	ctx, cancel := context.WithTimeout(ctx, removeTimeout)
	defer cancel()
	body, err := json.Marshal(struct {
		UserID  string `json:"userId"`
		Minutes int    `json:"minutes"`
	}{user, minutes})
	if err != nil {
		return err
	}
	if _, err = c.do(ctx, http.MethodPost, "/remove", body); err != nil {
		return err
	}
	// Whoever asks next sees them gone.
	c.mu.Lock()
	c.asked = time.Time{}
	c.mu.Unlock()
	return nil
}

func (c *Client) do(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.http.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(response.Body, maxAnswerBytes))
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, fmt.Errorf("%s %s: the server answered %s", method, path, response.Status)
	}
	return answer, nil
}

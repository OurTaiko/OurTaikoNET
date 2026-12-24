// Command world is world mode (internal/world) as a program of its own: its hall lives in its
// memory, so it is restarted only when its own code changes, and releasing the site, Multi-Enso
// or remote two-player play leaves it alone. It holds no secrets and reads no database: it asks
// the site (internal/multiplay/roomsapi).
//
//	ourtaiko-world                 serves the hall
//	ourtaiko-world drain -wait 20m lets the songs being played end, gives nobody a cabinet, and
//	                               returns when none is left or the wait is over
//
// Configured by the environment:
//
//	WORLD_SITE_INTERNAL_URL  where the site answers this program (its WORLD_INTERNAL_ADDR)
//	WORLD_LISTEN_ADDR        where the gRPC service listens
//	WORLD_ADMIN_ADDR         health, draining, who is in the hall and taking a player out of it;
//	                         for this container and the site's only
//	WORLD_DEV_PLAYERS        local development only: comma-separated player IDs whose development
//	                         sessions are known without asking the site, and an audio hash or chart
//	                         digest of "*" agrees with any (tools/world-sim). Only with a loopback
//	                         WORLD_LISTEN_ADDR
//
// The numbers of the hall, each with a default (world.DefaultSettings), as a number or a duration
// (20s, 1m30s). The game is told those it shows (Welcome.limits, Cabinet.deadline_ms):
//
//	WORLD_CAPACITY           players in the hall (30)
//	WORLD_POSITION_INTERVAL  how often everybody is told who moved (100ms)
//	WORLD_RECONNECT          how long the place of a player who lost the connection is kept (1m)
//	WORLD_QUEUE_GRACE        the same of their place in a queue (30s)
//	WORLD_SEAT_JOIN          for a player's stream to come to the seat they were given (10s)
//	WORLD_WAIT               for a second player to come (10m), and WORLD_WAIT_QUEUED, the same
//	                         while others queue (1m)
//	WORLD_PICK               to pick a song (1m30s)
//	WORLD_SETUP              to be ready for it (1m)
//	WORLD_CHOOSING           for both together, however often a song is taken back (5m)
//	WORLD_RESULT             to look at the result and ask for another song (30s)
//	WORLD_OFFER              to answer "your turn", "sit down with them?" and "queue as two?" (20s)
//	WORLD_SONGS_PER_TURN     songs of a turn while others queue (2)
//	WORLD_QUEUE_LENGTH       places in a cabinet's queue (10)
//	WORLD_WATCH_DELAY        how far behind the players everybody watches (1s)
//	WORLD_WATCH_STALL        without news of a seat before the other is shown without it (2s)
//	WORLD_WATCH_CABINETS     cabinets one player may watch at once (3)
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"ourtaiko.dev/net/internal/duo"
	"ourtaiko.dev/net/internal/multiplay"
	"ourtaiko.dev/net/internal/multiplay/roomsapi"
	"ourtaiko.dev/net/internal/world"
)

const (
	defaultListenAddr = "127.0.0.1:50064"
	defaultAdminAddr  = "127.0.0.1:8087"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	run := serve
	if len(os.Args) > 1 && os.Args[1] == "drain" {
		run = func() error { return drain(os.Args[2:]) }
	}
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func loopback(address string) bool {
	host, _, err := net.SplitHostPort(address)
	ip := net.ParseIP(host)
	return err == nil && (host == "localhost" || ip != nil && ip.IsLoopback())
}

var userID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// settings are the hall's numbers as the environment gives them.
func settings(getenv func(string) string) (world.Settings, error) {
	s := world.DefaultSettings
	for key, value := range map[string]any{
		"WORLD_CAPACITY":          &s.Capacity,
		"WORLD_POSITION_INTERVAL": &s.PositionInterval,
		"WORLD_RECONNECT":         &s.Reconnect,
		"WORLD_QUEUE_GRACE":       &s.QueueGrace,
		"WORLD_SEAT_JOIN":         &s.Join,
		"WORLD_WAIT":              &s.Wait,
		"WORLD_WAIT_QUEUED":       &s.WaitQueued,
		"WORLD_PICK":              &s.Pick,
		"WORLD_SETUP":             &s.Setup,
		"WORLD_CHOOSING":          &s.Choosing,
		"WORLD_RESULT":            &s.Result,
		"WORLD_OFFER":             &s.Offer,
		"WORLD_SONGS_PER_TURN":    &s.SongsPerTurn,
		"WORLD_QUEUE_LENGTH":      &s.QueueLength,
		"WORLD_WATCH_DELAY":       &s.WatchDelay,
		"WORLD_WATCH_STALL":       &s.Stall,
		"WORLD_WATCH_CABINETS":    &s.WatchCabinets,
	} {
		raw := getenv(key)
		if raw == "" {
			continue
		}
		var err error
		var good bool
		switch v := value.(type) {
		case *int:
			*v, err = strconv.Atoi(raw)
			good = *v > 0
		case *time.Duration:
			*v, err = time.ParseDuration(raw)
			good = *v > 0
		}
		if err != nil || !good {
			return s, fmt.Errorf("%s: %q is not what it should be: a number or a duration (20s) above zero", key, raw)
		}
	}
	return s, nil
}

// config is the service as the environment describes it.
func config(listen string) (world.ServerConfig, error) {
	site := os.Getenv("WORLD_SITE_INTERNAL_URL")
	if site == "" {
		return world.ServerConfig{}, errors.New("WORLD_SITE_INTERNAL_URL must say where the site answers this program")
	}
	numbers, err := settings(os.Getenv)
	if err != nil {
		return world.ServerConfig{}, err
	}
	client := roomsapi.NewClient(site)
	cfg := world.ServerConfig{Catalog: client, Authenticate: client.Authenticate, Settings: numbers}
	cfg.Apart = func(ctx context.Context, userID string) ([]string, error) {
		blocks, err := client.WorldBlocks(ctx, userID)
		return slices.Concat(blocks.Users, blocks.By), err
	}
	if raw := os.Getenv("WORLD_DEV_PLAYERS"); raw != "" {
		if !loopback(listen) {
			return world.ServerConfig{}, errors.New("WORLD_DEV_PLAYERS needs a loopback WORLD_LISTEN_ADDR")
		}
		ids := strings.Split(raw, ",")
		for _, id := range ids {
			if !userID.MatchString(id) {
				return world.ServerConfig{}, fmt.Errorf("WORLD_DEV_PLAYERS: %q is no player ID (32 lowercase hex digits)", id)
			}
		}
		log.Printf("%d development players; never use this outside local development", len(ids))
		cfg.Authenticate, cfg.AnyDigest = duo.DevPlayers(ids, client.Authenticate), true
	}
	return cfg, nil
}

func serve() error {
	listen := env("WORLD_LISTEN_ADDR", defaultListenAddr)
	cfg, err := config(listen)
	if err != nil {
		return err
	}
	server := world.NewServer(cfg)

	adminAddr := env("WORLD_ADMIN_ADDR", defaultAdminAddr)
	listener, err := net.Listen("tcp", adminAddr)
	if err != nil {
		return fmt.Errorf("the admin address %s: %w", adminAddr, err)
	}
	admin := &http.Server{Handler: server.AdminHandler(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := admin.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("the admin address stopped: %v", err)
		}
	}()

	if err = server.Start(listen); err != nil {
		return fmt.Errorf("world mode cannot listen on %s: %w", listen, err)
	}
	log.Printf("world mode (gRPC, h2c) listening on %s; asking the site at %s", server.Addr(), os.Getenv("WORLD_SITE_INTERNAL_URL"))

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	server.Stop()
	admin.Close()
	return nil
}

// drain asks the running server, in this container, to let the songs being played end.
func drain(args []string) error {
	flags := flag.NewFlagSet("drain", flag.ExitOnError)
	wait := flags.Duration("wait", 20*time.Minute, "how long to wait for the songs being played")
	flags.Parse(args)
	// This container reaches its own server also where that listens for others.
	_, port, err := net.SplitHostPort(env("WORLD_ADMIN_ADDR", defaultAdminAddr))
	if err != nil {
		return fmt.Errorf("WORLD_ADMIN_ADDR: %w", err)
	}
	base := "http://127.0.0.1:" + port + "/drain"

	// The server gives cabinets again by itself if nobody replaces it soon after the wait.
	limit := *wait + 5*time.Minute
	state, err := askDrain(http.MethodPost, base+"?for="+limit.String())
	if err != nil {
		return err
	}
	deadline := time.Now().Add(*wait)
	var lastSaid time.Time
	for ; ; time.Sleep(2 * time.Second) {
		if state.Busy == 0 {
			fmt.Println("nobody is playing")
			return nil
		}
		if !time.Now().Before(deadline) {
			fmt.Printf("gave up waiting after %s: %d songs are still being played\n", *wait, state.Busy)
			return nil
		}
		if time.Since(lastSaid) >= 30*time.Second {
			fmt.Printf("waiting for %d songs to end\n", state.Busy)
			lastSaid = time.Now()
		}
		if state, err = askDrain(http.MethodGet, base); err != nil {
			return err
		}
	}
}

func askDrain(method, url string) (multiplay.DrainState, error) {
	var state multiplay.DrainState
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return state, err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return state, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return state, fmt.Errorf("the server answered %s", response.Status)
	}
	return state, json.NewDecoder(response.Body).Decode(&state)
}

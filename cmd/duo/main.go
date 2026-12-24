// Command duo is remote two-player play (internal/duo) as a program of its own: its rooms live
// in its memory, so it is restarted only when its own code changes, and releasing the site or
// Multi-Enso leaves them playing. It holds no secrets and reads no database: it asks the site
// (internal/multiplay/roomsapi).
//
//	ourtaiko-duo                 serves the rooms
//	ourtaiko-duo drain -wait 20m lets the songs being played end, begins no others, and returns
//	                             when none is left or the wait is over
//
// Configured by the environment:
//
//	DUO_SITE_INTERNAL_URL  where the site answers this program (its DUO_INTERNAL_ADDR)
//	DUO_LISTEN_ADDR        where the gRPC service listens
//	DUO_ADMIN_ADDR         health and draining, for this container only
//	DUO_DEV_PLAYERS        local development only: comma-separated player IDs whose development
//	                       sessions are known without asking the site, and an audio hash or
//	                       chart digest of "*" agrees with any (tools/duo-smoke). Only with a
//	                       loopback DUO_LISTEN_ADDR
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
	"strings"
	"syscall"
	"time"

	"ourtaiko.dev/net/internal/duo"
	"ourtaiko.dev/net/internal/multiplay"
	"ourtaiko.dev/net/internal/multiplay/roomsapi"
)

const (
	defaultListenAddr = "127.0.0.1:50062"
	defaultAdminAddr  = "127.0.0.1:8085"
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

// config is the service as the environment describes it.
func config(listen string) (duo.ServerConfig, error) {
	site := os.Getenv("DUO_SITE_INTERNAL_URL")
	if site == "" {
		return duo.ServerConfig{}, errors.New("DUO_SITE_INTERNAL_URL must say where the site answers this program")
	}
	client := roomsapi.NewClient(site)
	cfg := duo.ServerConfig{Catalog: client, Authenticate: client.Authenticate}
	if raw := os.Getenv("DUO_DEV_PLAYERS"); raw != "" {
		if !loopback(listen) {
			return duo.ServerConfig{}, errors.New("DUO_DEV_PLAYERS needs a loopback DUO_LISTEN_ADDR")
		}
		ids := strings.Split(raw, ",")
		for _, id := range ids {
			if !userID.MatchString(id) {
				return duo.ServerConfig{}, fmt.Errorf("DUO_DEV_PLAYERS: %q is no player ID (32 lowercase hex digits)", id)
			}
		}
		log.Printf("development players %v; never use this outside local development", ids)
		cfg.Authenticate, cfg.AnyDigest = duo.DevPlayers(ids, client.Authenticate), true
	}
	return cfg, nil
}

func serve() error {
	listen := env("DUO_LISTEN_ADDR", defaultListenAddr)
	cfg, err := config(listen)
	if err != nil {
		return err
	}
	rooms := duo.NewServer(cfg)

	adminAddr := env("DUO_ADMIN_ADDR", defaultAdminAddr)
	listener, err := net.Listen("tcp", adminAddr)
	if err != nil {
		return fmt.Errorf("the admin address %s: %w", adminAddr, err)
	}
	admin := &http.Server{Handler: rooms.AdminHandler(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := admin.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("the admin address stopped: %v", err)
		}
	}()

	if err = rooms.Start(listen); err != nil {
		return fmt.Errorf("remote two-player play cannot listen on %s: %w", listen, err)
	}
	log.Printf("remote two-player play (gRPC, h2c) listening on %s; asking the site at %s", rooms.Addr(), os.Getenv("DUO_SITE_INTERNAL_URL"))

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	rooms.Stop()
	admin.Close()
	return nil
}

// drain asks the running server, in this container, to let the songs being played end.
func drain(args []string) error {
	flags := flag.NewFlagSet("drain", flag.ExitOnError)
	wait := flags.Duration("wait", 20*time.Minute, "how long to wait for the songs being played")
	flags.Parse(args)
	base := "http://" + env("DUO_ADMIN_ADDR", defaultAdminAddr) + "/drain"

	// The server takes players again by itself if nobody replaces it soon after the wait.
	limit := *wait + 5*time.Minute
	state, err := askDrain(http.MethodPost, base+"?for="+limit.String())
	if err != nil {
		return err
	}
	deadline := time.Now().Add(*wait)
	var lastSaid time.Time
	for ; ; time.Sleep(2 * time.Second) {
		if state.Busy == 0 {
			fmt.Printf("nobody is playing (%d rooms open)\n", state.Rooms)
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

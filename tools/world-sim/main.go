// Command world-sim is a hall full of players of world mode (internal/world): each connects as the
// game does, walks about, sits down or queues, plays songs without a game, and watches the others.
//
//	go build -o .data/ourtaiko-world ./cmd/world
//	go run ./tools/world-sim -program .data/ourtaiko-world              # 30 players for a minute
//	go run ./tools/world-sim -program .data/ourtaiko-world -hang 0.5    # on bad lines
//	go run ./tools/world-sim -addr 127.0.0.1:50064 -song fanmade/<id>   # a service that runs already
//
// With -program it starts that program itself, on free ports of this machine, and is the site to
// it: one song, no database. When the time is over it stops it and says what processor time and
// memory it took. With -addr the service must know the players: they are the IDs that
// -do players prints, for its WORLD_DEV_PLAYERS.
//
// What it checks, and exits with 1 when it fails:
//
//   - whoever watches gets every batch of a seat as it was sent, once and in order;
//   - a frame's sync_ms never goes back, and every strike before it of a seat that is not said to
//     have stalled is there;
//   - a play watched to its end is complete;
//   - no step is taken back (with -program): nobody walks faster than allowed.
//
// What it measures: how old what the watchers are shown is as it comes (the game shows it
// watch_delay_ms after it was played; what is older comes too late), how old the positions are, and
// the bytes of all connections, each way.
//
// What the players do: they strike -rate times a second on average, and -length long is a song.
// -hang is the chance that a player's line hangs for 3 s somewhere in a song.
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
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"ourtaiko.dev/net/internal/duo"
	"ourtaiko.dev/net/internal/multiplay"
	"ourtaiko.dev/net/internal/multiplay/roomsapi"
	"ourtaiko.dev/net/internal/world"
)

var (
	do      = flag.String("do", "hall", "hall or players")
	program = flag.String("program", "", "the built cmd/world to start and measure")
	addr    = flag.String("addr", "", "host:port of a service that runs already, instead of -program")
	songID  = flag.String("song", "fanmade/"+strings.Repeat("5", 32), "the song to pick, as source/chartId; with -program there is only this one")
	players = flag.Int("players", 30, "how many there are")
	lasts   = flag.Duration("for", time.Minute, "how long they are there")
	length  = flag.Duration("length", 15*time.Second, "the length of a song")
	rate    = flag.Float64("rate", 10, "strikes a second of a player")
	hang    = flag.Float64("hang", 0, "the chance that a player's line hangs for 3 s in a song")
	shown   = flag.Bool("v", false, "print the program's log")
)

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "world-sim: "+format+"\n", args...)
	os.Exit(1)
}

func ids() (all []string) {
	for i := range *players {
		all = append(all, fmt.Sprintf("d%031x", i+1))
	}
	return all
}

// oneSong is the site's songs as the program asks for them. Its chart is about as long as a real
// one's.
type oneSong struct{ song *multiplay.Song }

func (c oneSong) Get(ctx context.Context, source, chartID string) (*multiplay.Song, error) {
	if source != c.song.Source || chartID != c.song.ChartID {
		return nil, multiplay.ErrChartNotFound
	}
	return c.song, nil
}
func (c oneSong) Random(ctx context.Context) (*multiplay.Song, error) { return c.song, nil }

// playSite answers what the program asks of the site, at the address returned.
func playSite() string {
	source, id, _ := strings.Cut(*songID, "/")
	chart, _ := json.Marshal(map[string]any{"title": "Simulated", "duration": length.Seconds(), "notes": strings.Repeat("1020112010201120,", 250)})
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fail("%v", err)
	}
	go http.Serve(l, roomsapi.WorldHandler(oneSong{&multiplay.Song{Source: source, ChartID: id, Title: "Simulated", ChartJSON: chart}},
		func(context.Context, string) (multiplay.Player, error) {
			return multiplay.Player{}, multiplay.ErrUnauthenticated
		},
		func(context.Context, string) (roomsapi.Blocks, error) { return roomsapi.Blocks{}, nil }))
	return "http://" + l.Addr().String()
}

// freeAddr is an address nobody listens at.
func freeAddr() string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fail("%v", err)
	}
	defer l.Close()
	return l.Addr().String()
}

// start runs the program and waits until it answers.
func start() (process *exec.Cmd, listen, admin string) {
	listen, admin = freeAddr(), freeAddr()
	process = exec.Command(*program)
	process.Env = append(os.Environ(), "WORLD_LISTEN_ADDR="+listen, "WORLD_ADMIN_ADDR="+admin, "WORLD_SITE_INTERNAL_URL="+playSite(),
		"WORLD_DEV_PLAYERS="+strings.Join(ids(), ","))
	if *shown {
		process.Stderr = os.Stderr
	}
	if err := process.Start(); err != nil {
		fail("%v", err)
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if response, err := http.Get("http://" + admin + "/healthz"); err == nil {
			response.Body.Close()
			return process, listen, admin
		}
		if time.Now().After(end) {
			process.Process.Kill()
			fail("%s does not answer (its log: -v)", *program)
		}
	}
}

func main() {
	flag.Parse()
	switch {
	case *do == "players":
		fmt.Println(strings.Join(ids(), ","))
		return
	case *do != "hall":
		fail("-do must be hall or players")
	case (*program == "") == (*addr == ""):
		fail("give either -program or -addr")
	}
	log.SetFlags(0)
	target, admin := *addr, ""
	var process *exec.Cmd
	if *program != "" {
		process, target, admin = start()
	}
	began := time.Now()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, *lasts)
	defer cancel()

	t := newTally()
	var hall []*player
	for i, id := range ids() {
		p, err := newPlayer(i, target, duo.DevSession(id), t)
		if err != nil {
			fail("%v", err)
		}
		hall = append(hall, p)
	}
	go t.sample(ctx)
	var group sync.WaitGroup
	for i, p := range hall {
		group.Go(func() {
			// Not all of them in one moment.
			time.Sleep(time.Duration(i) * 20 * time.Millisecond)
			if err := p.run(ctx); err != nil && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
				t.fault("player %d: %v", i+1, err)
			}
		})
	}
	group.Wait()
	wall := time.Since(began)

	fmt.Printf("%d players for %s: %d songs played to the end, %d plays watched, %d of them to the end\n", *players, wall.Round(time.Second), t.songs, t.watched, t.complete)
	fmt.Printf("  watched, as it came: %s ms old; %.2f %% of %d frames too late for the delay\n", spread(t.lag), 100*float64(t.late)/float64(max(1, len(t.lag))), len(t.lag))
	fmt.Printf("  positions, as they came: %s ms old\n", spread(t.positionAge))
	fmt.Printf("  stalls told: %d; notices: %v\n", t.stalled, t.notices)
	seconds := wall.Seconds()
	fmt.Printf("  bytes a second on the wire: %.0f KB from the server, %.0f KB to it; for one player %.1f and %.1f KB\n",
		float64(t.received.Load())/seconds/1000, float64(t.sent.Load())/seconds/1000,
		float64(t.received.Load())/seconds/1000/float64(*players), float64(t.sent.Load())/seconds/1000/float64(*players))
	for _, method := range slices.Sorted(keys(t.methods)) {
		m := t.methods[method]
		fmt.Printf("    %-8s %6.1f KB/s down, %6.1f KB/s up (messages without framing)\n", method, float64(m.in.Load())/seconds/1000, float64(m.out.Load())/seconds/1000)
	}
	if n := len(t.busy); n > 0 {
		sum := 0.0
		for _, kb := range t.busy {
			sum += kb
		}
		fmt.Printf("  Connect to one player while a song was on at every cabinet (%d s): %.1f KB/s on average, %.1f KB in the fullest second\n", n/len(t.halls), sum/float64(n), slices.Max(t.busy))
	}
	if process != nil {
		if response, err := http.Get("http://" + admin + "/status"); err == nil {
			var status world.Status
			json.NewDecoder(response.Body).Decode(&status)
			response.Body.Close()
			if len(status.Lobbies) > 0 {
				line, _ := json.Marshal(status.Lobbies[0].Metrics)
				fmt.Printf("  the hall counted: %s\n", line)
				if n := status.Lobbies[0].Metrics.MovesTakenBack; n > 0 {
					t.fault("%d steps were taken back", n)
				}
			}
		}
		process.Process.Signal(syscall.SIGTERM)
		if err := process.Wait(); err != nil {
			t.fault("the program ended with %v", err)
		}
		used := process.ProcessState.UserTime() + process.ProcessState.SystemTime()
		peak := float64(process.ProcessState.SysUsage().(*syscall.Rusage).Maxrss)
		if peak < 1<<20*4 {
			// Linux counts in KB, macOS in bytes.
			peak *= 1024
		}
		fmt.Printf("  the program took %.1f %% of one processor and %.0f MB at its most\n", 100*used.Seconds()/seconds, peak/(1<<20))
	}
	if len(t.faults) > 0 {
		for _, f := range t.faults[:min(len(t.faults), 20)] {
			fmt.Println("FAULT", f)
		}
		fail("%d faults", len(t.faults))
	}
	fmt.Println("# all is well")
}

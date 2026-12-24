// Command duo-smoke is players of remote two-player play (internal/duo) for trying the service
// by hand: they connect as the game does and play along without a game.
//
//	go run ./tools/duo-smoke                           # two players, three songs, one after another
//	go run ./tools/duo-smoke -do partner -room 12345   # a partner for a game under test
//	go run ./tools/duo-smoke -do probe                 # is the service there? (no session)
//	go run ./tools/duo-smoke -do token -player <id>    # that player's development session
//
// What it does (-do):
//
//	songs    Two players of its own make a private room, play -songs songs and leave. Each
//	         checks that it got every one of the other's inputs, once and in order, and the
//	         other's counts; that both were given the same new match each time; and that the
//	         song is picked in turns. It exits with 1 when any of that fails.
//	partner  One player enters the room -room, or a quick match, or with -open opens a room and
//	         prints its number, and plays every song until the room closes or it is
//	         interrupted. It picks -song when it is its turn. It cannot make the game's charts,
//	         so it says "*" for their digests, which only a service started with
//	         DUO_DEV_PLAYERS takes for right.
//	probe    Connects without a session. A server that is there answers UNAUTHENTICATED
//	         AUTH_REQUIRED; that is what the command checks.
//	token    Prints the development session of -player and exits.
//
// What it plays: the recording of -record (a game's PlayRecord as it is sent with a score,
// {"inputs": [[ms, type], …]}), the notes of -tja (read with tjaparser, struck -spread ms early
// or late and missed with chance -miss), or without either a strike every -every. The play ends
// at -length, by default the song's.
//
// What the line does to its inputs: each batch leaves -delay and up to -jitter late, in order as
// on any stream, and is lost with chance -loss (and sent again, with all after it, when it is
// not acknowledged). -cut 10s -cut-for 5s
// drops the connection 10 s into every song and comes back 5 s later; -cut-for longer than 15 s
// loses the place.
//
// Where it connects: it asks the site (-site) where the service is, as the game does
// (GET /api/v2/game/duo), unless -addr says. An https address is dialed with TLS, an http one or
// a bare host:port in clear text. scripts/dev.sh with DUO=1 runs both on this machine.
//
// Who it is: -player is a player ID (32 lowercase hex digits), one of the service's
// DUO_DEV_PLAYERS; with -token it is whoever that game session is.
package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"ourtaiko.dev/net/internal/duo"
	pb "ourtaiko.dev/net/internal/duo/duopb"
)

// The players scripts/dev.sh lets in beside DEV_USER_ID.
const (
	firstPlayer  = "d0000000000000000000000000000001"
	secondPlayer = "d0000000000000000000000000000002"
)

var (
	site   = flag.String("site", "http://127.0.0.1:8090", "the site: asked where the service is and which songs there are")
	addr   = flag.String("addr", "", "the service's address (https://host, http://host:port or host:port) instead of what the site says")
	do     = flag.String("do", "songs", "songs, partner, probe or token")
	who    = flag.String("player", secondPlayer, "partner, token: the player's ID")
	token  = flag.String("token", "", "partner: a game session, 64 hex digits, instead of -player's")
	room   = flag.String("room", "", "partner: the 5-digit number of the room to enter; empty: quick match")
	open   = flag.Bool("open", false, "partner: open a private room and print its number")
	songs  = flag.Int("songs", 3, "songs: how many to play")
	songID = flag.String("song", "", "the song to pick, as source/chartId; empty: one the site lists")
	course = flag.String("course", "Oni", "the course to play when the song has it, else its hardest")
	ready  = flag.Duration("ready", 500*time.Millisecond, "the time taken before getting ready, answering a load and wanting another song")

	record = flag.String("record", "", "a PlayRecord as JSON: the inputs to play")
	tja    = flag.String("tja", "", "a TJA file (UTF-8) whose notes to play, on the course played")
	parser = flag.String("tjaparser", os.Getenv("TJAPARSER_BIN"), "tjaparser, for -tja; default $TJAPARSER_BIN")
	spread = flag.Float64("spread", 20, "-tja: how many ms early or late a strike is at most")
	miss   = flag.Float64("miss", 0, "-tja: the chance that a note is not struck")
	every  = flag.Duration("every", 250*time.Millisecond, "without -record and -tja: the time between strikes")
	length = flag.Duration("length", 0, "when the play ends; default the song's length, for -do songs 5s")

	delay  = flag.Duration("delay", 0, "how much later every batch of inputs leaves")
	jitter = flag.Duration("jitter", 0, "up to how much later still, each batch by itself")
	loss   = flag.Float64("loss", 0, "the chance that a batch is lost")
	cut    = flag.Duration("cut", 0, "lose the connection at this time of every song")
	cutFor = flag.Duration("cut-for", 5*time.Second, "come back this long after -cut")
	shown  = flag.Bool("v", false, "print inputs, their answers and clock messages too")
)

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "duo-smoke: "+format+"\n", args...)
	os.Exit(1)
}

// get is a JSON answer of the site.
func get(path string, into any) {
	res, err := http.Get(strings.TrimRight(*site, "/") + path)
	if err != nil {
		fail("the site cannot be asked (give -addr and -song to do without it): %v", err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if res.StatusCode != http.StatusOK || json.Unmarshal(body, into) != nil {
		fail("GET %s answered %d %s", path, res.StatusCode, strings.TrimSpace(string(body[:min(len(body), 300)])))
	}
}

// someSong is the first song the site lists that can be played.
func someSong() string {
	for _, source := range []string{"fanmade", "official"} {
		var list struct {
			Items []struct {
				ID           string            `json:"id"`
				Duration     float64           `json:"duration"`
				Difficulties []json.RawMessage `json:"difficulties"`
			} `json:"items"`
		}
		get("/api/v2/sources/"+source+"/charts", &list)
		for _, c := range list.Items {
			if c.Duration > 0 && len(c.Difficulties) > 0 {
				return source + "/" + c.ID
			}
		}
	}
	fail("the site lists no song; give one with -song")
	return ""
}

// dial connects to the service: with TLS for an https address, in clear text otherwise.
func dial(address string) *grpc.ClientConn {
	target, creds := address, insecure.NewCredentials()
	if strings.Contains(address, "://") {
		u, err := url.Parse(address)
		if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
			fail("%q is not an address of the service", address)
		}
		target = u.Host
		port := ":80"
		if u.Scheme == "https" {
			port, creds = ":443", credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12})
		}
		if u.Port() == "" {
			target += port
		}
	}
	conn, err := grpc.NewClient(target, grpc.WithTransportCredentials(creds))
	if err != nil {
		fail("%v", err)
	}
	fmt.Printf("# dialing %s\n", target)
	return conn
}

func probe(ctx context.Context, client pb.DuoClient) {
	stream, err := client.Connect(ctx)
	if err == nil {
		_, err = stream.Recv()
	}
	st, _ := status.FromError(err)
	fmt.Printf("<- %s %s\n", strings.ToUpper(st.Code().String()), st.Message())
	if st.Code() != codes.Unauthenticated || st.Message() != "AUTH_REQUIRED" {
		fail("a stream without a session should be refused with UNAUTHENTICATED AUTH_REQUIRED")
	}
	fmt.Println("# the service is there")
}

func main() {
	flag.Parse()
	if *do == "token" {
		fmt.Println(duo.DevSession(*who))
		return
	}
	address := *addr
	if address == "" {
		var where struct{ URL string }
		get("/api/v2/game/duo", &where)
		address = where.URL
	}
	conn := dial(address)
	defer conn.Close()
	client := pb.NewDuoClient(conn)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	switch *do {
	case "probe":
		probe(ctx, client)
	case "partner":
		session := *token
		if session == "" {
			session = duo.DevSession(*who)
		}
		p := newPlayer("partner", client, session)
		p.audio, p.digest = "*", "*"
		join := &pb.Join{Target: &pb.Join_QuickMatch{QuickMatch: &pb.QuickMatch{}}}
		if *open {
			join.Target = &pb.Join_CreatePrivate{CreatePrivate: &pb.CreatePrivate{}}
		} else if *room != "" {
			join.Target = &pb.Join_RoomCode{RoomCode: *room}
		}
		if err := p.run(ctx, join); err != nil && ctx.Err() == nil {
			fail("%v", err)
		}
	case "songs":
		if *length == 0 && *record == "" && *tja == "" {
			*length = 5 * time.Second
		}
		if err := playSongs(ctx, client); err != nil {
			fail("%v", err)
		}
	default:
		fail("-do must be songs, partner, probe or token")
	}
}

// playSongs is two players, one room and several songs, and the checks of what each was told.
func playSongs(ctx context.Context, client pb.DuoClient) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	first, second := newPlayer("1P", client, duo.DevSession(firstPlayer)), newPlayer("2P", client, duo.DevSession(secondPlayer))
	done := make(chan error, 2)
	for _, p := range []*player{first, second} {
		p.audio, p.digest, p.stopAfter = "smoke-audio", "smoke-chart", *songs
	}
	go func() {
		done <- first.run(ctx, &pb.Join{Target: &pb.Join_CreatePrivate{CreatePrivate: &pb.CreatePrivate{}}})
	}()
	select {
	case code := <-first.opened:
		go func() { done <- second.run(ctx, &pb.Join{Target: &pb.Join_RoomCode{RoomCode: code}}) }()
	case err := <-done:
		return err
	}
	for range 2 {
		if err := <-done; err != nil {
			return err
		}
	}
	if len(first.played) != *songs || len(second.played) != *songs {
		return fmt.Errorf("played %d and %d songs, not %d", len(first.played), len(second.played), *songs)
	}
	seen := map[string]bool{}
	for i := range first.played {
		a, b := first.played[i], second.played[i]
		if a.match != b.match || seen[a.match] {
			return fmt.Errorf("song %d: the matches are %s and %s", i+1, a.match, b.match)
		}
		seen[a.match] = true
		if want := pb.Seat(i%2 + 1); a.chooser != want || b.chooser != want {
			return fmt.Errorf("song %d was picked by %v (%v), not %v", i+1, a.chooser, b.chooser, want)
		}
		for _, pair := range [][2]*song{{a, b}, {b, a}} {
			if err := pair[0].same(pair[1]); err != nil {
				return fmt.Errorf("song %d: %w", i+1, err)
			}
		}
	}
	fmt.Printf("# all is well: %d songs, every input arrived once and in order\n", *songs)
	return nil
}

package app

import (
	"context"
	"errors"
	"log"
	"strings"

	"ourtaiko.dev/net/internal/chat"
	"ourtaiko.dev/net/internal/multiplay/roomsapi"
	"ourtaiko.dev/net/internal/site"
	"ourtaiko.dev/net/internal/worldadmin"
)

// World configures world mode, the program cmd/world: as with remote two-player play (duo.go),
// this one tells the game where it is and answers what it asks, whom to keep apart included. This
// one asks that one, too: who is in its halls, and to take a player out of them.
type World struct {
	// InternalAddr is the host:port cmd/world asks for players, songs and blocks. Never give it
	// to the reverse proxy. Empty: the service is off, and the game is told so.
	InternalAddr string
	// AdminURL is where cmd/world answers this program (its WORLD_ADMIN_ADDR), http://host:port;
	// needed with InternalAddr.
	AdminURL string
	// PublicURL is what the game is told to dial (GET /api/v2/game/world); empty is the site's
	// address the game asked at.
	PublicURL string
}

// The versions of world mode's protocol (world.proto, Enter.protocol) cmd/world speaks.
const minWorldProtocol, worldProtocol = 1, 1

func (a *App) configureWorld(cfg Config) error {
	if cfg.World.InternalAddr == "" {
		return nil
	}
	if cfg.World.AdminURL == "" {
		return errors.New("world mode (WORLD_INTERNAL_ADDR) needs WORLD_ADMIN_URL, where cmd/world answers this program")
	}
	blocks := func(ctx context.Context, user string) (roomsapi.Blocks, error) {
		blocked, by, err := chat.Store{DB: a.shared}.Blocks(ctx, user)
		return roomsapi.Blocks{Users: blocked, By: by}, err
	}
	a.worldAPI = roomsAPIServer(cfg.World.InternalAddr, roomsapi.WorldHandler(newRoomSongs(a.Fanmade, a.Official), gamePlayer(a.Fanmade), blocks))
	a.worldAdmin = worldadmin.NewClient(cfg.World.AdminURL)
	a.worldSite = &site.World{URL: cfg.World.PublicURL, Protocol: minWorldProtocol, MaxProtocol: worldProtocol, Halls: a.worldHalls}
	if a.worldSite.URL == "" {
		a.worldSite.URL, a.worldSite.AtSite = strings.TrimRight(cfg.Origin, "/"), true
	}
	return nil
}

// worldHalls is the halls as the game is told of them.
func (a *App) worldHalls(ctx context.Context) []site.WorldLobby {
	halls := []site.WorldLobby{}
	for _, l := range a.worldAdmin.Status(ctx).Lobbies {
		halls = append(halls, site.WorldLobby{ID: l.ID, Name: l.Name, Capacity: l.Capacity, Online: len(l.Players)})
	}
	return halls
}

// startWorld makes what cmd/world asks listen, as startDuo does cmd/duo's.
func (a *App) startWorld() (err error) {
	if a.worldAPI == nil {
		return nil
	}
	if a.worldAPIAddr, err = serveInternal("world mode's internal API", a.worldAPI); err == nil {
		log.Printf("world mode's internal API is listening on %s; the game is told to dial %s", a.worldAPIAddr, a.worldSite.URL)
	}
	return err
}

// WorldAPIAddr is the address cmd/world asks once Start ran; empty when the service is off.
func (a *App) WorldAPIAddr() string {
	if a.worldAPIAddr == nil {
		return ""
	}
	return a.worldAPIAddr.String()
}

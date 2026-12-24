package app

import (
	"log"
	"strings"

	"ourtaiko.dev/net/internal/duo"
	"ourtaiko.dev/net/internal/multiplay/roomsapi"
	"ourtaiko.dev/net/internal/site"
)

// Duo configures remote two-player play, the program cmd/duo: this one tells the game where it
// is, and tells it who a game session belongs to and what the songs are, as it tells Multi-Enso
// (multiplay.go).
type Duo struct {
	// InternalAddr is the host:port cmd/duo asks for players and songs. Never give it to the
	// reverse proxy. Empty: the service is off, and the game is told so.
	InternalAddr string
	// PublicURL is what the game is told to dial (GET /api/v2/game/duo); empty is the site's
	// address the game asked at.
	PublicURL string
}

func (a *App) configureDuo(cfg Config) {
	if cfg.Duo.InternalAddr == "" {
		return
	}
	a.duoAPI = roomsAPIServer(cfg.Duo.InternalAddr, roomsapi.Handler(newRoomSongs(a.Fanmade, a.Official), gamePlayer(a.Fanmade)))
	a.duoSite = &site.Duo{URL: cfg.Duo.PublicURL, Protocol: duo.MinProtocol, MaxProtocol: duo.Protocol}
	if a.duoSite.URL == "" {
		a.duoSite.URL, a.duoSite.AtSite = strings.TrimRight(cfg.Origin, "/"), true
	}
}

// startDuo makes what cmd/duo asks listen, when the service is on. A port that cannot be had is
// a deployment error, found as the program starts.
func (a *App) startDuo() (err error) {
	if a.duoAPI == nil {
		return nil
	}
	if a.duoAPIAddr, err = serveInternal("remote two-player play's internal API", a.duoAPI); err == nil {
		log.Printf("remote two-player play's internal API is listening on %s; the game is told to dial %s", a.duoAPIAddr, a.duoSite.URL)
	}
	return err
}

// DuoAPIAddr is the address cmd/duo asks once Start ran; empty when the service is off.
func (a *App) DuoAPIAddr() string {
	if a.duoAPIAddr == nil {
		return ""
	}
	return a.duoAPIAddr.String()
}

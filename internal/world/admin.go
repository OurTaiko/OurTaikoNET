package world

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

// maxRemoval is the longest an account is kept out, in minutes: a month, which is longer than the
// server runs, and it remembers nobody after that.
const maxRemoval = 30 * 24 * 60

// Status is who is in the halls and what they have counted.
func (s *Server) Status() Status {
	return Status{Draining: s.tables.DrainState().Draining, Lobbies: []LobbyStatus{s.hall.status()}}
}

// AdminHandler is what the publish script and the site (internal/worldadmin) ask of a running
// server, on an address only the containers' private network reaches:
//
//	GET    /healthz          the process is up
//	GET    /status           the Status
//	POST   /remove           {"userId", "minutes"}: takes a player out and keeps them out
//	GET    /drain            the multiplay.DrainState: Rooms are the cabinets at which somebody
//	                         sits, Busy those at which a song is played or loaded
//	POST   /drain?for=25m    drain for that long at most, so that a publish that died does not
//	                         leave the server refusing players for ever
//	DELETE /drain            stop draining
func (s *Server) AdminHandler() http.Handler {
	var (
		mu   sync.Mutex
		lift *time.Timer
	)
	reply := func(w http.ResponseWriter, value any) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(value)
	}
	// drain begins draining for limit, or with zero ends it, and answers the state.
	drain := func(w http.ResponseWriter, limit time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		if lift != nil {
			lift.Stop()
			lift = nil
		}
		if limit > 0 {
			lift = time.AfterFunc(limit, func() {
				s.cfg.Logf("world: still running %s after draining began: cabinets are given again", limit)
				s.Drain(false)
			})
		}
		s.Drain(limit > 0)
		reply(w, s.tables.DrainState())
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) { reply(w, s.Status()) })
	mux.HandleFunc("POST /remove", func(w http.ResponseWriter, r *http.Request) {
		var asked struct {
			UserID  string `json:"userId"`
			Minutes int    `json:"minutes"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&asked); err != nil || asked.UserID == "" || asked.Minutes < 0 {
			http.Error(w, "userId and minutes are required", http.StatusBadRequest)
			return
		}
		s.hall.Remove(asked.UserID, time.Duration(min(asked.Minutes, maxRemoval))*time.Minute)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /drain", func(w http.ResponseWriter, r *http.Request) { reply(w, s.tables.DrainState()) })
	mux.HandleFunc("POST /drain", func(w http.ResponseWriter, r *http.Request) {
		limit, err := time.ParseDuration(r.URL.Query().Get("for"))
		if err != nil || limit <= 0 {
			http.Error(w, "for must be a duration, such as 25m", http.StatusBadRequest)
			return
		}
		drain(w, limit)
	})
	mux.HandleFunc("DELETE /drain", func(w http.ResponseWriter, r *http.Request) { drain(w, 0) })
	return mux
}

// logMetrics writes a line now and then while somebody is there.
func (s *Server) logMetrics() {
	ticker := time.NewTicker(logEvery)
	defer ticker.Stop()
	for {
		select {
		case <-s.quit:
			return
		case <-ticker.C:
			if l := s.hall.status(); len(l.Players) > 0 {
				counted, _ := json.Marshal(l.Metrics)
				s.cfg.Logf("world: %d players in %s, %d songs being played; %s", len(l.Players), l.ID, s.tables.DrainState().Busy, counted)
			}
		}
	}
}

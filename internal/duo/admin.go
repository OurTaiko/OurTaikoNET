package duo

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

// AdminHandler is what the publish script asks of a running server, on an address only the
// container itself can reach, as Multi-Enso's:
//
//	GET    /healthz          the process is up
//	GET    /drain            the DrainState
//	POST   /drain?for=25m    drain for that long at most, so that a publish that died does not
//	                         leave the server refusing players for ever
//	DELETE /drain            stop draining
func (s *Server) AdminHandler() http.Handler {
	var (
		mu   sync.Mutex
		lift *time.Timer
	)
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
				s.logf("duo: still running %s after draining began: taking players again", limit)
				s.manager.Drain(false)
			})
		}
		s.manager.Drain(limit > 0)
		s.answerState(w)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("GET /drain", func(w http.ResponseWriter, r *http.Request) { s.answerState(w) })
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

func (s *Server) answerState(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s.manager.DrainState())
}

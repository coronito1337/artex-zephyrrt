package server

import "net/http"

// features exposes install-level feature flags to the static console. The
// console is built once; this is how it hides an optional workspace without a
// second frontend build.
func (s *Server) features(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{
		"bounty": s.bountyEnabled,
	})
}

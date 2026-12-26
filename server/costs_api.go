package server

import (
	"net/http"
	"strconv"
	"strings"
)

// pgCostSummary returns the LLM spend ledger grouped by model, project,
// client, company, activity lane and recent calls. It is deliberately a live
// ledger view: task attribution is read from the current tasks row and archived
// task archives are not expanded into project/client rows.
func (s *Server) pgCostSummary(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	days := 30
	if raw := strings.TrimSpace(r.URL.Query().Get("days")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 && n <= 3650 {
			days = n
		}
	}
	summary, err := pg.CostSummary(r.Context(), days)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, summary)
}

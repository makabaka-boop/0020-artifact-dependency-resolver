package httpapi

import (
	"net/http"

	"artifactrepo/internal/httpx"
)

// handleMetrics handles GET /metrics rendering the Prometheus exposition.
func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	s.metrics.ServeHTTP(w, r)
}

// handleHealthDetails handles GET /healthz/details returning DB status and
// runtime metrics as a JSON document.
func (s *Server) handleHealthDetails(w http.ResponseWriter, r *http.Request) {
	dbStatus := "ok"
	status := http.StatusOK
	if err := s.store.Ping(r.Context()); err != nil {
		dbStatus = "down"
		status = http.StatusServiceUnavailable
	}
	snap := s.metrics.Snapshot()
	httpx.WriteJSON(w, status, map[string]any{
		"status":         map[bool]string{true: "ok", false: "degraded"}[dbStatus == "ok"],
		"database":       dbStatus,
		"uptime_seconds": snap.UptimeSeconds,
		"counters":       snap.Counters,
		"gauges":         snap.Gauges,
	})
}

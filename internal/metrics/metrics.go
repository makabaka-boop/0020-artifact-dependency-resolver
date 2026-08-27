// Package metrics exposes an in-process metrics registry with counters and
// gauges used by the HTTP layer for the /metrics and health-details endpoints.
package metrics

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Registry holds counters and gauges safe for concurrent use.
type Registry struct {
	mu       sync.RWMutex
	counters map[string]int64
	gauges   map[string]int64
	started  time.Time
}

// New builds an empty Registry and records the start time.
func New() *Registry {
	return &Registry{
		counters: map[string]int64{},
		gauges:   map[string]int64{},
		started:  time.Now(),
	}
}

// Inc increments a counter by 1.
func (r *Registry) Inc(name string) { r.Add(name, 1) }

// Add increments a counter by delta.
func (r *Registry) Add(name string, delta int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.counters[name] += delta
}

// Set assigns a gauge value.
func (r *Registry) Set(name string, v int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gauges[name] = v
}

// Get returns the current counter value.
func (r *Registry) Get(name string) int64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.counters[name]
}

// Snapshot returns a copy of the current state.
func (r *Registry) Snapshot() Snapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c := make(map[string]int64, len(r.counters))
	for k, v := range r.counters {
		c[k] = v
	}
	g := make(map[string]int64, len(r.gauges))
	for k, v := range r.gauges {
		g[k] = v
	}
	return Snapshot{Counters: c, Gauges: g, UptimeSeconds: int64(time.Since(r.started).Seconds())}
}

// Snapshot is an immutable view of the registry.
type Snapshot struct {
	Counters      map[string]int64 `json:"counters"`
	Gauges        map[string]int64 `json:"gauges"`
	UptimeSeconds int64            `json:"uptime_seconds"`
}

// ServeHTTP renders the registry in Prometheus text exposition format.
func (r *Registry) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	snap := r.Snapshot()
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	_, _ = w.Write([]byte("# HELP uptime_seconds process uptime in seconds\n"))
	_, _ = w.Write([]byte("# TYPE uptime_seconds gauge\n"))
	_, _ = w.Write([]byte("uptime_seconds " + strconv.FormatInt(snap.UptimeSeconds, 10) + "\n"))
	for k, v := range snap.Counters {
		_, _ = fmt.Fprintf(w, "# TYPE %s counter\n%s %d\n", k, k, v)
	}
	for k, v := range snap.Gauges {
		_, _ = fmt.Fprintf(w, "# TYPE %s gauge\n%s %d\n", k, k, v)
	}
}

// JSON renders the snapshot as JSON for the health-details endpoint.
func (r *Registry) JSON() ([]byte, error) {
	return json.Marshal(r.Snapshot())
}

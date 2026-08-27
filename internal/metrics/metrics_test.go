package metrics

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRegistryCountersAndGauges(t *testing.T) {
	r := New()
	r.Inc("uploads")
	r.Inc("uploads")
	r.Add("bytes", 1024)
	r.Set("active", 7)

	snap := r.Snapshot()
	if snap.Counters["uploads"] != 2 {
		t.Errorf("uploads counter = %d, want 2", snap.Counters["uploads"])
	}
	if snap.Counters["bytes"] != 1024 {
		t.Errorf("bytes counter = %d, want 1024", snap.Counters["bytes"])
	}
	if snap.Gauges["active"] != 7 {
		t.Errorf("active gauge = %d, want 7", snap.Gauges["active"])
	}
	if snap.UptimeSeconds < 0 {
		t.Errorf("uptime should be non-negative")
	}
}

func TestRegistryServeHTTP(t *testing.T) {
	r := New()
	r.Inc("uploads")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	body := rec.Body.String()
	if !strings.Contains(body, "uploads 1") {
		t.Errorf("metrics output missing uploads counter: %q", body)
	}
	if !strings.Contains(body, "uptime_seconds") {
		t.Errorf("metrics output missing uptime: %q", body)
	}
}

func TestRegistryJSON(t *testing.T) {
	r := New()
	r.Inc("x")
	b, err := r.JSON()
	if err != nil {
		t.Fatalf("JSON: %v", err)
	}
	if !strings.Contains(string(b), `"x":1`) {
		t.Errorf("JSON missing counter: %s", b)
	}
}

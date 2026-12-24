package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSwitchHistoryAndFlightRecorderRingBuffers(t *testing.T) {
	s := &serverState{cfg: appConfig{DataDir: t.TempDir()}}
	for i := 0; i < switchHistoryLimit+15; i++ {
		s.recordSwitchEvent("vpn-main", "secret-node-a", "secret-node-b", "failover", "198.51.100.42:443")
	}
	sw := s.switchHistoryReport()
	events := sw["events"].([]switchHistoryEntry)
	if len(events) != switchHistoryLimit {
		t.Fatalf("switchHistory len = %d, want %d", len(events), switchHistoryLimit)
	}
	// Identical switch flight events inside dedup window must be collapsed.
	fevents := s.flightRecorderReport()["events"].([]flightEvent)
	if len(fevents) != 1 {
		t.Fatalf("expected deduped flightRecorder len = 1, got %d", len(fevents))
	}
	// Redacted reports must never leak raw addresses, tags, or device IPs.
	s.recordFlightEvent("p2p-guard", "warn", "192.168.50.77 detected", map[string]any{"devices": []string{"192.168.50.77"}, "dryRun": true})
	redSw := s.redactedSwitchHistoryReport(map[string]string{"secret-node-a": "proxy-1", "secret-node-b": "proxy-2"})
	redFl := s.redactedFlightRecorderReport(map[string]string{"secret-node-a": "proxy-1", "secret-node-b": "proxy-2"})
	swBlob := redSw["events"].([]map[string]any)[0]
	if swBlob["from"] != "proxy-1" || swBlob["to"] != "proxy-2" || swBlob["detail"] != nil {
		t.Fatalf("unexpected redacted switch event: %#v", swBlob)
	}
	for _, item := range redFl["events"].([]map[string]any) {
		if item["summary"] != nil || item["meta"] != nil {
			t.Fatalf("redacted flight event leaked summary/meta: %#v", item)
		}
		if item["kind"] == "p2p-guard" && item["deviceCount"] != 1 {
			t.Fatalf("expected deviceCount=1, got %#v", item)
		}
	}

	s.clearSwitchHistory()
	if got := len(s.switchHistoryReport()["events"].([]switchHistoryEntry)); got != 0 {
		t.Fatalf("expected cleared switchHistory, got %d", got)
	}
	s.clearFlightRecorder()
	if got := len(s.flightRecorderReport()["events"].([]flightEvent)); got != 0 {
		t.Fatalf("expected cleared flightRecorder, got %d", got)
	}
}

func TestClearFlightRecorderReportsWriteError(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &serverState{cfg: appConfig{DataDir: blocker}}
	s.flightEventsLoaded = true
	s.flightEvents = []flightEvent{{Kind: "ram-spike", Summary: "keep"}}
	res := s.clearFlightRecorder()
	if res["ok"] == true || strings.TrimSpace(fmt.Sprint(res["error"])) == "" {
		t.Fatalf("expected write error, got %#v", res)
	}
	if len(s.flightEvents) != 1 {
		t.Fatalf("failed clear must keep existing in-memory events")
	}
}

func TestMemUsedPercentFromMeminfo(t *testing.T) {
	pct, used, total := memUsedPercentFromMeminfo("MemTotal:       1024000 kB\nMemAvailable:    102400 kB\n")
	if total != 1000 || used != 900 || pct < 89.9 || pct > 90.1 {
		t.Fatalf("got pct=%v used=%d total=%d", pct, used, total)
	}
}

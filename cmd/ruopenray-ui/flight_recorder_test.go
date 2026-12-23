package main

import (
	"testing"
)

func TestSwitchHistoryAndFlightRecorderRingBuffers(t *testing.T) {
	s := &serverState{cfg: appConfig{DataDir: t.TempDir()}}
	for i := 0; i < switchHistoryLimit+15; i++ {
		s.recordSwitchEvent("vpn-main", "a", "b", "failover", "test")
	}
	sw := s.switchHistoryReport()
	events := sw["events"].([]switchHistoryEntry)
	if len(events) != switchHistoryLimit {
		t.Fatalf("switchHistory len = %d, want %d", len(events), switchHistoryLimit)
	}
	fl := s.flightRecorderReport()
	fevents := fl["events"].([]flightEvent)
	if len(fevents) != switchHistoryLimit+15 {
		t.Fatalf("flightRecorder len = %d, want %d", len(fevents), switchHistoryLimit+15)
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

func TestMemUsedPercentFromMeminfo(t *testing.T) {
	pct, used, total := memUsedPercentFromMeminfo("MemTotal:       1024000 kB\nMemAvailable:    102400 kB\n")
	if total != 1000 || used != 900 || pct < 89.9 || pct > 90.1 {
		t.Fatalf("got pct=%v used=%d total=%d", pct, used, total)
	}
}

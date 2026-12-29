package main

import (
	"strings"
	"testing"
	"time"
)

func TestFailoverNextDelay(t *testing.T) {
	start := time.Unix(1000, 0)
	for _, tt := range []struct {
		interval, elapsed, want int
	}{
		{30, 8, 22},  // A timed-out favorite must not turn 30s into 60s.
		{30, 30, 30}, // No back-to-back probes after a long round.
		{30, 38, 22},
		{45, 30, 15}, // An interval need not be a multiple of the settings poll.
		{60, 8, 30},
		{60, 38, 22},
		{3600, 5, 30},
	} {
		now := start.Add(time.Duration(tt.elapsed) * time.Second)
		got := failoverNextDelay(start, now, time.Duration(tt.interval)*time.Second)
		if got != time.Duration(tt.want)*time.Second {
			t.Errorf("interval=%d elapsed=%d: got %v, want %ds", tt.interval, tt.elapsed, got, tt.want)
		}
	}
	if got := failoverNextDelay(time.Time{}, start, 30*time.Second); got != 30*time.Second {
		t.Errorf("disabled watchdog: got %v", got)
	}
}

func TestFailoverSlowChecksKeepRecoveryWindow(t *testing.T) {
	start := time.Unix(1000, 0)
	now := start
	const interval = 30 * time.Second
	h := groupHealth{Active: "backup", Favorite: "primary"}
	g := failoverGroup{BalancerTag: "vpn", Reserves: []string{"backup"}}
	for round := 0; round <= 10; round++ {
		done := now.Add(8 * time.Second)
		h.sample(done, interval, true, true)
		if got := h.choose(g, 3, nil); (got == h.Favorite) != (round == 10) {
			t.Fatalf("round %d: unexpected choice %q after %ds", round, got, h.StableSec)
		}
		now = done.Add(failoverNextDelay(now, done, interval))
	}
	if h.StableSec != 300 {
		t.Fatalf("got %ds of recovery", h.StableSec)
	}
}

func TestFailoverIntermittentLoss(t *testing.T) {
	cfg := defaultFailoverSettings()
	cfg.IntervalSec = 30
	g := failoverGroup{BalancerTag: "g", Reserves: []string{"direct-fi", "se", "ee", "nl", "last"}, DetectInstability: true}
	h := groupHealth{Active: "se", Favorite: "fi"}
	start := time.Unix(1000, 0)
	for i, ok := range []bool{false, true, false, true, false} {
		h.sampleGroup(start.Add(time.Duration(i)*30*time.Second), cfg, g, ok, false)
		if h.needsReserve(g, 3) != (i == 4) {
			t.Fatalf("round %d: %+v", i, h)
		}
	}
	if h.RecentFails != 3 || h.Fails != 1 {
		t.Fatalf("unexpected counters: %+v", h)
	}
	for _, tt := range []struct{ up, want string }{
		{"direct-fi ee nl last", "ee"},
		{"direct-fi nl last", "nl"},
		{"direct-fi", "direct-fi"},
		{"", ""},
	} {
		got := h.choose(g, cfg.FailThreshold, func(tag string) bool { return strings.Contains(tt.up, tag) })
		if got != tt.want {
			t.Errorf("available %q: got %q want %q", tt.up, got, tt.want)
		}
	}
	legacy := g
	legacy.DetectInstability = false
	if h.choose(legacy, 3, nil) != "" {
		t.Fatal("legacy group switched early")
	}
	h.sampleGroup(start.Add(150*time.Second), cfg, g, true, false)
	if h.RecentFails != 2 || h.needsReserve(g, 3) {
		t.Fatal("old result did not expire")
	}
	h.sampleGroup(start.Add(280*time.Second), cfg, g, false, false)
	if h.RecentFails != 1 || h.needsReserve(g, 3) {
		t.Fatal("stale window reused")
	}
}

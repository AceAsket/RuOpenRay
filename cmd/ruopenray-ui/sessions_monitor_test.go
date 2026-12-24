package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestParseConntrackSessionsAndFilters(t *testing.T) {
	sample := strings.Join([]string{
		"ipv4     2 tcp      6 32 ESTABLISHED src=192.168.50.10 dst=1.1.1.1 sport=51234 dport=443 packets=12 bytes=4096 src=1.1.1.1 dst=192.168.50.10 sport=443 dport=51234 packets=8 bytes=8192 [ASSURED] mark=0 use=2",
		"ipv4     2 udp     17 29 src=192.168.50.20 dst=8.8.8.8 sport=53000 dport=53 packets=2 bytes=160 src=8.8.8.8 dst=192.168.50.20 sport=53 dport=53000 packets=2 bytes=220 mark=0 use=2",
		"ipv4     2 tcp      6 60 ESTABLISHED src=192.168.50.10 dst=192.168.50.1 sport=54000 dport=22 packets=5 bytes=500 mark=0 use=2",
	}, "\n")
	items := parseConntrackSessions(strings.NewReader(sample))
	if len(items) != 3 {
		t.Fatalf("expected 3 sessions, got %d", len(items))
	}
	if items[0].Bytes != 12288 || items[0].SrcIP != "192.168.50.10" {
		t.Fatalf("expected highest-byte session first, got %#v", items[0])
	}
	if !sessionMatchesFilter(items[0], "192.168.50.10", "", "443") {
		t.Fatal("expected filter match for 192.168.50.10:443")
	}
	if sessionMatchesFilter(items[2], "192.168.50.10", "", "") {
		t.Fatal("unexpected filter match for different device")
	}
	if !isProtectedAdminSession(items[1], "9090") {
		t.Fatal("SSH session must be protected")
	}
	if isProtectedAdminSession(items[0], "9090") {
		t.Fatal("normal HTTPS session must not be protected")
	}
}

func TestIsBlockedRouteTag(t *testing.T) {
	if isBlockedRouteTag("unblock-fi", "route=unblock-fi") {
		t.Fatal("unblock route must not be treated as blocked")
	}
	if !isBlockedRouteTag("block", "") || !isBlockedRouteTag("blackhole", "") {
		t.Fatal("block and blackhole routes must be treated as blocked")
	}
}

func TestCloseSessionsValidationAndBounds(t *testing.T) {
	s := &serverState{cfg: appConfig{DataDir: t.TempDir(), Port: "9090"}}
	stub := func(time.Duration, string, ...string) map[string]any {
		return map[string]any{"ok": false, "stderr": "boom"}
	}
	for _, payload := range []map[string]any{
		{},
		{"mode": "bulk"},
		{"mode": "all"},
		{"mode": "all", "confirm": true, "route": "vpn-fi"},
	} {
		res := s.closeSessionsWithRunner(context.Background(), payload, stub)
		if res["ok"] == true {
			t.Fatalf("expected rejection for payload %#v", payload)
		}
	}

	active := make([]sessionEntry, 0, 205)
	for i := 0; i < 205; i++ {
		active = append(active, sessionEntry{
			Proto: "tcp", SrcIP: "192.168.50.10", DstIP: fmt.Sprintf("198.51.100.%d", (i%250)+1),
			SrcPort: 40000 + i, DstPort: 443,
		})
	}
	calls := 0
	res := s.executeBulkSessionClose(context.Background(), active, "", "", func(time.Duration, string, ...string) map[string]any {
		calls++
		return map[string]any{"ok": false, "stderr": "fail"}
	})
	if calls != sessionsMaxCloseAttempts {
		t.Fatalf("calls = %d, want %d", calls, sessionsMaxCloseAttempts)
	}
	if res["ok"] != false || res["failed"] != 200 || res["remaining"] != 5 {
		t.Fatalf("unexpected bounded failure result: %#v", res)
	}
}

func TestScanConntrackTopAndClosedRing(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 300; i++ {
		fmt.Fprintf(&b, "ipv4 2 tcp 6 32 ESTABLISHED src=192.168.50.10 dst=198.51.100.%d sport=%d dport=443 packets=1 bytes=%d mark=0 use=2\n", (i%250)+1, 20000+i, i*10)
	}
	top, snap, err := scanConntrackTop(strings.NewReader(b.String()), 5, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(top) != 5 || len(snap) != 300 || top[0].Bytes != 3000 {
		t.Fatalf("unexpected top/snap: len(top)=%d len(snap)=%d first=%#v", len(top), len(snap), top[0])
	}
	s := &serverState{}
	for i := 0; i < sessionsClosedLimit+25; i++ {
		s.appendClosedRingLocked(sessionEntry{ID: fmt.Sprintf("id-%d", i)})
	}
	closed := s.snapshotClosedRing()
	if len(closed) != sessionsClosedLimit || closed[0].ID != fmt.Sprintf("id-%d", sessionsClosedLimit+24) {
		t.Fatalf("unexpected closed ring len=%d first=%s", len(closed), closed[0].ID)
	}
}

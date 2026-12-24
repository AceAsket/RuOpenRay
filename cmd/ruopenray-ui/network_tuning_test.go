package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNetworkTuningHelpers(t *testing.T) {
	iface := detectDefaultWANInterface("default via 95.165.96.1 dev eth1 proto static src 95.165.105.220 metric 10\n")
	if iface != "eth1" {
		t.Fatalf("iface = %q, want eth1", iface)
	}
	if got := detectDefaultWANInterface("default via 10.0.0.1 dev bad;id\n"); got != "" {
		t.Fatalf("unsafe iface must be rejected, got %q", got)
	}
	sysctl := renderNetworkTuningSysctl(networkTuningConfig{
		CongestionControl: "bbr",
		TCPFastOpen:       3,
		SQMMode:           "cake",
	})
	for _, want := range []string{
		"net.ipv4.tcp_congestion_control = bbr",
		"net.core.default_qdisc = cake",
		"net.ipv4.tcp_fastopen = 3",
	} {
		if !strings.Contains(sysctl, want) {
			t.Fatalf("missing %q in sysctl:\n%s", want, sysctl)
		}
	}
}

func TestNetworkTuningScopesAndRollback(t *testing.T) {
	dir := t.TempDir()
	s := &serverState{cfg: appConfig{DataDir: dir}}
	sysctlPath := filepath.Join(dir, "99-tuning.conf")
	status := map[string]any{
		"availableCongestionControls": []string{"reno", "cubic", "bbr"},
		"currentCongestionControl":    "cubic",
		"currentDefaultQdisc":         "fq_codel",
		"currentTcpFastOpen":          1,
		"detectedInterface":           "eth1",
		"tcAvailable":                 true,
		"cakeAvailable":               true,
		"activeQdisc":                 "qdisc fq_codel 0: root refcnt 2",
	}

	var calls []string
	res := s.applyNetworkTuningWith(map[string]any{"scope": "tcp", "congestionControl": "bbr"}, status, sysctlPath, func(_ time.Duration, name string, args ...string) map[string]any {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return map[string]any{"ok": true}
	}, os.WriteFile)
	if res["ok"] != true {
		t.Fatalf("tcp apply failed: %#v", res)
	}
	for _, call := range calls {
		if strings.HasPrefix(call, "tc ") || strings.Contains(call, "default_qdisc") {
			t.Fatalf("tcp save must not touch qdisc/tc, saw: %s", call)
		}
	}

	// Foreign qdisc must not be replaced without confirmation.
	foreign := s.applyNetworkTuningWith(map[string]any{"scope": "sqm", "sqmMode": "cake"}, status, sysctlPath, func(time.Duration, string, ...string) map[string]any {
		t.Fatal("must not call sysctl or tc when foreign qdisc is unconfirmed")
		return nil
	}, os.WriteFile)
	if foreign["ok"] == true {
		t.Fatalf("expected foreign qdisc protection, got %#v", foreign)
	}

	// First sysctl failure stops immediately without invoking subsequent commands.
	calls = nil
	failFirst := s.applyNetworkTuningWith(map[string]any{"scope": "tcp", "congestionControl": "bbr", "tcpFastOpen": 3}, status, sysctlPath, func(_ time.Duration, name string, args ...string) map[string]any {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return map[string]any{"ok": false, "stderr": "denied"}
	}, os.WriteFile)
	if failFirst["ok"] == true || len(calls) != 1 {
		t.Fatalf("expected immediate stop after first sysctl error: res=%#v calls=%#v", failFirst, calls)
	}

	// Write failure rolls back sysctl changes and returns ok=false.
	calls = nil
	writeFail := s.applyNetworkTuningWith(map[string]any{"scope": "tcp", "congestionControl": "bbr"}, status, sysctlPath, func(_ time.Duration, name string, args ...string) map[string]any {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return map[string]any{"ok": true}
	}, func(string, []byte, os.FileMode) error {
		return errors.New("read-only fs")
	})
	if writeFail["ok"] == true {
		t.Fatalf("write failure must return ok=false, got %#v", writeFail)
	}
	if len(calls) != 2 || !strings.Contains(calls[1], "tcp_congestion_control=cubic") {
		t.Fatalf("expected sysctl rollback, got %#v", calls)
	}
}

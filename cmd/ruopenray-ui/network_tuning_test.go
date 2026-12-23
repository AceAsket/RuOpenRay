package main

import (
	"strings"
	"testing"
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

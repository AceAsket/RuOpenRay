package main

import (
	"strings"
	"testing"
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

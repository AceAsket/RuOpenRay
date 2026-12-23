package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestDetectP2PUDPSources(t *testing.T) {
	var b strings.Builder
	// BitTorrent-like client: 45 unique public peers on 35 unique high UDP ports.
	for i := 1; i <= 45; i++ {
		port := 20000 + (i % 35)
		fmt.Fprintf(&b, "ipv4 2 udp 17 29 src=192.168.50.77 dst=198.51.100.%d sport=51413 dport=%d [UNREPLIED] src=198.51.100.%d dst=192.168.50.77 sport=%d dport=51413 mark=0 use=2\n", i, port, i, port)
	}
	// Normal QUIC client: many public IPs, only port 443.
	for i := 1; i <= 50; i++ {
		fmt.Fprintf(&b, "ipv4 2 udp 17 29 src=192.168.50.12 dst=203.0.113.%d sport=55000 dport=443 src=203.0.113.%d dst=192.168.50.12 sport=443 dport=55000 mark=0 use=2\n", i, i)
	}
	// Single-port game server fanout: many peers, only 1 destination port.
	for i := 1; i <= 50; i++ {
		fmt.Fprintf(&b, "ipv4 2 udp 17 29 src=192.168.50.19 dst=198.51.100.%d sport=49000 dport=27015 src=198.51.100.%d dst=192.168.50.19 sport=27015 dport=49000 mark=0 use=2\n", i, i)
	}
	// Private destination traffic should be ignored.
	for i := 1; i <= 50; i++ {
		fmt.Fprintf(&b, "ipv4 2 udp 17 29 src=192.168.50.25 dst=10.0.0.%d sport=49000 dport=%d mark=0 use=2\n", i, 30000+i)
	}
	// TCP torrent traffic should be ignored.
	for i := 1; i <= 50; i++ {
		fmt.Fprintf(&b, "ipv4 2 tcp 6 120 ESTABLISHED src=192.168.50.33 dst=198.51.100.%d sport=49000 dport=%d mark=0 use=2\n", i, 30000+i)
	}

	got := detectP2PUDPSources(strings.NewReader(b.String()), parseLANPrefixes(), defaultP2PUDPGuardConfig())
	want := []string{"192.168.50.77"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("detectP2PUDPSources() = %#v, want %#v", got, want)
	}
}

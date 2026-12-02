package domainmon

import (
	"testing"
	"time"
)

func TestParseB4SNILines(t *testing.T) {
	devices := map[string]string{"192.168.1.190": "phone"}
	events := ParseB4SNILines("12:34:56.789,TCP,192.168.1.190:5555,1.1.1.1:443,telegram.org\n", devices)
	if len(events) != 1 {
		t.Fatalf("expected one event, got %d", len(events))
	}
	event := events[0]
	if event.Host != "telegram.org" || event.Protocol != "TCP" || event.SourceDevice != "phone" {
		t.Fatalf("unexpected event: %#v", event)
	}
	if event.SourceIP != "192.168.1.190" || event.SourcePort != "5555" || event.DestinationPort != "443" {
		t.Fatalf("unexpected addresses: %#v", event)
	}
}

func TestParseXrayDomainLines(t *testing.T) {
	content := "2026/05/18 12:00:01.123456 [Info] [proxy] app/dns: querying DNS for: telegram.org from tcp:192.168.1.190:53000\n" +
		"2026/05/18 12:00:02.123456 [Info] [proxy] proxy: tunneling request to tcp:chatgpt.com:443 from tcp:192.168.1.190:51234\n"
	devices := map[string]string{"192.168.1.190": "phone"}

	events := ParseXrayDomainLines(content, devices)
	if len(events) != 2 {
		t.Fatalf("expected two events, got %d: %#v", len(events), events)
	}
	if events[0].Host != "telegram.org" || events[0].Protocol != "DNS" || events[0].Outbound != "proxy" {
		t.Fatalf("unexpected DNS event: %#v", events[0])
	}
	if events[1].Host != "chatgpt.com" || events[1].Protocol != "TCP" || events[1].DestinationPort != "443" {
		t.Fatalf("unexpected TCP event: %#v", events[1])
	}
}

func TestParseXrayDomainLinesPrefersFromSource(t *testing.T) {
	content := "2026/05/18 12:00:02.123456 [Info] [proxy] router 192.168.1.1 accepted tcp:example.com:443 from tcp:192.168.1.165:51234\n"
	devices := map[string]string{"192.168.1.165": "mobile"}

	events := ParseXrayDomainLines(content, devices)
	if len(events) != 1 {
		t.Fatalf("expected one event, got %d: %#v", len(events), events)
	}
	if events[0].SourceIP != "192.168.1.165" || events[0].SourceDevice != "mobile" {
		t.Fatalf("source should be selected from 'from tcp:CLIENT:PORT': %#v", events[0])
	}
}

func TestParseXrayDomainLinesIgnoresConnectionIDs(t *testing.T) {
	content := "2026/05/18 12:00:02.123456 [Info] [112379243] proxy: tunneling request to tcp:chatgpt.com:443 from tcp:192.168.1.165:51234\n"

	events := ParseXrayDomainLines(content, nil)
	if len(events) != 1 {
		t.Fatalf("expected one event, got %d: %#v", len(events), events)
	}
	if events[0].Outbound != "" {
		t.Fatalf("numeric xray connection id should not be treated as outbound: %#v", events[0])
	}
}

func TestParseXrayDomainLinesLinksDNSCacheAnswerToClientIP(t *testing.T) {
	content := "2026/06/08 22:28:46.176532 DOH//dns.google:443 cache HIT: cloudthree.example.com. -> [31.76.80.139]\n" +
		"2026/06/08 22:28:46.372426 from 192.168.50.146:41518 accepted tcp:31.76.80.139:443 [transparent_ipv4 -> direct]\n"
	devices := map[string]string{"192.168.50.146": "OnePlus"}

	events := ParseXrayDomainLines(content, devices)
	if len(events) != 1 {
		t.Fatalf("expected one correlated client event, got %d: %#v", len(events), events)
	}
	event := events[0]
	if event.Host != "cloudthree.example.com" || event.SourceIP != "192.168.50.146" || event.SourceDevice != "OnePlus" {
		t.Fatalf("DNS answer should be linked to accepted client flow: %#v", event)
	}
	if event.DestinationIP != "31.76.80.139" || event.DestinationPort != "443" || event.Outbound != "direct" {
		t.Fatalf("destination and outbound should be preserved: %#v", event)
	}
}

func TestParseDnsmasqLines(t *testing.T) {
	content := "Sun May 24 13:30:01 2026 daemon.info dnsmasq[1234]: query[A] telegram.org from 192.168.1.165\n" +
		"Sun May 24 13:30:02 2026 daemon.info dnsmasq[1234]: query[PTR] 1.1.168.192.in-addr.arpa from 192.168.1.165\n"
	devices := map[string]string{"192.168.1.165": "phone"}

	events := ParseDnsmasqLines(content, devices)
	if len(events) != 1 {
		t.Fatalf("expected one dnsmasq query event, got %d: %#v", len(events), events)
	}
	if events[0].Host != "telegram.org" || events[0].SourceIP != "192.168.1.165" || events[0].SourceDevice != "phone" || events[0].Source != "dnsmasq" {
		t.Fatalf("unexpected dnsmasq event: %#v", events[0])
	}
}

func TestParseDnsmasqLinesSupportsAAAA(t *testing.T) {
	content := "daemon.info dnsmasq[1234]: query[AAAA] chatgpt.com from 192.168.1.190\n"

	events := ParseDnsmasqLines(content, nil)
	if len(events) != 1 || events[0].Host != "chatgpt.com" || events[0].Protocol != "DNS" {
		t.Fatalf("unexpected AAAA dnsmasq event: %#v", events)
	}
}

func TestAggregateDomainEvents(t *testing.T) {
	events := []Event{
		{Time: "12:00:00", Timestamp: time.Date(2026, 5, 18, 12, 0, 0, 0, time.Local).UnixNano(), Protocol: "TCP", Host: "telegram.org", SourceIP: "192.168.1.190", SourceDevice: "phone", Outbound: "proxy"},
		{Time: "12:01:00", Timestamp: time.Date(2026, 5, 18, 12, 1, 0, 0, time.Local).UnixNano(), Protocol: "UDP", Host: "telegram.org", SourceIP: "192.168.1.190", SourceDevice: "phone", Outbound: "proxy"},
	}
	aggregates := AggregateDomainEvents(events)
	if len(aggregates) != 1 {
		t.Fatalf("expected one aggregate, got %d", len(aggregates))
	}
	if aggregates[0].Hits != 2 || aggregates[0].TCP != 1 || aggregates[0].UDP != 1 {
		t.Fatalf("unexpected aggregate counters: %#v", aggregates[0])
	}
}

func TestAggregateDevicesIncludesKnownLeases(t *testing.T) {
	events := []Event{
		{Time: "12:00:00", Timestamp: time.Date(2026, 5, 18, 12, 0, 0, 0, time.Local).UnixNano(), Protocol: "TCP", Host: "telegram.org", SourceIP: "192.168.1.190", SourceDevice: "phone", Outbound: "proxy"},
	}
	known := []Device{
		{IP: "192.168.1.190", Name: "phone"},
		{IP: "192.168.1.165", Name: "my-mobile"},
	}

	devices := AggregateDevicesWithKnown(events, known)
	if len(devices) != 2 {
		t.Fatalf("expected event device and known lease, got %d: %#v", len(devices), devices)
	}
	if devices[0]["ip"] != "192.168.1.190" || devices[0]["hits"] != 1 {
		t.Fatalf("event device should stay first: %#v", devices[0])
	}
	if devices[1]["ip"] != "192.168.1.165" || devices[1]["name"] != "my-mobile" || devices[1]["hits"] != 0 {
		t.Fatalf("known lease should be visible with zero hits: %#v", devices[1])
	}
}

func TestParseAdGuardQueryLogV100(t *testing.T) {
	raw := map[string]any{
		"data": []any{
			map[string]any{
				"time":        "2026-12-02T14:00:05.123Z",
				"client":      "192.168.50.10",
				"client_info": map[string]any{"name": "FallbackName"},
				"question":    map[string]any{"name": "telemetry.ads.example", "type": "A"},
				"reason":      "FilteredBlackList",
				"rules":       []any{map[string]any{"text": "||telemetry.ads.example^"}},
			},
			map[string]any{
				"time":     "2026-12-02T14:00:04Z",
				"client":   "192.168.50.11",
				"question": map[string]any{"name": "10.50.168.192.in-addr.arpa", "type": "PTR"},
				"reason":   "NotFilteredNotFound",
			},
			map[string]any{
				"time":        "2026-12-02T14:00:03Z",
				"client":      "192.168.50.11",
				"client_info": map[string]any{"name": "LivingRoomTV"},
				"question":    map[string]any{"name": "allowed.example", "type": "HTTPS"},
				"reason":      "NotFilteredWhiteList",
			},
			map[string]any{
				"time":     "2026-12-02T14:00:02Z",
				"client":   "127.0.0.1",
				"question": map[string]any{"name": "github.com", "type": "A"},
				"reason":   "NotFilteredNotFound",
			},
		},
	}
	devices := map[string]string{"192.168.50.10": "WorkLaptop"}
	events := ParseAdGuardQueryLog(raw, devices, 10)
	if len(events) != 3 {
		t.Fatalf("expected 3 non-PTR events, got %d: %#v", len(events), events)
	}
	if events[0].Host != "telemetry.ads.example" || events[0].Outbound != "adguard-block" || events[0].SourceDevice != "WorkLaptop" || events[0].Source != "adguard" {
		t.Fatalf("unexpected blocked event: %#v", events[0])
	}
	if events[1].Host != "allowed.example" || events[1].Outbound != "adguard-allow" || events[1].SourceDevice != "LivingRoomTV" {
		t.Fatalf("unexpected allowed event: %#v", events[1])
	}
	if events[2].Host != "github.com" || events[2].Outbound != "adguard" || events[2].SourceIP != "" || events[2].SourceDevice != "router" {
		t.Fatalf("unexpected router event: %#v", events[2])
	}
}

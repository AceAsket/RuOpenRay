package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/AceAsket/RuOpenRay/internal/domainmon"
)

func TestAdGuardYAMLSetClientRedirectEnableAndDisable(t *testing.T) {
	initial := strings.Join([]string{
		"http:",
		"  address: 0.0.0.0:3001",
		"dns:",
		"  bind_hosts:",
		"    - 127.0.0.1",
		"  port: 10536",
		"  upstream_dns:",
		"    - https://8.8.8.8/dns-query",
		"    - https://1.1.1.1/dns-query",
		"    - '[/vpn.example/]https://8.8.8.8/dns-query'",
		"  fallback_dns: []",
		"  aaaa_disabled: false",
		"  edns_client_subnet:",
		"    custom_ip: \"\"",
		"    enabled: false",
		"  use_private_ptr_resolvers: false",
		"  local_ptr_upstreams: []",
		"tls:",
		"  enabled: false",
		"",
	}, "\n")

	enabledYAML, err := adGuardYAMLSetClientRedirect(initial, "192.168.50.1", "lan", true)
	if err != nil {
		t.Fatalf("enable failed: %v", err)
	}
	bindHosts := adGuardYAMLGetBindHosts(enabledYAML)
	wantHosts := []string{"127.0.0.1", "192.168.50.1"}
	if !reflect.DeepEqual(bindHosts, wantHosts) {
		t.Fatalf("bind_hosts = %#v, want %#v\nyaml:\n%s", bindHosts, wantHosts, enabledYAML)
	}
	firstBind, port, upstreams := parseAdGuardHomeConfig(enabledYAML)
	if firstBind != "127.0.0.1" || port != 10536 {
		t.Fatalf("parseAdGuardHomeConfig got (%q, %d), want (127.0.0.1, 10536)", firstBind, port)
	}
	if !adGuardYAMLIsBoundToLAN(enabledYAML, "192.168.50.1") {
		t.Fatal("expected AdGuard YAML to report bound to LAN")
	}
	if !adGuardYAMLHasPTRConfig(enabledYAML) {
		t.Fatalf("expected PTR resolvers enabled:\n%s", enabledYAML)
	}
	if aaaa, ok := adGuardYAMLGetBool(enabledYAML, "aaaa_disabled"); !ok || !aaaa {
		t.Fatalf("expected aaaa_disabled=true, got (%v, %v)", aaaa, ok)
	}
	hasLanRoute := false
	for _, u := range upstreams {
		if u == "[/lan/]127.0.0.1:53" {
			hasLanRoute = true
		}
	}
	if !hasLanRoute {
		t.Fatalf("missing local lan upstream route in %#v", upstreams)
	}
	if !adGuardDirectDoH(upstreams, nil) {
		t.Fatalf("local lan dnsmasq route broke adGuardDirectDoH classification: %#v", upstreams)
	}

	// Idempotent second enable must not duplicate entries.
	enabledAgain, err := adGuardYAMLSetClientRedirect(enabledYAML, "192.168.50.1", "lan", true)
	if err != nil {
		t.Fatalf("second enable failed: %v", err)
	}
	if got := adGuardYAMLGetBindHosts(enabledAgain); !reflect.DeepEqual(got, wantHosts) {
		t.Fatalf("duplicate bind_hosts on second enable: %#v", got)
	}
	_, _, upstreamsAgain := parseAdGuardHomeConfig(enabledAgain)
	if len(upstreamsAgain) != len(upstreams) {
		t.Fatalf("duplicate upstreams on second enable: %#v", upstreamsAgain)
	}

	// Disable restores loopback-only bind_hosts and cleans up managed PTR/lan entries.
	disabledYAML, err := captureRedirectOwnership("", initial, enabledYAML).restore(enabledAgain)
	if err != nil {
		t.Fatalf("disable failed: %v", err)
	}
	if got := adGuardYAMLGetBindHosts(disabledYAML); !reflect.DeepEqual(got, []string{"127.0.0.1"}) {
		t.Fatalf("bind_hosts after disable = %#v, want [127.0.0.1]", got)
	}
	if adGuardYAMLIsBoundToLAN(disabledYAML, "192.168.50.1") {
		t.Fatal("should not report bound to LAN after disable")
	}
	if adGuardYAMLHasPTRConfig(disabledYAML) {
		t.Fatalf("PTR config should be cleared after disable:\n%s", disabledYAML)
	}
	_, _, disabledUpstreams := parseAdGuardHomeConfig(disabledYAML)
	wantDisabledUpstreams := []string{
		"https://8.8.8.8/dns-query",
		"https://1.1.1.1/dns-query",
		"[/vpn.example/]https://8.8.8.8/dns-query",
	}
	if !reflect.DeepEqual(disabledUpstreams, wantDisabledUpstreams) {
		t.Fatalf("upstreams after disable = %#v, want %#v", disabledUpstreams, wantDisabledUpstreams)
	}
}

func TestAdGuardYAMLSetClientRedirectRejectsUnsafeIPs(t *testing.T) {
	base := "dns:\n  bind_hosts:\n    - 127.0.0.1\n  port: 10536\n"
	for _, bad := range []string{"", "127.0.0.1", "0.0.0.0", "::1", "not-an-ip"} {
		if _, err := adGuardYAMLSetClientRedirect(base, bad, "lan", false); err == nil {
			t.Fatalf("expected error for unsafe lanIP %q", bad)
		}
	}
}

func TestRedirectPreservesExistingDNSSettingsAndLaterEdits(t *testing.T) {
	initial := "dns:\n  bind_hosts: [127.0.0.1, 192.168.50.1]\n  aaaa_disabled: false\n  use_private_ptr_resolvers: true\n  local_ptr_upstreams: ['127.0.0.1:53']\n  upstream_dns: ['https://1.1.1.1/dns-query']\n"
	on, err := adGuardYAMLSetClientRedirect(initial, "192.168.50.1", "lan", true)
	if err != nil {
		t.Fatal(err)
	}
	record := captureRedirectOwnership("fixture", initial, on)
	off, err := record.restore(on)
	if err != nil || off != initial {
		t.Fatalf("round trip: %v\n%s", err, off)
	}
	edited, err := adGuardYAMLSetDNSList(on, "upstream_dns", func(items []string) []string { return append(items, "https://9.9.9.9/dns-query") })
	if err != nil {
		t.Fatal(err)
	}
	off, err = record.restore(edited)
	if err != nil || !strings.Contains(off, "9.9.9.9") || strings.Contains(off, "[/lan/]") {
		t.Fatalf("concurrent edit: %v\n%s", err, off)
	}
}

func TestIsLocalLanDnsmasqRoute(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  bool
	}{
		{"[/lan/]127.0.0.1:53", true},
		{"'[/lan/]127.0.0.1:53'", true},
		{"[/home.arpa/]127.0.0.1", true},
		{"[/lan/in-addr.arpa/]127.0.0.1:53", true},
		{"[/vpn.example/]127.0.0.1:53", false},
		{"[/lan/]127.0.0.1:10535", false},
		{"[/lan/]8.8.8.8", false},
		{"https://8.8.8.8/dns-query", false},
	} {
		if got := isLocalLanDnsmasqRoute(tc.value); got != tc.want {
			t.Fatalf("isLocalLanDnsmasqRoute(%q) = %v, want %v", tc.value, got, tc.want)
		}
	}
}

func TestDomainMonitorMergesAdGuardQueryLog(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/control/querylog" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []any{
				map[string]any{
					"time":   "2026-12-02T14:00:05Z",
					"client": "192.168.50.42",
					"client_info": map[string]any{
						"name": "iPhone-Pro",
					},
					"question": map[string]any{
						"name": "ads.tracker.example",
						"type": "A",
					},
					"reason": "FilteredBlackList",
					"rules": []any{
						map[string]any{"text": "||ads.tracker.example^"},
					},
				},
				map[string]any{
					"time":   "2026-12-02T14:00:01Z",
					"client": "127.0.0.1",
					"question": map[string]any{
						"name": "example.org",
						"type": "HTTPS",
					},
					"reason": "NotFilteredNotFound",
				},
			},
		})
	}))
	defer srv.Close()

	dir := t.TempDir()
	s := &serverState{cfg: appConfig{
		DataDir:      dir,
		ActiveConfig: filepath.Join(dir, "config.json"),
	}}
	if err := s.writeActiveConfigRaw(map[string]any{"log": map[string]any{"access": "none"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.saveAdGuardSettings(adGuardSettings{URL: srv.URL, Username: "admin", Password: "secret"}); err != nil {
		t.Fatal(err)
	}

	payload := s.domainMonitorPayload(200)
	if payload["ok"] != true {
		t.Fatalf("payload not ok: %#v", payload)
	}
	if !strings.Contains(payload["source"].(string), "adguard") {
		t.Fatalf("expected source to include adguard, got %q", payload["source"])
	}
	if !strings.Contains(payload["sourcePath"].(string), "adguard:querylog") {
		t.Fatalf("expected sourcePath to include adguard:querylog, got %q", payload["sourcePath"])
	}
	ag := mapValue(payload["adguard"])
	if ag["configured"] != true || ag["available"] != true || ag["count"] != 2 || ag["blocked"] != 1 {
		t.Fatalf("unexpected adguard summary: %#v", ag)
	}
	events, _ := payload["events"].([]domainmon.Event)
	if len(events) < 2 {
		t.Fatalf("expected at least 2 merged events, got %d", len(events))
	}
	foundBlocked := false
	foundRouter := false
	for _, ev := range events {
		if ev.Host == "ads.tracker.example" && ev.Outbound == "adguard-block" && ev.SourceIP == "192.168.50.42" && ev.SourceDevice == "iPhone-Pro" {
			foundBlocked = true
		}
		if ev.Host == "example.org" && ev.Outbound == "adguard" && ev.SourceIP == "" && ev.SourceDevice == "router" {
			foundRouter = true
		}
	}
	if !foundBlocked || !foundRouter {
		t.Fatalf("missing expected AdGuard events (blocked=%v router=%v): %#v", foundBlocked, foundRouter, events)
	}
}

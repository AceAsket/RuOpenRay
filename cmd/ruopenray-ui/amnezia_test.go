package main

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestParseIPLinkInterfaces(t *testing.T) {
	text := `5: awg0: <POINTOPOINT,NOARP,UP,LOWER_UP> mtu 1420 qdisc noqueue state UNKNOWN mode DEFAULT group default qlen 1000
6: wg-home@if7: <POINTOPOINT,NOARP> mtu 1420 qdisc noqueue state DOWN mode DEFAULT group default qlen 1000`
	got := parseIPLinkInterfaces(text)
	if len(got) != 2 {
		t.Fatalf("expected 2 interfaces, got %d: %#v", len(got), got)
	}
	if got[0]["name"] != "awg0" || got[0]["up"] != true || got[0]["state"] != "UNKNOWN" {
		t.Fatalf("unexpected first interface: %#v", got[0])
	}
	if got[1]["name"] != "wg-home" || got[1]["up"] != false || got[1]["state"] != "DOWN" {
		t.Fatalf("unexpected second interface: %#v", got[1])
	}
}

func TestParseWGShowInterfaces(t *testing.T) {
	text := `interface: awg0
  public key: redacted
peer: abc

interface: wg1
  public key: redacted
interface: awg0`
	got := parseWGShowInterfaces(text)
	want := []string{"awg0", "wg1"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("interfaces mismatch: got %#v want %#v", got, want)
	}
}

func TestParseWGShowRuntime(t *testing.T) {
	text := `interface: awg0
  public key: redacted
peer: peerkey
  endpoint: cloudfour.example.com:443
  latest handshake: 1 minute, 23 seconds ago
  transfer: 1.50 KiB received, 2.00 KiB sent`
	got := parseWGShowRuntime(text)
	if got["interface"] != "awg0" {
		t.Fatalf("interface = %#v", got["interface"])
	}
	if got["endpoint"] != "cloudfour.example.com:443" {
		t.Fatalf("endpoint = %#v", got["endpoint"])
	}
	if number(got["peerCount"], 0) != 1 {
		t.Fatalf("peerCount = %#v", got["peerCount"])
	}
	if number(got["latestHandshakeAgoSec"], -1) != 83 {
		t.Fatalf("latestHandshakeAgoSec = %#v", got["latestHandshakeAgoSec"])
	}
	if numberAny(got["rxBytes"]) != 1536 || numberAny(got["txBytes"]) != 2048 {
		t.Fatalf("transfer = rx %#v tx %#v", got["rxBytes"], got["txBytes"])
	}
}

func TestParseWGShowRuntimeDoesNotInventTransfer(t *testing.T) {
	got := parseWGShowRuntime(`interface: awg0
peer: peerkey
  latest handshake: never`)
	if _, ok := got["rxBytes"]; ok {
		t.Fatalf("rxBytes must be absent when transfer line is absent: %#v", got)
	}
	if number(got["latestHandshakeAgoSec"], 0) != -1 {
		t.Fatalf("latestHandshakeAgoSec = %#v", got["latestHandshakeAgoSec"])
	}
}

func TestParseIPLinkStats(t *testing.T) {
	text := `7: awg0: <POINTOPOINT,NOARP,UP,LOWER_UP> mtu 1280 qdisc noqueue state UNKNOWN mode DEFAULT group default qlen 1000
    RX:  bytes packets errors dropped  missed   mcast
       123456     789      2       3       0       0
    TX:  bytes packets errors dropped carrier collsns
       654321     987      4       5       0       0`
	got := parseIPLinkStats(text)
	if numberAny(got["rxBytes"]) != 123456 || numberAny(got["txBytes"]) != 654321 {
		t.Fatalf("bytes = %#v", got)
	}
	if numberAny(got["rxErrors"]) != 2 || numberAny(got["txDropped"]) != 5 {
		t.Fatalf("errors/drops = %#v", got)
	}
}

func TestParsePingLatencyMs(t *testing.T) {
	text := `64 bytes from 192.0.2.1: seq=0 ttl=55 time=51.795 ms`
	if got := parsePingLatencyMs(text); got != 52 {
		t.Fatalf("latency = %d", got)
	}
}

func TestAmneziaConfigProtocolVersion(t *testing.T) {
	cases := []struct {
		name string
		cfg  map[string]any
		want string
	}{
		{"plain", map[string]any{}, "WireGuard"},
		{"awg1", map[string]any{"obfuscationOptions": []string{"Jc", "Jmin", "S1", "H1"}}, "AWG 1.x"},
		{"awg2", map[string]any{"obfuscationOptions": []string{"Jc", "S4", "I1"}}, "AWG 2.0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := amneziaConfigProtocolVersion(tc.cfg); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestAmneziaServiceStatusTextRunning(t *testing.T) {
	cases := []struct {
		name string
		text string
		want bool
	}{
		{"running", "running", true},
		{"started", "service started", true},
		{"inactive wins", "inactive (dead)", false},
		{"stopped wins", "stopped", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := amneziaServiceStatusTextRunning(tc.text); got != tc.want {
				t.Fatalf("got %v want %v for %q", got, tc.want, tc.text)
			}
		})
	}
}

func TestAmneziaInterfaceNameLooksRelevant(t *testing.T) {
	for _, name := range []string{"awg0", "ruopenray-awg0", "wg-client", "home-amnezia"} {
		if !amneziaInterfaceNameLooksRelevant(name) {
			t.Fatalf("%q should look relevant", name)
		}
	}
	if got := amneziaInterfaceKind("ruopenray-awg0"); got != "AmneziaWG" {
		t.Fatalf("ruopenray-awg0 kind = %q, want AmneziaWG", got)
	}
	for _, name := range []string{"eth0", "br-lan", "tailscale0"} {
		if amneziaInterfaceNameLooksRelevant(name) {
			t.Fatalf("%q should not look relevant", name)
		}
	}
}

func TestParseAmneziaClientConfig(t *testing.T) {
	raw := `[Interface]
PrivateKey = private
Address = 10.8.0.2/32
DNS = 1.1.1.1
Jc = 4
Jmin = 40
Jmax = 70
S1 = 1
S3 = 3
H1 = 10
I1 = 64

[Peer]
PublicKey = public
PresharedKey = shared
Endpoint = vpn.example.com:443
AllowedIPs = 0.0.0.0/0`
	got := parseAmneziaClientConfig(raw)
	if len(got.errors) != 0 {
		t.Fatalf("unexpected errors: %#v", got.errors)
	}
	if got.iface["address"] != "10.8.0.2/32" {
		t.Fatalf("address = %#v", got.iface["address"])
	}
	if got.peer["endpoint"] != "vpn.example.com:443" {
		t.Fatalf("endpoint = %#v", got.peer["endpoint"])
	}
	if got.iface["hasPrivateKey"] != true || got.peer["hasPresharedKey"] != true {
		t.Fatalf("key flags not set: iface=%#v peer=%#v", got.iface, got.peer)
	}
	if len(got.awgOptions) < 4 {
		t.Fatalf("awg options not detected: %#v", got.awgOptions)
	}
	if !reflect.DeepEqual(got.awgOptions, []string{"H1", "I1", "Jc", "Jmax", "Jmin", "S1", "S3"}) {
		t.Fatalf("unexpected awg options: %#v", got.awgOptions)
	}
}

func TestParseAmneziaClientConfigValidation(t *testing.T) {
	got := parseAmneziaClientConfig(`[Interface]
Address = 10.8.0.2/32`)
	if len(got.errors) == 0 {
		t.Fatalf("expected validation errors")
	}
}

func TestParseAmneziaClientConfigPlainWireGuardWarning(t *testing.T) {
	raw := `[Interface]
PrivateKey = private
Address = 10.8.0.2/32

[Peer]
PublicKey = public
Endpoint = vpn.example.com:443
AllowedIPs = 0.0.0.0/0`
	got := parseAmneziaClientConfig(raw)
	if len(got.errors) != 0 {
		t.Fatalf("unexpected errors: %#v", got.errors)
	}
	if len(got.awgOptions) != 0 {
		t.Fatalf("plain WireGuard must not expose awg options: %#v", got.awgOptions)
	}
	if len(got.warnings) == 0 {
		t.Fatalf("expected plain WireGuard warning")
	}
}

func TestAmneziaAWGOptionWarningsAllowTemplateOptions(t *testing.T) {
	raw := `[Interface]
PrivateKey = ` + base64.StdEncoding.EncodeToString(make([]byte, 32)) + `
Address = 10.77.4.2/32
Jc = 8
Jmin = 32
Jmax = 128
S1 = 76
S4 = 120
H1 = 701100000-701199999
H4 = 701400000-701499999
I1 = <rc 16><t><r 24>
I2 = <rd 12><r 32>
I3 = <r 48>

[Peer]
PublicKey = ` + base64.StdEncoding.EncodeToString(make([]byte, 32)) + `
PresharedKey = ` + base64.StdEncoding.EncodeToString(make([]byte, 32)) + `
Endpoint = vpn.example.com:443
AllowedIPs = 0.0.0.0/0`
	parsed := parseAmneziaClientConfig(raw)
	if warnings := amneziaAWGOptionWarnings(parsed); len(warnings) != 0 {
		t.Fatalf("template H/I options must not warn as numeric: %#v", warnings)
	}
}

func TestBuildAmneziaSetconfOmitsRuntimeOnlyKeys(t *testing.T) {
	raw := `[Interface]
PrivateKey = private
Address = 10.8.0.2/32, fd00::2/128
DNS = 1.1.1.1
MTU = 1280
PostUp = echo unsafe
Jc = 4
Jmin = 40
Jmax = 70

[Peer]
PublicKey = public
AllowedIPs = 0.0.0.0/0
Endpoint = vpn.example.com:443
PersistentKeepalive = 25`
	setconf := buildAmneziaSetconf(parseAmneziaClientConfig(raw))
	for _, forbidden := range []string{"Address", "DNS", "MTU", "PostUp"} {
		if strings.Contains(setconf, forbidden+" =") {
			t.Fatalf("setconf must omit %s: %s", forbidden, setconf)
		}
	}
	for _, required := range []string{"PrivateKey = private", "Jc = 4", "Jmin = 40", "Jmax = 70", "PublicKey = public", "AllowedIPs = 0.0.0.0/0"} {
		if !strings.Contains(setconf, required) {
			t.Fatalf("setconf must contain %q: %s", required, setconf)
		}
	}
}

func TestSplitAmneziaCSV(t *testing.T) {
	got := splitAmneziaCSV("10.8.0.2/32, fd00::2/128, ")
	want := []string{"10.8.0.2/32", "fd00::2/128"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v want %#v", got, want)
	}
}

func TestVersionAtLeast(t *testing.T) {
	cases := []struct {
		version string
		want    bool
	}{
		{"4.8.3-op24", false},
		{"4.9.0", true},
		{"4.10.1", true},
		{"5.0.0", true},
	}
	for _, tc := range cases {
		t.Run(tc.version, func(t *testing.T) {
			if got := versionAtLeast(tc.version, 4, 9); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

func TestAmneziaProfileRegistryRoundTrip(t *testing.T) {
	state := &serverState{}
	state.cfg.DataDir = t.TempDir()
	raw := `[Interface]
PrivateKey = private
Address = 10.8.0.2/32
Jc = 4
Jmin = 40
Jmax = 70

[Peer]
PublicKey = public
Endpoint = vpn.example.com:443
AllowedIPs = 0.0.0.0/0`
	if err := state.saveAmneziaProfile(raw, "Test AWG", "", true); err != nil {
		t.Fatalf("save profile: %v", err)
	}
	profiles := state.amneziaProfiles()
	items, _ := profiles["items"].([]map[string]any)
	if len(items) != 1 {
		t.Fatalf("profiles = %#v", profiles)
	}
	if items[0]["name"] != "Test AWG" || items[0]["active"] != true {
		t.Fatalf("unexpected profile: %#v", items[0])
	}
	id := items[0]["id"].(string)
	rawLoaded, ok := state.loadAmneziaProfileConfig(id)
	if !ok || rawLoaded == "" {
		t.Fatalf("profile config not loaded")
	}
	if info, err := os.Stat(filepath.Join(state.amneziaProfilesDir(), id+".conf")); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("profile file mode/stat = %#v %v", info, err)
	}
}

func TestAmneziaProfilePoolRoundTrip(t *testing.T) {
	state := &serverState{}
	state.cfg.DataDir = t.TempDir()
	rawA := `[Interface]
PrivateKey = private
Address = 10.8.0.2/32

[Peer]
PublicKey = public
Endpoint = a.example.com:443
AllowedIPs = 0.0.0.0/0`
	rawB := strings.ReplaceAll(rawA, "a.example.com", "b.example.com")
	if err := state.saveAmneziaProfile(rawA, "A", "", true); err != nil {
		t.Fatalf("save A: %v", err)
	}
	if err := state.saveAmneziaProfile(rawB, "B", "", false); err != nil {
		t.Fatalf("save B: %v", err)
	}
	profiles := state.amneziaProfiles()
	items, _ := profiles["items"].([]map[string]any)
	if len(items) != 2 {
		t.Fatalf("profiles = %#v", profiles)
	}
	ids := []string{fmt.Sprint(items[0]["id"]), fmt.Sprint(items[1]["id"])}
	result := state.updateAmneziaProfilePool(map[string]any{
		"selectedIds": ids,
		"strategy":    "round-robin",
		"mode":        "mixed",
	})
	if result["ok"] != true {
		t.Fatalf("pool update failed: %#v", result)
	}
	profiles = state.amneziaProfiles()
	if profiles["strategy"] != "round-robin" {
		t.Fatalf("strategy = %#v", profiles["strategy"])
	}
	if profiles["mode"] != "mixed" {
		t.Fatalf("mode = %#v", profiles["mode"])
	}
	selected, _ := profiles["selectedIds"].([]string)
	if len(selected) != 2 || !containsString(selected, ids[0]) || !containsString(selected, ids[1]) {
		t.Fatalf("selectedIds = %#v", profiles["selectedIds"])
	}
	if deleteResult := state.deleteAmneziaProfile(map[string]any{"id": ids[1]}); deleteResult["ok"] != true {
		t.Fatalf("delete profile failed: %#v", deleteResult)
	}
	profiles = state.amneziaProfiles()
	selected, _ = profiles["selectedIds"].([]string)
	if containsString(selected, ids[1]) {
		t.Fatalf("deleted profile still selected: %#v", profiles["selectedIds"])
	}
}

func TestAmneziaProfileRegistryNormalizesNilID(t *testing.T) {
	state := &serverState{}
	state.cfg.DataDir = t.TempDir()
	raw := `[Interface]
PrivateKey = private
Address = 10.8.0.2/32

[Peer]
PublicKey = public
Endpoint = vpn.example.com:443
AllowedIPs = 0.0.0.0/0`
	if err := os.MkdirAll(state.amneziaProfilesDir(), 0o700); err != nil {
		t.Fatalf("mkdir profiles: %v", err)
	}
	if err := os.WriteFile(filepath.Join(state.amneziaProfilesDir(), "cloud-four.conf"), []byte(raw), 0o600); err != nil {
		t.Fatalf("write profile: %v", err)
	}
	reg := amneziaProfileRegistry{
		ActiveID:    "<nil>",
		SelectedIDs: []string{"<nil>"},
		Strategy:    "roundrobin",
		Mode:        "amnezia",
		Profiles: []amneziaProfileRecord{{
			ID:   "<nil>",
			Name: "Cloud Four",
			File: "<nil>.conf",
		}},
	}
	if err := state.writeAmneziaProfileRegistry(reg); err != nil {
		t.Fatalf("write registry: %v", err)
	}
	profiles := state.amneziaProfiles()
	items, _ := profiles["items"].([]map[string]any)
	if len(items) != 1 {
		t.Fatalf("profiles = %#v", profiles)
	}
	id := fmt.Sprint(items[0]["id"])
	if id == "<nil>" || id == "" {
		t.Fatalf("profile id was not normalized: %#v", profiles)
	}
	selected, _ := profiles["selectedIds"].([]string)
	if len(selected) != 1 || selected[0] != id || profiles["activeId"] != id {
		t.Fatalf("registry references were not normalized: %#v", profiles)
	}
	if profiles["strategy"] != "round-robin" {
		t.Fatalf("strategy was not normalized: %#v", profiles["strategy"])
	}
	if profiles["mode"] != "amnezia-first" {
		t.Fatalf("mode was not normalized: %#v", profiles["mode"])
	}
}

func TestAmneziaPolicyRulesRoundTrip(t *testing.T) {
	state := &serverState{}
	state.cfg.DataDir = t.TempDir()
	result := state.updateAmneziaPolicyRules(map[string]any{
		"rules": []any{
			map[string]any{
				"id":        "instagram-direct",
				"name":      "Instagram",
				"type":      "field",
				"domain":    []any{"domain:instagram.com", "domain:cdninstagram.com"},
				"network":   "tcp,udp",
				"target":    "amnezia-direct",
				"profileId": "cloudfour",
				"profile":   "cloudfour.example.com",
			},
			map[string]any{
				"id":     "empty",
				"target": "amnezia-direct",
			},
		},
	})
	if result["ok"] != true {
		t.Fatalf("policy update failed: %#v", result)
	}
	profiles := state.amneziaProfiles()
	rules, _ := profiles["policyRules"].([]amneziaPolicyRule)
	if len(rules) != 1 {
		t.Fatalf("policyRules = %#v", profiles["policyRules"])
	}
	if rules[0].ID != "instagram-direct" || rules[0].Target != "bypass-xray" || len(rules[0].Domain) != 2 {
		t.Fatalf("unexpected policy rule: %#v", rules[0])
	}
	if rules[0].ProfileID != "cloudfour" || rules[0].Profile != "cloudfour.example.com" {
		t.Fatalf("profile target was not preserved: %#v", rules[0])
	}
	status := state.amneziaPolicyStatus()
	if status["domainNftsetCount"] != 2 {
		t.Fatalf("domainNftsetCount = %#v, want 2: %#v", status["domainNftsetCount"], status)
	}
}

func TestAmneziaPolicyDomainTargetsSplitConcreteAndUnsupported(t *testing.T) {
	rules := []amneziaPolicyRule{{
		Domain: []string{"domain:patreon.com", "full:speedtest.net", "geosite:youtube", "regexp:.*\\.bad"},
		Target: "bypass-xray",
	}}
	domains := amneziaPolicyConcreteDomains(rules)
	want := []string{"patreon.com", "speedtest.net"}
	if !reflect.DeepEqual(domains, want) {
		t.Fatalf("domains = %#v, want %#v", domains, want)
	}
	if got := amneziaPolicyUnsupportedDomainCount(rules); got != 2 {
		t.Fatalf("unsupported domains = %d, want 2", got)
	}
}

func TestAmneziaPreflightRejectsEmptyConfig(t *testing.T) {
	state := &serverState{}
	state.cfg.DataDir = t.TempDir()
	preflight := state.amneziaPreflightForConfig("")
	if preflight["ok"] == true {
		t.Fatalf("empty config must not pass preflight: %#v", preflight)
	}
}

func TestAmneziaPreflightLoadsSavedProfileWhenConfigMissing(t *testing.T) {
	state := &serverState{}
	state.cfg.DataDir = t.TempDir()
	raw := `[Interface]
PrivateKey = ` + base64.StdEncoding.EncodeToString(make([]byte, 32)) + `
Address = 10.77.4.2/32
Jc = 8
Jmin = 32
Jmax = 128

[Peer]
PublicKey = ` + base64.StdEncoding.EncodeToString(make([]byte, 32)) + `
Endpoint = vpn.example.com:443
AllowedIPs = 0.0.0.0/0`
	if result := state.saveAmneziaClientConfig(map[string]any{"name": "Saved", "config": raw}); result["ok"] != true {
		t.Fatalf("save config failed: %#v", result)
	}
	result := state.amneziaPreflight(map[string]any{})
	preflight, _ := result["preflight"].(map[string]any)
	checks, _ := preflight["checks"].([]map[string]any)
	if len(checks) == 0 {
		t.Fatalf("missing checks: %#v", result)
	}
	byID := map[string]map[string]any{}
	for _, check := range checks {
		byID[fmt.Sprint(check["id"])] = check
	}
	if byID["config"]["ok"] != true || byID["endpoint"]["ok"] != true {
		t.Fatalf("preflight did not use saved config: %#v", preflight)
	}
}

func TestAmneziaLooksLikeWGKey(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	if !amneziaLooksLikeWGKey(key) {
		t.Fatalf("generated 32-byte base64 key should pass")
	}
	if amneziaLooksLikeWGKey("private") {
		t.Fatalf("plain text must not pass as WireGuard key")
	}
}

func TestAmneziaEndpointParts(t *testing.T) {
	cases := []struct {
		endpoint string
		host     string
		port     string
	}{
		{"vpn.example.com:443", "vpn.example.com", "443"},
		{"[2001:db8::1]:51820", "2001:db8::1", "51820"},
		{"vpn.example.com", "vpn.example.com", ""},
	}
	for _, tc := range cases {
		t.Run(tc.endpoint, func(t *testing.T) {
			host, port := amneziaEndpointParts(tc.endpoint)
			if host != tc.host || port != tc.port {
				t.Fatalf("got %q %q want %q %q", host, port, tc.host, tc.port)
			}
		})
	}
}

func TestAmneziaPolicyFirewallRequiresActiveAndPersistent(t *testing.T) {
	cases := []struct {
		name   string
		status map[string]any
		want   bool
	}{
		{name: "ready", status: map[string]any{"active": true, "persistent": true}, want: true},
		{name: "runtime only", status: map[string]any{"active": true, "persistent": false}, want: false},
		{name: "persistent only", status: map[string]any{"active": false, "persistent": true}, want: false},
		{name: "disabled", status: map[string]any{}, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := amneziaPolicyFirewallReady(tc.status); got != tc.want {
				t.Fatalf("got %v want %v for %#v", got, tc.want, tc.status)
			}
		})
	}
}

func TestNormalizeAmneziaSHA256(t *testing.T) {
	valid := strings.Repeat("A1", 32)
	got, ok := normalizeAmneziaSHA256("  " + valid + "  ")
	if !ok || got != strings.ToLower(valid) {
		t.Fatalf("valid checksum was not normalized: %q %v", got, ok)
	}
	for _, value := range []string{"", "abcd", strings.Repeat("z", 64), strings.Repeat("a", 63)} {
		if got, ok := normalizeAmneziaSHA256(value); ok || got != "" {
			t.Fatalf("invalid checksum accepted: %q -> %q", value, got)
		}
	}
}

func TestAmneziaProfileTraversalAndRuntimeValidation(t *testing.T) {
	for _, bad := range []string{"", "<nil>", "../escape", "a/b", `a\b`, "bad id"} {
		if !invalidAmneziaProfileID(bad) {
			t.Fatalf("expected invalid profile ID for %q", bad)
		}
	}
	for _, bad := range []string{"", "<nil>.conf", "../escape.conf", "sub/a.conf", "profile.txt"} {
		if !invalidAmneziaProfileFile(bad) {
			t.Fatalf("expected invalid profile file for %q", bad)
		}
	}

	state := &serverState{}
	state.cfg.DataDir = t.TempDir()
	badAddr := `[Interface]
PrivateKey = private
Address = -bad-flag
MTU = 99999

[Peer]
PublicKey = public
Endpoint = vpn.example.com:443
AllowedIPs = 0.0.0.0/0`
	if _, _, err := state.amneziaRuntimeConfig(badAddr); err == nil {
		t.Fatalf("expected error for invalid Address/MTU in amneziaRuntimeConfig")
	}

	pingRes := amneziaEndpointPing("-f")
	if pingRes["endpointReachable"] == true || pingRes["endpointError"] != "invalid endpoint host" {
		t.Fatalf("expected flag-injection host to be rejected, got %#v", pingRes)
	}
}

func TestAmneziaLegacyMarkDetection(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	legacyCfg := `{"outbounds":[{"tag":"out-amnezia","protocol":"freedom","streamSettings":{"sockopt":{"mark":20992}}}]}`
	if err := os.WriteFile(cfgPath, []byte(legacyCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	state := &serverState{}
	state.cfg.ActiveConfig = cfgPath
	xrayInt := state.amneziaXrayIntegrationStatus()
	if xrayInt["outAmneziaExists"] != true || xrayInt["outAmneziaLegacyMark"] != true || xrayInt["outAmneziaMark"] != 20992 {
		t.Fatalf("expected legacy mark detection, got %#v", xrayInt)
	}
	warns := amneziaWarnings(map[string]any{"xrayIntegration": xrayInt})
	if len(warns) != 1 || !strings.Contains(warns[0], "0x52000000") {
		t.Fatalf("expected legacy mark warning, got %#v", warns)
	}

	modernCfg := `{"outbounds":[{"tag":"out-amnezia","protocol":"freedom","streamSettings":{"sockopt":{"mark":1375731712}}}]}`
	if err := os.WriteFile(cfgPath, []byte(modernCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	xrayInt = state.amneziaXrayIntegrationStatus()
	if xrayInt["outAmneziaExists"] != true || xrayInt["outAmneziaLegacyMark"] != false {
		t.Fatalf("modern 0x52000000 mark must not be flagged legacy: %#v", xrayInt)
	}
	if warns := amneziaWarnings(map[string]any{"xrayIntegration": xrayInt}); len(warns) != 0 {
		t.Fatalf("unexpected warnings for modern mark: %#v", warns)
	}
}

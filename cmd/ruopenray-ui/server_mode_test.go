package main

import (
	"encoding/base64"
	rxraystats "github.com/AceAsket/RuOpenRay/internal/xraystats"
	"strings"
	"testing"
)

func TestServerModePatchAddsInboundAndClientPolicies(t *testing.T) {
	active := map[string]any{
		"inbounds": []any{},
		"outbounds": []any{
			map[string]any{"tag": "direct", "protocol": "freedom"},
			map[string]any{"tag": "proxy", "protocol": "vless"},
		},
		"routing": map[string]any{"rules": []any{
			map[string]any{"type": "field", "domain": []any{"domain:example.com"}, "outboundTag": "direct"},
		}},
	}
	mode := normalizeServerModeConfig(serverModeConfig{
		Enabled: true,
		Xray: []serverModeXrayInbound{{
			ID:       "public",
			Name:     "Public",
			Enabled:  true,
			Listen:   "0.0.0.0",
			Port:     1443,
			Protocol: "vless",
			Network:  "tcp",
			Security: "reality",
			Reality: serverModeReality{
				Dest:        "www.microsoft.com:443",
				ServerNames: []string{"www.microsoft.com"},
				PrivateKey:  "private-key",
				ShortIDs:    []string{"abcd"},
			},
			Clients: []serverModeClient{{
				ID:        "alice",
				Name:      "Alice",
				UUID:      "11111111-1111-4111-8111-111111111111",
				Email:     "alice@example",
				Enabled:   true,
				EgressTag: "proxy",
			}},
		}},
	})
	preflight := serverModePreflight(mode, active)
	if preflight["ok"] != true {
		t.Fatalf("preflight failed: %#v", preflight)
	}
	patched := serverModePatchConfig(active, mode)
	info := rxraystats.APIInfo(patched)
	if info["enabled"] != true || info["userPolicy"] != true {
		t.Fatalf("server mode should enable outbound and user stats: %#v", info)
	}
	summary := serverModeManagedSummary(patched)
	if summary["inbounds"] != 1 || summary["clients"] != 1 || summary["routingRules"] != 3 {
		t.Fatalf("unexpected managed summary: %#v", summary)
	}
	rules := anySlice(mapValue(patched["routing"])["rules"])
	if len(rules) < 3 {
		t.Fatalf("expected managed rules at head, got %#v", rules)
	}
	if mapValue(rules[0])["outboundTag"] != serverModeBlockTag || mapValue(rules[0])["port"] != "53,853" {
		t.Fatalf("first rule should block DNS, got %#v", rules[0])
	}
	if mapValue(rules[1])["outboundTag"] != serverModeBlockTag {
		t.Fatalf("second rule should block LAN/private IP, got %#v", rules[1])
	}
	if mapValue(rules[2])["outboundTag"] != "proxy" {
		t.Fatalf("third rule should route client to proxy, got %#v", rules[2])
	}
}

func TestServerModeStripManagedKeepsUserRules(t *testing.T) {
	cfg := map[string]any{
		"inbounds": []any{
			map[string]any{"tag": serverModeInboundTag("old")},
			map[string]any{"tag": "socks-in"},
		},
		"outbounds": []any{
			map[string]any{"tag": serverModeBlockTag, "protocol": "blackhole"},
			map[string]any{"tag": "proxy", "protocol": "vless"},
		},
		"routing": map[string]any{"rules": []any{
			map[string]any{"type": "field", "user": []any{"ruopenray-server-old-client"}, "outboundTag": "proxy"},
			map[string]any{"type": "field", "domain": []any{"domain:example.com"}, "outboundTag": "proxy"},
		}},
	}
	serverModeStripManaged(cfg)
	if got := len(anySlice(cfg["inbounds"])); got != 1 {
		t.Fatalf("expected one user inbound, got %d", got)
	}
	if got := len(anySlice(cfg["outbounds"])); got != 1 {
		t.Fatalf("expected one user outbound, got %d", got)
	}
	rules := anySlice(mapValue(cfg["routing"])["rules"])
	if len(rules) != 1 || mapValue(rules[0])["outboundTag"] != "proxy" {
		t.Fatalf("expected only user routing rule, got %#v", rules)
	}
}

func TestServerModePreflightRejectsPlainWANInbound(t *testing.T) {
	active := map[string]any{
		"inbounds":  []any{},
		"outbounds": []any{map[string]any{"tag": "direct", "protocol": "freedom"}},
		"routing":   map[string]any{"rules": []any{}},
	}
	mode := normalizeServerModeConfig(serverModeConfig{
		Enabled: true,
		Xray: []serverModeXrayInbound{{
			ID:       "plain",
			Enabled:  true,
			Listen:   "0.0.0.0",
			Port:     1443,
			Protocol: "vless",
			Network:  "tcp",
			Security: "none",
			Clients: []serverModeClient{{
				ID:        "client",
				UUID:      "11111111-1111-4111-8111-111111111111",
				Enabled:   true,
				EgressTag: "direct",
			}},
		}},
	})
	preflight := serverModePreflight(mode, active)
	if preflight["ok"] == true {
		t.Fatalf("plain WAN inbound should be rejected: %#v", preflight)
	}
}

func TestServerModeAllowRouterDoesNotOpenWholeLAN(t *testing.T) {
	active := map[string]any{
		"inbounds":  []any{},
		"outbounds": []any{map[string]any{"tag": "direct", "protocol": "freedom"}},
		"routing":   map[string]any{"rules": []any{}},
	}
	mode := normalizeServerModeConfig(serverModeConfig{
		Enabled: true,
		Xray: []serverModeXrayInbound{{
			ID:       "public",
			Enabled:  true,
			Listen:   "127.0.0.1",
			Port:     1443,
			Protocol: "vless",
			Network:  "tcp",
			Security: "none",
			Clients: []serverModeClient{{
				ID:          "alice",
				UUID:        "11111111-1111-4111-8111-111111111111",
				Enabled:     true,
				EgressTag:   "direct",
				AllowRouter: true,
			}},
		}},
	})
	patched := serverModePatchConfig(active, mode)
	rules := anySlice(mapValue(patched["routing"])["rules"])
	if len(rules) < 3 {
		t.Fatalf("expected dns/router/private rules, got %#v", rules)
	}
	routerRule := mapValue(rules[1])
	if routerRule["outboundTag"] != "direct" {
		t.Fatalf("router rule should go direct before LAN block, got %#v", routerRule)
	}
	lanBlock := mapValue(rules[2])
	if lanBlock["outboundTag"] != serverModeBlockTag {
		t.Fatalf("private LAN must still be blocked, got %#v", lanBlock)
	}
}

func TestServerModeAllowDNSDirectsOnlyRouterDNSBeforePrivateBlock(t *testing.T) {
	client := serverModeClient{Email: "dns@example", EgressTag: "proxy", AllowDNS: true}
	rules, needsBlock := serverModeClientRoutingRules("public", client, []string{"192.168.50.117"})
	if !needsBlock || len(rules) != 3 {
		t.Fatalf("expected router DNS, private block and egress rules, got %#v", rules)
	}
	dnsRule := mapValue(rules[0])
	if dnsRule["outboundTag"] != "direct" || dnsRule["port"] != "53" {
		t.Fatalf("router DNS must go direct before private block, got %#v", dnsRule)
	}
	if mapValue(rules[1])["outboundTag"] != serverModeBlockTag {
		t.Fatalf("remaining private addresses must be blocked, got %#v", rules[1])
	}
}

func TestServerModeAllowLANUsesDirectBeforeProxyEgress(t *testing.T) {
	client := serverModeClient{Email: "lan@example", EgressTag: "proxy", AllowLAN: true, AllowDNS: true}
	rules, needsBlock := serverModeClientRoutingRules("public", client, []string{"192.168.50.117"})
	if !needsBlock || len(rules) != 4 {
		t.Fatalf("expected direct private and proxy egress rules, got %#v", rules)
	}
	if mapValue(rules[1])["outboundTag"] != serverModeBlockTag || len(anySlice(mapValue(rules[1])["ip"])) != 3 {
		t.Fatal("router and loopback must be blocked before LAN")
	}
	lanRule := mapValue(rules[2])
	if lanRule["outboundTag"] != "direct" {
		t.Fatalf("private LAN must go direct, got %#v", lanRule)
	}
	ips := anySlice(lanRule["ip"])
	if len(ips) != len(serverModePrivateNetworkCIDRs) {
		t.Fatalf("direct rule must match built-in private networks, got %#v", lanRule)
	}
	want := map[string]bool{"192.168.0.0/16": false, "fc00::/7": false, "127.0.0.0/8": false}
	for _, item := range ips {
		if value, ok := item.(string); ok {
			if _, tracked := want[value]; tracked {
				want[value] = true
			}
		}
	}
	for cidr, found := range want {
		if !found {
			t.Fatalf("direct rule does not cover %s: %#v", cidr, lanRule)
		}
	}
	if mapValue(rules[3])["outboundTag"] != "proxy" {
		t.Fatalf("public traffic must retain selected egress, got %#v", rules[1])
	}
}

func TestServerModeLimitedLANPrecedesPrivateBlock(t *testing.T) {
	client := serverModeClient{
		Email:           "limited@example",
		EgressTag:       "proxy",
		AllowDNS:        true,
		LANAllowedIPs:   "192.168.50.20/32",
		LANAllowedPorts: "22",
		LANProtocol:     "tcp",
	}
	rules, needsBlock := serverModeClientRoutingRules("public", client, []string{"192.168.50.117"})
	if !needsBlock || len(rules) != 5 {
		t.Fatalf("expected limited LAN, router DNS, private block and egress, got %#v", rules)
	}
	limited := mapValue(rules[2])
	if limited["outboundTag"] != "direct" || limited["port"] != "22" || limited["network"] != "tcp" {
		t.Fatalf("limited LAN rule is invalid: %#v", limited)
	}
	if mapValue(rules[3])["outboundTag"] != serverModeBlockTag {
		t.Fatalf("private block must follow explicit exceptions: %#v", rules)
	}
}

func TestServerModeAWGPlanWarnsAboutSeparateRuntime(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	active := map[string]any{
		"inbounds":  []any{},
		"outbounds": []any{map[string]any{"tag": "direct", "protocol": "freedom"}},
		"routing":   map[string]any{"rules": []any{}},
	}
	mode := normalizeServerModeConfig(serverModeConfig{
		Enabled: true,
		AWG: []serverModeAWGServer{{
			ID:          "family",
			Enabled:     true,
			ListenPort:  51820,
			AddressCIDR: "10.70.0.1/24",
			PrivateKey:  key,
			EgressTag:   "direct",
			Peers: []serverModeAWGPeer{{
				ID:         "phone",
				Enabled:    true,
				PublicKey:  key,
				AllowedIPs: "10.70.0.2/32",
			}},
		}},
	})
	preflight := serverModePreflight(mode, active)
	if preflight["ok"] != true {
		t.Fatalf("AWG plan should not block Xray apply yet: %#v", preflight)
	}
	warnings := preflight["warnings"].([]serverModeIssue)
	found := false
	for _, warning := range warnings {
		if warning.Title == "AWG runtime запускается отдельно" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected separate AWG runtime warning, got %#v", warnings)
	}
}

func TestServerModeAWGPlanBuildsConfigAndCommands(t *testing.T) {
	privateKey := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("a", 32)))
	publicKey := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("b", 32)))
	presharedKey := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("c", 32)))
	mode := normalizeServerModeConfig(serverModeConfig{
		Enabled: true,
		AWG: []serverModeAWGServer{{
			ID:          "family",
			Name:        "Family AWG",
			Enabled:     true,
			Interface:   "awg-family",
			ListenPort:  51820,
			AddressCIDR: "10.70.0.1/24",
			PrivateKey:  privateKey,
			MTU:         1360,
			EgressTag:   "proxy",
			Advanced: map[string]interface{}{
				"Jc":   4,
				"Jmin": 40,
				"S1":   1,
				"bad":  "ignored",
			},
			Peers: []serverModeAWGPeer{{
				ID:           "phone",
				Name:         "Phone",
				Enabled:      true,
				PublicKey:    publicKey,
				PresharedKey: presharedKey,
				AllowedIPs:   "10.70.0.2",
			}},
		}},
	})
	plan := (&serverState{cfg: appConfig{DataDir: "/tmp/ruopenray"}}).serverModeAWGPlan(mode)
	if plan["ok"] != true || plan["count"] != 1 {
		t.Fatalf("unexpected AWG plan: %#v", plan)
	}
	servers := plan["servers"].([]map[string]any)
	server := servers[0]
	config := server["config"].(string)
	for _, part := range []string{
		"[Interface]",
		"PrivateKey = " + privateKey,
		"ListenPort = 51820",
		"Address = 10.70.0.1/24",
		"MTU = 1360",
		"Jc = 4",
		"Jmin = 40",
		"S1 = 1",
		"[Peer]",
		"PublicKey = " + publicKey,
		"PresharedKey = " + presharedKey,
		"AllowedIPs = 10.70.0.2/32",
	} {
		if !strings.Contains(config, part) {
			t.Fatalf("config should contain %q:\n%s", part, config)
		}
	}
	if strings.Contains(config, "bad = ignored") {
		t.Fatalf("unknown advanced option leaked into config:\n%s", config)
	}
	redacted := server["configRedacted"].(string)
	if strings.Contains(redacted, privateKey) || strings.Contains(redacted, presharedKey) {
		t.Fatalf("redacted config leaked secrets:\n%s", redacted)
	}
	setconf := server["setconf"].(string)
	for _, runtimeOnly := range []string{"Address =", "MTU ="} {
		if strings.Contains(setconf, runtimeOnly) {
			t.Fatalf("setconf must not contain %q:\n%s", runtimeOnly, setconf)
		}
	}
	commands := stringList(server["commands"])
	commandText := strings.Join(commands, "\n")
	setconfPath := server["setconfPath"].(string)
	if len(commands) < 6 || !strings.Contains(commandText, "awg setconf 'awg-family' "+amneziaShellQuote(setconfPath)) {
		t.Fatalf("expected awg setconf command, got %#v", commands)
	}
	if !strings.Contains(commandText, "umask 077") || strings.Contains(commandText, "type wireguard") {
		t.Fatalf("commands must protect secrets and must not fall back to plain WireGuard: %#v", commands)
	}
	warnings := server["warnings"].([]serverModeIssue)
	foundPolicyWarning := false
	foundNormalizeWarning := false
	for _, warning := range warnings {
		if warning.Title == "AWG outbound is not supported by runtime" {
			foundPolicyWarning = true
		}
		if warning.Title == "AWG peer AllowedIPs normalized" {
			foundNormalizeWarning = true
		}
	}
	if !foundPolicyWarning || !foundNormalizeWarning {
		t.Fatalf("expected policy and normalization warnings, got %#v", warnings)
	}
}

func TestServerModeAWGPlanRejectsInvalidKeys(t *testing.T) {
	plan := serverModeBuildAWGServerPlan(serverModeAWGServer{
		ID:          "invalid-keys",
		Enabled:     true,
		Interface:   "awg-invalid",
		ListenPort:  51820,
		AddressCIDR: "10.70.0.1/24",
		PrivateKey:  "not-a-wireguard-key",
		Peers: []serverModeAWGPeer{{
			ID:           "peer",
			Enabled:      true,
			PublicKey:    "also-invalid",
			PresharedKey: "invalid-psk",
			AllowedIPs:   "10.70.0.2/32",
		}},
	}, "/tmp/invalid.conf")
	if plan["ok"] == true {
		t.Fatalf("invalid keys must fail the plan: %#v", plan)
	}
	issues := plan["errors"].([]serverModeIssue)
	if len(issues) < 3 {
		t.Fatalf("expected private, public and preshared key errors: %#v", issues)
	}
}

func TestServerModeAWGPlanRejectsOverlappingPeerRoutes(t *testing.T) {
	key := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("a", 32)))
	plan := serverModeBuildAWGServerPlan(serverModeAWGServer{
		ID:          "overlap",
		Enabled:     true,
		Interface:   "awg-overlap",
		ListenPort:  51820,
		AddressCIDR: "10.70.0.1/24",
		PrivateKey:  key,
		EgressTag:   "direct",
		Peers: []serverModeAWGPeer{
			{ID: "one", Enabled: true, PublicKey: key, AllowedIPs: "10.70.0.2/32"},
			{ID: "two", Enabled: true, PublicKey: key, AllowedIPs: "10.70.0.2/32"},
		},
	}, "/tmp/overlap.conf")
	if plan["ok"] == true {
		t.Fatalf("overlapping peer routes must be rejected: %#v", plan)
	}
	found := false
	for _, issue := range plan["errors"].([]serverModeIssue) {
		if issue.Title == "AWG peer routes overlap" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing overlap issue: %#v", plan["errors"])
	}
}

func TestServerModeSecurityReportShowsClientPolicy(t *testing.T) {
	mode := normalizeServerModeConfig(serverModeConfig{
		Enabled: true,
		Xray: []serverModeXrayInbound{{
			ID:      "public",
			Enabled: true,
			Clients: []serverModeClient{
				{ID: "safe", Name: "Safe", UUID: "11111111-1111-4111-8111-111111111111", Enabled: true, EgressTag: "proxy"},
				{ID: "admin", Name: "Admin", UUID: "22222222-2222-4222-8222-222222222222", Enabled: true, EgressTag: "direct", AllowLAN: true, AllowDNS: true},
			},
		}},
	})
	report := serverModeSecurityReport(mode)
	if report["ok"] != true || report["safe"] == true {
		t.Fatalf("LAN-open client should make report risky: %#v", report)
	}
	summary := report["summary"].(map[string]int)
	if summary["xrayClients"] != 2 || summary["lanAllowed"] != 1 || summary["dnsAllowed"] != 1 || summary["highRisk"] != 1 {
		t.Fatalf("unexpected security summary: %#v", summary)
	}
	clients := report["clients"].([]map[string]any)
	if clients[0]["lan"] != "blocked" || clients[0]["dns"] != "blocked" || clients[0]["managedRules"] != 3 {
		t.Fatalf("safe client policy should block LAN/DNS with 3 rules, got %#v", clients[0])
	}
	if clients[1]["risk"] != "high" || clients[1]["lan"] != "allowed" || clients[1]["dns"] != "allowed" {
		t.Fatalf("admin client should be high-risk LAN/DNS allowed, got %#v", clients[1])
	}
}

func TestServerModeSecurityReportDoesNotClaimAWGIsolation(t *testing.T) {
	mode := normalizeServerModeConfig(serverModeConfig{
		Enabled: true,
		AWG: []serverModeAWGServer{{
			ID:      "public-awg",
			Enabled: true,
			Peers:   []serverModeAWGPeer{{ID: "phone", Name: "Phone", Enabled: true}},
		}},
	})
	report := serverModeSecurityReport(mode)
	if report["safe"] == true {
		t.Fatalf("AWG plan without enforced firewall must not be marked safe: %#v", report)
	}
	peers := report["peers"].([]map[string]any)
	if len(peers) != 1 || peers[0]["lan"] != "not-enforced" || peers[0]["risk"] != "unmanaged" {
		t.Fatalf("AWG policy must be explicit about missing enforcement: %#v", peers)
	}
	summary := report["summary"].(map[string]int)
	if summary["unmanaged"] != 1 {
		t.Fatalf("unmanaged AWG peer was not counted: %#v", summary)
	}
}

func TestServerModeSecurityReportMarksRunningAWGPolicyManaged(t *testing.T) {
	mode := normalizeServerModeConfig(serverModeConfig{
		Enabled: true,
		AWG: []serverModeAWGServer{{
			ID:       "public-awg",
			Enabled:  true,
			AllowLAN: false,
			Peers:    []serverModeAWGPeer{{ID: "phone", Name: "Phone", Enabled: true}},
		}},
	})
	report := serverModeSecurityReportWithAWGRuntime(mode, true)
	if report["safe"] != true {
		t.Fatalf("running isolated AWG policy should be safe: %#v", report)
	}
	peers := report["peers"].([]map[string]any)
	if len(peers) != 1 || peers[0]["lan"] != "blocked" || peers[0]["router"] != "blocked" || peers[0]["risk"] != "low" {
		t.Fatalf("running AWG policy should report enforced isolation: %#v", peers)
	}
	summary := report["summary"].(map[string]int)
	if summary["unmanaged"] != 0 || summary["managedRules"] != 2 {
		t.Fatalf("managed AWG peer was not counted correctly: %#v", summary)
	}
}

func TestServerModeListenConflicts(t *testing.T) {
	cases := []struct {
		left  string
		right string
		want  bool
	}{
		{left: "0.0.0.0", right: "127.0.0.1", want: true},
		{left: "", right: "192.168.1.1", want: true},
		{left: "::", right: "127.0.0.1", want: true},
		{left: "127.0.0.1", right: "127.0.0.1", want: true},
		{left: "127.0.0.1", right: "192.168.1.1", want: false},
	}
	for _, tc := range cases {
		if got := serverModeListenConflicts(tc.left, tc.right); got != tc.want {
			t.Fatalf("conflict(%q, %q) = %v, want %v", tc.left, tc.right, got, tc.want)
		}
	}
}

func TestServerModePreflightRejectsInvalidAWGKeys(t *testing.T) {
	active := map[string]any{
		"inbounds":  []any{},
		"outbounds": []any{map[string]any{"tag": "direct", "protocol": "freedom"}},
		"routing":   map[string]any{"rules": []any{}},
	}
	mode := normalizeServerModeConfig(serverModeConfig{
		Enabled: true,
		AWG: []serverModeAWGServer{{
			ID:          "invalid",
			Enabled:     true,
			Interface:   "awg-invalid",
			ListenPort:  51820,
			AddressCIDR: "10.70.0.1/24",
			PrivateKey:  "invalid",
			EgressTag:   "direct",
			Peers: []serverModeAWGPeer{{
				ID:         "peer",
				Enabled:    true,
				PublicKey:  "invalid",
				AllowedIPs: "10.70.0.2/32",
			}},
		}},
	})
	preflight := serverModePreflight(mode, active)
	if preflight["ok"] == true {
		t.Fatalf("invalid AWG keys must block server-mode apply/firewall: %#v", preflight)
	}
}

func TestServerModeClientExportBuildsRealityURIAndOutbound(t *testing.T) {
	mode := normalizeServerModeConfig(serverModeConfig{
		Enabled: true,
		Xray: []serverModeXrayInbound{{
			ID:         "public",
			Name:       "Public",
			Enabled:    true,
			Listen:     "0.0.0.0",
			PublicHost: "old.example.com",
			Port:       1443,
			Protocol:   "vless",
			Network:    "tcp",
			Security:   "reality",
			Reality: serverModeReality{
				Dest:        "www.microsoft.com:443",
				ServerNames: []string{"www.microsoft.com"},
				PrivateKey:  "private-key",
				PublicKey:   "public-key",
				ShortIDs:    []string{"abcd"},
			},
			Clients: []serverModeClient{{
				ID:        "alice",
				Name:      "Alice Phone",
				UUID:      "11111111-1111-4111-8111-111111111111",
				Email:     "alice@example",
				Enabled:   true,
				EgressTag: "proxy",
				Flow:      "xtls-rprx-vision",
			}},
		}},
	})
	export := (&serverState{}).buildServerModeClientExport(map[string]any{
		"config":    mode,
		"inboundId": "public",
		"clientId":  "alice",
		"host":      "https://vpn.example.com:443/path",
	})
	if !export.OK {
		t.Fatalf("export failed: %#v", export)
	}
	if export.Host != "vpn.example.com" {
		t.Fatalf("host should be normalized, got %q", export.Host)
	}
	for _, part := range []string{
		"vless://11111111-1111-4111-8111-111111111111@vpn.example.com:1443?",
		"security=reality",
		"sni=www.microsoft.com",
		"pbk=public-key",
		"sid=abcd",
		"flow=xtls-rprx-vision",
	} {
		if !strings.Contains(export.URI, part) {
			t.Fatalf("URI %q should contain %q", export.URI, part)
		}
	}
	settings := mapValue(export.Outbound["settings"])
	vnext := anySlice(settings["vnext"])
	if len(vnext) != 1 || mapValue(vnext[0])["address"] != "vpn.example.com" || number(mapValue(vnext[0])["port"], 0) != 1443 {
		t.Fatalf("unexpected vnext: %#v", vnext)
	}
	stream := mapValue(export.Outbound["streamSettings"])
	reality := mapValue(stream["realitySettings"])
	if reality["publicKey"] != "public-key" || reality["shortId"] != "abcd" || reality["serverName"] != "www.microsoft.com" {
		t.Fatalf("unexpected reality settings: %#v", reality)
	}
}

func TestServerModeHardeningRegressions(t *testing.T) {
	priv, pub := parseServerModeX25519Output("PrivateKey: priv123\nPassword: pub456\nHash32: hash789\n")
	if priv != "priv123" || pub != "pub456" {
		t.Fatalf("modern xray x25519 Password label not parsed: priv=%q pub=%q", priv, pub)
	}

	lines := serverModeAWGAdvancedLines(map[string]interface{}{
		"H1": float64(123456789),
		"I1": "ok\nInjected = 1",
	})
	if len(lines) != 1 || lines[0] != "H1 = 123456789" {
		t.Fatalf("unexpected AWG advanced lines: %#v", lines)
	}

	cfgText := serverModeAWGConfigText(serverModeAWGServer{
		PrivateKey:  "priv",
		ListenPort:  51820,
		AddressCIDR: "10.70.0.1/24",
	}, []serverModeAWGPeer{{
		Name:       "Alice\nEOF\nPostUp = id",
		PublicKey:  "pub",
		AllowedIPs: "10.70.0.2/32",
	}}, 1420)
	if strings.Contains(cfgText, "\nEOF\n") || strings.Contains(cfgText, "\nPostUp") {
		t.Fatalf("peer name newline injection leaked into AWG config:\n%s", cfgText)
	}

	ports := serverModeExistingPorts(map[string]any{
		"inbounds": []any{
			map[string]any{"tag": "socks-in", "port": 1080},
		},
	})
	if _, ok := ports[":1080"]; !ok {
		t.Fatalf("missing listen should map to :1080, not <nil>:1080: %#v", ports)
	}

	mode := normalizeServerModeConfig(serverModeConfig{
		Enabled: true,
		Xray: []serverModeXrayInbound{
			{ID: "pub", Clients: []serverModeClient{{ID: "u"}, {ID: "u"}}},
			{ID: "pub"},
		},
	})
	if mode.Xray[0].ID == mode.Xray[1].ID {
		t.Fatalf("duplicate inbound IDs were not deduplicated: %#v", mode.Xray)
	}
	if mode.Xray[0].Clients[0].ID == mode.Xray[0].Clients[1].ID || mode.Xray[0].Clients[0].Email == mode.Xray[0].Clients[1].Email {
		t.Fatalf("duplicate client IDs/emails were not deduplicated: %#v", mode.Xray[0].Clients)
	}
}

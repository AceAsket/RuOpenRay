package firewall

import (
	"reflect"
	"strings"
	"testing"
)

func TestPortList(t *testing.T) {
	tests := []struct {
		name    string
		payload map[string]any
		want    []string
	}{
		{
			name:    "default ports",
			payload: map[string]any{},
			want:    []string{"80", "443"},
		},
		{
			name: "all ports",
			payload: map[string]any{
				"portMode": "all",
				"ports":    []any{"80", "443"},
			},
			want: []string{},
		},
		{
			name: "clean custom ports",
			payload: map[string]any{
				"ports": []any{"80", "443", "1000:2000", "bad"},
			},
			want: []string{"80", "443", "1000-2000"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := PortList(tt.payload); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("PortList() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestCIDRList(t *testing.T) {
	got := CIDRList([]any{"162.159.140.1", "172.64.150.0/24", "bad", "2001:db8::1", "162.159.140.1"})
	want := []string{"162.159.140.1", "172.64.150.0/24"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("CIDRList() = %#v, want %#v", got, want)
	}
}

func TestCIDRList6AndKillSwitchIPv6(t *testing.T) {
	got := CIDRList6([]any{"162.159.140.1", "2001:db8::1", "2001:db8:1::/48", "bad", "2001:db8::1"})
	want := []string{"2001:db8::1", "2001:db8:1::/48"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("CIDRList6() = %#v, want %#v", got, want)
	}
	body, _ := NativeNft(map[string]any{
		"routerMode":           "redirect",
		"killSwitch":           true,
		"killSwitchDomainMode": "nftset",
		"killSwitchDomains":    []any{"example.org"},
		"killSwitchIps":        []any{"198.51.100.10", "2001:db8:1::/48"},
	})
	if strings.Count(body, "set killswitch6") != 1 {
		t.Fatalf("expected exactly one killswitch6 set:\n%s", body)
	}
	for _, wantText := range []string{
		"set killswitch6 { type ipv6_addr; flags interval; auto-merge; elements = { 2001:db8:1::/48 }; }",
		"chain killswitch6 {",
		"killSwitchIps=198.51.100.10,2001:db8:1::/48",
	} {
		if !strings.Contains(body, wantText) {
			t.Fatalf("missing %q in nft body:\n%s", wantText, body)
		}
	}
}

func TestNativeNftTProxy(t *testing.T) {
	body, meta := NativeNft(map[string]any{
		"routerMode":      "tproxy",
		"lanInterface":    "br-lan",
		"transparentPort": "52345",
		"ports":           []any{"80", "443"},
	})
	if !strings.Contains(body, "tproxy ip to 127.0.0.1:52345") {
		t.Fatalf("nft body does not contain tproxy rule:\n%s", body)
	}
	if meta["routerMode"] != "tproxy" {
		t.Fatalf("routerMode = %#v, want tproxy", meta["routerMode"])
	}
	if !strings.Contains(body, "# ruopenray-meta routerMode=tproxy") {
		t.Fatalf("nft body does not contain status metadata:\n%s", body)
	}
}

func TestNativeNftInterceptsDNSOutsidePortList(t *testing.T) {
	body, meta := NativeNft(map[string]any{
		"routerMode":      "tproxy",
		"lanInterface":    "br-lan",
		"transparentPort": "52345",
		"ports":           []any{"80", "443"},
	})
	if !strings.Contains(body, "th dport 53 counter tproxy ip to 127.0.0.1:52345") {
		t.Fatalf("nft body does not contain DNS intercept rule:\n%s", body)
	}
	if meta["dnsIntercept"] != true {
		t.Fatalf("dnsIntercept = %#v, want true", meta["dnsIntercept"])
	}
}

func TestNativeNftDNSInterceptRespectsSelectedDevice(t *testing.T) {
	body, _ := NativeNft(map[string]any{
		"routerMode":   "tproxy",
		"deviceMode":   "selected",
		"devices":      []any{"192.168.1.190"},
		"ports":        []any{"80", "443"},
		"dnsIntercept": true,
	})
	if !strings.Contains(body, `iifname "br-lan" ip saddr { 192.168.1.190 } meta l4proto { tcp, udp } th dport 53`) {
		t.Fatalf("DNS intercept should be scoped to selected device:\n%s", body)
	}
}

func TestNativeNftBlockQuicRespectsSelectedDevice(t *testing.T) {
	body, _ := NativeNft(map[string]any{
		"routerMode": "tproxy",
		"deviceMode": "selected",
		"devices":    []any{"192.168.1.205"},
		"blockQuic":  true,
	})
	if !strings.Contains(body, `iifname "br-lan" ip saddr { 192.168.1.205 } udp dport 443 drop`) {
		t.Fatalf("Block QUIC should be scoped to selected device:\n%s", body)
	}
}

func TestNativeNftSelectedDeviceModeWithoutDevicesIsNoop(t *testing.T) {
	body, meta := NativeNft(map[string]any{
		"routerMode": "tproxy",
		"deviceMode": "selected",
		"devices":    []any{},
	})
	if !strings.Contains(body, `return comment "RuOpenRay selected device list is empty"`) {
		t.Fatalf("selected mode without devices should no-op before catch-all rules:\n%s", body)
	}
	if meta["deviceMode"] != "selected" {
		t.Fatalf("deviceMode = %#v, want selected", meta["deviceMode"])
	}
}

func TestNativeNftCanDisableDNSIntercept(t *testing.T) {
	body, meta := NativeNft(map[string]any{
		"ports":        []any{"80", "443"},
		"dnsIntercept": false,
	})
	if strings.Contains(body, "DNS Intercept") {
		t.Fatalf("DNS intercept should be disabled:\n%s", body)
	}
	if meta["dnsIntercept"] != false {
		t.Fatalf("dnsIntercept = %#v, want false", meta["dnsIntercept"])
	}
}

func TestNativeNftBypassUsesDirectIPs(t *testing.T) {
	body, meta := NativeNft(map[string]any{
		"bypassMode": "bypass",
		"directIps":  []any{"178.217.100.241", "107.155.0.0/16", "geoip:private", "bad"},
	})
	if !strings.Contains(body, "set bypass4") {
		t.Fatalf("bypass mode should create bypass4 set:\n%s", body)
	}
	if !strings.Contains(body, "178.217.100.241") || !strings.Contains(body, "107.155.0.0/16") {
		t.Fatalf("bypass4 should include direct IP rules:\n%s", body)
	}
	if strings.Contains(body, "geoip:private") || strings.Contains(body, "bad") {
		t.Fatalf("bypass4 should not include non-IP rules:\n%s", body)
	}
	got, ok := meta["directIps"].([]string)
	if !ok || len(got) != 2 {
		t.Fatalf("directIps meta = %#v, want two concrete IP entries", meta["directIps"])
	}
}

func TestNativeNftRedirectUsesProxyIPs(t *testing.T) {
	body, meta := NativeNft(map[string]any{
		"bypassMode":      "redirect",
		"transparentPort": "52345",
		"proxyIps":        []any{"91.108.4.0/22", "149.154.160.0/20", "geosite:telegram"},
	})
	if !strings.Contains(body, "set proxy4") {
		t.Fatalf("redirect mode should create proxy4 set:\n%s", body)
	}
	if !strings.Contains(body, "91.108.4.0/22") || !strings.Contains(body, "149.154.160.0/20") {
		t.Fatalf("proxy4 should include proxy IP rules:\n%s", body)
	}
	if strings.Contains(body, "geosite:telegram") {
		t.Fatalf("proxy4 should not include non-IP rules:\n%s", body)
	}
	if !strings.Contains(body, "ip daddr @proxy4 meta l4proto { tcp, udp }") {
		t.Fatalf("redirect policy should match proxy4 before sending to Xray:\n%s", body)
	}
	got, ok := meta["proxyIps"].([]string)
	if !ok || len(got) != 2 {
		t.Fatalf("proxyIps meta = %#v, want two concrete IP entries", meta["proxyIps"])
	}
}

func TestNativeNftAmneziaPolicyBypassesBeforeTProxy(t *testing.T) {
	body, meta := NativeNft(map[string]any{
		"routerMode":        "tproxy",
		"transparentPort":   "52345",
		"amneziaPolicyIps":  []any{"203.0.113.10", "198.51.100.0/24", "geosite:telegram", "2001:db8::1"},
		"amneziaPolicyMark": "0x5200",
	})
	if !strings.Contains(body, "set amnezia4") {
		t.Fatalf("amnezia policy should create amnezia4 set:\n%s", body)
	}
	if !strings.Contains(body, `ip daddr @amnezia4 meta mark set 0x5200 return comment "RuOpenRay AWG policy"`) {
		t.Fatalf("amnezia policy should mark and return before catch-all:\n%s", body)
	}
	if strings.Contains(body, "geosite:telegram") || strings.Contains(body, "2001:db8::1") {
		t.Fatalf("amnezia policy should include only concrete IPv4/CIDR targets:\n%s", body)
	}
	if strings.Index(body, "ip daddr @amnezia4") > strings.Index(body, "tproxy ip to 127.0.0.1:52345") {
		t.Fatalf("amnezia bypass must be before catch-all tproxy:\n%s", body)
	}
	got, ok := meta["amneziaPolicyIps"].([]string)
	if !ok || len(got) != 2 {
		t.Fatalf("amneziaPolicyIps meta = %#v, want two concrete IP entries", meta["amneziaPolicyIps"])
	}
	if meta["amneziaPolicyMark"] != "0x5200" {
		t.Fatalf("amneziaPolicyMark = %#v, want 0x5200", meta["amneziaPolicyMark"])
	}
}

func TestNativeNftAmneziaPolicyCreatesEmptySetForDomains(t *testing.T) {
	body, meta := NativeNft(map[string]any{
		"routerMode":           "tproxy",
		"transparentPort":      "52345",
		"amneziaPolicyDomains": []any{"domain:patreon.com", "speedtest.net"},
		"amneziaPolicyMark":    "0x5200",
	})
	if !strings.Contains(body, "set amnezia4 { type ipv4_addr; flags interval; }") {
		t.Fatalf("domain-only amnezia policy should create an empty amnezia4 set:\n%s", body)
	}
	if !strings.Contains(body, `ip daddr @amnezia4 meta mark set 0x5200 return comment "RuOpenRay AWG policy"`) {
		t.Fatalf("domain-only amnezia policy should mark and return before catch-all:\n%s", body)
	}
	domains, ok := meta["amneziaPolicyDomains"].([]string)
	if !ok || len(domains) != 2 {
		t.Fatalf("amneziaPolicyDomains meta = %#v, want two domains", meta["amneziaPolicyDomains"])
	}
}

func TestNativeNftKillSwitchForcesProtectedIPsToXray(t *testing.T) {
	body, meta := NativeNft(map[string]any{
		"routerMode":      "tproxy",
		"lanInterface":    "br-lan",
		"transparentPort": "52345",
		"killSwitch":      true,
		"killSwitchIps":   []any{"162.159.140.0/24", "172.64.150.15"},
	})
	if !strings.Contains(body, "set killswitch4") {
		t.Fatalf("nft body does not contain kill switch set:\n%s", body)
	}
	if !strings.Contains(body, "ip daddr @killswitch4 meta l4proto { tcp, udp } counter tproxy ip to 127.0.0.1:52345") {
		t.Fatalf("nft body does not force protected IPs to Xray:\n%s", body)
	}
	if meta["killSwitch"] != true {
		t.Fatalf("killSwitch = %#v, want true", meta["killSwitch"])
	}
}

func TestNativeNftKillSwitchRespectsSelectedDevice(t *testing.T) {
	body, meta := NativeNft(map[string]any{
		"routerMode":           "tproxy",
		"transparentPort":      "52345",
		"killSwitch":           true,
		"killSwitchDeviceMode": "selected",
		"killSwitchDevices":    []any{"192.168.1.190"},
		"killSwitchIps":        []any{"162.159.140.0/24"},
	})
	if !strings.Contains(body, `iifname "br-lan" ip saddr { 192.168.1.190 } ip daddr @killswitch4`) {
		t.Fatalf("kill switch should be scoped to selected device:\n%s", body)
	}
	devices, ok := meta["killSwitchDevices"].([]string)
	if !ok || len(devices) != 1 || devices[0] != "192.168.1.190" {
		t.Fatalf("killSwitchDevices = %#v, want selected device", meta["killSwitchDevices"])
	}
}

func TestNativeNftKillSwitchSelectedDeviceModeWithoutDevicesIsNoop(t *testing.T) {
	body, meta := NativeNft(map[string]any{
		"routerMode":           "tproxy",
		"transparentPort":      "52345",
		"killSwitch":           true,
		"killSwitchDeviceMode": "selected",
		"killSwitchDevices":    []any{},
		"killSwitchIps":        []any{"162.159.140.0/24"},
	})
	if strings.Contains(body, `ip daddr @killswitch4`) {
		t.Fatalf("kill switch selected mode without devices must not create all-LAN rules:\n%s", body)
	}
	if meta["killSwitchDeviceMode"] != "selected" {
		t.Fatalf("killSwitchDeviceMode = %#v, want selected", meta["killSwitchDeviceMode"])
	}
}

func TestNativeNftKillSwitchCanRunWhenInterceptSelectedListIsEmpty(t *testing.T) {
	body, _ := NativeNft(map[string]any{
		"routerMode":      "tproxy",
		"deviceMode":      "selected",
		"devices":         []any{},
		"transparentPort": "52345",
		"killSwitch":      true,
		"killSwitchIps":   []any{"162.159.140.0/24"},
	})
	killSwitchIndex := strings.Index(body, `ip daddr @killswitch4`)
	returnIndex := strings.Index(body, `return comment "RuOpenRay selected device list is empty"`)
	if killSwitchIndex < 0 || returnIndex < 0 || killSwitchIndex > returnIndex {
		t.Fatalf("kill switch should be emitted before empty intercept return:\n%s", body)
	}
}

func TestNativeNftKillSwitchExcludesDevice(t *testing.T) {
	body, _ := NativeNft(map[string]any{
		"routerMode":           "tproxy",
		"transparentPort":      "52345",
		"killSwitch":           true,
		"killSwitchDeviceMode": "exclude",
		"killSwitchDevices":    []any{"192.168.1.190"},
		"killSwitchIps":        []any{"162.159.140.0/24"},
	})
	if !strings.Contains(body, `iifname "br-lan" ip saddr != { 192.168.1.190 } ip daddr @killswitch4`) {
		t.Fatalf("kill switch exclude mode should use negative source match:\n%s", body)
	}
}

func TestNativeNftKillSwitchRedirectDropsUDP(t *testing.T) {
	body, _ := NativeNft(map[string]any{
		"routerMode":      "redirect",
		"transparentPort": "52345",
		"killSwitch":      true,
		"killSwitchIps":   []any{"162.159.140.0/24"},
	})
	if !strings.Contains(body, "ip daddr @killswitch4 meta l4proto tcp redirect to :52345") {
		t.Fatalf("redirect kill switch should redirect TCP:\n%s", body)
	}
	if !strings.Contains(body, "ip daddr @killswitch4 meta l4proto udp drop") {
		t.Fatalf("redirect kill switch should drop UDP to avoid leaks:\n%s", body)
	}
}

func TestNativeNftKillSwitchDomainsCreateDynamicSet(t *testing.T) {
	body, meta := NativeNft(map[string]any{
		"routerMode":           "tproxy",
		"transparentPort":      "52345",
		"killSwitch":           true,
		"killSwitchDomainMode": "nftset",
		"killSwitchDomains":    []any{"openai.com", "chatgpt.com"},
		"killSwitchIps":        []any{},
		"firewallDeviceMode":   "all",
	})
	if !strings.Contains(body, "set killswitch4 { type ipv4_addr; flags interval; }") {
		t.Fatalf("domain kill switch should create an empty dynamic nft set:\n%s", body)
	}
	if !strings.Contains(body, "ip daddr @killswitch4 meta l4proto { tcp, udp } counter tproxy ip to 127.0.0.1:52345") {
		t.Fatalf("domain kill switch should force resolved IPs to Xray:\n%s", body)
	}
	domains, ok := meta["killSwitchDomains"].([]string)
	if !ok || len(domains) != 2 {
		t.Fatalf("killSwitchDomains = %#v, want 2 domains", meta["killSwitchDomains"])
	}
}

func TestNativeNftKillSwitchDNSBlockDomainsDoNotCreateSet(t *testing.T) {
	body, meta := NativeNft(map[string]any{
		"routerMode":           "tproxy",
		"killSwitch":           true,
		"killSwitchDomainMode": "dns-block",
		"killSwitchDomains":    []any{"openai.com"},
	})
	if strings.Contains(body, "set killswitch4") {
		t.Fatalf("dns-block domain mode should not create nft set without IPs:\n%s", body)
	}
	if meta["killSwitchDomainMode"] != "dns-block" {
		t.Fatalf("killSwitchDomainMode = %#v, want dns-block", meta["killSwitchDomainMode"])
	}
}

func TestNativeNftBypassesRouterPublicIPs(t *testing.T) {
	body, meta := NativeNft(map[string]any{
		"routerMode":      "tproxy",
		"routerBypassIps": []any{"95.165.105.220", "bad"},
	})
	if !strings.Contains(body, "ip daddr { 0.0.0.0/8") || !strings.Contains(body, "95.165.105.220") {
		t.Fatalf("router public IP should be included in local bypass:\n%s", body)
	}
	got, ok := meta["routerBypassIps"].([]string)
	if !ok || len(got) != 1 || got[0] != "95.165.105.220" {
		t.Fatalf("routerBypassIps meta = %#v, want public router IP", meta["routerBypassIps"])
	}
}

func TestNativeNftBypassesDnatReplyTraffic(t *testing.T) {
	body, meta := NativeNft(map[string]any{
		"routerMode": "tproxy",
		"dnatReplyBypass": []any{
			map[string]any{"ip": "192.168.50.50", "proto": "tcp", "port": "1443"},
			map[string]any{"ip": "bad", "proto": "tcp", "port": "1443"},
		},
	})
	needle := `iifname "br-lan" ip saddr 192.168.50.50 tcp sport 1443 ct direction reply return comment "RuOpenRay DNAT reply bypass"`
	if !strings.Contains(body, needle) {
		t.Fatalf("DNAT reply bypass rule missing:\n%s", body)
	}
	if strings.Index(body, needle) > strings.Index(body, "tproxy ip to 127.0.0.1") {
		t.Fatalf("DNAT reply bypass must be before catch-all tproxy:\n%s", body)
	}
	got, ok := meta["dnatReplyBypass"].([]string)
	if !ok || len(got) != 1 || got[0] != "192.168.50.50/tcp/1443" {
		t.Fatalf("dnatReplyBypass meta = %#v, want one encoded rule", meta["dnatReplyBypass"])
	}
}

func TestStepOKRejectsUnclassifiedMissingErrors(t *testing.T) {
	if StepOK(map[string]any{"ok": false, "stderr": "No such file or directory"}) {
		t.Fatal("StepOK must not turn a missing input or executable into success")
	}
	if StepOK(map[string]any{"ok": false, "stderr": "Error: syntax error"}) {
		t.Fatal("StepOK should reject real nft syntax errors")
	}
}

func TestNativeNftSanitizesInterfacePortsIPsAndMetaDomains(t *testing.T) {
	body, meta := NativeNft(map[string]any{
		"routerMode":        "tproxy",
		"lanInterface":      "br-lan\" } flush ruleset\n#",
		"portMode":          "custom\nflush ruleset",
		"ports":             []any{"80", "99999", "443-80", "0", "443"},
		"devices":           []any{"192.168.1.10", "2001:db8::1"},
		"directDomains":     []any{"example.com", "bad\nflush ruleset", "bad space"},
		"killSwitchDomains": []any{"openai.com", "evil key=val"},
	})
	if meta["lanInterface"] != "br-lan" {
		t.Fatalf("lanInterface = %#v, want br-lan", meta["lanInterface"])
	}
	if meta["portMode"] != "custom" {
		t.Fatalf("portMode = %#v, want custom", meta["portMode"])
	}
	if !reflect.DeepEqual(meta["ports"], []string{"80", "443"}) {
		t.Fatalf("ports = %#v, want [80 443]", meta["ports"])
	}
	if !reflect.DeepEqual(meta["devices"], []string{"192.168.1.10"}) {
		t.Fatalf("devices = %#v, want IPv4 only", meta["devices"])
	}
	if !reflect.DeepEqual(meta["directDomains"], []string{"example.com"}) {
		t.Fatalf("directDomains = %#v, want [example.com]", meta["directDomains"])
	}
	if strings.Contains(body, "flush ruleset") || strings.Contains(body, "2001:db8::1") {
		t.Fatalf("unsanitized values leaked into nft:\n%s", body)
	}
}

func TestNativeNftRedirectKillSwitch6UsesFilterChain(t *testing.T) {
	body, _ := NativeNft(map[string]any{
		"routerMode":           "redirect",
		"lanInterface":         "br-lan",
		"killSwitch":           true,
		"killSwitchDomainMode": "nftset",
		"killSwitchDomains":    []any{"example.org"},
	})
	preIdx := strings.Index(body, "chain prerouting {")
	ksIdx := strings.Index(body, "chain killswitch6 {")
	dropIdx := strings.Index(body, "ip6 daddr @killswitch6 counter drop")
	if preIdx < 0 || ksIdx <= preIdx || dropIdx <= ksIdx {
		t.Fatalf("expected killswitch6 drop in dedicated filter chain after nat prerouting:\n%s", body)
	}
	if !strings.Contains(body[ksIdx:], "type filter hook prerouting priority mangle - 5; policy accept;") {
		t.Fatalf("chain killswitch6 must use filter hook:\n%s", body)
	}
	if strings.Contains(body[preIdx:ksIdx], "ip6 daddr @killswitch6") {
		t.Fatalf("nat prerouting must not contain killswitch6 drop:\n%s", body)
	}
}

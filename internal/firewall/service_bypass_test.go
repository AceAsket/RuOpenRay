package firewall

import (
	"strings"
	"testing"
)

func TestServiceBypassRulesAndMeta(t *testing.T) {
	nft, meta := NativeNft(map[string]any{
		"routerMode": "tproxy",
		"serviceBypass": []any{
			"192.168.50.50/tcp/8090",
			"udp/51820",
			"192.168.50.50/all/20000-20199",
			"invalid/entry",
		},
	})
	wantSnippets := []string{
		`iifname "br-lan" ip saddr 192.168.50.50 tcp sport 8090 ct direction reply ct state established,related return comment "RuOpenRay service bypass"`,
		`iifname "br-lan" udp sport 51820 ct direction reply ct state established,related return comment "RuOpenRay service bypass"`,
		`iifname "br-lan" ip saddr 192.168.50.50 tcp sport 20000-20199 ct direction reply ct state established,related return comment "RuOpenRay service bypass"`,
		`iifname "br-lan" ip saddr 192.168.50.50 udp sport 20000-20199 ct direction reply ct state established,related return comment "RuOpenRay service bypass"`,
		`serviceBypass=192.168.50.50/tcp/8090,udp/51820,192.168.50.50/tcp/20000-20199,192.168.50.50/udp/20000-20199`,
	}
	for _, snippet := range wantSnippets {
		if !strings.Contains(nft, snippet) {
			t.Fatalf("expected nft output to contain %q\nfull nft:\n%s", snippet, nft)
		}
	}
	gotMeta, _ := meta["serviceBypass"].([]string)
	if len(gotMeta) != 4 {
		t.Fatalf("meta serviceBypass = %#v, want 4 entries", gotMeta)
	}
}

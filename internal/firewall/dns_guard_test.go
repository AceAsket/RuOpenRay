package firewall

import (
	"strings"
	"testing"
)

func TestRedirectDNSPortMatrix(t *testing.T) {
	for _, ports := range []string{"all", "53", "1-100", "443"} {
		for _, enabled := range []bool{false, true} {
			for _, mode := range []string{"redirect", "tproxy"} {
				p := map[string]any{"routerMode": mode, "ports": []any{ports}, "dnsIntercept": enabled, "killSwitch": true, "killSwitchIps": []any{"1.1.1.1/32"}}
				if ports == "all" {
					p["portMode"] = "all"
				}
				body, _ := NativeNft(p)
				udp := strings.Count(body, "RuOpenRay DNS UDP guard")
				dns := strings.Count(body, "RuOpenRay DNS Intercept")
				if (udp == 1) != (enabled && mode == "redirect") || (dns == 1) != (enabled && ports == "443") || udp > 1 || dns > 1 {
					t.Errorf("%s %s %t: udp=%d dns=%d", ports, mode, enabled, udp, dns)
				}
				local, guard := strings.Index(body, "fib daddr type local return"), strings.Index(body, "ip daddr @killswitch4")
				if local < 0 || guard < local {
					t.Fatal("router access precedes kill switch")
				}
			}
		}
	}
}

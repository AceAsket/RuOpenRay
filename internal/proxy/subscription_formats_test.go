package proxy

import (
	"encoding/base64"
	"slices"
	"strings"
	"testing"
)

func TestParseXrayJSONSubscriptionAndFallbackGuard(t *testing.T) {
	raw := `{
		"observatory": {"subjectSelector": ["🇩🇪 DE-"], "probeUrl": "https://www.gstatic.com/generate_204"},
		"outbounds": [
			{
				"tag": "🇩🇪 DE-XHTTP",
				"protocol": "vless",
				"settings": {"vnext": [{"address": "de.example.com", "port": 443, "users": [{"id": "11111111-1111-1111-1111-111111111111"}]}]},
				"streamSettings": {"network": "XHTTP", "XHTTPSettings": {"path": "/x"}}
			},
			{"tag": "direct-out", "protocol": "freedom"}
		],
		"routing": {
			"balancers": [
				{"tag": "auto-ping", "selector": ["🇩🇪 DE-XHTTP"], "strategy": {"type": "leastPing"}, "fallbackTag": "direct-out"}
			]
		}
	}`
	res := ParseSubscriptionPayload(raw)
	if res.Format != "xray_json" {
		t.Fatalf("format = %q, want xray_json", res.Format)
	}
	if len(res.Outbounds) != 1 || res.Report.Accepted != 1 || res.Report.Skipped != 0 {
		t.Fatalf("unexpected outbounds/report: %+v", res)
	}
	stream, _ := res.Outbounds[0]["streamSettings"].(map[string]any)
	if stream["network"] != "xhttp" || stream["xhttpSettings"] == nil || stream["XHTTPSettings"] != nil {
		t.Fatalf("expected case-normalized xhttpSettings, got %#v", stream)
	}
	if res.Observatory == nil {
		t.Fatal("expected observatory to be extracted")
	}
	tag := res.Outbounds[0]["tag"].(string)
	if tag != "🇩🇪 DE-XHTTP" || res.Outbounds[0]["country"] != "DE" ||
		!strings.HasPrefix(tag, res.Observatory["subjectSelector"].([]any)[0].(string)) {
		t.Fatal("import lost the observatory target")
	}
	if len(res.Balancers) != 1 || res.Balancers[0]["fallbackTag"] != "block" {
		t.Fatalf("expected fallbackTag rewritten to block, got %#v", res.Balancers)
	}
	if len(res.Warnings) == 0 {
		t.Fatal("expected leak protection warning when rewriting fallbackTag")
	}
	if res.Balancers[0]["selector"].([]any)[0] != tag {
		t.Fatal("import lost the balancer target")
	}
}

func TestSubscriptionDuplicateTags(t *testing.T) {
	node := `{"protocol":"trojan","tag":"EU"}`
	nodes := strings.Repeat(node+",", 3) + strings.Replace(node, "EU", "EU-2", 1)
	row := "  - {name: EU, type: trojan, server: example.org, port: 443, password: demo}\n"
	for _, body := range []string{`{"outbounds":[` + nodes + `]}`, "proxies:\n" + strings.Repeat(row, 3) + strings.Replace(row, "EU", "EU-2", 1)} {
		result := ParseSubscriptionPayload(body)
		var tags []string
		for _, ob := range result.Outbounds {
			tags = append(tags, ob["tag"].(string))
		}
		if !slices.Equal(tags, []string{"EU", "EU-3", "EU-4", "EU-2"}) {
			t.Fatalf("%s tags: %v", result.Format, tags)
		}
	}
}

func TestParseClashYAMLSubscriptionBlockAndFlow(t *testing.T) {
	raw := `
mixed-port: 7890
proxies:
  - {name: "🇩🇪 DE Reality", type: vless, server: de.example.com, port: 443, uuid: 11111111-1111-1111-1111-111111111111, network: tcp, flow: xtls-rprx-vision, servername: yahoo.com, client-fingerprint: chrome, reality-opts: {public-key: PUBKEY123, short-id: abcd}}
  - name: "NL Trojan"
    type: trojan
    server: nl.example.com
    port: 443
    password: secret
    sni: nl.example.com
    network: ws
    ws-opts:
      headers:
        Host: ws.example.com
      path: /ws
  - {name: "Bad Insecure", type: trojan, server: bad.example.com, port: 443, password: x, skip-cert-verify: true}
proxy-groups:
  - name: Auto
    type: url-test
`
	res := ParseSubscriptionPayload(raw)
	if res.Format != "clash_yaml" {
		t.Fatalf("format = %q, want clash_yaml", res.Format)
	}
	if res.Report.Total != 3 || res.Report.Accepted != 2 || res.Report.Skipped != 1 {
		t.Fatalf("unexpected report: %+v", res.Report)
	}
	first := res.Outbounds[0]
	if first["protocol"] != "vless" || first["country"] != "DE" {
		t.Fatalf("unexpected first outbound: %#v", first)
	}
	stream, _ := first["streamSettings"].(map[string]any)
	if stream["security"] != "reality" {
		t.Fatalf("expected reality security, got %#v", stream)
	}
	second := res.Outbounds[1]
	if second["protocol"] != "trojan" {
		t.Fatalf("unexpected second outbound: %#v", second)
	}
	ws := second["streamSettings"].(map[string]any)["wsSettings"].(map[string]any)
	if ws["path"] != "/ws" || ws["headers"].(map[string]any)["Host"] != "ws.example.com" {
		t.Fatalf("nested Host or sibling path lost: %v", ws)
	}
}

func TestParseSubscriptionUserInfoAndProfileTitle(t *testing.T) {
	info := ParseSubscriptionUserInfo("upload=1073741824; download=2147483648; total=10737418240; expire=1893456000")
	if info == nil || info.Used != 3221225472 || info.UsedPercent != 30 || info.Expire != 1893456000 {
		t.Fatalf("unexpected userinfo: %+v", info)
	}
	if ParseSubscriptionUserInfo("") != nil {
		t.Fatal("empty header should return nil")
	}
	b64Title := "base64:" + base64.StdEncoding.EncodeToString([]byte("CloudOne Sub"))
	if got := DecodeProfileTitle(b64Title); got != "CloudOne Sub" {
		t.Fatalf("DecodeProfileTitle = %q, want CloudOne Sub", got)
	}
}

func TestSubscriptionRejectsInsecureAndRewritesCrossReferences(t *testing.T) {
	res := ParseSubscriptionPayload(`[
 {"outbounds":[{"protocol":"trojan","tag":"node"}]},
 {"outbounds":[{"protocol":"trojan","tag":"node"},
 {"protocol":"vless","tag":"via","streamSettings":{"sockopt":{"dialerProxy":"node"}}},
 {"protocol":"trojan","tag":"unsafe","streamSettings":{"tlsSettings":{"allowInsecure":true}}}],
 "routing":{"balancers":[{"tag":"group","selector":["node"],"fallbackTag":"late-direct"}]}},
 {"protocol":"freedom","tag":"late-direct"}]`)
	if res.Report.Skipped != 1 || len(res.Outbounds) != 3 || len(res.Balancers) != 1 {
		t.Fatal(res)
	}
	if res.Balancers[0]["fallbackTag"] != "block" || asArray(res.Balancers[0]["selector"])[0] != "node-2" || getNested(res.Outbounds[2], "streamSettings", "sockopt", "dialerProxy") != "node-2" {
		t.Fatal(res)
	}
}

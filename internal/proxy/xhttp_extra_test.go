package proxy

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

func TestSubscriptionXHTTPExtra(t *testing.T) {
	const extra = `{"xmux":{"maxConnections":"2-2","cMaxReuseTimes":"0-0","hMaxRequestTimes":"600-900","hMaxReusableSecs":"1800-3000","hKeepAlivePeriod":0}}`
	for _, scheme := range []string{"vless", "trojan"} {
		for _, network := range []string{"xhttp", "splithttp"} {
			link := scheme + "://sample@host.example:443?security=reality&type=" + network + "&host=front.example&path=%2Fa&mode=packet-up&extra=" + url.QueryEscape(extra) + "#node"
			payload := ParseSubscriptionPayload(base64.StdEncoding.EncodeToString([]byte(link)))
			if len(payload.Outbounds) != 1 || payload.Report.Skipped != 0 {
				t.Fatal(payload.Report)
			}
			x := getNested(payload.Outbounds[0], "streamSettings", "xhttpSettings").(map[string]any)
			encoded, _ := json.Marshal(x["extra"])
			var orig any
			if err := json.Unmarshal([]byte(extra), &orig); err != nil {
				t.Fatal(err)
			}
			want, _ := json.Marshal(orig)
			if string(want) != string(encoded) || x["path"] != "/a" || x["mode"] != "packet-up" || x["host"] != "front.example" {
				t.Fatalf("XHTTP settings lost: %v", x)
			}
		}
	}
}
func TestXHTTPExtraRejectsUnsupportedFeatures(t *testing.T) {
	for _, raw := range []string{"{}", "bad", "null", `{"xmux":{}}`, `{"xmux":{"maxConnections":1},"headers":{"key":"secret"}}`, `{"xmux":{"other":"secret"}}`, `{"xmux":{"maxConnections":1,"maxConcurrency":"1-2"}}`, `{"xmux":{"maxConnections":"2-1"}}`, `{"xmux":{"maxConnections":"2147483648"}}`, `{"xmux":{"maxConnections":true}}`, `{"xmux":{"hKeepAlivePeriod":"5-6"}}`, `{"xmux":{"maxConnections":2.5}}`, `{"downloadSettings":{"address":"secret"}}`} {
		_, err := ParseShareLink("vless://secret@dummy.example:443?type=xhttp&extra=" + url.QueryEscape(raw))
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unsafe result for %q: %v", raw, err)
		}
	}
	for _, raw := range []string{"extra=%ZZ", "extra=&extra=%7B%7D", "type=tcp&extra=%7B%7D"} {
		if _, err := ParseShareLink("vless://user@host.example:443?type=xhttp&" + raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
}

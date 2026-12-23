package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	rproxy "github.com/AceAsket/RuOpenRay/internal/proxy"
)

func coreFixture(t *testing.T, raw string) map[string]any {
	t.Helper()
	var cfg map[string]any
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestCoreConversionBothDirections(t *testing.T) {
	cfg := coreFixture(t, `{"routing":{"domainStrategy":"IPIfNonMatch"},"outbounds":[
 {"tag":"direct","protocol":"freedom","settings":{"domainStrategy":"UseIP","finalRules":[{"action":"allow","ip":["127.0.0.1"]},{"action":"block","blockDelay":"1-2"}]},"streamSettings":{"sockopt":{"mark":42}}},
 {"tag":"deny","protocol":"blackhole","settings":{"response":{"type":"http"}}}]}`)
	original := cfg["outbounds"]
	before, _ := json.Marshal(original)
	changes, err := convertCoreConfig(cfg, coreModern)
	if err != nil || len(changes) != 2 || changes[0].Tag != "direct" {
		t.Fatal(changes, err)
	}
	after, _ := json.Marshal(original)
	if !bytes.Equal(before, after) {
		t.Fatal("modified shared configuration")
	}
	direct := mapValue(anySlice(cfg["outbounds"])[0])
	settings := mapValue(direct["settings"])
	sock := mapValue(mapValue(direct["streamSettings"])["sockopt"])
	if settings["domainStrategy"] != nil || sock["domainStrategy"] != "UseIP" || sock["mark"] != float64(42) || mapValue(cfg["routing"])["domainStrategy"] != "IPIfNonMatch" {
		t.Fatal("strategy/mark")
	}
	rules := anySlice(settings["firewall"])
	if len(rules) != 2 || mapValue(rules[0])["action"] != "allow" || mapValue(rules[1])["delay"] != "1-2" || mapValue(rules[1])["blockDelay"] != nil {
		t.Fatal(settings)
	}
	deny := mapValue(anySlice(cfg["outbounds"])[1])
	rule := mapValue(anySlice(mapValue(deny["settings"])["firewall"])[0])
	if rule["action"] != "block" || rule["delay"] != 0 || rule["logLevel"] != "none" || mapValue(rule["reply"])["type"] != "http" {
		t.Fatal(rule)
	}
	if c, err := convertCoreConfig(cfg, coreModern); len(c) != 0 || err != nil {
		t.Fatal("not idempotent", c, err)
	}
	if c, err := convertCoreConfig(cfg, coreLegacy); len(c) != 2 || err != nil {
		t.Fatal(c, err)
	}
	deny = mapValue(anySlice(cfg["outbounds"])[1])
	if deny["protocol"] != "blackhole" || mapValue(mapValue(deny["settings"])["response"])["type"] != "http" {
		t.Fatal(deny)
	}
	if len(anySlice(mapValue(mapValue(anySlice(cfg["outbounds"])[0])["settings"])["finalRules"])) != 2 {
		t.Fatal("firewall lost")
	}
}

func TestCoreSubscriptionMultiplexFragment(t *testing.T) {
	for _, ref := range []bool{false, true} {
		proxy, err := rproxy.ParseShareLink("vless://00000000-0000-4000-8000-000000000001@example.org:443?security=tls&mux=1&muxConcurrency=8&fragment=120-220,0-8,tlshello#example")
		if err != nil {
			t.Fatal(err)
		}
		stream := mapValue(proxy["streamSettings"])
		mapValue(stream["sockopt"])["mark"] = 77
		stream["finalmask"] = map[string]any{"tcp": []any{map[string]any{"type": "other"}}, "udp": []any{"keep"}}
		cfg := map[string]any{"outbounds": []any{proxy}}
		ensureFragmentOutboundsInConfig(cfg)
		if ref {
			cfg["routing"] = map[string]any{"balancers": []any{map[string]any{"selector": []any{"ruopenray-"}}}}
		}
		if _, err = convertCoreConfig(cfg, coreModern); err != nil {
			t.Fatal(err)
		}
		outs := anySlice(cfg["outbounds"])
		if len(outs) != 1 && !ref || len(outs) != 2 && ref {
			t.Fatal("helper removed incorrectly")
		}
		p := mapValue(outs[0])
		if fragmentDialerProxy(p) != "" || fragmentDialerProxy(proxy) == "" || p["mux"] != nil || mapValue(mapValue(p["settings"])["multiplex"])["maxInnerConns"] != 8 {
			t.Fatal("mux/dialer")
		}
		newStream := mapValue(p["streamSettings"])
		masks := mapValue(newStream["finalmask"])
		tcp := anySlice(masks["tcp"])
		if mapValue(newStream["sockopt"])["mark"] != 77 || len(tcp) != 2 || mapValue(tcp[1])["type"] != "other" || masks["udp"] == nil || mapValue(mapValue(tcp[0])["settings"])["delay"] != "0-8" {
			t.Fatal(newStream)
		}
		if _, err = convertCoreConfig(cfg, coreLegacy); err != nil {
			t.Fatal(err)
		}
		if mapValue(mapValue(anySlice(cfg["outbounds"])[0])["mux"])["concurrency"] != 8 {
			t.Fatal("mux rollback")
		}
	}
}

func TestCoreMigrationRejectsAmbiguousConfig(t *testing.T) {
	for _, tc := range []struct {
		level coreFormat
		bad   string
	}{
		{coreModern, `{"protocol":"vless","mux":{"enabled":true},"settings":{"multiplex":{"maxInnerConns":1}}}`},
		{coreModern, `{"protocol":"vless","mux":{"enabled":true,"xudpConcurrency":-1}}`},
		{coreModern, `{"protocol":"freedom","settings":{"finalRules":[{"action":"block"}],"firewall":[]}}`},
		{coreModern, `{"protocol":"freedom","settings":{"finalRules":[{"action":"block","delay":3,"blockDelay":1}]}}`},
		{coreModern, `{"protocol":"freedom","settings":{"domainStrategy":"UseIP"},"streamSettings":{"sockopt":{"domainStrategy":"ForceIPv4"}}}`},
		{coreModern, `{"protocol":"freedom","streamSettings":{"sockopt":{"dialerProxy":"proxy"}},"settings":{"firewall":[{"action":"block"}]}}`},
		{coreLegacy, `{"protocol":"freedom","settings":{"firewall":[{"action":"block","port":443,"reply":{"type":"http"}}]}}`},
		{coreLegacy, `{"protocol":"vmess","settings":{"multiplex":{"maxInnerConns":12,"maxReuseTimes":32}}}`},
		{coreOlder, `{"protocol":"freedom","settings":{"firewall":[{"action":"block","port":443}]}}`},
	} {
		cfg := coreFixture(t, `{"outbounds":[{"protocol":"blackhole"},`+tc.bad+`]}`)
		before, _ := json.Marshal(cfg)
		if changes, err := convertCoreConfig(cfg, tc.level); err == nil || len(changes) != 0 {
			t.Fatal(tc.bad)
		}
		after, _ := json.Marshal(cfg)
		if !bytes.Equal(before, after) {
			t.Fatal("partial migration")
		}
	}
}

func TestCoreMuxModes(t *testing.T) {
	for _, tc := range []struct {
		raw      string
		tcp, udp int
	}{
		{`{"enabled":false}`, 0, 0}, {`{"enabled":true}`, 128, 0}, {`{"enabled":true,"concurrency":-1,"xudpConcurrency":12}`, 0, 12},
		{`{"enabled":true,"concurrency":-1}`, 0, 0}, {`{"enabled":true,"concurrency":9,"xudpConcurrency":4}`, 9, 4},
	} {
		cfg := coreFixture(t, `{"outbounds":[{"protocol":"vmess","mux":`+tc.raw+`}]}`)
		if _, err := convertCoreConfig(cfg, coreModern); err != nil {
			t.Fatal(err)
		}
		out := mapValue(anySlice(cfg["outbounds"])[0])
		m := mapValue(mapValue(out["settings"])["multiplex"])
		if out["mux"] != nil || intFromAny(m["maxInnerConns"]) != tc.tcp || intFromAny(m["xudpMaxInnerConns"]) != tc.udp {
			t.Fatal(out)
		}
	}
}

func TestCoreUDPVersion(t *testing.T) {
	cfg := coreFixture(t, `{"dns":{"servers":["udp://1.1.1.1:53",{"address":"udp+local://[::1]:53","domains":["domain:example.org"]}]}}`)
	old := cloneJSONMap(cfg)
	if _, err := convertCoreConfig(cfg, coreLegacy); err == nil {
		t.Fatal("accepted UDP URI on old Xray")
	}
	if _, err := convertCoreConfig(cfg, coreModern); err != nil || !reflect.DeepEqual(old, cfg) {
		t.Fatal(err)
	}
}

func TestXrayCompatibilityUDPModes(t *testing.T) {
	binary := os.Getenv("RUOPENRAY_TEST_XRAY")
	if binary == "" {
		t.Skip("requires Xray")
	}
	version, err := exec.Command(binary, "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	if !flatCoreVersion(string(version)) {
		t.Skip("requires Xray 26.12.22")
	}
	cfg := coreFixture(t, `{"dns":{"servers":["udp://127.0.0.1:1053",{"address":"udp+local://[::1]:1053","domains":["domain:example.org"]}]},"outbounds":[{"protocol":"freedom"}]}`)
	port, err := freeLocalPort()
	if err != nil {
		t.Fatal(err)
	}
	cfg["inbounds"] = []any{map[string]any{"listen": "127.0.0.1", "port": port, "protocol": "http"}}
	startCompatibilityCore(t, binary, cfg, port)
}

// A passing run -test alone cannot tell whether an older Xray ignored firewall.
func TestXrayCompatibilityFirewallTraffic(t *testing.T) {
	binary := os.Getenv("RUOPENRAY_TEST_XRAY")
	if binary == "" {
		t.Skip("requires Xray")
	}
	version, err := exec.Command(binary, "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	level := formatForCore(string(version))
	if level < coreLegacy {
		t.Skip("requires 26.11.9 or later")
	}
	var hits atomic.Int32
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits.Add(1); w.WriteHeader(204) }))
	defer origin.Close()
	for _, tc := range []struct {
		name, raw string
		allow     bool
	}{
		{"allow", `{"protocol":"freedom","settings":{"firewall":[{"action":"allow"}]}}`, true},
		{"legacy-block", `{"protocol":"freedom","settings":{"finalRules":[{"action":"block","blockDelay":0}]}}`, false},
		{"modern-block", `{"protocol":"freedom","settings":{"firewall":[{"action":"block","delay":0}]}}`, false},
		{"blackhole", `{"protocol":"blackhole"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			port, err := freeLocalPort()
			if err != nil {
				t.Fatal(err)
			}
			cfg := coreFixture(t, fmt.Sprintf(`{"inbounds":[{"listen":"127.0.0.1","port":%d,"protocol":"http"}],"outbounds":[%s]}`, port, tc.raw))
			// Simulate an update followed by selection of the actual target binary.
			for _, target := range []coreFormat{coreModern, level} {
				if _, err := convertCoreConfig(cfg, target); err != nil {
					t.Fatal(err)
				}
			}
			startCompatibilityCore(t, binary, cfg, port)
			u, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", port))
			tr := &http.Transport{Proxy: http.ProxyURL(u)}
			defer tr.CloseIdleConnections()
			client := &http.Client{Transport: tr, Timeout: 3 * time.Second}
			hits.Store(0)
			resp, err := client.Get(origin.URL)
			if resp != nil {
				resp.Body.Close()
			}
			if (hits.Load() > 0) != tc.allow || tc.allow && (err != nil || resp.StatusCode != 204) {
				t.Fatalf("allow=%v hits=%d err=%v", tc.allow, hits.Load(), err)
			}
		})
	}
}

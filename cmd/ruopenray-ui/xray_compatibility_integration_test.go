package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func startCompatibilityCore(t *testing.T, binary string, cfg map[string]any, port int) {
	t.Helper()
	dir := t.TempDir()
	version, err := exec.Command(binary, "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	if flatCoreVersion(string(version)) {
		if _, err := flattenOutbounds(cfg); err != nil {
			t.Fatal(err)
		}
	}
	body, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	output, err := exec.Command(binary, "run", "-test", "-config", path).CombinedOutput()
	if err != nil {
		t.Fatalf("config: %v %s", err, output)
	}
	log, err := os.Create(filepath.Join(dir, "xray.log"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })
	cmd := exec.Command(binary, "run", "-config", path)
	cmd.Stdout = log
	cmd.Stderr = log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	if err := waitTCPPort("127.0.0.1", port, 5000); err != nil {
		t.Fatal(err)
	}
}

func TestXrayCompatibilityCoreMigration(t *testing.T) {
	binary := os.Getenv("RUOPENRAY_TEST_XRAY")
	if binary == "" {
		t.Skip("set RUOPENRAY_TEST_XRAY")
	}
	version, err := exec.Command(binary, "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	s := reliabilityState(t)
	const legacy = `{"outbounds":[
 {"protocol":"vless","tag":"vl","settings":{"vnext":[{"address":"example.org","port":443,"users":[{"id":"00000000-0000-4000-8000-000000000001","encryption":"none"}]}]},"streamSettings":{"security":"tls"}},
 {"protocol":"vmess","tag":"vm","settings":{"vnext":[{"address":"example.org","port":443,"users":[{"id":"00000000-0000-4000-8000-000000000002","security":"auto"}]}]},"streamSettings":{"security":"tls"}},
 {"protocol":"trojan","tag":"tr","settings":{"servers":[{"address":"example.org","port":443,"password":"example"}]},"streamSettings":{"security":"tls"}},
 {"protocol":"shadowsocks","tag":"ss","settings":{"servers":[{"address":"example.org","port":443,"password":"example","method":"aes-128-gcm"}]}},
 {"protocol":"socks","tag":"sk","settings":{"servers":[{"address":"127.0.0.1","port":1080,"users":[{"user":"a","pass":"b"}]}]}},
 {"protocol":"http","tag":"ht","settings":{"servers":[{"address":"127.0.0.1","port":8080}]}}
 ]}`
	if err = os.WriteFile(s.cfg.ActiveConfig, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	var m coreConfigMigration
	defer m.cleanup()
	flat := flatCoreVersion(string(version))
	if err = s.prepareCoreMigration(&m, binary, formatForCore(string(version)), false); err != nil {
		t.Fatal(err)
	}
	if flat && m.count != 6 || !flat && m.count != 0 {
		t.Fatalf("migrated %d", m.count)
	}
	if err = m.apply(false); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command(binary, "run", "-test", "-config", s.cfg.ActiveConfig).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	if err = m.apply(true); err != nil {
		t.Fatal(err)
	}
	if original, err := os.ReadFile(s.cfg.ActiveConfig); err != nil || string(original) != legacy {
		t.Fatal("failed to restore the previous format")
	}
}

func TestXrayCompatibility(t *testing.T) {
	binary := os.Getenv("RUOPENRAY_TEST_XRAY")
	if binary == "" {
		t.Skip("set RUOPENRAY_TEST_XRAY")
	}
	version, err := exec.Command(binary, "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	modern := strings.Contains(string(version), "26.9.9") || strings.Contains(string(version), "26.10.21") || strings.Contains(string(version), "26.10.29") || strings.Contains(string(version), "26.10.31") || strings.Contains(string(version), "26.11.9") || strings.Contains(string(version), "26.12.22")
	if !modern && !strings.Contains(string(version), "26.3.27") {
		t.Skip("expectations pinned to 26.3.27, 26.9.9, 26.10.21, 26.10.29, 26.10.31, 26.11.9 and 26.12.22")
	}
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer origin.Close()
	originURL, _ := url.Parse(origin.URL)
	for _, scenario := range []string{"default-lan", "explicit-lan", "dns-sockopt", "dns-legacy", "dokodemo-forward"} {
		t.Run(scenario, func(t *testing.T) {
			port, err := freeLocalPort()
			if err != nil {
				t.Fatal(err)
			}
			freedom := map[string]any{"protocol": "freedom", "settings": map[string]any{}}
			if scenario != "default-lan" {
				freedom["settings"] = map[string]any{"finalRules": []any{map[string]any{"action": "allow", "ip": []string{"127.0.0.1/32"}}}}
			}
			inbound := map[string]any{"listen": "127.0.0.1", "port": port, "protocol": "http"}
			cfg := map[string]any{"inbounds": []any{inbound}, "outbounds": []any{freedom}, "log": map[string]any{"loglevel": "warning"}}
			freedom["tag"] = "direct"
			cfg["routing"] = map[string]any{"rules": []any{map[string]any{"type": "field", "network": "tcp,udp", "outboundTag": "direct", "ruleTag": "ruopenray-rule:compatibility-test"}}}
			requestURL := origin.URL
			if strings.HasPrefix(scenario, "dns-") {
				cfg["dns"] = map[string]any{"hosts": map[string]any{"compat.example.test": "127.0.0.1"}, "servers": []string{}, "queryStrategy": "UseIPv4"}
				if scenario == "dns-legacy" {
					freedom["settings"].(map[string]any)["domainStrategy"] = "UseIPv4"
				} else {
					freedom["streamSettings"] = map[string]any{"sockopt": map[string]any{"domainStrategy": "UseIPv4"}}
				}
				requestURL = "http://compat.example.test:" + originURL.Port()
			}
			proxy, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", port))
			transport := &http.Transport{Proxy: http.ProxyURL(proxy)}
			defer transport.CloseIdleConnections()
			if scenario == "dokodemo-forward" {
				inbound["protocol"] = "dokodemo-door"
				inbound["settings"] = map[string]any{"address": "127.0.0.1", "port": number(originURL.Port(), 0), "network": "tcp"}
				transport.Proxy = nil
				requestURL = proxy.String()
			}
			startCompatibilityCore(t, binary, cfg, port)
			client := &http.Client{Transport: transport, Timeout: 2 * time.Second}
			resp, err := client.Get(requestURL)
			ok := err == nil && resp.StatusCode == 204
			if resp != nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
			}
			want := true // HTTP and dokodemo-door are not subject to the remote-inbound private-IP default.
			if ok != want {
				t.Fatalf("connectivity = %v, want %v; err=%v", ok, want, err)
			}
		})
	}
	t.Run("server-mode-private-cidrs", func(t *testing.T) {
		dir := t.TempDir()
		cfg := map[string]any{
			"log": map[string]any{"loglevel": "warning"},
			"inbounds": []any{
				map[string]any{"tag": "socks-in", "listen": "127.0.0.1", "port": 19091, "protocol": "socks"},
			},
			"outbounds": []any{
				map[string]any{"tag": "direct", "protocol": "freedom", "settings": map[string]any{}},
				map[string]any{"tag": "out-amnezia", "protocol": "freedom", "settings": map[string]any{}, "streamSettings": map[string]any{"sockopt": map[string]any{"mark": 0x52000000, "domainStrategy": "UseIP"}}},
				map[string]any{"tag": serverModeBlockTag, "protocol": "blackhole", "settings": map[string]any{}},
			},
			"routing": map[string]any{
				"domainStrategy": "AsIs",
				"rules": []any{
					map[string]any{"type": "field", "inboundTag": []string{"socks-in"}, "ip": serverModePrivateNetworkCIDRs, "outboundTag": serverModeBlockTag},
					map[string]any{"type": "field", "inboundTag": []string{"socks-in"}, "outboundTag": "direct"},
				},
			},
		}
		body, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "server-mode-compat.json")
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}
		if output, err := exec.Command(binary, "run", "-test", "-config", path).CombinedOutput(); err != nil {
			t.Fatalf("server-mode private CIDRs / out-amnezia mark rejected by Xray: %v\n%s", err, output)
		}
	})
}

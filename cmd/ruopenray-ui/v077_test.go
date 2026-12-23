package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReleaseImportFragmentPreview(t *testing.T) {
	s := &serverState{coreVersionAt: time.Now(), coreVersionCache: map[string]any{"stdout": "Xray 26.12.22"}}
	w := httptest.NewRecorder()
	s.importPreview(w, httptest.NewRequest("POST", "/api/import/preview", strings.NewReader(`{"link":"vless://00000000-0000-4000-8000-000000000001@example.org:443?security=tls&fragment=120-220,0-8,tlshello#example"}`)))
	var result map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result["ok"] != true {
		t.Fatal(w.Body.String())
	}
	stream := mapValue(mapValue(result["outbound"])["streamSettings"])
	if mapValue(stream["sockopt"])["dialerProxy"] != nil || len(anySlice(mapValue(stream["finalmask"])["tcp"])) != 1 {
		t.Fatal(stream)
	}
}

func TestReleaseAccessBoundaries(t *testing.T) {
	s := &serverState{}
	s.cfg.DataDir = t.TempDir()
	path := s.amneziaClientConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	body := []byte("[Interface]\nPrivateKey = PRIVATE_MARKER\nAddress = 10.1.1.2/32\n[Peer]\nPublicKey = PUBLIC_MARKER\nPresharedKey = PSK_MARKER\nEndpoint = example.org:443\nAllowedIPs = 0.0.0.0/0\n")
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	status := s.amneziaClientConfigStatus(false)
	data, _ := json.Marshal(status)
	if status["exists"] != true || status["rawOptions"] != nil || bytes.Contains(data, []byte("_MARKER")) {
		t.Fatal("unfiltered client status")
	}
	if s.amneziaClientConfigStatus(true)["config"] != string(body) {
		t.Fatal("explicit admin edit unavailable")
	}
	raw := map[string]any{"app": map[string]any{"defaultPassword": true}, "b4": map[string]any{"running": true, "config": "MARKER"}, "links": "MARKER", "amnezia": status, "adguardHome": map[string]any{"password": "MARKER"}}
	summary := statusForAccess(raw, true)
	data, _ = json.Marshal(summary)
	if strings.Contains(string(data), "MARKER") || strings.Contains(string(data), "defaultPassword") || mapValue(summary["b4"])["running"] != true || mapValue(raw["b4"])["config"] != "MARKER" {
		t.Fatal("wrong summary or mutated cache")
	}
	if _, err := s.mcpRunTool("explain_route", map[string]any{"config": raw, "target": "example.org"}); err == nil {
		t.Fatal("accepted custom MCP config")
	}
}

func TestReleaseSubscriptionMigration(t *testing.T) {
	s := &serverState{}
	s.cfg.DataDir = t.TempDir()
	url := "https://example.org/path_MARKER?key=query_MARKER"
	path := s.subscriptionStorePath()
	raw := []byte(`{"pools":[{"url":"` + url + `","tag":"test","extra":9007199254740993}],"future":"keep"}`)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.migrateSubscriptionURLs(); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(path)
	if err != nil || bytes.Contains(first, []byte("MARKER")) || !bytes.Contains(first, []byte("9007199254740993")) || !bytes.Contains(first, []byte("keep")) {
		t.Fatal("invalid migration")
	}
	if err = s.migrateSubscriptionURLs(); err != nil {
		t.Fatal(err)
	}
	second, _ := os.ReadFile(path)
	if !bytes.Equal(first, second) {
		t.Fatal("unnecessary migration")
	}
	store := s.readSubscriptionStore()
	if len(store.Pools) != 1 || store.Pools[0].URL != url {
		t.Fatal("URL not recoverable")
	}
	if err := s.writeSubscriptionStoreRaw(store); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if bytes.Contains(data, []byte("MARKER")) || store.Pools[0].URL != url {
		t.Fatal("unsafe update")
	}
}

func TestReleaseLimits(t *testing.T) {
	for _, u := range []string{"http://192.168.10.2", "https://[fd00::1]/", "https://100.64.5.2/", "https://user@example.com/", "file:///tmp/test"} {
		if cleanMirrorPrefix(u) != "" {
			t.Errorf("accepted mirror %s", u)
		}
	}
	client, closeClient := newSafeExternalHTTPClient(time.Second, false, nil)
	defer closeClient()
	from, _ := http.NewRequest("GET", "https://example.org", nil)
	for _, u := range []string{"http://example.org", "https://10.1.1.1"} {
		to, _ := http.NewRequest("GET", u, nil)
		if client.CheckRedirect(to, []*http.Request{from}) == nil {
			t.Errorf("accepted redirect %s", u)
		}
	}
	s := &serverState{}
	req := httptest.NewRequest("POST", "/api/login", nil)
	for i := 0; i < 256; i++ {
		req.RemoteAddr = fmt.Sprintf("192.0.2.%d:8000", i)
		for j := 0; j < 5; j++ {
			if s.loginLimited(req, true, false) {
				t.Fatal("early lock")
			}
		}
		if !s.loginLimited(req, true, false) {
			t.Fatal("missing lock")
		}
	}
	req.RemoteAddr = "198.51.100.1:8000"
	if !s.loginLimited(req, true, false) || len(s.loginAttempts) != 256 {
		t.Fatal("capacity")
	}
	req.RemoteAddr = "192.0.2.0:9000"
	if !s.loginLimited(req, false, false) {
		t.Fatal("lock evicted")
	}
	var b commandOutput
	n, err := b.Write(make([]byte, commandOutputLimit+1))
	if n != commandOutputLimit+1 || err != nil || !b.overflow || len(b.data) != commandOutputLimit {
		t.Fatal("unbounded output")
	}
}

func TestReleaseGeoBudget(t *testing.T) {
	dir := t.TempDir()
	body, _, err := buildGeoSiteCategory("demo", []string{"domain:example.org"})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "geosite.dat")
	if err = os.WriteFile(path, geoProtoMessage(1, body), 0600); err != nil {
		t.Fatal(err)
	}
	b := explainBudget{dir: dir, remaining: 1024, items: 2, regex: 1, files: map[string]map[string][]byte{}, cache: map[string]geoCatalogReport{}}
	if r := b.lookup("geosite", "demo", ""); !r.OK || len(r.Items) != 1 {
		t.Fatal("category missing")
	}
	size := b.remaining
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if r := b.lookup("geosite", "demo", "geosite.dat"); !r.OK || size != b.remaining {
		t.Fatal("file read again")
	}
	b.lookup("geosite", "demo", "")
	if !b.limited {
		t.Fatal("unbounded category matches")
	}
	s := &serverState{}
	result := s.explainRouteConfig(map[string]any{"routing": map[string]any{"rules": make([]any, 4097)}}, routeExplainInput{})
	if result["ok"] != false {
		t.Fatal("unbounded rule list")
	}
}

func TestReleaseDHCPIsolation(t *testing.T) {
	for _, scenario := range []string{"pending", "before-commit", "after-commit", "restart", "success"} {
		t.Run(scenario, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "dhcp")
			write := func(name, value string) {
				if err := os.WriteFile(name, []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write(path, "original")
			restarts := 0
			run := func(_ time.Duration, cmd string, args ...string) map[string]any {
				result := map[string]any{"ok": true, "stdout": ""}
				switch {
				case cmd == "/etc/init.d/dnsmasq":
					restarts++
				case cmd != "uci":
					t.Fatal(cmd)
				case args[0] == "changes":
					if scenario == "pending" {
						result["stdout"] = "other edit"
					}
				case args[0] == "-c" && args[2] == "-t" && args[4] == "commit":
					write(filepath.Join(args[1], "dhcp"), "candidate")
					if scenario == "before-commit" {
						write(path, "other")
					}
				default:
					t.Fatal("unexpected global edit", args)
				}
				return result
			}
			tx, err := beginDHCPEdit(path, run)
			if scenario == "pending" {
				if err == nil {
					t.Fatal("ignored pending edit")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			step := tx.command([]string{"uci", "commit", "dhcp"})
			if (step["ok"] == true) == (scenario == "before-commit") {
				t.Fatal(step)
			}
			if scenario == "after-commit" {
				write(path, "other")
			}
			result := map[string]any{"ok": scenario == "success"}
			tx.finish(result)
			expected := map[string]string{"before-commit": "other", "after-commit": "other", "restart": "original", "success": "candidate"}[scenario]
			data, _ := os.ReadFile(path)
			if string(data) != expected || (restarts == 1) != (scenario == "restart") {
				t.Fatalf("got %s, restarts=%d", data, restarts)
			}
			if _, err = os.Stat(tx.dir); !os.IsNotExist(err) {
				t.Fatal("leftover transaction")
			}
		})
	}
}

func TestReleaseBatchDelta(t *testing.T) {
	before := []string{"/a.example/4#inet#ruopenray#proxy4", "/b.example/4#inet#ruopenray#proxy4"}
	after := []string{before[1], "/c.example/4#inet#ruopenray#proxy4"}
	body, err := dnsListDelta("nftset", before, after)
	if err != nil || strings.Count(body, "\n") != 2 || strings.Contains(body, "b.example") || !strings.Contains(body, "='"+after[1]+"'") {
		t.Fatal(body, err)
	}
	if _, err = dnsListDelta("address", nil, []string{"/invalid\nline/::"}); err == nil {
		t.Fatal("invalid entry")
	}
}

func TestReleaseAmneziaKeepsIPv6Policy(t *testing.T) {
	meta := parseFirewallStatusMeta("# ruopenray-meta ipv6Policy=block-lan-ipv6 blockQuic=true")
	p := amneziaFirewallPayloadFromStatus(meta)
	if p["ipv6Policy"] != "block-lan-ipv6" || p[firewallCompatibilityConfirmKey] != nil {
		t.Fatal(p)
	}
}
func TestReleasePortRollbackRespectsExternalConfig(t *testing.T) {
	s := &serverState{}
	dir := t.TempDir()
	s.cfg.ActiveConfig = filepath.Join(dir, "active.json")
	saved := filepath.Join(dir, "before.json")
	if err := os.WriteFile(saved, []byte("before"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, current := range []string{"external", "candidate"} {
		if err := os.WriteFile(s.cfg.ActiveConfig, []byte(current), 0600); err != nil {
			t.Fatal(err)
		}
		err := s.undoDNSPortChange(saved, []byte("candidate"))
		actual, _ := os.ReadFile(s.cfg.ActiveConfig)
		if current == "external" && (err == nil || string(actual) != "external") {
			t.Fatal("overwrote concurrent change")
		}
		if current == "candidate" && (err != nil || string(actual) != "before") {
			t.Fatal("failed to restore config")
		}
	}
}
func TestReleaseDHCPStopsOnFailedEdit(t *testing.T) {
	for failure := 0; failure < 5; failure++ {
		count := 0
		result := applyLANDNSUpstreamWith(map[string]any{"mode": "upstream", "upstream": "1.1.1.1"}, func(map[string]any) map[string]any { return map[string]any{"mode": "system"} }, func() map[string]any { return nil }, func() string { return "" }, func([]string) map[string]any {
			count++
			return map[string]any{"ok": count-1 != failure}
		})
		if result["ok"] != false || count != failure+1 {
			t.Fatalf("failure at %d, executed %d steps", failure, count)
		}
	}
}

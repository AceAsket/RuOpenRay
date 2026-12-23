package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	rfw "github.com/AceAsket/RuOpenRay/internal/firewall"
	rsubscription "github.com/AceAsket/RuOpenRay/internal/subscription"
)

func TestSecretBoxEncryptDecryptAndAtRestStorage(t *testing.T) {
	s := reliabilityState(t)

	enc, err := s.encryptSecret("super-secret-value")
	if err != nil {
		t.Fatalf("encryptSecret failed: %v", err)
	}
	if !strings.HasPrefix(enc, secretBoxPrefix) || strings.Contains(enc, "super-secret-value") {
		t.Fatalf("unexpected ciphertext: %q", enc)
	}
	plain, err := s.decryptSecret(enc)
	if err != nil || plain != "super-secret-value" {
		t.Fatalf("decryptSecret = (%q, %v), want super-secret-value", plain, err)
	}
	// Legacy plaintext passthrough.
	legacy, err := s.decryptSecret("legacy-plain-password")
	if err != nil || legacy != "legacy-plain-password" {
		t.Fatalf("legacy plaintext passthrough failed: (%q, %v)", legacy, err)
	}

	// AdGuard password must be encrypted on disk and decrypted on load.
	if err := s.saveAdGuardSettings(adGuardSettings{
		Enabled:  true,
		URL:      "http://127.0.0.1:3001",
		Username: "admin",
		Password: "adguard-secret-pass",
	}); err != nil {
		t.Fatalf("saveAdGuardSettings: %v", err)
	}
	rawAG, err := os.ReadFile(s.adGuardSettingsPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawAG), "adguard-secret-pass") || !strings.Contains(string(rawAG), secretBoxPrefix) {
		t.Fatalf("adguard.json stored plaintext password: %s", string(rawAG))
	}
	loadedAG, err := s.loadAdGuardSettings()
	if err != nil || loadedAG.Password != "adguard-secret-pass" {
		t.Fatalf("loadAdGuardSettings = (%+v, %v)", loadedAG, err)
	}

	// Subscription URL with Basic Auth credentials must be encrypted on disk.
	subStore := rsubscription.Store{
		Pools: []rsubscription.Pool{
			{
				Tag: "proxy",
				URL: "https://user:sub-pass-123@example.com/sub.txt",
				Candidates: []map[string]any{
					{"tag": "node-1", "protocol": "vless"},
				},
			},
		},
	}
	if err := s.writeSubscriptionStoreRaw(subStore); err != nil {
		t.Fatalf("writeSubscriptionStoreRaw: %v", err)
	}
	rawSub, err := os.ReadFile(s.subscriptionStorePath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawSub), "sub-pass-123") || !strings.Contains(string(rawSub), secretBoxPrefix) {
		t.Fatalf("subscriptions.json stored plaintext basic auth URL: %s", string(rawSub))
	}
	loadedSub := s.readSubscriptionStore()
	if len(loadedSub.Pools) != 1 || loadedSub.Pools[0].URL != "https://user:sub-pass-123@example.com/sub.txt" {
		t.Fatalf("readSubscriptionStore did not decrypt URL: %+v", loadedSub.Pools)
	}
}

func TestAuditLogActiveSessionsAndDefaultPasswordDetection(t *testing.T) {
	s := reliabilityState(t)
	s.cfg.Password = "admin"
	if !s.isDefaultPassword() {
		t.Fatal("plaintext admin should be detected as default password")
	}
	hashedDefault, err := hashPanelPassword("admin")
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Password = hashedDefault
	if !s.isDefaultPassword() {
		t.Fatal("hashed admin should be detected as default password")
	}
	hashedCustom, err := hashPanelPassword("StrongPass!2026")
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Password = hashedCustom
	if s.isDefaultPassword() {
		t.Fatal("custom password should not be flagged as default")
	}

	s.addSessionMeta("tok-current", "192.168.1.10", "Mozilla/5.0 Test", false)
	s.addSessionMeta("tok-other", "192.168.1.20", "OtherBrowser", false)

	listReq := httptest.NewRequest(http.MethodGet, "/api/auth/sessions", nil)
	listReq.Header.Set("Authorization", "Bearer tok-current")
	listRec := httptest.NewRecorder()
	s.handleAPI(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/auth/sessions failed: %d %s", listRec.Code, listRec.Body.String())
	}
	if strings.Contains(listRec.Body.String(), "tok-current") || strings.Contains(listRec.Body.String(), "tok-other") {
		t.Fatalf("sessions endpoint leaked raw tokens: %s", listRec.Body.String())
	}
	var listBody struct {
		OK       bool             `json:"ok"`
		Sessions []map[string]any `json:"sessions"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listBody); err != nil || len(listBody.Sessions) != 2 {
		t.Fatalf("expected 2 sessions, got %+v err=%v", listBody, err)
	}

	// Revoke all except current.
	revReq := httptest.NewRequest(http.MethodPost, "/api/auth/sessions/revoke-all", strings.NewReader(`{"keepCurrent":true}`))
	revReq.Header.Set("Authorization", "Bearer tok-current")
	revReq.Header.Set("Content-Type", "application/json")
	revRec := httptest.NewRecorder()
	s.handleAPI(revRec, revReq)
	if revRec.Code != http.StatusOK {
		t.Fatalf("revoke-all keepCurrent failed: %d %s", revRec.Code, revRec.Body.String())
	}
	if !s.hasSession("tok-current") || s.hasSession("tok-other") {
		t.Fatal("keepCurrent revoke should preserve current session and revoke other session")
	}

	// Audit log must record the revoke action.
	auditReq := httptest.NewRequest(http.MethodGet, "/api/audit-log?limit=10", nil)
	auditReq.Header.Set("Authorization", "Bearer tok-current")
	auditRec := httptest.NewRecorder()
	s.handleAPI(auditRec, auditReq)
	if auditRec.Code != http.StatusOK || !strings.Contains(auditRec.Body.String(), "sessions-revoke-all") {
		t.Fatalf("audit log missing sessions-revoke-all: %d %s", auditRec.Code, auditRec.Body.String())
	}

	// Ring cap check.
	for i := 0; i < maxAuditEntries+25; i++ {
		s.recordAudit(nil, "bulk-op", true, "")
	}
	entries := s.readAuditLog()
	if len(entries) != maxAuditEntries {
		t.Fatalf("audit ring cap = %d, want %d", len(entries), maxAuditEntries)
	}
}

func TestPortableBundleExportRedactPreviewAndRestore(t *testing.T) {
	s := reliabilityState(t)
	s.addSession("admin-tok")
	proxy := map[string]any{
		"tag": "proxy", "protocol": "trojan",
		"settings": map[string]any{"servers": []any{
			map[string]any{"address": "example.net", "port": 443, "password": "fixture-vpn-password"},
		}},
	}
	cfg := map[string]any{"outbounds": []any{proxy}}
	if err := s.writeActiveConfigRaw(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := s.saveProfileConfig("export-test", cfg); err != nil {
		t.Fatal(err)
	}
	if err := s.saveAdGuardSettings(adGuardSettings{
		Enabled:  false,
		URL:      "http://127.0.0.1:3001",
		Username: "aguser",
		Password: "ag-secret-password",
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.saveB4Settings(b4Settings{
		DirectEnabled: false,
		URL:           "http://127.0.0.1:7000",
		Username:      "b4user",
		Password:      "b4-secret-password",
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.saveNotifySettings(notifySettings{
		Enabled:          true,
		Provider:         "telegram",
		TelegramBotToken: "123456:telegram-secret",
		TelegramChatID:   "-100999",
		Events:           notifyEvents{Failover: true},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.writeSubscriptionStoreRaw(rsubscription.Store{
		Pools: []rsubscription.Pool{
			{Tag: "proxy", URL: "https://subuser:subpass@sub.example/fixture-subscription-token", Candidates: []map[string]any{proxy}, MissingCandidate: proxy},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Default export (includeSecrets=0) must redact secrets.
	expReq := httptest.NewRequest(http.MethodGet, "/api/backup/portable", nil)
	expReq.Header.Set("Authorization", "Bearer admin-tok")
	expRec := httptest.NewRecorder()
	s.handleAPI(expRec, expReq)
	if expRec.Code != http.StatusOK {
		t.Fatalf("portable export failed: %d %s", expRec.Code, expRec.Body.String())
	}
	redactedJSON := expRec.Body.String()
	for _, secret := range []string{"ag-secret-password", "b4-secret-password", "123456:telegram-secret", "subpass", "fixture-vpn-password", "fixture-subscription-token"} {
		if strings.Contains(redactedJSON, secret) {
			t.Fatalf("redacted portable bundle leaked secret %q", secret)
		}
	}

	// Preview must validate format & config without mutating disk.
	var parsedBundle map[string]any
	if err := json.Unmarshal(expRec.Body.Bytes(), &parsedBundle); err != nil {
		t.Fatal(err)
	}
	for _, section := range []string{"config", "profiles", "subscriptions"} {
		if _, ok := parsedBundle[section]; ok {
			t.Fatalf("redacted export includes credential-bearing section %q", section)
		}
	}
	full, err := s.exportPortableBundle(true)
	if err != nil || len(full.Config) == 0 || full.Profiles["export-test"] == nil || full.Subscriptions == nil || len(full.Subscriptions.Pools) != 1 {
		t.Fatalf("full export should include VPN config, profiles and subscriptions, err=%v", err)
	}
	previewPayload, _ := json.Marshal(map[string]any{"bundle": parsedBundle})
	prevReq := httptest.NewRequest(http.MethodPost, "/api/backup/portable/preview", bytes.NewReader(previewPayload))
	prevReq.Header.Set("Authorization", "Bearer admin-tok")
	prevReq.Header.Set("Content-Type", "application/json")
	prevRec := httptest.NewRecorder()
	s.handleAPI(prevRec, prevReq)
	if prevRec.Code != http.StatusOK {
		t.Fatalf("portable preview failed: %d %s", prevRec.Code, prevRec.Body.String())
	}
	var prevRes map[string]any
	_ = json.Unmarshal(prevRec.Body.Bytes(), &prevRes)
	if prevRes["ok"] != true || prevRes["configValid"] != true {
		t.Fatalf("unexpected preview response: %+v", prevRes)
	}

	// Restore redacted bundle must preserve existing local secrets.
	restorePayload, _ := json.Marshal(map[string]any{
		"bundle":     parsedBundle,
		"components": []string{"adguard", "b4", "notifications", "subscriptions", "failover", "config"},
		"restart":    false,
	})
	restReq := httptest.NewRequest(http.MethodPost, "/api/backup/portable/restore", bytes.NewReader(restorePayload))
	restReq.Header.Set("Authorization", "Bearer admin-tok")
	restReq.Header.Set("Content-Type", "application/json")
	restRec := httptest.NewRecorder()
	s.handleAPI(restRec, restReq)
	if restRec.Code != http.StatusOK {
		t.Fatalf("portable restore failed: %d %s", restRec.Code, restRec.Body.String())
	}
	var restRes map[string]any
	_ = json.Unmarshal(restRec.Body.Bytes(), &restRes)
	if restRes["ok"] != true {
		t.Fatalf("portable restore not ok: %+v", restRes)
	}
	agAfter, _ := s.loadAdGuardSettings()
	if agAfter.Password != "ag-secret-password" {
		t.Fatalf("adguard password was lost during redacted restore: %q", agAfter.Password)
	}
	b4After, _ := s.loadB4Settings()
	if b4After.Password != "b4-secret-password" {
		t.Fatalf("b4 password was lost during redacted restore: %q", b4After.Password)
	}
	ntAfter := s.loadNotifySettings()
	if ntAfter.TelegramBotToken != "123456:telegram-secret" {
		t.Fatalf("telegram token was lost during redacted restore: %q", ntAfter.TelegramBotToken)
	}
	subAfter := s.readSubscriptionStore()
	if len(subAfter.Pools) != 1 || subAfter.Pools[0].URL != "https://subuser:subpass@sub.example/fixture-subscription-token" {
		t.Fatalf("subscription credentials were lost during redacted restore: %+v", subAfter.Pools)
	}
	if active, _ := s.readActiveConfig(); activeOutboundByTag(asArray(active["outbounds"]), "proxy") == nil {
		t.Fatal("redacted restore replaced the active VPN configuration")
	}
}

func TestNotificationsEncryptionDeliveryAndDedup(t *testing.T) {
	origLoopback := allowLoopbackExternalHTTP
	allowLoopbackExternalHTTP = true
	defer func() { allowLoopbackExternalHTTP = origLoopback }()

	var hits int32
	var gotAuth string
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		gotAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	s := reliabilityState(t)
	s.addSession("admin-tok")

	saveBody, _ := json.Marshal(map[string]any{
		"enabled":      true,
		"provider":     "webhook",
		"webhookUrl":   srv.URL + "/hook",
		"webhookToken": "hook-secret-xyz",
		"events": map[string]any{
			"failover": true,
			"degraded": true,
		},
	})
	saveReq := httptest.NewRequest(http.MethodPost, "/api/settings/notifications", bytes.NewReader(saveBody))
	saveReq.Header.Set("Authorization", "Bearer admin-tok")
	saveReq.Header.Set("Content-Type", "application/json")
	saveRec := httptest.NewRecorder()
	s.handleAPI(saveRec, saveReq)
	if saveRec.Code != http.StatusOK {
		t.Fatalf("save notifications failed: %d %s", saveRec.Code, saveRec.Body.String())
	}
	if strings.Contains(saveRec.Body.String(), "hook-secret-xyz") {
		t.Fatalf("POST /api/settings/notifications leaked token: %s", saveRec.Body.String())
	}

	rawFile, err := os.ReadFile(s.notifySettingsPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawFile), "hook-secret-xyz") || !strings.Contains(string(rawFile), secretBoxPrefix) {
		t.Fatalf("notifications.json did not encrypt webhookToken: %s", string(rawFile))
	}

	// Test notification delivery.
	testReq := httptest.NewRequest(http.MethodPost, "/api/settings/notifications/test", strings.NewReader(`{}`))
	testReq.Header.Set("Authorization", "Bearer admin-tok")
	testReq.Header.Set("Content-Type", "application/json")
	testRec := httptest.NewRecorder()
	s.handleAPI(testRec, testReq)
	if testRec.Code != http.StatusOK || atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("test notification failed: code=%d hits=%d body=%s", testRec.Code, hits, testRec.Body.String())
	}
	if gotAuth != "Bearer hook-secret-xyz" || !strings.Contains(gotBody, `"event":"test"`) {
		t.Fatalf("unexpected webhook delivery: auth=%q body=%q", gotAuth, gotBody)
	}

	// Dedup check on same event key within cooldown.
	r1 := s.sendNotification("failover", "Title", "First failover")
	r2 := s.sendNotification("failover", "Title", "Duplicate failover")
	if r1["ok"] != true || r2["throttled"] != true || atomic.LoadInt32(&hits) != 2 {
		t.Fatalf("dedup failed: r1=%+v r2=%+v hits=%d", r1, r2, hits)
	}
}

func TestFailoverWatchdogHysteresisSwitchAndCooldown(t *testing.T) {
	s := reliabilityState(t)
	if err := s.writeActiveConfigRaw(map[string]any{
		"outbounds": []any{
			map[string]any{"tag": "proxy", "protocol": "vless", "settings": map[string]any{"vnext": []any{map[string]any{"address": "198.51.100.1", "port": 443}}}},
			map[string]any{"tag": "direct", "protocol": "freedom"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.writeSubscriptionStoreRaw(rsubscription.Store{
		Pools: []rsubscription.Pool{
			{
				Tag:    "proxy",
				URL:    "https://example.com/sub",
				Active: 0,
				Candidates: []map[string]any{
					{"tag": "node-a", "protocol": "vless", "settings": map[string]any{"vnext": []any{map[string]any{"address": "198.51.100.1", "port": 443}}}},
					{"tag": "node-b", "protocol": "vless", "settings": map[string]any{"vnext": []any{map[string]any{"address": "198.51.100.2", "port": 443}}}},
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.saveFailoverSettings(failoverSettings{
		Enabled:       true,
		IntervalSec:   30,
		FailThreshold: 2,
		CooldownSec:   300,
		TargetTag:     "proxy",
	}); err != nil {
		t.Fatal(err)
	}

	probe := func(_ context.Context, index int, _ map[string]any, _ []any, _ subscriptionCandidateCheckOptions) map[string]any {
		if index == 1 {
			unlock, err := s.beginMutation()
			if err != nil {
				t.Fatal(err)
			}
			defer unlock()
			live := s.readSubscriptionStore()
			live.Pools = append(live.Pools, rsubscription.Pool{Tag: "added-during-probe", URL: "https://example.net/sub"})
			if err := s.writeSubscriptionStoreRaw(live); err != nil {
				t.Fatal(err)
			}
			return map[string]any{"ok": true, "latencyMs": 42}
		}
		return map[string]any{"ok": false, "error": "timeout"}
	}

	// First failure: below threshold (2), must not switch yet.
	res1 := s.runFailoverTick(context.Background(), probe, false)
	if res1["switched"] == true || res1["consecutiveFails"] != 1 {
		t.Fatalf("tick 1 should not switch yet: %+v", res1)
	}

	// Second consecutive failure: reaches threshold -> switches to candidate 1.
	res2 := s.runFailoverTick(context.Background(), probe, false)
	if res2["switched"] != true || res2["to"] != 1 {
		t.Fatalf("tick 2 should switch to candidate 1: %+v", res2)
	}
	storeAfter := s.readSubscriptionStore()
	if storeAfter.Pools[0].Active != 1 {
		t.Fatalf("pool active = %d, want 1", storeAfter.Pools[0].Active)
	}
	if rsubscription.FindPoolIndex(storeAfter, "added-during-probe") < 0 {
		t.Fatal("failover discarded a subscription saved during the probe")
	}
	rt := s.failoverRuntimeSnapshot()
	if rt["switchesTotal"] != uint64(1) {
		t.Fatalf("switchesTotal = %v, want 1", rt["switchesTotal"])
	}

	// Now suppose candidate 1 also fails during cooldown -> must respect cooldown and not switch back.
	allFailProbe := func(_ context.Context, _ int, _ map[string]any, _ []any, _ subscriptionCandidateCheckOptions) map[string]any {
		return map[string]any{"ok": false, "error": "down"}
	}
	_ = s.runFailoverTick(context.Background(), allFailProbe, false)
	resCooldown := s.runFailoverTick(context.Background(), allFailProbe, false)
	if resCooldown["cooldown"] != true || resCooldown["switched"] == true {
		t.Fatalf("expected cooldown guard, got %+v", resCooldown)
	}
}

func TestIPv6LeakGuardAndResourceConcurrencyProfile(t *testing.T) {
	if !isGlobalUnicastIPv6(net.ParseIP("2001:db8::1")) {
		t.Fatal("2001:db8::1 should be detected as global unicast IPv6")
	}
	if isGlobalUnicastIPv6(net.ParseIP("fd12:3456::1")) {
		t.Fatal("ULA fd12:: should not be treated as global IPv6")
	}
	if isGlobalUnicastIPv6(net.ParseIP("fe80::1")) {
		t.Fatal("link-local fe80:: should not be treated as global IPv6")
	}
	if isGlobalUnicastIPv6(net.ParseIP("192.168.1.1")) {
		t.Fatal("IPv4 should not be treated as global IPv6")
	}

	risk := buildIPv6LeakStatus([]string{"2001:db8::1"}, true, true, "table inet ruopenray { chain prerouting {} }")
	if risk["leakRisk"] != true {
		t.Fatalf("expected leakRisk=true, got %+v", risk)
	}

	nftBody, meta := rfw.NativeNft(map[string]any{
		"routerMode": "tproxy",
		"ipv6Policy": "block-lan-ipv6",
	})
	if meta["ipv6Policy"] != "block-lan-ipv6" || !strings.Contains(nftBody, "RuOpenRay IPv6 Leak Guard") {
		t.Fatalf("expected IPv6 leak guard chain in nft output:\n%s", nftBody)
	}
	if err := validateFirewallTable(nftBody); err != nil {
		t.Fatalf("validateFirewallTable rejected IPv6 guard nftables: %v\n%s", err, nftBody)
	}
	guarded := buildIPv6LeakStatus([]string{"2001:db8::1"}, true, true, nftBody)
	if guarded["leakRisk"] != false || guarded["lanIpv6Blocked"] != true {
		t.Fatalf("expected leakRisk=false with IPv6 guard active, got %+v", guarded)
	}

	if got := recommendedCheckConcurrencyFor(128<<20, 2); got != 1 {
		t.Fatalf("128 MiB router concurrency = %d, want 1", got)
	}
	if got := recommendedCheckConcurrencyFor(256<<20, 4); got != 2 {
		t.Fatalf("256 MiB router concurrency = %d, want 2", got)
	}
	if got := recommendedCheckConcurrencyFor(1024<<20, 8); got != 4 {
		t.Fatalf("1024 MiB 8-core concurrency = %d, want 4", got)
	}
}

func TestFirewallNftablesSyntaxWithNft(t *testing.T) {
	if runtime.GOOS != "linux" || os.Getenv("RUOPENRAY_CHECK_NFT") != "1" {
		t.Skip("set RUOPENRAY_CHECK_NFT=1 on Linux with nftables installed to run live nft syntax validation")
	}
	cases := []struct {
		name    string
		payload map[string]any
	}{
		{
			name:    "kill-switch-dual-stack",
			payload: map[string]any{"routerMode": "tproxy", "killSwitch": true, "killSwitchDomains": []string{"example.org"}, "killSwitchDomainMode": "nftset", "serviceBypass": []string{"tcp/8080"}, "p2pUdpBypass": []string{"192.0.2.18"}, "directIps": []string{"10.0.0.1/32", "10.0.0.0/8"}},
		}, {
			name: "tproxy-default",
			payload: map[string]any{
				"routerMode":   "tproxy",
				"bypassMode":   "bypass",
				"directIps":    []string{"1.1.1.1", "8.8.8.0/24"},
				"blockQuic":    true,
				"dnsIntercept": true,
			},
		},
		{
			name: "redirect-killswitch-ipv6guard",
			payload: map[string]any{
				"routerMode":    "redirect",
				"bypassMode":    "redirect",
				"proxyIps":      []string{"93.184.216.34"},
				"killSwitch":    true,
				"killSwitchIps": []string{"198.51.100.0/24"},
				"ipv6Policy":    "block-lan-ipv6",
			},
		},
	}
	dir := t.TempDir()
	for _, tc := range cases {
		body, _ := rfw.NativeNft(tc.payload)
		if err := validateFirewallTable(body); err != nil {
			t.Fatalf("%s failed validateFirewallTable: %v", tc.name, err)
		}
		path := filepath.Join(dir, tc.name+".nft")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("nft", "-c", "-f", path)
		if os.Geteuid() != 0 {
			cmd = exec.Command("sudo", "-n", "nft", "-c", "-f", path)
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("nft -c -f failed for %s: %v\noutput: %s\nbody:\n%s", tc.name, err, string(out), body)
		}
	}

	b4Cfg := b4APISummarizeConfig(map[string]any{})
	for _, tc := range []struct {
		name         string
		unlimitedUDP bool
	}{
		{"b4-direct-limited", false},
		{"b4-direct-unlimited-udp", true},
	} {
		body, err := b4DirectRulesWithOptions(b4Cfg, tc.unlimitedUDP)
		if err != nil {
			t.Fatalf("%s build error: %v", tc.name, err)
		}
		path := filepath.Join(dir, tc.name+".nft")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("nft", "-c", "-f", path)
		if os.Geteuid() != 0 {
			cmd = exec.Command("sudo", "-n", "nft", "-c", "-f", path)
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("nft -c -f failed for %s: %v\noutput: %s\nbody:\n%s", tc.name, err, string(out), body)
		}
	}
}

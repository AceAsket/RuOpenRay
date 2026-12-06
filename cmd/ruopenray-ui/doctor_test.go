package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoctorChecksAndSupportSummaryRedaction(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	rawCfg := `{
		"outbounds": [
			{"tag": "proxy-de", "protocol": "vless", "settings": {"vnext": [{"address": "secret.example.com", "port": 443, "users": [{"id": "11111111-2222-3333-4444-555555555555"}]}]}},
			{"tag": "out-amnezia", "protocol": "freedom", "streamSettings": {"sockopt": {"mark": 20992}}},
			{"tag": "out-warp", "protocol": "wireguard", "settings": {"secretKey": "SUPER_SECRET_WG_KEY", "peers": [{"publicKey": "PEER_KEY"}]}}
		],
		"dns": {"servers": ["1.1.1.1"]},
		"routing": {"rules": [{"outboundTag": "proxy-de"}]}
	}`
	if err := os.WriteFile(cfgPath, []byte(rawCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &serverState{cfg: appConfig{
		DataDir:      dir,
		ActiveConfig: cfgPath,
		BackupDir:    filepath.Join(dir, "backups"),
		GeoDir:       filepath.Join(dir, "geo"),
		ServiceName:  "xray",
	}}
	_ = s.saveWarpAccount(&WarpAccount{
		PrivateKey:    "WARP_PRIV_SECRET_XYZ",
		PublicKey:     "WARP_PUB_ABC",
		PeerPublicKey: "WARP_PEER_DEF",
		AddressV4:     "172.16.0.2",
		Endpoint:      "engage.cloudflareclient.com:2408",
	})

	doc := s.runDoctorChecks()
	if doc["ok"] != true {
		t.Fatalf("expected doctor ok=true, got %+v", doc)
	}
	checks, _ := doc["checks"].([]doctorCheck)
	if len(checks) < 8 {
		t.Fatalf("expected at least 8 doctor checks, got %d", len(checks))
	}
	foundAwgWarn := false
	for _, c := range checks {
		if c.ID == "amnezia-mark" && c.Status == "warn" {
			foundAwgWarn = true
		}
	}
	if !foundAwgWarn {
		t.Fatalf("expected doctor to flag legacy out-amnezia mark 20992, checks=%+v", checks)
	}

	summary := s.supportSummaryPayload()
	body, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, secret := range []string{"WARP_PRIV_SECRET_XYZ", "WARP_PUB_ABC", "SUPER_SECRET_WG_KEY", "secret.example.com", "11111111-2222-3333-4444-555555555555"} {
		if strings.Contains(text, secret) {
			t.Fatalf("supportSummaryPayload leaked secret %q", secret)
		}
	}

	wgRedacted := redactSupportText("  private key: ABCDEF123456\n  preshared key: XYZ987654\n")
	if strings.Contains(wgRedacted, "ABCDEF123456") || strings.Contains(wgRedacted, "XYZ987654") {
		t.Fatalf("redactSupportText failed to mask wg show keys: %q", wgRedacted)
	}
	agRedacted := redactSupportText("[/vpn1.example.com/vpn2.example.com/]https://8.8.8.8/dns-query")
	if strings.Contains(agRedacted, "vpn1.example.com") || !strings.Contains(agRedacted, "[/[masked-domains]/]https://8.8.8.8/dns-query") {
		t.Fatalf("redactSupportText failed to mask AdGuard upstream domains: %q", agRedacted)
	}
}

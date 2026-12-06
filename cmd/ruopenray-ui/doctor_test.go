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

func TestSupportSummaryExcludesPrivateGeoUrlsAndRedactsStringSlices(t *testing.T) {
	dir := t.TempDir()
	geoDir := filepath.Join(dir, "geo")
	if err := os.MkdirAll(geoDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(geoDir, "geoip.dat"), []byte("geoip-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(geoDir, "geosite.dat"), []byte("geosite-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Private custom geo source and preset override with path & query-string markers
	customSources := `[{"id":"priv","name":"Private Geo","kind":"geosite","target":"custom.dat","url":"https://private.geo.example/PATH_MARKER_CUSTOM/geosite.dat?token=QS_MARKER_CUSTOM"}]`
	if err := os.WriteFile(filepath.Join(dir, "geo-sources.json"), []byte(customSources), 0o600); err != nil {
		t.Fatal(err)
	}
	presetOverrides := `{"nidelon":{"geoipUrl":"https://private.geo.example/PATH_MARKER_GEOIP/geoip.dat?key=QS_MARKER_GEOIP","geositeUrl":"https://private.geo.example/PATH_MARKER_GEOSITE/geosite.dat?key=QS_MARKER_GEOSITE"}}`
	if err := os.WriteFile(filepath.Join(dir, "geo-preset-overrides.json"), []byte(presetOverrides), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"outbounds":[{"tag":"direct","protocol":"freedom"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &serverState{cfg: appConfig{DataDir: dir, ActiveConfig: cfgPath, GeoDir: geoDir, BackupDir: filepath.Join(dir, "backups"), ServiceName: "xray"}}

	summary := s.supportSummaryPayload()
	body, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, marker := range []string{"PATH_MARKER_CUSTOM", "QS_MARKER_CUSTOM", "PATH_MARKER_GEOIP", "QS_MARKER_GEOIP", "PATH_MARKER_GEOSITE", "QS_MARKER_GEOSITE"} {
		if strings.Contains(text, marker) {
			t.Fatalf("supportSummaryPayload leaked private geo URL marker %q in %s", marker, text)
		}
	}
	if !strings.Contains(text, `"geoip.dat"`) || !strings.Contains(text, `"geosite.dat"`) {
		t.Fatalf("supportSummaryPayload should retain safe geo file metadata: %s", text)
	}

	// Regression #3: real Go []string inside lanDns.adguardHome.upstreams must be redacted
	lanDNS := map[string]any{
		"adguardHome": map[string]any{
			"upstreams": []string{
				"[/private.example/internal.corp/]https://8.8.8.8/dns-query",
				"https://1.1.1.1/dns-query",
			},
		},
	}
	redacted := redactDiagnosticAny(lanDNS, nil, "", "")
	redactedJSON, err := json.Marshal(redacted)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(redactedJSON), "private.example") || strings.Contains(string(redactedJSON), "internal.corp") {
		t.Fatalf("redactDiagnosticAny failed to redact []string upstreams: %s", string(redactedJSON))
	}
	if !strings.Contains(string(redactedJSON), "[/[masked-domains]/]https://8.8.8.8/dns-query") {
		t.Fatalf("expected masked AdGuard upstream placeholder, got %s", string(redactedJSON))
	}
}

func TestDoctorPlainTcpDnsAndGeoDatabasesAndStorage(t *testing.T) {
	findCheck := func(doc map[string]any, id string) doctorCheck {
		checks, _ := doc["checks"].([]doctorCheck)
		for _, c := range checks {
			if c.ID == id {
				return c
			}
		}
		t.Fatalf("doctor check %q not found", id)
		return doctorCheck{}
	}

	// Regression #5: plain tcp:// DNS must NOT be marked encrypted; DoH https:// must be ok
	dir := t.TempDir()
	geoDir := filepath.Join(dir, "geo")
	_ = os.MkdirAll(geoDir, 0o700)
	_ = os.WriteFile(filepath.Join(geoDir, "geoip.dat"), []byte("1234"), 0o600)
	_ = os.WriteFile(filepath.Join(geoDir, "geosite.dat"), []byte("5678"), 0o600)
	cfgPath := filepath.Join(dir, "config.json")
	_ = os.WriteFile(cfgPath, []byte(`{"outbounds":[{"tag":"p","protocol":"vless"}],"dns":{"servers":["tcp://192.0.2.1:53"]}}`), 0o600)
	s := &serverState{cfg: appConfig{DataDir: dir, ActiveConfig: cfgPath, GeoDir: geoDir, BackupDir: filepath.Join(dir, "backups"), ServiceName: "xray"}}

	docTCP := s.runDoctorChecks()
	dnsTCP := findCheck(docTCP, "dns-health")
	if dnsTCP.Status != "warn" || !strings.Contains(dnsTCP.Detail, "TCP") {
		t.Fatalf("expected warn mentioning TCP for plain tcp:// DNS, got %+v", dnsTCP)
	}
	// Regression #6 (both files installed -> ok)
	geoBoth := findCheck(docTCP, "geo-databases")
	if geoBoth.Status != "ok" {
		t.Fatalf("expected geo-databases ok when both files exist, got %+v", geoBoth)
	}

	// DoH https:// -> ok, and removing geosite.dat -> warn
	_ = os.WriteFile(cfgPath, []byte(`{"outbounds":[{"tag":"p","protocol":"vless"}],"dns":{"servers":["https://1.1.1.1/dns-query"]}}`), 0o600)
	_ = os.Remove(filepath.Join(geoDir, "geosite.dat"))
	docDoH := s.runDoctorChecks()
	dnsDoH := findCheck(docDoH, "dns-health")
	if dnsDoH.Status != "ok" {
		t.Fatalf("expected dns-health ok for DoH, got %+v", dnsDoH)
	}
	geoMissing := findCheck(docDoH, "geo-databases")
	if geoMissing.Status != "warn" {
		t.Fatalf("expected geo-databases warn when geosite.dat missing, got %+v", geoMissing)
	}

	// Regression #7: storage check reads disk.free and distinguishes 4 MiB, 0 B, sufficient, unavailable
	if c := doctorStorageCheck(map[string]any{"disk": map[string]any{"ok": true, "free": int64(4 * 1024 * 1024)}}); c.Status != "warn" {
		t.Fatalf("4 MiB should warn, got %+v", c)
	}
	if c := doctorStorageCheck(map[string]any{"disk": map[string]any{"ok": true, "free": int64(0)}}); c.Status != "fail" {
		t.Fatalf("0 bytes should fail, got %+v", c)
	}
	if c := doctorStorageCheck(map[string]any{"disk": map[string]any{"ok": true, "free": int64(64 * 1024 * 1024)}}); c.Status != "ok" {
		t.Fatalf("64 MiB should be ok, got %+v", c)
	}
	if c := doctorStorageCheck(map[string]any{"disk": map[string]any{"ok": false, "error": "df failed"}}); c.Status != "warn" || !strings.Contains(c.Detail, "Не удалось") {
		t.Fatalf("unavailable disk metric should warn clearly, got %+v", c)
	}
}

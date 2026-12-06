package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

func TestDoctorMixedDnsAndSupportSummaryWarpAllowlist(t *testing.T) {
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

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	s := &serverState{cfg: appConfig{
		DataDir:      dir,
		ActiveConfig: cfgPath,
		GeoDir:       filepath.Join(dir, "geo"),
		BackupDir:    filepath.Join(dir, "backups"),
		ServiceName:  "xray",
	}}

	// Regression 0.7.5-r2 #3: (a) DoH only -> ok
	_ = os.WriteFile(cfgPath, []byte(`{"outbounds":[{"tag":"p","protocol":"vless"}],"dns":{"servers":["https://1.1.1.1/dns-query"]}}`), 0o600)
	dnsOnlyDoH := findCheck(s.runDoctorChecks(), "dns-health")
	if dnsOnlyDoH.Status != "ok" {
		t.Fatalf("expected ok for DoH-only DNS, got %+v", dnsOnlyDoH)
	}

	// (b) plain TCP only -> warn
	_ = os.WriteFile(cfgPath, []byte(`{"outbounds":[{"tag":"p","protocol":"vless"}],"dns":{"servers":["tcp://192.0.2.1:53"]}}`), 0o600)
	dnsOnlyTCP := findCheck(s.runDoctorChecks(), "dns-health")
	if dnsOnlyTCP.Status != "warn" || !strings.Contains(dnsOnlyTCP.Detail, "TCP") {
		t.Fatalf("expected warn for plain TCP-only DNS, got %+v", dnsOnlyTCP)
	}

	// (c) mixed: plain TCP for example.org + DoH for others -> warn about mixed unencrypted DNS
	_ = os.WriteFile(cfgPath, []byte(`{"outbounds":[{"tag":"p","protocol":"vless"}],"dns":{"servers":[{"address":"tcp://192.0.2.1:53","domains":["domain:example.org"]},"https://1.1.1.1/dns-query"]}}`), 0o600)
	dnsMixed := findCheck(s.runDoctorChecks(), "dns-health")
	if dnsMixed.Status != "warn" || !strings.Contains(dnsMixed.Detail, "Смешанная") || !strings.Contains(dnsMixed.Detail, "без шифрования") {
		t.Fatalf("expected warn explaining mixed unencrypted DNS, got %+v", dnsMixed)
	}

	// Regression 0.7.5-r2 #4: supportSummaryPayload must not leak WARP accountId, addressV4, addressV6, or endpoint,
	// while warpStatusMap() keeps full fields for the WARP configuration form.
	if err := s.saveWarpAccount(&WarpAccount{
		AccountID:     "WARP_ACCT_MARKER_9911",
		AccountType:   "free",
		PrivateKey:    "WARP_PRIV_MARKER_1122",
		PublicKey:     "WARP_PUB_MARKER_3344",
		PeerPublicKey: "WARP_PEER_MARKER_5566",
		AddressV4:     "172.16.99.42/32",
		AddressV6:     "2606:4700:110::dead:beef/128",
		Endpoint:      "warp-private-marker.example.test:2408",
		MTU:           1340,
		DialerProxy:   "secret-proxy-tag",
	}); err != nil {
		t.Fatal(err)
	}

	summary := s.supportSummaryPayload()
	body, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, secret := range []string{
		"WARP_ACCT_MARKER_9911",
		"172.16.99.42/32",
		"2606:4700:110::dead:beef/128",
		"warp-private-marker.example.test:2408",
		"WARP_PRIV_MARKER_1122",
		"WARP_PUB_MARKER_3344",
		"WARP_PEER_MARKER_5566",
		"secret-proxy-tag",
	} {
		if strings.Contains(text, secret) {
			t.Fatalf("supportSummaryPayload leaked private WARP field %q in %s", secret, text)
		}
	}
	warpSummary, _ := summary["warp"].(map[string]any)
	if warpSummary["configured"] != true || warpSummary["mtu"] != 1340 || warpSummary["chained"] != true {
		t.Fatalf("expected safe allowlisted WARP summary fields, got %+v", warpSummary)
	}

	// Full warpStatusMap() must remain intact for the WARP config UI
	fullStatus := s.warpStatusMap()
	if fullStatus["accountId"] != "WARP_ACCT_MARKER_9911" ||
		fullStatus["addressV4"] != "172.16.99.42/32" ||
		fullStatus["addressV6"] != "2606:4700:110::dead:beef/128" ||
		fullStatus["endpoint"] != "warp-private-marker.example.test:2408" {
		t.Fatalf("warpStatusMap lost required form fields: %+v", fullStatus)
	}
}

func TestDoctorUnsupportedDoTAndForeignInterceptors(t *testing.T) {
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

	// Regression #2: manual tls:// must NOT get green status in Doctor, and speedtest marks DoT unsupported for Xray
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	_ = os.WriteFile(cfgPath, []byte(`{"outbounds":[{"tag":"p","protocol":"vless"}],"dns":{"servers":["tls://1.1.1.1:853"]}}`), 0o600)
	s := &serverState{
		cfg: appConfig{
			DataDir:      dir,
			ActiveConfig: cfgPath,
			GeoDir:       filepath.Join(dir, "geo"),
			BackupDir:    filepath.Join(dir, "backups"),
			ServiceName:  "xray",
		},
	}
	dnsDoT := findCheck(s.runDoctorChecks(), "dns-health")
	if dnsDoT.Status != "warn" || !strings.Contains(dnsDoT.Detail, "tls://") {
		t.Fatalf("expected warn for unsupported tls:// DoT in Xray, got %+v", dnsDoT)
	}
	// Even mixed with DoH, tls:// must still warn (never green ok)
	_ = os.WriteFile(cfgPath, []byte(`{"outbounds":[{"tag":"p","protocol":"vless"}],"dns":{"servers":["tls://1.1.1.1:853","https://1.1.1.1/dns-query"]}}`), 0o600)
	dnsMixedDoT := findCheck(s.runDoctorChecks(), "dns-health")
	if dnsMixedDoT.Status != "warn" || !strings.Contains(dnsMixedDoT.Detail, "tls://1.1.1.1:853") {
		t.Fatalf("expected warn mentioning tls://1.1.1.1:853 even alongside DoH, got %+v", dnsMixedDoT)
	}
	// LAN -> AdGuard Home -> Xray chain with tls://1.1.1.1:853 in Xray must also warn naming the address
	chainCheck := doctorDNSHealthCheck(map[string]any{
		"adguardLanActive": true,
		"adguardHome": map[string]any{
			"usesXray": true,
			"dnsPath":  "xray-dns",
		},
	}, false, true, []string{"tls://1.1.1.1:853"})
	if chainCheck.Status != "warn" || !strings.Contains(chainCheck.Detail, "tls://1.1.1.1:853") {
		t.Fatalf("expected warn mentioning tls://1.1.1.1:853 for LAN->AdGuard->Xray chain, got %+v", chainCheck)
	}
	// Direct AdGuard DoH (not forwarding to Xray DNS) stays ok
	directAdGuardCheck := doctorDNSHealthCheck(map[string]any{
		"adguardLanActive": true,
		"adguardHome": map[string]any{
			"usesXray": false,
			"dnsPath":  "doh-direct",
		},
	}, false, true, []string{"tls://1.1.1.1:853"})
	if directAdGuardCheck.Status != "ok" {
		t.Fatalf("expected ok when AdGuard handles DoH directly without Xray DNS, got %+v", directAdGuardCheck)
	}

	// Regression #8: nftables foreign interceptor detection across direct, jump, goto, cycle, unreachable, unavailable
	rawExpr := func(v string) json.RawMessage { return json.RawMessage(v) }

	// (a) direct TPROXY in foreign prerouting
	directSnap := &firewallMapSnapshot{
		OK:        true,
		Available: true,
		Chains: []firewallMapChain{
			{
				ID:     "c-direct",
				Family: "inet",
				Table:  "foreign_direct",
				Name:   "prerouting",
				Hook:   "prerouting",
				Rules:  []firewallMapRule{{Expr: rawExpr(`[{"tproxy":{"port":12345}}]`)}},
			},
		},
	}
	if tables, ok := detectForeignPreroutingInterceptorsFromSnapshot(directSnap); !ok || len(tables) != 1 || tables[0] != "foreign_direct" {
		t.Fatalf("expected direct foreign_direct detection, got tables=%v ok=%v", tables, ok)
	}

	// (b) prerouting -> jump -> child -> TPROXY
	jumpSnap := &firewallMapSnapshot{
		OK:        true,
		Available: true,
		Chains: []firewallMapChain{
			{
				ID:     "c-pre",
				Family: "inet",
				Table:  "foreign_jump",
				Name:   "prerouting",
				Hook:   "prerouting",
				Rules: []firewallMapRule{{
					Expr:    rawExpr(`[{"jump":{"target":"child_tproxy"}}]`),
					Targets: []firewallMapTarget{{Kind: "jump", Name: "child_tproxy", ID: "c-child", Exists: true}},
				}},
			},
			{
				ID:     "c-child",
				Family: "inet",
				Table:  "foreign_jump",
				Name:   "child_tproxy",
				Rules:  []firewallMapRule{{Expr: rawExpr(`[{"tproxy":{"port":12345}}]`)}},
			},
		},
	}
	if tables, ok := detectForeignPreroutingInterceptorsFromSnapshot(jumpSnap); !ok || len(tables) != 1 || tables[0] != "foreign_jump" {
		t.Fatalf("expected jump child detection, got tables=%v ok=%v", tables, ok)
	}

	// (c) prerouting -> goto -> child -> non-DNS redirect
	gotoSnap := &firewallMapSnapshot{
		OK:        true,
		Available: true,
		Chains: []firewallMapChain{
			{
				ID:     "c-pre-g",
				Family: "inet",
				Table:  "foreign_goto",
				Name:   "prerouting",
				Hook:   "prerouting",
				Rules: []firewallMapRule{{
					Expr:    rawExpr(`[{"goto":{"target":"child_redir"}}]`),
					Targets: []firewallMapTarget{{Kind: "goto", Name: "child_redir", ID: "c-child-g", Exists: true}},
				}},
			},
			{
				ID:     "c-child-g",
				Family: "inet",
				Table:  "foreign_goto",
				Name:   "child_redir",
				Rules:  []firewallMapRule{{Expr: rawExpr(`[{"redirect":{"port":7892}}]`)}},
			},
		},
	}
	if tables, ok := detectForeignPreroutingInterceptorsFromSnapshot(gotoSnap); !ok || len(tables) != 1 || tables[0] != "foreign_goto" {
		t.Fatalf("expected goto child detection, got tables=%v ok=%v", tables, ok)
	}

	// (d) cycle terminates cleanly + (e) unreachable child with TPROXY is NOT flagged
	cycleAndUnreachableSnap := &firewallMapSnapshot{
		OK:        true,
		Available: true,
		Chains: []firewallMapChain{
			{
				ID:     "c-root",
				Family: "inet",
				Table:  "cycle_tbl",
				Name:   "prerouting",
				Hook:   "prerouting",
				Rules: []firewallMapRule{{
					Expr:    rawExpr(`[{"jump":{"target":"loop_a"}}]`),
					Targets: []firewallMapTarget{{Kind: "jump", Name: "loop_a", ID: "c-a", Exists: true}},
				}},
			},
			{
				ID:     "c-a",
				Family: "inet",
				Table:  "cycle_tbl",
				Name:   "loop_a",
				Rules: []firewallMapRule{{
					Expr:    rawExpr(`[{"jump":{"target":"loop_b"}}]`),
					Targets: []firewallMapTarget{{Kind: "jump", Name: "loop_b", ID: "c-b", Exists: true}},
				}},
			},
			{
				ID:     "c-b",
				Family: "inet",
				Table:  "cycle_tbl",
				Name:   "loop_b",
				Rules: []firewallMapRule{{
					Expr:    rawExpr(`[{"jump":{"target":"loop_a"}}]`),
					Targets: []firewallMapTarget{{Kind: "jump", Name: "loop_a", ID: "c-a", Exists: true}},
				}},
			},
			{
				ID:     "c-orphan",
				Family: "inet",
				Table:  "cycle_tbl",
				Name:   "unreachable_tproxy",
				Rules:  []firewallMapRule{{Expr: rawExpr(`[{"tproxy":{"port":12345}}]`)}},
			},
		},
	}
	if tables, ok := detectForeignPreroutingInterceptorsFromSnapshot(cycleAndUnreachableSnap); !ok || len(tables) != 0 {
		t.Fatalf("expected empty tables for cycle+unreachable, got tables=%v ok=%v", tables, ok)
	}

	// (f) unavailable snapshot must return checked=false and Doctor must NOT report green ok
	if tables, ok := detectForeignPreroutingInterceptorsFromSnapshot(&firewallMapSnapshot{OK: false, Available: false}); ok || len(tables) != 0 {
		t.Fatalf("expected checked=false for unavailable snapshot, got tables=%v ok=%v", tables, ok)
	}
	s.firewallMapCache = &firewallMapSnapshot{OK: false, Available: false, Error: "nft unavailable"}
	s.firewallMapAt = time.Now()
	ftCheck := findCheck(s.runDoctorChecks(), "foreign-tproxy")
	if ftCheck.Status != "warn" || !strings.Contains(ftCheck.Detail, "Не удалось проверить") {
		t.Fatalf("expected warn 'Не удалось проверить' when nft snapshot unavailable, got %+v", ftCheck)
	}
}

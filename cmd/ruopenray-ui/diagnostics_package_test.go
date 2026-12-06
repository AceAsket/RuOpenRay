package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiagnosticsPackageContainsRedactedConfig(t *testing.T) {
	dir := t.TempDir()
	active := filepath.Join(dir, "config.json")
	if err := os.WriteFile(active, []byte(`{
  "outbounds": [
    {
      "tag": "secret-server",
      "protocol": "vless",
      "settings": {
        "vnext": [{
          "address": "vpn.example.test",
          "users": [{"id": "97e4c10c-4579-42d0-8a95-5d5e3c9a1111"}]
        }]
      },
      "streamSettings": {
        "realitySettings": {
          "serverName": "masked.example.test",
          "privateKey": "very-secret-private-key"
        }
      }
    },
    {"tag": "direct", "protocol": "freedom"}
  ],
  "routing": {
    "rules": [{"type": "field", "domain": ["domain:example.com"], "outboundTag": "secret-server"}]
  }
}`), 0o600); err != nil {
		t.Fatalf("write active config: %v", err)
	}
	state := &serverState{cfg: appConfig{
		DataDir:      dir,
		BackupDir:    filepath.Join(dir, "backup"),
		GeoDir:       filepath.Join(dir, "geo"),
		ActiveConfig: active,
		ServiceName:  "xray",
	}}
	var buffer bytes.Buffer
	if err := state.buildDiagnosticsPackage(&buffer); err != nil {
		t.Fatalf("buildDiagnosticsPackage returned error: %v", err)
	}
	files := readDiagnosticsArchive(t, buffer.Bytes())
	config := files["config/active-anonymized.json"]
	if !strings.Contains(config, `"tag": "proxy-1"`) {
		t.Fatalf("anonymized config did not rename proxy tag: %s", config)
	}
	for _, secret := range []string{"secret-server", "vpn.example.test", "97e4c10c-4579-42d0-8a95-5d5e3c9a1111", "very-secret-private-key", "masked.example.test"} {
		if strings.Contains(config, secret) {
			t.Fatalf("anonymized config contains secret %q: %s", secret, config)
		}
	}
}

func TestRedactSupportTextAndSensitiveKeys(t *testing.T) {
	sample := "ruopenray-ui.main.password='my secret with spaces'\nAuthorization: Bearer topsecret123\npreshared_key = abcdef123456\n"
	redacted := redactSupportText(sample)
	for _, secret := range []string{"my secret with spaces", "topsecret123", "abcdef123456"} {
		if strings.Contains(redacted, secret) {
			t.Fatalf("support redactor leaked %q in %q", secret, redacted)
		}
	}
	obj := redactDiagnosticAny(map[string]any{
		"url":          "https://sub.example.com/secret-token-path",
		"presharedKey": "psk-secret",
	}, nil, "", "").(map[string]any)
	if obj["url"] != "[masked]" || obj["presharedKey"] != "[masked]" {
		t.Fatalf("sensitive fields were not masked: %#v", obj)
	}
}

func TestDiagnosticsPackageRedactsGeoUrlsAndAdGuardDomains(t *testing.T) {
	dir := t.TempDir()
	geoDir := filepath.Join(dir, "geo")
	if err := os.MkdirAll(geoDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(geoDir, "geoip.dat"), []byte("geoip-payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(geoDir, "geosite.dat"), []byte("geosite-payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	customSources := `[{"id":"priv","name":"Private Geo","kind":"geosite","target":"custom.dat","url":"https://private.geo.example/GEO_PATH_MARKER_TAR/geosite.dat?token=GEO_QS_MARKER_TAR"}]`
	if err := os.WriteFile(filepath.Join(dir, "geo-sources.json"), []byte(customSources), 0o600); err != nil {
		t.Fatal(err)
	}
	presetOverrides := `{"nidelon":{"geoipUrl":"https://private.geo.example/GEO_OVR_PATH_TAR/geoip.dat?key=GEO_OVR_QS_TAR","geositeUrl":"https://private.geo.example/GEO_OVR_SITE_TAR/geosite.dat?key=GEO_OVR_SITE_QS"}}`
	if err := os.WriteFile(filepath.Join(dir, "geo-preset-overrides.json"), []byte(presetOverrides), 0o600); err != nil {
		t.Fatal(err)
	}
	agPath := filepath.Join(dir, "AdGuardHome.yaml")
	agYAML := "dns:\n  bind_hosts:\n    - 127.0.0.1\n  port: 10536\n  upstream_dns:\n    - '[/adguard-secret-tar.example/internal.corp/]https://8.8.8.8/dns-query'\n    - 'https://1.1.1.1/dns-query'\n"
	if err := os.WriteFile(agPath, []byte(agYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	active := filepath.Join(dir, "config.json")
	if err := os.WriteFile(active, []byte(`{"outbounds":[{"tag":"direct","protocol":"freedom"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}

	state := &serverState{
		cfg: appConfig{
			DataDir:      dir,
			BackupDir:    filepath.Join(dir, "backup"),
			GeoDir:       geoDir,
			ActiveConfig: active,
			ServiceName:  "xray",
		},
		adGuardConfigOverride: agPath,
	}

	var buffer bytes.Buffer
	if err := state.buildDiagnosticsPackage(&buffer); err != nil {
		t.Fatalf("buildDiagnosticsPackage returned error: %v", err)
	}
	files := readDiagnosticsArchive(t, buffer.Bytes())

	markers := []string{
		"GEO_PATH_MARKER_TAR",
		"GEO_QS_MARKER_TAR",
		"GEO_OVR_PATH_TAR",
		"GEO_OVR_QS_TAR",
		"GEO_OVR_SITE_TAR",
		"GEO_OVR_SITE_QS",
		"adguard-secret-tar.example",
		"internal.corp",
	}
	for name, content := range files {
		for _, marker := range markers {
			if strings.Contains(content, marker) {
				t.Fatalf("diagnostics archive file %s leaked marker %q", name, marker)
			}
		}
	}
	geoJSON := files["status/geo.json"]
	if !strings.Contains(geoJSON, `"geoip.dat"`) || !strings.Contains(geoJSON, `"geosite.dat"`) {
		t.Fatalf("status/geo.json lost useful geo file metadata: %s", geoJSON)
	}
	lanDNSJSON := files["status/lan-dns.json"]
	if !strings.Contains(lanDNSJSON, `[/[masked-domains]/]https://8.8.8.8/dns-query`) {
		t.Fatalf("status/lan-dns.json did not preserve redacted AdGuard upstream: %s", lanDNSJSON)
	}
}

func readDiagnosticsArchive(t *testing.T, body []byte) map[string]string {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("open gzip: %v", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	files := map[string]string{}
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read tar: %v", err)
		}
		content, err := io.ReadAll(tr)
		if err != nil {
			t.Fatalf("read %s: %v", header.Name, err)
		}
		files[header.Name] = string(content)
	}
	return files
}

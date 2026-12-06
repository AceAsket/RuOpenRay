package main

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestGETConfigDraftDoesNotBlockOnGlobalMutationLock(t *testing.T) {
	dataDir := t.TempDir()
	activePath := filepath.Join(dataDir, "config.json")
	if err := os.WriteFile(activePath, []byte(`{"inbounds":[],"outbounds":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	state := &serverState{
		cfg: appConfig{
			DataDir:      dataDir,
			ActiveConfig: activePath,
			ProfilesDir:  filepath.Join(dataDir, "profiles"),
		},
	}
	state.addSession("tok")
	unlock, err := state.beginMutation()
	if err != nil {
		t.Fatalf("beginMutation failed: %v", err)
	}
	defer unlock()

	req := httptest.NewRequest(http.MethodGet, "/api/config/draft", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	state.handleAPI(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/config/draft should return 200 even during mutation, got %d: %s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if payload["ok"] != true {
		t.Fatalf("expected ok=true, got %#v", payload)
	}
}

func TestAPIJSONGzipCompression(t *testing.T) {
	dataDir := t.TempDir()
	profilesDir := filepath.Join(dataDir, "profiles")
	if err := os.MkdirAll(profilesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profilesDir, "default.json"), []byte(`{"inbounds":[],"outbounds":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	state := &serverState{
		cfg: appConfig{
			DataDir:      dataDir,
			ActiveConfig: filepath.Join(dataDir, "config.json"),
			ProfilesDir:  profilesDir,
		},
	}
	state.addSession("tok")

	req := httptest.NewRequest(http.MethodGet, "/api/profiles", nil)
	req.Header.Set("Authorization", "Bearer tok")
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	state.handleAPI(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("expected Content-Encoding: gzip, got %q", got)
	}
	gr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatalf("gzip reader failed: %v", err)
	}
	defer gr.Close()
	raw, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("gzip read failed: %v", err)
	}
	var profiles []map[string]any
	if err := json.Unmarshal(raw, &profiles); err != nil {
		t.Fatalf("unmarshal gzipped profiles failed: %v (raw=%s)", err, string(raw))
	}
	if len(profiles) != 1 || profiles[0]["name"] != "default" {
		t.Fatalf("unexpected profiles payload: %#v", profiles)
	}
}

func TestParseAPKAndOPKGInstalledDB(t *testing.T) {
	apk := "P:kmod-nf-tproxy\nV:6.6.110-r1\n\nP:kmod-nft-socket\nV:6.6.110-r1\n\n"
	apkMap := parseAPKInstalledDB(apk)
	if apkMap["kmod-nf-tproxy"] != "6.6.110-r1" || apkMap["kmod-nft-socket"] != "6.6.110-r1" {
		t.Fatalf("unexpected apk parse: %#v", apkMap)
	}

	opkg := "Package: kmod-nf-tproxy\nVersion: 6.6-1\nStatus: install ok installed\n\n" +
		"Package: kmod-removed\nVersion: 1.0\nStatus: deinstall ok config-files\n\n" +
		"Package: kmod-amneziawg\nVersion: 1.0.2\nStatus: install user installed\n"
	opkgMap := parseOPKGStatusDB(opkg)
	if opkgMap["kmod-nf-tproxy"] != "6.6-1" || opkgMap["kmod-amneziawg"] != "1.0.2" {
		t.Fatalf("unexpected opkg parse: %#v", opkgMap)
	}
	if _, found := opkgMap["kmod-removed"]; found {
		t.Fatalf("deinstalled opkg package should not be reported installed: %#v", opkgMap)
	}
}

func TestCheckGeoAuditSkipsPerCategoryProbesWhenFullConfigValidated(t *testing.T) {
	dataDir := t.TempDir()
	geoDir := filepath.Join(dataDir, "geo")
	if err := os.MkdirAll(geoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(geoDir, "geoip.dat"), []byte("dummy"), 0o600); err != nil {
		t.Fatal(err)
	}
	state := &serverState{
		cfg: appConfig{
			DataDir:      dataDir,
			ActiveConfig: filepath.Join(dataDir, "config.json"),
			GeoDir:       geoDir,
		},
	}
	cfg := defaultConfig()
	cfg["routing"] = map[string]any{"rules": []any{
		map[string]any{"type": "field", "ip": []any{"geoip:private"}, "outboundTag": "direct"},
	}}
	res := state.checkGeoAudit(map[string]any{
		"config":              cfg,
		"fullConfigValidated": true,
	})
	if res["ok"] != true {
		t.Fatalf("expected ok=true when geoip.dat exists and fullConfigValidated=true, got %#v", res)
	}
	audit, _ := res["audit"].(map[string]any)
	items, _ := audit["items"].([]map[string]any)
	if len(items) != 1 || items[0]["status"] != "ok" {
		t.Fatalf("expected single ok geo item without per-category xray probe, got %#v", items)
	}
}

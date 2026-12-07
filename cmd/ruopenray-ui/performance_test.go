package main

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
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

func TestAPIJSONGzipCompressionAndQZeroRejection(t *testing.T) {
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

	// Allowed gzip
	req := httptest.NewRequest(http.MethodGet, "/api/profiles", nil)
	req.Header.Set("Authorization", "Bearer tok")
	req.Header.Set("Accept-Encoding", "deflate, gzip;q=0.8")
	rec := httptest.NewRecorder()
	state.handleAPI(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzip 200, got code=%d enc=%q", rec.Code, rec.Header().Get("Content-Encoding"))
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
	if err := json.Unmarshal(raw, &profiles); err != nil || len(profiles) != 1 || profiles[0]["name"] != "default" {
		t.Fatalf("unexpected gzipped profiles: err=%v payload=%#v", err, profiles)
	}

	// Explicitly rejected gzip;q=0 (even with *;q=1) must NOT compress
	for _, ae := range []string{"gzip;q=0", "gzip;q=0.000, *;q=1", "*;q=0", "identity"} {
		reqNo := httptest.NewRequest(http.MethodGet, "/api/profiles", nil)
		reqNo.Header.Set("Authorization", "Bearer tok")
		reqNo.Header.Set("Accept-Encoding", ae)
		recNo := httptest.NewRecorder()
		state.handleAPI(recNo, reqNo)
		if recNo.Code != http.StatusOK {
			t.Fatalf("Accept-Encoding=%q returned %d", ae, recNo.Code)
		}
		if ce := recNo.Header().Get("Content-Encoding"); ce != "" {
			t.Fatalf("Accept-Encoding=%q must not gzip, got Content-Encoding=%q", ae, ce)
		}
		var plain []map[string]any
		if err := json.Unmarshal(recNo.Body.Bytes(), &plain); err != nil || len(plain) != 1 {
			t.Fatalf("Accept-Encoding=%q body not plain JSON: err=%v", ae, err)
		}
	}
}

func TestParseAPKAndOPKGInstalledDBAndCacheInvalidation(t *testing.T) {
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

	installedPkgDBCache.Lock()
	installedPkgDBCache.packages = map[string]string{"fake": "1"}
	installedPkgDBCache.loadedAt = time.Now()
	installedPkgDBCache.Unlock()
	tproxyModuleCache.Lock()
	tproxyModuleCache.result = map[string]any{"ok": false}
	tproxyModuleCache.loadedAt = time.Now()
	tproxyModuleCache.Unlock()

	invalidatePackageCaches()

	installedPkgDBCache.Lock()
	if installedPkgDBCache.packages != nil {
		installedPkgDBCache.Unlock()
		t.Fatal("installedPkgDBCache was not cleared by invalidatePackageCaches")
	}
	installedPkgDBCache.Unlock()
	tproxyModuleCache.Lock()
	if tproxyModuleCache.result != nil {
		tproxyModuleCache.Unlock()
		t.Fatal("tproxyModuleCache was not cleared by invalidatePackageCaches")
	}
	tproxyModuleCache.Unlock()
}

func TestGeoAuditIgnoresClientFlagAndInternalSkipWorks(t *testing.T) {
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

	// Public checkGeoAudit must NEVER trust fullConfigValidated from request payload
	pub := state.checkGeoAudit(map[string]any{
		"config":              cfg,
		"fullConfigValidated": true,
	})
	pubAudit, _ := pub["audit"].(map[string]any)
	pubItems, _ := pubAudit["items"].([]map[string]any)
	if len(pubItems) != 1 || strings.Contains(stringValue(pubItems[0]["message"]), "Подтверждено общей проверкой Xray") {
		t.Fatalf("public checkGeoAudit trusted client fullConfigValidated flag: %#v", pubItems)
	}

	// Internal call with fullConfigValidated=true marks ok on Linux and dev-skip on Windows
	internal := state.checkGeoAuditInternal(cfg, "draft", true)
	intAudit, _ := internal["audit"].(map[string]any)
	intItems, _ := intAudit["items"].([]map[string]any)
	if len(intItems) != 1 {
		t.Fatalf("expected 1 geo item, got %#v", intItems)
	}
	if runtime.GOOS == "windows" {
		if intItems[0]["status"] != "dev-skip" {
			t.Fatalf("expected dev-skip on Windows, got %#v", intItems[0])
		}
	} else {
		if internal["ok"] != true || intItems[0]["status"] != "ok" {
			t.Fatalf("expected ok on Linux internal skip, got %#v", internal)
		}
	}
}

func TestDomainMonitorCaches1000And1200Separately(t *testing.T) {
	state := &serverState{cfg: appConfig{DataDir: t.TempDir()}}
	state.domainMonitorCache1000.get(time.Minute, func() map[string]any {
		return map[string]any{"ok": true, "tag": "limit-1000"}
	})
	state.domainMonitorCache1200.get(time.Minute, func() map[string]any {
		return map[string]any{"ok": true, "tag": "limit-1200"}
	})
	got1000 := state.domainMonitorPayload(1000)
	got1200 := state.domainMonitorPayload(1200)
	if got1000["tag"] != "limit-1000" || got1200["tag"] != "limit-1200" {
		t.Fatalf("1000 and 1200 caches collided: 1000=%#v 1200=%#v", got1000, got1200)
	}
}

func TestServiceRuntimeSettingsWriteInvalidatesAfterWrite(t *testing.T) {
	dataDir := t.TempDir()
	state := &serverState{cfg: appConfig{DataDir: dataDir}}
	initial := map[string]any{"startupDelaySec": 1, "applyDelaySec": 2, "goMemLimit": "48MiB", "goGC": 60}
	if err := state.writeServiceRuntimeSettings(initial); err != nil {
		t.Fatal(err)
	}
	got1 := state.readServiceRuntimeSettings()
	if number(got1["goGC"], 0) != 60 {
		t.Fatalf("expected goGC=60, got %#v", got1)
	}
	updated := map[string]any{"startupDelaySec": 5, "applyDelaySec": 3, "goMemLimit": "64MiB", "goGC": 80}
	if err := state.writeServiceRuntimeSettings(updated); err != nil {
		t.Fatal(err)
	}
	got2 := state.readServiceRuntimeSettings()
	if number(got2["goGC"], 0) != 80 || got2["goMemLimit"] != "64MiB" {
		t.Fatalf("expected updated settings after write, got %#v", got2)
	}
}

func TestMaintainLogFilesSerializesWithLogMaintMu(t *testing.T) {
	dataDir := t.TempDir()
	state := &serverState{
		cfg: appConfig{
			DataDir:      dataDir,
			ActiveConfig: filepath.Join(dataDir, "config.json"),
		},
	}
	state.logMaintMu.Lock()
	done := make(chan struct{})
	go func() {
		_ = state.maintainLogFiles(false)
		close(done)
	}()
	select {
	case <-done:
		state.logMaintMu.Unlock()
		t.Fatal("maintainLogFiles proceeded while logMaintMu was held by background timer")
	case <-time.After(60 * time.Millisecond):
		state.logMaintMu.Unlock()
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("maintainLogFiles did not complete after logMaintMu was released")
	}
}

func TestClearLogFilesSerializesWithLogMaintMu(t *testing.T) {
	dataDir := t.TempDir()
	state := &serverState{
		cfg: appConfig{
			DataDir:      dataDir,
			ActiveConfig: filepath.Join(dataDir, "config.json"),
		},
	}
	state.logMaintMu.Lock()
	done := make(chan map[string]any, 1)
	go func() {
		done <- state.clearLogFiles()
	}()
	select {
	case <-done:
		state.logMaintMu.Unlock()
		t.Fatal("clearLogFiles proceeded while logMaintMu was held by rotation")
	case <-time.After(60 * time.Millisecond):
		state.logMaintMu.Unlock()
	}
	select {
	case res := <-done:
		if res["ok"] != true {
			t.Fatalf("clearLogFiles returned ok=%v, want true (%#v)", res["ok"], res)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("clearLogFiles did not complete after logMaintMu was released")
	}

	// Verify maintainLogFiles(true) with clearOnRestart=true does not self-deadlock on logMaintMu.
	if err := os.WriteFile(state.cfg.ActiveConfig, []byte(`{"log":{"access":"`+filepath.ToSlash(filepath.Join(dataDir, "logs", "access.log"))+`"}}`), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if err := os.WriteFile(state.loggingSettingsPath(), []byte(`{"clearOnRestart":true}`), 0o644); err != nil {
		t.Fatalf("write logging settings: %v", err)
	}
	restartDone := make(chan map[string]any, 1)
	go func() {
		restartDone <- state.maintainLogFiles(true)
	}()
	select {
	case res := <-restartDone:
		if res["action"] != "clear" {
			t.Fatalf("maintainLogFiles(true) action = %v, want clear (%#v)", res["action"], res)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("maintainLogFiles(true) deadlocked when clearOnRestart=true")
	}
}

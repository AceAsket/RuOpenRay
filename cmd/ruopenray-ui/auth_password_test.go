package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPBKDF2PasswordHashingAndVerification(t *testing.T) {
	hashed, err := hashPanelPassword("strong-router-pass-42")
	if err != nil {
		t.Fatalf("hashPanelPassword failed: %v", err)
	}
	if !isPasswordHash(hashed) || strings.Contains(hashed, "strong-router-pass-42") {
		t.Fatalf("unexpected hash format: %q", hashed)
	}
	if !verifyPasswordHash(hashed, "strong-router-pass-42") {
		t.Fatal("valid password rejected")
	}
	if verifyPasswordHash(hashed, "wrong-password") {
		t.Fatal("wrong password accepted")
	}
	if !verifyPasswordHash("legacy-plain", "legacy-plain") {
		t.Fatal("legacy plaintext fallback failed")
	}
	if verifyPasswordHash("pbkdf2-sha256$100$00$00", "anything") {
		t.Fatal("low-iteration malformed hash accepted")
	}
}

func TestAPILoginAcceptsHashedPassword(t *testing.T) {
	hashed, err := hashPanelPassword("router-secret-99")
	if err != nil {
		t.Fatal(err)
	}
	state := &serverState{
		cfg:      appConfig{DataDir: t.TempDir(), Password: hashed},
		sessions: map[string]bool{},
	}
	rec := httptest.NewRecorder()
	state.handleAPI(rec, httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"password":"router-secret-99"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for hashed password login, got %d: %s", rec.Code, rec.Body.String())
	}
	bad := httptest.NewRecorder()
	state.handleAPI(bad, httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"password":"nope"}`)))
	if bad.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad password, got %d", bad.Code)
	}
}

func TestSelfSignedTLSGenerationAndReuse(t *testing.T) {
	dir := t.TempDir()
	cfg := appConfig{DataDir: dir, Host: "192.168.50.117", TLSEnabled: true}
	tlsCfg, certPath, keyPath, err := ensureServerTLSConfig(cfg)
	if err != nil {
		t.Fatalf("ensureServerTLSConfig failed: %v", err)
	}
	if tlsCfg == nil || len(tlsCfg.Certificates) != 1 {
		t.Fatalf("expected TLS config with 1 cert")
	}
	if certPath != filepath.Join(dir, "tls-cert.pem") || keyPath != filepath.Join(dir, "tls-key.pem") {
		t.Fatalf("unexpected paths: %s / %s", certPath, keyPath)
	}
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	firstMod := info.ModTime()
	if _, _, _, err := ensureServerTLSConfig(cfg); err != nil {
		t.Fatalf("second ensureServerTLSConfig failed: %v", err)
	}
	info2, err := os.Stat(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if !info2.ModTime().Equal(firstMod) {
		t.Fatal("valid local TLS key should be reused without regenerating")
	}
}

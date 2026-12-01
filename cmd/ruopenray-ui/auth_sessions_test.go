package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInvalidRememberTokenDoesNotCreateSigningKey(t *testing.T) {
	s := reliabilityState(t)
	req := httptest.NewRequest(http.MethodGet, "/api/auth/check", nil)
	req.Header.Set("Authorization", "Bearer remember.v1.invalid.invalid")
	if s.authed(req) {
		t.Fatal("accepted invalid remember token")
	}
	if _, err := os.Stat(filepath.Join(s.cfg.DataDir, "auth-signing-key")); !os.IsNotExist(err) {
		t.Fatalf("unauthenticated request created signing key: %v", err)
	}
}

func TestRememberSessionExpiryCannotBeBypassedBySessionMap(t *testing.T) {
	s := reliabilityState(t)
	s.cfg.Password = "fixture-password"
	key, err := s.rememberSigningKey()
	if err != nil {
		t.Fatal(err)
	}
	token := signedRememberToken(key, time.Now().Add(-time.Minute))
	s.addSession(token)
	req := httptest.NewRequest(http.MethodGet, "/api/auth/check", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	if s.authed(req) {
		t.Fatal("expired remembered token accepted through session map")
	}
}

func TestRememberLogoutRevocationSurvivesRestart(t *testing.T) {
	s := reliabilityState(t)
	s.cfg.Password = "fixture-password"
	rec := httptest.NewRecorder()
	s.handleAPI(rec, httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"password":"fixture-password","remember":true}`)))
	var login map[string]any
	json.Unmarshal(rec.Body.Bytes(), &login)
	token, _ := login["token"].(string)
	if token == "" {
		t.Fatal(rec.Body.String())
	}
	req := httptest.NewRequest(http.MethodPost, "/api/logout", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	s.handleAPI(rec, req)
	if rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	restarted := &serverState{cfg: s.cfg}
	check := httptest.NewRequest(http.MethodGet, "/api/auth/check", nil)
	check.Header.Set("Authorization", "Bearer "+token)
	if restarted.authed(check) {
		t.Fatal("logged-out token survived restart")
	}
}

func TestRevokeAllRememberedSessionsSurvivesRestart(t *testing.T) {
	s := reliabilityState(t)
	s.cfg.Password = "fixture-password"
	key, err := s.rememberSigningKey()
	if err != nil {
		t.Fatal(err)
	}
	old := signedRememberToken(key, time.Now().Add(time.Hour))
	kept := signedRememberToken(key, time.Now().Add(time.Hour))
	restarted := &serverState{cfg: s.cfg}
	authenticated := func(state *serverState, token string) bool {
		req := httptest.NewRequest(http.MethodGet, "/api/auth/check", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		return state.authed(req)
	}

	if _, err := restarted.revokeAllSessions(kept, true); err != nil {
		t.Fatal(err)
	}
	restarted = &serverState{cfg: s.cfg}
	if authenticated(restarted, old) || !authenticated(restarted, kept) {
		t.Fatal("only the chosen remembered session should survive revocation and restart")
	}
	newKey, err := restarted.rememberSigningKey()
	if err != nil {
		t.Fatal(err)
	}
	newToken := signedRememberToken(newKey, time.Now().Add(time.Hour))
	if !authenticated(restarted, newToken) {
		t.Fatal("new session should be usable immediately after revoke-all")
	}
	if _, err := restarted.revokeAllSessions(kept, true); err != nil {
		t.Fatal(err)
	}
	if authenticated(restarted, newToken) || !authenticated(restarted, kept) {
		t.Fatal("repeated revocation should preserve only the chosen session")
	}
	if _, err := restarted.revokeAllSessions(kept, false); err != nil {
		t.Fatal(err)
	}
	if authenticated(&serverState{cfg: s.cfg}, kept) {
		t.Fatal("logout everywhere should also revoke the previously kept session")
	}
}

func TestPanelLoginRateLimitAndNormalSessionTTL(t *testing.T) {
	s := reliabilityState(t)
	s.cfg.Password = "fixture-password"
	for i := 0; i < 6; i++ {
		rec := httptest.NewRecorder()
		s.handleAPI(rec, httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"password":"wrong"}`)))
		if i == 5 && rec.Code != 429 {
			t.Fatalf("missing rate limit: %d", rec.Code)
		}
	}
	s.addSession("expired")
	s.sessionUntil["expired"] = time.Now().Add(-time.Minute)
	if s.hasSession("expired") {
		t.Fatal("expired normal session accepted")
	}
}

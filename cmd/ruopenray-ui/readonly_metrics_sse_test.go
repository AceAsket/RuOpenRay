package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadOnlyTokenScopeAndRevocation(t *testing.T) {
	s := reliabilityState(t)
	s.addSession("admin-tok")

	genReq := httptest.NewRequest(http.MethodPost, "/api/settings/readonly-token", strings.NewReader(`{"action":"generate"}`))
	genReq.Header.Set("Authorization", "Bearer admin-tok")
	genReq.Header.Set("Content-Type", "application/json")
	genRec := httptest.NewRecorder()
	s.handleAPI(genRec, genReq)
	if genRec.Code != http.StatusOK {
		t.Fatalf("generate readonly token failed: %d %s", genRec.Code, genRec.Body.String())
	}
	var genBody map[string]any
	if err := json.Unmarshal(genRec.Body.Bytes(), &genBody); err != nil {
		t.Fatal(err)
	}
	roToken, _ := genBody["token"].(string)
	if !strings.HasPrefix(roToken, readOnlyTokenPrefix) {
		t.Fatalf("unexpected readonly token: %q", roToken)
	}

	// GET status must never leak full token.
	statusReq := httptest.NewRequest(http.MethodGet, "/api/settings/readonly-token", nil)
	statusReq.Header.Set("Authorization", "Bearer admin-tok")
	statusRec := httptest.NewRecorder()
	s.handleAPI(statusRec, statusReq)
	if strings.Contains(statusRec.Body.String(), roToken) {
		t.Fatal("GET /api/settings/readonly-token leaked full token")
	}

	// Allowed GET endpoint (/api/metrics and /api/health/history).
	for _, route := range []string{"/api/auth/check", "/api/metrics", "/api/health/history"} {
		req := httptest.NewRequest(http.MethodGet, route, nil)
		req.Header.Set("Authorization", "Bearer "+roToken)
		rec := httptest.NewRecorder()
		s.handleAPI(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("read-only token failed on %s: %d %s", route, rec.Code, rec.Body.String())
		}
	}

	// Forbidden sensitive GET (/api/config) and mutation POST (/api/service).
	for _, tc := range []struct {
		method string
		route  string
		body   string
	}{
		{http.MethodGet, "/api/config", ""},
		{http.MethodPost, "/api/service", `{"action":"restart"}`},
	} {
		req := httptest.NewRequest(tc.method, tc.route, strings.NewReader(tc.body))
		req.Header.Set("Authorization", "Bearer "+roToken)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.handleAPI(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("read-only token should get 403 on %s %s, got %d", tc.method, tc.route, rec.Code)
		}
	}

	// Revoke token and verify 401.
	revReq := httptest.NewRequest(http.MethodPost, "/api/settings/readonly-token", strings.NewReader(`{"action":"revoke"}`))
	revReq.Header.Set("Authorization", "Bearer admin-tok")
	revReq.Header.Set("Content-Type", "application/json")
	revRec := httptest.NewRecorder()
	s.handleAPI(revRec, revReq)
	if revRec.Code != http.StatusOK {
		t.Fatalf("revoke failed: %d", revRec.Code)
	}
	checkReq := httptest.NewRequest(http.MethodGet, "/api/metrics", nil)
	checkReq.Header.Set("Authorization", "Bearer "+roToken)
	checkRec := httptest.NewRecorder()
	s.handleAPI(checkRec, checkReq)
	if checkRec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token should get 401, got %d", checkRec.Code)
	}
}

func TestPrometheusMetricsAndHealthHistory(t *testing.T) {
	s := reliabilityState(t)
	s.started = time.Now().Add(-10 * time.Second)
	s.addSession("admin-tok")
	firstAt := time.Now().UTC().Add(-10 * time.Minute).Format(time.RFC3339)
	secondAt := time.Now().UTC().Add(-5 * time.Minute).Format(time.RFC3339)
	_ = s.saveOutboundCheckResults([]map[string]any{
		{"tag": "eu-1", "ok": false, "latencyMs": 0, "error": "timeout", "checkedAt": firstAt},
	})
	_ = s.saveOutboundCheckResults([]map[string]any{
		{"tag": "eu-1", "ok": true, "latencyMs": 85, "checkedAt": secondAt},
	})

	metricsReq := httptest.NewRequest(http.MethodGet, "/api/metrics", nil)
	metricsReq.Header.Set("Authorization", "Bearer admin-tok")
	metricsRec := httptest.NewRecorder()
	s.handleAPI(metricsRec, metricsReq)
	if metricsRec.Code != http.StatusOK {
		t.Fatalf("metrics failed: %d", metricsRec.Code)
	}
	body := metricsRec.Body.String()
	if !strings.Contains(body, `ruopenray_outbound_check_ok{tag="eu-1"} 1`) || !strings.Contains(body, `ruopenray_outbound_check_latency_ms{tag="eu-1"} 85`) {
		t.Fatalf("unexpected metrics body:\n%s", body)
	}

	histReq := httptest.NewRequest(http.MethodGet, "/api/health/history", nil)
	histReq.Header.Set("Authorization", "Bearer admin-tok")
	histRec := httptest.NewRecorder()
	s.handleAPI(histRec, histReq)
	if histRec.Code != http.StatusOK {
		t.Fatalf("health history failed: %d", histRec.Code)
	}
	var payload map[string]any
	if err := json.Unmarshal(histRec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	transitions, _ := payload["transitions"].([]any)
	if len(transitions) != 1 {
		t.Fatalf("expected 1 recovery transition, got %#v", payload["transitions"])
	}
}

func TestSSELogsStreamSendsInitialEventAndCancelsCleanly(t *testing.T) {
	s := reliabilityState(t)
	s.addSession("admin-tok")

	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, "/api/events/logs?lines=20", nil).WithContext(ctx)
	req.Header.Set("Authorization", "Bearer admin-tok")
	rec := httptest.NewRecorder()

	done := make(chan struct{})
	go func() {
		s.handleAPI(rec, req)
		close(done)
	}()
	time.Sleep(150 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("SSE handler did not exit after context cancellation")
	}
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("unexpected SSE response: code=%d ct=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if !strings.Contains(rec.Body.String(), "event: logs\ndata: ") {
		t.Fatalf("missing initial SSE logs event: %q", rec.Body.String())
	}
}

func TestStaticHandlerServesIndexAndStyles(t *testing.T) {
	s := reliabilityState(t)

	idxReq := httptest.NewRequest(http.MethodGet, "/", nil)
	idxRec := httptest.NewRecorder()
	s.handleStatic(idxRec, idxReq)
	if idxRec.Code != http.StatusOK || !strings.Contains(idxRec.Body.String(), `meta name="ruopenray-version"`) {
		t.Fatalf("unexpected index response: code=%d", idxRec.Code)
	}

	cssReq := httptest.NewRequest(http.MethodGet, "/styles.css", nil)
	cssReq.Header.Set("Accept-Encoding", "gzip")
	cssRec := httptest.NewRecorder()
	s.handleStatic(cssRec, cssReq)
	if cssRec.Code != http.StatusOK || cssRec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("unexpected styles.css response: code=%d ce=%q", cssRec.Code, cssRec.Header().Get("Content-Encoding"))
	}
	etag := cssRec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("missing ETag on /styles.css")
	}
	css304Req := httptest.NewRequest(http.MethodGet, "/styles.css", nil)
	css304Req.Header.Set("Accept-Encoding", "gzip")
	css304Req.Header.Set("If-None-Match", etag)
	css304Rec := httptest.NewRecorder()
	s.handleStatic(css304Rec, css304Req)
	if css304Rec.Code != http.StatusNotModified {
		t.Fatalf("expected 304 for matching ETag, got %d", css304Rec.Code)
	}

	jsReq := httptest.NewRequest(http.MethodGet, "/app.js", nil)
	jsRec := httptest.NewRecorder()
	s.handleStatic(jsRec, jsReq)
	if jsRec.Code != http.StatusOK || jsRec.Body.Len() == 0 {
		t.Fatalf("unexpected /app.js response: code=%d len=%d", jsRec.Code, jsRec.Body.Len())
	}
}

func TestCleanupOrphanedFirewallCandidates(t *testing.T) {
	dir := t.TempDir()
	oldFile := filepath.Join(dir, ".firewall-candidate-old")
	freshFile := filepath.Join(dir, ".firewall-candidate-fresh")
	otherFile := filepath.Join(dir, "keep.json")
	for _, p := range []string{oldFile, freshFile, otherFile} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	oldTime := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(oldFile, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(otherFile, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	cleanupOrphanedFirewallCandidates(dir, time.Hour)
	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Fatal("expected stale .firewall-candidate file to be removed")
	}
	if _, err := os.Stat(freshFile); err != nil {
		t.Fatal("fresh .firewall-candidate file must be preserved")
	}
	if _, err := os.Stat(otherFile); err != nil {
		t.Fatal("unrelated files must be preserved")
	}
}

func TestTLSSettingsPayloadAndValidation(t *testing.T) {
	s := reliabilityState(t)
	s.addSession("admin-tok")

	getReq := httptest.NewRequest(http.MethodGet, "/api/settings/tls", nil)
	getReq.Header.Set("Authorization", "Bearer admin-tok")
	getRec := httptest.NewRecorder()
	s.handleAPI(getRec, getReq)
	if getRec.Code != http.StatusOK || !strings.Contains(getRec.Body.String(), `"scheme":"http"`) {
		t.Fatalf("unexpected GET /api/settings/tls: %d %s", getRec.Code, getRec.Body.String())
	}

	badReq := httptest.NewRequest(http.MethodPost, "/api/settings/tls", strings.NewReader(`{"enabled":true,"certPath":"/etc/../cert.pem","keyPath":"/etc/key.pem"}`))
	badReq.Header.Set("Authorization", "Bearer admin-tok")
	badReq.Header.Set("Content-Type", "application/json")
	badRec := httptest.NewRecorder()
	s.handleAPI(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for traversal cert path, got %d %s", badRec.Code, badRec.Body.String())
	}
}

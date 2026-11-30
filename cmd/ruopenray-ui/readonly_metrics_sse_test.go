package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	_ = s.saveOutboundCheckResults([]map[string]any{
		{"tag": "eu-1", "ok": false, "latencyMs": 0, "error": "timeout", "checkedAt": "2026-11-30T10:00:00Z"},
	})
	_ = s.saveOutboundCheckResults([]map[string]any{
		{"tag": "eu-1", "ok": true, "latencyMs": 85, "checkedAt": "2026-11-30T10:05:00Z"},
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

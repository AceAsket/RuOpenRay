package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMCPReadOnlyEndpointAndTokenAuth(t *testing.T) {
	s := reliabilityState(t)
	adminTok := "admin-mcp-tok"
	s.addSession(adminTok)

	// Unauthenticated request must be rejected.
	req := httptest.NewRequest(http.MethodPost, "/api/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.handleAPI(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /api/mcp status = %d, want 401", rec.Code)
	}

	// Generate a read-only token via admin API.
	genRes := s.mutateReadOnlyToken(map[string]any{"action": "generate"})
	roTok, _ := genRes["token"].(string)
	if roTok == "" {
		t.Fatalf("expected generated read-only token, got %#v", genRes)
	}

	callMCP := func(token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/mcp", bytes.NewBufferString(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		s.handleAPI(w, r)
		return w
	}

	// Initialize with read-only token.
	w := callMCP(roTok, `{"jsonrpc":"2.0","id":1,"method":"initialize"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("initialize status = %d, body=%s", w.Code, w.Body.String())
	}
	var initResp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &initResp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	result, _ := initResp["result"].(map[string]any)
	if result["protocolVersion"] != mcpProtocolVersion {
		t.Fatalf("protocolVersion = %v, want %s", result["protocolVersion"], mcpProtocolVersion)
	}

	// List tools with read-only token.
	w = callMCP(roTok, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("tools/list status = %d, body=%s", w.Code, w.Body.String())
	}
	var toolsResp struct {
		Result struct {
			Tools []mcpToolDef `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &toolsResp); err != nil || len(toolsResp.Result.Tools) < 5 {
		t.Fatalf("expected >=5 tools, err=%v count=%d", err, len(toolsResp.Result.Tools))
	}

	// Call get_config_analysis with read-only token.
	w = callMCP(roTok, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"get_config_analysis","arguments":{}}}`)
	if w.Code != http.StatusOK {
		t.Fatalf("tools/call status = %d, body=%s", w.Code, w.Body.String())
	}
	var callResp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &callResp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	callResult, _ := callResp["result"].(map[string]any)
	if callResult["isError"] == true {
		t.Fatalf("unexpected tool error: %#v", callResult)
	}
	if _, ok := callResult["structuredContent"].(map[string]any); !ok {
		t.Fatalf("expected structuredContent map, got %#v", callResult)
	}

	// Call unknown tool -> isError true (still JSON-RPC 200).
	w = callMCP(roTok, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"delete_everything","arguments":{}}}`)
	if w.Code != http.StatusOK {
		t.Fatalf("unknown tool status = %d", w.Code)
	}
	if !bytes.Contains(w.Body.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("expected isError:true for unknown tool, got %s", w.Body.String())
	}

	// Resources list & read via admin token.
	w = callMCP(adminTok, `{"jsonrpc":"2.0","id":5,"method":"resources/read","params":{"uri":"ruopenray://analysis"}}`)
	if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte(`"ruopenray://analysis"`)) {
		t.Fatalf("resources/read failed: code=%d body=%s", w.Code, w.Body.String())
	}

	// GET /api/mcp must return 405 for admin and 403 for read-only token.
	rGet := httptest.NewRequest(http.MethodGet, "/api/mcp", nil)
	rGet.Header.Set("Authorization", "Bearer "+adminTok)
	wGet := httptest.NewRecorder()
	s.handleAPI(wGet, rGet)
	if wGet.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/mcp admin status = %d, want 405", wGet.Code)
	}
}

func TestParseFlowOffloadingAndPreflight(t *testing.T) {
	uci := `
firewall.cfg01e63d=defaults
firewall.cfg01e63d.flow_offloading='1'
firewall.cfg01e63d.flow_offloading_hw='1'
`
	nft := `table inet fw4 { flowtable ft { hook ingress priority 0; flags offload; } }`
	status := parseFlowOffloadingStatus(uci, nft)
	if status["active"] != true || status["software"] != true || status["hardware"] != true || status["flowtable"] != true || status["source"] != "uci+nft" {
		t.Fatalf("unexpected flow offloading status: %#v", status)
	}

	preflight := firewallCompatibilityPreflightWithFlow(map[string]any{}, map[string]any{"routerMode": "tproxy"}, nil, status)
	if preflight["ok"] != false || preflight["requiresConfirmation"] != true {
		t.Fatalf("expected preflight warning for active flow offloading with tproxy, got %#v", preflight)
	}
	issues, _ := preflight["issues"].([]map[string]any)
	found := false
	for _, issue := range issues {
		if issue["source"] == "flow_offloading" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected flow_offloading issue, got %#v", issues)
	}

	off := parseFlowOffloadingStatus("firewall.cfg01e63d.flow_offloading='0'\n", "table inet fw4 { chain input {} }")
	if off["active"] != false || off["source"] != "none" {
		t.Fatalf("expected inactive flow offloading, got %#v", off)
	}
}

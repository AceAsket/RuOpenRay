package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRoutingExplainAPIAndShadowDetection(t *testing.T) {
	s := reliabilityState(t)
	adminTok := "admin-explain-tok"
	s.addSession(adminTok)

	cfg := map[string]any{
		"outbounds": []any{
			map[string]any{"tag": "proxy-main", "protocol": "vless"},
			map[string]any{"tag": "proxy-de", "protocol": "vless"},
			map[string]any{"tag": "direct", "protocol": "freedom"},
		},
		"routing": map[string]any{
			"domainStrategy": "AsIs",
			"rules": []any{
				map[string]any{"type": "field", "ip": []any{"geoip:private"}, "outboundTag": "direct"},
				map[string]any{"type": "field", "domain": []any{`regexp:^cdn[0-9]+\.nexus-cdn\.com$`}, "outboundTag": "proxy-de"},
				map[string]any{"type": "field", "domain": []any{"domain:nexus-cdn.com"}, "outboundTag": "proxy-main"},
				map[string]any{"type": "field", "protocol": []any{"bittorrent"}, "outboundTag": "direct"},
			},
		},
	}

	body, _ := json.Marshal(map[string]any{
		"target": "https://cdn42.nexus-cdn.com/files/mod.7z",
		"config": cfg,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/routing/explain", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+adminTok)
	rec := httptest.NewRecorder()
	s.handleAPI(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("explain status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		OK              bool                     `json:"ok"`
		Domain          string                   `json:"domain"`
		Matched         *routeExplainRuleResult  `json:"matched"`
		ShadowedMatches []routeExplainRuleResult `json:"shadowedMatches"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if !resp.OK || resp.Domain != "cdn42.nexus-cdn.com" {
		t.Fatalf("unexpected explain response: %+v", resp)
	}
	if resp.Matched == nil || resp.Matched.RuleNumber != 2 || resp.Matched.OutboundTag != "proxy-de" {
		t.Fatalf("expected rule #2 -> proxy-de, got %+v", resp.Matched)
	}
	if len(resp.ShadowedMatches) != 1 || resp.ShadowedMatches[0].RuleNumber != 3 {
		t.Fatalf("expected shadowed rule #3, got %+v", resp.ShadowedMatches)
	}

	// Verify private IP matching via geoip:private.
	ipRes := s.explainRoutePayload(map[string]any{"target": "192.168.50.50", "config": cfg})
	matched, _ := ipRes["matched"].(*routeExplainRuleResult)
	if matched == nil || matched.RuleNumber != 1 || matched.OutboundTag != "direct" {
		t.Fatalf("expected private IP -> rule #1 direct, got %#v", ipRes)
	}

	// Verify MCP explain_route tool with read-only token.
	roTok, _ := s.mutateReadOnlyToken(map[string]any{"action": "generate"})["token"].(string)
	mcpBody := `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"explain_route","arguments":{"target":"example.com"}}}`
	mcpReq := httptest.NewRequest(http.MethodPost, "/api/mcp", bytes.NewBufferString(mcpBody))
	mcpReq.Header.Set("Content-Type", "application/json")
	mcpReq.Header.Set("Authorization", "Bearer "+roTok)
	mcpRec := httptest.NewRecorder()
	s.handleAPI(mcpRec, mcpReq)
	if mcpRec.Code != http.StatusOK || bytes.Contains(mcpRec.Body.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("MCP explain_route failed: code=%d body=%s", mcpRec.Code, mcpRec.Body.String())
	}
}

func TestSubscriptionFetchHeadersHWIDAndQuota(t *testing.T) {
	s := reliabilityState(t)
	hwid1 := s.stableSubscriptionHWID()
	hwid2 := s.stableSubscriptionHWID()
	if hwid1 == "" || hwid1 != hwid2 {
		t.Fatalf("HWID must be non-empty and stable: %q vs %q", hwid1, hwid2)
	}

	var gotUA, gotHWID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		gotHWID = r.Header.Get("x-hwid")
		w.Header().Set("Subscription-Userinfo", "upload=1000; download=4000; total=10000; expire=1893456000")
		w.Header().Set("Profile-Title", "base64:"+base64.StdEncoding.EncodeToString([]byte("My Sub")))
		_, _ = w.Write([]byte(`{"outbounds":[{"tag":"DE-1","protocol":"vless","settings":{"vnext":[{"address":"de.example.com","port":443,"users":[{"id":"11111111-1111-1111-1111-111111111111"}]}]}}],"routing":{"balancers":[{"tag":"auto","selector":["DE-1"],"fallbackTag":"direct"}]}}`))
	}))
	defer srv.Close()

	for _, payload := range []map[string]any{nil, {"sendHwid": false}} {
		if _, err := fetchSubscriptionPayload(srv.URL, s.subscriptionFetchOpts(payload)); err != nil || gotHWID != "" {
			t.Fatalf("subscription fetch without consent sent HWID: err=%v present=%v", err, gotHWID != "")
		}
	}
	redirect := httptest.NewServer(http.RedirectHandler(srv.URL, http.StatusFound))
	defer redirect.Close()
	if _, err := fetchSubscriptionPayload(redirect.URL, s.subscriptionFetchOpts(map[string]any{"sendHwid": true})); err != nil || gotHWID != "" {
		t.Fatalf("cross-origin redirect forwarded HWID: err=%v present=%v", err, gotHWID != "")
	}
	res, err := fetchSubscriptionPayload(srv.URL, subscriptionFetchOptions{
		UserAgent: "Throne/1.4.6",
		SendHWID:  true,
		HWID:      hwid1,
	})
	if err != nil {
		t.Fatalf("fetchSubscriptionPayload failed: %v", err)
	}
	if gotUA != "Throne/1.4.6" || gotHWID != hwid1 {
		t.Fatalf("headers mismatch: UA=%q HWID=%q", gotUA, gotHWID)
	}
	if res.ProfileTitle != "My Sub" {
		t.Fatalf("ProfileTitle = %q, want My Sub", res.ProfileTitle)
	}
	if res.UserInfo == nil || res.UserInfo.Used != 5000 || res.UserInfo.UsedPercent != 50 {
		t.Fatalf("unexpected UserInfo: %+v", res.UserInfo)
	}
	if res.Payload.Format != "xray_json" || len(res.Payload.Outbounds) != 1 || len(res.Payload.Balancers) != 1 {
		t.Fatalf("unexpected payload: %+v", res.Payload)
	}
	if res.Payload.Balancers[0]["fallbackTag"] != "block" || len(res.Payload.Warnings) == 0 {
		t.Fatalf("expected fallbackTag direct -> block rewrite and warning, got %+v", res.Payload)
	}
}

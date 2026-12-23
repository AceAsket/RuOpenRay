package main

import (
	"context"
	"encoding/base64"
	rsub "github.com/AceAsket/RuOpenRay/internal/subscription"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestSubscriptionDeviceNotices(t *testing.T) {
	for _, tc := range []struct {
		name, header, want string
		consent            bool
	}{
		{"required", "X-Hwid-Not-Supported", "Передавать HWID", false},
		{"rejected", "X-Hwid-Not-Supported", "не принял", true},
		{"quota", "X-Hwid-Max-Devices-Reached", "лимит устройств", true},
		{"legacy limit", "X-Hwid-Limit", "ограничил", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(tc.header, "true")
				w.Header().Set("X-Hwid-Limit", "true")
				_, _ = w.Write([]byte("vless://secret@127.0.0.1:443#notice"))
			}))
			defer srv.Close()
			got, e := fetchSubscriptionPayload(srv.URL, subscriptionFetchOptions{SendHWID: tc.consent, HWID: "fake-device"})
			if e == nil || !strings.Contains(e.Error(), tc.want) || strings.Contains(e.Error(), "secret") || len(got.Payload.Outbounds) != 0 {
				t.Fatalf("invalid device response %v", e)
			}
		})
	}
}
func TestDeviceSubscriptionRefresh(t *testing.T) {
	s := reliabilityState(t)
	const extra = `{"xmux":{"maxConnections":"2-2","cMaxReuseTimes":"0-0","hKeepAlivePeriod":0}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Hwid-Active", "true")
		if r.Header.Get("X-Hwid") == "" {
			w.Header().Set("X-Hwid-Not-Supported", "true")
			_, _ = w.Write([]byte("vless://fake@127.0.0.1:1#notice"))
			return
		}
		w.Header().Set("X-Hwid-Limit", "false")
		link := "vless://id@shared.example:443?type=xhttp&extra=" + url.QueryEscape(extra)
		_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString([]byte(link + "#north\n" + link + "#west"))))
	}))
	defer srv.Close()
	consent := true
	initial := rsub.Store{Pools: []rsub.Pool{{Tag: "sample", URL: srv.URL, SendHWID: &consent, Candidates: []map[string]any{subscriptionTestOutbound("west", "shared.example", 443)}}}}
	if e := s.writeSubscriptionStoreRaw(initial); e != nil {
		t.Fatal(e)
	}
	res := s.refreshAllSubscriptions(false, false)
	p := s.readSubscriptionStore().Pools[0]
	if res["ok"] != true || len(p.Candidates) != 2 || p.Active != 1 || !rsub.PoolSendHWID(p) {
		t.Fatal("failed to restore the selected server")
	}
	xmux := mapValue(mapValue(mapValue(mapValue(p.Candidates[1]["streamSettings"])["xhttpSettings"])["extra"])["xmux"])
	if xmux["maxConnections"] != "2-2" {
		t.Fatal("xmux lost")
	}
	consent = false
	if err := s.writeSubscriptionStoreRaw(initial); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(s.subscriptionStorePath())
	if s.refreshAllSubscriptions(false, false)["ok"] == true {
		t.Fatal("notice accepted")
	}
	after, _ := os.ReadFile(s.subscriptionStorePath())
	if string(before) != string(after) {
		t.Fatal("notice overwrote the pool")
	}
}
func TestWatchdogMissingSubscriptionEntry(t *testing.T) {
	s := reliabilityState(t)
	old := subscriptionTestOutbound("pool", "old.example", 443)
	if e := s.writeActiveConfigRaw(map[string]any{"outbounds": []any{old}}); e != nil {
		t.Fatal(e)
	}
	p := rsub.Pool{Tag: "pool", Active: -1, ActiveMissing: true, MissingCandidate: old, Candidates: []map[string]any{subscriptionTestOutbound("backup", "new.example", 443)}}
	if e := s.writeSubscriptionStoreRaw(rsub.Store{Pools: []rsub.Pool{p}}); e != nil {
		t.Fatal(e)
	}
	cfg := defaultFailoverSettings()
	cfg.TargetTag = p.Tag
	cfg.Enabled = true
	cfg.FailThreshold = 2
	if e := s.saveFailoverSettings(cfg); e != nil {
		t.Fatal(e)
	}
	probe := func(_ context.Context, i int, o map[string]any, _ []any, _ subscriptionCandidateCheckOptions) map[string]any {
		if i == -1 && o["tag"] != "pool" {
			t.Fatal("wrong active probe")
		}
		return map[string]any{"ok": i == 0 && o["tag"] == "backup"}
	}
	if r := s.runFailoverTick(context.Background(), probe, false); r["consecutiveFails"] != 1 {
		t.Fatal("incorrect active test", r)
	}
	if r := s.runFailoverTick(context.Background(), probe, false); r["switched"] != true || r["to"] != 0 {
		t.Fatal("first candidate was not considered", r)
	}
	p = s.readSubscriptionStore().Pools[0]
	if p.ActiveMissing || p.Active != 0 || p.MissingCandidate != nil {
		t.Fatal("missing flag not cleared")
	}
}

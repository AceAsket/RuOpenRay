package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestGenerateWarpKeypairAndReserved(t *testing.T) {
	priv, pub, err := generateWarpKeypair()
	if err != nil {
		t.Fatalf("generateWarpKeypair: %v", err)
	}
	privBytes, err := base64.StdEncoding.DecodeString(priv)
	if err != nil || len(privBytes) != 32 {
		t.Fatalf("invalid private key length: %d (%v)", len(privBytes), err)
	}
	pubBytes, err := base64.StdEncoding.DecodeString(pub)
	if err != nil || len(pubBytes) != 32 {
		t.Fatalf("invalid public key length: %d (%v)", len(pubBytes), err)
	}
	clientID := base64.StdEncoding.EncodeToString([]byte{12, 34, 56})
	reserved := decodeWarpReserved(clientID)
	if len(reserved) != 3 || reserved[0] != 12 || reserved[1] != 34 || reserved[2] != 56 {
		t.Fatalf("unexpected reserved bytes: %+v", reserved)
	}
}

func TestWarpRegisterAndBuildOutbound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":    "acc-123",
			"token": "tok-secret",
			"account": map[string]any{
				"account_type": "free",
			},
			"config": map[string]any{
				"client_id": base64.StdEncoding.EncodeToString([]byte{7, 8, 9}),
				"peers": []map[string]any{
					{
						"public_key": "bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=",
						"endpoint":   map[string]any{"host": "engage.cloudflareclient.com:2408"},
					},
				},
				"interface": map[string]any{
					"addresses": map[string]any{
						"v4": "172.16.0.2",
						"v6": "2606:4700:110::2",
					},
				},
			},
		})
	}))
	defer srv.Close()

	acc, err := registerCloudflareWarp(context.Background(), srv.URL, srv.Client())
	if err != nil {
		t.Fatalf("registerCloudflareWarp: %v", err)
	}
	acc.DialerProxy = "proxy-eu"
	dir := t.TempDir()
	s := &serverState{cfg: appConfig{DataDir: dir, ActiveConfig: filepath.Join(dir, "config.json")}}
	if err := s.saveWarpAccount(acc); err != nil {
		t.Fatalf("saveWarpAccount: %v", err)
	}
	status := s.warpStatusMap()
	if status["configured"] != true || status["dialerProxy"] != "proxy-eu" {
		t.Fatalf("unexpected warp status: %+v", status)
	}
	if _, leaked := status["privateKey"]; leaked {
		t.Fatalf("warpStatusMap must not expose privateKey")
	}
	outbound := buildWarpXrayOutbound(acc)
	if outbound["tag"] != "out-warp" || outbound["protocol"] != "wireguard" {
		t.Fatalf("unexpected warp outbound: %+v", outbound)
	}
	ss, _ := outbound["streamSettings"].(map[string]any)
	so, _ := ss["sockopt"].(map[string]any)
	if so["dialerProxy"] != "proxy-eu" {
		t.Fatalf("expected dialerProxy=proxy-eu, got %+v", so)
	}
}

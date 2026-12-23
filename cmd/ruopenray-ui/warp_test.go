package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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

func TestWarpConfigValidationRejectsInvalidKeyAndReservedWithoutOverwriting(t *testing.T) {
	priv, pub, err := generateWarpKeypair()
	if err != nil {
		t.Fatal(err)
	}
	_, peerPub, err := generateWarpKeypair()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	s := &serverState{cfg: appConfig{DataDir: dir, ActiveConfig: filepath.Join(dir, "config.json")}}
	orig := &WarpAccount{
		AccountID:     "acc-orig",
		AccountType:   "free",
		PrivateKey:    priv,
		PublicKey:     pub,
		PeerPublicKey: peerPub,
		AddressV4:     "172.16.0.2/32",
		AddressV6:     "2606:4700:110::2/128",
		Reserved:      []int{12, 34, 56},
		Endpoint:      "engage.cloudflareclient.com:2408",
		MTU:           1280,
		DialerProxy:   "proxy-eu",
	}
	if err := s.saveWarpAccount(orig); err != nil {
		t.Fatal(err)
	}
	origDiskBytes, err := os.ReadFile(s.warpStatePath())
	if err != nil {
		t.Fatal(err)
	}

	postConfig := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/warp/config", strings.NewReader(body))
		rec := httptest.NewRecorder()
		s.handleWarpAPI(rec, req, "/config")
		return rec
	}

	// Invalid privateKey "!" must return 400 and leave disk untouched
	recBadKey := postConfig(`{"privateKey":"!"}`)
	if recBadKey.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid privateKey, got %d: %s", recBadKey.Code, recBadKey.Body.String())
	}
	afterBadKey, _ := os.ReadFile(s.warpStatePath())
	if string(afterBadKey) != string(origDiskBytes) {
		t.Fatalf("invalid privateKey modified saved warp.json:\nwant: %s\ngot:  %s", string(origDiskBytes), string(afterBadKey))
	}

	// Invalid reserved "12,999,56" must return 400 and leave disk untouched
	recBadRes := postConfig(`{"reserved":"12,999,56"}`)
	if recBadRes.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for out-of-range reserved, got %d: %s", recBadRes.Code, recBadRes.Body.String())
	}
	afterBadRes, _ := os.ReadFile(s.warpStatePath())
	if string(afterBadRes) != string(origDiskBytes) {
		t.Fatalf("invalid reserved modified saved warp.json")
	}

	// Invalid endpoint hostname "bad host:2408" must return 400 and leave disk endpoint untouched
	recBadEndpoint := postConfig(`{"endpoint":"bad host:2408"}`)
	if recBadEndpoint.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid endpoint host, got %d: %s", recBadEndpoint.Code, recBadEndpoint.Body.String())
	}
	afterBadEndpoint, _ := os.ReadFile(s.warpStatePath())
	if string(afterBadEndpoint) != string(origDiskBytes) {
		t.Fatalf("invalid endpoint modified saved warp.json")
	}

	// Valid MTU change works and preserves keys & reserved
	recMTU := postConfig(`{"mtu":1360}`)
	if recMTU.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid MTU update, got %d: %s", recMTU.Code, recMTU.Body.String())
	}
	loaded, err := s.loadWarpAccount()
	if err != nil || loaded.MTU != 1360 || loaded.PrivateKey != priv || len(loaded.Reserved) != 3 || loaded.Reserved[0] != 12 {
		t.Fatalf("unexpected account after MTU update: %+v (err=%v)", loaded, err)
	}

	// Intentional clearing of reserved works
	recClearRes := postConfig(`{"reserved":""}`)
	if recClearRes.Code != http.StatusOK {
		t.Fatalf("expected 200 for intentional reserved clear, got %d: %s", recClearRes.Code, recClearRes.Body.String())
	}
	loaded, err = s.loadWarpAccount()
	if err != nil || len(loaded.Reserved) != 0 {
		t.Fatalf("expected reserved cleared, got %+v (err=%v)", loaded, err)
	}
}

func TestWarpOutboundDraftReturnsErrorOnSaveFailureAndSyncsOnSuccess(t *testing.T) {
	priv, pub, _ := generateWarpKeypair()
	_, peerPub, _ := generateWarpKeypair()
	dir := t.TempDir()
	s := &serverState{cfg: appConfig{DataDir: dir, ActiveConfig: filepath.Join(dir, "config.json")}}
	if err := s.saveWarpAccount(&WarpAccount{
		PrivateKey:    priv,
		PublicKey:     pub,
		PeerPublicKey: peerPub,
		AddressV4:     "172.16.0.2/32",
		Endpoint:      "engage.cloudflareclient.com:2408",
		MTU:           1280,
		DialerProxy:   "proxy-old",
	}); err != nil {
		t.Fatal(err)
	}

	// A legacy plaintext profile must remain untouched if encryption fails.
	data, err := os.ReadFile(s.warpStatePath())
	if err != nil || strings.Contains(string(data), priv) || !strings.Contains(string(data), secretBoxPrefix) {
		t.Fatal("WARP private key not encrypted")
	}
	acc, e := s.loadWarpAccount()
	if e != nil {
		t.Fatal(e)
	}
	legacy, _ := json.Marshal(acc)
	if e = os.WriteFile(s.warpStatePath(), legacy, 0600); e != nil {
		t.Fatal(e)
	}
	keyFile := filepath.Join(dir, "auth-signing-key")
	original, e := os.ReadFile(keyFile)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(keyFile, []byte("corrupt"), 0600); e != nil {
		t.Fatal(e)
	}
	reqFail := httptest.NewRequest(http.MethodPost, "/api/warp/outbound-draft", strings.NewReader(`{"dialerProxy":"proxy-new"}`))
	recFail := httptest.NewRecorder()
	s.handleWarpAPI(recFail, reqFail, "/outbound-draft")
	if recFail.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 when saveWarpAccount fails, got %d: %s", recFail.Code, recFail.Body.String())
	}
	var failResp map[string]any
	_ = json.Unmarshal(recFail.Body.Bytes(), &failResp)
	if failResp["ok"] != false {
		t.Fatalf("expected ok=false on save failure, got %+v", failResp)
	}
	stillOld, _ := s.loadWarpAccount()
	if stillOld.DialerProxy != "proxy-old" {
		t.Fatalf("expected old dialerProxy preserved on disk, got %q", stillOld.DialerProxy)
	}

	if err := os.WriteFile(keyFile, original, 0600); err != nil {
		t.Fatal(err)
	}
	reqOK := httptest.NewRequest(http.MethodPost, "/api/warp/outbound-draft", strings.NewReader(`{"dialerProxy":"proxy-new"}`))
	recOK := httptest.NewRecorder()
	s.handleWarpAPI(recOK, reqOK, "/outbound-draft")
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 on normal save, got %d: %s", recOK.Code, recOK.Body.String())
	}
	var okResp map[string]any
	_ = json.Unmarshal(recOK.Body.Bytes(), &okResp)
	outbound, _ := okResp["outbound"].(map[string]any)
	ss, _ := outbound["streamSettings"].(map[string]any)
	so, _ := ss["sockopt"].(map[string]any)
	updated, _ := s.loadWarpAccount()
	if updated.DialerProxy != "proxy-new" || so["dialerProxy"] != "proxy-new" {
		t.Fatalf("expected profile and outbound dialerProxy=proxy-new, got disk=%q outbound=%+v", updated.DialerProxy, so)
	}
}

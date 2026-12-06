package main

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	warpStateFilename   = "warp.json"
	warpDefaultEndpoint = "engage.cloudflareclient.com:2408"
	warpDefaultMTU      = 1280
	warpRegisterURL     = "https://api.cloudflareclient.com/v0a2158/reg"
)

type WarpAccount struct {
	AccountID     string `json:"accountId,omitempty"`
	AccessToken   string `json:"accessToken,omitempty"`
	PrivateKey    string `json:"privateKey"`
	PublicKey     string `json:"publicKey,omitempty"`
	PeerPublicKey string `json:"peerPublicKey"`
	AddressV4     string `json:"addressV4"`
	AddressV6     string `json:"addressV6,omitempty"`
	Reserved      []int  `json:"reserved,omitempty"`
	Endpoint      string `json:"endpoint"`
	MTU           int    `json:"mtu"`
	DialerProxy   string `json:"dialerProxy,omitempty"`
	AccountType   string `json:"accountType,omitempty"`
	CreatedAt     string `json:"createdAt,omitempty"`
	UpdatedAt     string `json:"updatedAt,omitempty"`
}

func generateWarpKeypair() (privateB64, publicB64 string, err error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(priv.Bytes()),
		base64.StdEncoding.EncodeToString(priv.PublicKey().Bytes()),
		nil
}

func decodeWarpReserved(clientID string) []int {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(clientID))
	if err != nil || len(raw) < 3 {
		return nil
	}
	return []int{int(raw[0]), int(raw[1]), int(raw[2])}
}

func parseWarpReservedInput(raw any) []int {
	switch v := raw.(type) {
	case []any:
		out := make([]int, 0, 3)
		for _, item := range v {
			n, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(item)))
			if err == nil && n >= 0 && n <= 255 {
				out = append(out, n)
			}
		}
		if len(out) == 3 {
			return out
		}
	case string:
		clean := strings.TrimSpace(v)
		if clean == "" {
			return nil
		}
		clean = strings.Trim(clean, "[]")
		parts := strings.Split(clean, ",")
		if len(parts) == 3 {
			out := make([]int, 0, 3)
			for _, part := range parts {
				n, err := strconv.Atoi(strings.TrimSpace(part))
				if err == nil && n >= 0 && n <= 255 {
					out = append(out, n)
				}
			}
			if len(out) == 3 {
				return out
			}
		}
		return decodeWarpReserved(clean)
	}
	return nil
}

func (s *serverState) warpStatePath() string {
	return filepath.Join(s.cfg.DataDir, warpStateFilename)
}

func (s *serverState) loadWarpAccount() (*WarpAccount, error) {
	body, err := os.ReadFile(s.warpStatePath())
	if err != nil {
		return nil, err
	}
	var acc WarpAccount
	if err := json.Unmarshal(body, &acc); err != nil {
		return nil, err
	}
	if acc.Endpoint == "" {
		acc.Endpoint = warpDefaultEndpoint
	}
	if acc.MTU < 1000 || acc.MTU > 1500 {
		acc.MTU = warpDefaultMTU
	}
	return &acc, nil
}

func (s *serverState) saveWarpAccount(acc *WarpAccount) error {
	if err := os.MkdirAll(s.cfg.DataDir, 0o700); err != nil {
		return err
	}
	if acc.Endpoint == "" {
		acc.Endpoint = warpDefaultEndpoint
	}
	if acc.MTU < 1000 || acc.MTU > 1500 {
		acc.MTU = warpDefaultMTU
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if acc.CreatedAt == "" {
		acc.CreatedAt = now
	}
	acc.UpdatedAt = now
	body, err := json.MarshalIndent(acc, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	target := s.warpStatePath()
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, body, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

func buildWarpXrayOutbound(acc *WarpAccount) map[string]any {
	addresses := []string{}
	if v4 := strings.TrimSpace(acc.AddressV4); v4 != "" {
		if !strings.Contains(v4, "/") {
			v4 += "/32"
		}
		addresses = append(addresses, v4)
	}
	if v6 := strings.TrimSpace(acc.AddressV6); v6 != "" {
		if !strings.Contains(v6, "/") {
			v6 += "/128"
		}
		addresses = append(addresses, v6)
	}
	endpoint := strings.TrimSpace(acc.Endpoint)
	if endpoint == "" {
		endpoint = warpDefaultEndpoint
	}
	mtu := acc.MTU
	if mtu < 1000 || mtu > 1500 {
		mtu = warpDefaultMTU
	}
	settings := map[string]any{
		"secretKey": acc.PrivateKey,
		"address":   addresses,
		"peers": []map[string]any{
			{
				"publicKey": acc.PeerPublicKey,
				"endpoint":  endpoint,
			},
		},
		"mtu": mtu,
	}
	if len(acc.Reserved) == 3 {
		settings["reserved"] = acc.Reserved
	}
	outbound := map[string]any{
		"tag":      "out-warp",
		"protocol": "wireguard",
		"settings": settings,
	}
	if dp := strings.TrimSpace(acc.DialerProxy); dp != "" {
		outbound["streamSettings"] = map[string]any{
			"sockopt": map[string]any{
				"dialerProxy": dp,
			},
		}
	}
	return outbound
}

func (s *serverState) warpStatusMap() map[string]any {
	acc, err := s.loadWarpAccount()
	hasOutbound := false
	activeDialer := ""
	if cfg, cfgErr := s.readActiveConfig(); cfgErr == nil {
		if outbounds, ok := cfg["outbounds"].([]any); ok {
			for _, item := range outbounds {
				ob, _ := item.(map[string]any)
				if fmt.Sprint(ob["tag"]) == "out-warp" {
					hasOutbound = true
					if ss, ok := ob["streamSettings"].(map[string]any); ok {
						if so, ok := ss["sockopt"].(map[string]any); ok {
							activeDialer = strings.TrimSpace(fmt.Sprint(so["dialerProxy"]))
							if activeDialer == "<nil>" {
								activeDialer = ""
							}
						}
					}
					break
				}
			}
		}
	}
	if err != nil || acc == nil || acc.PrivateKey == "" || acc.PeerPublicKey == "" {
		return map[string]any{
			"ok":              true,
			"configured":      false,
			"outboundPresent": hasOutbound,
			"activeDialer":    activeDialer,
			"defaultEndpoint": warpDefaultEndpoint,
			"defaultMtu":      warpDefaultMTU,
		}
	}
	return map[string]any{
		"ok":              true,
		"configured":      true,
		"outboundPresent": hasOutbound,
		"activeDialer":    activeDialer,
		"accountId":       acc.AccountID,
		"accountType":     acc.AccountType,
		"publicKey":       acc.PublicKey,
		"peerPublicKey":   acc.PeerPublicKey,
		"addressV4":       acc.AddressV4,
		"addressV6":       acc.AddressV6,
		"reserved":        acc.Reserved,
		"endpoint":        acc.Endpoint,
		"mtu":             acc.MTU,
		"dialerProxy":     acc.DialerProxy,
		"createdAt":       acc.CreatedAt,
		"updatedAt":       acc.UpdatedAt,
	}
}

func registerCloudflareWarp(ctx context.Context, regURL string, client *http.Client) (*WarpAccount, error) {
	if regURL == "" {
		regURL = warpRegisterURL
	}
	if client == nil {
		client = &http.Client{Timeout: 12 * time.Second}
	}
	privKey, pubKey, err := generateWarpKeypair()
	if err != nil {
		return nil, fmt.Errorf("не удалось сгенерировать X25519-ключи: %w", err)
	}
	reqBody, _ := json.Marshal(map[string]any{
		"key":           pubKey,
		"install_id":    "",
		"fcm_token":     "",
		"tos":           time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		"model":         "PC",
		"serial_number": "",
		"locale":        "en_US",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, regURL, bytes.NewReader(reqBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	req.Header.Set("CF-Client-Version", "a-7.21-0721")
	req.Header.Set("User-Agent", "okhttp/3.12.1")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Cloudflare WARP API недоступен: %w", err)
	}
	defer resp.Body.Close()
	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Cloudflare WARP API вернул HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		ID      string `json:"id"`
		Token   string `json:"token"`
		Account struct {
			AccountType string `json:"account_type"`
		} `json:"account"`
		Config struct {
			ClientID string `json:"client_id"`
			Peers    []struct {
				PublicKey string `json:"public_key"`
				Endpoint  struct {
					Host string `json:"host"`
				} `json:"endpoint"`
			} `json:"peers"`
			Interface struct {
				Addresses struct {
					V4 string `json:"v4"`
					V6 string `json:"v6"`
				} `json:"addresses"`
			} `json:"interface"`
		} `json:"config"`
	}
	if err := json.Unmarshal(rawResp, &parsed); err != nil {
		return nil, fmt.Errorf("некорректный ответ Cloudflare WARP API: %w", err)
	}
	if len(parsed.Config.Peers) == 0 || parsed.Config.Peers[0].PublicKey == "" || parsed.Config.Interface.Addresses.V4 == "" {
		return nil, fmt.Errorf("Cloudflare WARP API вернул неполный профиль")
	}
	endpoint := strings.TrimSpace(parsed.Config.Peers[0].Endpoint.Host)
	if endpoint == "" {
		endpoint = warpDefaultEndpoint
	}
	accType := strings.TrimSpace(parsed.Account.AccountType)
	if accType == "" {
		accType = "free"
	}
	return &WarpAccount{
		AccountID:     parsed.ID,
		AccessToken:   parsed.Token,
		PrivateKey:    privKey,
		PublicKey:     pubKey,
		PeerPublicKey: parsed.Config.Peers[0].PublicKey,
		AddressV4:     parsed.Config.Interface.Addresses.V4,
		AddressV6:     parsed.Config.Interface.Addresses.V6,
		Reserved:      decodeWarpReserved(parsed.Config.ClientID),
		Endpoint:      endpoint,
		MTU:           warpDefaultMTU,
		AccountType:   accType,
	}, nil
}

func (s *serverState) handleWarpAPI(w http.ResponseWriter, r *http.Request, subpath string) {
	switch {
	case subpath == "" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.warpStatusMap())
	case subpath == "/register" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		acc, err := registerCloudflareWarp(r.Context(), warpRegisterURL, nil)
		if err != nil {
			s.recordAudit(r, "warp-register", false, err.Error())
			writeJSON(w, 502, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if dp := trimmedPayloadString(payload, "dialerProxy"); dp != "" {
			acc.DialerProxy = dp
		}
		if ep := trimmedPayloadString(payload, "endpoint"); ep != "" {
			acc.Endpoint = ep
		}
		if err := s.saveWarpAccount(acc); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		s.recordAudit(r, "warp-register", true, acc.Endpoint)
		status := s.warpStatusMap()
		status["outbound"] = buildWarpXrayOutbound(acc)
		writeJSON(w, 200, status)
	case subpath == "/config" && r.Method == http.MethodPost:
		payload, err := readJSON(w, r)
		if err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		existing, _ := s.loadWarpAccount()
		if existing == nil {
			existing = &WarpAccount{Endpoint: warpDefaultEndpoint, MTU: warpDefaultMTU, AccountType: "manual"}
		}
		if pk := trimmedPayloadString(payload, "privateKey"); pk != "" {
			existing.PrivateKey = pk
		}
		if peer := trimmedPayloadString(payload, "peerPublicKey"); peer != "" {
			existing.PeerPublicKey = peer
		}
		if v4 := trimmedPayloadString(payload, "addressV4"); v4 != "" {
			existing.AddressV4 = v4
		}
		if v6, ok := payload["addressV6"]; ok {
			existing.AddressV6 = strings.TrimSpace(fmt.Sprint(v6))
			if existing.AddressV6 == "<nil>" {
				existing.AddressV6 = ""
			}
		}
		if ep := trimmedPayloadString(payload, "endpoint"); ep != "" {
			existing.Endpoint = ep
		}
		if mtuRaw, ok := payload["mtu"]; ok {
			if n, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(mtuRaw))); err == nil && n >= 1000 && n <= 1500 {
				existing.MTU = n
			}
		}
		if dp, ok := payload["dialerProxy"]; ok {
			clean := strings.TrimSpace(fmt.Sprint(dp))
			if clean == "<nil>" {
				clean = ""
			}
			existing.DialerProxy = clean
		}
		if resRaw, ok := payload["reserved"]; ok {
			if parsed := parseWarpReservedInput(resRaw); len(parsed) == 3 {
				existing.Reserved = parsed
			} else if strings.TrimSpace(fmt.Sprint(resRaw)) == "" {
				existing.Reserved = nil
			}
		}
		if existing.PrivateKey == "" || existing.PeerPublicKey == "" || existing.AddressV4 == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "Для сохранения WARP нужны privateKey, peerPublicKey и IPv4-адрес"})
			return
		}
		if err := s.saveWarpAccount(existing); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		s.recordAudit(r, "warp-config", true, existing.Endpoint)
		status := s.warpStatusMap()
		status["outbound"] = buildWarpXrayOutbound(existing)
		writeJSON(w, 200, status)
	case subpath == "/outbound-draft" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		acc, err := s.loadWarpAccount()
		if err != nil || acc == nil || acc.PrivateKey == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "Сначала получите или импортируйте ключи Cloudflare WARP"})
			return
		}
		if dp, ok := payload["dialerProxy"]; ok {
			clean := strings.TrimSpace(fmt.Sprint(dp))
			if clean == "<nil>" {
				clean = ""
			}
			acc.DialerProxy = clean
			_ = s.saveWarpAccount(acc)
		}
		writeJSON(w, 200, map[string]any{
			"ok":       true,
			"outbound": buildWarpXrayOutbound(acc),
			"status":   s.warpStatusMap(),
		})
	case subpath == "" && r.Method == http.MethodDelete:
		_ = os.Remove(s.warpStatePath())
		s.recordAudit(r, "warp-delete", true, "")
		writeJSON(w, 200, s.warpStatusMap())
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "Неизвестный маршрут WARP API"})
	}
}

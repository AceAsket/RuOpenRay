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
	"net"
	"net/http"
	"net/netip"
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

func validateWarpKey(raw string, isPrivate bool) (string, error) {
	clean := strings.TrimSpace(raw)
	decoded, err := base64.StdEncoding.DecodeString(clean)
	if err != nil || len(decoded) != 32 {
		if isPrivate {
			return "", fmt.Errorf("некорректный WireGuard PrivateKey (ожидается 32-байтовый base64 ключ)")
		}
		return "", fmt.Errorf("некорректный WireGuard Peer PublicKey (ожидается 32-байтовый base64 ключ)")
	}
	if isPrivate {
		priv, err := ecdh.X25519().NewPrivateKey(decoded)
		if err != nil {
			return "", fmt.Errorf("некорректный WireGuard PrivateKey: %w", err)
		}
		return base64.StdEncoding.EncodeToString(priv.PublicKey().Bytes()), nil
	}
	if _, err := ecdh.X25519().NewPublicKey(decoded); err != nil {
		return "", fmt.Errorf("некорректный WireGuard Peer PublicKey: %w", err)
	}
	return "", nil
}

func validateWarpAddress(raw string, wantV6 bool) error {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return nil
	}
	if strings.Contains(clean, "/") {
		pfx, err := netip.ParsePrefix(clean)
		if err != nil || pfx.Addr().Is6() != wantV6 {
			if wantV6 {
				return fmt.Errorf("некорректный IPv6-адрес WARP: %q", clean)
			}
			return fmt.Errorf("некорректный IPv4-адрес WARP: %q", clean)
		}
		return nil
	}
	addr, err := netip.ParseAddr(clean)
	if err != nil || addr.Is6() != wantV6 {
		if wantV6 {
			return fmt.Errorf("некорректный IPv6-адрес WARP: %q", clean)
		}
		return fmt.Errorf("некорректный IPv4-адрес WARP: %q", clean)
	}
	return nil
}

func isValidWarpHostname(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	trimmed := strings.TrimSuffix(host, ".")
	if trimmed == "" || len(trimmed) > 253 {
		return false
	}
	labels := strings.Split(trimmed, ".")
	allNumeric := true
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			ch := label[i]
			isAlpha := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
			isDigit := ch >= '0' && ch <= '9'
			if isAlpha {
				allNumeric = false
			}
			if !isAlpha && !isDigit && ch != '-' {
				return false
			}
		}
	}
	return !allNumeric
}

func validateWarpEndpoint(raw string) error {
	clean := strings.TrimSpace(raw)
	host, portStr, err := net.SplitHostPort(clean)
	if err != nil || host == "" || strings.TrimSpace(host) != host {
		return fmt.Errorf("некорректный endpoint WARP (ожидается host:port): %q", clean)
	}
	if _, err := netip.ParseAddr(host); err != nil && !isValidWarpHostname(host) {
		return fmt.Errorf("некорректный хост в endpoint WARP: %q", host)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("некорректный порт в endpoint WARP: %q", clean)
	}
	return nil
}

func parseWarpReservedStrict(raw any) ([]int, error) {
	if raw == nil {
		return nil, nil
	}
	switch v := raw.(type) {
	case []any:
		if len(v) == 0 {
			return nil, nil
		}
		if len(v) != 3 {
			return nil, fmt.Errorf("reserved должен содержать ровно 3 байта (0–255)")
		}
		out := make([]int, 0, 3)
		for _, item := range v {
			n, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(item)))
			if err != nil || n < 0 || n > 255 {
				return nil, fmt.Errorf("некорректный байт reserved %v (допустимо 0–255)", item)
			}
			out = append(out, n)
		}
		return out, nil
	case string:
		clean := strings.TrimSpace(v)
		if clean == "" {
			return nil, nil
		}
		trimmed := strings.Trim(clean, "[]")
		if strings.Contains(trimmed, ",") {
			parts := strings.Split(trimmed, ",")
			if len(parts) != 3 {
				return nil, fmt.Errorf("reserved должен содержать ровно 3 числа от 0 до 255")
			}
			out := make([]int, 0, 3)
			for _, part := range parts {
				n, err := strconv.Atoi(strings.TrimSpace(part))
				if err != nil || n < 0 || n > 255 {
					return nil, fmt.Errorf("некорректный байт reserved %q (допустимо 0–255)", strings.TrimSpace(part))
				}
				out = append(out, n)
			}
			return out, nil
		}
		decoded, err := base64.StdEncoding.DecodeString(clean)
		if err != nil || len(decoded) < 3 {
			return nil, fmt.Errorf("некорректный формат reserved (укажите 3 байта через запятую или base64 client_id)")
		}
		return []int{int(decoded[0]), int(decoded[1]), int(decoded[2])}, nil
	default:
		return nil, fmt.Errorf("некорректный формат reserved")
	}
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
	if acc.PrivateKey, err = s.decryptSecret(acc.PrivateKey); err != nil {
		return nil, err
	}
	if acc.AccessToken, err = s.decryptSecret(acc.AccessToken); err != nil {
		return nil, err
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
	stored := *acc
	var err error
	if stored.PrivateKey, err = s.encryptSecret(stored.PrivateKey); err != nil {
		return err
	}
	if stored.AccessToken, err = s.encryptSecret(stored.AccessToken); err != nil {
		return err
	}
	body, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	return writeFileAtomic(s.warpStatePath(), body, 0600)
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
		var cleanup func()
		client, cleanup = newSafeExternalHTTPClient(12*time.Second, true, nil)
		defer cleanup()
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

func safeWarpDialerTag(v string) bool {
	if v == "" || v == "out-warp" || len(v) > 128 {
		return false
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func (s *serverState) handleWarpAPI(w http.ResponseWriter, r *http.Request, subpath string) {
	switch {
	case subpath == "" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.warpStatusMap())
	case subpath == "/register" && r.Method == http.MethodPost:
		payload, err := readJSON(w, r)
		if ep := trimmedPayloadString(payload, "endpoint"); err == nil && ep != "" {
			err = validateWarpEndpoint(ep)
		}
		if dp := trimmedPayloadString(payload, "dialerProxy"); dp != "" && !safeWarpDialerTag(dp) {
			err = fmt.Errorf("Некорректный dialerProxy")
		}
		if err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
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
		candidate := WarpAccount{Endpoint: warpDefaultEndpoint, MTU: warpDefaultMTU, AccountType: "manual"}
		if existing != nil {
			candidate = *existing
			if existing.Reserved != nil {
				candidate.Reserved = append([]int(nil), existing.Reserved...)
			}
		}
		if pk := trimmedPayloadString(payload, "privateKey"); pk != "" {
			pubKey, err := validateWarpKey(pk, true)
			if err != nil {
				writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			candidate.PrivateKey = pk
			candidate.PublicKey = pubKey
		}
		if peer := trimmedPayloadString(payload, "peerPublicKey"); peer != "" {
			if _, err := validateWarpKey(peer, false); err != nil {
				writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			candidate.PeerPublicKey = peer
		}
		if v4 := trimmedPayloadString(payload, "addressV4"); v4 != "" {
			if err := validateWarpAddress(v4, false); err != nil {
				writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			candidate.AddressV4 = v4
		}
		if v6Raw, ok := payload["addressV6"]; ok {
			v6 := strings.TrimSpace(fmt.Sprint(v6Raw))
			if v6 == "<nil>" {
				v6 = ""
			}
			if err := validateWarpAddress(v6, true); err != nil {
				writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			candidate.AddressV6 = v6
		}
		if ep := trimmedPayloadString(payload, "endpoint"); ep != "" {
			if err := validateWarpEndpoint(ep); err != nil {
				writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			candidate.Endpoint = ep
		}
		if mtuRaw, ok := payload["mtu"]; ok {
			mtuStr := strings.TrimSpace(fmt.Sprint(mtuRaw))
			if mtuStr != "" && mtuStr != "<nil>" {
				n, err := strconv.Atoi(mtuStr)
				if err != nil || n < 1000 || n > 1500 {
					writeJSON(w, 400, map[string]any{"ok": false, "error": "MTU WARP должен быть целым числом от 1000 до 1500"})
					return
				}
				candidate.MTU = n
			}
		}
		if dp, ok := payload["dialerProxy"]; ok {
			clean := strings.TrimSpace(fmt.Sprint(dp))
			if clean == "<nil>" {
				clean = ""
			}
			if clean != "" && !safeWarpDialerTag(clean) {
				writeJSON(w, 400, map[string]any{"ok": false, "error": "Некорректный dialerProxy"})
				return
			}
			candidate.DialerProxy = clean
		}
		if resRaw, ok := payload["reserved"]; ok {
			parsed, err := parseWarpReservedStrict(resRaw)
			if err != nil {
				writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			candidate.Reserved = parsed
		}
		if candidate.PrivateKey == "" || candidate.PeerPublicKey == "" || candidate.AddressV4 == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "Для сохранения WARP нужны privateKey, peerPublicKey и IPv4-адрес"})
			return
		}
		if _, err := validateWarpKey(candidate.PrivateKey, true); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if _, err := validateWarpKey(candidate.PeerPublicKey, false); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if err := validateWarpAddress(candidate.AddressV4, false); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if err := validateWarpAddress(candidate.AddressV6, true); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if err := validateWarpEndpoint(candidate.Endpoint); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if err := s.saveWarpAccount(&candidate); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		s.recordAudit(r, "warp-config", true, candidate.Endpoint)
		status := s.warpStatusMap()
		status["outbound"] = buildWarpXrayOutbound(&candidate)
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
			if clean != "" && !safeWarpDialerTag(clean) {
				writeJSON(w, 400, map[string]any{"ok": false, "error": "Некорректный dialerProxy"})
				return
			}
			acc.DialerProxy = clean
			if err := s.saveWarpAccount(acc); err != nil {
				writeJSON(w, 500, map[string]any{"ok": false, "error": fmt.Sprintf("Не удалось сохранить профиль WARP: %v", err)})
				return
			}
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

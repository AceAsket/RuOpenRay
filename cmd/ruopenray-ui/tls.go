package main

import (
	"crypto/tls"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func (s *serverState) tlsConfigured() bool {
	return s.cfg.TLSEnabled || (s.cfg.TLSCert != "" && s.cfg.TLSKey != "")
}

func (s *serverState) serverScheme() string {
	if s.tlsConfigured() {
		return "https"
	}
	return "http"
}

func ensureServerTLSConfig(cfg appConfig) (*tls.Config, string, string, error) {
	if !cfg.TLSEnabled && cfg.TLSCert == "" && cfg.TLSKey == "" {
		return nil, "", "", nil
	}
	certPath := strings.TrimSpace(cfg.TLSCert)
	keyPath := strings.TrimSpace(cfg.TLSKey)
	if (certPath != "") != (keyPath != "") {
		return nil, "", "", fmt.Errorf("для TLS необходимо указать оба пути: RUOPENRAY_TLS_CERT и RUOPENRAY_TLS_KEY")
	}
	if certPath == "" {
		certPath = filepath.Join(cfg.DataDir, "tls-cert.pem")
		keyPath = filepath.Join(cfg.DataDir, "tls-key.pem")
		if !validLocalTLSPair(certPath, keyPath) {
			if err := generateSelfSignedTLSCert(certPath, keyPath, cfg.Host); err != nil {
				if validLocalTLSPair("/etc/uhttpd.crt", "/etc/uhttpd.key") {
					certPath = "/etc/uhttpd.crt"
					keyPath = "/etc/uhttpd.key"
				} else {
					return nil, "", "", err
				}
			}
		}
	}
	pair, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return nil, "", "", fmt.Errorf("не удалось загрузить TLS-сертификат: %w", err)
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{pair},
	}, certPath, keyPath, nil
}

func validLocalTLSPair(certPath, keyPath string) bool {
	info, err := os.Stat(certPath)
	if err != nil || info.IsDir() {
		return false
	}
	// Regenerate local self-signed certificates after ~2.5 years (3-year validity).
	if strings.HasSuffix(certPath, "tls-cert.pem") && time.Since(info.ModTime()) > 900*24*time.Hour {
		return false
	}
	pair, err := tls.LoadX509KeyPair(certPath, keyPath)
	return err == nil && len(pair.Certificate) > 0
}

func localTLSSAN(bindHost string) string {
	entries := []string{"DNS:localhost", "DNS:ruopenray.lan", "DNS:openwrt.lan", "IP:127.0.0.1", "IP:::1"}
	seen := map[string]bool{
		"127.0.0.1": true,
		"::1":       true,
	}
	if host := strings.Trim(strings.TrimSpace(bindHost), "[]"); host != "" && host != "0.0.0.0" && host != "::" {
		if ip := net.ParseIP(host); ip != nil {
			s := ip.String()
			if !seen[s] {
				seen[s] = true
				entries = append(entries, "IP:"+s)
			}
		} else {
			entries = append(entries, "DNS:"+host)
		}
	}
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, addr := range addrs {
			if ipNet, ok := addr.(*net.IPNet); ok && ipNet.IP != nil && !ipNet.IP.IsMulticast() && !ipNet.IP.IsUnspecified() {
				s := ipNet.IP.String()
				if !seen[s] {
					seen[s] = true
					entries = append(entries, "IP:"+s)
				}
			}
		}
	}
	return strings.Join(entries, ",")
}

func generateSelfSignedTLSCert(certPath, keyPath, bindHost string) error {
	if err := os.MkdirAll(filepath.Dir(certPath), 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
		return err
	}
	certTmp := certPath + ".tmp"
	keyTmp := keyPath + ".tmp"
	_ = os.Remove(certTmp)
	_ = os.Remove(keyTmp)
	defer func() {
		_ = os.Remove(certTmp)
		_ = os.Remove(keyTmp)
	}()

	if commandExists("openssl") {
		san := localTLSSAN(bindHost)
		res := runTimeout(20*time.Second, "openssl", "req", "-x509",
			"-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:prime256v1",
			"-nodes", "-days", "1095",
			"-subj", "/CN=RuOpenRay UI",
			"-addext", "subjectAltName="+san,
			"-keyout", keyTmp, "-out", certTmp)
		if res["ok"] != true {
			res = runTimeout(20*time.Second, "openssl", "req", "-x509",
				"-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:prime256v1",
				"-nodes", "-days", "1095",
				"-subj", "/CN=RuOpenRay UI",
				"-keyout", keyTmp, "-out", certTmp)
		}
		if res["ok"] == true {
			return finalizeTLSFiles(certTmp, keyTmp, certPath, keyPath)
		}
	}
	for _, bin := range []string{"px5g-mbedtls", "px5g-wolfssl", "px5g"} {
		if !commandExists(bin) {
			continue
		}
		res := runTimeout(20*time.Second, bin, "selfsigned", "-days", "1095",
			"-newkey", "ec", "-key", keyTmp, "-out", certTmp, "-subj", "/CN=RuOpenRay UI")
		if res["ok"] == true {
			return finalizeTLSFiles(certTmp, keyTmp, certPath, keyPath)
		}
	}
	return fmt.Errorf("для автогенерации TLS-сертификата установите openssl-util или px5g, либо укажите RUOPENRAY_TLS_CERT и RUOPENRAY_TLS_KEY")
}

func finalizeTLSFiles(certTmp, keyTmp, certPath, keyPath string) error {
	if err := os.Chmod(keyTmp, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(certTmp, 0o644); err != nil {
		return err
	}
	if err := os.Rename(keyTmp, keyPath); err != nil {
		return err
	}
	return os.Rename(certTmp, certPath)
}

func (s *serverState) tlsSettingsPayload() map[string]any {
	uciAvailable := runtime.GOOS != "windows" && commandExists("uci")
	configuredEnabled := s.tlsConfigured()
	configuredCert := strings.TrimSpace(s.cfg.TLSCert)
	configuredKey := strings.TrimSpace(s.cfg.TLSKey)
	if uciAvailable {
		if raw := runTimeout(3*time.Second, "uci", "-q", "get", "ruopenray-ui.main.tls_enabled"); raw["ok"] == true {
			val := strings.ToLower(strings.TrimSpace(fmt.Sprint(raw["stdout"])))
			configuredEnabled = val == "1" || val == "true" || val == "yes" || val == "on"
		}
		if raw := runTimeout(3*time.Second, "uci", "-q", "get", "ruopenray-ui.main.tls_cert"); raw["ok"] == true {
			configuredCert = strings.TrimSpace(fmt.Sprint(raw["stdout"]))
		}
		if raw := runTimeout(3*time.Second, "uci", "-q", "get", "ruopenray-ui.main.tls_key"); raw["ok"] == true {
			configuredKey = strings.TrimSpace(fmt.Sprint(raw["stdout"]))
		}
	}
	certSource := "самоподписанный (авто)"
	if configuredCert != "" {
		certSource = configuredCert
	} else if !configuredEnabled && !s.tlsConfigured() {
		certSource = "не используется"
	}
	return map[string]any{
		"ok":              true,
		"active":          s.tlsConfigured(),
		"scheme":          s.serverScheme(),
		"enabled":         configuredEnabled,
		"certPath":        configuredCert,
		"keyPath":         configuredKey,
		"certSource":      certSource,
		"uciAvailable":    uciAvailable,
		"restartRequired": configuredEnabled != s.tlsConfigured(),
	}
}

func (s *serverState) saveTLSSettings(payload map[string]any) map[string]any {
	enabled, hasEnabled := payload["enabled"].(bool)
	if !hasEnabled {
		return map[string]any{"ok": false, "error": "Укажите параметр enabled (true/false)"}
	}
	certPath := strings.TrimSpace(trimmedPayloadString(payload, "certPath"))
	keyPath := strings.TrimSpace(trimmedPayloadString(payload, "keyPath"))
	if (certPath != "") != (keyPath != "") {
		return map[string]any{"ok": false, "error": "Укажите оба пути к сертификату и ключу или оставьте оба пустыми"}
	}
	if certPath != "" {
		if !filepath.IsAbs(certPath) || !filepath.IsAbs(keyPath) || strings.Contains(certPath, "..") || strings.Contains(keyPath, "..") {
			return map[string]any{"ok": false, "error": "Пути к сертификату и ключу должны быть абсолютными без .."}
		}
		if _, err := tls.LoadX509KeyPair(certPath, keyPath); err != nil {
			return map[string]any{"ok": false, "error": fmt.Sprintf("Не удалось проверить TLS-сертификат: %v", err)}
		}
	}
	if runtime.GOOS == "windows" || !commandExists("uci") {
		return map[string]any{"ok": false, "error": "Сохранение TLS из панели доступно на OpenWrt (через UCI). Вне OpenWrt задайте RUOPENRAY_TLS_ENABLED=1."}
	}
	flag := "0"
	if enabled {
		flag = "1"
	}
	steps := []map[string]any{
		runTimeout(5*time.Second, "uci", "set", "ruopenray-ui.main.tls_enabled="+flag),
	}
	if certPath != "" {
		steps = append(steps,
			runTimeout(5*time.Second, "uci", "set", "ruopenray-ui.main.tls_cert="+certPath),
			runTimeout(5*time.Second, "uci", "set", "ruopenray-ui.main.tls_key="+keyPath),
		)
	} else {
		_ = runTimeout(5*time.Second, "uci", "-q", "delete", "ruopenray-ui.main.tls_cert")
		_ = runTimeout(5*time.Second, "uci", "-q", "delete", "ruopenray-ui.main.tls_key")
	}
	commit := runTimeout(5*time.Second, "uci", "commit", "ruopenray-ui")
	steps = append(steps, commit)
	for _, st := range steps {
		if st["ok"] != true {
			return map[string]any{"ok": false, "error": "Не удалось сохранить настройки TLS в UCI", "steps": steps}
		}
	}
	out := s.tlsSettingsPayload()
	out["steps"] = steps
	if enabled {
		out["stdout"] = "HTTPS включён в UCI. Перезапустите сервис ruopenray-ui, чтобы открыть панель по https://."
	} else {
		out["stdout"] = "HTTPS отключён в UCI. Перезапустите сервис ruopenray-ui, чтобы вернуться на http://."
	}
	return out
}

package main

import (
	"crypto/tls"
	"fmt"
	"net"
	"os"
	"path/filepath"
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

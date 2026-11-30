package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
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
		if !validLocalTLSPair(certPath, keyPath, 30*24*time.Hour) {
			if err := generateSelfSignedTLSCert(certPath, keyPath, cfg.Host); err != nil {
				return nil, "", "", err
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

func validLocalTLSPair(certPath, keyPath string, minRemaining time.Duration) bool {
	pair, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil || len(pair.Certificate) == 0 {
		return false
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return false
	}
	now := time.Now()
	return now.After(leaf.NotBefore) && now.Add(minRemaining).Before(leaf.NotAfter)
}

func generateSelfSignedTLSCert(certPath, keyPath, bindHost string) error {
	if err := os.MkdirAll(filepath.Dir(certPath), 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
		return err
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	dnsNames := []string{"localhost", "ruopenray.lan", "openwrt.lan"}
	ipSet := map[string]net.IP{
		"127.0.0.1": net.ParseIP("127.0.0.1"),
		"::1":       net.ParseIP("::1"),
	}
	if host := strings.Trim(strings.TrimSpace(bindHost), "[]"); host != "" && host != "0.0.0.0" && host != "::" {
		if ip := net.ParseIP(host); ip != nil {
			ipSet[ip.String()] = ip
		} else {
			dnsNames = append(dnsNames, host)
		}
	}
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, addr := range addrs {
			if ipNet, ok := addr.(*net.IPNet); ok && ipNet.IP != nil && !ipNet.IP.IsMulticast() && !ipNet.IP.IsUnspecified() {
				ipSet[ipNet.IP.String()] = ipNet.IP
			}
		}
	}
	ips := make([]net.IP, 0, len(ipSet))
	for _, ip := range ipSet {
		ips = append(ips, ip)
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   "RuOpenRay UI",
			Organization: []string{"RuOpenRay Local Router UI"},
		},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.Add(3 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              dnsNames,
		IPAddresses:           ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	if err := writeFileAtomic(keyPath, keyPEM, 0o600); err != nil {
		return err
	}
	return writeFileAtomic(certPath, certPEM, 0o644)
}

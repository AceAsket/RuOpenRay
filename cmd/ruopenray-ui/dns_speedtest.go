package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

type dnsSpeedCandidate struct {
	ID       string
	Name     string
	Address  string
	Protocol string // "doh", "dot", "udp"
	Target   string // dial address or https URL
	Host     string // SNI for DoT
}

type dnsSpeedResult struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Address       string `json:"address"`
	Protocol      string `json:"protocol"`
	XraySupported bool   `json:"xraySupported"`
	OK            bool   `json:"ok"`
	LatencyMs     int64  `json:"latencyMs"`
	Answers       int    `json:"answers"`
	Error         string `json:"error,omitempty"`
}

var defaultDNSSpeedCandidates = []dnsSpeedCandidate{
	{ID: "cloudflare-doh", Name: "Cloudflare DoH", Address: "https://1.1.1.1/dns-query", Protocol: "doh", Target: "https://1.1.1.1/dns-query"},
	{ID: "google-doh", Name: "Google DoH", Address: "https://8.8.8.8/dns-query", Protocol: "doh", Target: "https://8.8.8.8/dns-query"},
	{ID: "quad9-doh", Name: "Quad9 DoH", Address: "https://9.9.9.9/dns-query", Protocol: "doh", Target: "https://9.9.9.9/dns-query"},
	{ID: "adguard-doh", Name: "AdGuard DoH", Address: "https://dns.adguard-dns.com/dns-query", Protocol: "doh", Target: "https://dns.adguard-dns.com/dns-query"},
	{ID: "cloudflare-dot", Name: "Cloudflare DoT", Address: "tls://1.1.1.1:853", Protocol: "dot", Target: "1.1.1.1:853", Host: "one.one.one.one"},
	{ID: "cloudflare-udp", Name: "Cloudflare UDP", Address: "1.1.1.1", Protocol: "udp", Target: "1.1.1.1:53"},
	{ID: "google-udp", Name: "Google UDP", Address: "8.8.8.8", Protocol: "udp", Target: "8.8.8.8:53"},
	{ID: "yandex-udp", Name: "Yandex UDP", Address: "77.88.8.8", Protocol: "udp", Target: "77.88.8.8:53"},
}

func buildDNSAQuery(domain string) ([]byte, uint16, error) {
	clean := strings.TrimSuffix(strings.TrimSpace(strings.ToLower(domain)), ".")
	if clean == "" {
		clean = "cloudflare.com"
	}
	if len(clean) > 253 {
		return nil, 0, fmt.Errorf("некорректный домен для DNS-проверки")
	}
	var idBytes [2]byte
	_, _ = rand.Read(idBytes[:])
	txID := binary.BigEndian.Uint16(idBytes[:])
	buf := bytes.NewBuffer(make([]byte, 0, 64))
	_ = binary.Write(buf, binary.BigEndian, txID)
	_ = binary.Write(buf, binary.BigEndian, uint16(0x0100)) // standard query, recursion desired
	_ = binary.Write(buf, binary.BigEndian, uint16(1))      // QDCOUNT = 1
	_ = binary.Write(buf, binary.BigEndian, uint16(0))      // ANCOUNT
	_ = binary.Write(buf, binary.BigEndian, uint16(0))      // NSCOUNT
	_ = binary.Write(buf, binary.BigEndian, uint16(0))      // ARCOUNT
	for _, label := range strings.Split(clean, ".") {
		if len(label) == 0 || len(label) > 63 {
			return nil, 0, fmt.Errorf("некорректный домен для DNS-проверки")
		}
		buf.WriteByte(byte(len(label)))
		buf.WriteString(label)
	}
	buf.WriteByte(0)
	_ = binary.Write(buf, binary.BigEndian, uint16(1)) // QTYPE A
	_ = binary.Write(buf, binary.BigEndian, uint16(1)) // QCLASS IN
	if buf.Len() > 65535 {
		return nil, 0, fmt.Errorf("некорректный домен для DNS-проверки")
	}
	return buf.Bytes(), txID, nil
}

func parseDNSResponseAnswers(resp []byte, expectedID uint16) (int, error) {
	if len(resp) < 12 {
		return 0, fmt.Errorf("короткий ответ DNS")
	}
	gotID := binary.BigEndian.Uint16(resp[0:2])
	if gotID != expectedID {
		return 0, fmt.Errorf("несовпадение ID ответа DNS")
	}
	flags := binary.BigEndian.Uint16(resp[2:4])
	if flags&0x8000 == 0 {
		return 0, fmt.Errorf("получен запрос вместо ответа")
	}
	rcode := flags & 0x000f
	if rcode != 0 {
		return 0, fmt.Errorf("DNS rcode %d", rcode)
	}
	return int(binary.BigEndian.Uint16(resp[6:8])), nil
}

func probeDNSCandidate(ctx context.Context, c dnsSpeedCandidate, domain string) dnsSpeedResult {
	res := dnsSpeedResult{
		ID:            c.ID,
		Name:          c.Name,
		Address:       c.Address,
		Protocol:      c.Protocol,
		XraySupported: c.Protocol != "dot",
	}
	query, txID, err := buildDNSAQuery(domain)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	start := time.Now()
	var resp []byte
	switch c.Protocol {
	case "udp":
		d := net.Dialer{Timeout: 2500 * time.Millisecond}
		conn, err := d.DialContext(ctx, "udp", c.Target)
		if err != nil {
			res.Error = err.Error()
			return res
		}
		defer conn.Close()
		defer context.AfterFunc(ctx, func() { _ = conn.Close() })()
		_ = conn.SetDeadline(time.Now().Add(2500 * time.Millisecond))
		if _, err := conn.Write(query); err != nil {
			res.Error = err.Error()
			return res
		}
		buf := make([]byte, 1500)
		n, err := conn.Read(buf)
		if err != nil {
			res.Error = err.Error()
			return res
		}
		resp = buf[:n]
	case "dot":
		d := &net.Dialer{Timeout: 2500 * time.Millisecond}
		dialer := tls.Dialer{NetDialer: d, Config: &tls.Config{
			ServerName: c.Host,
			MinVersion: tls.VersionTLS12,
		}}
		conn, err := dialer.DialContext(ctx, "tcp", c.Target)
		if err != nil {
			res.Error = err.Error()
			return res
		}
		defer conn.Close()
		defer context.AfterFunc(ctx, func() { _ = conn.Close() })()
		_ = conn.SetDeadline(time.Now().Add(2500 * time.Millisecond))
		framed := make([]byte, 2+len(query))
		binary.BigEndian.PutUint16(framed[0:2], uint16(len(query)))
		copy(framed[2:], query)
		if _, err := conn.Write(framed); err != nil {
			res.Error = err.Error()
			return res
		}
		lenBuf := make([]byte, 2)
		if _, err := io.ReadFull(conn, lenBuf); err != nil {
			res.Error = err.Error()
			return res
		}
		size := int(binary.BigEndian.Uint16(lenBuf))
		if size < 12 || size > 4096 {
			res.Error = "некорректный размер ответа DoT"
			return res
		}
		resp = make([]byte, size)
		if _, err := io.ReadFull(conn, resp); err != nil {
			res.Error = err.Error()
			return res
		}
	case "doh":
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Target, bytes.NewReader(query))
		if err != nil {
			res.Error = err.Error()
			return res
		}
		req.Header.Set("Content-Type", "application/dns-message")
		req.Header.Set("Accept", "application/dns-message")
		client := &http.Client{Timeout: 2800 * time.Millisecond}
		httpResp, err := client.Do(req)
		if err != nil {
			res.Error = err.Error()
			return res
		}
		defer httpResp.Body.Close()
		if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
			res.Error = fmt.Sprintf("HTTP %d", httpResp.StatusCode)
			return res
		}
		resp, err = io.ReadAll(io.LimitReader(httpResp.Body, 4096))
		if err != nil {
			res.Error = err.Error()
			return res
		}
	default:
		res.Error = "неподдерживаемый протокол"
		return res
	}
	elapsed := time.Since(start).Milliseconds()
	if elapsed < 1 {
		elapsed = 1
	}
	answers, err := parseDNSResponseAnswers(resp, txID)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	res.OK = true
	res.LatencyMs = elapsed
	res.Answers = answers
	return res
}

func runDNSSpeedTest(ctx context.Context, candidates []dnsSpeedCandidate, domain string) []dnsSpeedResult {
	if len(candidates) == 0 {
		candidates = defaultDNSSpeedCandidates
	}
	results := make([]dnsSpeedResult, len(candidates))
	var wg sync.WaitGroup
	for i, c := range candidates {
		wg.Add(1)
		go func(idx int, cand dnsSpeedCandidate) {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			results[idx] = probeDNSCandidate(cctx, cand, domain)
		}(i, c)
	}
	wg.Wait()
	sort.Slice(results, func(i, j int) bool {
		if results[i].OK != results[j].OK {
			return results[i].OK
		}
		if results[i].OK {
			if results[i].LatencyMs != results[j].LatencyMs {
				return results[i].LatencyMs < results[j].LatencyMs
			}
		}
		return results[i].Name < results[j].Name
	})
	return results
}

func (s *serverState) handleDNSSpeedTestAPI(w http.ResponseWriter, r *http.Request) {
	payload, _ := readJSON(w, r)
	domain := trimmedPayloadString(payload, "domain")
	if domain == "" {
		domain = "cloudflare.com"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	results := runDNSSpeedTest(ctx, defaultDNSSpeedCandidates, domain)
	writeJSON(w, 200, map[string]any{
		"ok":       true,
		"domain":   domain,
		"testedAt": time.Now().UTC().Format(time.RFC3339),
		"results":  results,
	})
}

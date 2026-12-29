package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) {
	return c.r.Read(p)
}

func (s *serverState) httpOutboundProbe(outbound map[string]any, probeURL string, timeoutMs int, attempts int) (int64, bool, error) {
	return s.httpOutboundProbeStatus(outbound, probeURL, timeoutMs, attempts, false)
}

func (s *serverState) httpOutboundProbeStatus(outbound map[string]any, probeURL string, timeoutMs int, attempts int, strict bool) (int64, bool, error) {
	all, err := s.isolatedProbeOutbounds(outbound)
	if err != nil {
		return 0, false, err
	}
	return s.httpOutboundProbeStatusWithConfig(outbound, all, probeURL, timeoutMs, attempts, strict)
}

// Default diagnostics resolve the selected outbound's dependencies against the
// active config. Callers with a captured config use runtimeProbeOutbounds
// directly so their snapshot takes priority over later active-config changes.
func (s *serverState) isolatedProbeOutbounds(outbound map[string]any) ([]any, error) {
	cfg, _ := s.readActiveConfig()
	return runtimeProbeOutbounds(outbound, asArray(cfg["outbounds"]))
}

func (s *serverState) httpOutboundProbeStatusWithConfig(outbound map[string]any, all []any, probeURL string, timeoutMs int, attempts int, strict bool) (int64, bool, error) {
	return s.httpOutboundProbeStatusWithContext(context.Background(), outbound, all, probeURL, timeoutMs, attempts, strict)
}

func (s *serverState) httpOutboundProbeStatusWithContext(parent context.Context, outbound map[string]any, all []any, probeURL string, timeoutMs int, attempts int, strict bool) (int64, bool, error) {
	return s.httpOutboundSamples(parent, outbound, all, probeURL, timeoutMs, max(1, attempts)+1, strict)
}

func (s *serverState) httpOutboundSamples(parent context.Context, outbound map[string]any, all []any, probeURL string, timeoutMs, totalSamples int, strict bool) (int64, bool, error) {
	if err := parent.Err(); err != nil {
		return 0, false, err
	}
	outs, err := runtimeProbeOutbounds(outbound, all)
	if err != nil {
		return 0, false, err
	}
	port, err := freeLocalPort()
	if err != nil {
		return 0, false, err
	}
	config := map[string]any{
		"log": map[string]any{"loglevel": "warning"},
		"inbounds": []any{map[string]any{
			"tag": "ruopenray-probe", "listen": "127.0.0.1", "port": port, "protocol": "socks", "settings": map[string]any{"auth": "noauth", "udp": false},
		}},
		"outbounds": outs,
	}
	dir := filepath.Join(s.cfg.DataDir, "checks")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, false, err
	}
	file, err := os.CreateTemp(dir, "outbound-*.json")
	if err != nil {
		return 0, false, err
	}
	path := file.Name()
	if err := s.encodeProbeConfig(file, config); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return 0, false, err
	}
	_ = file.Close()
	defer os.Remove(path)

	ctx, cancel := context.WithTimeout(parent, time.Duration(timeoutMs*(totalSamples+2))*time.Millisecond+5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "xray", "run", "-config", path)
	cmd.Env = s.xrayEnv()
	var stderr probeLogBuffer
	cmd.Stdout = &stderr
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return 0, false, err
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()
	if err := waitTCPPort("127.0.0.1", port, 2500); err != nil {
		if ctx.Err() != nil {
			return 0, false, ctx.Err()
		}
		detail := strings.TrimSpace(stderr.String())
		if detail != "" {
			return 0, false, fmt.Errorf("%w: %s", err, lastLine(detail))
		}
		return 0, false, err
	}

	// Carry HTTP directly over the tunnel. Xray's plain HTTP inbound closes the
	// origin connection after each response and can replace a short WebSocket
	// response with a synthetic 503 when the remote stream closes.
	proxyURL, _ := url.Parse(fmt.Sprintf("socks5://127.0.0.1:%d", port))
	client := &http.Client{
		Timeout: time.Duration(timeoutMs) * time.Millisecond,
		Transport: &http.Transport{
			Proxy: http.ProxyURL(proxyURL),
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
			},
		},
	}
	defer client.CloseIdleConnections()
	if strict {
		client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	}
	var best int64
	var warmBest int64
	measuredSuccess, warmSuccess := false, false
	var lastErr error
	for attempt := 0; attempt < totalSamples; attempt++ {
		if ctx.Err() != nil {
			lastErr = ctx.Err()
			break
		}
		measured := totalSamples == 1 || attempt > 0
		req, err := newProbeHTTPRequest(probeURL)
		if err != nil {
			return 0, false, err
		}
		started := time.Now()
		resp, err := client.Do(req.WithContext(ctx))
		latency := time.Since(started).Milliseconds()
		if err == nil {
			n, readErr := io.Copy(io.Discard, io.LimitReader(resp.Body, (64<<10)+1))
			_ = resp.Body.Close()
			if readErr != nil {
				lastErr = readErr
				continue
			}
			if n > 64<<10 {
				lastErr = fmt.Errorf("проверочный ответ превышает 64 КиБ; полное чтение не подтверждено")
				continue
			}
			if (!strict && resp.StatusCode < 500) || (strict && resp.StatusCode >= 200 && resp.StatusCode < 300) {
				if !measured {
					if !warmSuccess || latency < warmBest {
						warmBest = latency
					}
					warmSuccess = true
					lastErr = nil
					continue
				}
				if !measuredSuccess || latency < best {
					best = latency
				}
				measuredSuccess = true
				lastErr = nil
				continue
			}
			lastErr = fmt.Errorf("HTTP status %d", resp.StatusCode)
			continue
		}
		lastErr = err
	}
	if measuredSuccess {
		return best, true, nil
	}
	if warmSuccess {
		return warmBest, true, nil
	}
	if lastErr != nil {
		if detail := strings.TrimSpace(stderr.String()); detail != "" {
			return 0, false, fmt.Errorf("%w: %s", lastErr, detail)
		}
	}
	return 0, false, lastErr
}

func (s *serverState) httpOutboundReadProbe(outbound map[string]any, probeURL string, timeoutMs int, readLimit int64) map[string]any {
	if timeoutMs < 1000 {
		timeoutMs = 1000
	}
	if timeoutMs > 15000 {
		timeoutMs = 15000
	}
	if readLimit < 1 {
		readLimit = dpiLargeReadBytes
	}
	outs, err := s.isolatedProbeOutbounds(outbound)
	if err != nil {
		return dpiAnnotate("http", map[string]any{"ok": false, "targetBytes": readLimit, "error": err.Error()})
	}
	port, err := freeLocalPort()
	if err != nil {
		return dpiAnnotate("http", map[string]any{"ok": false, "targetBytes": readLimit, "error": err.Error()})
	}
	config := map[string]any{
		"log": map[string]any{"loglevel": "warning"},
		"inbounds": []any{map[string]any{
			"tag": "ruopenray-probe", "listen": "127.0.0.1", "port": port, "protocol": "http", "settings": map[string]any{},
		}},
		"outbounds": outs,
	}
	dir := filepath.Join(s.cfg.DataDir, "checks")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return dpiAnnotate("http", map[string]any{"ok": false, "targetBytes": readLimit, "error": err.Error()})
	}
	file, err := os.CreateTemp(dir, "outbound-read-*.json")
	if err != nil {
		return dpiAnnotate("http", map[string]any{"ok": false, "targetBytes": readLimit, "error": err.Error()})
	}
	path := file.Name()
	if err := s.encodeProbeConfig(file, config); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return dpiAnnotate("http", map[string]any{"ok": false, "targetBytes": readLimit, "error": err.Error()})
	}
	_ = file.Close()
	defer os.Remove(path)

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutMs*3)*time.Millisecond+5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "xray", "run", "-config", path)
	cmd.Env = s.xrayEnv()
	var stderr probeLogBuffer
	cmd.Stdout = &stderr
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return dpiAnnotate("http", map[string]any{"ok": false, "targetBytes": readLimit, "error": err.Error()})
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()
	if err := waitTCPPort("127.0.0.1", port, 2500); err != nil {
		if detail := strings.TrimSpace(stderr.String()); detail != "" {
			err = fmt.Errorf("%w: %s", err, lastLine(detail))
		}
		return dpiAnnotate("http", map[string]any{"ok": false, "targetBytes": readLimit, "error": err.Error()})
	}

	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", port))
	client := &http.Client{
		Timeout: time.Duration(timeoutMs) * time.Millisecond,
		Transport: &http.Transport{
			Proxy: http.ProxyURL(proxyURL),
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
			},
		},
	}
	defer client.CloseIdleConnections()
	req, err := newProbeHTTPRequest(probeURL)
	if err != nil {
		return dpiAnnotate("http", map[string]any{"ok": false, "targetBytes": readLimit, "error": err.Error()})
	}
	started := time.Now()
	resp, err := client.Do(req)
	latency := time.Since(started).Milliseconds()
	if err != nil {
		if detail := strings.TrimSpace(stderr.String()); detail != "" {
			err = fmt.Errorf("%w: %s", err, lastLine(detail))
		}
		return dpiAnnotate("http", map[string]any{"ok": false, "latencyMs": latency, "targetBytes": readLimit, "error": err.Error()})
	}
	defer resp.Body.Close()
	copied, readErr := io.Copy(io.Discard, io.LimitReader(resp.Body, readLimit))
	result := map[string]any{
		"ok":          readErr == nil && resp.StatusCode < 500,
		"status":      resp.StatusCode,
		"latencyMs":   latency,
		"bytes":       copied,
		"targetBytes": readLimit,
	}
	if readErr != nil {
		result["error"] = readErr.Error()
	} else if resp.StatusCode >= 500 {
		result["error"] = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	return dpiAnnotate("http", result)
}

func (s *serverState) withOutboundHTTPProbeClient(outbound map[string]any, timeoutMs int, task func(*http.Client, *probeLogBuffer) map[string]any) map[string]any {
	if timeoutMs < 1000 {
		timeoutMs = 1000
	}
	if timeoutMs > 15000 {
		timeoutMs = 15000
	}
	outs, err := s.isolatedProbeOutbounds(outbound)
	if err != nil {
		return dpiAnnotate("http", map[string]any{"ok": false, "error": err.Error()})
	}
	port, err := freeLocalPort()
	if err != nil {
		return dpiAnnotate("http", map[string]any{"ok": false, "error": err.Error()})
	}
	config := map[string]any{
		"log": map[string]any{"loglevel": "warning"},
		"inbounds": []any{map[string]any{
			"tag": "ruopenray-probe", "listen": "127.0.0.1", "port": port, "protocol": "http", "settings": map[string]any{},
		}},
		"outbounds": outs,
	}
	dir := filepath.Join(s.cfg.DataDir, "checks")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return dpiAnnotate("http", map[string]any{"ok": false, "error": err.Error()})
	}
	file, err := os.CreateTemp(dir, "outbound-http-*.json")
	if err != nil {
		return dpiAnnotate("http", map[string]any{"ok": false, "error": err.Error()})
	}
	path := file.Name()
	if err := s.encodeProbeConfig(file, config); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return dpiAnnotate("http", map[string]any{"ok": false, "error": err.Error()})
	}
	_ = file.Close()
	defer os.Remove(path)

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutMs*5)*time.Millisecond+8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "xray", "run", "-config", path)
	cmd.Env = s.xrayEnv()
	var stderr probeLogBuffer
	cmd.Stdout = &stderr
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return dpiAnnotate("http", map[string]any{"ok": false, "error": err.Error()})
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()
	if err := waitTCPPort("127.0.0.1", port, 2500); err != nil {
		if detail := strings.TrimSpace(stderr.String()); detail != "" {
			err = fmt.Errorf("%w: %s", err, lastLine(detail))
		}
		return dpiAnnotate("http", map[string]any{"ok": false, "error": err.Error()})
	}

	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", port))
	client := &http.Client{
		Timeout: time.Duration(timeoutMs) * time.Millisecond,
		Transport: &http.Transport{
			Proxy: http.ProxyURL(proxyURL),
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
			},
		},
	}
	defer client.CloseIdleConnections()
	return task(client, &stderr)
}

func (s *serverState) httpOutboundReadProbeSet(outbound map[string]any, probeURL string, timeoutMs int) map[string]any {
	return s.withOutboundHTTPProbeClient(outbound, timeoutMs, func(client *http.Client, stderr *probeLogBuffer) map[string]any {
		return dpiReadProbeSet(func(size int64) map[string]any {
			result := dpiHTTPReadWithClient(client, probeURL, size)
			if !boolPayload(result, "ok", false) {
				if detail := strings.TrimSpace(stderr.String()); detail != "" && strings.TrimSpace(fmt.Sprint(result["error"])) != "" {
					result["error"] = fmt.Sprintf("%s: %s", result["error"], lastLine(detail))
				}
			}
			return result
		})
	})
}

func (s *serverState) httpOutboundRedirectProbe(outbound map[string]any, probeURL string, timeoutMs int) map[string]any {
	return s.withOutboundHTTPProbeClient(outbound, timeoutMs, func(client *http.Client, stderr *probeLogBuffer) map[string]any {
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		}
		result := dpiRedirectProbeWithClient(client, probeURL)
		if !boolPayload(result, "ok", false) {
			if detail := strings.TrimSpace(stderr.String()); detail != "" && strings.TrimSpace(fmt.Sprint(result["error"])) != "" {
				result["error"] = fmt.Sprintf("%s: %s", result["error"], lastLine(detail))
			}
		}
		return result
	})
}

func newProbeHTTPRequest(rawURL string) (*http.Request, error) {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; RuOpenRay/"+appVersion+"; +https://github.com/AceAsket/RuOpenRay)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "ru,en;q=0.8")
	req.Header.Set("Cache-Control", "no-cache")
	return req, nil
}

func (s *serverState) tcpOutboundProbe(outbound map[string]any, host string, targetPort string, timeoutMs int, attempts int) (int64, bool, error) {
	outs, err := s.isolatedProbeOutbounds(outbound)
	if err != nil {
		return 0, false, err
	}
	port, err := freeLocalPort()
	if err != nil {
		return 0, false, err
	}
	config := map[string]any{
		"log": map[string]any{"loglevel": "warning"},
		"inbounds": []any{map[string]any{
			"tag": "ruopenray-probe", "listen": "127.0.0.1", "port": port, "protocol": "http", "settings": map[string]any{},
		}},
		"outbounds": outs,
	}
	dir := filepath.Join(s.cfg.DataDir, "checks")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, false, err
	}
	file, err := os.CreateTemp(dir, "outbound-tcp-*.json")
	if err != nil {
		return 0, false, err
	}
	path := file.Name()
	if err := s.encodeProbeConfig(file, config); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return 0, false, err
	}
	_ = file.Close()
	defer os.Remove(path)

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutMs*(attempts+2))*time.Millisecond+5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "xray", "run", "-config", path)
	cmd.Env = s.xrayEnv()
	var stderr probeLogBuffer
	cmd.Stdout = &stderr
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return 0, false, err
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()
	if err := waitTCPPort("127.0.0.1", port, 2500); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail != "" {
			return 0, false, fmt.Errorf("%w: %s", err, lastLine(detail))
		}
		return 0, false, err
	}

	samples := attempts
	if samples < 1 {
		samples = 1
	}
	totalSamples := samples + 1
	target := net.JoinHostPort(host, targetPort)
	best, warmBest := int64(-1), int64(-1)
	var lastErr error
	for attempt := 0; attempt < totalSamples; attempt++ {
		measured := attempt > 0
		started := time.Now()
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", fmt.Sprint(port)), time.Duration(timeoutMs)*time.Millisecond)
		if err != nil {
			lastErr = err
			continue
		}
		_ = conn.SetDeadline(time.Now().Add(time.Duration(timeoutMs) * time.Millisecond))
		_, _ = fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", target, target)
		reader := bufio.NewReader(conn)
		line, readErr := reader.ReadString('\n')
		connectOK := readErr == nil && strings.Contains(line, " 200 ")
		if connectOK {
			for headerCount := 0; headerCount < 64; headerCount++ {
				hdr, err := reader.ReadString('\n')
				if err != nil {
					readErr = err
					connectOK = false
					break
				}
				if hdr == "\r\n" || hdr == "\n" {
					break
				}
			}
		}
		if connectOK {
			if targetPort == "443" {
				tlsConn := tls.Client(&bufferedConn{Conn: conn, r: reader}, &tls.Config{ServerName: host, InsecureSkipVerify: true, MinVersion: tls.VersionTLS12})
				readErr = tlsConn.Handshake()
			} else if targetPort == "80" {
				_, _ = fmt.Fprintf(conn, "HEAD / HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", host)
				line, readErr = reader.ReadString('\n')
				if readErr == nil && !strings.Contains(line, "HTTP/") {
					readErr = errors.New(strings.TrimSpace(line))
				}
			}
		}
		_ = conn.Close()
		latency := time.Since(started).Milliseconds()
		if readErr == nil && connectOK {
			if !measured {
				warmBest = latency
				continue
			}
			if best < 0 || latency < best {
				best = latency
			}
			continue
		}
		if readErr != nil {
			lastErr = readErr
		} else {
			lastErr = errors.New(strings.TrimSpace(line))
		}
	}
	if best >= 0 {
		return best, true, nil
	}
	if warmBest >= 0 {
		return warmBest, true, nil
	}
	return 0, false, lastErr
}

func directEndpointTCPProbe(ctx context.Context, address string, portValue int, timeoutMs int, attempts int) (int64, bool, error) {
	if address == "" || portValue <= 0 {
		return 0, false, errors.New("Нет endpoint для проверки TCP")
	}
	samples := attempts
	if samples < 1 {
		samples = 1
	}
	totalSamples := samples + 1
	target := net.JoinHostPort(address, fmt.Sprint(portValue))
	var best int64
	var warmBest int64
	measuredSuccess, warmSuccess := false, false
	var lastErr error
	for attempt := 0; attempt < totalSamples; attempt++ {
		if ctx.Err() != nil {
			lastErr = ctx.Err()
			break
		}
		measured := attempt > 0
		started := time.Now()
		conn, err := dialTCPPreferIPv4Context(ctx, target, time.Duration(timeoutMs)*time.Millisecond)
		latency := time.Since(started).Milliseconds()
		if err == nil {
			_ = conn.Close()
			if !measured {
				warmBest, warmSuccess = latency, true
				continue
			}
			if !measuredSuccess || latency < best {
				best = latency
			}
			measuredSuccess = true
			continue
		}
		lastErr = err
	}
	if measuredSuccess {
		return best, true, nil
	}
	if warmSuccess {
		return warmBest, true, nil
	}
	return 0, false, lastErr
}

func dialTCPPreferIPv4(address string, timeout time.Duration) (net.Conn, error) {
	return dialTCPPreferIPv4Context(context.Background(), address, timeout)
}

func dialTCPPreferIPv4Context(ctx context.Context, address string, timeout time.Duration) (net.Conn, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	network := "tcp4"
	if ip := net.ParseIP(host); ip != nil && ip.To4() == nil {
		network = "tcp"
	}
	dialer := net.Dialer{Timeout: timeout}
	return dialer.DialContext(ctx, network, address)
}

func freeLocalPort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port, nil
}

func waitTCPPort(host string, port int, timeoutMs int) error {
	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	address := net.JoinHostPort(host, fmt.Sprint(port))
	var lastErr error
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", address, 150*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		lastErr = err
		time.Sleep(100 * time.Millisecond)
	}
	if lastErr != nil {
		return lastErr
	}
	return fmt.Errorf("probe HTTP inbound did not start")
}

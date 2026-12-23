package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Overridden only by safe_http_test.go so httptest.NewServer on 127.0.0.1 works in unit tests.
var allowLoopbackExternalHTTP = false

func isDisallowedExternalIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsPrivate() || (ip.To4() != nil && ip.To4()[0] == 100 && ip.To4()[1]&0xc0 == 0x40) {
		return true
	}
	if ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return true
	}
	if !allowLoopbackExternalHTTP && ip.IsLoopback() {
		return true
	}
	return false
}

func validateExternalURL(rawURL string, requireHTTPS bool) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Host == "" {
		return nil, errors.New("некорректный URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if requireHTTPS {
		if scheme != "https" {
			return nil, errors.New("требуется HTTPS URL")
		}
	} else if scheme != "http" && scheme != "https" {
		return nil, errors.New("поддерживаются только http и https URL")
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if host == "" {
		return nil, errors.New("некорректный хост URL")
	}
	if !allowLoopbackExternalHTTP && (host == "localhost" || strings.HasSuffix(host, ".localhost")) {
		return nil, errors.New("локальные адреса запрещены для внешних запросов")
	}
	if ip := net.ParseIP(host); ip != nil && isDisallowedExternalIP(ip) {
		return nil, errors.New("локальные и link-local IP запрещены для внешних запросов")
	}
	return parsed, nil
}

func safeExternalDialContext(resolver *net.Resolver, dialTimeout time.Duration) func(context.Context, string, string) (net.Conn, error) {
	if dialTimeout <= 0 {
		dialTimeout = 15 * time.Second
	}
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		if ip := net.ParseIP(host); ip != nil {
			if isDisallowedExternalIP(ip) {
				return nil, fmt.Errorf("запрещённый адрес назначения: %s", ip.String())
			}
			dialer := net.Dialer{Timeout: dialTimeout}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		}
		res := resolver
		if res == nil {
			res = net.DefaultResolver
		}
		ips, err := res.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		var lastErr error
		allowedCount := 0
		for _, item := range ips {
			if isDisallowedExternalIP(item.IP) {
				continue
			}
			allowedCount++
			dialer := net.Dialer{Timeout: dialTimeout}
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(item.IP.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		if allowedCount == 0 {
			return nil, fmt.Errorf("адрес %s разрешается в запрещённый локальный IP", host)
		}
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, fmt.Errorf("не удалось подключиться к %s", host)
	}
}

func newSafeExternalHTTPClient(timeout time.Duration, requireHTTPS bool, resolver *net.Resolver) (*http.Client, func()) {
	transport := &http.Transport{
		Proxy:       nil,
		DialContext: safeExternalDialContext(resolver, 15*time.Second),
	}
	client := &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 0 && via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https" {
				return errors.New("переход с HTTPS на HTTP запрещён")
			}
			if len(via) >= 5 {
				return errors.New("слишком много перенаправлений")
			}
			if _, err := validateExternalURL(req.URL.String(), requireHTTPS); err != nil {
				return err
			}
			if len(via) > 0 && (via[0].URL.Scheme != req.URL.Scheme || !strings.EqualFold(via[0].URL.Host, req.URL.Host)) {
				for _, header := range []string{"Authorization", "X-Hwid", "X-Device-Os", "X-Ver-Os", "X-Device-Model"} {
					req.Header.Del(header)
				}
			}
			return nil
		},
	}
	return client, transport.CloseIdleConnections
}

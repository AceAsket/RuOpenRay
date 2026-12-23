package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

type runtimeHealthCheck struct {
	OK       bool                       `json:"ok"`
	Detail   string                     `json:"detail,omitempty"`
	Attempts []subscriptionProbeAttempt `json:"attempts,omitempty"`
}
type runtimeHealth struct {
	Checks       map[string]runtimeHealthCheck `json:"checks"`
	Scope        string                        `json:"scope"`
	UncheckedVPN int                           `json:"uncheckedVPN,omitempty"`
}

func runtimeProbeOutbounds(selected map[string]any, all []any) ([]any, error) {
	pool := ensureFragmentOutbounds(append(append([]any{}, all...), selected))
	result := []any{selected}
	seen := map[string]bool{fmt.Sprint(selected["tag"]): true}
	for i := 0; i < len(result); i++ {
		o := mapValue(result[i])
		for _, dep := range []any{mapValue(mapValue(o["streamSettings"])["sockopt"])["dialerProxy"], mapValue(o["proxySettings"])["tag"]} {
			tag, _ := dep.(string)
			if tag == "" || seen[tag] {
				continue
			}
			found := false
			for _, item := range pool {
				if mapValue(item)["tag"] == tag {
					seen[tag] = true
					result = append(result, item)
					found = true
					break
				}
			}
			if !found {
				return nil, fmt.Errorf("не найден зависимый выход пробного туннеля")
			}
		}
	}
	return result, nil
}

func runtimeHealthVPNs(cfg map[string]any) []map[string]any {
	referenced := map[string]bool{}
	outs := anySlice(cfg["outbounds"])
	if len(outs) > 0 {
		referenced[fmt.Sprint(mapValue(outs[0])["tag"])] = true
	}
	for _, item := range anySlice(mapValue(cfg["routing"])["rules"]) {
		if tag, ok := mapValue(item)["outboundTag"].(string); ok {
			referenced[tag] = true
		}
	}
	for _, b := range anySlice(mapValue(cfg["routing"])["balancers"]) {
		if fallback, ok := mapValue(b)["fallbackTag"].(string); ok && fallback != "" {
			referenced[fallback] = true
		}
		for _, prefix := range stringList(mapValue(b)["selector"]) {
			for _, o := range outs {
				tag, _ := mapValue(o)["tag"].(string)
				if strings.HasPrefix(tag, prefix) {
					referenced[tag] = true
				}
			}
		}
	}
	var selected []map[string]any
	for _, item := range outs {
		o := mapValue(item)
		tag, _ := o["tag"].(string)
		proto, _ := o["protocol"].(string)
		if referenced[tag] && tag != "" && proto != "freedom" && proto != "blackhole" && proto != "dns" && proto != "loopback" {
			selected = append(selected, o)
		}
	}
	return selected
}

func runtimeHealthProxy(cfg map[string]any) *url.URL {
	for _, item := range anySlice(cfg["inbounds"]) {
		ib := mapValue(item)
		proto, _ := ib["protocol"].(string)
		settings := mapValue(ib["settings"])
		if proto != "http" && proto != "socks" {
			continue
		}
		if len(anySlice(settings["accounts"])) > 0 || (proto == "socks" && settings["auth"] == "password") {
			continue
		}
		listen, _ := ib["listen"].(string)
		if listen == "" || listen == "0.0.0.0" {
			listen = "127.0.0.1"
		}
		if listen == "::" {
			listen = "::1"
		}
		ip := net.ParseIP(listen)
		if ip == nil || !ip.IsLoopback() {
			continue
		}
		port := intPayload(ib, "port", 0)
		if port < 1 || port > 65535 {
			continue
		}
		if proto == "socks" {
			proto = "socks5"
		}
		proxy, err := url.Parse(proto + "://" + net.JoinHostPort(listen, fmt.Sprint(port)))
		if err == nil {
			return proxy
		}
	}
	return nil
}

func (s *serverState) captureRuntimeHealth(cfg map[string]any) runtimeHealth {
	result := runtimeHealth{Checks: map[string]runtimeHealthCheck{}, Scope: "DNS localhost:53, HTTP/SOCKS через работающий локальный вход при его наличии и отдельные проверки VPN-транспортов; LAN/TPROXY здесь не проверяется"}
	if runtime.GOOS != "linux" || s.cfg.ServiceName != "xray" || !commandExists("/etc/init.d/xray") {
		return result
	}
	var mu sync.Mutex
	var group sync.WaitGroup
	limit := make(chan struct{}, 2)
	add := func(key string, task func() runtimeHealthCheck) {
		group.Add(1)
		go func() {
			defer group.Done()
			limit <- struct{}{}
			defer func() { <-limit }()
			v := task()
			mu.Lock()
			result.Checks[key] = v
			mu.Unlock()
		}()
	}
	add("dns", func() runtimeHealthCheck {
		resolver := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, "127.0.0.1:53")
		}}
		return runtimeDNSCheck(func(host string) ([]net.IPAddr, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 1800*time.Millisecond)
			defer cancel()
			ips, err := resolver.LookupIPAddr(ctx, host)
			return ips, err
		})
	})
	probeHTTP := func(proxy *url.URL) runtimeHealthCheck {
		transport := &http.Transport{Proxy: nil}
		if proxy != nil {
			transport.Proxy = http.ProxyURL(proxy)
		}
		defer transport.CloseIdleConnections()
		client := &http.Client{Timeout: 1800 * time.Millisecond, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		for _, target := range subscriptionProbeTargets("") {
			ctx, cancel := context.WithTimeout(context.Background(), 1800*time.Millisecond)
			sample := tlsStabilitySample(ctx, client, target)
			cancel()
			if sample["ok"] == true && sample["bodyComplete"] == true {
				return runtimeHealthCheck{OK: true}
			}
		}
		return runtimeHealthCheck{Detail: "два HTTPS-адреса не передали полный контрольный ответ"}
	}
	add("wan-control", runtimeWANControl)
	if proxy := runtimeHealthProxy(cfg); proxy != nil {
		add("live-proxy", func() runtimeHealthCheck { return probeHTTP(proxy) })
	}
	selected := runtimeHealthVPNs(cfg)
	if len(selected) > 4 {
		result.UncheckedVPN = len(selected) - 4
		selected = selected[:4]
	}
	for _, outbound := range selected {
		o := outbound
		tag := fmt.Sprint(o["tag"])
		add("vpn:"+tag, func() runtimeHealthCheck {
			_, ok, attempts, _ := runSubscriptionProbes(subscriptionProbeTargets(""), func(target string) (int64, bool, error) {
				return s.httpOutboundProbeStatusWithConfig(o, anySlice(cfg["outbounds"]), target, 1800, 1, true)
			})
			return runtimeHealthCheck{OK: ok, Attempts: attempts}
		})
	}
	group.Wait()
	return result
}

func runtimeDNSCheck(lookup func(string) ([]net.IPAddr, error)) runtimeHealthCheck {
	positive := false
	for _, host := range []string{"example.com", "cloudflare.com"} {
		ips, err := lookup(host)
		if err == nil && len(ips) > 0 {
			positive = true
			break
		}
	}
	if !positive {
		return runtimeHealthCheck{Detail: "DNS не разрешил два известных домена"}
	}
	// A cached positive answer alone cannot establish working upstream DNS.
	nonce := randomToken()[:12]
	for _, base := range []string{"example.com", "iana.org"} {
		ips, err := lookup(nonce + "." + base)
		if err == nil && len(ips) > 0 {
			return runtimeHealthCheck{OK: true}
		}
		if dns, ok := err.(*net.DNSError); ok && dns.IsNotFound {
			return runtimeHealthCheck{OK: true}
		}
	}
	return runtimeHealthCheck{Detail: "Кеш отвечает, но два свежих DNS-запроса не завершились"}
}

// IP-literal HTTPS keeps the WAN control independent of the DNS service being
// tested. Otherwise a DNS regression would masquerade as a general WAN outage.
func runtimeWANControl() runtimeHealthCheck {
	transport := &http.Transport{Proxy: nil}
	defer transport.CloseIdleConnections()
	client := &http.Client{Timeout: 1800 * time.Millisecond, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, target := range []string{"https://1.1.1.1/cdn-cgi/trace", "https://9.9.9.9/dns-query"} {
		resp, err := client.Get(target)
		if err != nil {
			continue
		}
		n, e := io.Copy(io.Discard, io.LimitReader(resp.Body, (64<<10)+1))
		resp.Body.Close()
		if e == nil && n <= 64<<10 && resp.TLS != nil && len(resp.TLS.VerifiedChains) > 0 {
			return runtimeHealthCheck{OK: true}
		}
	}
	return runtimeHealthCheck{Detail: "HTTPS по двум IP без DNS не ответил"}
}

func compareRuntimeHealth(before, after runtimeHealth) map[string]any {
	lost := []string{}
	known := 0
	for key, old := range before.Checks {
		if !old.OK || key == "wan-control" {
			continue
		}
		if next, exists := after.Checks[key]; exists {
			known++
			if !next.OK {
				lost = append(lost, key)
			}
		}
	}
	external := before.Checks["wan-control"].OK && !after.Checks["wan-control"].OK && !after.Checks["dns"].OK
	state := "healthy"
	beforeVPN, afterVPN, totalVPN := 0, 0, 0
	for key, row := range before.Checks {
		if strings.HasPrefix(key, "vpn:") && row.OK {
			beforeVPN++
		}
	}
	for key, row := range after.Checks {
		if strings.HasPrefix(key, "vpn:") {
			totalVPN++
			if row.OK {
				afterVPN++
			}
		}
	}
	if beforeVPN > 0 && totalVPN > 0 && afterVPN == 0 {
		lost = append(lost, "vpn-transports")
	}
	if known == 0 || external {
		state = "inconclusive"
	} else if len(lost) > 0 {
		state = "regression"
	}
	if state == "healthy" && (before.UncheckedVPN > 0 || after.UncheckedVPN > 0) {
		state = "inconclusive"
	}
	return map[string]any{"ok": state != "regression", "state": state, "lost": lost, "externalFailurePossible": external, "before": before, "after": after}
}

func (s *serverState) runtimeHealthConfig(path string) map[string]any {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var cfg map[string]any
	json.Unmarshal(b, &cfg)
	return cfg
}

func (s *serverState) waitXrayReady() map[string]any {
	cfg, err := s.readActiveConfig()
	if err != nil {
		return map[string]any{"ok": false, "stderr": err.Error()}
	}
	return waitManagedXray(cfg, 15*time.Second, 300*time.Millisecond, s.xrayServiceStatusWithTimeout)
}

// Checking procfs avoids taking the port away from Xray while it is starting.
// For a very large UDP table or inaccessible procfs use a short bind probe.
func managedDNSUDPReady(pid, addr string, port int) bool {
	if runtime.GOOS == "linux" {
		targets := map[string]bool{}
		readable := false
		for _, suffix := range []string{"", "6"} {
			if !procNetUDPCountSafe("/proc/net/sockstat"+suffix, "UDP"+suffix) {
				readable = false
				break
			}
			f, err := os.Open("/proc/net/udp" + suffix)
			if err != nil {
				continue
			}
			mergeInodeSet(targets, parseProcNetListenInodes(f, port, true))
			f.Close()
			readable = true
		}
		if readable {
			return len(targets) > 0 && pidOwnsAnySocket(pid, targets)
		}
	}
	conn, err := net.ListenPacket("udp", addr)
	if err == nil {
		conn.Close()
	}
	// Winsock reports WSAEADDRINUSE, which differs from Go's EADDRINUSE.
	const wsaEAddrInUse = syscall.Errno(10048)
	return errors.Is(err, syscall.EADDRINUSE) || runtime.GOOS == "windows" && errors.Is(err, wsaEAddrInUse)
}

func waitManagedXray(cfg map[string]any, budget, poll time.Duration, status func(time.Duration) map[string]any) map[string]any {
	var endpoints []string
	if proxy := runtimeHealthProxy(cfg); proxy != nil {
		endpoints = append(endpoints, proxy.Host)
	}
	var udp string
	var udpPort int
	if host, port, found := xrayDNSInboundEndpoint(cfg); found {
		for _, item := range anySlice(cfg["inbounds"]) {
			in := mapValue(item)
			if in["tag"] != "ruopenray_dns_in" {
				continue
			}
			if in["listen"] == "::" {
				host = "::1"
			}
			ip := net.ParseIP(host)
			if ip == nil || !ip.IsLoopback() && !ip.IsPrivate() {
				break
			}
			addr := net.JoinHostPort(host, fmt.Sprint(port))
			network := strings.ToLower(trimmedPayloadString(mapValue(in["settings"]), "network"))
			if strings.Contains(network, "udp") {
				udp, udpPort = addr, port
			}
			if network != "udp" {
				endpoints = append(endpoints, addr)
			}
			break
		}
	}
	deadline := time.Now().Add(budget)
	last, waiting := "", "стабильный управляемый процесс"
	stable := 0
	for time.Now().Before(deadline) {
		now := status(min(5*time.Second, time.Until(deadline)))
		pid := fmt.Sprint(now["pid"])
		if now["managed"] != true || pid == "<nil>" || pid == "0" || pid == "" {
			pid = ""
		}
		if pid != "" && pid == last {
			stable++
		} else {
			stable = 0
		}
		last = pid
		waiting = "стабильный управляемый процесс"
		if stable >= 3 {
			waiting = ""
			for _, addr := range endpoints {
				c, err := net.DialTimeout("tcp", addr, min(250*time.Millisecond, time.Until(deadline)))
				if err != nil {
					waiting = "TCP " + addr
					break
				}
				c.Close()
			}
			if udp != "" && waiting == "" && !managedDNSUDPReady(pid, udp, udpPort) {
				waiting = "UDP " + udp
			}
			if waiting == "" && time.Now().Before(deadline) {
				return map[string]any{"ok": true, "pid": now["pid"]}
			}
		}
		time.Sleep(min(poll, time.Until(deadline)))
	}
	return map[string]any{"ok": false, "stderr": "Xray не подтвердил готовность: " + waiting}
}

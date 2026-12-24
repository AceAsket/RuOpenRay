package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	p2pUDPGuardConfigFile = "p2p-udp-guard.json"
	p2pConntrackPath      = "/proc/net/nf_conntrack"
)

type p2pUDPGuardConfig struct {
	Enabled        bool `json:"enabled"`
	DryRun         bool `json:"dryRun"`
	IntervalSec    int  `json:"intervalSec"`
	MinUniquePeers int  `json:"minUniquePeers"`
	MinUniquePorts int  `json:"minUniquePorts"`
	TimeoutSec     int  `json:"timeoutSec"`
}

func defaultP2PUDPGuardConfig() p2pUDPGuardConfig {
	return p2pUDPGuardConfig{
		Enabled:        false,
		DryRun:         false,
		IntervalSec:    30,
		MinUniquePeers: 40,
		MinUniquePorts: 25,
		TimeoutSec:     900,
	}
}

func normalizeP2PUDPGuardConfig(cfg p2pUDPGuardConfig) p2pUDPGuardConfig {
	if cfg.IntervalSec < 10 {
		cfg.IntervalSec = 10
	} else if cfg.IntervalSec > 600 {
		cfg.IntervalSec = 600
	}
	if cfg.MinUniquePeers < 15 {
		cfg.MinUniquePeers = 15
	} else if cfg.MinUniquePeers > 500 {
		cfg.MinUniquePeers = 500
	}
	if cfg.MinUniquePorts < 10 {
		cfg.MinUniquePorts = 10
	} else if cfg.MinUniquePorts > 500 {
		cfg.MinUniquePorts = 500
	}
	if cfg.TimeoutSec < 60 {
		cfg.TimeoutSec = 60
	} else if cfg.TimeoutSec > 86400 {
		cfg.TimeoutSec = 86400
	}
	return cfg
}

func (s *serverState) p2pUDPGuardConfigPath() string {
	return filepath.Join(s.cfg.DataDir, p2pUDPGuardConfigFile)
}

func (s *serverState) p2pUDPGuardConfig() p2pUDPGuardConfig {
	cfg := defaultP2PUDPGuardConfig()
	body, err := os.ReadFile(s.p2pUDPGuardConfigPath())
	if err != nil {
		return cfg
	}
	if err := json.Unmarshal(body, &cfg); err != nil {
		return defaultP2PUDPGuardConfig()
	}
	return normalizeP2PUDPGuardConfig(cfg)
}

func (s *serverState) saveP2PUDPGuardConfig(payload map[string]any) map[string]any {
	cfg := s.p2pUDPGuardConfig()
	if _, ok := payload["enabled"]; ok {
		cfg.Enabled = boolPayload(payload, "enabled", cfg.Enabled)
	}
	if _, ok := payload["dryRun"]; ok {
		cfg.DryRun = boolPayload(payload, "dryRun", cfg.DryRun)
	}
	if raw, ok := payload["intervalSec"]; ok {
		if n, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(raw))); err == nil {
			cfg.IntervalSec = n
		}
	}
	if raw, ok := payload["minUniquePeers"]; ok {
		if n, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(raw))); err == nil {
			cfg.MinUniquePeers = n
		}
	}
	if raw, ok := payload["minUniquePorts"]; ok {
		if n, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(raw))); err == nil {
			cfg.MinUniquePorts = n
		}
	}
	if raw, ok := payload["timeoutSec"]; ok {
		if n, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(raw))); err == nil {
			cfg.TimeoutSec = n
		}
	}
	cfg = normalizeP2PUDPGuardConfig(cfg)
	if err := os.MkdirAll(s.cfg.DataDir, 0o755); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	body, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	if err := writeFileAtomic(s.p2pUDPGuardConfigPath(), body, 0o600); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	report := s.p2pUDPGuardReport(cfg)
	if boolPayload(payload, "runNow", false) {
		report["scan"] = s.runP2PUDPGuardTick(cfg)
	}
	return report
}

func (s *serverState) p2pUDPGuardReport(cfg p2pUDPGuardConfig) map[string]any {
	_, err := os.Stat(p2pConntrackPath)
	available := runtime.GOOS != "windows" && err == nil && commandExists("nft")
	return map[string]any{
		"ok":        true,
		"available": available,
		"config":    cfg,
	}
}

func parseDefaultPrivatePrefixes() []*net.IPNet {
	cidrs := []string{
		"10.0.0.0/8",
		"100.64.0.0/10",
		"127.0.0.0/8",
		"169.254.0.0/16",
		"172.16.0.0/12",
		"192.168.0.0/16",
		"224.0.0.0/3",
	}
	nets := make([]*net.IPNet, 0, len(cidrs))
	for _, raw := range cidrs {
		_, n, err := net.ParseCIDR(raw)
		if err == nil {
			nets = append(nets, n)
		}
	}
	return nets
}

func parseLANPrefixes() []*net.IPNet {
	cidrs := []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"}
	nets := make([]*net.IPNet, 0, len(cidrs))
	for _, raw := range cidrs {
		_, n, err := net.ParseCIDR(raw)
		if err == nil {
			nets = append(nets, n)
		}
	}
	return nets
}

func ipInAnyNet(ip net.IP, nets []*net.IPNet) bool {
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func ignoredP2PUDPPort(port int) bool {
	switch port {
	case 53, 123, 443, 3478, 19302:
		return true
	default:
		return false
	}
}

func detectP2PUDPSources(r io.Reader, lanPrefixes []*net.IPNet, cfg p2pUDPGuardConfig) []string {
	cfg = normalizeP2PUDPGuardConfig(cfg)
	if len(lanPrefixes) == 0 {
		lanPrefixes = parseLANPrefixes()
	}
	nonPublic := parseDefaultPrivatePrefixes()
	peers := map[string]map[string]struct{}{}
	ports := map[string]map[int]struct{}{}

	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 6 {
			continue
		}
		isUDP := (fields[0] == "ipv4" && len(fields) > 2 && fields[2] == "udp") || fields[0] == "udp"
		if !isUDP {
			continue
		}
		var srcRaw, dstRaw, dportRaw string
		for _, tok := range fields {
			if srcRaw == "" && strings.HasPrefix(tok, "src=") {
				srcRaw = strings.TrimPrefix(tok, "src=")
			} else if dstRaw == "" && strings.HasPrefix(tok, "dst=") {
				dstRaw = strings.TrimPrefix(tok, "dst=")
			} else if dportRaw == "" && strings.HasPrefix(tok, "dport=") {
				dportRaw = strings.TrimPrefix(tok, "dport=")
			}
			if srcRaw != "" && dstRaw != "" && dportRaw != "" {
				break
			}
		}
		srcIP := net.ParseIP(srcRaw)
		dstIP := net.ParseIP(dstRaw)
		if srcIP == nil || dstIP == nil || srcIP.To4() == nil || dstIP.To4() == nil {
			continue
		}
		if !ipInAnyNet(srcIP, lanPrefixes) || ipInAnyNet(dstIP, nonPublic) {
			continue
		}
		dport, err := strconv.Atoi(dportRaw)
		if err != nil || dport <= 0 || dport > 65535 || ignoredP2PUDPPort(dport) {
			continue
		}
		srcKey := srcIP.To4().String()
		dstKey := dstIP.To4().String()
		peerSet := peers[srcKey]
		if peerSet == nil {
			peerSet = map[string]struct{}{}
			peers[srcKey] = peerSet
		}
		if len(peerSet) < cfg.MinUniquePeers {
			peerSet[dstKey] = struct{}{}
		}
		portSet := ports[srcKey]
		if portSet == nil {
			portSet = map[int]struct{}{}
			ports[srcKey] = portSet
		}
		if len(portSet) < cfg.MinUniquePorts {
			portSet[dport] = struct{}{}
		}
	}

	detected := []string{}
	for srcKey, peerSet := range peers {
		if len(peerSet) >= cfg.MinUniquePeers && len(ports[srcKey]) >= cfg.MinUniquePorts {
			detected = append(detected, srcKey)
		}
	}
	sort.Strings(detected)
	return detected
}

func (s *serverState) runP2PUDPGuardTick(cfg p2pUDPGuardConfig) map[string]any {
	if runtime.GOOS == "windows" || !commandExists("nft") {
		return map[string]any{"ok": false, "skipped": true, "reason": "nft unavailable"}
	}
	f, err := os.Open(p2pConntrackPath)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	detected := detectP2PUDPSources(f, parseLANPrefixes(), cfg)
	_ = f.Close()
	result := map[string]any{
		"ok":       true,
		"detected": detected,
		"dryRun":   cfg.DryRun,
		"applied":  false,
	}
	if len(detected) == 0 || cfg.DryRun {
		if len(detected) > 0 && cfg.DryRun {
			key := strings.Join(detected, ",")
			s.telemetryMu.Lock()
			dup := s.p2pLastDetectedKey == key && !s.p2pLastDetectedAt.IsZero() && time.Since(s.p2pLastDetectedAt) < flightDedupWindow
			if !dup {
				s.p2pLastDetectedKey = key
				s.p2pLastDetectedAt = time.Now()
			}
			s.telemetryMu.Unlock()
			if !dup {
				s.recordFlightEvent("p2p-guard", "warn", fmt.Sprintf("P2P UDP (dry-run): обнаружены %d устройств(а)", len(detected)), map[string]any{"devices": detected, "dryRun": true})
			}
		}
		return result
	}
	if check := runTimeout(4*time.Second, "nft", "list", "set", "inet", "ruopenray", "p2p_udp_bypass4"); check["ok"] != true {
		result["skipped"] = true
		result["reason"] = "p2p_udp_bypass4 set missing"
		return result
	}
	elems := make([]string, 0, len(detected))
	for _, raw := range detected {
		ip := net.ParseIP(raw)
		if ip == nil || ip.To4() == nil {
			continue
		}
		elems = append(elems, fmt.Sprintf("%s timeout %ds", ip.To4().String(), cfg.TimeoutSec))
	}
	if len(elems) == 0 {
		return result
	}
	res := runTimeout(5*time.Second, "nft", "add", "element", "inet", "ruopenray", "p2p_udp_bypass4", fmt.Sprintf("{ %s }", strings.Join(elems, ", ")))
	if res["ok"] != true {
		result["ok"] = false
		result["error"] = cleanPayloadString(res, "stderr")
		return result
	}
	result["applied"] = true
	key := strings.Join(detected, ",")
	s.telemetryMu.Lock()
	dup := s.p2pLastDetectedKey == key && !s.p2pLastDetectedAt.IsZero() && time.Since(s.p2pLastDetectedAt) < flightDedupWindow
	if !dup {
		s.p2pLastDetectedKey = key
		s.p2pLastDetectedAt = time.Now()
	}
	s.telemetryMu.Unlock()
	if !dup {
		s.recordFlightEvent("p2p-guard", "warn", fmt.Sprintf("P2P UDP: временно выведены мимо Xray %d устройств(а)", len(detected)), map[string]any{"devices": detected, "timeoutSec": cfg.TimeoutSec})
	}
	return result
}

func (s *serverState) startP2PUDPGuard() {
	if runtime.GOOS == "windows" {
		return
	}
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		last := time.Time{}
		for {
			select {
			case <-s.stopping:
				return
			case <-ticker.C:
			}
			cfg := s.p2pUDPGuardConfig()
			if !cfg.Enabled {
				continue
			}
			if !last.IsZero() && time.Since(last) < time.Duration(cfg.IntervalSec)*time.Second {
				continue
			}
			last = time.Now()
			_ = s.runP2PUDPGuardTick(cfg)
		}
	}()
}

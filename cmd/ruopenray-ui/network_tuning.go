package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	networkTuningConfigFile = "network-tuning.json"
	networkTuningSysctlPath = "/etc/sysctl.d/99-ruopenray-tuning.conf"
)

var safeIfacePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,15}$`)

type networkTuningConfig struct {
	CongestionControl string `json:"congestionControl"`
	TCPFastOpen       int    `json:"tcpFastOpen"`
	SQMMode           string `json:"sqmMode"`
	SQMInterface      string `json:"sqmInterface"`
	SQMDownloadKbps   int    `json:"sqmDownloadKbps"`
	SQMUploadKbps     int    `json:"sqmUploadKbps"`
}

func defaultNetworkTuningConfig() networkTuningConfig {
	return networkTuningConfig{
		CongestionControl: "",
		TCPFastOpen:       3,
		SQMMode:           "off",
		SQMInterface:      "",
		SQMDownloadKbps:   0,
		SQMUploadKbps:     0,
	}
}

func (s *serverState) networkTuningConfigPath() string {
	return filepath.Join(s.cfg.DataDir, networkTuningConfigFile)
}

func (s *serverState) loadNetworkTuningConfig() networkTuningConfig {
	cfg := defaultNetworkTuningConfig()
	body, err := os.ReadFile(s.networkTuningConfigPath())
	if err != nil {
		return cfg
	}
	if err := json.Unmarshal(body, &cfg); err != nil {
		return defaultNetworkTuningConfig()
	}
	return cfg
}

func detectDefaultWANInterface(ipRouteOutput string) string {
	for _, line := range strings.Split(ipRouteOutput, "\n") {
		fields := strings.Fields(line)
		for i := 0; i < len(fields)-1; i++ {
			if fields[i] == "dev" && safeIfacePattern.MatchString(fields[i+1]) {
				return fields[i+1]
			}
		}
	}
	return ""
}

func readSysctlLine(path string) string {
	body, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(body))
}

func cakeModuleAvailable() bool {
	if runtime.GOOS == "windows" {
		return false
	}
	matches, _ := filepath.Glob("/lib/modules/*/sch_cake*")
	if len(matches) > 0 {
		return true
	}
	out := cleanPayloadString(runTimeout(3*time.Second, "tc", "qdisc", "help"), "stderr")
	return strings.Contains(strings.ToLower(out), "cake")
}

func (s *serverState) networkTuningStatus() map[string]any {
	cfg := s.loadNetworkTuningConfig()
	availCC := strings.Fields(readSysctlLine("/proc/sys/net/ipv4/tcp_available_congestion_control"))
	currCC := readSysctlLine("/proc/sys/net/ipv4/tcp_congestion_control")
	currQdisc := readSysctlLine("/proc/sys/net/core/default_qdisc")
	currTFO, _ := strconv.Atoi(readSysctlLine("/proc/sys/net/ipv4/tcp_fastopen"))
	wanIface := ""
	activeQdisc := ""
	tcOK := runtime.GOOS != "windows" && commandExists("tc")
	if runtime.GOOS != "windows" {
		routeOut := cleanPayloadString(runTimeout(3*time.Second, "ip", "route", "show", "default"), "stdout")
		wanIface = detectDefaultWANInterface(routeOut)
		if cfg.SQMInterface != "" && safeIfacePattern.MatchString(cfg.SQMInterface) {
			wanIface = cfg.SQMInterface
		}
		if tcOK && wanIface != "" {
			activeQdisc = cleanPayloadString(runTimeout(3*time.Second, "tc", "qdisc", "show", "dev", wanIface), "stdout")
		}
	}
	hasBBR := false
	for _, cc := range availCC {
		if cc == "bbr" {
			hasBBR = true
			break
		}
	}
	return map[string]any{
		"ok":                          true,
		"available":                   runtime.GOOS != "windows",
		"tcAvailable":                 tcOK,
		"bbrAvailable":                hasBBR,
		"cakeAvailable":               cakeModuleAvailable(),
		"availableCongestionControls": availCC,
		"currentCongestionControl":    currCC,
		"currentDefaultQdisc":         currQdisc,
		"currentTcpFastOpen":          currTFO,
		"detectedInterface":           wanIface,
		"activeQdisc":                 activeQdisc,
		"config":                      cfg,
	}
}

func renderNetworkTuningSysctl(cfg networkTuningConfig) string {
	var b strings.Builder
	b.WriteString("# Managed by RuOpenRay UI\n")
	if cfg.CongestionControl != "" {
		b.WriteString("net.ipv4.tcp_congestion_control = " + cfg.CongestionControl + "\n")
	}
	if cfg.SQMMode == "fq_codel" || cfg.SQMMode == "cake" {
		b.WriteString("net.core.default_qdisc = " + cfg.SQMMode + "\n")
	}
	b.WriteString(fmt.Sprintf("net.ipv4.tcp_fastopen = %d\n", cfg.TCPFastOpen))
	return b.String()
}

func (s *serverState) applyNetworkTuning(payload map[string]any) map[string]any {
	if runtime.GOOS == "windows" {
		return map[string]any{"ok": false, "error": "Тюнинг сети доступен только на Linux/OpenWrt"}
	}
	status := s.networkTuningStatus()
	availCC, _ := status["availableCongestionControls"].([]string)
	availSet := make(map[string]bool, len(availCC))
	for _, cc := range availCC {
		availSet[cc] = true
	}
	cfg := s.loadNetworkTuningConfig()
	if raw, ok := payload["congestionControl"]; ok {
		cfg.CongestionControl = strings.ToLower(strings.TrimSpace(fmt.Sprint(raw)))
	}
	if raw, ok := payload["tcpFastOpen"]; ok {
		if n, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(raw))); err == nil {
			cfg.TCPFastOpen = n
		}
	}
	if raw, ok := payload["sqmMode"]; ok {
		cfg.SQMMode = strings.ToLower(strings.TrimSpace(fmt.Sprint(raw)))
	}
	if raw, ok := payload["sqmInterface"]; ok {
		cfg.SQMInterface = strings.TrimSpace(fmt.Sprint(raw))
	}
	if raw, ok := payload["sqmDownloadKbps"]; ok {
		if n, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(raw))); err == nil && n >= 0 {
			cfg.SQMDownloadKbps = n
		}
	}
	if raw, ok := payload["sqmUploadKbps"]; ok {
		if n, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(raw))); err == nil && n >= 0 {
			cfg.SQMUploadKbps = n
		}
	}
	if cfg.CongestionControl != "" && !availSet[cfg.CongestionControl] {
		hint := ""
		if cfg.CongestionControl == "bbr" {
			hint = " (установите пакет kmod-tcp-bbr)"
		}
		return map[string]any{"ok": false, "error": "Алгоритм " + cfg.CongestionControl + " недоступен в ядре" + hint}
	}
	if cfg.TCPFastOpen < 0 || cfg.TCPFastOpen > 3 {
		return map[string]any{"ok": false, "error": "tcpFastOpen должен быть в диапазоне 0–3"}
	}
	if cfg.SQMMode != "off" && cfg.SQMMode != "fq_codel" && cfg.SQMMode != "cake" {
		return map[string]any{"ok": false, "error": "Неизвестный режим SQM"}
	}
	iface := cfg.SQMInterface
	if iface == "" {
		iface, _ = status["detectedInterface"].(string)
	}
	if cfg.SQMMode != "off" {
		if !commandExists("tc") {
			return map[string]any{"ok": false, "error": "Утилита tc недоступна (установите tc-tiny или tc-full)"}
		}
		if iface == "" || !safeIfacePattern.MatchString(iface) {
			return map[string]any{"ok": false, "error": "Не удалось определить WAN-интерфейс для SQM"}
		}
		if cfg.SQMMode == "cake" && status["cakeAvailable"] != true {
			return map[string]any{"ok": false, "error": "Модуль CAKE недоступен в ядре (установите kmod-sched-cake)"}
		}
	}

	steps := []map[string]any{}
	if cfg.CongestionControl != "" {
		steps = append(steps, runTimeout(4*time.Second, "sysctl", "-w", "net.ipv4.tcp_congestion_control="+cfg.CongestionControl))
	}
	steps = append(steps, runTimeout(4*time.Second, "sysctl", "-w", fmt.Sprintf("net.ipv4.tcp_fastopen=%d", cfg.TCPFastOpen)))
	if cfg.SQMMode == "fq_codel" || cfg.SQMMode == "cake" {
		steps = append(steps, runTimeout(4*time.Second, "sysctl", "-w", "net.core.default_qdisc="+cfg.SQMMode))
	}
	for _, step := range steps {
		if step["ok"] != true {
			return map[string]any{"ok": false, "error": firstNonEmpty(cleanPayloadString(step, "stderr"), "Не удалось применить sysctl"), "steps": steps}
		}
	}

	if commandExists("tc") && iface != "" && safeIfacePattern.MatchString(iface) {
		switch cfg.SQMMode {
		case "off":
			_ = runTimeout(4*time.Second, "tc", "qdisc", "del", "dev", iface, "root")
			_ = runTimeout(4*time.Second, "tc", "qdisc", "del", "dev", iface, "ingress")
		case "fq_codel":
			res := runTimeout(5*time.Second, "tc", "qdisc", "replace", "dev", iface, "root", "fq_codel")
			steps = append(steps, res)
			if res["ok"] != true {
				return map[string]any{"ok": false, "error": firstNonEmpty(cleanPayloadString(res, "stderr"), "Не удалось включить fq_codel"), "steps": steps}
			}
		case "cake":
			args := []string{"qdisc", "replace", "dev", iface, "root", "cake"}
			if cfg.SQMUploadKbps > 0 {
				args = append(args, "bandwidth", fmt.Sprintf("%dkbit", cfg.SQMUploadKbps))
			}
			args = append(args, "besteffort", "nat")
			res := runTimeout(5*time.Second, "tc", args...)
			steps = append(steps, res)
			if res["ok"] != true {
				return map[string]any{"ok": false, "error": firstNonEmpty(cleanPayloadString(res, "stderr"), "Не удалось включить CAKE"), "steps": steps}
			}
		}
	}

	_ = os.MkdirAll(filepath.Dir(networkTuningSysctlPath), 0o755)
	_ = writeFileAtomic(networkTuningSysctlPath, []byte(renderNetworkTuningSysctl(cfg)), 0o644)
	_ = os.MkdirAll(s.cfg.DataDir, 0o755)
	if body, err := json.MarshalIndent(cfg, "", "  "); err == nil {
		_ = writeFileAtomic(s.networkTuningConfigPath(), body, 0o600)
	}
	s.recordFlightEvent("network-tuning", "info", fmt.Sprintf("Сеть: cc=%s, tfo=%d, sqm=%s (%s)", firstNonEmpty(cfg.CongestionControl, "auto"), cfg.TCPFastOpen, cfg.SQMMode, iface), nil)
	out := s.networkTuningStatus()
	out["steps"] = steps
	return out
}

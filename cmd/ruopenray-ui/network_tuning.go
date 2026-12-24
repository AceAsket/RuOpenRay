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
	CongestionControl   string `json:"congestionControl"`
	TCPFastOpen         int    `json:"tcpFastOpen"`
	SQMMode             string `json:"sqmMode"`
	SQMInterface        string `json:"sqmInterface"`
	SQMDownloadKbps     int    `json:"sqmDownloadKbps"`
	SQMUploadKbps       int    `json:"sqmUploadKbps"`
	SQMManaged          bool   `json:"sqmManaged"`
	SQMManagedInterface string `json:"sqmManagedInterface"`
}

func defaultNetworkTuningConfig() networkTuningConfig {
	return networkTuningConfig{
		CongestionControl: "",
		TCPFastOpen:       -1,
		SQMMode:           "",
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

func qdiscIsDefaultOrEmpty(output string) bool {
	lower := strings.ToLower(strings.TrimSpace(output))
	if lower == "" {
		return true
	}
	for _, line := range strings.Split(lower, "\n") {
		if !strings.Contains(line, " root ") {
			continue
		}
		if strings.Contains(line, "noqueue") || strings.Contains(line, "pfifo_fast") || strings.Contains(line, "mq ") {
			continue
		}
		return false
	}
	return true
}

func (s *serverState) networkTuningStatus() map[string]any {
	cfg := s.loadNetworkTuningConfig()
	availCC := strings.Fields(readSysctlLine("/proc/sys/net/ipv4/tcp_available_congestion_control"))
	currCC := readSysctlLine("/proc/sys/net/ipv4/tcp_congestion_control")
	currQdisc := readSysctlLine("/proc/sys/net/core/default_qdisc")
	currTFO, _ := strconv.Atoi(readSysctlLine("/proc/sys/net/ipv4/tcp_fastopen"))
	detectedIface := ""
	targetIface := ""
	activeQdisc := ""
	tcOK := runtime.GOOS != "windows" && commandExists("tc")
	if runtime.GOOS != "windows" {
		routeOut := cleanPayloadString(runTimeout(3*time.Second, "ip", "route", "show", "default"), "stdout")
		detectedIface = detectDefaultWANInterface(routeOut)
		targetIface = detectedIface
		if cfg.SQMInterface != "" && safeIfacePattern.MatchString(cfg.SQMInterface) {
			targetIface = cfg.SQMInterface
		}
		if tcOK && targetIface != "" {
			activeQdisc = cleanPayloadString(runTimeout(3*time.Second, "tc", "qdisc", "show", "dev", targetIface), "stdout")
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
		"detectedInterface":           detectedIface,
		"configuredInterface":         cfg.SQMInterface,
		"targetInterface":             targetIface,
		"activeQdisc":                 activeQdisc,
		"foreignQdisc":                !cfg.SQMManaged && !qdiscIsDefaultOrEmpty(activeQdisc),
		"config":                      cfg,
	}
}

func (s *serverState) redactedNetworkTuningStatus() map[string]any {
	cfg := s.loadNetworkTuningConfig()
	return map[string]any{
		"ok":                       true,
		"anonymized":               true,
		"available":                runtime.GOOS != "windows",
		"tcAvailable":              runtime.GOOS != "windows" && commandExists("tc"),
		"cakeAvailable":            cakeModuleAvailable(),
		"currentCongestionControl": readSysctlLine("/proc/sys/net/ipv4/tcp_congestion_control"),
		"currentDefaultQdisc":      readSysctlLine("/proc/sys/net/core/default_qdisc"),
		"currentTcpFastOpen":       readSysctlLine("/proc/sys/net/ipv4/tcp_fastopen"),
		"sqmMode":                  cfg.SQMMode,
		"sqmManaged":               cfg.SQMManaged,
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
	if cfg.TCPFastOpen >= 0 {
		b.WriteString(fmt.Sprintf("net.ipv4.tcp_fastopen = %d\n", cfg.TCPFastOpen))
	}
	return b.String()
}

func (s *serverState) applyNetworkTuning(payload map[string]any) map[string]any {
	if runtime.GOOS == "windows" {
		return map[string]any{"ok": false, "error": "Тюнинг сети доступен только на Linux/OpenWrt"}
	}
	return s.applyNetworkTuningWith(payload, s.networkTuningStatus(), networkTuningSysctlPath, runTimeout, writeFileAtomic)
}

func (s *serverState) applyNetworkTuningWith(payload map[string]any, status map[string]any, sysctlPath string, run func(time.Duration, string, ...string) map[string]any, write func(string, []byte, os.FileMode) error) map[string]any {
	scope := strings.ToLower(trimmedPayloadString(payload, "scope"))
	if scope != "tcp" && scope != "sqm" {
		return map[string]any{"ok": false, "error": "Укажите область применения: scope=tcp или scope=sqm"}
	}
	prev := s.loadNetworkTuningConfig()
	next := prev
	prevCC := trimmedPayloadString(status, "currentCongestionControl")
	prevQdisc := trimmedPayloadString(status, "currentDefaultQdisc")
	prevTFO, _ := status["currentTcpFastOpen"].(int)
	detectedIface := trimmedPayloadString(status, "detectedInterface")
	activeQdisc := trimmedPayloadString(status, "activeQdisc")

	steps := []map[string]any{}
	sysctlApplied := [][2]string{}
	rollbackSysctl := func() {
		for i := len(sysctlApplied) - 1; i >= 0; i-- {
			pair := sysctlApplied[i]
			_ = run(4*time.Second, "sysctl", "-w", pair[0]+"="+pair[1])
		}
	}
	applySysctl := func(key, value, oldValue string) map[string]any {
		step := run(4*time.Second, "sysctl", "-w", key+"="+value)
		steps = append(steps, step)
		if step["ok"] == true && oldValue != "" {
			sysctlApplied = append(sysctlApplied, [2]string{key, oldValue})
		}
		return step
	}

	if scope == "tcp" {
		availCC, _ := status["availableCongestionControls"].([]string)
		availSet := make(map[string]bool, len(availCC))
		for _, cc := range availCC {
			availSet[cc] = true
		}
		if raw, ok := payload["congestionControl"]; ok {
			next.CongestionControl = strings.ToLower(strings.TrimSpace(fmt.Sprint(raw)))
		}
		if raw, ok := payload["tcpFastOpen"]; ok {
			if n, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(raw))); err == nil {
				next.TCPFastOpen = n
			} else {
				return map[string]any{"ok": false, "error": "Некорректное значение tcpFastOpen"}
			}
		}
		if next.CongestionControl != "" && !availSet[next.CongestionControl] {
			hint := ""
			if next.CongestionControl == "bbr" {
				hint = " (установите пакет kmod-tcp-bbr)"
			}
			return map[string]any{"ok": false, "error": "Алгоритм " + next.CongestionControl + " недоступен в ядре" + hint}
		}
		if next.TCPFastOpen < -1 || next.TCPFastOpen > 3 {
			return map[string]any{"ok": false, "error": "tcpFastOpen должен быть в диапазоне 0–3"}
		}
		if next.CongestionControl != "" {
			step := applySysctl("net.ipv4.tcp_congestion_control", next.CongestionControl, prevCC)
			if step["ok"] != true {
				rollbackSysctl()
				return map[string]any{"ok": false, "error": firstNonEmpty(cleanPayloadString(step, "stderr"), "Не удалось применить tcp_congestion_control"), "steps": steps}
			}
		}
		if next.TCPFastOpen >= 0 {
			step := applySysctl("net.ipv4.tcp_fastopen", strconv.Itoa(next.TCPFastOpen), strconv.Itoa(prevTFO))
			if step["ok"] != true {
				rollbackSysctl()
				return map[string]any{"ok": false, "error": firstNonEmpty(cleanPayloadString(step, "stderr"), "Не удалось применить tcp_fastopen"), "steps": steps}
			}
		}
	} else {
		if raw, ok := payload["sqmMode"]; ok {
			next.SQMMode = strings.ToLower(strings.TrimSpace(fmt.Sprint(raw)))
		}
		if raw, ok := payload["sqmInterface"]; ok {
			next.SQMInterface = strings.TrimSpace(fmt.Sprint(raw))
		}
		if raw, ok := payload["sqmUploadKbps"]; ok {
			if n, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(raw))); err == nil && n >= 0 {
				next.SQMUploadKbps = n
			} else {
				return map[string]any{"ok": false, "error": "Некорректная скорость отдачи SQM"}
			}
		}
		if next.SQMMode != "off" && next.SQMMode != "fq_codel" && next.SQMMode != "cake" {
			return map[string]any{"ok": false, "error": "Укажите режим SQM: off, fq_codel или cake"}
		}
		if next.SQMInterface != "" && !safeIfacePattern.MatchString(next.SQMInterface) {
			return map[string]any{"ok": false, "error": "Некорректное имя интерфейса"}
		}
		iface := next.SQMInterface
		if iface == "" {
			iface = detectedIface
		}
		if next.SQMMode != "off" {
			if status["tcAvailable"] != true {
				return map[string]any{"ok": false, "error": "Утилита tc недоступна (установите tc-tiny или tc-full)"}
			}
			if iface == "" || !safeIfacePattern.MatchString(iface) {
				return map[string]any{"ok": false, "error": "Не удалось определить WAN-интерфейс для SQM"}
			}
			if !prev.SQMManaged && !qdiscIsDefaultOrEmpty(activeQdisc) && !boolPayload(payload, "confirmReplaceForeign", false) {
				return map[string]any{"ok": false, "error": "На интерфейсе уже действует сторонняя очередь SQM; подтвердите замену"}
			}
			if next.SQMMode == "cake" && status["cakeAvailable"] != true {
				return map[string]any{"ok": false, "error": "Модуль CAKE недоступен в ядре (установите kmod-sched-cake)"}
			}
			step := applySysctl("net.core.default_qdisc", next.SQMMode, prevQdisc)
			if step["ok"] != true {
				rollbackSysctl()
				return map[string]any{"ok": false, "error": firstNonEmpty(cleanPayloadString(step, "stderr"), "Не удалось применить default_qdisc"), "steps": steps}
			}
			var res map[string]any
			if next.SQMMode == "fq_codel" {
				res = run(5*time.Second, "tc", "qdisc", "replace", "dev", iface, "root", "fq_codel")
			} else {
				args := []string{"qdisc", "replace", "dev", iface, "root", "cake"}
				if next.SQMUploadKbps > 0 {
					args = append(args, "bandwidth", fmt.Sprintf("%dkbit", next.SQMUploadKbps))
				}
				args = append(args, "besteffort", "nat")
				res = run(5*time.Second, "tc", args...)
			}
			steps = append(steps, res)
			if res["ok"] != true {
				rollbackSysctl()
				return map[string]any{"ok": false, "error": firstNonEmpty(cleanPayloadString(res, "stderr"), "Не удалось применить SQM"), "steps": steps}
			}
			if prev.SQMManaged && prev.SQMManagedInterface != "" && prev.SQMManagedInterface != iface {
				_ = run(4*time.Second, "tc", "qdisc", "del", "dev", prev.SQMManagedInterface, "root")
			}
			next.SQMManaged = true
			next.SQMManagedInterface = iface
		} else {
			if prev.SQMManaged && prev.SQMManagedInterface != "" && safeIfacePattern.MatchString(prev.SQMManagedInterface) {
				res := run(4*time.Second, "tc", "qdisc", "del", "dev", prev.SQMManagedInterface, "root")
				steps = append(steps, res)
				if res["ok"] != true {
					return map[string]any{"ok": false, "error": firstNonEmpty(cleanPayloadString(res, "stderr"), "Не удалось снять управляемую очередь SQM"), "steps": steps}
				}
			}
			next.SQMManaged = false
			next.SQMManagedInterface = ""
		}
	}

	prevSysctlBody, prevSysctlErr := os.ReadFile(sysctlPath)
	restoreSysctlFile := func() {
		if prevSysctlErr == nil {
			_ = write(sysctlPath, prevSysctlBody, 0o644)
		} else {
			_ = os.Remove(sysctlPath)
		}
	}
	if err := os.MkdirAll(filepath.Dir(sysctlPath), 0o755); err != nil {
		rollbackSysctl()
		return map[string]any{"ok": false, "error": "Не удалось создать каталог sysctl: " + err.Error(), "steps": steps}
	}
	if err := write(sysctlPath, []byte(renderNetworkTuningSysctl(next)), 0o644); err != nil {
		rollbackSysctl()
		return map[string]any{"ok": false, "error": "Не удалось сохранить sysctl: " + err.Error(), "steps": steps}
	}
	if err := os.MkdirAll(s.cfg.DataDir, 0o755); err != nil {
		restoreSysctlFile()
		rollbackSysctl()
		return map[string]any{"ok": false, "error": "Не удалось создать каталог данных: " + err.Error(), "steps": steps}
	}
	body, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		restoreSysctlFile()
		rollbackSysctl()
		return map[string]any{"ok": false, "error": err.Error(), "steps": steps}
	}
	if err := write(s.networkTuningConfigPath(), body, 0o600); err != nil {
		restoreSysctlFile()
		rollbackSysctl()
		return map[string]any{"ok": false, "error": "Не удалось сохранить network-tuning.json: " + err.Error(), "steps": steps}
	}
	s.recordFlightEvent("network-tuning", "info", fmt.Sprintf("Тюнинг сети (%s) обновлён", scope), map[string]any{"scope": scope, "sqmMode": next.SQMMode})
	out := s.networkTuningStatus()
	out["steps"] = steps
	return out
}

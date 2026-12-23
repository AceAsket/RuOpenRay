package main

import (
	"context"
	"fmt"
	"net/http"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	rsystem "github.com/AceAsket/RuOpenRay/internal/system"
	rxraystats "github.com/AceAsket/RuOpenRay/internal/xraystats"
)

func (s *serverState) status(w http.ResponseWriter, readOnly bool) {
	payload, err := s.statusPayload()
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, statusForAccess(payload, readOnly))
}

var serviceRunningPattern = regexp.MustCompile(`(?i)running|active`)

func (s *serverState) statusPayload() (map[string]any, error) {
	cfg, err := s.readActiveConfig()
	if err != nil {
		return nil, err
	}
	var (
		version    map[string]any
		service    map[string]any
		sysMetrics map[string]any
		ipv6       map[string]any
		b4         map[string]any
		amnezia    map[string]any
		checks     outboundCheckResultsStore
		subChecks  map[string]map[string]map[string]any
		profileCnt int
	)
	var wg sync.WaitGroup
	wg.Add(8)
	go func() { defer wg.Done(); version = s.cachedXrayVersion() }()
	go func() { defer wg.Done(); service = s.cachedXrayServiceStatus() }()
	go func() { defer wg.Done(); sysMetrics = s.systemMetrics() }()
	go func() { defer wg.Done(); ipv6 = s.ipv6StatusCached() }()
	go func() { defer wg.Done(); b4 = s.cachedB4Status() }()
	go func() { defer wg.Done(); amnezia = s.cachedAmneziaStatus() }()
	go func() { defer wg.Done(); checks = s.readOutboundCheckResultsStore() }()
	go func() {
		defer wg.Done()
		subChecks = s.readSubscriptionCandidateCheckResults()
		profileCnt = s.countProfiles()
	}()
	wg.Wait()

	var xrayStats map[string]any
	if service["running"] == true {
		xrayStats = s.xrayTrafficStats(cfg, false)
	} else {
		info := rxraystats.APIInfo(cfg)
		xrayStats = map[string]any{"ok": info["enabled"] != true, "enabled": info["enabled"] == true, "settings": info, "outbounds": []any{}, "groups": map[string]any{}}
	}
	return map[string]any{
		"app": map[string]any{
			"version":         appVersion,
			"asset":           ruOpenRayAssetName(),
			"arch":            systemArchitecture("github-release"),
			"tls":             s.tlsConfigured(),
			"scheme":          s.serverScheme(),
			"defaultPassword": s.isDefaultPassword(),
		},
		"service": service, "xrayResources": s.xrayPressure(service),
		"core": map[string]any{
			"available": version["ok"],
			"version":   firstLine(version["stdout"].(string), "xray не найден"),
			"detail":    version["stderr"],
		},
		"config": map[string]any{
			"path":         s.cfg.ActiveConfig,
			"inbounds":     lenArray(cfg["inbounds"]),
			"outbounds":    lenArray(cfg["outbounds"]),
			"routingRules": lenArray(getNested(cfg, "routing", "rules")),
		},
		"profiles":  profileCnt,
		"system":    sysMetrics,
		"resources": s.resourceProfile(),
		"failover":  s.failoverSummary(),
		"ipv6":      ipv6,
		"b4":        b4,
		"amnezia":   amnezia,
		"xrayStats": xrayStats,
		"serverChecks": map[string]any{
			"results":                checks.Results,
			"history":                checks.History,
			"historySettings":        checks.HistorySettings,
			"subscriptionCandidates": subChecks,
		},
		"uptime": time.Since(s.started).Seconds(),
		"now":    time.Now().Format(time.RFC3339),
	}, nil
}

func (s *serverState) cachedXrayVersion() map[string]any {
	now := time.Now()
	s.metricsMu.Lock()
	if s.coreVersionCache != nil && now.Sub(s.coreVersionAt) < time.Minute {
		cached := s.coreVersionCache
		s.metricsMu.Unlock()
		return cached
	}
	s.metricsMu.Unlock()
	version := runTimeout(5*time.Second, "xray", "version")
	s.metricsMu.Lock()
	s.coreVersionCache = version
	s.coreVersionAt = now
	s.metricsMu.Unlock()
	return version
}

func (s *serverState) cachedXrayServiceStatus() map[string]any {
	now := time.Now()
	s.metricsMu.Lock()
	if s.serviceCache != nil && now.Sub(s.serviceAt) < 2*time.Second {
		cached := s.serviceCache
		s.metricsMu.Unlock()
		return cached
	}
	s.metricsMu.Unlock()
	service := s.xrayServiceStatus()
	s.metricsMu.Lock()
	s.serviceCache = service
	s.serviceAt = now
	s.metricsMu.Unlock()
	return service
}

func (s *serverState) xrayServiceStatus() map[string]any {
	return s.xrayServiceStatusWithTimeout(5 * time.Second)
}
func (s *serverState) xrayServiceStatusWithTimeout(timeout time.Duration) map[string]any {
	if runtime.GOOS == "windows" {
		return map[string]any{"running": true, "detail": "dev-mode: имитация сервиса"}
	}
	result := runTimeout(timeout, "/etc/init.d/"+s.cfg.ServiceName, "status")
	text := result["stdout"].(string) + " " + result["stderr"].(string)
	normalized := strings.ToLower(text)
	managed := result["ok"].(bool) && !strings.Contains(normalized, "no instances") && serviceRunningPattern.MatchString(text)
	uptime, pid := rsystem.ProcessUptimeSeconds(s.cfg.ServiceName)
	processRunning := uptime > 0
	running := managed || processRunning
	detail := strings.TrimSpace(text)
	service := map[string]any{"running": running, "managed": managed, "external": processRunning && !managed, "detail": detail}
	if processRunning {
		service["uptime"] = uptime
		service["pid"] = pid
		cmdline := rsystem.ProcCmdline(pid)
		owner := xrayProcessOwner(cmdline)
		service["owner"] = owner
		if !managed {
			service["detail"] = externalXrayDetail(detail, owner, cmdline)
		}
	}
	return service
}

func xrayProcessOwner(cmdline string) string {
	normalized := strings.ToLower(cmdline)
	switch {
	case strings.Contains(normalized, "/etc/v2raya/") || strings.Contains(normalized, "v2raya"):
		return "v2rayA"
	case strings.Contains(normalized, "ruopenray"):
		return "RuOpenRay"
	default:
		return "xray"
	}
}

func externalXrayDetail(detail, owner, cmdline string) string {
	msg := "Обнаружен живой процесс xray"
	if owner != "" && owner != "xray" {
		msg += ", запущенный через " + owner
	}
	if strings.TrimSpace(cmdline) != "" {
		msg += ": " + strings.TrimSpace(cmdline)
	}
	if strings.TrimSpace(detail) == "" {
		return msg
	}
	return strings.TrimSpace(detail) + "\n" + msg
}

func (s *serverState) saveXrayStatsSettings(enabled bool) map[string]any {
	cfg, err := s.readActiveConfig()
	if err != nil {
		return map[string]any{"ok": false, "stderr": err.Error()}
	}
	rxraystats.EnsureConfig(cfg, enabled)
	test := s.validateConfig(cfg)
	analysis := s.analyzeConfig(cfg)
	if test["ok"] != true {
		return map[string]any{"ok": false, "test": test, "analysis": analysis, "stderr": "Конфигурация Xray Stats не прошла проверку"}
	}
	backup, err := s.backupActive("config-before-xray-stats")
	if err != nil {
		return map[string]any{"ok": false, "stderr": err.Error(), "test": test, "analysis": analysis}
	}
	_, restoreProfile, writeErr := s.writeCandidateProfile(cfg, backup)
	if writeErr != nil {
		return map[string]any{"ok": false, "stderr": writeErr.Error(), "backup": backup, "test": test, "analysis": analysis}
	}
	s.metricsMu.Lock()
	s.prevXrayStats = nil
	s.prevXrayStatsAt = time.Time{}
	s.metricsMu.Unlock()
	restart := s.restartSubscriptionWithRollback(backup)
	if restart["ok"] != true && restoreProfile != nil {
		restart["profileRollbackOK"] = restoreProfile() == nil
	}
	return map[string]any{"ok": restart["ok"], "enabled": enabled, "settings": rxraystats.APIInfo(cfg), "backup": backup, "test": test, "analysis": analysis, "restart": restart}
}

func (s *serverState) queryXrayStats(server string, reset bool) map[string]any {
	args := []string{"api", "statsquery", "--server=" + server, "-timeout", "3", "-pattern", "traffic"}
	if reset {
		args = append(args, "-reset")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "xray", args...)
	cmd.Env = s.xrayEnv()
	prepareTimeoutCommand(cmd)
	out, err := boundedOutput(cmd)
	stdout := strings.TrimSpace(string(out))
	result := map[string]any{"ok": err == nil, "stdout": stdout, "stderr": "", "message": ""}
	if ctx.Err() == context.DeadlineExceeded {
		result["ok"] = false
		result["stderr"] = "xray api statsquery превысил лимит времени"
		return result
	}
	if err != nil {
		result["stderr"] = strings.TrimSpace(stdout + "\n" + err.Error())
		result["message"] = err.Error()
	}
	return result
}

func (s *serverState) xrayTrafficStats(cfg map[string]any, reset bool) map[string]any {
	info := rxraystats.APIInfo(cfg)
	if info["enabled"] != true {
		return map[string]any{"ok": true, "enabled": false, "settings": info, "outbounds": []any{}, "groups": map[string]any{}}
	}
	if !reset {
		now := time.Now()
		s.metricsMu.Lock()
		if s.xrayStatsCache != nil && now.Sub(s.xrayStatsAt) < 15*time.Second {
			cached := s.xrayStatsCache
			s.metricsMu.Unlock()
			return cached
		}
		s.metricsMu.Unlock()
	}
	server := fmt.Sprint(info["server"])
	query := s.queryXrayStats(server, reset)
	if query["ok"] != true {
		failed := map[string]any{"ok": false, "enabled": true, "settings": info, "outbounds": []any{}, "groups": map[string]any{}, "stderr": query["stderr"]}
		if !reset {
			s.metricsMu.Lock()
			s.xrayStatsCache = failed
			s.xrayStatsAt = time.Now()
			s.metricsMu.Unlock()
		}
		return failed
	}
	counters := rxraystats.ParseOutput(fmt.Sprint(query["stdout"]))
	now := time.Now()
	prev := map[string]uint64{}
	elapsed := 0.0
	s.metricsMu.Lock()
	if reset {
		s.prevXrayStats = nil
		s.prevXrayStatsAt = time.Time{}
		s.xrayStatsCache = nil
		s.xrayStatsAt = time.Time{}
	} else {
		for key, value := range s.prevXrayStats {
			prev[key] = value
		}
		if !s.prevXrayStatsAt.IsZero() {
			elapsed = now.Sub(s.prevXrayStatsAt).Seconds()
		}
	}
	s.prevXrayStats = counters
	s.prevXrayStatsAt = now
	s.metricsMu.Unlock()

	result := rxraystats.TrafficResult(counters, prev, elapsed, rxraystats.OutboundProtocols(cfg), now)
	result["ok"] = true
	result["enabled"] = true
	result["reset"] = reset
	result["settings"] = info
	result["server"] = server
	if !reset {
		s.metricsMu.Lock()
		s.xrayStatsCache = result
		s.xrayStatsAt = now
		s.metricsMu.Unlock()
	}
	return result
}

func (s *serverState) systemSamplerInstance() *rsystem.Sampler {
	s.metricsMu.Lock()
	defer s.metricsMu.Unlock()
	if s.systemSampler == nil {
		s.systemSampler = rsystem.NewSampler()
	}
	return s.systemSampler
}

func (s *serverState) systemMetrics() map[string]any {
	return s.systemSamplerInstance().Metrics()
}

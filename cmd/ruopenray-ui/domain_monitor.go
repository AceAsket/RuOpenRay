package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/AceAsket/RuOpenRay/internal/domainmon"
	"github.com/AceAsket/RuOpenRay/internal/logview"
)

func (s *serverState) domainMonitor(w http.ResponseWriter, r *http.Request) {
	limit := number(firstNonEmpty(r.URL.Query().Get("limit"), "1000"), 1000)
	writeJSON(w, 200, s.domainMonitorPayload(limit))
}

func (s *serverState) invalidateDomainMonitorCaches() {
	s.domainMonitorCache1000.invalidate()
	s.domainMonitorCache1200.invalidate()
	s.monitorMu.Lock()
	s.monitorOther = nil
	s.monitorMu.Unlock()
}

func (s *serverState) domainMonitorPayload(limit int) map[string]any {
	if limit < 100 {
		limit = 100
	}
	if limit > 4000 {
		limit = 4000
	}
	switch limit {
	case 1000:
		return s.domainMonitorCache1000.get(2500*time.Millisecond, func() map[string]any {
			return s.buildDomainMonitorPayload(1000)
		})
	case 1200:
		return s.domainMonitorCache1200.get(2500*time.Millisecond, func() map[string]any {
			return s.buildDomainMonitorPayload(1200)
		})
	default:
		s.monitorMu.Lock()
		c := s.monitorOther[limit]
		if c == nil {
			if s.monitorOther == nil || len(s.monitorOther) >= 3 {
				s.monitorOther = map[int]*integrationStatusCache{}
			}
			c = &integrationStatusCache{}
			s.monitorOther[limit] = c
		}
		s.monitorMu.Unlock()
		return c.get(2500*time.Millisecond, func() map[string]any { return s.buildDomainMonitorPayload(limit) })
	}
}

func (s *serverState) buildDomainMonitorPayload(limit int) map[string]any {
	leases := dhcpLeases(s.cfg.DataDir)
	devices := map[string]string{}
	knownDevices := []domainmon.Device{}
	for _, lease := range leases {
		ip := strings.TrimSpace(fmt.Sprint(lease["ip"]))
		name := strings.TrimSpace(fmt.Sprint(lease["name"]))
		if ip != "" && name != "" && name != "<nil>" {
			devices[ip] = name
		}
		if ip != "" {
			knownDevices = append(knownDevices, domainmon.Device{IP: ip, Name: firstNonEmpty(name, ip)})
		}
	}
	status := s.domainMonitorRuntime()
	var events []domainmon.Event
	source := "stopped"
	sourcePath := ""
	adguardInfo := map[string]any{"configured": false, "available": false, "count": 0, "blocked": 0}
	if status.Running {
		events, source, sourcePath, adguardInfo = s.domainMonitorEvents(devices, limit)
	}
	if events == nil {
		events = []domainmon.Event{}
	}
	sort.SliceStable(events, func(i, j int) bool {
		if events[i].Timestamp == events[j].Timestamp {
			return i < j
		}
		return events[i].Timestamp > events[j].Timestamp
	})
	aggregates := domainmon.AggregateDomainEvents(events)
	stats := domainmon.Stats(events, aggregates)
	return map[string]any{
		"ok":         true,
		"source":     source,
		"sourcePath": sourcePath,
		"running":    status.Running,
		"enabled":    status.Enabled,
		"external":   status.External,
		"service":    status.Service,
		"available":  status.Available,
		"hint":       status.Hint,
		"dnsmasq":    s.dnsmasqMonitorInfo(),
		"adguard":    adguardInfo,
		"updatedAt":  time.Now().Format(time.RFC3339),
		"events":     events,
		"domains":    aggregates,
		"anomalies":  domainmon.Anomalies(aggregates),
		"devices":    domainmon.AggregateDevicesWithKnown(events, knownDevices),
		"stats":      stats,
	}
}

func (s *serverState) adGuardMonitorEvents(devices map[string]string, limit int) ([]domainmon.Event, map[string]any) {
	info := map[string]any{"configured": false, "available": false, "count": 0, "blocked": 0}
	cfg, err := s.loadAdGuardSettings()
	if err != nil || strings.TrimSpace(cfg.URL) == "" {
		return nil, info
	}
	info["configured"] = true
	fetchLimit := limit
	if fetchLimit < 100 {
		fetchLimit = 100
	}
	if fetchLimit > 250 {
		fetchLimit = 250
	}

	s.adguardQueryLogMu.Lock()
	cachedRaw := s.adguardQueryLogRaw
	cachedErr := s.adguardQueryLogErr
	cacheFresh := s.adguardQueryLogURL == fmt.Sprintf("%s/%d", cfg.URL, fetchLimit) && time.Since(s.adguardQueryLogAt) < 3*time.Second
	s.adguardQueryLogMu.Unlock()

	var raw map[string]any
	var fetchErr string
	if cacheFresh && (cachedRaw != nil || cachedErr != "") {
		raw = cachedRaw
		fetchErr = cachedErr
	} else {
		var fetched map[string]any
		callErr := adGuardCallTimeout(cfg, fmt.Sprintf("querylog?limit=%d", fetchLimit), nil, &fetched, 2*time.Second)
		if callErr != nil {
			fetchErr = callErr.Error()
		} else {
			raw = fetched
		}
		s.adguardQueryLogMu.Lock()
		s.adguardQueryLogURL = fmt.Sprintf("%s/%d", cfg.URL, fetchLimit)
		s.adguardQueryLogAt = time.Now()
		s.adguardQueryLogRaw = raw
		s.adguardQueryLogErr = fetchErr
		s.adguardQueryLogMu.Unlock()
	}

	if fetchErr != "" {
		info["error"] = fetchErr
		return nil, info
	}
	events := domainmon.ParseAdGuardQueryLog(raw, devices, fetchLimit)
	blocked := 0
	for _, ev := range events {
		if ev.Outbound == "adguard-block" {
			blocked++
		}
	}
	info["available"] = true
	info["count"] = len(events)
	info["blocked"] = blocked
	return events, info
}

func (s *serverState) domainMonitorEvents(devices map[string]string, limit int) ([]domainmon.Event, string, string, map[string]any) {
	logreadAll := ""
	if runtime.GOOS != "windows" {
		if result := runTimeout(3*time.Second, "logread", "-l", "1500"); result["ok"] == true {
			logreadAll = fmt.Sprint(result["stdout"])
		}
	}
	content, path := s.monitorLogContentWithLogread(logreadAll)
	events := domainmon.ParseXrayDomainLines(content, devices)
	sources := []string{}
	if len(events) > 0 || path != "" {
		sources = append(sources, "xray-access")
	}
	if boolMap(s.dnsmasqMonitorInfo(), "logqueries") {
		dnsmasqContent, dnsmasqPath := filterLogreadLines(logreadAll, "dnsmasq", "logread:dnsmasq")
		dnsmasqEvents := domainmon.ParseDnsmasqLines(dnsmasqContent, devices)
		if len(dnsmasqEvents) > 0 {
			events = append(events, dnsmasqEvents...)
			sources = append(sources, "dnsmasq")
			if path != "" {
				path += ", "
			}
			path += dnsmasqPath
		}
	}
	adguardEvents, adguardInfo := s.adGuardMonitorEvents(devices, limit)
	if len(adguardEvents) > 0 {
		events = append(events, adguardEvents...)
		sources = append(sources, "adguard")
		if path != "" {
			path += ", "
		}
		path += "adguard:querylog"
	}
	if len(sources) == 0 {
		sources = append(sources, "xray-access")
	}
	sort.SliceStable(events, func(i, j int) bool {
		if events[i].Timestamp == events[j].Timestamp {
			return i < j
		}
		return events[i].Timestamp < events[j].Timestamp
	})
	return domainmon.TrimEvents(events, limit), strings.Join(sources, "+"), path, adguardInfo
}

type domainMonitorRuntime struct {
	Running   bool   `json:"running"`
	Enabled   bool   `json:"enabled"`
	External  bool   `json:"external"`
	Available bool   `json:"available"`
	Service   string `json:"service"`
	Hint      string `json:"hint"`
}

func (s *serverState) domainMonitorStatePath() string {
	return filepath.Join(s.cfg.DataDir, "domain-monitor.enabled")
}

func (s *serverState) domainMonitorEnabled() bool {
	body, err := os.ReadFile(s.domainMonitorStatePath())
	if err != nil {
		return true
	}
	return strings.TrimSpace(string(body)) != "0"
}

func (s *serverState) setDomainMonitorEnabled(enabled bool) error {
	if err := os.MkdirAll(s.cfg.DataDir, 0o755); err != nil {
		return err
	}
	value := "0"
	if enabled {
		value = "1"
	}
	return writeFileAtomic(s.domainMonitorStatePath(), []byte(value+"\n"), 0o600)
}

func (s *serverState) domainMonitorRuntime() domainMonitorRuntime {
	enabled := s.domainMonitorEnabled()
	hint := "Режим наблюдения: RuOpenRay читает access/error/DNS-логи Xray, logread роутера и журнал AdGuard Home."
	return domainMonitorRuntime{
		Running: enabled, Enabled: enabled, External: false, Available: true, Service: "", Hint: hint,
	}
}

func (s *serverState) controlDomainMonitor(payload map[string]any) map[string]any {
	action := strings.ToLower(strings.TrimSpace(fmt.Sprint(payload["action"])))
	result := map[string]any{"ok": true, "stdout": ""}
	switch action {
	case "start":
		if err := s.setDomainMonitorEnabled(true); err != nil {
			return map[string]any{"ok": false, "stderr": err.Error(), "status": s.domainMonitorRuntime()}
		}
		result["stdout"] = "SNI-монитор включен"
	case "stop":
		if err := s.setDomainMonitorEnabled(false); err != nil {
			return map[string]any{"ok": false, "stderr": err.Error(), "status": s.domainMonitorRuntime()}
		}
		result["stdout"] = "SNI-монитор остановлен"
	case "clear":
		return s.clearDomainMonitorLogs()
	case "dnsmasq-logqueries":
		return s.setDnsmasqLogqueries(boolPayload(payload, "enabled", false))
	default:
		return map[string]any{"ok": false, "stderr": "Неизвестное действие монитора", "status": s.domainMonitorRuntime()}
	}
	result["status"] = s.domainMonitorRuntime()
	return result
}

func (s *serverState) setDnsmasqLogqueries(enabled bool) map[string]any {
	if runtime.GOOS == "windows" {
		return map[string]any{"ok": false, "stderr": "Настройка dnsmasq доступна только на роутере", "status": s.domainMonitorRuntime(), "dnsmasq": s.dnsmasqMonitorInfo()}
	}
	if !commandExists("uci") {
		return map[string]any{"ok": false, "stderr": "uci не найден: RuOpenRay не может изменить настройки dnsmasq", "status": s.domainMonitorRuntime(), "dnsmasq": s.dnsmasqMonitorInfo()}
	}
	value := "0"
	if enabled {
		value = "1"
	}
	steps := []map[string]any{
		runTimeout(8*time.Second, "uci", "set", "dhcp.@dnsmasq[0].logqueries="+value),
		runTimeout(8*time.Second, "uci", "commit", "dhcp"),
	}
	if _, err := os.Stat("/etc/init.d/dnsmasq"); err == nil {
		steps = append(steps, runTimeout(12*time.Second, "/etc/init.d/dnsmasq", "restart"))
	} else if commandExists("service") {
		steps = append(steps, runTimeout(12*time.Second, "service", "dnsmasq", "restart"))
	}
	ok := true
	for _, step := range steps {
		if step["ok"] != true {
			ok = false
			break
		}
	}
	s.dnsmasqLogQueriesMu.Lock()
	s.dnsmasqLogQueriesSet = false
	s.dnsmasqLogQueriesMu.Unlock()
	s.invalidateDomainMonitorCaches()
	stdout := "dnsmasq parser выключен: новые DNS-запросы dnsmasq больше не будут писаться в logread"
	if enabled {
		stdout = "dnsmasq parser включен: RuOpenRay будет читать query[] из logread и привязывать DNS к LAN-устройствам"
	}
	return map[string]any{
		"ok":      ok,
		"stdout":  stdout,
		"stderr":  concatCommandOutput(steps...),
		"steps":   steps,
		"status":  s.domainMonitorRuntime(),
		"dnsmasq": s.dnsmasqMonitorInfo(),
	}
}

func (s *serverState) clearDomainMonitorLogs() map[string]any {
	s.invalidateDomainMonitorCaches()
	return map[string]any{
		"ok": true, "deleted": 0, "freed": int64(0), "status": s.domainMonitorRuntime(),
		"stdout": "Монитор доменов читает текущие логи Xray и logread. Файлы не очищались; для очистки используйте Настройки -> Логи.",
	}
}

func (s *serverState) monitorLogContent() (string, string) {
	return s.monitorLogContentWithLogread("")
}

func filterLogreadLines(raw, needle, label string) (string, string) {
	if raw == "" {
		return "", ""
	}
	var out strings.Builder
	for _, line := range strings.Split(raw, "\n") {
		if strings.Contains(strings.ToLower(line), needle) {
			out.WriteString(line)
			out.WriteByte('\n')
		}
	}
	text := strings.TrimSpace(out.String())
	if text == "" {
		return "", ""
	}
	return text, label
}

func (s *serverState) monitorLogContentWithLogread(logreadAll string) (string, string) {
	var blocks []string
	var sourcePaths []string
	paths := []string{
		s.defaultAccessLogPath(),
		legacyAccessLogPath,
		filepath.Join(s.cfg.DataDir, "access.log"),
		s.defaultErrorLogPath(),
		legacyErrorLogPath,
		filepath.Join(s.cfg.DataDir, "error.log"),
	}
	if settings := s.loggingSettings(); settings != nil {
		if settings["accessLog"] == true {
			paths = append(paths, cleanLogPath(fmt.Sprint(settings["accessPath"]), ""))
		}
		if settings["errorLog"] == true {
			paths = append(paths, cleanLogPath(fmt.Sprint(settings["errorPath"]), ""))
		}
	}
	seenPaths := map[string]bool{}
	for _, path := range paths {
		if path == "" || seenPaths[path] || checkRAMLogPath(path) != nil {
			continue
		}
		seenPaths[path] = true
		body, err := logview.TailFile(path, 2000)
		if err == nil && strings.TrimSpace(body) != "" {
			blocks = append(blocks, body)
			sourcePaths = append(sourcePaths, path)
		}
	}
	if runtime.GOOS != "windows" {
		if logreadAll != "" {
			if output, label := filterLogreadLines(logreadAll, "xray", "logread:xray"); output != "" {
				blocks = append(blocks, output)
				sourcePaths = append(sourcePaths, label)
			}
		} else if result := runTimeout(3*time.Second, "logread", "-l", "1500", "-e", "xray"); result["ok"] == true {
			if output := strings.TrimSpace(fmt.Sprint(result["stdout"])); output != "" && output != "<nil>" {
				blocks = append(blocks, output)
				sourcePaths = append(sourcePaths, "logread:xray")
			}
		}
	}
	return strings.Join(blocks, "\n"), strings.Join(sourcePaths, ", ")
}

func (s *serverState) dnsmasqLogContent() (string, string) {
	if runtime.GOOS == "windows" {
		return "", ""
	}
	result := runTimeout(3*time.Second, "logread", "-l", "1500", "-e", "dnsmasq")
	if result["ok"] != true {
		return "", ""
	}
	output := strings.TrimSpace(fmt.Sprint(result["stdout"]))
	if output == "" || output == "<nil>" {
		return "", ""
	}
	return output, "logread:dnsmasq"
}

func (s *serverState) dnsmasqMonitorInfo() map[string]any {
	s.dnsmasqLogQueriesMu.Lock()
	if s.dnsmasqLogQueriesSet && time.Since(s.dnsmasqLogQueriesAt) < 60*time.Second {
		val := s.dnsmasqLogQueriesVal
		s.dnsmasqLogQueriesMu.Unlock()
		return map[string]any{
			"logqueries": val,
			"source":     "logread:dnsmasq",
			"hint":       "Если включить logqueries в dnsmasq, RuOpenRay сможет парсить строки query[...] и привязывать DNS-домены к IP LAN-клиента.",
		}
	}
	s.dnsmasqLogQueriesMu.Unlock()

	logqueries := false
	if runtime.GOOS != "windows" {
		logqueries = strings.TrimSpace(fmt.Sprint(runTimeout(3*time.Second, "uci", "-q", "get", "dhcp.@dnsmasq[0].logqueries")["stdout"])) == "1"
	}
	s.dnsmasqLogQueriesMu.Lock()
	s.dnsmasqLogQueriesVal = logqueries
	s.dnsmasqLogQueriesSet = true
	s.dnsmasqLogQueriesAt = time.Now()
	s.dnsmasqLogQueriesMu.Unlock()
	return map[string]any{
		"logqueries": logqueries,
		"source":     "logread:dnsmasq",
		"hint":       "Если включить logqueries в dnsmasq, RuOpenRay сможет парсить строки query[...] и привязывать DNS-домены к IP LAN-клиента.",
	}
}

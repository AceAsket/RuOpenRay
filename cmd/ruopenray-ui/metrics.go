package main

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

func promEscapeLabel(value string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	return r.Replace(value)
}

func asFloatMetric(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case uint64:
		return float64(v), true
	case bool:
		if v {
			return 1, true
		}
		return 0, true
	default:
		return 0, false
	}
}

func (s *serverState) writePrometheusMetrics(w http.ResponseWriter, restricted bool) {
	status, _ := s.statusPayload()
	if status == nil {
		status = map[string]any{}
	}
	var b strings.Builder
	b.WriteString("# HELP ruopenray_info RuOpenRay UI build information.\n")
	b.WriteString("# TYPE ruopenray_info gauge\n")
	fmt.Fprintf(&b, "ruopenray_info{version=%q} 1\n", promEscapeLabel(appVersion))

	uptime := time.Since(s.started).Seconds()
	if s.started.IsZero() {
		uptime = 0
	}
	b.WriteString("# HELP ruopenray_ui_uptime_seconds RuOpenRay UI process uptime in seconds.\n")
	b.WriteString("# TYPE ruopenray_ui_uptime_seconds gauge\n")
	fmt.Fprintf(&b, "ruopenray_ui_uptime_seconds %.1f\n", uptime)

	service := mapValue(status["service"])
	running := 0
	if service["running"] == true {
		running = 1
	}
	b.WriteString("# HELP ruopenray_xray_running Whether managed Xray service is running (1=yes, 0=no).\n")
	b.WriteString("# TYPE ruopenray_xray_running gauge\n")
	fmt.Fprintf(&b, "ruopenray_xray_running %d\n", running)

	sys := mapValue(status["system"])
	if cpu, ok := asFloatMetric(sys["cpuPercent"]); ok {
		b.WriteString("# HELP ruopenray_system_cpu_percent Router CPU utilization percent.\n")
		b.WriteString("# TYPE ruopenray_system_cpu_percent gauge\n")
		fmt.Fprintf(&b, "ruopenray_system_cpu_percent %.2f\n", cpu)
	}
	if mem := mapValue(sys["memory"]); len(mem) > 0 {
		if total, ok := asFloatMetric(mem["total"]); ok {
			b.WriteString("# HELP ruopenray_system_memory_bytes Router memory usage in bytes.\n")
			b.WriteString("# TYPE ruopenray_system_memory_bytes gauge\n")
			fmt.Fprintf(&b, "ruopenray_system_memory_bytes{kind=\"total\"} %.0f\n", total)
			if used, ok2 := asFloatMetric(mem["used"]); ok2 {
				fmt.Fprintf(&b, "ruopenray_system_memory_bytes{kind=\"used\"} %.0f\n", used)
			}
		}
	}
	if disk := mapValue(sys["disk"]); len(disk) > 0 {
		if total, ok := asFloatMetric(disk["total"]); ok {
			b.WriteString("# HELP ruopenray_system_disk_bytes Router overlay disk space in bytes.\n")
			b.WriteString("# TYPE ruopenray_system_disk_bytes gauge\n")
			fmt.Fprintf(&b, "ruopenray_system_disk_bytes{kind=\"total\"} %.0f\n", total)
			if free, ok2 := asFloatMetric(disk["free"]); ok2 {
				fmt.Fprintf(&b, "ruopenray_system_disk_bytes{kind=\"free\"} %.0f\n", free)
			}
		}
	}
	if traffic := mapValue(sys["traffic"]); len(traffic) > 0 {
		iface := promEscapeLabel(stringsTrim(traffic["interface"]))
		if rx, ok := asFloatMetric(traffic["rxBytes"]); ok {
			b.WriteString("# HELP ruopenray_traffic_bytes_total Router interface traffic counters.\n")
			b.WriteString("# TYPE ruopenray_traffic_bytes_total counter\n")
			fmt.Fprintf(&b, "ruopenray_traffic_bytes_total{interface=\"%s\",direction=\"rx\"} %.0f\n", iface, rx)
		}
		if tx, ok := asFloatMetric(traffic["txBytes"]); ok {
			fmt.Fprintf(&b, "ruopenray_traffic_bytes_total{interface=\"%s\",direction=\"tx\"} %.0f\n", iface, tx)
		}
	}

	cfgMeta := mapValue(status["config"])
	if rules, ok := asFloatMetric(cfgMeta["routingRules"]); ok {
		b.WriteString("# HELP ruopenray_routing_rules_total Number of routing rules in active Xray config.\n")
		b.WriteString("# TYPE ruopenray_routing_rules_total gauge\n")
		fmt.Fprintf(&b, "ruopenray_routing_rules_total %.0f\n", rules)
	}
	if outbounds, ok := asFloatMetric(cfgMeta["outbounds"]); ok {
		b.WriteString("# HELP ruopenray_outbounds_total Number of outbounds in active Xray config.\n")
		b.WriteString("# TYPE ruopenray_outbounds_total gauge\n")
		fmt.Fprintf(&b, "ruopenray_outbounds_total %.0f\n", outbounds)
	}

	store := s.readOutboundCheckResultsStore()
	if len(store.Results) > 0 {
		tags := make([]string, 0, len(store.Results))
		for tag := range store.Results {
			tags = append(tags, tag)
		}
		sort.Strings(tags)
		b.WriteString("# HELP ruopenray_outbound_check_ok Latest outbound health check status (1=ok, 0=fail).\n")
		b.WriteString("# TYPE ruopenray_outbound_check_ok gauge\n")
		b.WriteString("# HELP ruopenray_outbound_check_latency_ms Latest outbound health check latency in milliseconds.\n")
		b.WriteString("# TYPE ruopenray_outbound_check_latency_ms gauge\n")
		for _, tag := range tags {
			item := store.Results[tag]
			okVal := 0
			if item["ok"] == true {
				okVal = 1
			}
			escaped := promEscapeLabel(tag)
			fmt.Fprintf(&b, "ruopenray_outbound_check_ok{tag=\"%s\"} %d\n", escaped, okVal)
			if latency, ok := asFloatMetric(item["latencyMs"]); ok && latency >= 0 {
				fmt.Fprintf(&b, "ruopenray_outbound_check_latency_ms{tag=\"%s\"} %.0f\n", escaped, latency)
			}
		}
	}

	if xstats := mapValue(status["xrayStats"]); xstats["enabled"] == true {
		if items, ok := xstats["outbounds"].([]any); ok && len(items) > 0 {
			b.WriteString("# HELP ruopenray_xray_outbound_bytes_total Xray per-outbound traffic bytes.\n")
			b.WriteString("# TYPE ruopenray_xray_outbound_bytes_total counter\n")
			for _, raw := range items {
				entry := mapValue(raw)
				tag := promEscapeLabel(stringsTrim(entry["tag"]))
				if tag == "" {
					continue
				}
				if up, ok := asFloatMetric(entry["uplink"]); ok {
					fmt.Fprintf(&b, "ruopenray_xray_outbound_bytes_total{tag=\"%s\",direction=\"uplink\"} %.0f\n", tag, up)
				}
				if down, ok := asFloatMetric(entry["downlink"]); ok {
					fmt.Fprintf(&b, "ruopenray_xray_outbound_bytes_total{tag=\"%s\",direction=\"downlink\"} %.0f\n", tag, down)
				}
			}
		}
	}

	failover := mapValue(status["failover"])
	if switches, ok := asFloatMetric(failover["switchesTotal"]); ok {
		b.WriteString("# HELP ruopenray_failover_switches_total Total automatic failover tunnel switches.\n")
		b.WriteString("# TYPE ruopenray_failover_switches_total counter\n")
		fmt.Fprintf(&b, "ruopenray_failover_switches_total %.0f\n", switches)
	}
	if fails, ok := asFloatMetric(failover["consecutiveFails"]); ok {
		b.WriteString("# HELP ruopenray_watchdog_consecutive_failures Consecutive failed active tunnel checks in failover watchdog.\n")
		b.WriteString("# TYPE ruopenray_watchdog_consecutive_failures gauge\n")
		fmt.Fprintf(&b, "ruopenray_watchdog_consecutive_failures %.0f\n", fails)
	}
	if ipv6 := mapValue(status["ipv6"]); len(ipv6) > 0 {
		risk := 0
		if ipv6["leakRisk"] == true {
			risk = 1
		}
		b.WriteString("# HELP ruopenray_ipv6_leak_risk Whether global IPv6 is active alongside IPv4 TPROXY without IPv6 leak guard (1=risk, 0=ok).\n")
		b.WriteString("# TYPE ruopenray_ipv6_leak_risk gauge\n")
		fmt.Fprintf(&b, "ruopenray_ipv6_leak_risk %d\n", risk)
	}
	if appMeta := mapValue(status["app"]); len(appMeta) > 0 && !restricted {
		defPwd := 0
		if appMeta["defaultPassword"] == true {
			defPwd = 1
		}
		b.WriteString("# HELP ruopenray_default_password Whether the default panel password is still in use (1=yes, 0=no).\n")
		b.WriteString("# TYPE ruopenray_default_password gauge\n")
		fmt.Fprintf(&b, "ruopenray_default_password %d\n", defPwd)
	}
	if b4 := s.cachedB4Status(); b4["available"] == true {
		b4Run := 0
		if b4["running"] == true {
			b4Run = 1
		}
		b4Direct := 0
		if b4["directEnabled"] == true {
			b4Direct = 1
		}
		b.WriteString("# HELP ruopenray_b4_running Whether B4 service/process is running (1=yes, 0=no).\n")
		b.WriteString("# TYPE ruopenray_b4_running gauge\n")
		fmt.Fprintf(&b, "ruopenray_b4_running %d\n", b4Run)
		b.WriteString("# HELP ruopenray_b4_direct_enabled Whether RuOpenRay managed direct->B4 NFQUEUE is enabled (1=yes, 0=no).\n")
		b.WriteString("# TYPE ruopenray_b4_direct_enabled gauge\n")
		fmt.Fprintf(&b, "ruopenray_b4_direct_enabled %d\n", b4Direct)
		b4API := mapValue(b4["api"])
		if engine := mapValue(b4API["engine"]); len(engine) > 0 {
			engRun := 0
			if stringValue(engine["state"]) == "running" {
				engRun = 1
			}
			b.WriteString("# HELP ruopenray_b4_engine_running Whether B4 NFQUEUE engine reports running state (1=yes, 0=no).\n")
			b.WriteString("# TYPE ruopenray_b4_engine_running gauge\n")
			fmt.Fprintf(&b, "ruopenray_b4_engine_running %d\n", engRun)
		}
		if b4Metrics := mapValue(b4API["metrics"]); len(b4Metrics) > 0 {
			if conn, ok := asFloatMetric(b4Metrics["connections"]); ok {
				b.WriteString("# HELP ruopenray_b4_connections_total Total connections observed by B4.\n")
				b.WriteString("# TYPE ruopenray_b4_connections_total counter\n")
				fmt.Fprintf(&b, "ruopenray_b4_connections_total %.0f\n", conn)
			}
			if blocked, ok := asFloatMetric(b4Metrics["blocked_total"]); ok {
				b.WriteString("# HELP ruopenray_b4_blocked_total Total connections blocked or dropped by B4.\n")
				b.WriteString("# TYPE ruopenray_b4_blocked_total counter\n")
				fmt.Fprintf(&b, "ruopenray_b4_blocked_total %.0f\n", blocked)
			}
		}
	}

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}

func (s *serverState) healthHistoryPayload() map[string]any {
	store := s.readOutboundCheckResultsStore()
	tags := make([]string, 0, len(store.History))
	for tag := range store.History {
		tags = append(tags, tag)
	}
	sort.Strings(tags)

	summary := make([]map[string]any, 0, len(tags))
	transitions := make([]map[string]any, 0, 32)
	for _, tag := range tags {
		entries := store.History[tag]
		total := len(entries)
		passed := 0
		var latencySum float64
		latencyCount := 0
		lastFailure := ""
		for i, entry := range entries {
			ok := entry["ok"] == true
			if ok {
				passed++
				if lat, has := asFloatMetric(entry["latencyMs"]); has && lat > 0 {
					latencySum += lat
					latencyCount++
				}
			} else if lastFailure == "" {
				lastFailure = stringsTrim(entry["checkedAt"])
			}
			// History is newest-first; detect state flips against the older neighbor.
			if i+1 < len(entries) {
				prevOK := entries[i+1]["ok"] == true
				if ok != prevOK {
					stateLabel := "recovered"
					if !ok {
						stateLabel = "degraded"
					}
					transitions = append(transitions, map[string]any{
						"tag":       tag,
						"event":     stateLabel,
						"at":        stringsTrim(entry["checkedAt"]),
						"latencyMs": entry["latencyMs"],
						"error":     stringsTrim(entry["error"]),
					})
				}
			}
		}
		uptimePct := 0.0
		if total > 0 {
			uptimePct = float64(passed*1000/total) / 10.0
		}
		avgLatency := 0.0
		if latencyCount > 0 {
			avgLatency = float64(int(latencySum/float64(latencyCount) + 0.5))
		}
		summary = append(summary, map[string]any{
			"tag":          tag,
			"checks":       total,
			"passed":       passed,
			"uptimePct":    uptimePct,
			"avgLatencyMs": avgLatency,
			"lastFailure":  lastFailure,
			"latest":       store.Results[tag],
		})
	}
	sort.Slice(transitions, func(i, j int) bool {
		return fmt.Sprint(transitions[i]["at"]) > fmt.Sprint(transitions[j]["at"])
	})
	if len(transitions) > 50 {
		transitions = transitions[:50]
	}
	return map[string]any{
		"ok":          true,
		"updatedAt":   store.UpdatedAt,
		"summary":     summary,
		"transitions": transitions,
		"history":     store.History,
		"settings":    store.HistorySettings,
	}
}

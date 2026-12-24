package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	switchHistoryLimit  = 100
	switchHistoryFile   = "switch-history.json"
	flightRecorderLimit = 200
	flightRecorderFile  = "flight-recorder.json"
	flightDedupWindow   = 10 * time.Minute
)

type switchHistoryEntry struct {
	At     string `json:"at"`
	Group  string `json:"group"`
	From   string `json:"from"`
	To     string `json:"to"`
	Reason string `json:"reason"`
	Detail string `json:"detail,omitempty"`
}

type flightEvent struct {
	At       string         `json:"at"`
	Kind     string         `json:"kind"`
	Severity string         `json:"severity"`
	Summary  string         `json:"summary"`
	Meta     map[string]any `json:"meta,omitempty"`
}

func (s *serverState) switchHistoryPath() string {
	return filepath.Join(s.cfg.DataDir, switchHistoryFile)
}

func (s *serverState) flightRecorderPath() string {
	return filepath.Join(s.cfg.DataDir, flightRecorderFile)
}

func (s *serverState) loadSwitchHistoryLocked() {
	if s.switchHistoryLoaded {
		return
	}
	body, err := os.ReadFile(s.switchHistoryPath())
	if err != nil {
		if os.IsNotExist(err) {
			s.switchHistoryLoaded = true
			s.switchHistoryErr = ""
			return
		}
		s.switchHistoryErr = err.Error()
		return
	}
	var items []switchHistoryEntry
	if err := json.Unmarshal(body, &items); err != nil {
		s.switchHistoryErr = err.Error()
		return
	}
	if len(items) > switchHistoryLimit {
		items = items[len(items)-switchHistoryLimit:]
	}
	s.switchHistory = items
	s.switchHistoryLoaded = true
	s.switchHistoryErr = ""
}

func (s *serverState) loadFlightEventsLocked() {
	if s.flightEventsLoaded {
		return
	}
	body, err := os.ReadFile(s.flightRecorderPath())
	if err != nil {
		if os.IsNotExist(err) {
			s.flightEventsLoaded = true
			s.flightEventsErr = ""
			return
		}
		s.flightEventsErr = err.Error()
		return
	}
	var items []flightEvent
	if err := json.Unmarshal(body, &items); err != nil {
		s.flightEventsErr = err.Error()
		return
	}
	if len(items) > flightRecorderLimit {
		items = items[len(items)-flightRecorderLimit:]
	}
	s.flightEvents = items
	s.flightEventsLoaded = true
	s.flightEventsErr = ""
}

func (s *serverState) saveTelemetryLocked(path string, value any) error {
	if s.cfg.DataDir == "" {
		return errors.New("каталог данных не задан")
	}
	if err := os.MkdirAll(s.cfg.DataDir, 0o755); err != nil {
		return err
	}
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, body, 0o600)
}

func (s *serverState) recordSwitchEvent(group, from, to, reason, detail string) {
	now := time.Now().UTC().Format(time.RFC3339)
	entry := switchHistoryEntry{
		At:     now,
		Group:  strings.TrimSpace(group),
		From:   strings.TrimSpace(from),
		To:     strings.TrimSpace(to),
		Reason: strings.TrimSpace(reason),
		Detail: strings.TrimSpace(detail),
	}
	s.telemetryMu.Lock()
	s.loadSwitchHistoryLocked()
	next := append(append([]switchHistoryEntry(nil), s.switchHistory...), entry)
	if len(next) > switchHistoryLimit {
		next = next[len(next)-switchHistoryLimit:]
	}
	if err := s.saveTelemetryLocked(s.switchHistoryPath(), next); err != nil {
		s.switchHistoryErr = err.Error()
		log.Printf("switch-history save error: %v", err)
	} else {
		s.switchHistory = next
		s.switchHistoryLoaded = true
		s.switchHistoryErr = ""
	}
	s.telemetryMu.Unlock()

	sev := "info"
	if entry.Reason == "failover" {
		sev = "warn"
	}
	s.recordFlightEvent("switch", sev, fmt.Sprintf("%s: %s → %s (%s)", entry.Group, entry.From, entry.To, entry.Reason), map[string]any{
		"group":  entry.Group,
		"from":   entry.From,
		"to":     entry.To,
		"reason": entry.Reason,
	})
}

func (s *serverState) switchHistoryReport() map[string]any {
	s.telemetryMu.Lock()
	s.loadSwitchHistoryLocked()
	items := make([]switchHistoryEntry, len(s.switchHistory))
	for i := range s.switchHistory {
		items[i] = s.switchHistory[len(s.switchHistory)-1-i]
	}
	loadErr := s.switchHistoryErr
	s.telemetryMu.Unlock()
	out := map[string]any{
		"ok":     loadErr == "",
		"limit":  switchHistoryLimit,
		"events": items,
	}
	if loadErr != "" {
		out["error"] = loadErr
	}
	return out
}

func (s *serverState) redactedSwitchHistoryReport(tags map[string]string) map[string]any {
	alias := func(raw string) string {
		clean := strings.TrimSpace(raw)
		if clean == "" {
			return ""
		}
		if tags != nil && tags[clean] != "" {
			return tags[clean]
		}
		if strings.HasPrefix(clean, "#") || clean == "direct" || clean == "block" || clean == "blackhole" {
			return clean
		}
		return "proxy-redacted"
	}
	s.telemetryMu.Lock()
	s.loadSwitchHistoryLocked()
	items := make([]map[string]any, 0, len(s.switchHistory))
	for i := len(s.switchHistory) - 1; i >= 0; i-- {
		ev := s.switchHistory[i]
		items = append(items, map[string]any{
			"at":     ev.At,
			"group":  ev.Group,
			"from":   alias(ev.From),
			"to":     alias(ev.To),
			"reason": ev.Reason,
		})
	}
	s.telemetryMu.Unlock()
	return map[string]any{
		"ok":         true,
		"anonymized": true,
		"limit":      switchHistoryLimit,
		"events":     items,
	}
}

func (s *serverState) clearSwitchHistory() map[string]any {
	s.telemetryMu.Lock()
	empty := []switchHistoryEntry{}
	if err := s.saveTelemetryLocked(s.switchHistoryPath(), empty); err != nil {
		s.switchHistoryErr = err.Error()
		s.telemetryMu.Unlock()
		return map[string]any{"ok": false, "error": err.Error()}
	}
	s.switchHistoryLoaded = true
	s.switchHistory = empty
	s.switchHistoryErr = ""
	s.telemetryMu.Unlock()
	return map[string]any{"ok": true, "events": empty}
}

func (s *serverState) recordFlightEvent(kind, severity, summary string, meta map[string]any) {
	if severity == "" {
		severity = "info"
	}
	cleanKind := strings.TrimSpace(kind)
	cleanSummary := strings.TrimSpace(summary)
	now := time.Now().UTC()
	dedupKey := cleanKind + "|" + cleanSummary

	s.telemetryMu.Lock()
	if s.flightLastKey == dedupKey && !s.flightLastAt.IsZero() && now.Sub(s.flightLastAt) < flightDedupWindow {
		s.telemetryMu.Unlock()
		return
	}
	s.loadFlightEventsLocked()
	entry := flightEvent{
		At:       now.Format(time.RFC3339),
		Kind:     cleanKind,
		Severity: strings.TrimSpace(severity),
		Summary:  cleanSummary,
		Meta:     meta,
	}
	next := append(append([]flightEvent(nil), s.flightEvents...), entry)
	if len(next) > flightRecorderLimit {
		next = next[len(next)-flightRecorderLimit:]
	}
	if err := s.saveTelemetryLocked(s.flightRecorderPath(), next); err != nil {
		s.flightEventsErr = err.Error()
		log.Printf("flight-recorder save error: %v", err)
	} else {
		s.flightEvents = next
		s.flightEventsLoaded = true
		s.flightEventsErr = ""
		s.flightLastKey = dedupKey
		s.flightLastAt = now
	}
	s.telemetryMu.Unlock()
}

func (s *serverState) flightRecorderReport() map[string]any {
	s.telemetryMu.Lock()
	s.loadFlightEventsLocked()
	items := make([]flightEvent, len(s.flightEvents))
	for i := range s.flightEvents {
		items[i] = s.flightEvents[len(s.flightEvents)-1-i]
	}
	loadErr := s.flightEventsErr
	s.telemetryMu.Unlock()
	out := map[string]any{
		"ok":     loadErr == "",
		"limit":  flightRecorderLimit,
		"events": items,
	}
	if loadErr != "" {
		out["error"] = loadErr
	}
	return out
}

func (s *serverState) redactedFlightRecorderReport(tags map[string]string) map[string]any {
	alias := func(raw any) string {
		clean := strings.TrimSpace(fmt.Sprint(raw))
		if clean == "" || clean == "<nil>" {
			return ""
		}
		if tags != nil && tags[clean] != "" {
			return tags[clean]
		}
		if clean == "direct" || clean == "block" || clean == "blackhole" {
			return clean
		}
		return "proxy-redacted"
	}
	s.telemetryMu.Lock()
	s.loadFlightEventsLocked()
	items := make([]map[string]any, 0, len(s.flightEvents))
	for i := len(s.flightEvents) - 1; i >= 0; i-- {
		ev := s.flightEvents[i]
		safe := map[string]any{
			"at":       ev.At,
			"kind":     ev.Kind,
			"severity": ev.Severity,
		}
		switch ev.Kind {
		case "switch":
			if ev.Meta != nil {
				safe["group"] = ev.Meta["group"]
				safe["from"] = alias(ev.Meta["from"])
				safe["to"] = alias(ev.Meta["to"])
				safe["reason"] = ev.Meta["reason"]
			}
		case "ram-spike":
			if ev.Meta != nil {
				safe["usedPercent"] = ev.Meta["usedPercent"]
				safe["usedMB"] = ev.Meta["usedMB"]
				safe["totalMB"] = ev.Meta["totalMB"]
			}
		case "p2p-guard":
			if ev.Meta != nil {
				if devs, ok := ev.Meta["devices"].([]string); ok {
					safe["deviceCount"] = len(devs)
				} else if anyDevs, ok := ev.Meta["devices"].([]any); ok {
					safe["deviceCount"] = len(anyDevs)
				}
				if dry, ok := ev.Meta["dryRun"]; ok {
					safe["dryRun"] = dry
				}
			}
		case "sessions-close", "network-tuning":
			safe["redacted"] = true
		}
		items = append(items, safe)
	}
	s.telemetryMu.Unlock()
	return map[string]any{
		"ok":         true,
		"anonymized": true,
		"limit":      flightRecorderLimit,
		"events":     items,
	}
}

func (s *serverState) clearFlightRecorder() map[string]any {
	s.telemetryMu.Lock()
	empty := []flightEvent{}
	if err := s.saveTelemetryLocked(s.flightRecorderPath(), empty); err != nil {
		s.flightEventsErr = err.Error()
		s.telemetryMu.Unlock()
		return map[string]any{"ok": false, "error": err.Error()}
	}
	s.flightEventsLoaded = true
	s.flightEvents = empty
	s.flightEventsErr = ""
	s.flightLastKey = ""
	s.flightLastAt = time.Time{}
	s.telemetryMu.Unlock()
	return map[string]any{"ok": true, "events": empty}
}

// api.go already acquires s.beginMutation() for POST /failover/restore-primary.
// Never call beginMutation() again here or every HTTP call fails with busy=true.
func (s *serverState) restoreFailoverPrimary(payload map[string]any) map[string]any {
	s.failoverControlMu.Lock()
	defer s.failoverControlMu.Unlock()

	targetGroup := trimmedPayloadString(payload, "balancerTag")
	cfg := s.loadFailoverSettings()
	if len(cfg.Groups) == 0 {
		return map[string]any{"ok": false, "error": "Группы резервирования не настроены"}
	}
	active, err := s.readActiveConfig()
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	server, err := groupAPI(active)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}

	restored := []string{}
	skipped := []string{}
	errs := []string{}
	for _, g := range cfg.Groups {
		if targetGroup != "" && g.BalancerTag != targetGroup {
			continue
		}
		fav, favErr := groupFavorite(active, g)
		if favErr != nil {
			errs = append(errs, g.BalancerTag+": "+favErr.Error())
			continue
		}
		current, selErr := s.groupSelection(server, g, fav)
		if selErr != nil {
			errs = append(errs, g.BalancerTag+": "+selErr.Error())
			continue
		}
		if current == fav {
			skipped = append(skipped, g.BalancerTag)
			continue
		}
		if swErr := s.switchGroup(server, g, fav, fav); swErr != nil {
			errs = append(errs, g.BalancerTag+": "+swErr.Error())
			continue
		}
		s.failoverMu.Lock()
		if s.failoverGroups == nil {
			s.failoverGroups = make(map[string]groupHealth)
		}
		h := s.failoverGroups[g.BalancerTag]
		h.Favorite = fav
		h.Active = fav
		h.Fails = 0
		h.Switches++
		h.since = time.Time{}
		h.StableSec = 0
		h.CheckedAt = time.Now()
		s.failoverGroups[g.BalancerTag] = h
		s.failoverManualGen++
		s.failoverSwitchesTotal++
		s.failoverLastSwitchAt = time.Now()
		s.failoverMu.Unlock()

		s.recordSwitchEvent(g.BalancerTag, current, fav, "manual", "ручной возврат на основной выход")
		restored = append(restored, fmt.Sprintf("%s: %s → %s", g.BalancerTag, current, fav))
	}
	ok := len(errs) == 0
	return map[string]any{
		"ok":       ok,
		"restored": restored,
		"skipped":  skipped,
		"errors":   errs,
		"error":    strings.Join(errs, "; "),
	}
}

func memUsedPercentFromMeminfo(body string) (float64, int64, int64) {
	var totalKB, availKB int64
	for _, line := range strings.Split(body, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		val, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			totalKB = val
		case "MemAvailable:":
			availKB = val
		}
	}
	if totalKB <= 0 {
		return 0, 0, 0
	}
	usedKB := totalKB - availKB
	if usedKB < 0 {
		usedKB = 0
	}
	return float64(usedKB) * 100 / float64(totalKB), usedKB / 1024, totalKB / 1024
}

func (s *serverState) startFlightRecorder() {
	if runtime.GOOS == "windows" {
		return
	}
	go func() {
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-s.stopping:
				return
			case <-ticker.C:
			}
			body, err := os.ReadFile("/proc/meminfo")
			if err != nil {
				continue
			}
			pct, usedMB, totalMB := memUsedPercentFromMeminfo(string(body))
			if pct < 85 {
				continue
			}
			s.telemetryMu.Lock()
			recent := !s.flightLastRAMSpike.IsZero() && time.Since(s.flightLastRAMSpike) < flightDedupWindow
			if !recent {
				s.flightLastRAMSpike = time.Now()
			}
			s.telemetryMu.Unlock()
			if recent {
				continue
			}
			s.recordFlightEvent("ram-spike", "warn", fmt.Sprintf("Высокое использование RAM: %.1f%% (%d / %d МБ)", pct, usedMB, totalMB), map[string]any{
				"usedPercent": pct,
				"usedMB":      usedMB,
				"totalMB":     totalMB,
			})
		}
	}()
}

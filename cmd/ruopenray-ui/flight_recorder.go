package main

import (
	"encoding/json"
	"fmt"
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
	s.switchHistoryLoaded = true
	body, err := os.ReadFile(s.switchHistoryPath())
	if err != nil {
		return
	}
	var items []switchHistoryEntry
	if json.Unmarshal(body, &items) == nil {
		if len(items) > switchHistoryLimit {
			items = items[len(items)-switchHistoryLimit:]
		}
		s.switchHistory = items
	}
}

func (s *serverState) loadFlightEventsLocked() {
	if s.flightEventsLoaded {
		return
	}
	s.flightEventsLoaded = true
	body, err := os.ReadFile(s.flightRecorderPath())
	if err != nil {
		return
	}
	var items []flightEvent
	if json.Unmarshal(body, &items) == nil {
		if len(items) > flightRecorderLimit {
			items = items[len(items)-flightRecorderLimit:]
		}
		s.flightEvents = items
	}
}

func (s *serverState) saveTelemetryLocked(path string, value any) {
	if s.cfg.DataDir == "" {
		return
	}
	if err := os.MkdirAll(s.cfg.DataDir, 0o755); err != nil {
		return
	}
	body, err := json.Marshal(value)
	if err != nil {
		return
	}
	_ = writeFileAtomic(path, body, 0o600)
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
	s.switchHistory = append(s.switchHistory, entry)
	if len(s.switchHistory) > switchHistoryLimit {
		s.switchHistory = s.switchHistory[len(s.switchHistory)-switchHistoryLimit:]
	}
	snapshot := append([]switchHistoryEntry(nil), s.switchHistory...)
	s.saveTelemetryLocked(s.switchHistoryPath(), snapshot)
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
	s.telemetryMu.Unlock()
	return map[string]any{
		"ok":     true,
		"limit":  switchHistoryLimit,
		"events": items,
	}
}

func (s *serverState) clearSwitchHistory() map[string]any {
	s.telemetryMu.Lock()
	s.switchHistoryLoaded = true
	s.switchHistory = []switchHistoryEntry{}
	s.saveTelemetryLocked(s.switchHistoryPath(), s.switchHistory)
	s.telemetryMu.Unlock()
	return map[string]any{"ok": true, "events": []switchHistoryEntry{}}
}

func (s *serverState) recordFlightEvent(kind, severity, summary string, meta map[string]any) {
	if severity == "" {
		severity = "info"
	}
	entry := flightEvent{
		At:       time.Now().UTC().Format(time.RFC3339),
		Kind:     strings.TrimSpace(kind),
		Severity: strings.TrimSpace(severity),
		Summary:  strings.TrimSpace(summary),
		Meta:     meta,
	}
	s.telemetryMu.Lock()
	s.loadFlightEventsLocked()
	s.flightEvents = append(s.flightEvents, entry)
	if len(s.flightEvents) > flightRecorderLimit {
		s.flightEvents = s.flightEvents[len(s.flightEvents)-flightRecorderLimit:]
	}
	snapshot := append([]flightEvent(nil), s.flightEvents...)
	s.saveTelemetryLocked(s.flightRecorderPath(), snapshot)
	s.telemetryMu.Unlock()
}

func (s *serverState) flightRecorderReport() map[string]any {
	s.telemetryMu.Lock()
	s.loadFlightEventsLocked()
	items := make([]flightEvent, len(s.flightEvents))
	for i := range s.flightEvents {
		items[i] = s.flightEvents[len(s.flightEvents)-1-i]
	}
	s.telemetryMu.Unlock()
	return map[string]any{
		"ok":     true,
		"limit":  flightRecorderLimit,
		"events": items,
	}
}

func (s *serverState) clearFlightRecorder() map[string]any {
	s.telemetryMu.Lock()
	s.flightEventsLoaded = true
	s.flightEvents = []flightEvent{}
	s.saveTelemetryLocked(s.flightRecorderPath(), s.flightEvents)
	s.telemetryMu.Unlock()
	return map[string]any{"ok": true, "events": []flightEvent{}}
}

func (s *serverState) restoreFailoverPrimary(payload map[string]any) map[string]any {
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
	s.failoverControlMu.Lock()
	defer s.failoverControlMu.Unlock()
	unlock, err := s.beginMutation()
	if err != nil {
		return map[string]any{"ok": false, "busy": true, "error": err.Error()}
	}
	defer unlock()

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
			recent := !s.flightLastRAMSpike.IsZero() && time.Since(s.flightLastRAMSpike) < 10*time.Minute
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

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	rproxy "github.com/AceAsket/RuOpenRay/internal/proxy"
	rsubscription "github.com/AceAsket/RuOpenRay/internal/subscription"
	rsystem "github.com/AceAsket/RuOpenRay/internal/system"
)

type failoverSettings struct {
	Enabled          bool            `json:"enabled"`
	IntervalSec      int             `json:"intervalSec"`
	FailThreshold    int             `json:"failThreshold"`
	FastJointFailure bool            `json:"fastJointFailure,omitempty"`
	CooldownSec      int             `json:"cooldownSec"`
	TargetTag        string          `json:"targetTag,omitempty"`
	ProbeURL         string          `json:"probeUrl,omitempty"`
	TimeoutMs        int             `json:"timeoutMs"`
	NotifyLowDiskPct int             `json:"notifyLowDiskPct"`
	Groups           []failoverGroup `json:"groups,omitempty"`
}

func defaultFailoverSettings() failoverSettings {
	return failoverSettings{
		Enabled:          false,
		IntervalSec:      60,
		FailThreshold:    3,
		CooldownSec:      300,
		ProbeURL:         "https://www.gstatic.com/generate_204",
		TimeoutMs:        5000,
		NotifyLowDiskPct: 10,
	}
}

func normalizeFailoverSettings(cfg failoverSettings) failoverSettings {
	if cfg.IntervalSec < 30 {
		cfg.IntervalSec = 30
	}
	if cfg.IntervalSec > 3600 {
		cfg.IntervalSec = 3600
	}
	if cfg.FailThreshold < 2 {
		cfg.FailThreshold = 2
	}
	if cfg.FailThreshold > 10 {
		cfg.FailThreshold = 10
	}
	if cfg.CooldownSec < 60 {
		cfg.CooldownSec = 60
	}
	if cfg.CooldownSec > 86400 {
		cfg.CooldownSec = 86400
	}
	cfg.TargetTag = strings.TrimSpace(cfg.TargetTag)
	cfg.ProbeURL = firstNonEmpty(strings.TrimSpace(cfg.ProbeURL), "https://www.gstatic.com/generate_204")
	if cfg.TimeoutMs < 1000 {
		cfg.TimeoutMs = 1000
	}
	if cfg.TimeoutMs > 15000 {
		cfg.TimeoutMs = 15000
	}
	if cfg.NotifyLowDiskPct < 0 {
		cfg.NotifyLowDiskPct = 0
	}
	if cfg.NotifyLowDiskPct > 50 {
		cfg.NotifyLowDiskPct = 50
	}
	return cfg
}

func (s *serverState) failoverSettingsPath() string {
	return filepath.Join(s.cfg.DataDir, "failover.json")
}

func (s *serverState) loadFailoverSettings() failoverSettings {
	cfg := defaultFailoverSettings()
	if s.cfg.DataDir == "" {
		return cfg
	}
	body, err := os.ReadFile(s.failoverSettingsPath())
	if err != nil {
		return cfg
	}
	if json.Unmarshal(body, &cfg) != nil {
		return defaultFailoverSettings()
	}
	return normalizeFailoverSettings(cfg)
}

func (s *serverState) saveFailoverSettings(cfg failoverSettings) error {
	if s.cfg.DataDir == "" {
		return fmt.Errorf("каталог данных не настроен")
	}
	if err := os.MkdirAll(s.cfg.DataDir, 0o700); err != nil {
		return err
	}
	clean := normalizeFailoverSettings(cfg)
	body, err := json.MarshalIndent(clean, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.failoverSettingsPath(), body, 0o600)
}

func (s *serverState) updateFailoverSettings(payload map[string]any) map[string]any {
	s.failoverControlMu.Lock()
	defer s.failoverControlMu.Unlock()
	prev := s.loadFailoverSettings()
	next := prev
	next.Enabled = boolPayload(payload, "enabled", prev.Enabled)
	next.IntervalSec = number(payload["intervalSec"], prev.IntervalSec)
	next.FailThreshold = number(payload["failThreshold"], prev.FailThreshold)
	next.FastJointFailure = boolPayload(payload, "fastJointFailure", prev.FastJointFailure)
	next.CooldownSec = number(payload["cooldownSec"], prev.CooldownSec)
	if _, ok := payload["targetTag"]; ok {
		next.TargetTag = trimmedPayloadString(payload, "targetTag")
	}
	if _, ok := payload["probeUrl"]; ok {
		next.ProbeURL = trimmedPayloadString(payload, "probeUrl")
	}
	next.TimeoutMs = number(payload["timeoutMs"], prev.TimeoutMs)
	next.NotifyLowDiskPct = number(payload["notifyLowDiskPct"], prev.NotifyLowDiskPct)
	next = normalizeFailoverSettings(next)
	if raw, ok := payload["groups"]; ok {
		body, err := json.Marshal(raw)
		next.Groups = nil
		if err != nil || raw == nil || json.Unmarshal(body, &next.Groups) != nil {
			return map[string]any{"ok": false, "error": "Некорректный список групп", "settings": prev}
		}
	}
	if next.Enabled && len(prev.Groups) > 0 && len(next.Groups) == 0 {
		return map[string]any{"ok": false, "error": "Перед удалением последней группы отключите автопереключение. Иначе начнётся контроль другой подписки.", "settings": prev}
	}
	if next.Enabled && len(next.Groups) != 0 {
		active, err := s.readActiveConfig()
		if err == nil {
			err = validateFailoverGroups(active, next.Groups)
		}
		if err != nil {
			return map[string]any{"ok": false, "error": err.Error(), "settings": prev}
		}
	}
	if len(prev.Groups) > 0 {
		s.failoverMu.Lock()
		removesActive := false
		for tag, h := range s.failoverGroups {
			if h.Active == "" || h.Active == h.Favorite {
				continue
			}
			kept := false
			for _, g := range next.Groups {
				if g.BalancerTag == tag && containsString(g.Reserves, h.Active) {
					kept = true
				}
			}
			if !kept {
				removesActive = true
				break
			}
		}
		s.failoverMu.Unlock()
		if removesActive {
			return map[string]any{"ok": false, "error": "Дождитесь возврата на фаворита перед удалением активного резерва.", "settings": prev}
		}
	}
	if len(next.Groups) > 0 || len(prev.Groups) > 0 {
		next.TargetTag = ""
	}
	if _, err := validateExternalURL(next.ProbeURL, false); err != nil {
		return map[string]any{"ok": false, "error": "некорректный probeUrl: " + err.Error(), "settings": prev}
	}
	if err := s.saveFailoverSettings(next); err != nil {
		return map[string]any{"ok": false, "error": err.Error(), "settings": prev}
	}
	if !next.Enabled || !sameFailoverConfig(prev, next) {
		s.failoverMu.Lock()
		kept := map[string]groupHealth{}
		if len(prev.Groups) > 0 {
			for _, old := range prev.Groups {
				for _, g := range next.Groups {
					if g.BalancerTag == old.BalancerTag {
						if h, ok := s.failoverGroups[g.BalancerTag]; ok {
							if !slices.Equal(g.Reserves, old.Reserves) || g.DetectInstability != old.DetectInstability ||
								prev.FailThreshold != next.FailThreshold || prev.ProbeURL != next.ProbeURL || prev.TimeoutMs != next.TimeoutMs {
								h = groupHealth{Active: h.Active, Favorite: h.Favorite, Switches: h.Switches}
							}
							kept[g.BalancerTag] = h
						}
					}
				}
			}
		}
		s.failoverGroups = kept
		s.failoverLastOK = false
		s.failoverConsecutiveFails = 0
		s.failoverLastError = ""
		s.failoverMu.Unlock()
	}
	return s.failoverStatusPayload()
}

func (s *serverState) failoverRuntimeSnapshot() map[string]any {
	s.failoverMu.Lock()
	defer s.failoverMu.Unlock()
	lastSwitch := ""
	if !s.failoverLastSwitchAt.IsZero() {
		lastSwitch = s.failoverLastSwitchAt.UTC().Format(time.RFC3339)
	}
	lastCheck := ""
	if !s.failoverLastCheckAt.IsZero() {
		lastCheck = s.failoverLastCheckAt.UTC().Format(time.RFC3339)
	}
	groups := make(map[string]groupHealth, len(s.failoverGroups))
	for key, health := range s.failoverGroups {
		groups[key] = health
	}
	return map[string]any{
		"groups":           groups,
		"consecutiveFails": s.failoverConsecutiveFails,
		"switchesTotal":    s.failoverSwitchesTotal,
		"lastSwitchAt":     lastSwitch,
		"lastCheckAt":      lastCheck,
		"lastOk":           s.failoverLastOK,
		"lastError":        s.failoverLastError,
	}
}

func (s *serverState) failoverStatusPayload() map[string]any {
	return map[string]any{
		"ok":       true,
		"settings": s.loadFailoverSettings(),
		"runtime":  s.failoverRuntimeSnapshot(),
	}
}

func (s *serverState) failoverSummary() map[string]any {
	cfg := s.loadFailoverSettings()
	rt := s.failoverRuntimeSnapshot()
	return map[string]any{
		"enabled":          cfg.Enabled,
		"targetTag":        cfg.TargetTag,
		"groups":           rt["groups"],
		"consecutiveFails": rt["consecutiveFails"],
		"switchesTotal":    rt["switchesTotal"],
		"lastOk":           rt["lastOk"],
		"lastSwitchAt":     rt["lastSwitchAt"],
		"lastError":        rt["lastError"],
	}
}

func (s *serverState) checkLowDiskAlert(thresholdPct int) {
	if thresholdPct <= 0 {
		return
	}
	nt := s.loadNotifySettings()
	if !nt.Enabled || !nt.Events.LowDisk {
		return
	}
	disk := rsystem.SystemDiskInfo()
	total, okT := asFloatMetric(disk["total"])
	free, okF := asFloatMetric(disk["free"])
	if !okT || !okF || total <= 0 {
		return
	}
	freePct := (free / total) * 100.0
	if freePct < float64(thresholdPct) {
		msg := fmt.Sprintf("Свободно %.1f%% на overlay (%.1f МиБ из %.1f МиБ). Рекомендуется очистить старые бэкапы или логи.",
			freePct, free/(1024*1024), total/(1024*1024))
		_ = s.sendNotification("lowDisk", "RuOpenRay — мало места на диске", msg)
	}
}

func (s *serverState) selectFailoverPool(store rsubscription.Store, targetTag string) (int, bool) {
	hasReserve := func(p rsubscription.Pool) bool {
		return len(p.Candidates) >= 2 || (p.ActiveMissing && len(p.Candidates) == 1)
	}
	if targetTag != "" {
		idx := rsubscription.FindPoolIndex(store, targetTag)
		if idx >= 0 && hasReserve(store.Pools[idx]) {
			return idx, true
		}
		return -1, false
	}
	for i, pool := range store.Pools {
		if hasReserve(pool) {
			return i, true
		}
	}
	return -1, false
}

func (s *serverState) runFailoverTick(ctx context.Context, probe subscriptionCandidateProbe, restartService bool) map[string]any {
	cfg := s.loadFailoverSettings()
	s.checkLowDiskAlert(cfg.NotifyLowDiskPct)
	if !cfg.Enabled {
		return map[string]any{"ok": true, "skipped": true, "reason": "disabled"}
	}
	if len(cfg.Groups) > 0 {
		return s.runGroupChecks(ctx, cfg, probe)
	}
	if probe == nil {
		probe = s.checkSubscriptionCandidateResult
	}
	store := s.readSubscriptionStore()
	poolIndex, found := s.selectFailoverPool(store, cfg.TargetTag)
	if !found {
		s.failoverMu.Lock()
		s.failoverLastCheckAt = time.Now()
		s.failoverLastOK = false
		s.failoverLastError = "нет подписки с резервными кандидатами"
		s.failoverMu.Unlock()
		return map[string]any{"ok": false, "error": "нет подписки с резервными кандидатами"}
	}
	pool := store.Pools[poolIndex]
	activeIdx := pool.Active
	if pool.ActiveMissing || activeIdx < 0 || activeIdx >= len(pool.Candidates) {
		activeIdx = -1
	}
	activeCfg, err := s.readActiveConfig()
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	outbounds := asArray(activeCfg["outbounds"])
	currentOutbound := activeOutboundByTag(outbounds, pool.Tag)
	if currentOutbound == nil {
		s.failoverMu.Lock()
		s.failoverLastCheckAt = time.Now()
		s.failoverLastOK = false
		s.failoverLastError = "выход подписки отсутствует в активной конфигурации Xray"
		s.failoverConsecutiveFails = 0
		s.failoverMu.Unlock()
		return map[string]any{"ok": false, "skipped": true, "reason": "outbound-missing"}
	}
	opts := subscriptionCandidateCheckOptions{
		mode:      "http",
		probeURL:  cfg.ProbeURL,
		timeoutMs: cfg.TimeoutMs,
		attempts:  2,
		robust:    false,
	}
	// A scheduled refresh changes the pool, but does not apply a new outbound.
	// Probe the actual configuration, even if the provider removed this entry.
	checkRes := probe(ctx, activeIdx, currentOutbound, outbounds, opts)
	now := time.Now()
	if checkRes["ok"] == true {
		s.failoverMu.Lock()
		s.failoverLastCheckAt = now
		s.failoverLastOK = true
		s.failoverConsecutiveFails = 0
		s.failoverLastError = ""
		s.failoverMu.Unlock()
		return map[string]any{"ok": true, "healthy": true, "tag": pool.Tag, "active": activeIdx}
	}

	errText := firstNonEmpty(trimmedPayloadString(checkRes, "error"), "активный туннель не отвечает")
	s.failoverMu.Lock()
	s.failoverLastCheckAt = now
	s.failoverLastOK = false
	s.failoverConsecutiveFails++
	fails := s.failoverConsecutiveFails
	lastSwitch := s.failoverLastSwitchAt
	s.failoverLastError = errText
	s.failoverMu.Unlock()

	if fails < cfg.FailThreshold {
		return map[string]any{"ok": true, "healthy": false, "consecutiveFails": fails, "threshold": cfg.FailThreshold}
	}
	if !lastSwitch.IsZero() && now.Sub(lastSwitch) < time.Duration(cfg.CooldownSec)*time.Second {
		_ = s.sendNotification("degraded", "RuOpenRay — туннель недоступен (cooldown)", fmt.Sprintf("Пул %s не отвечает (%d подряд), переключение ждёт окончания cooldown.", pool.Tag, fails))
		return map[string]any{"ok": true, "healthy": false, "cooldown": true, "consecutiveFails": fails}
	}

	selected := -1
	for step := 1; step <= len(pool.Candidates); step++ {
		if ctx.Err() != nil {
			return map[string]any{"ok": false, "error": ctx.Err().Error()}
		}
		idx := (activeIdx + step) % len(pool.Candidates)
		if idx == activeIdx {
			break
		}
		cand := cloneSubscriptionOutbound(pool.Candidates[idx], currentOutbound, fmt.Sprint(pool.Candidates[idx]["tag"]))
		res := probe(ctx, idx, cand, outbounds, opts)
		if res["ok"] == true {
			selected = idx
			break
		}
	}
	if selected < 0 {
		s.recordAudit(nil, "failover-exhausted", false, fmt.Sprintf("пул %s: живых резервных кандидатов не найдено", pool.Tag))
		_ = s.sendNotification("degraded", "RuOpenRay — нет живых серверов", fmt.Sprintf("Пул %s не отвечает (%d ошибок подряд), ни один резервный сервер не прошёл проверку.", pool.Tag, fails))
		return map[string]any{"ok": false, "error": "живой резервный кандидат не найден", "consecutiveFails": fails}
	}

	unlock, lockErr := s.beginMutation()
	if lockErr != nil {
		return map[string]any{"ok": false, "busy": true, "error": lockErr.Error()}
	}
	defer unlock()

	if !sameFailoverConfig(s.loadFailoverSettings(), cfg) || ctx.Err() != nil {
		return map[string]any{"ok": true, "skipped": true, "reason": "settings-changed-or-canceled"}
	}
	latestCfg, store, poolIndex, cfgErr := s.checkedSubscriptionState(pool, outbounds)
	if cfgErr != nil {
		if cfgErr == errSubscriptionCheckStale {
			s.failoverMu.Lock()
			s.failoverConsecutiveFails = 0
			s.failoverMu.Unlock()
			return map[string]any{"ok": true, "skipped": true, "reason": "subscription-changed"}
		}
		return map[string]any{"ok": false, "error": cfgErr.Error()}
	}
	latestOutbounds := asArray(latestCfg["outbounds"])
	latestCfg["outbounds"] = rproxy.ReplaceOutboundByTag(latestOutbounds, pool.Tag, cloneSubscriptionOutbound(pool.Candidates[selected], currentOutbound, pool.Tag))
	if test := s.validateConfig(latestCfg); test["ok"] != true {
		s.recordAudit(nil, "failover-switch", false, fmt.Sprintf("пул %s: кандидат #%d не прошёл проверку Xray", pool.Tag, selected))
		return map[string]any{"ok": false, "error": "кандидат не прошёл проверку Xray", "test": test}
	}
	backup, backupErr := s.backupActive("failover-watchdog")
	if backupErr != nil {
		return map[string]any{"ok": false, "error": backupErr.Error()}
	}
	_, restoreProfile, writeErr := s.writeCandidateProfile(latestCfg, backup)
	if writeErr != nil {
		return map[string]any{"ok": false, "error": writeErr.Error()}
	}
	previousPool := store.Pools[poolIndex]
	pool.Active = selected
	pool.ActiveMissing = false
	pool.MissingCandidate = nil
	pool.UpdatedAt = time.Now().Format(time.RFC3339)
	store.Pools[poolIndex] = pool
	if err := s.writeSubscriptionStore(store); err != nil {
		restoreErr := s.restoreSubscriptionConfig(backup)
		profileErr := restoreProfile()
		reply := map[string]any{"ok": false, "error": err.Error(), "backup": backup}
		if restoreErr != nil {
			reply["restoreError"] = restoreErr.Error()
		}
		if profileErr != nil {
			reply["profileRollbackError"] = profileErr.Error()
		}
		return reply
	}
	if restartService && s.cfg.ServiceName != "" {
		restart := s.restartSubscriptionWithRollback(backup)
		if restart["ok"] != true {
			store.Pools[poolIndex] = previousPool
			if err := s.writeSubscriptionStoreRaw(store); err != nil {
				restart["storeRollbackError"] = err.Error()
			}
			if err := restoreProfile(); err != nil {
				restart["profileRollbackError"] = err.Error()
			}
			s.recordAudit(nil, "failover-switch", false, fmt.Sprintf("пул %s: откат после сбоя перезапуска Xray", pool.Tag))
			return map[string]any{"ok": false, "error": "перезапуск Xray не удался", "restart": restart}
		}
	}

	selectedSummary := rproxy.OutboundSummary(pool.Candidates[selected])
	selectedLabel := firstNonEmpty(trimmedPayloadString(selectedSummary, "tag"), fmt.Sprintf("#%d", selected))
	s.failoverMu.Lock()
	s.failoverConsecutiveFails = 0
	s.failoverSwitchesTotal++
	s.failoverLastSwitchAt = time.Now()
	s.failoverLastOK = true
	s.failoverLastError = ""
	s.failoverMu.Unlock()

	detail := fmt.Sprintf("пул %s переключён на %s (%s:%v)", pool.Tag, selectedLabel, selectedSummary["address"], selectedSummary["port"])
	s.recordSwitchEvent(pool.Tag, fmt.Sprintf("#%d", activeIdx), selectedLabel, "failover", detail)
	s.recordAudit(nil, "failover-switch", true, detail)
	_ = s.sendNotification("failover", "RuOpenRay — автопереключение туннеля", detail)
	return map[string]any{
		"ok":       true,
		"switched": true,
		"tag":      pool.Tag,
		"from":     activeIdx,
		"to":       selected,
		"selected": selectedSummary,
		"backup":   backup,
	}
}

func failoverTickBudget(cfg failoverSettings) time.Duration {
	budget := 45 * time.Second
	for _, g := range cfg.Groups {
		budget += 12*time.Second + time.Duration(1+len(g.Reserves))*(2*time.Duration(cfg.TimeoutMs)*time.Millisecond+time.Second)
	}
	return budget
}

const failoverSettingsPoll = 30 * time.Second

// Schedule from the start of the round. Slow probes must not consume the
// next interval. Skip missed slots instead of running checks back to back.
func failoverNextDelay(started, now time.Time, interval time.Duration) time.Duration {
	if started.IsZero() || interval <= 0 {
		return failoverSettingsPoll
	}
	return min(failoverSettingsPoll, interval-now.Sub(started)%interval)
}

func (s *serverState) startFailoverWatchdog(ctx context.Context) {
	go func() {
		timer := time.NewTimer(failoverSettingsPoll)
		defer timer.Stop()
		var lastStart time.Time
		var lastDiskCheck time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				cfg := s.loadFailoverSettings()
				now := time.Now()
				interval := time.Duration(cfg.IntervalSec) * time.Second
				if !cfg.Enabled {
					lastStart = time.Time{}
					if lastDiskCheck.IsZero() || now.Sub(lastDiskCheck) >= 5*time.Minute {
						lastDiskCheck = now
						s.checkLowDiskAlert(cfg.NotifyLowDiskPct)
					}
				} else if lastStart.IsZero() || now.Sub(lastStart) >= interval {
					lastStart = now
					tickCtx, cancel := context.WithTimeout(ctx, failoverTickBudget(cfg))
					_ = s.runFailoverTick(tickCtx, nil, true)
					cancel()
				}
				timer.Reset(failoverNextDelay(lastStart, time.Now(), interval))
			}
		}
	}()
}

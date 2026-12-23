package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	rrouting "github.com/AceAsket/RuOpenRay/internal/routing"
	rsubscription "github.com/AceAsket/RuOpenRay/internal/subscription"
)

const portableBundleFormat = "ruopenray-portable-v1"

type portableBundle struct {
	Format         string                    `json:"format"`
	Version        string                    `json:"version"`
	CreatedAt      string                    `json:"createdAt"`
	IncludeSecrets bool                      `json:"includeSecrets"`
	ActiveProfile  string                    `json:"activeProfile,omitempty"`
	Config         map[string]any            `json:"config,omitempty"`
	Profiles       map[string]map[string]any `json:"profiles,omitempty"`
	ServerMeta     map[string]serverMeta     `json:"serverMeta,omitempty"`
	DisabledRoutes []map[string]any          `json:"disabledRoutes,omitempty"`
	RouteNames     map[string]string         `json:"routeNames,omitempty"`
	RoutePresets   map[string]any            `json:"routePresets,omitempty"`
	Subscriptions  *rsubscription.Store      `json:"subscriptions,omitempty"`
	Logging        map[string]any            `json:"logging,omitempty"`
	AdGuard        *adGuardSettings          `json:"adguard,omitempty"`
	B4             *b4Settings               `json:"b4,omitempty"`
	Failover       *failoverSettings         `json:"failover,omitempty"`
	Notifications  *notifySettings           `json:"notifications,omitempty"`
}

func sameURLWithoutUser(a, b string) bool {
	ua, errA := url.Parse(strings.TrimSpace(a))
	ub, errB := url.Parse(strings.TrimSpace(b))
	if errA != nil || errB != nil {
		return false
	}
	ua.User = nil
	ub.User = nil
	return ua.String() == ub.String()
}

func (s *serverState) exportPortableBundle(includeSecrets bool) (portableBundle, error) {
	bundle := portableBundle{
		Format:         portableBundleFormat,
		Version:        appVersion,
		CreatedAt:      time.Now().UTC().Format(time.RFC3339),
		IncludeSecrets: includeSecrets,
		ServerMeta:     s.serverMeta(),
		DisabledRoutes: s.disabledRouteRules(),
		RouteNames:     s.routeNames(),
		RoutePresets:   s.routePresets(),
		Logging:        s.readLoggingRuntimeSettings(),
	}
	ag, _ := s.loadAdGuardSettings()
	b4Cfg, _ := s.loadB4Settings()
	fo := s.loadFailoverSettings()
	nt := s.loadNotifySettings()
	bundle.AdGuard, bundle.B4, bundle.Failover, bundle.Notifications = &ag, &b4Cfg, &fo, &nt
	if !includeSecrets {
		// Xray settings and subscription links may hold credentials in arbitrary
		// fields, including URL paths and custom transport headers.
		ag.Password = ""
		b4Cfg.Password = ""
		fo.ProbeURL = ""
		nt.TelegramBotToken = ""
		nt.WebhookToken = ""
		nt.WebhookURL = ""
		nt.NtfyURL = ""
		nt.NtfyTopic = ""
		return bundle, nil
	}

	cfg, err := s.readActiveConfig()
	if err != nil {
		return portableBundle{}, err
	}
	profiles := map[string]map[string]any{}
	if entries, readErr := os.ReadDir(s.cfg.ProfilesDir); readErr == nil {
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
				continue
			}
			body, fileErr := os.ReadFile(filepath.Join(s.cfg.ProfilesDir, entry.Name()))
			if fileErr != nil {
				continue
			}
			var parsed map[string]any
			if json.Unmarshal(body, &parsed) == nil && parsed != nil {
				name := strings.TrimSuffix(entry.Name(), ".json")
				profiles[name] = parsed
			}
		}
	}

	subStore := s.readSubscriptionStore()
	bundle.ActiveProfile = s.readActiveProfileName()
	bundle.Config = cfg
	bundle.Profiles = profiles
	bundle.Subscriptions = &subStore
	return bundle, nil
}

func (s *serverState) downloadPortableBundle(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("includeSecrets")))
	includeSecrets := q == "1" || q == "true" || q == "yes"
	bundle, err := s.exportPortableBundle(includeSecrets)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	body, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	suffix := "redacted"
	if includeSecrets {
		suffix = "with-secrets"
	}
	filename := fmt.Sprintf("ruopenray-portable-%s-%s.json", suffix, time.Now().UTC().Format("20060102-150405"))
	s.recordAudit(r, "portable-export", true, fmt.Sprintf("includeSecrets=%v", includeSecrets))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func parsePortableBundlePayload(payload map[string]any) (portableBundle, error) {
	raw := payload
	if nested, ok := payload["bundle"].(map[string]any); ok && nested != nil {
		raw = nested
	}
	body, err := json.Marshal(raw)
	if err != nil {
		return portableBundle{}, err
	}
	var bundle portableBundle
	if err := json.Unmarshal(body, &bundle); err != nil {
		return portableBundle{}, fmt.Errorf("некорректный JSON-пакет: %w", err)
	}
	if bundle.Format != portableBundleFormat {
		return portableBundle{}, fmt.Errorf("неподдерживаемый формат пакета: %q (ожидается %s)", bundle.Format, portableBundleFormat)
	}
	return bundle, nil
}

func (s *serverState) previewPortableBundle(payload map[string]any) map[string]any {
	bundle, err := parsePortableBundlePayload(payload)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	currentCfg, _ := s.readActiveConfig()
	currentProfiles, _ := s.listProfiles()
	currentSubs := s.readSubscriptionStore()

	warnings := []string{}
	if !bundle.IncludeSecrets {
		warnings = append(warnings, "При восстановлении без секретов используются локальные пароли, токены и адреса уведомлений. Для переноса конфигураций Xray и подписок нужен полный экспорт.")
	}
	configValid := true
	var configTest map[string]any
	if bundle.Config != nil {
		configTest = s.validateConfig(bundle.Config)
		configValid = configTest["ok"] == true
		if !configValid {
			warnings = append(warnings, "Конфигурация Xray в пакете не прошла проверку (xray -test).")
		}
	}

	profileNames := make([]string, 0, len(bundle.Profiles))
	for name := range bundle.Profiles {
		profileNames = append(profileNames, name)
	}
	sort.Strings(profileNames)

	subPoolsAfter := 0
	if bundle.Subscriptions != nil {
		subPoolsAfter = len(bundle.Subscriptions.Pools)
	}

	configDetail := "не включено в пакет (без изменений)"
	if bundle.Config != nil {
		configDetail = fmt.Sprintf("outbounds: %d -> %d, правил: %d -> %d", lenArray(currentCfg["outbounds"]), lenArray(bundle.Config["outbounds"]), lenArray(getNested(currentCfg, "routing", "rules")), lenArray(getNested(bundle.Config, "routing", "rules")))
	}
	profilesDetail := "не включено в пакет (без изменений)"
	if len(bundle.Profiles) > 0 {
		profilesDetail = fmt.Sprintf("профилей: %d -> %d", len(currentProfiles), len(bundle.Profiles))
	}
	subsDetail := "не включено в пакет (без изменений)"
	if bundle.Subscriptions != nil && len(bundle.Subscriptions.Pools) > 0 {
		subsDetail = fmt.Sprintf("пулов: %d -> %d", len(currentSubs.Pools), subPoolsAfter)
	}

	components := []map[string]any{
		{
			"key":     "config",
			"label":   "Активная конфигурация Xray",
			"present": bundle.Config != nil,
			"valid":   configValid,
			"detail":  configDetail,
		},
		{
			"key":     "profiles",
			"label":   "Профили конфигураций",
			"present": len(bundle.Profiles) > 0,
			"detail":  profilesDetail,
		},
		{
			"key":     "routingMeta",
			"label":   "Метаданные маршрутов и серверов",
			"present": len(bundle.ServerMeta) > 0 || len(bundle.DisabledRoutes) > 0 || len(bundle.RouteNames) > 0 || len(bundle.RoutePresets) > 0,
			"detail":  fmt.Sprintf("серверов: %d, имён: %d, пресетов: %d, отключённых: %d", len(bundle.ServerMeta), len(bundle.RouteNames), len(bundle.RoutePresets), len(bundle.DisabledRoutes)),
		},
		{
			"key":     "subscriptions",
			"label":   "Пулы подписок",
			"present": bundle.Subscriptions != nil && len(bundle.Subscriptions.Pools) > 0,
			"detail":  subsDetail,
		},
		{
			"key":     "adguard",
			"label":   "Настройки интеграции AdGuard",
			"present": bundle.AdGuard != nil,
			"detail":  fmt.Sprintf("enabled=%v", bundle.AdGuard != nil && bundle.AdGuard.Enabled),
		},
		{
			"key":     "b4",
			"label":   "Настройки интеграции B4",
			"present": bundle.B4 != nil,
			"detail":  fmt.Sprintf("directEnabled=%v", bundle.B4 != nil && bundle.B4.DirectEnabled),
		},
		{
			"key":     "failover",
			"label":   "Автопереключение (Failover Watchdog)",
			"present": bundle.Failover != nil,
			"detail":  fmt.Sprintf("enabled=%v", bundle.Failover != nil && bundle.Failover.Enabled),
		},
		{
			"key":     "notifications",
			"label":   "Уведомления и алерты",
			"present": bundle.Notifications != nil,
			"detail":  fmt.Sprintf("enabled=%v", bundle.Notifications != nil && bundle.Notifications.Enabled),
		},
		{
			"key":     "logging",
			"label":   "Настройки логирования",
			"present": len(bundle.Logging) > 0,
			"detail":  fmt.Sprintf("параметров: %d", len(bundle.Logging)),
		},
	}

	return map[string]any{
		"ok":             true,
		"format":         bundle.Format,
		"version":        bundle.Version,
		"createdAt":      bundle.CreatedAt,
		"includeSecrets": bundle.IncludeSecrets,
		"configValid":    configValid,
		"configTest":     configTest,
		"warnings":       warnings,
		"components":     components,
		"diff": map[string]any{
			"outboundsBefore":     lenArray(currentCfg["outbounds"]),
			"outboundsAfter":      lenArray(bundle.Config["outbounds"]),
			"rulesBefore":         lenArray(getNested(currentCfg, "routing", "rules")),
			"rulesAfter":          lenArray(getNested(bundle.Config, "routing", "rules")),
			"profilesBefore":      len(currentProfiles),
			"profilesAfter":       len(bundle.Profiles),
			"profileNames":        profileNames,
			"subscriptionsBefore": len(currentSubs.Pools),
			"subscriptionsAfter":  subPoolsAfter,
		},
	}
}

func (s *serverState) restorePortableBundle(payload map[string]any) map[string]any {
	bundle, err := parsePortableBundlePayload(payload)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	selected := map[string]bool{}
	rawComponents := asArray(payload["components"])
	if len(rawComponents) == 0 {
		for _, key := range []string{"config", "profiles", "routingMeta", "subscriptions", "adguard", "b4", "failover", "notifications", "logging"} {
			selected[key] = true
		}
	} else {
		for _, item := range rawComponents {
			key := strings.TrimSpace(fmt.Sprint(item))
			if key != "" {
				selected[key] = true
			}
		}
	}

	if selected["subscriptions"] && bundle.Subscriptions != nil {
		for _, pool := range bundle.Subscriptions.Pools {
			if pool.URL != "" {
				if _, e := validateExternalURL(pool.URL, false); e != nil {
					return map[string]any{"ok": false, "error": "URL подписки: " + e.Error()}
				}
			}
		}
	}
	if selected["adguard"] && bundle.AdGuard != nil && bundle.AdGuard.URL != "" {
		if e := validateAdGuardURL(bundle.AdGuard.URL); e != nil {
			return map[string]any{"ok": false, "error": e.Error()}
		}
	}
	if selected["failover"] && bundle.Failover != nil && bundle.Failover.ProbeURL != "" {
		if _, e := validateExternalURL(bundle.Failover.ProbeURL, false); e != nil {
			return map[string]any{"ok": false, "error": "probeUrl: " + e.Error()}
		}
	}
	if selected["config"] && bundle.Config != nil {
		test := s.validateConfig(bundle.Config)
		if test["ok"] != true {
			return map[string]any{"ok": false, "error": "Конфигурация Xray из пакета не прошла проверку (xray -test)", "test": test}
		}
	}

	steps := []map[string]any{}
	var backupPath string

	if selected["profiles"] && len(bundle.Profiles) > 0 {
		saved := 0
		names := make([]string, 0, len(bundle.Profiles))
		for name := range bundle.Profiles {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if _, err := s.saveProfileConfig(name, bundle.Profiles[name]); err != nil {
				return map[string]any{"ok": false, "error": fmt.Sprintf("профиль %s: %v", name, err), "steps": steps}
			}
			saved++
		}
		if bundle.ActiveProfile != "" {
			if err := s.writeActiveProfileName(bundle.ActiveProfile); err != nil {
				return map[string]any{"ok": false, "error": err.Error(), "steps": steps}
			}
		}
		steps = append(steps, map[string]any{"component": "profiles", "ok": true, "count": saved})
	}

	if selected["routingMeta"] {
		if bundle.ServerMeta != nil {
			items := sanitizeServerMeta(bundle.ServerMeta)
			body, err := json.MarshalIndent(items, "", "  ")
			if err != nil {
				return map[string]any{"ok": false, "error": err.Error(), "steps": steps}
			}
			if err := os.MkdirAll(s.cfg.DataDir, 0o755); err != nil {
				return map[string]any{"ok": false, "error": err.Error(), "steps": steps}
			}
			if err := writeFileAtomic(s.serverMetaPath(), body, 0o600); err != nil {
				return map[string]any{"ok": false, "error": err.Error(), "steps": steps}
			}
		}
		if bundle.RouteNames != nil {
			names := sanitizeRouteNames(bundle.RouteNames)
			body, err := json.MarshalIndent(names, "", "  ")
			if err != nil {
				return map[string]any{"ok": false, "error": err.Error(), "steps": steps}
			}
			if err := os.MkdirAll(s.cfg.DataDir, 0o755); err != nil {
				return map[string]any{"ok": false, "error": err.Error(), "steps": steps}
			}
			if err := writeFileAtomic(s.routeNamesPath(), body, 0o600); err != nil {
				return map[string]any{"ok": false, "error": err.Error(), "steps": steps}
			}
		}
		if bundle.RoutePresets != nil {
			presets := sanitizeRoutePresets(bundle.RoutePresets)
			body, err := json.MarshalIndent(map[string]any{"presets": presets}, "", "  ")
			if err != nil {
				return map[string]any{"ok": false, "error": err.Error(), "steps": steps}
			}
			if err := os.MkdirAll(s.cfg.DataDir, 0o755); err != nil {
				return map[string]any{"ok": false, "error": err.Error(), "steps": steps}
			}
			if err := writeFileAtomic(s.routePresetsPath(), body, 0o600); err != nil {
				return map[string]any{"ok": false, "error": err.Error(), "steps": steps}
			}
		}
		if bundle.DisabledRoutes != nil {
			rawRules := make([]any, 0, len(bundle.DisabledRoutes))
			for _, item := range bundle.DisabledRoutes {
				rawRules = append(rawRules, item)
			}
			if _, err := rrouting.SaveDisabledRules(s.disabledRouteRulesPath(), rawRules); err != nil {
				return map[string]any{"ok": false, "error": err.Error(), "steps": steps}
			}
		}
		steps = append(steps, map[string]any{"component": "routingMeta", "ok": true})
	}

	if selected["subscriptions"] && bundle.Subscriptions != nil {
		prevStore := s.readSubscriptionStore()
		nextStore := *bundle.Subscriptions
		if len(nextStore.Pools) > 0 {
			restoredPools := make([]rsubscription.Pool, len(nextStore.Pools))
			copy(restoredPools, nextStore.Pools)
			for i := range restoredPools {
				u, parseErr := url.Parse(restoredPools[i].URL)
				if parseErr == nil && u.User == nil {
					if prevIdx := rsubscription.FindPoolIndex(prevStore, restoredPools[i].Tag); prevIdx >= 0 {
						if sameURLWithoutUser(prevStore.Pools[prevIdx].URL, restoredPools[i].URL) {
							restoredPools[i].URL = prevStore.Pools[prevIdx].URL
						}
					}
				}
			}
			nextStore.Pools = restoredPools
		}
		if err := s.writeSubscriptionStoreRaw(nextStore); err != nil {
			return map[string]any{"ok": false, "error": "подписки: " + err.Error(), "steps": steps}
		}
		steps = append(steps, map[string]any{"component": "subscriptions", "ok": true, "pools": len(nextStore.Pools)})
	}

	if selected["adguard"] && bundle.AdGuard != nil {
		prevAG, _ := s.loadAdGuardSettings()
		nextAG := *bundle.AdGuard
		if strings.TrimSpace(nextAG.Password) == "" && strings.TrimSpace(prevAG.Password) != "" {
			nextAG.Password = prevAG.Password
		}
		if err := s.saveAdGuardSettings(nextAG); err != nil {
			return map[string]any{"ok": false, "error": "AdGuard: " + err.Error(), "steps": steps}
		}
		steps = append(steps, map[string]any{"component": "adguard", "ok": true})
	}

	if selected["b4"] && bundle.B4 != nil {
		prevB4, _ := s.loadB4Settings()
		nextB4 := *bundle.B4
		if strings.TrimSpace(nextB4.URL) == "" {
			nextB4.URL = firstNonEmpty(prevB4.URL, "http://127.0.0.1:7000")
		}
		if err := validateB4URL(nextB4.URL); err != nil {
			return map[string]any{"ok": false, "error": "B4: " + err.Error(), "steps": steps}
		}
		if strings.TrimSpace(nextB4.Password) == "" && strings.TrimSpace(prevB4.Password) != "" {
			nextB4.Password = prevB4.Password
		}
		if err := s.saveB4Settings(nextB4); err != nil {
			return map[string]any{"ok": false, "error": "B4: " + err.Error(), "steps": steps}
		}
		s.clearB4Cache()
		steps = append(steps, map[string]any{"component": "b4", "ok": true})
	}

	if selected["logging"] && len(bundle.Logging) > 0 {
		bundle.Logging = map[string]any{"level": validLogLevel(trimmedPayloadString(bundle.Logging, "level")), "maxSizeMb": min(200, max(1, number(bundle.Logging["maxSizeMb"], 2))), "rotateCopies": min(5, max(0, number(bundle.Logging["rotateCopies"], 1))), "clearOnRestart": boolPayload(bundle.Logging, "clearOnRestart", false), "accessLogInRam": boolPayload(bundle.Logging, "accessLogInRam", false)}
		if err := s.writeLoggingRuntimeSettings(bundle.Logging); err != nil {
			return map[string]any{"ok": false, "error": "логирование: " + err.Error(), "steps": steps}
		}
		steps = append(steps, map[string]any{"component": "logging", "ok": true})
	}

	if selected["failover"] && bundle.Failover != nil {
		next := *bundle.Failover
		if !bundle.IncludeSecrets && next.ProbeURL == "" {
			next.ProbeURL = s.loadFailoverSettings().ProbeURL
		}
		if err := s.saveFailoverSettings(next); err != nil {
			return map[string]any{"ok": false, "error": "failover: " + err.Error(), "steps": steps}
		}
		steps = append(steps, map[string]any{"component": "failover", "ok": true})
	}

	if selected["notifications"] && bundle.Notifications != nil {
		prevNT := s.loadNotifySettings()
		nextNT := *bundle.Notifications
		if strings.TrimSpace(nextNT.TelegramBotToken) == "" {
			nextNT.TelegramBotToken = prevNT.TelegramBotToken
		}
		if strings.TrimSpace(nextNT.WebhookToken) == "" {
			nextNT.WebhookToken = prevNT.WebhookToken
		}
		if !bundle.IncludeSecrets {
			nextNT.WebhookURL = firstNonEmpty(nextNT.WebhookURL, prevNT.WebhookURL)
			nextNT.NtfyURL = firstNonEmpty(nextNT.NtfyURL, prevNT.NtfyURL)
			nextNT.NtfyTopic = firstNonEmpty(nextNT.NtfyTopic, prevNT.NtfyTopic)
		}
		if err := validateNotifySettings(nextNT); err != nil {
			return map[string]any{"ok": false, "error": "уведомления: " + err.Error(), "steps": steps}
		}
		if err := s.saveNotifySettings(nextNT); err != nil {
			return map[string]any{"ok": false, "error": "уведомления: " + err.Error(), "steps": steps}
		}
		steps = append(steps, map[string]any{"component": "notifications", "ok": true})
	}

	var restart map[string]any
	if selected["config"] && bundle.Config != nil {
		var backupErr error
		backupPath, backupErr = s.backupActive("before-portable-restore")
		if backupErr != nil {
			return map[string]any{"ok": false, "error": "бэкап перед восстановлением: " + backupErr.Error(), "steps": steps}
		}
		_, restoreProfile, writeErr := s.writeCandidateProfile(bundle.Config, backupPath)
		if writeErr != nil {
			return map[string]any{"ok": false, "error": writeErr.Error(), "backup": backupPath, "steps": steps}
		}
		if boolPayload(payload, "restart", true) && s.cfg.ServiceName != "" {
			restart = s.restartSubscriptionWithRollback(backupPath)
			if restart["ok"] != true {
				if restoreProfile != nil {
					restart["profileRollbackOK"] = restoreProfile() == nil
				}
				return map[string]any{"ok": false, "error": "перезапуск Xray не удался, конфигурация откачена", "backup": backupPath, "restart": restart, "steps": steps}
			}
		}
		steps = append(steps, map[string]any{"component": "config", "ok": true, "backup": backupPath})
	}

	return map[string]any{
		"ok":      true,
		"backup":  backupPath,
		"restart": restart,
		"steps":   steps,
	}
}

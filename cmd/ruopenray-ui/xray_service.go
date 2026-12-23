package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

func (s *serverState) readActiveConfig() (map[string]any, error) {
	body, err := os.ReadFile(s.cfg.ActiveConfig)
	if err != nil {
		return nil, err
	}
	var cfg map[string]any
	err = json.Unmarshal(body, &cfg)
	return cfg, err
}

func (s *serverState) writeActiveConfig(cfg map[string]any) error {
	normalizeCatchAllRoutingRules(cfg)
	normalizeSniffingDomainExclusions(cfg)
	ensureFragmentOutboundsInConfig(cfg)
	if _, err := s.prepareConfigLogFiles(cfg); err != nil {
		return err
	}
	return s.writeActiveConfigRaw(cfg)
}

func (s *serverState) writeActiveConfigRaw(cfg map[string]any) error {
	// Serialize config writes with queue activation: the B4 mark must never
	// switch to a VPN outbound between validation and the atomic write.
	s.b4ControlMu.Lock()
	defer s.b4ControlMu.Unlock()
	ensureFragmentOutboundsInConfig(cfg)
	applyIdleDefault(cfg)
	if err := s.prepareCoreConfig(cfg); err != nil {
		return err
	}
	normalizeCatchAllRoutingRules(cfg)
	normalizeSniffingDomainExclusions(cfg)
	if err := os.MkdirAll(filepath.Dir(s.cfg.ActiveConfig), 0o755); err != nil {
		return err
	}
	body, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := s.validateAdGuardTransportCandidate(cfg); err != nil {
		return err
	}
	if err := s.validateB4DirectCandidate(cfg); err != nil {
		return err
	}
	return s.withAdGuardBootstrap(cfg, func() error { return writeFileAtomic(s.cfg.ActiveConfig, body, 0o600) })
}

func (s *serverState) xrayEnv() []string {
	env := append(os.Environ(), "GOMEMLIMIT="+getenv([]string{"RUOPENRAY_PROBE_MEMLIMIT"}, "32MiB"), "GOGC="+getenv([]string{"RUOPENRAY_PROBE_GOGC"}, "50"))
	if strings.TrimSpace(s.cfg.GeoDir) != "" {
		env = append(env, "XRAY_LOCATION_ASSET="+s.cfg.GeoDir, "V2RAY_LOCATION_ASSET="+s.cfg.GeoDir)
	}
	return env
}

func (s *serverState) runXray(args ...string) map[string]any {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.runXrayContext(ctx, args...)
}

func (s *serverState) runXrayContext(ctx context.Context, args ...string) map[string]any {
	cmd := exec.CommandContext(ctx, "xray", args...)
	cmd.Env = s.xrayEnv()
	prepareTimeoutCommand(cmd)
	out, err := boundedOutput(cmd)
	stdout := strings.TrimSpace(string(out))
	result := map[string]any{"ok": err == nil, "code": 0, "stdout": stdout, "stderr": "", "message": ""}
	if err != nil {
		result["message"] = err.Error()
		result["stderr"] = err.Error()
	}
	return result
}

func (s *serverState) serviceAction(action string) map[string]any {
	return s.serviceActionWithHealth(action, nil)
}

func (s *serverState) serviceActionWithHealth(action string, baseline *runtimeHealth) map[string]any {
	return s.serviceActionWithHealthProgress(action, baseline, nil)
}

func (s *serverState) serviceActionWithHealthProgress(action string, baseline *runtimeHealth, progress configApplyReporter) (result map[string]any) {
	stage := "restart"
	reportStage := func(value string) {
		stage = value
		reportConfigApply(progress, stage, "running")
	}
	defer func() {
		status := "failed"
		if result["ok"] == true {
			status = "done"
		}
		reportConfigApply(progress, stage, status)
	}()
	switch action {
	case "start", "stop", "restart", "enable", "disable":
	default:
		return map[string]any{"ok": false, "stderr": "Неподдерживаемое действие сервиса"}
	}
	healthEnabled := runtime.GOOS == "linux" && s.cfg.ServiceName == "xray" && (action == "start" || action == "restart")
	if healthEnabled && baseline == nil {
		reportStage("baseline")
		before := s.captureRuntimeHealth(s.runtimeHealthConfig(s.cfg.ActiveConfig))
		baseline = &before
	}
	reportStage("restart")
	var logMaintenance map[string]any
	var xrayEnable map[string]any
	var dnsPortGuard map[string]any
	if action == "start" || action == "restart" {
		if err := s.withAdGuardBootstrap(nil, func() error { return nil }); err != nil {
			return map[string]any{"ok": false, "stderr": err.Error(), "message": err.Error()}
		}
		logMaintenance = s.maintainLogFiles(true)
		if s.cfg.ServiceName == "xray" {
			dnsPortGuard = s.guardXrayDNSPortBeforeStart()
			if dnsPortGuard["ok"] == false {
				return map[string]any{
					"ok":             false,
					"stderr":         firstNonEmpty(fmt.Sprint(dnsPortGuard["stderr"]), fmt.Sprint(dnsPortGuard["message"])),
					"message":        firstNonEmpty(fmt.Sprint(dnsPortGuard["message"]), fmt.Sprint(dnsPortGuard["stderr"])),
					"logMaintenance": logMaintenance,
					"dnsPortGuard":   dnsPortGuard,
				}
			}
			xrayEnable = s.enableXrayServiceConfig()
			if xrayEnable["ok"] != true {
				return map[string]any{"ok": false, "xrayEnable": xrayEnable, "stderr": "Не удалось подготовить init-конфигурацию Xray"}
			}
		}
	}
	delay := s.waitBeforeXrayAction(action)
	if runtime.GOOS == "windows" {
		return map[string]any{"ok": true, "stdout": "dev-mode: был бы выполнен сервис " + s.cfg.ServiceName + " " + action, "logMaintenance": logMaintenance, "delay": delay}
	}
	result = runTimeout(30*time.Second, "/etc/init.d/"+s.cfg.ServiceName, action)
	if logMaintenance != nil {
		result["logMaintenance"] = logMaintenance
	}
	if xrayEnable != nil {
		result["xrayEnable"] = xrayEnable
		result["stdout"] = concatCommandOutput(xrayEnable, result)
	}
	if dnsPortGuard != nil {
		result["dnsPortGuard"] = dnsPortGuard
		result["stdout"] = concatCommandOutput(dnsPortGuard, result)
	}
	if delay != nil {
		result["delay"] = delay
		result["stdout"] = concatCommandOutput(delay, result)
	}
	if result["ok"] == true && healthEnabled {
		reportStage("readiness")
		ready := s.waitXrayReady()
		result["readiness"] = ready
		if ready["ok"] != true {
			result["ok"] = false
			result["stderr"] = ready["stderr"]
		} else {
			reportStage("health")
			health := compareRuntimeHealth(*baseline, s.captureRuntimeHealth(s.runtimeHealthConfig(s.cfg.ActiveConfig)))
			result["health"] = health
			if health["state"] == "inconclusive" {
				result["stdout"] = fmt.Sprint(result["stdout"]) + "\nФункциональная проверка DNS/VPN неполная: исходная сеть была недоступна либо результат неоднозначен; автоматический откат не выполнялся."
			}
			if health["ok"] != true {
				result["ok"] = false
				result["stderr"] = "После перезапуска потеряны ранее работавшие DNS/VPN-проверки"
			}
		}
	}
	return result
}

func (s *serverState) stopRuOpenRayMode() map[string]any {
	firewall := s.disableFirewall()
	serviceBefore := s.xrayServiceStatus()
	result := map[string]any{
		"ok":            firewall["ok"] == true,
		"firewall":      firewall,
		"serviceBefore": serviceBefore,
		"status":        s.firewallStatus(),
	}
	if serviceBefore["running"] == true && serviceBefore["managed"] == true {
		stop := s.serviceAction("stop")
		result["xrayStop"] = stop
		result["ok"] = result["ok"] == true && stop["ok"] == true
	} else if serviceBefore["external"] == true {
		result["xrayStop"] = map[string]any{
			"ok":      true,
			"skipped": true,
			"message": "xray запущен сторонним сервисом, RuOpenRay его не останавливает",
			"owner":   serviceBefore["owner"],
		}
	} else {
		result["xrayStop"] = map[string]any{"ok": true, "skipped": true, "message": "xray уже остановлен"}
	}
	result["serviceAfter"] = s.xrayServiceStatus()
	result["status"] = s.firewallStatus()
	return result
}

func (s *serverState) enableXrayServiceConfig() map[string]any {
	if runtime.GOOS == "windows" {
		return map[string]any{"ok": true, "stdout": "dev-mode: enable xray service config"}
	}
	steps := []map[string]any{}
	if commandExists("uci") {
		dirty := runTimeout(5*time.Second, "uci", "changes", "xray")
		if dirty["ok"] != true || strings.TrimSpace(fmt.Sprint(dirty["stdout"])) != "" {
			return map[string]any{"ok": false, "stderr": "Проверьте несохранённые изменения UCI xray"}
		}
		steps = append(steps, runTimeout(5*time.Second, "uci", "set", "xray.enabled=xray"))
		steps = append(steps, runTimeout(5*time.Second, "uci", "set", "xray.config=xray"))
		steps = append(steps, runTimeout(5*time.Second, "uci", "set", "xray.enabled.enabled=1"))
		if strings.TrimSpace(s.cfg.ActiveConfig) != "" {
			steps = append(steps, runTimeout(5*time.Second, "uci", "set", "xray.config.conffiles="+s.cfg.ActiveConfig))
			option := runTimeout(5*time.Second, "uci", "-q", "get", "xray.config.confdir")
			if option["ok"] == true {
				steps = append(steps, runTimeout(5*time.Second, "uci", "-q", "delete", "xray.config.confdir"))
			} else if option["code"] != 1 {
				steps = append(steps, option)
			}
		}
		if strings.TrimSpace(s.cfg.GeoDir) != "" {
			steps = append(steps, runTimeout(5*time.Second, "uci", "set", "xray.config.datadir="+s.cfg.GeoDir))
		}
		steps = append(steps, runTimeout(5*time.Second, "uci", "set", "xray.config.format=json"))
		for _, step := range steps {
			if step["ok"] != true {
				return map[string]any{"ok": false, "steps": steps, "revert": runTimeout(5*time.Second, "uci", "revert", "xray")}
			}
		}
		commit := runTimeout(5*time.Second, "uci", "commit", "xray")
		steps = append(steps, commit)
		if commit["ok"] != true {
			return map[string]any{"ok": false, "steps": steps, "revert": runTimeout(5*time.Second, "uci", "revert", "xray")}
		}
	}
	if _, err := os.Stat("/etc/init.d/xray"); err == nil {
		if err := configureXrayLimits("/etc/init.d/xray"); err != nil {
			return map[string]any{"ok": false, "stderr": err.Error()}
		}
		steps = append(steps, runTimeout(10*time.Second, "/etc/init.d/xray", "enable"))
	}
	ok := true
	for _, step := range steps {
		if value, _ := step["ok"].(bool); !value {
			ok = false
		}
	}
	return map[string]any{"ok": ok, "steps": steps, "stdout": concatCommandOutput(steps...)}
}

func (s *serverState) applyConfig(w http.ResponseWriter, r *http.Request) {
	s.applyConfigWithProgress(w, r, s.activateConfigWithRoutingProgress)
}

func (s *serverState) applyConfigWithRestart(w http.ResponseWriter, r *http.Request, activate func(string) map[string]any) {
	s.applyConfigWithProgress(w, r, func(backup string, progress configApplyReporter) map[string]any {
		reportConfigApply(progress, "restart", "running")
		result := activate(backup)
		status := "failed"
		if result["ok"] == true {
			status = "done"
		}
		reportConfigApply(progress, "restart", status)
		return result
	})
}

func (s *serverState) applyConfigWithProgress(w http.ResponseWriter, r *http.Request, activate func(string, configApplyReporter) map[string]any) {
	payload, err := readJSON(w, r)
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	operationID, err := configApplyID(payload)
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	progress, created := s.beginConfigApplyProgress(operationID)
	if !created {
		writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "duplicate": true, "operationId": operationID, "error": "Этот operationId уже использован; проверьте результат операции"})
		return
	}
	// Also terminate progress if an unexpected panic reaches handleAPI's guard.
	defer s.finishConfigApplyProgress(operationID, false, "failed")
	respondApply := func(code int, response map[string]any) {
		outcome := s.configApplyOutcome(operationID, response)
		s.recordAudit(r, "config-apply", response["ok"] == true, outcome)
		s.finishConfigApplyProgress(operationID, response["ok"] == true, outcome)
		response["operationId"] = operationID
		if snapshot, found := s.configApplyProgressSnapshot(operationID); found {
			response["progress"] = snapshot
		}
		writeJSON(w, code, response)
	}
	draftBefore := s.readConfigDraft()
	draftVersion, _ := draftBefore["revision"].(string)
	if cfg, valid := payload["config"].(map[string]any); !valid || cfg == nil {
		respondApply(400, map[string]any{"ok": false, "error": "config должен быть объектом; для перезапуска используйте /api/service"})
		return
	}
	if cfg, ok := payload["config"].(map[string]any); ok {
		if expected, supplied := payload["expectedConfigRevision"]; supplied && expected != s.activeConfigRevision() {
			respondApply(http.StatusConflict, map[string]any{"ok": false, "conflict": true, "error": "Активная конфигурация изменилась. Загрузите изменения перед применением; ваш черновик сохранён."})
			return
		}
		expectedDraftVersion, _ := payload["expectedDraftRevision"].(string)
		canClearDraft := configDraftMatchesCandidate(draftBefore, cfg) ||
			(expectedDraftVersion != "" && expectedDraftVersion == draftVersion)
		test := s.validateConfigWithGeoAudit(cfg)
		analysis, _ := test["analysis"].(map[string]any)
		if analysis == nil {
			analysis = s.analyzeConfig(cfg)
		}
		if test["ok"] != true {
			respondApply(422, map[string]any{"ok": false, "test": test, "analysis": analysis})
			return
		}
		reportConfigApply(progress, "backup", "running")
		backup, err := s.backupActive("config-before-apply")
		if err != nil {
			respondApply(500, map[string]any{"ok": false, "error": err.Error(), "test": test, "analysis": analysis})
			return
		}
		reportConfigApply(progress, "write", "running")
		profileName, restoreProfile, err := s.writeCandidateProfileProgress(cfg, backup, progress)
		if err != nil {
			respondApply(500, map[string]any{"ok": false, "error": err.Error(), "backup": backup, "test": test, "analysis": analysis})
			return
		}
		restart := activate(backup, progress)
		if restart["ok"] != true {
			reportConfigApply(progress, "rollback", "running")
			if err := restoreProfile(); err != nil {
				restart["profileRollbackError"] = err.Error()
			}
			rollbackState := "failed"
			if mapValue(restart["rollback"])["ok"] == true && restart["profileRollbackError"] == nil {
				rollbackState = "done"
			}
			reportConfigApply(progress, "rollback", rollbackState)
		}
		var draft map[string]any
		if restart["ok"] == true {
			if draftBefore["exists"] != true || canClearDraft {
				draft = s.clearConfigDraftRevision(&draftVersion)
			} else {
				draft = s.readConfigDraft()
				draft["preserved"] = true
			}
			draft["activeRevision"] = s.activeConfigRevision()
		}
		respondApply(200, map[string]any{"ok": restart["ok"], "test": test, "analysis": analysis, "restart": restart, "backup": backup, "profile": profileName, "draft": draft})
		return
	}
}

func (s *serverState) backupActive(prefixes ...string) (string, error) {
	prefix := "config"
	if len(prefixes) > 0 && strings.TrimSpace(prefixes[0]) != "" {
		prefix = strings.TrimSpace(prefixes[0])
	}
	stamp := strings.NewReplacer(":", "-", ".", "-").Replace(time.Now().Format(time.RFC3339Nano))
	path := filepath.Join(s.cfg.BackupDir, prefix+"-"+stamp+".json")
	body, err := os.ReadFile(s.cfg.ActiveConfig)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(s.cfg.BackupDir, 0o755); err != nil {
		return "", err
	}
	if err := writeFileAtomic(path, body, 0o600); err != nil {
		return "", err
	}
	s.pruneAutoBackups(30)
	return path, nil
}

func (s *serverState) pruneAutoBackups(keep int) {
	if keep <= 0 || s.cfg.BackupDir == "" {
		return
	}
	entries, err := os.ReadDir(s.cfg.BackupDir)
	if err != nil {
		return
	}
	type backupEntry struct {
		path    string
		modTime time.Time
	}
	items := []backupEntry{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".json") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		items = append(items, backupEntry{
			path:    filepath.Join(s.cfg.BackupDir, entry.Name()),
			modTime: info.ModTime(),
		})
	}
	if len(items) <= keep {
		return
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].modTime.After(items[j].modTime)
	})
	for _, old := range items[keep:] {
		_ = os.Remove(old.path)
	}
}

func (s *serverState) latestBackup() (map[string]any, error) {
	entries, err := os.ReadDir(s.cfg.BackupDir)
	if err != nil {
		return nil, err
	}
	var latestPath string
	var latestInfo os.FileInfo
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if latestInfo == nil || info.ModTime().After(latestInfo.ModTime()) {
			latestInfo = info
			latestPath = filepath.Join(s.cfg.BackupDir, entry.Name())
		}
	}
	if latestInfo == nil {
		return nil, fmt.Errorf("резервные копии конфигурации пока не найдены")
	}
	return map[string]any{"path": latestPath, "name": filepath.Base(latestPath), "size": latestInfo.Size(), "modifiedAt": latestInfo.ModTime().Format(time.RFC3339)}, nil
}

func (s *serverState) restoreBackup(rawPath string) map[string]any {
	backupPath := rawPath
	if backupPath == "" || backupPath == "<nil>" {
		latest, err := s.latestBackup()
		if err != nil {
			return map[string]any{"ok": false, "stderr": err.Error()}
		}
		backupPath = fmt.Sprint(latest["path"])
	}
	if !filepath.IsAbs(backupPath) {
		backupPath = filepath.Join(s.cfg.BackupDir, filepath.Base(backupPath))
	}
	cleanBackupDir, _ := filepath.Abs(s.cfg.BackupDir)
	cleanBackupPath, _ := filepath.Abs(backupPath)
	if !strings.HasPrefix(cleanBackupPath, cleanBackupDir+string(os.PathSeparator)) || !strings.HasSuffix(strings.ToLower(cleanBackupPath), ".json") {
		return map[string]any{"ok": false, "stderr": "можно восстановить только JSON-файл из backup-каталога"}
	}
	if realDir, errDir := filepath.EvalSymlinks(cleanBackupDir); errDir == nil {
		if realPath, errPath := filepath.EvalSymlinks(cleanBackupPath); errPath == nil {
			if !strings.HasPrefix(realPath, realDir+string(os.PathSeparator)) {
				return map[string]any{"ok": false, "stderr": "можно восстановить только файл из backup-каталога"}
			}
			cleanBackupPath = realPath
		}
	}
	body, err := os.ReadFile(cleanBackupPath)
	if err != nil {
		return map[string]any{"ok": false, "stderr": err.Error()}
	}
	var cfg map[string]any
	if err := json.Unmarshal(body, &cfg); err != nil {
		return map[string]any{"ok": false, "stderr": err.Error()}
	}
	test := s.validateConfig(cfg)
	analysis := s.analyzeConfig(cfg)
	if test["ok"] != true {
		return map[string]any{"ok": false, "test": test, "analysis": analysis, "stderr": "backup не прошел xray -test"}
	}
	before, err := s.backupActive("config-before-restore")
	if err != nil {
		return map[string]any{"ok": false, "stderr": err.Error()}
	}
	_, restoreProfile, err := s.writeCandidateProfile(cfg, before)
	if err != nil {
		return map[string]any{"ok": false, "stderr": err.Error(), "backup": before}
	}
	restart := s.restartSubscriptionWithRollback(before)
	if restart["ok"] != true {
		if err := restoreProfile(); err != nil {
			restart["profileRollbackError"] = err.Error()
		}
	}
	return map[string]any{"ok": restart["ok"], "path": cleanBackupPath, "backup": before, "test": test, "analysis": analysis, "restart": restart}
}

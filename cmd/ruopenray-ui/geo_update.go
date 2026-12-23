package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AceAsket/RuOpenRay/internal/geodata"
)

func (s *serverState) updateGeo(payload map[string]any) map[string]any {
	return s.runGeoTransaction(boolPayload(payload, "backup", false), true, func(stage *serverState) map[string]any { return stage.updateGeoStaged(payload) })
}

func (s *serverState) updateGeoStaged(payload map[string]any) map[string]any {
	geoipURL := strings.TrimSpace(fmt.Sprint(payload["geoipUrl"]))
	geositeURL := strings.TrimSpace(fmt.Sprint(payload["geositeUrl"]))
	backup := boolPayload(payload, "backup", false)
	selected := stringList(payload["presets"])
	if len(selected) == 0 {
		if presetID := strings.TrimSpace(fmt.Sprint(payload["preset"])); presetID != "" && presetID != "<nil>" {
			selected = append(selected, presetID)
		}
	}
	if err := s.checkGeoStorageHeadroom(minGeoUpdateFreeBytes); err != nil {
		return map[string]any{"ok": false, "stderr": err.Error()}
	}
	if err := os.MkdirAll(s.cfg.GeoDir, 0o755); err != nil {
		return map[string]any{"ok": false, "stderr": err.Error()}
	}
	updates := []map[string]any{}
	skipGeoip := s.geoUpdateSkipsUnusedGeoip(payload)
	downloadBaseGeoip := func(url string) map[string]any {
		if skipGeoip {
			return map[string]any{"ok": true, "unchanged": true, "skipped": true, "file": "geoip.dat", "stdout": "geoip.dat пропущен: в активных правилах и firewall нет geoip:*"}
		}
		return s.downloadGeoFile("geoip.dat", url, backup)
	}
	baseCount := 0
	for _, presetID := range selected {
		if presetID == "custom" {
			continue
		}
		found := false
		for _, preset := range s.geoPresets() {
			if fmt.Sprint(preset["id"]) != presetID {
				continue
			}
			found = true
			if installable, ok := preset["installable"].(bool); ok && !installable {
				return map[string]any{"ok": false, "stderr": "Этот источник справочный и не устанавливается в Xray автоматически"}
			}
			mode := fmt.Sprint(preset["mode"])
			if mode == "extra-geosite" || mode == "extra-geoip" {
				target := geodata.CleanTarget(trimmedPayloadString(preset, "target"))
				url := trimmedPayloadString(preset, "geositeUrl")
				if mode == "extra-geoip" {
					url = trimmedPayloadString(preset, "geoipUrl")
				}
				if target == "" || target == "geoip.dat" || target == "geosite.dat" || url == "" {
					return map[string]any{"ok": false, "stderr": "Для дополнительного DAT-файла не задана ссылка или имя файла"}
				}
				updates = append(updates, s.downloadGeoFile(target, url, backup))
				continue
			}
			if mode == "separate" {
				target := geodata.CleanTarget(fmt.Sprint(preset["target"]))
				geoipTarget, geositeTarget := separateGeoTargets(target)
				geoipURL := strings.TrimSpace(fmt.Sprint(preset["geoipUrl"]))
				geositeURL := strings.TrimSpace(fmt.Sprint(preset["geositeUrl"]))
				if geoipTarget == "" || geositeTarget == "" {
					return map[string]any{"ok": false, "stderr": "Для отдельной установки geodata задайте короткое имя файлов"}
				}
				if geoipURL == "" || geositeURL == "" || geoipURL == "<nil>" || geositeURL == "<nil>" {
					return map[string]any{"ok": false, "stderr": "Для отдельной установки geodata нужны ссылки на geoip.dat и geosite.dat"}
				}
				updates = append(updates, s.downloadGeoFile(geoipTarget, geoipURL, backup))
				updates = append(updates, s.downloadGeoFile(geositeTarget, geositeURL, backup))
				continue
			}
			baseCount++
			if baseCount > 1 {
				return map[string]any{"ok": false, "stderr": "Выберите только один базовый источник geoip.dat/geosite.dat. Дополнительные DAT можно ставить вместе с ним."}
			}
			if mode == "geoip-only" {
				url := strings.TrimSpace(fmt.Sprint(preset["geoipUrl"]))
				if url == "" || url == "<nil>" {
					return map[string]any{"ok": false, "stderr": "Для источника geoip.dat не задана ссылка"}
				}
				updates = append(updates, s.downloadGeoFile("geoip.dat", url, backup))
				continue
			}
			updates = append(updates, downloadBaseGeoip(fmt.Sprint(preset["geoipUrl"])))
			updates = append(updates, s.downloadGeoFile("geosite.dat", fmt.Sprint(preset["geositeUrl"]), backup))
		}
		if !found {
			return map[string]any{"ok": false, "stderr": "Неизвестный geo-источник: " + presetID}
		}
	}
	customIDs := stringList(payload["customSourceIds"])
	if len(customIDs) > 0 {
		sources := s.geoCustomSources()
		for _, sourceID := range customIDs {
			found := false
			for _, source := range sources {
				if fmt.Sprint(source["id"]) != sourceID {
					continue
				}
				found = true
				if source["enabled"] == false {
					return map[string]any{"ok": false, "stderr": "Источник geodata выключен: " + sourceID}
				}
				sourceKind := fmt.Sprint(source["kind"])
				if sourceKind == "extra" {
					target := geodata.CleanTarget(fmt.Sprint(source["target"]))
					rawURL := strings.TrimSpace(fmt.Sprint(source["url"]))
					if target == "" || target == "geoip.dat" || target == "geosite.dat" || rawURL == "" || rawURL == "<nil>" {
						return map[string]any{"ok": false, "stderr": "Для дополнительного dat-источника не задан URL или имя файла: " + sourceID}
					}
					updates = append(updates, s.downloadGeoFile(target, rawURL, backup))
					continue
				}
				if sourceKind == "separate" {
					target := geodata.CleanTarget(fmt.Sprint(source["target"]))
					geoipTarget, geositeTarget := separateGeoTargets(target)
					geoipURL := strings.TrimSpace(fmt.Sprint(source["geoipUrl"]))
					geositeURL := strings.TrimSpace(fmt.Sprint(source["geositeUrl"]))
					if geoipTarget == "" || geositeTarget == "" {
						return map[string]any{"ok": false, "stderr": "Для отдельного geodata-источника задайте короткое имя файлов: " + sourceID}
					}
					if geoipURL == "" || geositeURL == "" || geoipURL == "<nil>" || geositeURL == "<nil>" {
						return map[string]any{"ok": false, "stderr": "Для отдельного geodata-источника нужны ссылки на geoip.dat и geosite.dat: " + sourceID}
					}
					updates = append(updates, s.downloadGeoFile(geoipTarget, geoipURL, backup))
					updates = append(updates, s.downloadGeoFile(geositeTarget, geositeURL, backup))
					continue
				}
				baseCount++
				if baseCount > 1 {
					return map[string]any{"ok": false, "stderr": "Выберите только один базовый источник geoip.dat/geosite.dat. Дополнительные DAT можно ставить вместе с ним."}
				}
				geoipURL := strings.TrimSpace(fmt.Sprint(source["geoipUrl"]))
				geositeURL := strings.TrimSpace(fmt.Sprint(source["geositeUrl"]))
				if geoipURL == "" || geositeURL == "" || geoipURL == "<nil>" || geositeURL == "<nil>" {
					return map[string]any{"ok": false, "stderr": "Для базового geodata-источника не заданы обе ссылки: " + sourceID}
				}
				updates = append(updates, downloadBaseGeoip(geoipURL))
				updates = append(updates, s.downloadGeoFile("geosite.dat", geositeURL, backup))
			}
			if !found {
				return map[string]any{"ok": false, "stderr": "Неизвестный пользовательский geodata-источник: " + sourceID}
			}
		}
	}
	if (len(selected) == 0 && len(customIDs) == 0) || containsString(selected, "custom") {
		if geoipURL == "" || geositeURL == "" || geoipURL == "<nil>" || geositeURL == "<nil>" {
			return map[string]any{"ok": false, "stderr": "Укажите ссылки на geoip.dat и geosite.dat"}
		}
		updates = append(updates, downloadBaseGeoip(geoipURL))
		updates = append(updates, s.downloadGeoFile("geosite.dat", geositeURL, backup))
	}
	ok := len(updates) > 0
	for _, update := range updates {
		ok = ok && update["ok"] == true
	}
	result := map[string]any{"ok": ok, "backup": backup, "updates": updates, "stdout": concatCommandOutput(updates...)}
	if !ok {
		result["stderr"] = geoUpdateError(updates, nil)
	}
	return result
}

func (s *serverState) cleanupGeoBackups() map[string]any {
	geoTransactionMu.Lock()
	defer geoTransactionMu.Unlock()
	pending, err := s.hasPendingGeoJournal()
	if err != nil {
		return map[string]any{"ok": false, "stderr": err.Error()}
	}
	entries, err := os.ReadDir(s.cfg.BackupDir)
	if err != nil {
		return map[string]any{"ok": false, "stderr": err.Error()}
	}
	prefixes := []string{"geoip.dat-", "geosite.dat-"}
	for _, preset := range s.geoPresets() {
		if target := strings.TrimSpace(fmt.Sprint(preset["target"])); target != "" && target != "<nil>" {
			prefixes = append(prefixes, target+"-")
		}
	}
	for _, source := range s.geoCustomSources() {
		target := geodata.CleanTarget(fmt.Sprint(source["target"]))
		if fmt.Sprint(source["kind"]) == "separate" {
			geoipTarget, geositeTarget := separateGeoTargets(target)
			if geoipTarget != "" {
				prefixes = append(prefixes, geoipTarget+"-")
			}
			if geositeTarget != "" {
				prefixes = append(prefixes, geositeTarget+"-")
			}
			continue
		}
		if target != "" {
			prefixes = append(prefixes, target+"-")
		}
	}
	deleted := 0
	skipped := 0
	skippedBackups := []map[string]string{}
	var cleanupErrors []string
	var freed int64
	for _, entry := range entries {
		if geoBackupDirPattern.MatchString(entry.Name()) {
			if pending {
				skipped++
				skippedBackups = append(skippedBackups, map[string]string{"name": entry.Name(), "reason": "есть незавершённый журнал geo"})
				continue
			}
			bytes, err := removeCompletedGeoBackup(s.cfg.BackupDir, filepath.Join(s.cfg.BackupDir, entry.Name()))
			if err != nil {
				skipped++
				skippedBackups = append(skippedBackups, map[string]string{"name": entry.Name(), "reason": err.Error()})
				continue
			}
			freed += bytes
			deleted++
			continue
		}
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		matched := false
		for _, prefix := range prefixes {
			if strings.HasPrefix(name, prefix) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		path := filepath.Join(s.cfg.BackupDir, name)
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || entry.Type()&os.ModeSymlink != 0 {
			skipped++
			skippedBackups = append(skippedBackups, map[string]string{"name": entry.Name(), "reason": "необычный файл; требуется ручная проверка"})
			continue
		}
		if err := os.Remove(path); err != nil {
			cleanupErrors = append(cleanupErrors, name+": "+err.Error())
		} else {
			freed += info.Size()
			deleted++
		}
	}
	stdout := fmt.Sprintf("Удалено резервных копий geo: %d, освобождено %.1f MB", deleted, float64(freed)/1024/1024)
	if skipped > 0 {
		stdout += fmt.Sprintf(". Сохранено неподтверждённых или незавершённых копий: %d; для них нужна ручная проверка", skipped)
	}
	return map[string]any{"ok": len(cleanupErrors) == 0, "deleted": deleted, "freed": freed, "skipped": skipped, "skippedBackups": skippedBackups, "errors": cleanupErrors, "stderr": strings.Join(cleanupErrors, "\n"), "status": s.geoStatus(), "stdout": stdout}
}

func (s *serverState) deleteGeoFiles(payload map[string]any) map[string]any {
	geoTransactionMu.Lock()
	defer geoTransactionMu.Unlock()
	files := stringList(payload["files"])
	if file := trimmedPayloadString(payload, "file"); file != "" {
		files = append(files, file)
	}
	if len(files) == 0 {
		return map[string]any{"ok": false, "stderr": "Выберите dat-файл для удаления", "status": s.geoStatus()}
	}
	audit := s.geoAudit()
	if audit["error"] != nil {
		return map[string]any{"ok": false, "stderr": audit["error"]}
	}
	used := map[string]bool{}
	for _, item := range audit["items"].([]map[string]any) {
		used[fmt.Sprint(item["file"])] = true
	}
	if body, err := os.ReadFile(ruOpenRayFirewallNftPath); err == nil {
		meta := parseFirewallStatusMeta(string(body))
		for _, prefix := range []string{"direct", "proxy", "killSwitch"} {
			if len(stringList(meta[prefix+"Geoip"])) > 0 {
				used["geoip.dat"] = true
			}
			if len(stringList(meta[prefix+"Geosite"])) > 0 {
				used["geosite.dat"] = true
			}
			for _, ref := range stringList(meta[prefix+"Ext"]) {
				used[extDatFile(ref)] = true
			}
		}
	} else if !os.IsNotExist(err) {
		return map[string]any{"ok": false, "stderr": err.Error()}
	}
	deleted := []map[string]any{}
	errors := []string{}
	var freed int64
	for _, raw := range files {
		name := geodata.CleanFileName(raw)
		if name == "" {
			errors = append(errors, fmt.Sprintf("Некорректное имя файла: %s", raw))
			continue
		}
		if used[name] {
			errors = append(errors, name+" используется действующей конфигурацией Xray или firewall")
			continue
		}
		target := filepath.Join(s.cfg.GeoDir, name)
		info, err := os.Lstat(target)
		if err != nil {
			errors = append(errors, fmt.Sprintf("%s: %s", name, err.Error()))
			continue
		}
		if err := os.Remove(target); err != nil {
			errors = append(errors, fmt.Sprintf("%s: %s", name, err.Error()))
			continue
		}
		freed += info.Size()
		deleted = append(deleted, map[string]any{"name": name, "size": info.Size()})
	}
	ok := len(errors) == 0
	stdout := fmt.Sprintf("Удалено dat-файлов: %d, освобождено %.1f MB. Xray не перезапускался автоматически.", len(deleted), float64(freed)/1024/1024)
	return map[string]any{"ok": ok, "deleted": deleted, "errors": errors, "freed": freed, "status": s.geoStatus(), "stdout": stdout, "stderr": strings.Join(errors, "\n")}
}

func separateGeoTargets(target string) (string, string) {
	clean := geodata.CleanTarget(target)
	base := strings.TrimSuffix(clean, ".dat")
	if base == "" {
		return "", ""
	}
	return base + "-geoip.dat", base + "-geosite.dat"
}

func (s *serverState) downloadGeoFile(name string, rawURL string, keepBackup ...bool) map[string]any {
	cleanName := geodata.CleanFileName(name)
	if cleanName == "" || cleanName != name {
		return map[string]any{"ok": false, "file": name, "stderr": "Некорректное имя целевого DAT-файла", "sourceUrl": rawURL}
	}
	downloadURL := s.mirrorURL(rawURL)
	if _, err := validateExternalURL(downloadURL, geoRequireHTTPS(downloadURL)); err != nil {
		return map[string]any{"ok": false, "file": cleanName, "stderr": err.Error(), "url": downloadURL, "sourceUrl": rawURL}
	}
	validator, _ := s.geoValidatorForDownload(cleanName, downloadURL)
	resp, cleanupClient, resolver, err := s.downloadGeoResponse(downloadURL, validator)
	if err != nil {
		return map[string]any{"ok": false, "file": cleanName, "stderr": err.Error(), "url": downloadURL, "sourceUrl": rawURL}
	}
	defer cleanupClient()
	defer resp.Body.Close()
	if validator != nil && resp.StatusCode == http.StatusNotModified {
		result := map[string]any{"ok": true, "unchanged": true, "file": cleanName, "stdout": fmt.Sprintf("%s не изменился (HTTP 304)", cleanName), "url": downloadURL, "sourceUrl": rawURL}
		if resolver != "" {
			result["resolver"] = resolver
		}
		return result
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return map[string]any{"ok": false, "file": cleanName, "stderr": fmt.Sprintf("download HTTP %d", resp.StatusCode), "url": downloadURL, "sourceUrl": rawURL}
	}
	if err := os.MkdirAll(s.cfg.GeoDir, 0o755); err != nil {
		return map[string]any{"ok": false, "file": cleanName, "stderr": err.Error(), "url": downloadURL, "sourceUrl": rawURL}
	}
	limit, err := geoDownloadLimit(s.cfg.GeoDir, resp.ContentLength)
	if err != nil {
		return map[string]any{"ok": false, "file": name, "stderr": err.Error()}
	}
	tmp, err := os.CreateTemp(s.cfg.GeoDir, ".ruopenray-geo-dl-*")
	if err != nil {
		return map[string]any{"ok": false, "file": cleanName, "stderr": err.Error(), "url": downloadURL, "sourceUrl": rawURL}
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	size, copyErr := io.Copy(tmp, io.LimitReader(resp.Body, limit+1))
	if copyErr == nil {
		copyErr = tmp.Sync()
	}
	closeErr := tmp.Close()
	if copyErr != nil {
		return map[string]any{"ok": false, "file": cleanName, "stderr": copyErr.Error(), "url": downloadURL, "sourceUrl": rawURL}
	}
	if closeErr != nil {
		return map[string]any{"ok": false, "file": cleanName, "stderr": closeErr.Error(), "url": downloadURL, "sourceUrl": rawURL}
	}
	if size < 1024 {
		return map[string]any{"ok": false, "file": cleanName, "stderr": "файл слишком маленький, похоже на ошибку загрузки", "url": downloadURL, "sourceUrl": rawURL}
	}
	if size > limit && limit < maxGeoDataBytes {
		return map[string]any{"ok": false, "file": name, "stderr": "недостаточно места для загрузки DAT"}
	}
	if size > maxGeoDataBytes {
		return map[string]any{"ok": false, "file": cleanName, "stderr": "DAT превышает допустимый размер 64 МиБ", "url": downloadURL, "sourceUrl": rawURL}
	}
	if err := validateGeoDataFile(tmpPath); err != nil {
		return map[string]any{"ok": false, "file": cleanName, "stderr": err.Error()}
	}
	target := filepath.Join(s.cfg.GeoDir, cleanName)
	backup := len(keepBackup) == 0 || keepBackup[0]
	if backup && !s.geoStaging {
		if err := os.MkdirAll(s.cfg.BackupDir, 0o755); err != nil {
			return map[string]any{"ok": false, "file": cleanName, "stderr": err.Error(), "url": downloadURL, "sourceUrl": rawURL}
		}
		if info, statErr := os.Stat(target); statErr == nil && info.Mode().IsRegular() && info.Size() > 0 {
			backupPath := filepath.Join(s.cfg.BackupDir, cleanName+"-"+time.Now().Format("20060102-150405"))
			if err := copyGeoFile(target, backupPath); err != nil && !os.IsExist(err) {
				return map[string]any{"ok": false, "file": cleanName, "stderr": err.Error()}
			}
		}
	}
	if err := os.Chmod(tmpPath, 0o644); err != nil {
		return map[string]any{"ok": false, "file": cleanName, "stderr": err.Error(), "url": downloadURL, "sourceUrl": rawURL}
	}
	if err := renameDurable(tmpPath, target); err != nil {
		return map[string]any{"ok": false, "file": cleanName, "stderr": err.Error(), "url": downloadURL, "sourceUrl": rawURL}
	}
	etag := strings.TrimSpace(resp.Header.Get("ETag"))
	lastMod := strings.TrimSpace(resp.Header.Get("Last-Modified"))
	if etag != "" || lastMod != "" {
		if sha, shaErr := regularFileSHA(target); shaErr == nil {
			s.recordGeoPendingValidator(cleanName, geoHTTPValidator{
				URL:          downloadURL,
				ETag:         etag,
				LastModified: lastMod,
				SHA256:       sha,
			})
		}
	}
	result := map[string]any{"ok": true, "file": cleanName, "stdout": fmt.Sprintf("%s обновлен: %s", cleanName, byteCount(size)), "url": downloadURL, "sourceUrl": rawURL, "size": int(size)}
	if resolver != "" {
		result["resolver"] = resolver
		result["stdout"] = fmt.Sprintf("%s\nиспользован резервный DNS: %s", result["stdout"], resolver)
	}
	return result
}

func geoUpdateError(updates []map[string]any, restart map[string]any) string {
	var failed []string
	dnsProblem := false
	for _, update := range updates {
		if update == nil || update["ok"] == true {
			continue
		}
		file := strings.TrimSpace(fmt.Sprint(update["file"]))
		if file == "" || file == "<nil>" {
			file = "geo-файл"
		}
		message := strings.TrimSpace(fmt.Sprint(update["stderr"]))
		if message == "" || message == "<nil>" {
			message = strings.TrimSpace(fmt.Sprint(update["message"]))
		}
		if message == "" || message == "<nil>" {
			message = "неизвестная ошибка скачивания"
		}
		lower := strings.ToLower(message)
		if strings.Contains(lower, "lookup ") && (strings.Contains(lower, ":53") || strings.Contains(lower, "server misbehaving") || strings.Contains(lower, "i/o timeout")) {
			dnsProblem = true
		}
		failed = append(failed, fmt.Sprintf("%s: %s", file, message))
	}
	if restart != nil && restart["ok"] == false {
		message := strings.TrimSpace(fmt.Sprint(restart["stderr"]))
		if message != "" && message != "<nil>" {
			failed = append(failed, "перезапуск Xray: "+message)
		}
	}
	if len(failed) == 0 {
		return ""
	}
	prefix := "Geo-файлы не обновились."
	if dnsProblem {
		prefix = "Geo-файлы не обновились: роутер не смог получить DNS-ответ для адреса загрузки. Проверьте DNS на самом OpenWrt или временно укажите рабочий системный DNS."
	}
	return prefix + "\n" + strings.Join(failed, "\n")
}

func geoRequireHTTPS(raw string) bool {
	return !(allowLoopbackExternalHTTP && strings.HasPrefix(raw, "http://127.0.0.1:"))
}

func (s *serverState) downloadGeoResponse(downloadURL string, validator *geoHTTPValidator) (*http.Response, func(), string, error) {
	doGet := func(client *http.Client) (*http.Response, error) {
		req, err := http.NewRequest(http.MethodGet, downloadURL, nil)
		if err != nil {
			return nil, err
		}
		if validator != nil {
			if validator.ETag != "" {
				req.Header.Set("If-None-Match", validator.ETag)
			}
			if validator.LastModified != "" {
				req.Header.Set("If-Modified-Since", validator.LastModified)
			}
		}
		return client.Do(req)
	}
	client, cleanup := newSafeExternalHTTPClient(90*time.Second, geoRequireHTTPS(downloadURL), nil)
	resp, err := doGet(client)
	if err == nil {
		return resp, cleanup, "", nil
	}
	cleanup()
	if !looksLikeDNSFailure(err.Error()) {
		return nil, func() {}, "", err
	}
	firstErr := err
	for _, dnsServer := range geoFallbackDNSServers() {
		fallback, fallbackCleanup := newSafeExternalHTTPClient(90*time.Second, geoRequireHTTPS(downloadURL), geoFallbackResolver(dnsServer))
		resp, err := doGet(fallback)
		if err == nil {
			return resp, fallbackCleanup, dnsServer, nil
		}
		fallbackCleanup()
	}
	return nil, func() {}, "", firstErr
}

func looksLikeDNSFailure(message string) bool {
	lower := strings.ToLower(message)
	return strings.Contains(lower, "lookup ") ||
		strings.Contains(lower, "no such host") ||
		strings.Contains(lower, "server misbehaving") ||
		strings.Contains(lower, ":53: read udp") ||
		strings.Contains(lower, ":53: i/o timeout")
}

func geoFallbackDNSServers() []string {
	paths := []string{"/tmp/resolv.conf.d/resolv.conf.auto", "/etc/resolv.conf"}
	seen := map[string]bool{}
	servers := []string{}
	for _, path := range paths {
		body, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(body), "\n") {
			parts := strings.Fields(line)
			if len(parts) < 2 || parts[0] != "nameserver" {
				continue
			}
			server := strings.Trim(parts[1], "[]")
			if server == "" || server == "127.0.0.1" || server == "::1" || server == "0.0.0.0" || seen[server] {
				continue
			}
			seen[server] = true
			servers = append(servers, server)
		}
	}
	return servers
}

func geoFallbackResolver(dnsServer string) *net.Resolver {
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
			dialer := net.Dialer{Timeout: 5 * time.Second}
			return dialer.DialContext(ctx, "udp", net.JoinHostPort(dnsServer, "53"))
		},
	}
}

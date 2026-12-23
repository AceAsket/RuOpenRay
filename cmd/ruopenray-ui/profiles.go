package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	rproxy "github.com/AceAsket/RuOpenRay/internal/proxy"
)

type profileInfo struct {
	Name      string `json:"name"`
	File      string `json:"file"`
	Size      int64  `json:"size"`
	UpdatedAt string `json:"updatedAt"`
	Active    bool   `json:"active"`
}

func (s *serverState) activeProfilePath() string {
	return filepath.Join(s.cfg.DataDir, "active-profile")
}

func (s *serverState) normalizeProfileID(name string) string {
	return strings.TrimSuffix(cleanProfileName(name), ".json")
}

func (s *serverState) readActiveProfileName() string {
	body, err := os.ReadFile(s.activeProfilePath())
	if err != nil {
		return ""
	}
	name := s.normalizeProfileID(string(body))
	if name == "" || name == "profile" {
		return ""
	}
	if _, err := os.Stat(s.profilePath(name)); err != nil {
		return ""
	}
	return name
}

func (s *serverState) writeActiveProfileName(name string) error {
	clean := s.normalizeProfileID(name)
	if clean == "" || clean == "profile" {
		clean = "default"
	}
	if err := os.MkdirAll(s.cfg.DataDir, 0o755); err != nil {
		return err
	}
	return writeFileAtomic(s.activeProfilePath(), []byte(clean+"\n"), 0o600)
}

var (
	profileNameCleanPattern = regexp.MustCompile(`[^\p{L}\p{M}\p{N}._-]+`)
	outboundTagCleanPattern = regexp.MustCompile(`[^A-Za-z0-9._:-]+`)
)

func (s *serverState) countProfiles() int {
	entries, err := os.ReadDir(s.cfg.ProfilesDir)
	if err != nil {
		return 0
	}
	count := 0
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".json") {
			count++
		}
	}
	return count
}

func (s *serverState) listProfiles() ([]profileInfo, error) {
	activeName := s.readActiveProfileName()
	var activeBody []byte
	if activeName == "" {
		activeBody, _ = os.ReadFile(s.cfg.ActiveConfig)
	}
	entries, err := os.ReadDir(s.cfg.ProfilesDir)
	if err != nil {
		return nil, err
	}
	profiles := []profileInfo{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), ".json")
		active := name == activeName
		if activeName == "" {
			path := filepath.Join(s.cfg.ProfilesDir, entry.Name())
			body, _ := os.ReadFile(path)
			active = bytes.Equal(bytes.TrimSpace(body), bytes.TrimSpace(activeBody))
		}
		profiles = append(profiles, profileInfo{
			Name: name, File: entry.Name(), Size: info.Size(),
			UpdatedAt: info.ModTime().Format(time.RFC3339), Active: active,
		})
	}
	sort.Slice(profiles, func(i, j int) bool {
		if profiles[i].Active != profiles[j].Active {
			return profiles[i].Active
		}
		return profiles[i].Name < profiles[j].Name
	})
	return profiles, nil
}

func cleanProfileName(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "." {
		base = ""
	}
	clean := profileNameCleanPattern.ReplaceAllString(base, "-")
	if clean == "" {
		clean = "profile"
	}
	if !strings.HasSuffix(clean, ".json") {
		clean += ".json"
	}
	return clean
}

func profileNameFallback(values ...string) string {
	for _, value := range values {
		clean := strings.TrimSpace(value)
		if clean != "" && clean != "<nil>" && clean != "undefined" && clean != "null" {
			return clean
		}
	}
	return "profile"
}

func outboundTagFallback(value string) string {
	clean := strings.TrimSpace(value)
	if clean == "" || clean == "<nil>" || clean == "undefined" || clean == "null" {
		return ""
	}
	clean = strings.TrimPrefix(clean, "outbound:")
	clean = strings.TrimPrefix(clean, "balancer:")
	clean = outboundTagCleanPattern.ReplaceAllString(clean, "-")
	clean = strings.Trim(clean, "-_.:")
	if len(clean) > 96 {
		clean = clean[:96]
	}
	return clean
}

func profileNameFromURL(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	base := path.Base(parsed.Path)
	if base != "." && base != "/" {
		base = strings.TrimSuffix(base, path.Ext(base))
		if strings.TrimSpace(base) != "" {
			return base
		}
	}
	host := strings.TrimPrefix(parsed.Hostname(), "www.")
	if host == "" {
		return ""
	}
	return strings.Split(host, ".")[0]
}

func (s *serverState) profilePath(name string) string {
	dir := s.cfg.ProfilesDir
	if dir == "" {
		dir = filepath.Join(s.cfg.DataDir, "profiles")
	}
	return filepath.Join(dir, cleanProfileName(name))
}

func (s *serverState) currentProfileName() string {
	if name := s.readActiveProfileName(); name != "" {
		return name
	}
	activeBody, _ := os.ReadFile(s.cfg.ActiveConfig)
	if entries, err := os.ReadDir(s.cfg.ProfilesDir); err == nil {
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
				continue
			}
			body, err := os.ReadFile(filepath.Join(s.cfg.ProfilesDir, entry.Name()))
			if err == nil && bytes.Equal(bytes.TrimSpace(body), bytes.TrimSpace(activeBody)) {
				return strings.TrimSuffix(entry.Name(), ".json")
			}
		}
	}
	return "default"
}

func (s *serverState) saveProfileConfig(name string, cfg map[string]any) (string, error) {
	if cfg == nil {
		return "", fmt.Errorf("Конфигурация профиля отсутствует")
	}
	normalizeCatchAllRoutingRules(cfg)
	normalizeSniffingDomainExclusions(cfg)
	ensureFragmentOutboundsInConfig(cfg)
	if err := s.prepareCoreConfig(cfg); err != nil {
		return "", err
	}
	body, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", err
	}
	path := s.profilePath(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err := s.withAdGuardBootstrap(cfg, func() error { return writeFileAtomic(path, body, 0o600) }); err != nil {
		return "", err
	}
	return strings.TrimSuffix(filepath.Base(path), ".json"), nil
}

func (s *serverState) syncCurrentProfile(cfg map[string]any) (string, error) {
	name := s.currentProfileName()
	savedName, err := s.saveProfileConfig(name, cfg)
	if err != nil {
		return "", err
	}
	if err := s.writeActiveProfileName(savedName); err != nil {
		return "", err
	}
	return savedName, nil
}

func (s *serverState) saveProfile(w http.ResponseWriter, r *http.Request) {
	payload, _ := readJSON(w, r)
	name := fmt.Sprint(payload["name"])
	cfg, ok := payload["config"].(map[string]any)
	if !ok {
		if _, supplied := payload["config"]; supplied {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Конфигурация профиля должна быть JSON-объектом"})
			return
		}
		cfg, _ = s.readActiveConfig()
	}
	var savedName string
	var err error
	if original, editing := payload["originalName"].(string); editing && strings.TrimSpace(original) != "" {
		expected, _ := payload["expectedRevision"].(string)
		savedName, err = s.saveEditedProfile(original, name, cfg, expected)
	} else if createOnly, _ := payload["createOnly"].(bool); createOnly {
		if _, statErr := os.Lstat(s.profilePath(name)); statErr == nil {
			err = fmt.Errorf("%w: профиль с таким именем уже существует. Выберите другое имя", errProfileConflict)
		} else if !os.IsNotExist(statErr) {
			err = statErr
		} else {
			savedName, err = s.saveProfileConfig(name, cfg)
		}
	} else {
		// Existing import clients use this endpoint as an upsert. New-profile
		// controls explicitly send createOnly; internal saveProfileConfig callers
		// continue to update the current profile without changing that contract.
		savedName, err = s.saveProfileConfig(name, cfg)
	}
	if err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, errProfileConflict) {
			code = http.StatusConflict
		} else if os.IsNotExist(err) {
			code = http.StatusNotFound
		}
		writeJSON(w, code, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "profile": savedName})
}

var errProfileConflict = errors.New("Изменения профиля не сохранены")

// handleAPI holds the mutation lock across the revision/target checks and all
// writes. Publish the new file before removing the original, so interruption
// can leave a duplicate but cannot discard the only saved copy.
func (s *serverState) saveEditedProfile(original, name string, cfg map[string]any, expected string) (string, error) {
	oldPath, newPath := s.profilePath(original), s.profilePath(name)
	previous, err := os.ReadFile(oldPath)
	if err != nil {
		return "", err
	}
	if expected != "" && expected != draftRevision(previous) {
		return "", fmt.Errorf("%w: профиль изменился в другой вкладке. Откройте его заново перед сохранением", errProfileConflict)
	}
	if oldPath == newPath {
		return s.saveProfileConfig(name, cfg)
	}
	if _, err := os.Lstat(newPath); err == nil {
		return "", fmt.Errorf("%w: профиль с новым именем уже существует. Выберите другое имя", errProfileConflict)
	} else if !os.IsNotExist(err) {
		return "", err
	}
	active := s.readActiveProfileName() == s.normalizeProfileID(original)
	savedName, err := s.saveProfileConfig(name, cfg)
	if err != nil {
		return "", err
	}
	if active {
		err = s.writeActiveProfileName(savedName)
	}
	if err == nil {
		err = os.Remove(oldPath)
	}
	if err != nil {
		var rollbackErr error
		if active {
			rollbackErr = s.writeActiveProfileName(original)
		}
		removeErr := os.Remove(newPath)
		if rollbackErr != nil || removeErr != nil {
			return "", fmt.Errorf("%w; исходный профиль сохранён; откат имени: %v; удаление новой копии: %v", err, rollbackErr, removeErr)
		}
		return "", err
	}
	return savedName, nil
}

func (s *serverState) getProfile(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	body, err := os.ReadFile(s.profilePath(name))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "profile not found"})
		return
	}
	var cfg any
	if err := json.Unmarshal(body, &cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok":       true,
		"name":     strings.TrimSuffix(cleanProfileName(name), ".json"),
		"config":   cfg,
		"updated":  time.Now().Format(time.RFC3339),
		"revision": draftRevision(body),
	})
}

func (s *serverState) deleteProfile(w http.ResponseWriter, r *http.Request) {
	payload, _ := readJSON(w, r)
	name := fmt.Sprint(payload["name"])
	path := s.profilePath(name)
	if err := os.Remove(path); err != nil {
		if os.IsNotExist(err) {
			writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "profile not found"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "profile": strings.TrimSuffix(filepath.Base(path), ".json")})
}

func (s *serverState) activateProfile(w http.ResponseWriter, r *http.Request) {
	s.activateProfileWithRestart(w, r, s.restartSubscriptionWithRollback)
}

func (s *serverState) activateProfileWithRestart(w http.ResponseWriter, r *http.Request, restart func(string) map[string]any) {
	payload, _ := readJSON(w, r)
	if expected, supplied := payload["expectedConfigRevision"]; supplied && expected != s.activeConfigRevision() {
		writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": "Активная конфигурация изменилась. Обновите состояние перед выбором профиля; ваш черновик сохранён."})
		return
	}
	body, err := os.ReadFile(s.profilePath(fmt.Sprint(payload["name"])))
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	var cfg map[string]any
	err = json.Unmarshal(body, &cfg)
	if err != nil || cfg == nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "Некорректный JSON профиля"})
		return
	}
	if err := s.validateB4DirectCandidate(cfg); err != nil {
		writeJSON(w, 422, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	test := s.validateConfigWithGeoAudit(cfg)
	if test["ok"] != true {
		writeJSON(w, 422, map[string]any{"ok": false, "test": test, "error": "Профиль не прошёл проверку Xray"})
		return
	}
	marker, markerErr := os.ReadFile(s.activeProfilePath())
	markerExisted := markerErr == nil
	if markerErr != nil && !os.IsNotExist(markerErr) {
		respond(w, nil, markerErr)
		return
	}
	restoreMarker := func() error {
		if markerExisted {
			return writeFileAtomic(s.activeProfilePath(), marker, 0o600)
		}
		if err := os.Remove(s.activeProfilePath()); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	backup, err := s.backupActive("config-before-profile")
	if err == nil {
		err = s.writeActiveConfig(cfg)
	}
	if err == nil {
		if markerErr := s.writeActiveProfileName(fmt.Sprint(payload["name"])); markerErr != nil {
			err = markerErr
			if restoreErr := s.restoreSubscriptionConfig(backup); restoreErr != nil {
				err = fmt.Errorf("%w; откат: %v", err, restoreErr)
			}
			if restoreErr := restoreMarker(); restoreErr != nil {
				err = fmt.Errorf("%w; откат имени профиля: %v", err, restoreErr)
			}
		}
	}
	if err != nil {
		respond(w, nil, err)
		return
	}
	if apply, _ := payload["restart"].(bool); apply {
		result := restart(backup)
		if result["ok"] != true {
			if err := restoreMarker(); err != nil {
				result["profileRollbackError"] = err.Error()
			}
		}
		// A saved draft belongs to its editor and is never cleared by profile
		// selection. The frontend keeps local edits and shows them as pending.
		writeJSON(w, 200, map[string]any{"ok": result["ok"], "active": s.readActiveProfileName(), "backup": backup, "restart": result, "restartRequired": false, "activeRevision": s.activeConfigRevision()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "active": s.normalizeProfileID(fmt.Sprint(payload["name"])), "backup": backup, "restartRequired": true, "activeRevision": s.activeConfigRevision()})
}

func (s *serverState) importLink(w http.ResponseWriter, r *http.Request) {
	payload, _ := readJSON(w, r)
	outbound, err := rproxy.ParseShareLink(fmt.Sprint(payload["link"]))
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if tag := outboundTagFallback(fmt.Sprint(payload["outboundTag"])); tag != "" {
		outbound["tag"] = tag
	}
	cfg, err := s.readActiveConfig()
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	outbounds := removeOutboundByTag(asArray(cfg["outbounds"]), fmt.Sprint(outbound["tag"]))
	cfg["outbounds"] = append([]any{outbound}, outbounds...)
	name := profileNameFallback(fmt.Sprint(payload["profileName"]), fmt.Sprint(outbound["tag"]), "server")
	savedName, err := s.saveProfileConfig(name, cfg)
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "outbound": outbound, "profile": savedName})
}

type subscriptionFetchOptions struct {
	UserAgent string
	SendHWID  bool
	HWID      string
}

type subscriptionFetchResult struct {
	RawBody      string
	Payload      rproxy.SubscriptionPayloadResult
	UserInfo     *rproxy.SubscriptionUserInfo
	ProfileTitle string
}

func (s *serverState) stableSubscriptionHWID() string {
	if s.cfg.DataDir != "" {
		hwidPath := filepath.Join(s.cfg.DataDir, "subscription-hwid.txt")
		if raw, err := os.ReadFile(hwidPath); err == nil {
			if clean := strings.TrimSpace(string(raw)); len(clean) >= 12 {
				return clean
			}
		}
		hwid := deriveRouterHWID()
		_ = os.MkdirAll(s.cfg.DataDir, 0o700)
		_ = writeFileAtomic(hwidPath, []byte(hwid+"\n"), 0o600)
		return hwid
	}
	return deriveRouterHWID()
}

func deriveRouterHWID() string {
	for _, path := range []string{"/etc/machine-id", "/sys/class/net/br-lan/address", "/sys/class/net/eth0/address"} {
		if raw, err := os.ReadFile(path); err == nil {
			if clean := strings.TrimSpace(string(raw)); clean != "" {
				return strings.ToUpper(sha256Hex("ruopenray-hwid:" + clean)[:16])
			}
		}
	}
	return strings.ToUpper(sha256Hex("ruopenray-hwid:" + randomToken())[:16])
}

// A provider can return HTTP 200 and syntactically valid loopback links as
// notices. Check the device headers before the body reaches any importer.
func subscriptionDeviceError(headers http.Header, sentHWID bool) error {
	flag := func(name string) bool {
		value := strings.TrimSpace(headers.Get(name))
		return strings.EqualFold(value, "true") || value == "1"
	}
	if flag("X-Hwid-Max-Devices-Reached") {
		return errors.New("Достигнут лимит устройств подписки. Освободите место в кабинете провайдера и повторите проверку.")
	}
	if flag("X-Hwid-Not-Supported") {
		if sentHWID {
			return errors.New("Провайдер не принял HWID роутера. Проверьте поддержку роутеров и требования к User-Agent.")
		}
		return errors.New("Для этой подписки нужен HWID. Включите «Передавать HWID роутера» и нажмите «Проверить подписку». Это может занять одно место в подписке.")
	}
	if flag("X-Hwid-Limit") {
		return errors.New("Провайдер ограничил доступ по HWID. Проверьте список устройств и лимит подписки.")
	}
	return nil
}

func fetchSubscriptionPayload(rawURL string, opts subscriptionFetchOptions) (subscriptionFetchResult, error) {
	rawURL = strings.TrimSpace(rawURL)
	if _, err := validateExternalURL(rawURL, false); err != nil {
		return subscriptionFetchResult{}, fmt.Errorf("не удалось загрузить подписку: проверьте URL, доступность и авторизацию")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return subscriptionFetchResult{}, fmt.Errorf("не удалось загрузить подписку: проверьте URL, доступность и авторизацию")
	}
	user := parsed.User
	if user != nil {
		parsed.User = nil
	}
	req, err := http.NewRequest(http.MethodGet, parsed.String(), nil)
	if err != nil {
		return subscriptionFetchResult{}, fmt.Errorf("не удалось загрузить подписку: проверьте URL, доступность и авторизацию")
	}
	ua := strings.TrimSpace(opts.UserAgent)
	if ua == "" {
		ua = "RuOpenRay/" + appVersion
	}
	req.Header.Set("User-Agent", ua)
	if opts.SendHWID && strings.TrimSpace(opts.HWID) != "" {
		req.Header.Set("x-hwid", strings.TrimSpace(opts.HWID))
		req.Header.Set("x-device-os", "OpenWrt")
		req.Header.Set("x-ver-os", appVersion)
		req.Header.Set("x-device-model", "OpenWrt-Router")
	}
	if user != nil {
		username := user.Username()
		password, _ := user.Password()
		req.SetBasicAuth(username, password)
	}
	client, cleanup := newSafeExternalHTTPClient(12*time.Second, false, nil)
	defer cleanup()
	resp, err := client.Do(req)
	if err != nil {
		return subscriptionFetchResult{}, fmt.Errorf("не удалось загрузить подписку: проверьте URL, доступность и авторизацию")
	}
	defer resp.Body.Close()
	if err := subscriptionDeviceError(resp.Header, resp.Request.Header.Get("X-Hwid") != ""); err != nil {
		if opts.SendHWID && opts.HWID != "" && resp.Request.Header.Get("X-Hwid") == "" && resp.Header.Get("X-Hwid-Not-Supported") != "" {
			return subscriptionFetchResult{}, errors.New("Сервис перенаправил подписку на другой источник. HWID не передан новому получателю. Проверьте адрес у провайдера.")
		}
		return subscriptionFetchResult{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return subscriptionFetchResult{}, fmt.Errorf("subscription HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024+1))
	if err != nil || len(body) > 2*1024*1024 {
		return subscriptionFetchResult{}, fmt.Errorf("подписка не прочитана полностью или превышает 2 МиБ")
	}
	return subscriptionFetchResult{
		RawBody:      string(body),
		Payload:      rproxy.ParseSubscriptionPayload(string(body)),
		UserInfo:     rproxy.ParseSubscriptionUserInfo(resp.Header.Get("Subscription-Userinfo")),
		ProfileTitle: rproxy.DecodeProfileTitle(resp.Header.Get("Profile-Title")),
	}, nil
}

func subscriptionLinks(rawURL string) ([]string, error) {
	res, err := fetchSubscriptionPayload(rawURL, subscriptionFetchOptions{})
	if err != nil {
		return nil, err
	}
	return rproxy.SubscriptionEntries(res.RawBody), nil
}

func (s *serverState) subscriptionFetchOpts(payload map[string]any) subscriptionFetchOptions {
	ua := trimmedPayloadString(payload, "userAgent")
	sendHWID := boolPayload(payload, "sendHwid", false)
	hwid := ""
	if sendHWID {
		hwid = s.stableSubscriptionHWID()
	}
	return subscriptionFetchOptions{UserAgent: ua, SendHWID: sendHWID, HWID: hwid}
}

// Legacy cores need the companion at apply time, but the preview must
// keep its original 1:1 mapping between proxy summaries and outbounds.
func previewOutbounds(preview map[string]any, count int) []any {
	out := anySlice(preview["outbounds"])
	if len(out) > count {
		return out[:count]
	}
	return out
}

func (s *serverState) importPreview(w http.ResponseWriter, r *http.Request) {
	payload, _ := readJSON(w, r)
	if rawURL := strings.TrimSpace(fmt.Sprint(payload["url"])); rawURL != "" && rawURL != "<nil>" {
		fetched, err := fetchSubscriptionPayload(rawURL, s.subscriptionFetchOpts(payload))
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		var items []map[string]any
		outs := make([]any, 0, len(fetched.Payload.Outbounds))
		for _, outbound := range fetched.Payload.Outbounds {
			items = append(items, rproxy.OutboundSummary(outbound))
			outs = append(outs, outbound)
		}
		preview := map[string]any{"outbounds": outs}
		ensureFragmentOutboundsInConfig(preview)
		if err := s.prepareCoreConfig(preview); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		resp := map[string]any{
			"ok":        true,
			"source":    "subscription",
			"format":    fetched.Payload.Format,
			"links":     fetched.Payload.Report.Total,
			"items":     items,
			"outbounds": previewOutbounds(preview, len(outs)),
			"report":    fetched.Payload.Report,
		}
		if len(fetched.Payload.Balancers) > 0 {
			resp["balancers"] = fetched.Payload.Balancers
		}
		if fetched.Payload.Observatory != nil {
			resp["observatory"] = fetched.Payload.Observatory
		}
		if fetched.Payload.BurstObservatory != nil {
			resp["burstObservatory"] = fetched.Payload.BurstObservatory
		}
		if len(fetched.Payload.Warnings) > 0 {
			resp["warnings"] = fetched.Payload.Warnings
		}
		if fetched.UserInfo != nil {
			resp["userInfo"] = fetched.UserInfo
		}
		if fetched.ProfileTitle != "" {
			resp["profileTitle"] = fetched.ProfileTitle
		}
		writeJSON(w, 200, resp)
		return
	}
	outbound, err := rproxy.ParseShareLink(fmt.Sprint(payload["link"]))
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if tag := outboundTagFallback(fmt.Sprint(payload["outboundTag"])); tag != "" {
		outbound["tag"] = tag
	}
	preview := map[string]any{"outbounds": []any{outbound}}
	ensureFragmentOutboundsInConfig(preview)
	if err := s.prepareCoreConfig(preview); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "source": "link", "links": 1, "items": []any{rproxy.OutboundSummary(outbound)}, "outbound": anySlice(preview["outbounds"])[0]})
}

func (s *serverState) importSubscription(w http.ResponseWriter, r *http.Request) {
	payload, _ := readJSON(w, r)
	fetched, err := fetchSubscriptionPayload(fmt.Sprint(payload["url"]), s.subscriptionFetchOpts(payload))
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	cfg, err := s.readActiveConfig()
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	outbounds := asArray(cfg["outbounds"])
	var imported []map[string]any
	for _, outbound := range fetched.Payload.Outbounds {
		outbounds = removeOutboundByTag(outbounds, fmt.Sprint(outbound["tag"]))
		outbounds = append([]any{outbound}, outbounds...)
		imported = append(imported, rproxy.OutboundSummary(outbound))
	}
	if len(imported) == 0 {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "В подписке не найдены поддерживаемые серверы; проверьте отчёт импорта", "report": fetched.Payload.Report})
		return
	}
	cfg["outbounds"] = outbounds
	mergeImportedSubscriptionRouting(cfg, fetched.Payload)
	name := profileNameFallback(fmt.Sprint(payload["profileName"]), fetched.ProfileTitle, fmt.Sprint(imported[0]["tag"]), profileNameFromURL(fmt.Sprint(payload["url"])), "subscription")
	savedName, err := s.saveProfileConfig(name, cfg)
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	resp := map[string]any{"ok": true, "profile": savedName, "format": fetched.Payload.Format, "imported": imported, "report": fetched.Payload.Report}
	if len(fetched.Payload.Warnings) > 0 {
		resp["warnings"] = fetched.Payload.Warnings
	}
	if fetched.UserInfo != nil {
		resp["userInfo"] = fetched.UserInfo
	}
	writeJSON(w, 200, resp)
}

func mergeImportedSubscriptionRouting(cfg map[string]any, parsed rproxy.SubscriptionPayloadResult) {
	if len(parsed.Balancers) > 0 {
		routing, _ := cfg["routing"].(map[string]any)
		if routing == nil {
			routing = map[string]any{}
			cfg["routing"] = routing
		}
		existing := asArray(routing["balancers"])
		replaced := map[string]bool{}
		for _, bal := range parsed.Balancers {
			replaced[fmt.Sprint(bal["tag"])] = true
		}
		next := []any{}
		for _, item := range existing {
			if obj, ok := item.(map[string]any); ok && replaced[fmt.Sprint(obj["tag"])] {
				continue
			}
			next = append(next, item)
		}
		for _, bal := range parsed.Balancers {
			next = append(next, bal)
		}
		routing["balancers"] = next
	}
	if parsed.Observatory != nil && cfg["observatory"] == nil {
		cfg["observatory"] = parsed.Observatory
	}
	if parsed.BurstObservatory != nil && cfg["burstObservatory"] == nil {
		cfg["burstObservatory"] = parsed.BurstObservatory
	}
}

func asArray(value any) []any {
	items, _ := value.([]any)
	return items
}

func removeOutboundByTag(items []any, tag string) []any {
	var result []any
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok || fmt.Sprint(object["tag"]) != tag {
			result = append(result, item)
		}
	}
	return result
}

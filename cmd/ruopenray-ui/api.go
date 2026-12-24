package main

import (
	"bytes"
	"compress/gzip"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/AceAsket/RuOpenRay/internal/domainmon"
	rsystem "github.com/AceAsket/RuOpenRay/internal/system"
)

const maxJSONBodyBytes = 2 * 1024 * 1024
const rememberSessionTTL = 30 * 24 * time.Hour

type gzipAPIWriter struct {
	http.ResponseWriter
	gz          *gzip.Writer
	useGzip     bool
	wroteHeader bool
}

func (g *gzipAPIWriter) WriteHeader(code int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true
	ct := strings.ToLower(g.Header().Get("content-type"))
	if g.Header().Get("content-encoding") == "" && (strings.HasPrefix(ct, "application/json") || strings.HasPrefix(ct, "text/plain")) {
		g.useGzip = true
		g.Header().Del("content-length")
		g.Header().Set("content-encoding", "gzip")
		g.Header().Add("vary", "Accept-Encoding")
		gz := staticGzipPool.Get().(*gzip.Writer)
		gz.Reset(g.ResponseWriter)
		g.gz = gz
	}
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipAPIWriter) Write(p []byte) (int, error) {
	if !g.wroteHeader {
		g.WriteHeader(http.StatusOK)
	}
	if g.useGzip && g.gz != nil {
		return g.gz.Write(p)
	}
	return g.ResponseWriter.Write(p)
}

func (g *gzipAPIWriter) Unwrap() http.ResponseWriter {
	return g.ResponseWriter
}

func (g *gzipAPIWriter) Close() {
	if g.gz != nil {
		_ = g.gz.Close()
		g.gz.Reset(io.Discard)
		staticGzipPool.Put(g.gz)
		g.gz = nil
	}
}

func acceptsGzip(r *http.Request) bool {
	if r == nil {
		return false
	}
	raw := r.Header.Get("Accept-Encoding")
	if strings.TrimSpace(raw) == "" {
		return false
	}
	gzipSpecified := false
	gzipAllowed := false
	wildcardAllowed := false
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		segs := strings.Split(part, ";")
		coding := strings.ToLower(strings.TrimSpace(segs[0]))
		if coding != "gzip" && coding != "*" {
			continue
		}
		q := 1.0
		for _, param := range segs[1:] {
			param = strings.TrimSpace(param)
			if len(param) >= 2 && (param[0] == 'q' || param[0] == 'Q') && param[1] == '=' {
				if parsed, err := strconv.ParseFloat(strings.TrimSpace(param[2:]), 64); err == nil {
					q = parsed
				} else {
					q = 0
				}
			}
		}
		if coding == "gzip" {
			gzipSpecified = true
			if q > 0 {
				gzipAllowed = true
			}
		} else if coding == "*" && q > 0 {
			wildcardAllowed = true
		}
	}
	if gzipSpecified {
		return gzipAllowed
	}
	return wildcardAllowed
}

func canGzipAPIPath(path string, r *http.Request) bool {
	if !acceptsGzip(r) {
		return false
	}
	if strings.HasPrefix(path, "/events/") ||
		strings.Contains(path, "/download") ||
		strings.Contains(path, "/package") ||
		strings.Contains(path, "/portable") ||
		strings.HasSuffix(path, ".nft") {
		return false
	}
	return true
}

func (s *serverState) invalidateReadCachesForPath(path string) {
	switch {
	case strings.HasPrefix(path, "/firewall/"):
		s.firewallStatusCache.invalidate()
		s.lanDnsStatusCache.invalidate()
	case strings.HasPrefix(path, "/dns/"):
		s.lanDnsStatusCache.invalidate()
		s.firewallStatusCache.invalidate()
	case strings.HasPrefix(path, "/geo/"):
		s.geoStatusCache.invalidate()
		s.storageReportCache.invalidate()
	case strings.HasPrefix(path, "/storage/"), strings.HasPrefix(path, "/backup/"), strings.HasPrefix(path, "/profiles"):
		s.storageReportCache.invalidate()
		s.geoStatusCache.invalidate()
	case strings.HasPrefix(path, "/domain-monitor"):
		s.invalidateDomainMonitorCaches()
	case strings.HasPrefix(path, "/config/apply"), strings.HasPrefix(path, "/service/"):
		s.firewallStatusCache.invalidate()
		s.lanDnsStatusCache.invalidate()
		s.geoStatusCache.invalidate()
		s.storageReportCache.invalidate()
		s.invalidateDomainMonitorCaches()
	case strings.HasPrefix(path, "/settings/logging"):
		s.storageReportCache.invalidate()
		s.invalidateDomainMonitorCaches()
	case strings.HasPrefix(path, "/compat/"), strings.HasPrefix(path, "/core/"), strings.HasPrefix(path, "/install/"):
		invalidatePackageCaches()
		s.firewallStatusCache.invalidate()
	}
}

func writeJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	w.Header().Set("cache-control", "no-store")
	w.Header().Set("x-content-type-options", "nosniff")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}

func isCrossSiteCookieRequest(r *http.Request) bool {
	if header := r.Header.Get("Authorization"); strings.HasPrefix(strings.ToLower(header), "bearer ") {
		return false
	}
	if sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); sfs != "" && sfs != "same-origin" && sfs != "same-site" && sfs != "none" {
		return true
	}
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		if strings.EqualFold(origin, "null") {
			return true
		}
		parsed, err := url.Parse(origin)
		if err != nil || parsed.Host == "" || !strings.EqualFold(parsed.Host, r.Host) {
			return true
		}
	}
	return false
}

func isLongRunningAPIPath(path string) bool {
	switch path {
	case "/core/update", "/app/update", "/diagnostics/package", "/diagnostics/dpi-probe", "/geo/update", "/subscriptions/fallback", "/subscriptions/refresh-all":
		return true
	}
	return false
}

func readJSON(w http.ResponseWriter, r *http.Request) (map[string]any, error) {
	if r.Body == nil {
		return map[string]any{}, nil
	}
	defer r.Body.Close()
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil || len(bytes.TrimSpace(body)) == 0 {
		return map[string]any{}, err
	}
	var payload map[string]any
	err = json.Unmarshal(body, &payload)
	if err == nil && payload == nil {
		err = fmt.Errorf("JSON должен быть объектом")
	}
	return payload, err
}

func (s *serverState) handleAPI(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if recovered := recover(); recovered != nil {
			if recovered == http.ErrAbortHandler {
				panic(recovered)
			}
			writeJSON(w, 500, map[string]any{"ok": false, "error": fmt.Sprint(recovered)})
		}
	}()
	path := strings.TrimPrefix(r.URL.Path, "/api")
	if path == "/app/update-ready" && r.Method == http.MethodGet {
		s.appUpdateReady(w, r)
		return
	}
	if path == "/version" && r.Method == http.MethodGet {
		writeJSON(w, 200, apiVersionPayload())
		return
	}
	if path == "/openapi.json" && r.Method == http.MethodGet {
		writeJSON(w, 200, openAPISpec())
		return
	}
	if path == "/login" && r.Method == http.MethodPost {
		if isCrossSiteCookieRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "Запрос отклонен защитой от межсайтовых запросов (CSRF)"})
			return
		}
		if r.ContentLength > 16<<10 {
			writeJSON(w, 413, map[string]any{"ok": false, "error": "Слишком большой запрос входа"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		if s.loginLimited(r, false, false) {
			writeJSON(w, 429, map[string]any{"ok": false, "error": "Слишком много попыток входа. Повторите через минуту."})
			return
		}
		payload, err := readJSON(w, r)
		if err != nil {
			code := http.StatusBadRequest
			if _, oversized := err.(*http.MaxBytesError); oversized {
				code = http.StatusRequestEntityTooLarge
			}
			writeJSON(w, code, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		rawPassword, _ := payload["password"].(string)
		if len(rawPassword) > maxPanelPasswordBytes {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "Слишком длинный пароль"})
			return
		}
		select {
		case loginSlots <- struct{}{}:
		default:
			writeJSON(w, 429, map[string]any{"ok": false, "error": "Проверка занята. Повторите вход позже."})
			return
		}
		if s.loginLimited(r, true, false) {
			<-loginSlots
			writeJSON(w, 429, map[string]any{"ok": false, "error": "Слишком много попыток входа"})
			return
		}
		valid := s.verifyPanelPassword(rawPassword)
		<-loginSlots
		if !valid {
			s.recordAudit(r, "login", false, "неверный пароль")
			writeJSON(w, 401, map[string]any{"ok": false, "error": "Неверный пароль"})
			return
		}
		remember, _ := payload["remember"].(bool)
		s.loginLimited(r, false, true)
		token := randomToken()
		if remember {
			key, err := s.rememberSigningKey()
			if err != nil {
				writeJSON(w, 500, map[string]any{"ok": false, "error": "Не удалось подготовить ключ авторизации"})
				return
			}
			token = signedRememberToken(key, time.Now().Add(rememberSessionTTL))
		}
		s.addSessionMeta(token, clientIPFromRequest(r), r.UserAgent(), remember)
		s.recordAudit(r, "login", true, map[bool]string{true: "запомнить вход", false: "обычная сессия"}[remember])
		cookie := &http.Cookie{Name: "openray_session", Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode}
		cookie.Secure = r.TLS != nil
		if remember {
			cookie.Expires = time.Now().Add(rememberSessionTTL)
			cookie.MaxAge = int(rememberSessionTTL.Seconds())
		}
		http.SetCookie(w, cookie)
		writeJSON(w, 200, map[string]any{"ok": true, "token": token})
		return
	}
	readOnly := false
	if !s.authed(r) {
		if s.validReadOnlyToken(requestSessionToken(r)) {
			readOnly = true
			if !isReadOnlyAllowedRequest(r.Method, path) {
				writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "Read-only токен не имеет прав на этот маршрут"})
				return
			}
		} else {
			writeJSON(w, 401, map[string]any{"ok": false, "error": "Требуется авторизация"})
			return
		}
	}
	if path == "/firewall/map" && r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "Карта firewall доступна только для чтения"})
		return
	}
	if isLongRunningAPIPath(path) {
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(10 * time.Minute))
	}
	if canGzipAPIPath(path, r) {
		gw := &gzipAPIWriter{ResponseWriter: w}
		defer gw.Close()
		w = gw
	}
	applyOperationID := ""
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if isCrossSiteCookieRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "Запрос отклонен защитой от межсайтовых запросов (CSRF)"})
			return
		}
		skipMutation := false
		if path != "/geo/upload" {
			if ctype := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type"))); ctype != "" && !strings.HasPrefix(ctype, "application/json") {
				writeJSON(w, http.StatusUnsupportedMediaType, map[string]any{"ok": false, "error": "Ожидается Content-Type: application/json"})
				return
			}
			payload, err := readJSON(w, r)
			if err != nil {
				code := http.StatusBadRequest
				if _, oversized := err.(*http.MaxBytesError); oversized {
					code = http.StatusRequestEntityTooLarge
				}
				writeJSON(w, code, map[string]any{"ok": false, "error": "Некорректный JSON запроса"})
				return
			}
			body, _ := json.Marshal(payload)
			r.Body = io.NopCloser(bytes.NewReader(body))
			if path == "/config/apply" {
				if id, ok := payload["operationId"].(string); ok && configApplyOperationID.MatchString(id) {
					applyOperationID = id
				}
			}
			if path == "/dns/adguard" && trimmedPayloadString(payload, "action") == "upstream-check" {
				skipMutation = true
			}
			if path == "/compat/b4/api" {
				b4Act := trimmedPayloadString(payload, "action")
				if b4Act == "check-domain" || b4Act == "check-updates" {
					skipMutation = true
				}
			}
		}
		if !skipMutation && apiMutatesState(path) {
			unlock, err := s.beginMutation()
			if err != nil {
				response := map[string]any{"ok": false, "busy": true, "retryable": true, "error": err.Error()}
				if applyOperationID != "" {
					response["operationId"] = applyOperationID
				}
				writeJSON(w, http.StatusConflict, response)
				return
			}
			defer unlock()
			defer s.invalidateReadCachesForPath(path)
		}
	}
	switch {
	case path == "/setup/snapshot" && (r.Method == http.MethodGet || r.Method == http.MethodPost || r.Method == http.MethodDelete):
		s.setupSnapshotAPI(w, r)
	case path == "/logout" && r.Method == http.MethodPost:
		if err := s.revokeSession(requestSessionToken(r)); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		s.recordAudit(r, "logout", true, "")
		http.SetCookie(w, &http.Cookie{Name: "openray_session", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil})
		writeJSON(w, 200, map[string]any{"ok": true})
	case path == "/auth/check" && r.Method == http.MethodGet:
		if readOnly {
			writeJSON(w, 200, map[string]any{"ok": true, "authenticated": true})
			return
		}
		s.touchSession(requestSessionToken(r), clientIPFromRequest(r), r.UserAgent())
		writeJSON(w, 200, map[string]any{"ok": true, "authenticated": true, "defaultPassword": s.isDefaultPassword()})
	case path == "/auth/sessions" && r.Method == http.MethodGet:
		tok := requestSessionToken(r)
		s.touchSession(tok, clientIPFromRequest(r), r.UserAgent())
		writeJSON(w, 200, map[string]any{"ok": true, "sessions": s.listActiveSessions(tok)})
	case path == "/auth/sessions/revoke-all" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		keepCurrent := boolPayload(payload, "keepCurrent", true)
		tok := requestSessionToken(r)
		revoked, err := s.revokeAllSessions(tok, keepCurrent)
		if err != nil {
			s.recordAudit(r, "sessions-revoke-all", false, "")
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "Не удалось отозвать сессии: " + err.Error()})
			return
		}
		s.recordAudit(r, "sessions-revoke-all", true, fmt.Sprintf("завершено сессий: %d (keepCurrent=%v)", revoked, keepCurrent))
		if !keepCurrent {
			http.SetCookie(w, &http.Cookie{Name: "openray_session", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil})
		}
		writeJSON(w, 200, map[string]any{"ok": true, "revoked": revoked, "keepCurrent": keepCurrent, "sessions": s.listActiveSessions(tok)})
	case path == "/audit-log" && r.Method == http.MethodGet:
		limit := number(firstNonEmpty(r.URL.Query().Get("limit"), "100"), 100)
		writeJSON(w, 200, s.auditLogPayload(limit))
	case path == "/status" && r.Method == http.MethodGet:
		s.status(w, readOnly)
	case path == "/config" && r.Method == http.MethodGet:
		cfg, err := s.readActiveConfig()
		respond(w, cfg, err)
	case path == "/config/draft" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.readConfigDraft())
	case path == "/config/draft" && r.Method == http.MethodPost:
		payload, err := readJSON(w, r)
		if err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if _, supplied := payload["expectedRevision"]; !supplied {
			writeJSON(w, http.StatusPreconditionRequired, map[string]any{"ok": false, "error": "Загрузите ревизию черновика перед сохранением"})
			return
		}
		result := s.saveConfigDraft(payload)
		code := http.StatusOK
		if result["conflict"] == true {
			code = http.StatusConflict
		}
		writeJSON(w, code, result)
	case path == "/config/draft" && r.Method == http.MethodDelete:
		payload, _ := readJSON(w, r)
		revision, supplied := payload["expectedRevision"].(string)
		if !supplied {
			writeJSON(w, http.StatusPreconditionRequired, map[string]any{"ok": false, "error": "Загрузите ревизию черновика перед удалением"})
			return
		}
		result := s.clearConfigDraftRevision(&revision)
		code := http.StatusOK
		if result["preserved"] == true {
			code = http.StatusConflict
			result["ok"] = false
			result["error"] = "Черновик изменился в другой вкладке и сохранён. Загрузите актуальный черновик."
		}
		writeJSON(w, code, result)
	case path == "/config/test" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		cfg, _ := payload["config"].(map[string]any)
		candidate := cfg
		if payload["prepareMigration"] == true && cfg != nil {
			// Validation may normalize unrelated routes or sniffing options.
			// Only return the requested outbound changes to the draft.
			candidate = cloneConfigMap(cfg)
		}
		result := s.validateConfigWithGeoAudit(candidate)
		if payload["prepareMigration"] == true && cfg != nil && result["ok"] == true && result["coreChanges"] != nil {
			ensureFragmentOutboundsInConfig(cfg)
			if err := s.prepareCoreConfig(cfg); err != nil {
				writeJSON(w, 422, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			result["config"] = cfg
		}
		writeJSON(w, 200, result)
	case path == "/config/analyze" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		cfg, _ := payload["config"].(map[string]any)
		writeJSON(w, 200, s.analyzeConfig(cfg))
	case path == "/config/apply" && r.Method == http.MethodPost:

		s.applyConfig(w, r)
	case path == "/config/routing-api" && r.Method == http.MethodPost:
		s.prepareRoutingAPIRequest(w, r)
	case path == "/config/apply-progress" && r.Method == http.MethodGet:
		s.configApplyProgressAPI(w, r)
	case path == "/routing/disabled" && r.Method == http.MethodGet:
		writeJSON(w, 200, map[string]any{"ok": true, "rules": s.disabledRouteRules()})
	case path == "/routing/disabled" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.saveDisabledRouteRules(payload))
	case path == "/routing/explain" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		if readOnly && payload["config"] != nil {
			writeJSON(w, 403, map[string]any{"ok": false, "error": "Для чтения доступна только активная конфигурация"})
			return
		}
		writeJSON(w, 200, s.explainRoutePayload(payload))
	case path == "/routing/names" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.routeNamesReport())
	case path == "/routing/names" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.saveRouteNames(payload))
	case path == "/routing/presets" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.routePresetsReport())
	case path == "/routing/presets" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.saveRoutePresets(payload))
	case path == "/routing/preset-sources/check" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.routePresetSourceCheck(payload))
	case path == "/routing/preset-sources" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.saveRoutePresetSource(payload))
	case path == "/routing/preset-sources/update" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.updateRoutePresetSources(payload))
	case path == "/routing/preset-sources/delete" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.deleteRoutePresetSource(payload))
	case path == "/routing/preset-sources/toggle" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.toggleRoutePresetSource(payload))
	case path == "/server-meta" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.serverMetaReport())
	case path == "/server-meta" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.saveServerMeta(payload))
	case path == "/server-mode" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.serverModeReport())
	case path == "/server-mode" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.saveServerMode(payload))
	case path == "/server-mode/client" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.serverModeNewClient(payload))
	case path == "/server-mode/client/export" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.serverModeClientExport(payload))
	case path == "/server-mode/reality-key" && r.Method == http.MethodPost:
		writeJSON(w, 200, s.serverModeRealityKey())
	case path == "/server-mode/preview" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.serverModePreview(payload))
	case path == "/server-mode/apply" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.serverModeApply(payload))
	case path == "/server-mode/awg/status" && r.Method == http.MethodGet:
		mode, _ := s.loadServerModeConfig()
		writeJSON(w, 200, s.serverModeAWGRuntimeStatus(mode))
	case path == "/server-mode/awg/keypair" && r.Method == http.MethodPost:
		writeJSON(w, 200, serverModeAWGKeyPair())
	case path == "/server-mode/awg/apply" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.serverModeAWGRuntimeApply(payload))
	case path == "/server-mode/awg/disable" && r.Method == http.MethodPost:
		writeJSON(w, 200, s.serverModeAWGRuntimeDisable())
	case path == "/server-mode/security" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.serverModeSecurity(nil))
	case path == "/server-mode/security" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.serverModeSecurity(payload))
	case path == "/server-mode/firewall/status" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.serverModeFirewallStatus())
	case path == "/server-mode/firewall/preview" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.serverModeFirewallPreview(payload))
	case path == "/server-mode/firewall/apply" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.serverModeFirewallApply(payload))
	case path == "/server-mode/firewall/disable" && r.Method == http.MethodPost:
		writeJSON(w, 200, s.serverModeFirewallDisable())
	case path == "/service" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		action := trimmedPayloadString(payload, "action")
		res := s.serviceAction(action)
		s.recordAudit(r, "service", res["ok"] == true, action)
		writeJSON(w, 200, res)
	case path == "/compat/stop-ruopenray" && r.Method == http.MethodPost:
		writeJSON(w, 200, s.stopRuOpenRayMode())
	case path == "/compat/status" && r.Method == http.MethodGet:
		writeJSON(w, 200, statusForAccess(s.compatibilityStatus(), readOnly))
	case path == "/compat/b4" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		res := s.controlB4(payload)
		s.recordAudit(r, "b4-service", res["ok"] == true, trimmedPayloadString(payload, "action"))
		writeJSON(w, 200, res)
	case path == "/compat/b4/connect" && r.Method == http.MethodPost:
		payload, err := readJSON(w, r)
		if err != nil {
			writeJSON(w, 400, b4Error("Некорректный JSON запроса B4"))
			return
		}
		res := s.b4Connect(payload)
		s.recordAudit(r, "b4-connect", res["ok"] == true, trimmedPayloadString(payload, "url"))
		writeJSON(w, 200, res)
	case path == "/compat/b4/api" && r.Method == http.MethodPost:
		payload, err := readJSON(w, r)
		if err != nil {
			writeJSON(w, 400, b4Error("Некорректный JSON запроса B4"))
			return
		}
		res := s.b4APIAction(payload)
		b4Act := trimmedPayloadString(payload, "action")
		if b4Act != "check-domain" && b4Act != "check-updates" {
			detail := b4Act
			if dom := trimmedPayloadString(payload, "domain"); dom != "" {
				detail += " " + dom
			} else if ver := trimmedPayloadString(payload, "version"); ver != "" {
				detail += " " + ver
			} else if id := trimmedPayloadString(payload, "id"); id != "" {
				detail += " " + id
			}
			s.recordAudit(r, "b4-api", res["ok"] == true, detail)
		}
		writeJSON(w, 200, res)
	case path == "/compat/b4/direct" && r.Method == http.MethodPost:
		payload, err := readJSON(w, r)
		if err != nil {
			writeJSON(w, 400, b4Error("Некорректный JSON запроса B4"))
			return
		}
		enabled := boolPayload(payload, "enabled", false)
		res := s.b4DirectControl(enabled)
		s.recordAudit(r, "b4-direct", res["ok"] == true, fmt.Sprintf("enabled=%v", enabled))
		writeJSON(w, 200, res)
	case path == "/amnezia/status" && r.Method == http.MethodGet:
		res := s.amneziaStatus()
		if readOnly {
			res = integrationSummary(res)
		}
		writeJSON(w, 200, res)
	case path == "/amnezia/config" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.amneziaClientConfig())
	case path == "/amnezia/config" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.saveAmneziaClientConfig(payload))
	case path == "/amnezia/config/delete" && r.Method == http.MethodPost:
		writeJSON(w, 200, s.deleteAmneziaClientConfig())
	case path == "/amnezia/profile/load" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.loadAmneziaProfile(payload))
	case path == "/amnezia/profile/activate" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.activateAmneziaProfile(payload))
	case path == "/amnezia/profile/pool" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.updateAmneziaProfilePool(payload))
	case path == "/amnezia/policy" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.updateAmneziaPolicyRules(payload))
	case path == "/amnezia/policy/apply" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.applyAmneziaPolicy(payload))
	case path == "/amnezia/policy/rollback" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.rollbackAmneziaPolicy(payload))
	case path == "/amnezia/profile/delete" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.deleteAmneziaProfile(payload))
	case path == "/amnezia/preflight" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.amneziaPreflight(payload))
	case path == "/amnezia/prepare" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.prepareAmnezia(payload))
	case path == "/amnezia/userspace/prepare" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.prepareAmneziaUserspace(payload))
	case path == "/amnezia/start" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.startAmnezia(payload))
	case path == "/amnezia/stop" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.stopAmnezia(payload))
	case path == "/settings/password" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		res := s.changePassword(payload)
		s.recordAudit(r, "password-change", res["ok"] == true, "")
		writeJSON(w, 200, res)
	case path == "/settings/logging" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.loggingSettings())
	case path == "/settings/logging" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.saveLoggingSettings(payload))
	case path == "/settings/logging/clear" && r.Method == http.MethodPost:
		writeJSON(w, 200, s.clearLogFiles())
	case path == "/settings/service" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.serviceSettings())
	case path == "/settings/service" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.saveServiceSettings(payload))
	case path == "/storage/report" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.cachedStorageReport())
	case path == "/storage/cleanup" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.cleanupStorage(payload))
	case path == "/install/plan" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.installPlan())
	case path == "/network/tcp-fast-open" && r.Method == http.MethodGet:
		writeJSON(w, 200, rsystem.TCPFastOpenStatus())
	case path == "/network/tcp-fast-open" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, rsystem.SetTCPFastOpen(boolPayload(payload, "enabled", true)))
	case path == "/firewall/status" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.cachedFirewallStatus())
	case path == "/firewall/map" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.firewallMap())
	case path == "/firewall/snapshot" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.firewallSnapshot())
	case path == "/firewall/preview" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.previewFirewall(payload))
	case path == "/firewall/apply" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		res := s.applyFirewall(payload)
		s.recordAudit(r, "firewall-apply", res["ok"] == true, trimmedPayloadString(payload, "routerMode"))
		writeJSON(w, 200, res)
	case path == "/firewall/disable" && r.Method == http.MethodPost:
		res := s.disableFirewall()
		s.recordAudit(r, "firewall-disable", res["ok"] == true, "")
		writeJSON(w, 200, res)
	case path == "/firewall/restore" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		res := s.restoreFirewallSnapshot(payload)
		s.recordAudit(r, "firewall-restore", res["ok"] == true, "")
		writeJSON(w, 200, res)
	case path == "/firewall/p2p-guard" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.p2pUDPGuardReport(s.p2pUDPGuardConfig()))
	case path == "/firewall/p2p-guard" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		res := s.saveP2PUDPGuardConfig(payload)
		s.recordAudit(r, "firewall-p2p-guard", res["ok"] == true, "")
		writeJSON(w, 200, res)
	case path == "/diagnostics/switch-history" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.switchHistoryReport())
	case path == "/diagnostics/switch-history/clear" && r.Method == http.MethodPost:
		writeJSON(w, 200, s.clearSwitchHistory())
	case path == "/failover/restore-primary" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		res := s.restoreFailoverPrimary(payload)
		s.recordAudit(r, "failover-restore-primary", res["ok"] == true, trimmedPayloadString(payload, "balancerTag"))
		writeJSON(w, 200, res)
	case path == "/diagnostics/flight-recorder" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.flightRecorderReport())
	case path == "/diagnostics/flight-recorder/clear" && r.Method == http.MethodPost:
		writeJSON(w, 200, s.clearFlightRecorder())
	case path == "/diagnostics/sessions" && r.Method == http.MethodGet:
		q := r.URL.Query()
		writeJSON(w, 200, s.sessionsReport(q.Get("tab"), q.Get("device"), q.Get("route"), q.Get("q")))
	case path == "/diagnostics/sessions/close" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		res := s.closeSessions(r.Context(), payload)
		s.recordAudit(r, "sessions-close", res["ok"] == true, trimmedPayloadString(payload, "mode"))
		writeJSON(w, 200, res)
	case path == "/network/tuning" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.networkTuningStatus())
	case path == "/network/tuning" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		res := s.applyNetworkTuning(payload)
		s.recordAudit(r, "network-tuning", res["ok"] == true, trimmedPayloadString(payload, "sqmMode"))
		writeJSON(w, 200, res)
	case path == "/xray/stats" && r.Method == http.MethodGet:
		cfg, _ := s.readActiveConfig()
		writeJSON(w, 200, s.xrayTrafficStats(cfg, false))
	case path == "/xray/stats/settings" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.saveXrayStatsSettings(boolPayload(payload, "enabled", true)))
	case path == "/xray/stats/reset" && r.Method == http.MethodPost:
		cfg, _ := s.readActiveConfig()
		writeJSON(w, 200, s.xrayTrafficStats(cfg, true))
	case path == "/core/releases" && r.Method == http.MethodGet:
		releases, err := xrayCoreReleases()
		respond(w, map[string]any{"ok": true, "releases": releases, "asset": xrayAssetName(), "arch": systemArchitecture("github-release")}, err)
	case path == "/core/update" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.updateCore(trimmedPayloadString(payload, "version"), boolPayload(payload, "backup", false)))
	case path == "/app/releases" && r.Method == http.MethodGet:
		release, err := appLatestRelease(r.URL.Query().Get("channel"))
		respond(w, map[string]any{"ok": true, "version": appVersion, "asset": ruOpenRayAssetName(), "arch": systemArchitecture("github-release"), "release": release}, err)
	case path == "/app/update-status" && r.Method == http.MethodGet:
		body, err := os.ReadFile(filepath.Join(s.cfg.DataDir, "app-update-result.json"))
		var result map[string]any
		if err == nil {
			err = json.Unmarshal(body, &result)
		}
		if pending, e := readAppUpdatePlan(s.appUpdatePlanPath()); e == nil && (result["expectedSHA"] != pending.ExpectedSHA || pending.UpdateID != "" && result["updateId"] != pending.UpdateID) {
			writeJSON(w, 200, map[string]any{"ok": true, "state": "pending", "expectedSHA": pending.ExpectedSHA, "targetVersion": pending.TargetVersion, "updateId": pending.UpdateID})
			return
		}
		if os.IsNotExist(err) {
			writeJSON(w, 200, map[string]any{"ok": true, "state": "unknown"})
		} else {
			respond(w, result, err)
		}
	case path == "/app/update" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.updateApp(trimmedPayloadString(payload, "version"), boolPayload(payload, "backup", false), trimmedPayloadString(payload, "channel"), trimmedPayloadString(payload, "updateId")))
	case path == "/diagnostics" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.diagnostics())
	case path == "/diagnostics/package" && r.Method == http.MethodGet:
		s.downloadDiagnosticsPackage(w, r)
	case path == "/diagnostics/support-summary" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.supportSummaryPayload())
	case path == "/diagnostics/doctor" || strings.HasPrefix(path, "/diagnostics/doctor/"):
		s.handleDoctorAPI(w, r, strings.TrimPrefix(path, "/diagnostics/doctor"))
	case path == "/diagnostics/http-probe" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, routerHTTPProbe(payload))
	case path == "/diagnostics/domain-probe" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.domainProxyProbe(payload))
	case path == "/diagnostics/tls-stability" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.tlsStabilityProbe(r.Context(), payload))
	case path == "/diagnostics/dpi-probe" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.dpiProbe(payload))
	case path == "/geo/status" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.cachedGeoStatus())
	case path == "/geo/catalog" && r.Method == http.MethodGet:
		full := r.URL.Query().Get("full") == "1" || r.URL.Query().Get("full") == "true" || r.URL.Query().Get("full") == "all"
		writeJSON(w, 200, s.geoCatalog(r.URL.Query().Get("kind"), r.URL.Query().Get("code"), full, r.URL.Query().Get("file")))
	case path == "/geo/catalog" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.saveGeoCatalogCategory(payload))
	case path == "/geo/audit" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.checkGeoAudit(payload))
	case path == "/geo/sources" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.saveGeoCustomSources(payload))
	case path == "/geo/preset-overrides" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.saveGeoPresetOverrides(payload))
	case path == "/geo/lists" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.saveGeoUserLists(payload))
	case path == "/geo/update" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.updateGeo(payload))
	case path == "/geo/upload" && r.Method == http.MethodPost:
		writeJSON(w, 200, s.uploadGeoFile(r))
	case path == "/geo/download" && r.Method == http.MethodGet:
		s.downloadGeoDat(w, r)
	case path == "/geo/delete" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.deleteGeoFiles(payload))
	case path == "/geo/schedule" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.saveGeoSchedule(payload))
	case path == "/geo/cleanup" && r.Method == http.MethodPost:
		writeJSON(w, 200, s.cleanupGeoBackups())
	case path == "/profiles" && r.Method == http.MethodGet:
		profiles, err := s.listProfiles()
		respond(w, profiles, err)
	case path == "/profiles" && r.Method == http.MethodPost:
		s.saveProfile(w, r)
	case path == "/profiles/get" && r.Method == http.MethodGet:
		s.getProfile(w, r)
	case path == "/profiles/delete" && r.Method == http.MethodPost:
		s.deleteProfile(w, r)
	case path == "/profiles/activate" && r.Method == http.MethodPost:
		s.activateProfile(w, r)
	case path == "/import" && r.Method == http.MethodPost:
		s.importLink(w, r)
	case path == "/import/preview" && r.Method == http.MethodPost:
		s.importPreview(w, r)
	case path == "/import/subscription" && r.Method == http.MethodPost:
		s.importSubscription(w, r)
	case path == "/subscriptions" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.subscriptionReport())
	case path == "/subscriptions/pool" && r.Method == http.MethodPost:
		s.saveSubscriptionPool(w, r)
	case path == "/subscriptions/delete" && r.Method == http.MethodPost:
		s.deleteSubscriptionPool(w, r)
	case path == "/subscriptions/select" && r.Method == http.MethodPost:
		s.selectSubscriptionCandidate(w, r)
	case path == "/subscriptions/check-candidate" && r.Method == http.MethodPost:
		s.checkSubscriptionCandidate(w, r)
	case path == "/subscriptions/export" && r.Method == http.MethodPost:
		s.exportSubscriptionCandidates(w, r)
	case path == "/subscriptions/refresh" && r.Method == http.MethodPost:
		s.refreshSubscriptionPool(w, r)
	case path == "/subscriptions/refresh-all" && r.Method == http.MethodPost:
		s.refreshAllSubscriptionsHTTP(w, r)
	case path == "/subscriptions/schedule" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.saveSubscriptionSchedule(payload))
	case path == "/subscriptions/fallback" && r.Method == http.MethodPost:
		s.fallbackSubscription(w, r)
	case path == "/subscriptions/fallback-progress" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.subscriptionFallbackProgress(r.URL.Query().Get("tag")))
	case path == "/dhcp/leases" && r.Method == http.MethodGet:
		writeJSON(w, 200, dhcpLeaseReport(s.cfg.DataDir))
	case path == "/devices/registry" && (r.Method == http.MethodGet || r.Method == http.MethodPost || r.Method == http.MethodDelete):
		s.handleDeviceRegistryAPI(w, r)
	case path == "/dns/check" && r.Method == http.MethodPost:
		s.checkDNS(w, r)
	case path == "/dns/speedtest" && r.Method == http.MethodPost:
		s.handleDNSSpeedTestAPI(w, r)
	case path == "/dns/adguard" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.adGuardIntegrationStatus())
	case path == "/dns/adguard" && r.Method == http.MethodPost:
		payload, err := readJSON(w, r)
		if err != nil {
			respond(w, nil, err)
			return
		}
		action := trimmedPayloadString(payload, "action")
		result, err := s.adGuardAction(payload)
		if action != "" && action != "check" && action != "upstream-check" {
			s.recordAudit(r, "adguard-"+action, err == nil, "")
		}
		respond(w, result, err)
	case path == "/dns/diagnostics" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.dnsDiagnostics())
	case path == "/dns/lan-upstream" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.cachedLanDNSUpstreamStatus())
	case path == "/dns/lan-upstream" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.applyLANDNSUpstream(payload))
	case path == "/outbounds/check" && r.Method == http.MethodPost:
		s.checkOutbounds(w, r)
	case path == "/outbounds/check-history/settings" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.saveOutboundCheckHistorySettings(payload))
	case path == "/sni/scan" && r.Method == http.MethodPost:
		s.scanSNI(w, r)
	case path == "/domain-monitor" && r.Method == http.MethodGet:
		s.domainMonitor(w, r)
	case path == "/domain-monitor" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.controlDomainMonitor(payload))
	case path == "/logs" && r.Method == http.MethodGet:
		w.Header().Set("content-type", "text/plain; charset=utf-8")
		w.Header().Set("cache-control", "no-store")
		w.Header().Set("x-content-type-options", "nosniff")
		_, _ = w.Write([]byte(s.readLogs(r.URL.Query())))
	case path == "/metrics" && r.Method == http.MethodGet:
		s.writePrometheusMetrics(w, readOnly)
	case path == "/mcp":
		s.handleMCP(w, r)
	case path == "/health/history" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.healthHistoryPayload())
	case path == "/settings/readonly-token" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.readOnlyTokenStatus())
	case path == "/settings/readonly-token" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		res := s.mutateReadOnlyToken(payload)
		s.recordAudit(r, "readonly-token", res["ok"] == true, trimmedPayloadString(payload, "action"))
		writeJSON(w, 200, res)
	case path == "/settings/tls" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.tlsSettingsPayload())
	case path == "/settings/tls" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		result := s.saveTLSSettings(payload)
		s.recordAudit(r, "tls-settings", result["ok"] == true, fmt.Sprintf("enabled=%v", payload["enabled"]))
		code := http.StatusOK
		if result["ok"] != true {
			code = http.StatusBadRequest
		}
		writeJSON(w, code, result)
	case path == "/settings/failover" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.failoverStatusPayload())
	case path == "/settings/failover" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		res := s.updateFailoverSettings(payload)
		s.recordAudit(r, "failover-settings", res["ok"] == true, fmt.Sprintf("enabled=%v", payload["enabled"]))
		code := http.StatusOK
		if res["ok"] != true {
			code = http.StatusBadRequest
		}
		writeJSON(w, code, res)
	case path == "/settings/notifications" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.notifySettingsPayload())
	case path == "/settings/notifications" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		res := s.updateNotifySettings(payload)
		s.recordAudit(r, "notifications-settings", res["ok"] == true, fmt.Sprintf("enabled=%v provider=%s", payload["enabled"], trimmedPayloadString(payload, "provider")))
		code := http.StatusOK
		if res["ok"] != true {
			code = http.StatusBadRequest
		}
		writeJSON(w, code, res)
	case path == "/settings/notifications/test" && r.Method == http.MethodPost:
		res := s.testNotification()
		s.recordAudit(r, "notifications-test", res["ok"] == true, trimmedPayloadString(res, "provider"))
		writeJSON(w, 200, res)
	case path == "/events/logs" && r.Method == http.MethodGet:
		q := r.URL.Query()
		s.serveSSE(w, r, "logs", 2*time.Second, func() (any, string) {
			text := s.readLogs(q)
			return map[string]any{"logs": text}, sha256Hex(text)
		})
	case path == "/events/domain-monitor" && r.Method == http.MethodGet:
		limit := number(firstNonEmpty(r.URL.Query().Get("limit"), "1000"), 1000)
		s.serveSSE(w, r, "domains", 3*time.Second, func() (any, string) {
			payload := s.domainMonitorPayload(limit)
			events, _ := payload["events"].([]domainmon.Event)
			newest := ""
			if len(events) > 0 {
				newest = fmt.Sprintf("%d|%s|%s", events[0].Timestamp, events[0].Host, events[0].SourceIP)
			}
			digestSrc, _ := json.Marshal(map[string]any{
				"running": payload["running"],
				"stats":   payload["stats"],
				"count":   len(events),
				"newest":  newest,
			})
			return payload, sha256Hex(string(digestSrc))
		})
	case path == "/backup" && r.Method == http.MethodPost:
		backup, err := s.backupActive()
		respond(w, map[string]any{"ok": true, "path": backup}, err)
	case path == "/backup/full" && r.Method == http.MethodPost:
		backup, err := s.backupBundle()
		respond(w, map[string]any{"ok": true, "path": backup}, err)
	case path == "/backup/full/check" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.fullBackupAction(payload, false))
	case path == "/backup/full/download" && r.Method == http.MethodGet:
		s.downloadFullBackup(w, r)
	case path == "/backup/full/restore" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		res := s.fullBackupAction(payload, true)
		s.recordAudit(r, "full-backup-restore", res["ok"] == true, trimmedPayloadString(payload, "path"))
		writeJSON(w, 200, res)
	case path == "/backup/portable" && r.Method == http.MethodGet:
		s.downloadPortableBundle(w, r)
	case path == "/backup/portable/preview" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		writeJSON(w, 200, s.previewPortableBundle(payload))
	case path == "/backup/portable/restore" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		res := s.restorePortableBundle(payload)
		s.recordAudit(r, "portable-restore", res["ok"] == true, "")
		writeJSON(w, 200, res)
	case path == "/backup/latest" && r.Method == http.MethodGet:
		backup, err := s.latestBackup()
		respond(w, map[string]any{"ok": true, "backup": backup}, err)
	case path == "/backup/history" && r.Method == http.MethodGet:
		writeJSON(w, 200, map[string]any{"ok": true, "items": s.listConfigHistory(20)})
	case path == "/backup/restore" && r.Method == http.MethodPost:
		payload, _ := readJSON(w, r)
		res := s.restoreBackup(trimmedPayloadString(payload, "path"))
		s.recordAudit(r, "backup-restore", res["ok"] == true, trimmedPayloadString(payload, "path"))
		writeJSON(w, 200, res)
	case path == "/warp" || strings.HasPrefix(path, "/warp/"):
		s.handleWarpAPI(w, r, strings.TrimPrefix(path, "/warp"))
	default:
		writeJSON(w, 404, map[string]any{"ok": false, "error": "Неизвестный API-маршрут"})
	}
}

func respond(w http.ResponseWriter, payload any, err error) {
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, payload)
}

func (s *serverState) authed(r *http.Request) bool {
	token := requestSessionToken(r)
	if strings.HasPrefix(token, "remember.") {
		return s.authedRememberToken(token)
	}
	return token != "" && s.hasSession(token)
}

func randomToken() string {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		panic("не удалось получить случайные данные")
	}
	return hex.EncodeToString(buf)
}

func signedRememberToken(password string, expiresAt time.Time) string {
	payload := fmt.Sprintf("%d.%s", expiresAt.Unix(), randomToken())
	encodedPayload := base64.RawURLEncoding.EncodeToString([]byte(payload))
	mac := hmac.New(sha256.New, []byte(password))
	mac.Write([]byte(encodedPayload))
	signature := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return "remember.v1." + encodedPayload + "." + signature
}

func validRememberToken(password string, token string, now time.Time) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 4 || parts[0] != "remember" || parts[1] != "v1" || parts[2] == "" || parts[3] == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(password))
	mac.Write([]byte(parts[2]))
	expected := mac.Sum(nil)
	got, err := base64.RawURLEncoding.DecodeString(parts[3])
	if err != nil || !hmac.Equal(got, expected) {
		return false
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	payloadParts := strings.SplitN(string(payloadBytes), ".", 2)
	if len(payloadParts) != 2 {
		return false
	}
	expiresUnix, err := strconv.ParseInt(payloadParts[0], 10, 64)
	if err != nil {
		return false
	}
	return now.Unix() <= expiresUnix
}

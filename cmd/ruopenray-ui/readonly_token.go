package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const readOnlyTokenPrefix = "rro_"

type readOnlyTokenRecord struct {
	Hash      string `json:"hash"`
	Prefix    string `json:"prefix"`
	CreatedAt string `json:"createdAt"`
}

func (s *serverState) readOnlyTokenPath() string {
	return filepath.Join(s.cfg.DataDir, "readonly-token.json")
}

func sha256Hex(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (s *serverState) loadReadOnlyTokenRecord() *readOnlyTokenRecord {
	s.readOnlyMu.RLock()
	if s.cfg.DataDir == "" {
		rec := s.readOnlyRecord
		s.readOnlyMu.RUnlock()
		return rec
	}
	path := s.readOnlyTokenPath()
	info, statErr := os.Stat(path)
	if s.readOnlyLoaded {
		if os.IsNotExist(statErr) && s.readOnlyRecord == nil {
			s.readOnlyMu.RUnlock()
			return nil
		}
		if statErr == nil && info.ModTime().Equal(s.readOnlyMod) {
			rec := s.readOnlyRecord
			s.readOnlyMu.RUnlock()
			return rec
		}
	}
	s.readOnlyMu.RUnlock()

	s.readOnlyMu.Lock()
	defer s.readOnlyMu.Unlock()
	info, statErr = os.Stat(path)
	if os.IsNotExist(statErr) {
		s.readOnlyRecord = nil
		s.readOnlyMod = time.Time{}
		s.readOnlyLoaded = true
		return nil
	}
	if statErr != nil {
		return nil
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var rec readOnlyTokenRecord
	if json.Unmarshal(body, &rec) != nil || len(rec.Hash) != 64 {
		return nil
	}
	s.readOnlyRecord = &rec
	s.readOnlyMod = info.ModTime()
	s.readOnlyLoaded = true
	return s.readOnlyRecord
}

func (s *serverState) validReadOnlyToken(token string) bool {
	if !strings.HasPrefix(token, readOnlyTokenPrefix) || len(token) < 24 {
		return false
	}
	rec := s.loadReadOnlyTokenRecord()
	if rec == nil || rec.Hash == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(sha256Hex(token)), []byte(rec.Hash)) == 1
}

func isReadOnlyAllowedRequest(method, path string) bool {
	if (path == "/mcp" || path == "/routing/explain") && method == http.MethodPost {
		return true
	}
	return method == http.MethodGet && isReadOnlyAllowedPath(path)
}

func isReadOnlyAllowedPath(path string) bool {
	switch path {
	case "/auth/check",
		"/status",
		"/metrics",
		"/health/history",
		"/domain-monitor",
		"/firewall/status",
		"/firewall/map",
		"/compat/status",
		"/amnezia/status",
		"/geo/status",
		"/storage/report":
		return true
	default:
		return false
	}
}

func (s *serverState) readOnlyTokenStatus() map[string]any {
	rec := s.loadReadOnlyTokenRecord()
	enabled := rec != nil && rec.Hash != ""
	res := map[string]any{
		"ok":          true,
		"enabled":     enabled,
		"metricsPath": "/api/metrics",
		"mcpPath":     "/api/mcp",
		"scope":       "read-only",
		"allowedEndpoints": []string{
			"/api/status",
			"/api/metrics",
			"/api/mcp",
			"/api/health/history",
			"/api/domain-monitor",
			"/api/firewall/status",
			"/api/firewall/map",
			"/api/compat/status",
			"/api/amnezia/status",
			"/api/geo/status",
			"/api/storage/report",
		},
	}
	if enabled {
		res["prefix"] = rec.Prefix
		res["createdAt"] = rec.CreatedAt
	}
	return res
}

func (s *serverState) mutateReadOnlyToken(payload map[string]any) map[string]any {
	action := strings.ToLower(trimmedPayloadString(payload, "action"))
	switch action {
	case "generate", "rotate", "create":
		buf := make([]byte, 24)
		if _, err := rand.Read(buf); err != nil {
			return map[string]any{"ok": false, "error": "Не удалось сгенерировать токен"}
		}
		plain := readOnlyTokenPrefix + hex.EncodeToString(buf)
		rec := &readOnlyTokenRecord{
			Hash:      sha256Hex(plain),
			Prefix:    plain[:12] + "...",
			CreatedAt: time.Now().UTC().Format(time.RFC3339),
		}
		s.readOnlyMu.Lock()
		if s.cfg.DataDir != "" {
			if err := os.MkdirAll(s.cfg.DataDir, 0o700); err != nil {
				s.readOnlyMu.Unlock()
				return map[string]any{"ok": false, "error": err.Error()}
			}
			body, _ := json.MarshalIndent(rec, "", "  ")
			if err := writeFileAtomic(s.readOnlyTokenPath(), body, 0o600); err != nil {
				s.readOnlyMu.Unlock()
				return map[string]any{"ok": false, "error": err.Error()}
			}
			if info, err := os.Stat(s.readOnlyTokenPath()); err == nil {
				s.readOnlyMod = info.ModTime()
			}
		}
		s.readOnlyRecord = rec
		s.readOnlyLoaded = true
		s.readOnlyMu.Unlock()
		status := s.readOnlyTokenStatus()
		status["token"] = plain
		status["stdout"] = "Read-only токен создан. Скопируйте его сейчас — повторно он показан не будет."
		return status
	case "revoke", "delete", "disable":
		s.readOnlyMu.Lock()
		if s.cfg.DataDir != "" {
			if err := os.Remove(s.readOnlyTokenPath()); err != nil && !os.IsNotExist(err) {
				s.readOnlyMu.Unlock()
				return map[string]any{"ok": false, "error": err.Error()}
			}
		}
		s.readOnlyRecord = nil
		s.readOnlyMod = time.Time{}
		s.readOnlyLoaded = true
		s.readOnlyMu.Unlock()
		status := s.readOnlyTokenStatus()
		status["stdout"] = "Read-only токен отозван."
		return status
	default:
		return map[string]any{"ok": false, "error": fmt.Sprintf("Неизвестное действие: %s", action)}
	}
}

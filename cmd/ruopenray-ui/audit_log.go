package main

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxAuditEntries = 200

type auditEntry struct {
	At      string `json:"at"`
	Action  string `json:"action"`
	OK      bool   `json:"ok"`
	ActorIP string `json:"actorIp"`
	Detail  string `json:"detail,omitempty"`
}

func clientIPFromRequest(r *http.Request) string {
	if r == nil {
		return "system"
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	if addr := strings.TrimSpace(r.RemoteAddr); addr != "" {
		return addr
	}
	return "unknown"
}

func (s *serverState) auditLogPath() string {
	if s.cfg.DataDir == "" {
		return ""
	}
	return filepath.Join(s.cfg.DataDir, "audit-log.json")
}

func (s *serverState) readAuditEntriesLocked() []auditEntry {
	path := s.auditLogPath()
	if path == "" {
		return append([]auditEntry(nil), s.auditMemory...)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var entries []auditEntry
	if json.Unmarshal(body, &entries) != nil {
		return nil
	}
	return entries
}

func (s *serverState) recordAudit(r *http.Request, action string, ok bool, detail string) {
	if strings.TrimSpace(action) == "" {
		return
	}
	detail = strings.TrimSpace(detail)
	if runes := []rune(detail); len(runes) > 220 {
		detail = string(runes[:220])
	}
	entry := auditEntry{
		At:      time.Now().UTC().Format(time.RFC3339),
		Action:  action,
		OK:      ok,
		ActorIP: clientIPFromRequest(r),
		Detail:  detail,
	}
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	entries := s.readAuditEntriesLocked()
	next := make([]auditEntry, 0, minInt(len(entries)+1, maxAuditEntries))
	next = append(next, entry)
	for _, item := range entries {
		if len(next) >= maxAuditEntries {
			break
		}
		next = append(next, item)
	}
	path := s.auditLogPath()
	if path == "" {
		s.auditMemory = next
		return
	}
	if os.MkdirAll(s.cfg.DataDir, 0o700) != nil {
		return
	}
	if body, err := json.MarshalIndent(next, "", "  "); err == nil {
		_ = writeFileAtomic(path, body, 0o600)
	}
}

func (s *serverState) readAuditLog() []auditEntry {
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	entries := s.readAuditEntriesLocked()
	if entries == nil {
		return []auditEntry{}
	}
	return entries
}

func (s *serverState) auditLogPayload(limit int) map[string]any {
	if limit <= 0 || limit > maxAuditEntries {
		limit = 100
	}
	entries := s.readAuditLog()
	if len(entries) > limit {
		entries = entries[:limit]
	}
	return map[string]any{
		"ok":      true,
		"entries": entries,
		"total":   len(entries),
	}
}

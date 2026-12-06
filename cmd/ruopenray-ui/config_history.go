package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type configHistoryItem struct {
	Name            string `json:"name"`
	Path            string `json:"path"`
	Size            int64  `json:"size"`
	ModifiedAt      string `json:"modifiedAt"`
	Reason          string `json:"reason"`
	RulesCount      int    `json:"rulesCount"`
	OutboundsCount  int    `json:"outboundsCount"`
	BalancersCount  int    `json:"balancersCount"`
	ValidJSON       bool   `json:"validJson"`
	ValidationState string `json:"validationState"` // "valid", "invalid", "unchecked"
}

func describeConfigBackupReason(filename string) string {
	lower := strings.ToLower(filename)
	switch {
	case strings.Contains(lower, "before-restore"):
		return "Перед откатом"
	case strings.Contains(lower, "before-portable"):
		return "Перед импортом бэкапа"
	case strings.Contains(lower, "profile"):
		return "Переключение профиля"
	case strings.Contains(lower, "subscription"):
		return "Обновление подписки"
	case strings.Contains(lower, "before-apply") || strings.Contains(lower, "config-"):
		return "Перед применением"
	default:
		return "Снимок конфигурации"
	}
}

func (s *serverState) listConfigHistory(limit int) []configHistoryItem {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	entries, err := os.ReadDir(s.cfg.BackupDir)
	if err != nil {
		return []configHistoryItem{}
	}
	cleanDir, _ := filepath.Abs(s.cfg.BackupDir)
	realDir, errReal := filepath.EvalSymlinks(cleanDir)
	if errReal != nil {
		realDir = cleanDir
	}
	type rawEntry struct {
		name    string
		path    string
		size    int64
		modTime time.Time
	}
	raw := make([]rawEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".json") {
			continue
		}
		full := filepath.Join(s.cfg.BackupDir, entry.Name())
		if resolved, err := filepath.EvalSymlinks(full); err == nil {
			if !strings.HasPrefix(resolved, realDir+string(os.PathSeparator)) {
				continue
			}
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		raw = append(raw, rawEntry{
			name:    entry.Name(),
			path:    full,
			size:    info.Size(),
			modTime: info.ModTime(),
		})
	}
	sort.Slice(raw, func(i, j int) bool {
		if !raw[i].modTime.Equal(raw[j].modTime) {
			return raw[i].modTime.After(raw[j].modTime)
		}
		return raw[i].name > raw[j].name
	})
	if len(raw) > limit {
		raw = raw[:limit]
	}
	items := make([]configHistoryItem, 0, len(raw))
	for _, item := range raw {
		rec := configHistoryItem{
			Name:       item.name,
			Path:       item.path,
			Size:       item.size,
			ModifiedAt: item.modTime.UTC().Format(time.RFC3339),
			Reason:     describeConfigBackupReason(item.name),
		}
		if item.size > 2*1024*1024 {
			rec.ValidationState = "unchecked"
		} else if body, err := os.ReadFile(item.path); err == nil {
			var parsed map[string]any
			if json.Unmarshal(body, &parsed) == nil && parsed != nil {
				rec.ValidJSON = true
				rec.ValidationState = "valid"
				if outbounds, ok := parsed["outbounds"].([]any); ok {
					rec.OutboundsCount = len(outbounds)
				}
				if routing, ok := parsed["routing"].(map[string]any); ok {
					if rules, ok := routing["rules"].([]any); ok {
						rec.RulesCount = len(rules)
					}
					if balancers, ok := routing["balancers"].([]any); ok {
						rec.BalancersCount = len(balancers)
					}
				}
			} else {
				rec.ValidationState = "invalid"
			}
		} else {
			rec.ValidationState = "invalid"
		}
		items = append(items, rec)
	}
	return items
}

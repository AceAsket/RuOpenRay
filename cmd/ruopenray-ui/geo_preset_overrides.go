package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/AceAsket/RuOpenRay/internal/geodata"
)

func (s *serverState) geoPresetOverridesPath() string {
	return filepath.Join(s.cfg.DataDir, "geo-preset-overrides.json")
}

func (s *serverState) geoPresetOverrides() map[string]map[string]any {
	body, err := os.ReadFile(s.geoPresetOverridesPath())
	if err != nil {
		return map[string]map[string]any{}
	}
	var raw map[string]map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		log.Print("geo_preset_overrides: invalid JSON data")
		return map[string]map[string]any{}
	}
	return normalizeGeoPresetOverrides(raw)
}

func normalizeGeoPresetOverrides(raw map[string]map[string]any) map[string]map[string]any {
	known := map[string]bool{}
	for _, preset := range geoPresets() {
		known[fmt.Sprint(preset["id"])] = true
	}
	overrides := map[string]map[string]any{}
	for id, item := range raw {
		cleanID := strings.TrimSpace(id)
		if cleanID == "" || !known[cleanID] {
			continue
		}
		next := map[string]any{}
		for _, key := range []string{"name", "purpose", "detail", "compat", "mode", "geoipUrl", "geositeUrl", "url", "target", "ruleHint"} {
			value := trimmedPayloadString(item, key)
			if value == "" {
				continue
			}
			if key == "target" {
				if strings.ContainsAny(value, `/\`) || strings.Contains(value, "..") || !strings.HasSuffix(strings.ToLower(value), ".dat") {
					continue
				}
				value = geodata.CleanTarget(value)
				if value == "" {
					continue
				}
			}
			if key == "mode" {
				switch value {
				case "base", "separate", "extra-geosite", "extra-geoip", "geoip-only":
				default:
					continue
				}
			}
			if strings.HasSuffix(key, "Url") || key == "url" {
				if _, err := validateExternalURL(value, geoRequireHTTPS(value)); err != nil {
					continue
				}
			}
			next[key] = value
		}
		if enabled, ok := item["enabled"].(bool); ok {
			next["enabled"] = enabled
		}
		if len(next) > 0 {
			overrides[cleanID] = next
		}
	}
	return overrides
}

func (s *serverState) saveGeoPresetOverrides(payload map[string]any) map[string]any {
	values, ok := payload["overrides"].(map[string]any)
	if !ok {
		return map[string]any{"ok": false, "stderr": "overrides должен быть объектом", "overrides": s.geoPresetOverrides()}
	}
	raw := map[string]map[string]any{}
	for id, value := range values {
		if item, ok := value.(map[string]any); ok {
			for _, key := range []string{"url", "geoipUrl", "geositeUrl"} {
				if v := trimmedPayloadString(item, key); v != "" {
					if _, err := validateExternalURL(v, geoRequireHTTPS(v)); err != nil {
						return map[string]any{"ok": false, "stderr": err.Error()}
					}
				}
			}
			raw[id] = item
		}
	}
	overrides := normalizeGeoPresetOverrides(raw)
	body, _ := json.MarshalIndent(overrides, "", "  ")
	if err := os.MkdirAll(s.cfg.DataDir, 0o755); err != nil {
		return map[string]any{"ok": false, "stderr": err.Error(), "overrides": s.geoPresetOverrides()}
	}
	if err := writeFileAtomic(s.geoPresetOverridesPath(), body, 0o600); err != nil {
		return map[string]any{"ok": false, "stderr": err.Error(), "overrides": s.geoPresetOverrides()}
	}
	return map[string]any{"ok": true, "overrides": overrides, "status": s.geoStatus(), "stdout": "Переопределения geo-источников сохранены"}
}

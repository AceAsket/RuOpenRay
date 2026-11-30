package geodata

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var safeDatFileNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}\.dat$`)

func CleanSourceID(value string) string {
	clean := strings.ToLower(strings.TrimSpace(value))
	clean = regexp.MustCompile(`[^a-z0-9_-]+`).ReplaceAllString(clean, "-")
	clean = strings.Trim(clean, "-_")
	if clean == "" {
		clean = fmt.Sprintf("source-%d", time.Now().Unix())
	}
	if !strings.HasPrefix(clean, "custom-") {
		clean = "custom-" + clean
	}
	return clean
}

func CleanTarget(value string) string {
	raw := strings.TrimSpace(value)
	if raw == "" || raw == "<nil>" {
		return ""
	}
	name := strings.ReplaceAll(raw, "\\", "/")
	name = filepath.Base(name)
	if name == "." || name == "/" || name == "" || name == "<nil>" {
		return ""
	}
	if !strings.HasSuffix(strings.ToLower(name), ".dat") {
		name += ".dat"
	}
	if !safeDatFileNamePattern.MatchString(name) || strings.Contains(name, "..") {
		return ""
	}
	return name
}

func CleanFileName(value string) string {
	raw := strings.TrimSpace(value)
	if raw == "" || raw == "<nil>" {
		return ""
	}
	name := strings.ReplaceAll(raw, "\\", "/")
	name = filepath.Base(name)
	if name == "." || name == "/" || name == "" || !strings.HasSuffix(strings.ToLower(name), ".dat") {
		return ""
	}
	if !safeDatFileNamePattern.MatchString(name) || strings.Contains(name, "..") {
		return ""
	}
	return name
}

func cleanField(raw map[string]any, key string) string {
	value, ok := raw[key]
	if !ok || value == nil {
		return ""
	}
	clean := strings.TrimSpace(fmt.Sprint(value))
	if clean == "<nil>" {
		return ""
	}
	return clean
}

func NormalizeSource(raw map[string]any, index int) map[string]any {
	name := cleanField(raw, "name")
	if name == "" {
		name = fmt.Sprintf("Custom source %d", index+1)
	}
	kind := strings.ToLower(cleanField(raw, "kind"))
	if kind != "extra" && kind != "separate" {
		kind = "base"
	}
	id := CleanSourceID(firstNonEmpty(cleanField(raw, "id"), name))
	source := map[string]any{
		"id":             id,
		"name":           name,
		"kind":           kind,
		"enabled":        boolPayload(raw, "enabled", true),
		"estimatedBytes": 24 * 1024 * 1024,
	}
	if kind == "extra" {
		source["target"] = CleanTarget(cleanField(raw, "target"))
		source["url"] = cleanField(raw, "url")
		source["estimatedBytes"] = 512 * 1024
		return source
	}
	if kind == "separate" {
		source["target"] = CleanTarget(cleanField(raw, "target"))
	}
	source["geoipUrl"] = cleanField(raw, "geoipUrl")
	source["geositeUrl"] = cleanField(raw, "geositeUrl")
	return source
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		clean := strings.TrimSpace(value)
		if clean != "" && clean != "<nil>" {
			return clean
		}
	}
	return ""
}

func boolPayload(payload map[string]any, key string, fallback bool) bool {
	value, ok := payload[key]
	if !ok {
		return fallback
	}
	if boolValue, ok := value.(bool); ok {
		return boolValue
	}
	clean := strings.ToLower(strings.TrimSpace(fmt.Sprint(value)))
	if clean == "" || clean == "<nil>" {
		return fallback
	}
	return clean == "1" || clean == "true" || clean == "yes" || clean == "on"
}

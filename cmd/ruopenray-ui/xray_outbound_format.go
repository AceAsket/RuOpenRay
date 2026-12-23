package main

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"reflect"
	"slices"
	"strings"
)

func flatCoreVersion(output string) bool {
	fields := strings.Fields(output)
	if len(fields) < 2 || !strings.EqualFold(fields[0], "xray") {
		return false
	}
	n, ok := compareReleaseVersions(fields[1], "26.12.22")
	return ok && n >= 0
}

// Xray 26.12.22 removed the nested outbound form. Never pick the first
// endpoint/account silently, or overwrite fields from a mixed-format import.
func flatServerSettings(settings map[string]any, key string) (map[string]any, error) {
	endpoints := anySlice(settings[key])
	if len(endpoints) != 1 || len(mapValue(endpoints[0])) == 0 {
		return nil, fmt.Errorf("ожидался один сервер в %s", key)
	}
	server := mapValue(endpoints[0])
	users, hasUsers := server["users"].([]any)
	if (key == "vnext" && len(users) != 1) || (server["users"] != nil && !hasUsers) || len(users) > 1 || (len(users) == 1 && len(mapValue(users[0])) == 0) {
		return nil, fmt.Errorf("проверьте список users, нужен один пользователь")
	}
	flat := maps.Clone(settings)
	delete(flat, key)
	merge := func(fields map[string]any) error {
		for k, v := range fields {
			if k == "users" || k == key {
				return fmt.Errorf("вложенные настройки %s неоднозначны", key)
			}
			if old, ok := flat[k]; ok && !reflect.DeepEqual(old, v) {
				return fmt.Errorf("конфликт полей %q", k)
			}
			flat[k] = v
		}
		return nil
	}
	endpoint := maps.Clone(server)
	delete(endpoint, "users")
	if err := merge(endpoint); err != nil {
		return nil, err
	}
	if len(users) == 1 {
		if err := merge(mapValue(users[0])); err != nil {
			return nil, err
		}
	}
	return flat, nil
}

// Copy on write: callers may share outbound objects with a draft, health
// checks or other probes. Commit the new list only after every entry succeeds.
func flattenOutbounds(cfg map[string]any) (int, error) {
	outs := anySlice(cfg["outbounds"])
	var updated []any
	count := 0
	for i, item := range outs {
		out := mapValue(item)
		protocol, _ := out["protocol"].(string)
		key := "servers"
		switch strings.ToLower(protocol) {
		case "vless", "vmess":
			key = "vnext"
		case "trojan", "shadowsocks", "http", "socks":
		default:
			continue
		}
		settings := mapValue(out["settings"])
		if _, ok := settings[key]; !ok {
			continue
		}
		flat, err := flatServerSettings(settings, key)
		if err != nil {
			return 0, fmt.Errorf("выход №%d (%v): %w", i+1, out["tag"], err)
		}
		if updated == nil {
			updated = slices.Clone(outs)
		}
		next := maps.Clone(out)
		next["settings"] = flat
		updated[i] = next
		count++
	}
	if count > 0 {
		cfg["outbounds"] = updated
	}
	return count, nil
}

func (s *serverState) needsCoreMigration(cfg map[string]any) bool {
	for _, item := range anySlice(cfg["outbounds"]) {
		settings := mapValue(mapValue(item)["settings"])
		if settings["vnext"] == nil && settings["servers"] == nil {
			continue
		}
		return flatCoreVersion(fmt.Sprint(s.cachedXrayVersion()["stdout"]))
	}
	return false
}

func (s *serverState) prepareCoreConfig(cfg map[string]any) error {
	if !s.needsCoreMigration(cfg) {
		return nil
	}
	_, err := flattenOutbounds(cfg)
	return err
}

func (s *serverState) encodeProbeConfig(w io.Writer, cfg map[string]any) error {
	if err := s.prepareCoreConfig(cfg); err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(cfg)
}

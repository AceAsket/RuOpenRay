package main

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

type coreFormat int

const (
	coreUnknown coreFormat = iota
	coreOlder
	coreLegacy
	coreModern
)

func formatForCore(output string) coreFormat {
	fields := strings.Fields(output)
	if len(fields) < 2 || !strings.EqualFold(fields[0], "xray") {
		return coreUnknown
	}
	if flatCoreVersion(output) {
		return coreModern
	}
	n, ok := compareReleaseVersions(fields[1], "26.11.9")
	if !ok {
		return coreUnknown
	}
	if n >= 0 {
		return coreLegacy
	}
	return coreOlder
}

func (s *serverState) installedCoreFormat() coreFormat {
	return formatForCore(stringValue(s.cachedXrayVersion()["stdout"]))
}

type coreChange struct {
	Index   int    `json:"index"`
	Tag     string `json:"tag"`
	Message string `json:"message"`
}

func convertCoreConfig(cfg map[string]any, level coreFormat) ([]coreChange, error) {
	if level == coreUnknown {
		for _, v := range anySlice(cfg["outbounds"]) {
			out := mapValue(v)
			if mapValue(out["settings"])["firewall"] != nil {
				return nil, fmt.Errorf("не удалось определить версию Xray для проверки firewall")
			}
		}
		return nil, nil
	}
	if level != coreModern {
		for i, v := range anySlice(mapValue(cfg["dns"])["servers"]) {
			address := stringValue(v)
			if address == "" {
				address = stringValue(mapValue(v)["address"])
			}
			if a := strings.ToLower(strings.TrimSpace(address)); strings.HasPrefix(a, "udp+local://") || strings.HasPrefix(a, "udp://") {
				return nil, fmt.Errorf("DNS №%d требует Xray 26.12.22. Выберите совместимый адрес перед сменой ядра", i+1)
			}
		}
	}
	original := anySlice(cfg["outbounds"])
	outs := original
	var removed map[int]bool
	if level == coreModern {
		tmp := maps.Clone(cfg)
		if _, err := flattenOutbounds(tmp); err != nil {
			return nil, err
		}
		outs = slices.Clone(anySlice(tmp["outbounds"]))
		var err error
		if removed, err = inlineFragments(cfg, outs); err != nil {
			return nil, err
		}
	}
	var changes []coreChange
	result := make([]any, 0, len(outs))
	for i, v := range outs {
		prev, ok := original[i].(map[string]any)
		if !ok {
			result = append(result, v)
			continue
		}
		tag := stringValue(prev["tag"])
		if removed[i] {
			changes = append(changes, coreChange{i, tag, "Удалить свободный служебный выход фрагментации"})
			continue
		}
		out := maps.Clone(mapValue(v))
		if err := convertCoreOutbound(out, level); err != nil {
			return nil, fmt.Errorf("выход №%d (%s): %w", i+1, tag, err)
		}
		if !reflect.DeepEqual(prev, out) {
			var fields []string
			before, after := mapValue(prev["settings"]), mapValue(out["settings"])
			if before["vnext"] != nil || before["servers"] != nil {
				fields = append(fields, "формат подключения")
			}
			if !reflect.DeepEqual(prev["mux"], out["mux"]) || !reflect.DeepEqual(before["multiplex"], after["multiplex"]) {
				fields = append(fields, "Multiplex")
			}
			if prev["protocol"] != out["protocol"] || !reflect.DeepEqual(before["firewall"], after["firewall"]) {
				fields = append(fields, "правила блокировки")
			}
			if before["fragment"] != nil || fragmentDialerProxy(prev) != fragmentDialerProxy(out) {
				fields = append(fields, "фрагментация TCP")
			}
			if before["domainStrategy"] != nil || before["targetStrategy"] != nil || prev["targetStrategy"] != nil {
				fields = append(fields, "разрешение доменов")
			}
			changes = append(changes, coreChange{i, tag, "Обновить настройки для установленного Xray — " + strings.Join(fields, ", ")})
			result = append(result, out)
		} else {
			result = append(result, original[i])
		}
	}
	if len(changes) > 0 {
		cfg["outbounds"] = result
	}
	return changes, nil
}

func convertCoreOutbound(out map[string]any, level coreFormat) error {
	modern := level == coreModern
	protocol := strings.ToLower(strings.TrimSpace(stringValue(out["protocol"])))
	for _, name := range []string{"settings", "streamSettings"} {
		if _, ok := out[name].(map[string]any); !ok && out[name] != nil {
			return fmt.Errorf("ожидался объект %s", name)
		}
	}
	stream := mapValue(out["streamSettings"])
	for _, name := range []string{"sockopt", "finalmask"} {
		if _, ok := stream[name].(map[string]any); !ok && stream[name] != nil {
			return fmt.Errorf("ожидался объект %s", name)
		}
	}
	settings := maps.Clone(mapValue(out["settings"]))
	if err := migrateMultiplex(out, settings, modern); err != nil {
		return err
	}
	switch protocol {
	case "blackhole", "block":
		if modern {
			if err := migrateBlackhole(out, settings); err != nil {
				return err
			}
		}
	case "freedom", "direct":
		if err := migrateFirewall(out, settings, level); err != nil {
			return err
		}
		if modern {
			if err := migrateFreedomStrategy(out, settings); err != nil {
				return err
			}
			if settings["fragment"] != nil {
				if fragmentDialerProxy(out) != "" {
					return fmt.Errorf("проверьте цепочку fragment с dialerProxy")
				}
				if err := installFragment(out, mapValue(settings["fragment"]), false); err != nil {
					return err
				}
				delete(settings, "fragment")
			}
		}
	}
	if len(settings) != 0 || len(mapValue(out["settings"])) > 0 {
		out["settings"] = settings
	}
	return nil
}

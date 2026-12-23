package main

import (
	"fmt"
	"maps"
	"reflect"
	"strings"
)

func onlyCoreKeys(obj map[string]any, keys ...string) bool {
	for k := range obj {
		found := false
		for _, key := range keys {
			if k == key {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// Match BlackholeConfig.Build exactly. A default delay/log level is different
// from the immediate, silent block used by the legacy outbound.
func migrateBlackhole(out, settings map[string]any) error {
	if !onlyCoreKeys(settings, "response") || len(mapValue(out["streamSettings"])) > 0 || out["proxySettings"] != nil {
		return fmt.Errorf("нестандартный blackhole: проверьте настройки транспорта перед переносом")
	}
	rule := map[string]any{"action": "block", "delay": 0, "logLevel": "none"}
	if response := settings["response"]; response != nil {
		rule["reply"] = response
	}
	out["protocol"] = "freedom"
	delete(settings, "response")
	settings["firewall"] = []any{rule}
	return nil
}

func restoreBlackhole(out, settings map[string]any, rules []any) bool {
	if len(rules) != 1 || len(settings) != 1 || len(mapValue(out["streamSettings"])) > 0 || out["proxySettings"] != nil {
		return false
	}
	r := mapValue(rules[0])
	if r["action"] != "block" || !onlyCoreKeys(r, "action", "delay", "logLevel", "reply") || fmt.Sprint(r["delay"]) != "0" || r["logLevel"] != "none" {
		return false
	}
	delete(settings, "firewall")
	out["protocol"] = "blackhole"
	if r["reply"] != nil {
		settings["response"] = r["reply"]
	}
	return true
}

func migrateFirewall(out, settings map[string]any, level coreFormat) error {
	if settings["firewall"] != nil && settings["finalRules"] != nil {
		return fmt.Errorf("одновременно заданы firewall и finalRules: оставьте один проверенный список")
	}
	from, to := "firewall", "finalRules"
	if level == coreModern {
		from, to = to, from
	}
	source := from
	if settings[source] == nil {
		source = to
	}
	if settings[source] == nil {
		return nil
	}
	rules, ok := settings[source].([]any)
	if !ok {
		return fmt.Errorf("%s должен быть массивом", source)
	}
	if len(rules) > 0 && (fragmentDialerProxy(out) != "" || out["proxySettings"] != nil) {
		return fmt.Errorf("firewall не действует на промежуточном выходе с dialerProxy или proxySettings. Перенесите правила на конечный выход")
	}
	if level != coreModern && source == "firewall" && restoreBlackhole(out, settings, rules) {
		return nil
	}
	if level == coreOlder && source == "firewall" && len(rules) == 0 {
		delete(settings, source)
		return nil
	}
	if level == coreOlder && source == "firewall" && len(rules) > 0 {
		return fmt.Errorf("для переноса firewall требуется проверенная поддержка finalRules (Xray 26.11.9)")
	}
	if level != coreModern && source == "finalRules" {
		return nil
	}
	updated := make([]any, len(rules))
	for i, value := range rules {
		rule, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("правило %s №%d должно быть объектом", source, i+1)
		}
		if level != coreModern && rule["reply"] != nil {
			return fmt.Errorf("старое ядро не поддерживает reply в правиле №%d", i+1)
		}
		if rule["blockDelay"] != nil {
			if rule["delay"] != nil && !reflect.DeepEqual(rule["delay"], rule["blockDelay"]) {
				return fmt.Errorf("разные delay и blockDelay в правиле №%d", i+1)
			}
			rule = maps.Clone(rule)
			rule["delay"] = rule["blockDelay"]
			delete(rule, "blockDelay")
		}
		updated[i] = rule
	}
	delete(settings, source)
	settings[to] = updated
	return nil
}

func migrateFreedomStrategy(out, settings map[string]any) error {
	var value string
	stream := maps.Clone(mapValue(out["streamSettings"]))
	sock := maps.Clone(mapValue(stream["sockopt"]))
	for _, field := range []struct {
		obj map[string]any
		key string
	}{{out, "targetStrategy"}, {settings, "targetStrategy"}, {settings, "domainStrategy"}} {
		raw := field.obj[field.key]
		if raw == nil {
			continue
		}
		strategy, ok := raw.(string)
		if !ok {
			return fmt.Errorf("неверный тип %s", field.key)
		}
		if strategy != "" && !strings.EqualFold(strategy, "AsIs") {
			if (value != "" && !strings.EqualFold(strategy, value)) || (stringValue(sock["domainStrategy"]) != "" && !strings.EqualFold(stringValue(sock["domainStrategy"]), "AsIs") && !strings.EqualFold(strategy, stringValue(sock["domainStrategy"]))) {
				return fmt.Errorf("разные стратегии разрешения домена в freedom и sockopt")
			}
			value = strategy
		}
		delete(field.obj, field.key)
	}
	if value != "" {
		sock["domainStrategy"] = value
		stream["sockopt"] = sock
		out["streamSettings"] = stream
	}
	return nil
}

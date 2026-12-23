package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func (s *serverState) validateConfig(cfg map[string]any) map[string]any {
	if cfg == nil {
		var err error
		cfg, err = s.readActiveConfig()
		if err != nil {
			return map[string]any{"ok": false, "stderr": err.Error()}
		}
	}
	normalizeCatchAllRoutingRules(cfg)
	normalizeSniffingDomainExclusions(cfg)
	ensureFragmentOutboundsInConfig(cfg)
	if runtime.GOOS == "windows" {
		return map[string]any{"ok": true, "stdout": "dev-mode: JSON корректен; бинарник xray на Windows не проверялся"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.testXrayConfig(ctx, cfg)
}

func (s *serverState) testXrayConfig(ctx context.Context, cfg map[string]any) map[string]any {
	if err := ctx.Err(); err != nil {
		return map[string]any{"ok": false, "stderr": err.Error()}
	}
	cfg = maps.Clone(cfg)
	changes, err := convertCoreConfig(cfg, s.installedCoreFormat())
	if err != nil {
		return map[string]any{"ok": false, "stderr": err.Error()}
	}
	body, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return map[string]any{"ok": false, "stderr": err.Error()}
	}
	file, err := os.CreateTemp(s.cfg.DataDir, ".test-*.json")
	if err != nil {
		return map[string]any{"ok": false, "stderr": err.Error()}
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(body); err != nil {
		_ = file.Close()
		return map[string]any{"ok": false, "stderr": err.Error()}
	}
	if err := file.Close(); err != nil {
		return map[string]any{"ok": false, "stderr": err.Error()}
	}
	result := s.runXrayContext(ctx, "run", "-test", "-config", file.Name())
	if len(changes) > 0 {
		result["coreChanges"] = changes
	}
	return result
}

func (s *serverState) validateConfigWithGeoAudit(cfg map[string]any) map[string]any {
	result := s.validateConfig(cfg)
	if cfg == nil {
		var err error
		cfg, err = s.readActiveConfig()
		if err != nil {
			return result
		}
	}
	s.attachXrayOutboundErrors(cfg, result)
	analysis := s.analyzeConfig(cfg)
	result["analysis"] = analysis
	if errors := stringSlice(analysis["errors"]); len(errors) > 0 {
		result["ok"] = false
		if strings.TrimSpace(fmt.Sprint(result["message"])) == "" || fmt.Sprint(result["message"]) == "<nil>" {
			result["message"] = "RuOpenRay нашел ошибки в маршрутизации. Исправьте их перед применением."
		}
	}
	auditResult := s.checkGeoAuditInternal(cfg, "draft", result["ok"] == true && runtime.GOOS != "windows")
	if audit, ok := auditResult["audit"].(map[string]any); ok {
		result["geoAudit"] = audit
	}
	if status, ok := auditResult["status"].(map[string]any); ok {
		result["geoStatus"] = status
	}
	if stdout := strings.TrimSpace(fmt.Sprint(auditResult["stdout"])); stdout != "" && stdout != "<nil>" {
		result["geoAuditStdout"] = stdout
	}
	if auditResult["ok"] == false {
		result["ok"] = false
		if strings.TrimSpace(fmt.Sprint(result["message"])) == "" || fmt.Sprint(result["message"]) == "<nil>" {
			result["message"] = "Geo Doctor нашел проблемы в geo-ссылках конфигурации."
		}
	}
	return result
}

func (s *serverState) analyzeConfig(cfg map[string]any) map[string]any {
	if cfg == nil {
		var err error
		cfg, err = s.readActiveConfig()
		if err != nil {
			return map[string]any{"ok": false, "errors": []string{err.Error()}}
		}
	}
	outbounds := map[string]map[string]any{}
	outboundList := []map[string]any{}
	for _, item := range asArray(cfg["outbounds"]) {
		if outbound, ok := item.(map[string]any); ok {
			outboundList = append(outboundList, outbound)
			tag := strings.TrimSpace(fmt.Sprint(outbound["tag"]))
			if tag != "" && tag != "<nil>" {
				outbounds[tag] = outbound
			}
		}
	}
	hasTransparentInbound := false
	hasDNSInbound := false
	hasPlainLocalInbound := false
	for _, item := range asArray(cfg["inbounds"]) {
		inbound, ok := item.(map[string]any)
		if !ok {
			continue
		}
		tag := strings.TrimSpace(fmt.Sprint(inbound["tag"]))
		protocol := strings.TrimSpace(fmt.Sprint(inbound["protocol"]))
		if tag == "ruopenray_dns_in" {
			hasDNSInbound = true
			continue
		}
		if protocol == "socks" || protocol == "http" {
			hasPlainLocalInbound = true
		}
		settings, _ := inbound["settings"].(map[string]any)
		streamSettings, _ := inbound["streamSettings"].(map[string]any)
		sockopt, _ := streamSettings["sockopt"].(map[string]any)
		tproxyMode := strings.TrimSpace(fmt.Sprint(sockopt["tproxy"]))
		if protocol == "dokodemo-door" && (strings.Contains(tag, "transparent") || settings["followRedirect"] == true || tproxyMode == "tproxy" || tproxyMode == "redirect") {
			hasTransparentInbound = true
		}
	}
	apiTags := map[string]bool{}
	if api, ok := cfg["api"].(map[string]any); ok {
		if tag := strings.TrimSpace(fmt.Sprint(api["tag"])); tag != "" && tag != "<nil>" {
			apiTags[tag] = true
		}
	}
	warnings := []string{}
	errors := []string{}
	info := []string{}
	counts := map[string]int{"proxy": 0, "direct": 0, "block": 0, "other": 0, "total": 0}
	if !hasTransparentInbound && (hasDNSInbound || hasPlainLocalInbound) {
		warnings = append(warnings, "Нет входящего потока перехвата: LAN-трафик через nftables/TPROXY не попадет в Xray. Подготовьте transparent_ipv4 в разделе Перехват или через мастер настройки.")
	}
	if hasDNSInbound && !hasTransparentInbound {
		warnings = append(warnings, "DNS-вход ruopenray_dns_in есть, но он обрабатывает только DNS с dnsmasq. Для сайтов и приложений LAN-клиентов нужен отдельный входящий поток перехвата.")
	}
	if hasDNSInbound && runtime.GOOS != "windows" {
		host, port, _ := xrayDNSInboundEndpoint(cfg)
		owner := dnsInboundPortOwner(host, port)
		if owner != "" && !strings.Contains(owner, "/xray") {
			warnings = append(warnings, fmt.Sprintf("DNS-вход ruopenray_dns_in не сможет стартовать: порт %s:%d уже занят процессом %s. Подготовьте DNS-вход заново, RuOpenRay выберет свободный порт.", host, port, owner))
		}
	}
	geoipPath := filepath.Join(s.cfg.GeoDir, "geoip.dat")
	geositePath := filepath.Join(s.cfg.GeoDir, "geosite.dat")
	routing, _ := cfg["routing"].(map[string]any)
	balancers := map[string]bool{}
	rawBalancers := asArray(routing["balancers"])
	observatory, _ := cfg["observatory"].(map[string]any)
	observatorySelectors := map[string]bool{}
	for _, item := range asArray(observatory["subjectSelector"]) {
		selector := strings.TrimSpace(fmt.Sprint(item))
		if selector != "" && selector != "<nil>" {
			observatorySelectors[selector] = true
		}
	}
	burstObservatory, _ := cfg["burstObservatory"].(map[string]any)
	burstObservatorySelectors := map[string]bool{}
	for _, item := range asArray(burstObservatory["subjectSelector"]) {
		selector := strings.TrimSpace(fmt.Sprint(item))
		if selector != "" && selector != "<nil>" {
			burstObservatorySelectors[selector] = true
		}
	}
	if observatory != nil && burstObservatory != nil {
		warnings = append(warnings, "Одновременно заданы observatory и burstObservatory. Xray использует один источник наблюдения; выберите общий способ проверки в настройках группы серверов.")
	}
	hasTransparentCatchAll := false
	for index, item := range rawBalancers {
		if balancer, ok := item.(map[string]any); ok {
			tag := strings.TrimSpace(fmt.Sprint(balancer["tag"]))
			if tag != "" && tag != "<nil>" {
				balancers[tag] = true
			}
			strategy := "random"
			if strategyMap, ok := balancer["strategy"].(map[string]any); ok {
				strategy = strings.TrimSpace(fmt.Sprint(strategyMap["type"]))
			}
			fallback := strings.TrimSpace(fmt.Sprint(balancer["fallbackTag"]))
			if fallback == "<nil>" {
				fallback = ""
			}
			if fallback != "" {
				if _, exists := outbounds[fallback]; !exists {
					errors = append(errors, fmt.Sprintf("Балансировщик %d: резервный выход %q не найден", index+1, fallback))
				}
			}
			if strategy == "leastPing" || strategy == "leastLoad" || fallback != "" {
				requiredSelectors := observatorySelectors
				if observatory == nil {
					requiredSelectors = burstObservatorySelectors
				}
				matched, covered := 0, 0
				for outboundTag := range outbounds {
					selected := false
					for _, raw := range asArray(balancer["selector"]) {
						prefix, ok := raw.(string)
						if ok && prefix != "" && strings.HasPrefix(outboundTag, prefix) {
							selected = true
						}
					}
					if !selected {
						continue
					}
					matched++
					for prefix := range requiredSelectors {
						if strings.HasPrefix(outboundTag, prefix) {
							covered++
							break
						}
					}
				}
				if matched == 0 || covered != matched {
					warnings = append(warnings, fmt.Sprintf("Балансировщик %d: режим %s требует наблюдения Xray для всех участников; проверяются %d из %d", index+1, strategy, covered, matched))
				}
				if fallback == "" {
					warnings = append(warnings, fmt.Sprintf("Балансировщик %d: резервный выход не задан; при отказе всех участников Xray может выбрать выход по умолчанию", index+1))
				}
			}
		}
	}
	for index, item := range asArray(routing["rules"]) {
		rule, ok := item.(map[string]any)
		if !ok {
			continue
		}
		counts["total"]++
		tag := strings.TrimSpace(fmt.Sprint(rule["outboundTag"]))
		if tag == "<nil>" {
			tag = ""
		}
		balancerTag := strings.TrimSpace(fmt.Sprint(rule["balancerTag"]))
		if balancerTag == "<nil>" {
			balancerTag = ""
		}
		if tag != "" && balancerTag != "" {
			warnings = append(warnings, fmt.Sprintf("Правило %d: одновременно заданы outboundTag и balancerTag; Xray использует outboundTag %q, balancerTag %q игнорируется", index+1, tag, balancerTag))
			balancerTag = ""
		}
		if tag == "" && balancerTag == "" {
			warnings = append(warnings, fmt.Sprintf("Правило %d: не указан сервер или балансировщик", index+1))
		} else if balancerTag != "" && !balancers[balancerTag] {
			errors = append(errors, fmt.Sprintf("Правило %d: balancerTag %q не найден в routing.balancers", index+1, balancerTag))
		} else if tag != "" {
			if _, exists := outbounds[tag]; !exists && !apiTags[tag] {
				errors = append(errors, fmt.Sprintf("Правило %d: сервер %q не найден в списке направлений Xray", index+1, tag))
			}
		}
		switch {
		case balancerTag != "":
			counts["proxy"]++
		case tag == "direct":
			counts["direct"]++
		case tag == "block":
			counts["block"]++
		default:
			if outbound, exists := outbounds[tag]; exists && !isSystemOutbound(outbound) {
				counts["proxy"]++
			} else {
				counts["other"]++
			}
		}
		if isCatchAllRoutingRule(rule) {
			target := firstNonEmpty(tag, "не задано")
			if balancerTag != "" {
				target = "balancer:" + balancerTag
			}
			info = append(info, fmt.Sprintf("Правило %d: default/catch-all идет в %s", index+1, target))
		}
		if isTransparentCatchAllRoutingRule(rule) {
			hasTransparentCatchAll = true
		}
		for _, value := range asArray(rule["domain"]) {
			domain := strings.TrimSpace(fmt.Sprint(value))
			if strings.EqualFold(domain, "default") {
				warnings = append(warnings, fmt.Sprintf("Правило %d: domain \"default\" не задает поведение по умолчанию. Используйте тип правила \"Остальной трафик\" или строку default: direct.", index+1))
			}
			if strings.HasPrefix(domain, "geosite:") && !fileExists(geositePath) {
				warnings = append(warnings, fmt.Sprintf("Правило %d: geosite требует %s", index+1, geositePath))
			}
			if strings.HasPrefix(domain, "ext:") {
				file := extDatFile(domain)
				if file == "" {
					warnings = append(warnings, fmt.Sprintf("Правило %d: ext-список указан без имени .dat файла", index+1))
				} else if !fileExists(filepath.Join(s.cfg.GeoDir, file)) {
					warnings = append(warnings, fmt.Sprintf("Правило %d: ext-списку нужен %s", index+1, filepath.Join(s.cfg.GeoDir, file)))
				}
			}
		}
		for _, value := range asArray(rule["ip"]) {
			ip := strings.TrimSpace(fmt.Sprint(value))
			if strings.HasPrefix(ip, "geoip:") && !fileExists(geoipPath) {
				warnings = append(warnings, fmt.Sprintf("Правило %d: geoip требует %s", index+1, geoipPath))
			}
			if strings.HasPrefix(ip, "ext:") {
				file := extDatFile(ip)
				if file == "" {
					warnings = append(warnings, fmt.Sprintf("Правило %d: ext-список IP указан без имени .dat файла", index+1))
				} else if !fileExists(filepath.Join(s.cfg.GeoDir, file)) {
					warnings = append(warnings, fmt.Sprintf("Правило %d: ext-списку IP нужен %s", index+1, filepath.Join(s.cfg.GeoDir, file)))
				}
			}
		}
	}
	if hasTransparentInbound && !hasTransparentCatchAll {
		defaultTag := firstNonSystemOutboundTag(outboundList)
		if defaultTag == "" {
			defaultTag = "first outbound"
		}
		warnings = append(warnings, fmt.Sprintf("transparent_ipv4 не имеет явного catch-all правила. Xray отправит весь unmatched LAN traffic в первый outbound %q; при перехвате всех портов это может увести SSH/RTSP/DNS и служебные соединения через proxy.", defaultTag))
	}
	return map[string]any{"ok": len(errors) == 0, "errors": errors, "warnings": warnings, "info": info, "counts": counts}
}

func hasExtraRuleMatcher(rule map[string]any) bool {
	if len(asArray(rule["protocol"])) > 0 || len(asArray(rule["user"])) > 0 || len(asArray(rule["localIP"])) > 0 {
		return true
	}
	if !emptyRuleScalar(rule["sourcePort"]) {
		return true
	}
	if attrs, ok := rule["attrs"].(map[string]any); ok && len(attrs) > 0 {
		return true
	}
	if !emptyRuleScalar(rule["attrs"]) {
		if _, isMap := rule["attrs"].(map[string]any); !isMap {
			return true
		}
	}
	return false
}

func isCatchAllRoutingRule(rule map[string]any) bool {
	if rule == nil {
		return false
	}
	tag := strings.TrimSpace(fmt.Sprint(rule["outboundTag"]))
	if tag == "<nil>" {
		tag = ""
	}
	balancerTag := strings.TrimSpace(fmt.Sprint(rule["balancerTag"]))
	if balancerTag == "<nil>" {
		balancerTag = ""
	}
	if tag == "" && balancerTag == "" {
		return false
	}
	if len(asArray(rule["domain"])) > 0 || len(asArray(rule["ip"])) > 0 || len(asArray(rule["source"])) > 0 || len(asArray(rule["inboundTag"])) > 0 || hasExtraRuleMatcher(rule) {
		return false
	}
	if network := strings.TrimSpace(fmt.Sprint(rule["network"])); network != "" && network != "<nil>" && !isAllNetworkRule(network) {
		return false
	}
	port := strings.TrimSpace(fmt.Sprint(rule["port"]))
	return port == "" || port == "<nil>" || port == "0-65535"
}

func isTransparentCatchAllRoutingRule(rule map[string]any) bool {
	if rule == nil {
		return false
	}
	tag := strings.TrimSpace(fmt.Sprint(rule["outboundTag"]))
	if tag == "<nil>" {
		tag = ""
	}
	balancerTag := strings.TrimSpace(fmt.Sprint(rule["balancerTag"]))
	if balancerTag == "<nil>" {
		balancerTag = ""
	}
	if tag == "" && balancerTag == "" {
		return false
	}
	inbound := asArray(rule["inboundTag"])
	if len(inbound) == 0 {
		return false
	}
	hasTransparent := false
	for _, value := range inbound {
		if strings.TrimSpace(fmt.Sprint(value)) == "transparent_ipv4" {
			hasTransparent = true
			break
		}
	}
	if !hasTransparent {
		return false
	}
	if len(asArray(rule["domain"])) > 0 || len(asArray(rule["ip"])) > 0 || len(asArray(rule["source"])) > 0 || hasExtraRuleMatcher(rule) {
		return false
	}
	if network := strings.TrimSpace(fmt.Sprint(rule["network"])); network != "" && network != "<nil>" && !isAllNetworkRule(network) {
		return false
	}
	port := strings.TrimSpace(fmt.Sprint(rule["port"]))
	return port == "" || port == "<nil>" || port == "0-65535"
}

func firstNonSystemOutboundTag(outbounds []map[string]any) string {
	for _, outbound := range outbounds {
		if outbound == nil || isSystemOutbound(outbound) {
			continue
		}
		tag := strings.TrimSpace(fmt.Sprint(outbound["tag"]))
		if tag != "" && tag != "<nil>" {
			return tag
		}
	}
	return ""
}

func normalizeCatchAllRoutingRules(cfg map[string]any) int {
	if cfg == nil {
		return 0
	}
	routing, _ := cfg["routing"].(map[string]any)
	if routing == nil {
		return 0
	}
	normalized := 0
	for _, item := range asArray(routing["rules"]) {
		rule, ok := item.(map[string]any)
		if !ok || !isEmptyCatchAllRoutingRule(rule) {
			continue
		}
		rule["network"] = "tcp,udp"
		normalized++
	}
	return normalized
}

func isEmptyCatchAllRoutingRule(rule map[string]any) bool {
	if rule == nil {
		return false
	}
	tag := strings.TrimSpace(fmt.Sprint(rule["outboundTag"]))
	if tag == "<nil>" {
		tag = ""
	}
	balancerTag := strings.TrimSpace(fmt.Sprint(rule["balancerTag"]))
	if balancerTag == "<nil>" {
		balancerTag = ""
	}
	if tag == "" && balancerTag == "" {
		return false
	}
	return len(asArray(rule["domain"])) == 0 &&
		len(asArray(rule["ip"])) == 0 &&
		len(asArray(rule["source"])) == 0 &&
		len(asArray(rule["inboundTag"])) == 0 &&
		!hasExtraRuleMatcher(rule) &&
		emptyRuleScalar(rule["network"]) &&
		emptyRuleScalar(rule["port"])
}

func emptyRuleScalar(value any) bool {
	text := strings.TrimSpace(fmt.Sprint(value))
	return text == "" || text == "<nil>"
}

func isAllNetworkRule(network string) bool {
	clean := strings.ToLower(strings.ReplaceAll(network, " ", ""))
	return clean == "tcp,udp" || clean == "udp,tcp"
}

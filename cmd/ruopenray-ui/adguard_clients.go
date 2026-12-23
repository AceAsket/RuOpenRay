package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	adGuardClientFirewallSection = "ruopenray_adguard_clients"
	adGuardClientFirewallComment = "RuOpenRay AdGuard LAN clients"
	adGuardLocalPTRUpstream      = "127.0.0.1:53"
)

func adGuardHomeBinaryPath() string {
	for _, path := range []string{"/opt/ruopenray-adguard/AdGuardHome", "/usr/bin/AdGuardHome", "/opt/AdGuardHome/AdGuardHome"} {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return ""
}

func sanitizeLocalDNSDomain(raw string) string {
	domain := strings.ToLower(strings.Trim(strings.TrimSpace(raw), "."))
	if domain == "" || len(domain) > 63 || strings.ContainsAny(domain, " /\\[]'\"\r\n\t") {
		return "lan"
	}
	for _, ch := range domain {
		if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '.') {
			return "lan"
		}
	}
	if strings.HasPrefix(domain, "-") || strings.HasSuffix(domain, "-") || strings.Contains(domain, "..") {
		return "lan"
	}
	return domain
}

func dnsmasqLocalDomain() string {
	if runtime.GOOS == "windows" || !commandExists("uci") {
		return "lan"
	}
	raw := firstLine(fmt.Sprint(runTimeout(3*time.Second, "uci", "-q", "get", "dhcp.@dnsmasq[0].domain")["stdout"]), "")
	return sanitizeLocalDNSDomain(raw)
}

func dnsmasqFilterAAAA() bool {
	if runtime.GOOS == "windows" || !commandExists("uci") {
		return false
	}
	return strings.TrimSpace(fmt.Sprint(runTimeout(3*time.Second, "uci", "-q", "get", "dhcp.@dnsmasq[0].filter_aaaa")["stdout"])) == "1"
}

func adGuardLocalDomainRoute(localDomain string) string {
	return fmt.Sprintf("[/%s/]%s", sanitizeLocalDNSDomain(localDomain), adGuardLocalPTRUpstream)
}

func isLocalLanDnsmasqRoute(value string) bool {
	trimmed := cleanYAMLScalar(value)
	if !strings.HasPrefix(trimmed, "[/") {
		return false
	}
	end := strings.LastIndex(trimmed, "/]")
	if end < 2 || end+2 >= len(trimmed) {
		return false
	}
	domainsPart := trimmed[2:end]
	target := strings.TrimSpace(trimmed[end+2:])
	if target != "127.0.0.1:53" && target != "127.0.0.1" && target != "[::1]:53" && target != "::1" {
		return false
	}
	domains := strings.Split(domainsPart, "/")
	if len(domains) == 0 {
		return false
	}
	for _, domain := range domains {
		d := strings.ToLower(strings.Trim(strings.TrimSpace(domain), "."))
		switch d {
		case "lan", "home.arpa", "local", "localdomain", "in-addr.arpa", "ip6.arpa":
		default:
			return false
		}
	}
	return true
}

func parseYAMLInlineList(rest string) ([]string, bool) {
	trimmed := strings.TrimSpace(strings.SplitN(rest, " #", 2)[0])
	if !strings.HasPrefix(trimmed, "[") || !strings.HasSuffix(trimmed, "]") {
		return nil, false
	}
	inner := strings.TrimSpace(trimmed[1 : len(trimmed)-1])
	if inner == "" {
		return []string{}, true
	}
	parts := strings.Split(inner, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if item := cleanYAMLScalar(part); item != "" {
			out = append(out, item)
		}
	}
	return out, true
}

func adGuardYAMLGetBindHosts(body string) []string {
	hosts := []string{}
	inDNS := false
	dnsIndent := 0
	inBindHosts := false
	bindIndent := 0
	for _, raw := range strings.Split(body, "\n") {
		line := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if trimmed == "dns:" {
			inDNS = true
			dnsIndent = indent
			inBindHosts = false
			continue
		}
		if inDNS && indent <= dnsIndent && strings.HasSuffix(trimmed, ":") {
			inDNS = false
			inBindHosts = false
		}
		if !inDNS {
			continue
		}
		if inBindHosts {
			if indent <= bindIndent && strings.Contains(trimmed, ":") && !strings.HasPrefix(trimmed, "-") {
				inBindHosts = false
			} else if strings.HasPrefix(trimmed, "- ") {
				if value := cleanYAMLScalar(strings.TrimPrefix(trimmed, "- ")); value != "" {
					hosts = append(hosts, value)
				}
				continue
			}
		}
		if strings.HasPrefix(trimmed, "bind_host:") {
			if value := cleanYAMLScalar(strings.TrimPrefix(trimmed, "bind_host:")); value != "" {
				hosts = append(hosts, value)
			}
			continue
		}
		if strings.HasPrefix(trimmed, "bind_hosts:") {
			rest := strings.TrimPrefix(trimmed, "bind_hosts:")
			if items, ok := parseYAMLInlineList(rest); ok {
				hosts = append(hosts, items...)
				inBindHosts = false
			} else {
				inBindHosts = true
				bindIndent = indent
			}
		}
	}
	return hosts
}

func adGuardYAMLGetBool(body, key string) (bool, bool) {
	inDNS := false
	dnsIndent := 0
	prefix := key + ":"
	for _, raw := range strings.Split(body, "\n") {
		line := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if trimmed == "dns:" {
			inDNS = true
			dnsIndent = indent
			continue
		}
		if inDNS && indent <= dnsIndent && strings.HasSuffix(trimmed, ":") {
			inDNS = false
		}
		if !inDNS || indent <= dnsIndent {
			continue
		}
		if strings.HasPrefix(trimmed, prefix) {
			val := strings.ToLower(cleanYAMLScalar(strings.TrimPrefix(trimmed, prefix)))
			if val == "true" {
				return true, true
			}
			if val == "false" {
				return false, true
			}
		}
	}
	return false, false
}

func adGuardYAMLHasPTRConfig(body string) bool {
	enabled, ok := adGuardYAMLGetBool(body, "use_private_ptr_resolvers")
	if !ok || !enabled {
		return false
	}
	for _, item := range adGuardHomeDNSList(body, "local_ptr_upstreams") {
		trimmed := cleanYAMLScalar(item)
		if trimmed == adGuardLocalPTRUpstream || trimmed == "127.0.0.1" {
			return true
		}
	}
	return false
}

func adGuardYAMLIsBoundToLAN(body, lanIP string) bool {
	if lanIP == "" {
		return false
	}
	for _, host := range adGuardYAMLGetBindHosts(body) {
		if host == lanIP || host == "0.0.0.0" {
			return true
		}
	}
	return false
}

func formatYAMLScalarItem(value string) string {
	if strings.ContainsAny(value, "[]{}#:,'\"&*!?|>%@`") {
		escaped := strings.ReplaceAll(value, "'", "''")
		return "'" + escaped + "'"
	}
	return value
}

func adGuardYAMLSetDNSList(body, key string, transform func(items []string) []string) (string, error) {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	dnsStart, dnsEnd, _, childIndent := findAdGuardDNSSection(lines)
	if dnsStart < 0 {
		return "", errors.New("Секция dns: не найдена в AdGuardHome.yaml")
	}
	prefix := key + ":"
	keyLine := -1
	keyEnd := -1
	existing := []string{}
	for i := dnsStart + 1; i < dnsEnd; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(lines[i]) - len(strings.TrimLeft(lines[i], " "))
		if indent != childIndent {
			continue
		}
		if strings.HasPrefix(trimmed, prefix) {
			keyLine = i
			keyEnd = i + 1
			rest := strings.TrimPrefix(trimmed, prefix)
			if inline, ok := parseYAMLInlineList(rest); ok {
				existing = inline
				break
			}
			for j := i + 1; j < dnsEnd; j++ {
				sub := strings.TrimSpace(lines[j])
				if sub == "" || strings.HasPrefix(sub, "#") {
					continue
				}
				subIndent := len(lines[j]) - len(strings.TrimLeft(lines[j], " "))
				if subIndent < childIndent || (subIndent == childIndent && !strings.HasPrefix(sub, "-")) {
					break
				}
				if strings.HasPrefix(sub, "- ") {
					if val := cleanYAMLScalar(strings.TrimPrefix(sub, "- ")); val != "" {
						existing = append(existing, val)
					}
					keyEnd = j + 1
				} else {
					break
				}
			}
			break
		}
	}
	next := transform(existing)
	pad := strings.Repeat(" ", childIndent)
	itemPad := strings.Repeat(" ", childIndent+2)
	var replacement []string
	if len(next) == 0 {
		replacement = []string{pad + key + ": []"}
	} else {
		replacement = make([]string, 0, len(next)+1)
		replacement = append(replacement, pad+key+":")
		for _, item := range next {
			replacement = append(replacement, itemPad+"- "+formatYAMLScalarItem(item))
		}
	}
	var out []string
	if keyLine >= 0 {
		out = append(out, lines[:keyLine]...)
		out = append(out, replacement...)
		out = append(out, lines[keyEnd:]...)
	} else {
		insertAt := dnsEnd
		for insertAt > dnsStart+1 && strings.TrimSpace(lines[insertAt-1]) == "" {
			insertAt--
		}
		out = append(out, lines[:insertAt]...)
		out = append(out, replacement...)
		out = append(out, lines[insertAt:]...)
	}
	return strings.Join(out, "\n"), nil
}

func adGuardYAMLSetDNSBool(body, key string, value bool) (string, error) {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	dnsStart, dnsEnd, _, childIndent := findAdGuardDNSSection(lines)
	if dnsStart < 0 {
		return "", errors.New("Секция dns: не найдена в AdGuardHome.yaml")
	}
	prefix := key + ":"
	valStr := "false"
	if value {
		valStr = "true"
	}
	pad := strings.Repeat(" ", childIndent)
	for i := dnsStart + 1; i < dnsEnd; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(lines[i]) - len(strings.TrimLeft(lines[i], " "))
		if indent == childIndent && strings.HasPrefix(trimmed, prefix) {
			lines[i] = pad + key + ": " + valStr
			return strings.Join(lines, "\n"), nil
		}
	}
	insertAt := dnsEnd
	for insertAt > dnsStart+1 && strings.TrimSpace(lines[insertAt-1]) == "" {
		insertAt--
	}
	out := make([]string, 0, len(lines)+1)
	out = append(out, lines[:insertAt]...)
	out = append(out, pad+key+": "+valStr)
	out = append(out, lines[insertAt:]...)
	return strings.Join(out, "\n"), nil
}

func findAdGuardDNSSection(lines []string) (start, end, dnsIndent, childIndent int) {
	start = -1
	end = len(lines)
	childIndent = -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if start < 0 {
			if trimmed == "dns:" {
				start = i
				dnsIndent = indent
			}
			continue
		}
		if indent <= dnsIndent {
			end = i
			break
		}
		if indent > dnsIndent && (childIndent < 0 || indent < childIndent) {
			childIndent = indent
		}
	}
	if start >= 0 && childIndent < 0 {
		childIndent = dnsIndent + 2
	}
	return start, end, dnsIndent, childIndent
}

// adGuardYAMLSetClientRedirect updates AdGuardHome.yaml so AdGuard listens on
// both 127.0.0.1 (first, preserving RuOpenRay's loopback checks) and the
// router's LAN IPv4 address (never 0.0.0.0), resolves local LAN names and PTR
// records via dnsmasq on 127.0.0.1:53, and mirrors filter_aaaa when enabled.
func adGuardYAMLSetClientRedirect(body, lanIP, localDomain string, filterAAAA bool) (string, error) {
	ip := net.ParseIP(strings.TrimSpace(lanIP))
	if ip == nil || ip.To4() == nil || ip.IsLoopback() || ip.IsUnspecified() {
		return "", errors.New("Некорректный LAN IPv4 адрес роутера")
	}
	lanIP = ip.To4().String()
	localDomain = sanitizeLocalDNSDomain(localDomain)
	lanRoute := adGuardLocalDomainRoute(localDomain)
	lanRouteShort := fmt.Sprintf("[/%s/]127.0.0.1", localDomain)

	out, err := adGuardYAMLSetDNSList(body, "bind_hosts", func(existing []string) []string {
		next := []string{"127.0.0.1"}
		seen := map[string]bool{"127.0.0.1": true}
		for _, host := range existing {
			h := strings.TrimSpace(host)
			if h == "" || seen[h] {
				continue
			}

			next = append(next, h)
			seen[h] = true
		}
		if !seen[lanIP] && !seen["0.0.0.0"] {
			next = append(next, lanIP)
		}
		return next
	})
	if err != nil {
		return "", err
	}

	out, err = adGuardYAMLSetDNSList(out, "local_ptr_upstreams", func(existing []string) []string {
		next := []string{}
		seen := map[string]bool{}
		for _, item := range existing {
			trimmed := strings.TrimSpace(item)
			if trimmed == "" || seen[trimmed] {
				continue
			}

			next = append(next, trimmed)
			seen[trimmed] = true
		}
		if !seen[adGuardLocalPTRUpstream] && !seen["127.0.0.1"] {
			next = append(next, adGuardLocalPTRUpstream)
		}

		return next
	})
	if err != nil {
		return "", err
	}

	out, err = adGuardYAMLSetDNSBool(out, "use_private_ptr_resolvers", true)
	if err != nil {
		return "", err
	}

	out, err = adGuardYAMLSetDNSList(out, "upstream_dns", func(existing []string) []string {
		next := []string{}
		hasLanRoute := false
		for _, item := range existing {
			trimmed := strings.TrimSpace(item)
			if trimmed == "" {
				continue
			}
			if trimmed == lanRoute || trimmed == lanRouteShort {

				hasLanRoute = true
			}
			next = append(next, trimmed)
		}
		if !hasLanRoute {
			next = append(next, lanRoute)
		}
		return next
	})
	if err != nil {
		return "", err
	}

	if filterAAAA {
		out, err = adGuardYAMLSetDNSBool(out, "aaaa_disabled", true)
		if err != nil {
			return "", err
		}
	}
	return out, nil
}

func adGuardClientRedirectRuleActive() bool {
	if runtime.GOOS == "windows" || !commandExists("uci") {
		return false
	}
	section := strings.TrimSpace(fmt.Sprint(runTimeout(3*time.Second, "uci", "-q", "get", "firewall."+adGuardClientFirewallSection)["stdout"]))
	if section != "redirect" {
		return false
	}
	enabled := strings.TrimSpace(fmt.Sprint(runTimeout(3*time.Second, "uci", "-q", "get", "firewall."+adGuardClientFirewallSection+".enabled")["stdout"]))
	return enabled != "0"
}

func (s *serverState) adGuardClientRedirectStatus() map[string]any {
	status := map[string]any{
		"available":       false,
		"enabled":         false,
		"partial":         false,
		"ruleActive":      false,
		"adguardBoundLan": false,
		"ptrConfigured":   false,
		"lanIp":           "",
		"port":            0,
		"localDomain":     "lan",
	}
	if runtime.GOOS == "windows" {
		status["reason"] = "Управление перенаправлением клиентов доступно только на роутере."
		return status
	}
	if !commandExists("uci") {
		status["reason"] = "Команда uci не найдена."
		return status
	}
	configPath := ""
	if processText := adGuardHomeProcessText(); processText != "" {
		configPath = adGuardHomeConfigPathFromProcess(processText)
	}
	if configPath == "" {
		configPath = adGuardHomeConfigPath()
	}
	service, _ := adGuardHomeServiceStatus()
	lanIP := strings.TrimSpace(detectRouterLANAddress())
	localDomain := dnsmasqLocalDomain()
	status["lanIp"] = lanIP
	status["localDomain"] = localDomain
	status["service"] = service
	if configPath == "" {
		status["reason"] = "Конфигурация AdGuardHome.yaml не найдена."
		return status
	}
	body, err := os.ReadFile(configPath)
	if err != nil {
		status["reason"] = "Не удалось прочитать AdGuardHome.yaml."
		return status
	}
	_, port, _ := parseAdGuardHomeConfig(string(body))
	status["port"] = port
	if service == "" {
		status["reason"] = "Init-скрипт AdGuard Home не найден."
		return status
	}
	if adGuardHomeBinaryPath() == "" {
		status["reason"] = "Бинарник AdGuard Home не найден для проверки конфигурации."
		return status
	}
	if lanIP == "" {
		status["reason"] = "Не удалось определить LAN IPv4 адрес роутера."
		return status
	}
	if port <= 0 || port == 53 {
		status["reason"] = "AdGuard Home должен работать на отдельном порту (не :53) для безопасного DNAT."
		return status
	}
	ruleActive, err := liveAdGuardRedirect()
	if err != nil {
		status["reason"] = err.Error()
		return status
	}
	boundLan := adGuardYAMLIsBoundToLAN(string(body), lanIP)
	ptrConfigured := adGuardYAMLHasPTRConfig(string(body))
	status["available"] = true
	status["ruleActive"] = ruleActive
	status["adguardBoundLan"] = boundLan
	status["ptrConfigured"] = ptrConfigured
	status["enabled"] = ruleActive && boundLan
	_, stateErr := os.Stat(s.redirectOwnershipPath())
	status["partial"] = ruleActive != adGuardClientRedirectRuleActive() || ruleActive && !boundLan || !ruleActive && stateErr == nil
	return status
}

func waitAdGuardStopped(timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if adGuardHomeProcessText() == "" {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func waitDNSPortReady(host string, port int, timeout time.Duration) bool {
	target := net.JoinHostPort(host, fmt.Sprint(port))
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if tcpPortOpen(target, 300*time.Millisecond) {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}

func hasRuOpenRayNftTable() bool {
	if !commandExists("nft") {
		return false
	}
	return runTimeout(3*time.Second, "nft", "-t", "list", "table", "inet", "ruopenray")["ok"] == true
}

func reloadFirewallPreservingRuOpenRay() error {
	return reloadFirewallPreservingRuOpenRayWith(hasRuOpenRayNftTable())
}

func reloadFirewallPreservingRuOpenRayWith(hadRuOpenRay bool) error {
	var reloadRes map[string]any
	if _, err := os.Stat("/etc/init.d/firewall"); err == nil {
		reloadRes = runTimeout(15*time.Second, "/etc/init.d/firewall", "reload")
	} else if commandExists("fw4") {
		reloadRes = runTimeout(15*time.Second, "fw4", "reload")
	} else {
		return errors.New("Сервис firewall/fw4 не найден")
	}
	if reloadRes["ok"] != true {
		return fmt.Errorf("Не удалось перезагрузить firewall: %s", firstNonEmpty(strings.TrimSpace(fmt.Sprint(reloadRes["stderr"])), "ошибка reload"))
	}
	if hadRuOpenRay && commandExists("nft") {
		if runTimeout(3*time.Second, "nft", "-t", "list", "table", "inet", "ruopenray")["ok"] != true {
			if _, err := os.Stat(ruOpenRayFirewallNftPath); err == nil {
				for _, args := range [][]string{{"-c", "-f", ruOpenRayFirewallNftPath}, {"-f", ruOpenRayFirewallNftPath}} {
					if r := runTimeout(15*time.Second, "nft", args...); r["ok"] != true {
						return fmt.Errorf("nft: %v", r["stderr"])
					}
				}
			}
			if runTimeout(3*time.Second, "nft", "-t", "list", "table", "inet", "ruopenray")["ok"] != true {
				return errors.New("После перезагрузки firewall пропала таблица inet ruopenray")
			}
		}
		if data, e := os.ReadFile(ruOpenRayFirewallNftPath); e == nil && strings.Contains(string(data), " tproxy ") {
			t := firewallTransaction{run: runTimeout}
			rules, err := t.command("ip", "-4", "rule", "show")
			if err != nil {
				return err
			}
			routes, err := t.command("ip", "-4", "route", "show", "table", "all")
			if err != nil {
				return err
			}
			if err = firewallPolicyOwned(rules, firewallTableRoutes(routes)); err != nil {
				return err
			}
			if err = t.policy(true); err != nil {
				return err
			}
		}
	}
	return nil
}

func applyAdGuardYAMLAndRestart(configPath, service string, originalBody, nextBody []byte, mode os.FileMode, lanIP string, port int, checkLanBind bool) error {
	restore := func() error {
		if runTimeout(15*time.Second, service, "stop")["ok"] != true && adGuardHomeProcessText() != "" {
			return errors.New("Откат: не удалось остановить AdGuard Home")
		}
		waitAdGuardStopped(4 * time.Second)
		if err := writeFileAtomic(configPath, originalBody, mode); err != nil {
			return fmt.Errorf("Откат YAML: %w", err)
		}
		if runTimeout(15*time.Second, service, "start")["ok"] != true || !waitDNSPortReady("127.0.0.1", port, 6*time.Second) {
			return errors.New("Откат: AdGuard Home не восстановил DNS")
		}
		return nil
	}
	if res := runTimeout(15*time.Second, service, "stop"); res["ok"] != true {
		return errors.New("Не удалось остановить AdGuard Home перед обновлением конфигурации")
	}
	waitAdGuardStopped(4 * time.Second)
	if err := writeFileAtomic(configPath, nextBody, mode); err != nil {
		return errors.Join(fmt.Errorf("Не удалось записать AdGuardHome.yaml: %w", err), restore())
	}
	if res := runTimeout(15*time.Second, service, "start"); res["ok"] != true {
		return errors.Join(errors.New("AdGuard Home не запустился с новой конфигурацией"), restore())
	}
	if !waitDNSPortReady("127.0.0.1", port, 8*time.Second) {
		return errors.Join(fmt.Errorf("AdGuard Home не открыл локальный порт 127.0.0.1:%d", port), restore())
	}
	if checkLanBind && !waitDNSPortReady(lanIP, port, 8*time.Second) {
		return errors.Join(fmt.Errorf("AdGuard Home не открыл LAN-порт %s:%d", lanIP, port), restore())
	}
	return nil
}

func (s *serverState) setAdGuardClientRedirect(enabled bool) (map[string]any, error) {
	status := s.adGuardClientRedirectStatus()
	if status["available"] != true {
		return nil, errors.New(firstNonEmpty(fmt.Sprint(status["reason"]), "Перенаправление клиентов AdGuard Home недоступно на этом устройстве"))
	}
	configPath := ""
	if processText := adGuardHomeProcessText(); processText != "" {
		configPath = adGuardHomeConfigPathFromProcess(processText)
	}
	if configPath == "" {
		configPath = adGuardHomeConfigPath()
	}
	service := fmt.Sprint(status["service"])
	lanIP := fmt.Sprint(status["lanIp"])
	port := number(status["port"], 0)
	localDomain := fmt.Sprint(status["localDomain"])

	info, err := os.Stat(configPath)
	if err != nil {
		return nil, err
	}
	originalBody, err := os.ReadFile(configPath)
	if err != nil {
		return nil, err
	}
	mode := info.Mode().Perm()
	if mode == 0 {
		mode = 0o600
	}

	if err = checkFirewallDraft(); err != nil {
		return nil, err
	}
	ownership, err := s.readRedirectOwnership(configPath)
	if err != nil {
		return nil, err
	}
	unmanagedYAML := string(originalBody)
	if ownership != nil {
		unmanagedYAML, err = ownership.restore(unmanagedYAML)
		if err != nil {
			return nil, err
		}
	}
	nextYAML := unmanagedYAML
	if enabled {
		nextYAML, err = adGuardYAMLSetClientRedirect(nextYAML, lanIP, localDomain, dnsmasqFilterAAAA())
	}
	if err != nil {
		return nil, err
	}
	if err := validateBackupAdGuard([]byte(nextYAML)); err != nil {
		return nil, fmt.Errorf("Проверка обновлённого AdGuardHome.yaml не пройдена: %w", err)
	}

	backupPath := ""
	if s.cfg.BackupDir != "" {
		if mkErr := os.MkdirAll(s.cfg.BackupDir, 0o700); mkErr == nil {
			candidateBackup := filepath.Join(s.cfg.BackupDir, "adguard-before-client-redirect-"+time.Now().Format("20060102-150405")+".yaml")
			if wErr := writeFileAtomic(candidateBackup, originalBody, 0o600); wErr == nil {
				backupPath = candidateBackup
			}
		}
	}

	changeYAML := func(from, to []byte, checkLAN bool) error {
		if string(from) == string(to) {
			if checkLAN && !waitDNSPortReady(lanIP, port, time.Second) {
				return errors.New("AdGuard Home не слушает LAN-порт DNS")
			}
			return nil
		}
		return applyAdGuardYAMLAndRestart(configPath, service, from, to, mode, lanIP, port, checkLAN)
	}
	if enabled {
		record := captureRedirectOwnership(configPath, unmanagedYAML, nextYAML)
		if err := s.saveRedirectOwnership(&record); err != nil {
			return nil, err
		}
		if err := changeYAML(originalBody, []byte(nextYAML), true); err != nil {
			return nil, errors.Join(err, s.saveRedirectOwnership(ownership))
		}
		if _, err := applyAdGuardClientFirewallRule(true, lanIP, port); err != nil {
			if rollback := changeYAML([]byte(nextYAML), originalBody, false); rollback != nil {
				return nil, errors.Join(err, rollback)
			}
			return nil, errors.Join(err, s.saveRedirectOwnership(ownership))
		}
	} else {
		if err := disableAdGuardRedirect(lanIP, port, func() error { return changeYAML(originalBody, []byte(nextYAML), false) }); err != nil {
			return nil, err
		}
		if err := s.saveRedirectOwnership(nil); err != nil {
			return nil, err
		}
	}

	return map[string]any{
		"ok":             true,
		"enabled":        enabled,
		"backup":         backupPath,
		"clientRedirect": s.adGuardClientRedirectStatus(),
	}, nil
}

func disableAdGuardRedirect(lanIP string, port int, restoreYAML func() error) error {
	undo, err := applyAdGuardClientFirewallRule(false, lanIP, port)
	if err != nil {
		return err
	}
	if err = restoreYAML(); err != nil {
		return errors.Join(err, undo())
	}
	return nil
}

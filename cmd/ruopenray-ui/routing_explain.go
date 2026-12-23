package main

import (
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

type routeExplainInput struct {
	Target   string
	Domain   string
	IP       net.IP
	Network  string
	Port     int
	SourceIP net.IP
	Inbound  string
	Protocol string
}

type routeExplainRuleResult struct {
	Index       int      `json:"index"`
	RuleNumber  int      `json:"ruleNumber"`
	Status      string   `json:"status"`
	Destination string   `json:"destination"`
	OutboundTag string   `json:"outboundTag,omitempty"`
	BalancerTag string   `json:"balancerTag,omitempty"`
	MatchedBy   []string `json:"matchedBy,omitempty"`
	Missing     []string `json:"missing,omitempty"`
}

var explainSlots = make(chan struct{}, 1)

func (s *serverState) explainRoutePayload(payload map[string]any) map[string]any {
	select {
	case explainSlots <- struct{}{}:
		defer func() { <-explainSlots }()
	default:
		return map[string]any{"ok": false, "error": "Дождитесь завершения предыдущих проверок маршрута"}
	}
	rawTarget := trimmedPayloadString(payload, "target")
	if rawTarget == "" {
		rawTarget = trimmedPayloadString(payload, "host")
	}
	input, err := parseRouteExplainInput(rawTarget, payload)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	var cfg map[string]any
	if supplied, ok := payload["config"].(map[string]any); ok && len(supplied) > 0 {
		cfg = supplied
	} else {
		var readErr error
		cfg, readErr = s.readActiveConfig()
		if readErr != nil {
			return map[string]any{"ok": false, "error": readErr.Error()}
		}
	}
	return s.explainRouteConfig(cfg, input)
}

func parseRouteExplainInput(rawTarget string, payload map[string]any) (routeExplainInput, error) {
	clean := strings.TrimSpace(rawTarget)
	if len(clean) > 2048 {
		return routeExplainInput{}, fmt.Errorf("Слишком длинная цель")
	}
	if clean == "" {
		return routeExplainInput{}, fmt.Errorf("Укажите домен или IP-адрес")
	}
	in := routeExplainInput{
		Target:   clean,
		Network:  strings.ToLower(trimmedPayloadString(payload, "network")),
		Inbound:  trimmedPayloadString(payload, "inbound"),
		Protocol: strings.ToLower(trimmedPayloadString(payload, "protocol")),
	}
	if in.Network != "" && in.Network != "tcp" && in.Network != "udp" {
		return routeExplainInput{}, fmt.Errorf("network должен быть tcp или udp")
	}
	if portText := trimmedPayloadString(payload, "port"); portText != "" {
		p, err := strconv.Atoi(portText)
		if err != nil || p < 1 || p > 65535 {
			return routeExplainInput{}, fmt.Errorf("Порт должен быть от 1 до 65535")
		}
		in.Port = p
	}
	if srcText := trimmedPayloadString(payload, "source"); srcText != "" {
		ip := net.ParseIP(srcText)
		if ip == nil {
			return routeExplainInput{}, fmt.Errorf("Укажите корректный IP устройства без подсети")
		}
		in.SourceIP = ip
	}
	host := clean
	if strings.Contains(host, "://") {
		if u, err := url.Parse(host); err == nil && u.Hostname() != "" {
			host = u.Hostname()
			if in.Port == 0 && u.Port() != "" {
				if p, err := strconv.Atoi(u.Port()); err == nil && p >= 1 && p <= 65535 {
					in.Port = p
				}
			}
		}
	} else if h, p, err := net.SplitHostPort(host); err == nil && h != "" {
		host = h
		if in.Port == 0 {
			if portNum, err := strconv.Atoi(p); err == nil && portNum >= 1 && portNum <= 65535 {
				in.Port = portNum
			}
		}
	}
	host = strings.TrimSpace(strings.TrimSuffix(host, "."))
	if strings.Contains(host, "/") {
		return routeExplainInput{}, fmt.Errorf("Введите домен или один IP-адрес без подсети")
	}
	if ip := net.ParseIP(host); ip != nil {
		in.IP = ip
		return in, nil
	}
	lower := strings.ToLower(host)
	if lower == "" || strings.ContainsAny(lower, " \t\r\n/:?#@") {
		return routeExplainInput{}, fmt.Errorf("Некорректный домен или IP-адрес")
	}
	in.Domain = lower
	return in, nil
}

func (s *serverState) explainRouteConfig(cfg map[string]any, input routeExplainInput) map[string]any {
	routing := mapValue(cfg["routing"])
	strategy := firstNonEmpty(trimmedPayloadString(routing, "domainStrategy"), "AsIs")
	rawRules := asArray(routing["rules"])
	fallback := ""
	if outbounds := asArray(cfg["outbounds"]); len(outbounds) > 0 {
		if first, ok := outbounds[0].(map[string]any); ok {
			fallback = trimmedPayloadString(first, "tag")
		}
	}

	budget := explainBudget{dir: s.cfg.GeoDir, remaining: 24 << 20, items: 250000, regex: 1024, cache: map[string]geoCatalogReport{}, files: map[string]map[string][]byte{}}
	limitError := map[string]any{"ok": false, "error": "Превышен лимит проверки маршрута. Уменьшите число правил или размер Geo-списков."}
	if len(rawRules) > 4096 {
		return limitError
	}
	var matched *routeExplainRuleResult
	uncertainEarlier := []routeExplainRuleResult{}
	shadowedMatches := []routeExplainRuleResult{}
	trace := []routeExplainRuleResult{}

	for index, item := range rawRules {
		rule, ok := item.(map[string]any)
		if !ok {
			continue
		}
		budget.charge(stringList(rule["domain"]))
		if budget.limited {
			return limitError
		}
		res := evaluateExplainRule(index, rule, input, strategy, budget.lookup)
		if budget.limited {
			return limitError
		}
		if matched == nil {
			if res.Status == "match" {
				copied := res
				matched = &copied
				trace = append(trace, res)
			} else if res.Status == "unknown" {
				uncertainEarlier = append(uncertainEarlier, res)
				trace = append(trace, res)
			}
		} else if res.Status == "match" {
			shadowedMatches = append(shadowedMatches, res)
		}
	}

	effectiveDest := "outbound:" + fallback
	if matched != nil {
		effectiveDest = matched.Destination
	}
	ipStr := ""
	if input.IP != nil {
		ipStr = input.IP.String()
	}
	return map[string]any{
		"ok":               true,
		"target":           input.Target,
		"domain":           input.Domain,
		"ip":               ipStr,
		"strategy":         strategy,
		"fallback":         fallback,
		"rulesScanned":     len(rawRules),
		"matched":          matched,
		"destination":      effectiveDest,
		"uncertain":        len(uncertainEarlier) > 0,
		"uncertainEarlier": uncertainEarlier,
		"shadowedMatches":  shadowedMatches,
		"trace":            trace,
	}
}

func explainRuleDestination(rule map[string]any) (string, string, string) {
	outbound := trimmedPayloadString(rule, "outboundTag")
	balancer := trimmedPayloadString(rule, "balancerTag")
	if outbound == "" && balancer != "" {
		return "balancer:" + balancer, "", balancer
	}
	return "outbound:" + outbound, outbound, ""
}

// Index DAT files once per request. Repeated matches still consume the work budget.
type explainBudget struct {
	dir          string
	remaining    int64
	items, regex int
	limited      bool
	cache        map[string]geoCatalogReport
	files        map[string]map[string][]byte
}

func (b *explainBudget) charge(items []string) {
	b.items -= len(items)
	if b.items < 0 {
		b.limited = true
		return
	}
	for _, p := range items {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(p)), "regexp:") {
			b.regex--
			if b.regex < 0 || len(p) > 2048 {
				b.limited = true
				return
			}
		}
	}
}

func (b *explainBudget) lookup(kind, code, file string) geoCatalogReport {
	if b.limited {
		return geoCatalogReport{}
	}
	file, kind = geoCatalogTarget(kind, file)
	key := kind + "|" + file
	if _, seen := b.files[key]; !seen {
		if len(b.files) >= 16 {
			b.limited = true
			return geoCatalogReport{}
		}
		b.files[key] = map[string][]byte{}
		f, err := os.Open(filepath.Join(b.dir, file))
		if err == nil {
			info, e := f.Stat()
			if e != nil || !info.Mode().IsRegular() || info.Size() > b.remaining {
				f.Close()
				b.limited = true
				return geoCatalogReport{}
			}
			body, e := io.ReadAll(io.LimitReader(f, b.remaining+1))
			f.Close()
			b.remaining -= int64(len(body))
			if e != nil || b.remaining < 0 {
				b.limited = true
				return geoCatalogReport{}
			}
			entries, e := geoCategoryIndex(body, kind, 20000)
			if e != nil {
				b.limited = true
				return geoCatalogReport{}
			}
			for _, c := range entries {
				if _, seen := b.files[key][c.Code]; !seen {
					b.files[key][c.Code] = c.Raw
				}
			}
		}
	}
	code = strings.ToLower(code)
	k := key + "|" + code
	rep, ok := b.cache[k]
	if !ok {
		if len(b.cache) >= 512 || b.items <= 0 {
			b.limited = true
			return geoCatalogReport{}
		}
		if raw, exists := b.files[key][code]; exists {
			rep.OK = true
			if kind == "geoip" {
				entry := parseGeoIPEntry(raw, code, b.items)
				rep.Items, rep.Truncated = entry.Items, entry.Truncated
			} else {
				entry := parseGeoSiteEntry(raw, code, b.items)
				rep.Items, rep.Truncated = entry.Items, entry.Truncated
			}
			if rep.Truncated {
				b.limited = true
				return geoCatalogReport{}
			}
		}
		b.cache[k] = rep
	}
	b.charge(rep.Items)
	if b.limited {
		return geoCatalogReport{}
	}
	return rep
}

func evaluateExplainRule(index int, rule map[string]any, input routeExplainInput, strategy string, lookupGeo func(kind, code, file string) geoCatalogReport) routeExplainRuleResult {
	dest, outboundTag, balancerTag := explainRuleDestination(rule)
	out := routeExplainRuleResult{
		Index:       index,
		RuleNumber:  index + 1,
		Destination: dest,
		OutboundTag: outboundTag,
		BalancerTag: balancerTag,
	}
	ruleType := strings.ToLower(trimmedPayloadString(rule, "type"))
	if ruleType != "" && ruleType != "field" {
		out.Status = "unknown"
		out.Missing = []string{"неизвестный тип правила: " + ruleType}
		return out
	}

	hasUnknown := false
	matchedBy := []string{}
	missing := []string{}

	if domains := stringList(rule["domain"]); len(domains) > 0 {
		if input.Domain == "" {
			hasUnknown = true
			missing = append(missing, "домен (указан только IP)")
		} else {
			status, via := matchDomainList(domains, input.Domain, lookupGeo)
			switch status {
			case "match":
				matchedBy = append(matchedBy, via)
			case "unknown":
				hasUnknown = true
				missing = append(missing, via)
			default:
				out.Status = "miss"
				return out
			}
		}
	}

	if ips := stringList(rule["ip"]); len(ips) > 0 {
		if input.IP == nil {
			if strategy == "AsIs" {
				out.Status = "miss"
				return out
			}
			hasUnknown = true
			missing = append(missing, "IP назначения (зависит от DNS)")
		} else {
			status, via := matchIPList(ips, input.IP, lookupGeo)
			switch status {
			case "match":
				matchedBy = append(matchedBy, via)
			case "unknown":
				hasUnknown = true
				missing = append(missing, via)
			default:
				out.Status = "miss"
				return out
			}
		}
	}

	sources := append(stringList(rule["source"]), stringList(rule["sourceIP"])...)
	if len(sources) > 0 {
		if input.SourceIP == nil {
			hasUnknown = true
			missing = append(missing, "IP устройства LAN")
		} else {
			status, via := matchIPList(sources, input.SourceIP, lookupGeo)
			switch status {
			case "match":
				matchedBy = append(matchedBy, "source:"+via)
			case "unknown":
				hasUnknown = true
				missing = append(missing, "source:"+via)
			default:
				out.Status = "miss"
				return out
			}
		}
	}

	if netText := strings.ToLower(trimmedPayloadString(rule, "network")); netText != "" {
		nets := []string{}
		for _, item := range strings.Split(netText, ",") {
			if clean := strings.TrimSpace(item); clean != "" {
				nets = append(nets, clean)
			}
		}
		if input.Network == "" {
			if !(containsString(nets, "tcp") && containsString(nets, "udp")) {
				hasUnknown = true
				missing = append(missing, "протокол ("+netText+")")
			}
		} else if containsString(nets, input.Network) {
			matchedBy = append(matchedBy, "network:"+input.Network)
		} else {
			out.Status = "miss"
			return out
		}
	}

	if portText := trimmedPayloadString(rule, "port"); portText != "" && portText != "0-65535" {
		if input.Port == 0 {
			hasUnknown = true
			missing = append(missing, "порт ("+portText+")")
		} else if portExprMatches(portText, input.Port) {
			matchedBy = append(matchedBy, "port:"+portText)
		} else {
			out.Status = "miss"
			return out
		}
	}

	if inbounds := stringList(rule["inboundTag"]); len(inbounds) > 0 {
		if input.Inbound == "" {
			hasUnknown = true
			missing = append(missing, "inboundTag ("+strings.Join(inbounds, ", ")+")")
		} else if containsString(inbounds, input.Inbound) {
			matchedBy = append(matchedBy, "inbound:"+input.Inbound)
		} else {
			out.Status = "miss"
			return out
		}
	}

	if protos := stringList(rule["protocol"]); len(protos) > 0 {
		if input.Protocol == "" {
			hasUnknown = true
			missing = append(missing, "protocol ("+strings.Join(protos, ", ")+")")
		} else {
			found := false
			for _, p := range protos {
				if strings.EqualFold(strings.TrimSpace(p), input.Protocol) {
					found = true
					break
				}
			}
			if found {
				matchedBy = append(matchedBy, "protocol:"+input.Protocol)
			} else {
				out.Status = "miss"
				return out
			}
		}
	}

	if hasUnknown {
		out.Status = "unknown"
		out.Missing = missing
		return out
	}
	if len(matchedBy) == 0 {
		matchedBy = append(matchedBy, "default / catch-all")
	}
	out.Status = "match"
	out.MatchedBy = matchedBy
	return out
}

func matchDomainList(patterns []string, domain string, lookupGeo func(kind, code, file string) geoCatalogReport) (string, string) {
	unknownReason := ""
	for _, raw := range patterns {
		clean := strings.TrimSpace(raw)
		if clean == "" {
			continue
		}
		lower := strings.ToLower(clean)
		switch {
		case strings.HasPrefix(lower, "geosite:"):
			code := strings.TrimSpace(lower[len("geosite:"):])
			rep := lookupGeo("geosite", code, "geosite.dat")
			if !rep.OK {
				if unknownReason == "" {
					unknownReason = clean + " (нет в geosite.dat)"
				}
				continue
			}
			if matched, sub := matchDomainItems(rep.Items, domain); matched {
				return "match", clean + " (" + sub + ")"
			}
		case strings.HasPrefix(lower, "ext:"):
			file, code, ok := parseFirewallExtRef(clean)
			if !ok {
				if unknownReason == "" {
					unknownReason = clean
				}
				continue
			}
			rep := lookupGeo("geosite", code, file)
			if !rep.OK {
				if unknownReason == "" {
					unknownReason = clean + " (файл не найден)"
				}
				continue
			}
			if matched, sub := matchDomainItems(rep.Items, domain); matched {
				return "match", clean + " (" + sub + ")"
			}
		default:
			if matchSingleDomainPattern(clean, domain) {
				return "match", clean
			}
		}
	}
	if unknownReason != "" {
		return "unknown", unknownReason
	}
	return "miss", ""
}

func matchDomainItems(items []string, domain string) (bool, string) {
	for _, item := range items {
		if matchSingleDomainPattern(item, domain) {
			return true, item
		}
	}
	return false, ""
}

// Limit both the number and input size of retained expressions.
var explainRegexCache = struct {
	sync.Mutex
	items map[string]*regexp.Regexp
}{items: make(map[string]*regexp.Regexp)}

func explainPattern(val string) (*regexp.Regexp, error) {
	if len(val) > 256 {
		return regexp.Compile(val)
	}
	explainRegexCache.Lock()
	defer explainRegexCache.Unlock()
	if re := explainRegexCache.items[val]; re != nil {
		return re, nil
	}
	re, err := regexp.Compile(val)
	if err == nil {
		if len(explainRegexCache.items) >= 64 {
			clear(explainRegexCache.items)
		}
		explainRegexCache.items[val] = re
	}
	return re, err
}

func matchSingleDomainPattern(pattern, domain string) bool {
	clean := strings.TrimSpace(pattern)
	if clean == "" {
		return false
	}
	colon := strings.IndexByte(clean, ':')
	if colon < 0 {
		return strings.Contains(domain, strings.ToLower(clean))
	}
	kind := strings.ToLower(strings.TrimSpace(clean[:colon]))
	val := strings.TrimSpace(clean[colon+1:])
	valLower := strings.ToLower(strings.TrimSuffix(val, "."))
	switch kind {
	case "domain":
		return domain == valLower || strings.HasSuffix(domain, "."+valLower)
	case "full":
		return domain == valLower
	case "keyword", "plain":
		return strings.Contains(domain, valLower)
	case "dotless":
		return !strings.Contains(domain, ".") && strings.Contains(domain, valLower)
	case "regexp":
		re, err := explainPattern(val)
		if err != nil {
			return false
		}
		return re.MatchString(domain)
	default:
		return false
	}
}

func matchIPList(patterns []string, targetIP net.IP, lookupGeo func(kind, code, file string) geoCatalogReport) (string, string) {
	unknownReason := ""
	for _, raw := range patterns {
		clean := strings.TrimSpace(raw)
		if clean == "" {
			continue
		}
		lower := strings.ToLower(clean)
		if strings.HasPrefix(lower, "geoip:") {
			code := strings.TrimSpace(lower[len("geoip:"):])
			if code == "private" && isPrivateOrLocalIP(targetIP) {
				return "match", clean
			}
			rep := lookupGeo("geoip", code, "geoip.dat")
			if !rep.OK {
				if unknownReason == "" {
					unknownReason = clean + " (нет в geoip.dat)"
				}
				continue
			}
			for _, cidr := range rep.Items {
				if ipMatchesCIDROrAddr(cidr, targetIP) {
					return "match", clean + " (" + cidr + ")"
				}
			}
			continue
		}
		if strings.HasPrefix(lower, "ext:") {
			file, code, ok := parseFirewallExtRef(clean)
			if !ok {
				if unknownReason == "" {
					unknownReason = clean
				}
				continue
			}
			rep := lookupGeo("geoip", code, file)
			if !rep.OK {
				if unknownReason == "" {
					unknownReason = clean + " (файл не найден)"
				}
				continue
			}
			for _, cidr := range rep.Items {
				if ipMatchesCIDROrAddr(cidr, targetIP) {
					return "match", clean + " (" + cidr + ")"
				}
			}
			continue
		}
		if ipMatchesCIDROrAddr(clean, targetIP) {
			return "match", clean
		}
	}
	if unknownReason != "" {
		return "unknown", unknownReason
	}
	return "miss", ""
}

func ipMatchesCIDROrAddr(pattern string, ip net.IP) bool {
	if ip == nil {
		return false
	}
	if strings.Contains(pattern, "/") {
		_, network, err := net.ParseCIDR(pattern)
		return err == nil && network.Contains(ip)
	}
	parsed := net.ParseIP(pattern)
	return parsed != nil && parsed.Equal(ip)
}

func isPrivateOrLocalIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast()
}

func portExprMatches(expr string, port int) bool {
	for _, part := range strings.Split(expr, ",") {
		clean := strings.TrimSpace(part)
		if clean == "" {
			continue
		}
		if a, b, ok := strings.Cut(clean, "-"); ok {
			start, err1 := strconv.Atoi(strings.TrimSpace(a))
			end, err2 := strconv.Atoi(strings.TrimSpace(b))
			if err1 == nil && err2 == nil && port >= start && port <= end {
				return true
			}
			continue
		}
		val, err := strconv.Atoi(clean)
		if err == nil && port == val {
			return true
		}
	}
	return false
}

package proxy

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

type SubscriptionUserInfo struct {
	Upload      int64 `json:"upload"`
	Download    int64 `json:"download"`
	Total       int64 `json:"total"`
	Expire      int64 `json:"expire"`
	Used        int64 `json:"used"`
	Remaining   int64 `json:"remaining"`
	UsedPercent int   `json:"usedPercent"`
}

type SubscriptionPayloadResult struct {
	Format           string           `json:"format"`
	Outbounds        []map[string]any `json:"outbounds"`
	Balancers        []map[string]any `json:"balancers,omitempty"`
	Observatory      map[string]any   `json:"observatory,omitempty"`
	BurstObservatory map[string]any   `json:"burstObservatory,omitempty"`
	Warnings         []string         `json:"warnings,omitempty"`
	Report           ImportReport     `json:"report"`
}

func ParseSubscriptionUserInfo(header string) *SubscriptionUserInfo {
	clean := strings.TrimSpace(header)
	if clean == "" {
		return nil
	}
	info := &SubscriptionUserInfo{}
	matched := false
	for _, part := range strings.FieldsFunc(clean, func(r rune) bool { return r == ';' || r == ',' }) {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(k))
		val, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil || val < 0 {
			continue
		}
		switch key {
		case "upload":
			info.Upload = val
			matched = true
		case "download":
			info.Download = val
			matched = true
		case "total":
			info.Total = val
			matched = true
		case "expire":
			info.Expire = val
			matched = true
		}
	}
	if !matched {
		return nil
	}
	info.Used = info.Upload + info.Download
	if info.Total > 0 {
		if info.Total > info.Used {
			info.Remaining = info.Total - info.Used
		}
		pct := int(float64(info.Used)/float64(info.Total)*100 + 0.5)
		if pct > 100 {
			pct = 100
		}
		info.UsedPercent = pct
	}
	return info
}

func DecodeProfileTitle(header string) string {
	clean := strings.TrimSpace(header)
	if clean == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(clean), "base64:") {
		raw := strings.TrimSpace(clean[len("base64:"):])
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
			if decoded, err := enc.DecodeString(raw); err == nil {
				text := strings.TrimSpace(string(decoded))
				if text != "" {
					return text
				}
			}
		}
	}
	return clean
}

// ParseSubscriptionPayload auto-detects xray_json, clash_yaml, or share-link/base64 subscriptions.
func ParseSubscriptionPayload(body string) SubscriptionPayloadResult {
	trimmed := strings.TrimSpace(strings.TrimPrefix(body, "\ufeff"))
	if trimmed == "" {
		return SubscriptionPayloadResult{Format: "links", Outbounds: []map[string]any{}, Report: ImportReport{Issues: []ImportIssue{}}}
	}
	if looksLikeJSON(trimmed) {
		if res, ok := parseXrayJSONSubscription(trimmed); ok {
			return res
		}
	}
	if looksLikeClashYAML(trimmed) {
		if res, ok := parseClashYAMLSubscription(trimmed); ok {
			return res
		}
	}
	entries := SubscriptionEntries(trimmed)
	outbounds, report := ParseSubscriptionEntries(entries)
	return SubscriptionPayloadResult{
		Format:    "links",
		Outbounds: outbounds,
		Report:    report,
	}
}

func looksLikeJSON(s string) bool {
	return (strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}")) || (strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]"))
}

func looksLikeClashYAML(s string) bool {
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "proxies:" || strings.HasPrefix(trimmed, "proxies:") {
			return true
		}
	}
	return false
}

func isSystemXrayProtocol(proto string) bool {
	switch strings.ToLower(strings.TrimSpace(proto)) {
	case "freedom", "blackhole", "dns", "loopback":
		return true
	default:
		return false
	}
}

func normalizeXrayOutboundCase(outbound map[string]any) map[string]any {
	cloned := CloneOutboundWithTag(outbound, strings.TrimSpace(fmt.Sprint(outbound["tag"])))
	stream, ok := cloned["streamSettings"].(map[string]any)
	if !ok || stream == nil {
		return cloned
	}
	if netVal, ok := stream["network"].(string); ok {
		lower := strings.ToLower(strings.TrimSpace(netVal))
		if lower == "xhttp" || lower == "splithttp" {
			stream["network"] = "xhttp"
		}
	}
	for key, value := range stream {
		lower := strings.ToLower(key)
		if (lower == "xhttpsettings" || lower == "splithttpsettings") && key != "xhttpSettings" {
			if _, exists := stream["xhttpSettings"]; !exists {
				stream["xhttpSettings"] = value
			}
			delete(stream, key)
		}
	}
	return cloned
}

func parseXrayJSONSubscription(body string) (SubscriptionPayloadResult, bool) {
	var raw any
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		return SubscriptionPayloadResult{}, false
	}
	configs := []map[string]any{}
	switch typed := raw.(type) {
	case map[string]any:
		configs = append(configs, typed)
	case []any:
		for _, item := range typed {
			if obj, ok := item.(map[string]any); ok {
				configs = append(configs, obj)
			}
		}
	default:
		return SubscriptionPayloadResult{}, false
	}
	if len(configs) == 0 {
		return SubscriptionPayloadResult{}, false
	}

	res := SubscriptionPayloadResult{
		Format:    "xray_json",
		Outbounds: []map[string]any{},
		Balancers: []map[string]any{},
		Warnings:  []string{},
		Report:    ImportReport{Issues: []ImportIssue{}},
	}
	directTags := map[string]bool{"direct": true}
	hasXrayShape := false
	for _, cfg := range configs {
		outbounds := asArray(cfg["outbounds"])
		if cfg["outbounds"] == nil && cfg["protocol"] != nil {
			outbounds = []any{cfg}
		}
		for _, item := range outbounds {
			obj, _ := item.(map[string]any)
			if strings.EqualFold(strings.TrimSpace(fmt.Sprint(obj["protocol"])), "freedom") {
				if tag, ok := obj["tag"].(string); ok {
					directTags[strings.ToLower(strings.TrimSpace(tag))] = true
				}
			}
		}
	}
	type scope struct {
		out, bal []map[string]any
		tags     []string
	}
	var scopes []scope

	for _, cfg := range configs {
		startOut, startBal := len(res.Outbounds), len(res.Balancers)
		if _, ok := cfg["outbounds"]; ok {
			hasXrayShape = true
		} else if _, ok := cfg["protocol"]; ok {
			hasXrayShape = true
			cfg = map[string]any{"outbounds": []any{cfg}}
		}
		for _, item := range asArray(cfg["outbounds"]) {
			obj, ok := item.(map[string]any)
			if !ok {
				continue
			}
			proto := strings.ToLower(strings.TrimSpace(fmt.Sprint(obj["protocol"])))
			tag := strings.TrimSpace(fmt.Sprint(obj["tag"]))
			if proto == "" || proto == "<nil>" || isSystemXrayProtocol(proto) {
				continue
			}
			res.Report.Total++
			if hasInsecureTLS(obj) {
				res.Report.Skipped++
				if len(res.Report.Issues) < 100 {
					res.Report.Issues = append(res.Report.Issues, ImportIssue{Entry: res.Report.Total, Message: "Отключена проверка TLS (allowInsecure)"})
				}
				continue
			}
			if tag == "" || tag == "<nil>" {
				tag = fmt.Sprintf("%s-%d", proto, res.Report.Total)
			}
			// Xray uses the literal tag for selectors, fallbacks and dialerProxy.
			_, country := cleanShareTag(tag)
			normalized := normalizeXrayOutboundCase(obj)
			normalized["tag"] = tag
			normalized["protocol"] = proto
			if country != "" && normalized["country"] == nil {
				normalized["country"] = country
			}
			res.Outbounds = append(res.Outbounds, normalized)
			res.Report.Accepted++
		}

		if obs, ok := cfg["observatory"].(map[string]any); ok && len(obs) > 0 && res.Observatory == nil {
			res.Observatory = obs
		}
		if bobs, ok := cfg["burstObservatory"].(map[string]any); ok && len(bobs) > 0 && res.BurstObservatory == nil {
			res.BurstObservatory = bobs
		}
		if routing, ok := cfg["routing"].(map[string]any); ok {
			for _, item := range asArray(routing["balancers"]) {
				bal, ok := item.(map[string]any)
				if !ok {
					continue
				}
				cloned := cloneJSONMap(bal)
				tag := strings.TrimSpace(fmt.Sprint(cloned["tag"]))
				if tag == "" || tag == "<nil>" {
					continue
				}
				fb := strings.TrimSpace(fmt.Sprint(cloned["fallbackTag"]))
				if fb != "" && fb != "<nil>" && directTags[strings.ToLower(fb)] {
					cloned["fallbackTag"] = "block"
					res.Warnings = append(res.Warnings, fmt.Sprintf("Защита от утечки: fallbackTag %q в балансировщике %q заменён на \"block\"", fb, tag))
				}
				res.Balancers = append(res.Balancers, cloned)
			}
		}
		sc := scope{out: res.Outbounds[startOut:], bal: res.Balancers[startBal:]}
		for _, ob := range sc.out {
			sc.tags = append(sc.tags, ob["tag"].(string))
		}
		scopes = append(scopes, sc)
	}
	if !hasXrayShape {
		return SubscriptionPayloadResult{}, false
	}
	uniqueSubscriptionTags(res.Outbounds)
	for _, sc := range scopes {
		names := map[string]string{}
		for i, tag := range sc.tags {
			if _, seen := names[tag]; !seen {
				names[tag] = sc.out[i]["tag"].(string)
			}
		}
		rewrite := func(obj map[string]any, key string) {
			if tag, ok := obj[key].(string); ok && names[tag] != "" {
				obj[key] = names[tag]
			}
		}
		for _, out := range sc.out {
			ss, _ := out["streamSettings"].(map[string]any)
			sock, _ := ss["sockopt"].(map[string]any)
			rewrite(sock, "dialerProxy")
			proxy, _ := out["proxySettings"].(map[string]any)
			rewrite(proxy, "tag")
		}
		for _, bal := range sc.bal {
			rewrite(bal, "fallbackTag")
			selectors := asArray(bal["selector"])
			for i, v := range selectors {
				if tag, ok := v.(string); ok && names[tag] != "" {
					selectors[i] = names[tag]
				}
			}
		}
	}
	return res, true
}

func hasInsecureTLS(value any) bool {
	switch v := value.(type) {
	case map[string]any:
		for k, child := range v {
			if strings.EqualFold(k, "allowInsecure") && strings.EqualFold(fmt.Sprint(child), "true") || hasInsecureTLS(child) {
				return true
			}
		}
	case []any:
		for _, child := range v {
			if hasInsecureTLS(child) {
				return true
			}
		}
	}
	return false
}

// Reserve explicit names first, so a duplicate EU cannot take an existing EU-2.
func uniqueSubscriptionTags(outbounds []map[string]any) {
	next := make(map[string]int, len(outbounds))
	for _, ob := range outbounds {
		next[ob["tag"].(string)] = 1
	}
	for _, ob := range outbounds {
		tag := ob["tag"].(string)
		n := next[tag]
		if n == 1 {
			next[tag] = 2
			continue
		}
		for {
			candidate := tag + "-" + strconv.Itoa(n)
			n++
			if _, reserved := next[candidate]; !reserved {
				ob["tag"] = candidate
				next[candidate] = 2
				next[tag] = n
				break
			}
		}
	}
}

func cloneJSONMap(src map[string]any) map[string]any {
	raw, _ := json.Marshal(src)
	var dst map[string]any
	_ = json.Unmarshal(raw, &dst)
	if dst == nil {
		return map[string]any{}
	}
	return dst
}

func parseClashYAMLSubscription(body string) (SubscriptionPayloadResult, bool) {
	items := extractClashProxyMaps(body)
	if len(items) == 0 {
		return SubscriptionPayloadResult{}, false
	}
	res := SubscriptionPayloadResult{
		Format:    "clash_yaml",
		Outbounds: []map[string]any{},
		Report:    ImportReport{Total: len(items), Issues: []ImportIssue{}},
	}
	for idx, item := range items {
		outbound, err := clashProxyToXrayOutbound(item, idx+1)
		if err != nil {
			if len(res.Report.Issues) < 100 {
				res.Report.Issues = append(res.Report.Issues, ImportIssue{Entry: idx + 1, Message: err.Error()})
			}
			res.Report.Skipped++
			continue
		}
		res.Outbounds = append(res.Outbounds, outbound)
		res.Report.Accepted++
	}
	uniqueSubscriptionTags(res.Outbounds)
	return res, true
}

func extractClashProxyMaps(body string) []map[string]any {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	inProxies := false
	proxiesIndent := -1
	out := []map[string]any{}
	var current map[string]any
	type mapping struct {
		indent int
		fields map[string]any
	}
	var parents []mapping
	itemIndent := -1

	flush := func() {
		if current != nil && len(current) > 0 {
			out = append(out, current)
		}
		current = nil
		parents = parents[:0]
	}

	for _, rawLine := range lines {
		line := stripYAMLComment(rawLine)
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := countLeadingSpaces(line)
		trimmed := strings.TrimSpace(line)

		if !inProxies {
			if trimmed == "proxies:" {
				inProxies = true
				proxiesIndent = indent
			}
			continue
		}

		if indent <= proxiesIndent && !strings.HasPrefix(trimmed, "-") {
			break
		}

		if strings.HasPrefix(trimmed, "- ") || trimmed == "-" {
			if itemIndent >= 0 && indent > itemIndent {
				continue // A nested sequence is not another proxy.
			}
			itemIndent = indent
			flush()
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))
			if strings.HasPrefix(rest, "{") && strings.HasSuffix(rest, "}") {
				if parsed := parseYAMLFlowMap(rest); len(parsed) > 0 {
					out = append(out, parsed)
				}
				continue
			}
			current = map[string]any{}
			parents = append(parents, mapping{indent, current})
			trimmed = rest
			indent += 2
		}

		if current == nil {
			continue
		}
		for len(parents) > 1 && indent <= parents[len(parents)-1].indent {
			parents = parents[:len(parents)-1]
		}
		if k, v, ok := splitYAMLKV(trimmed); ok {
			fields := parents[len(parents)-1].fields
			if v == "" {
				child := map[string]any{}
				fields[k] = child
				parents = append(parents, mapping{indent, child})
			} else {
				fields[k] = parseYAMLScalarOrFlow(v)
			}
		}
	}
	flush()
	return out
}

func stripYAMLComment(line string) string {
	inSingle := false
	inDouble := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
		} else if ch == '"' && !inSingle {
			inDouble = !inDouble
		} else if ch == '#' && !inSingle && !inDouble {
			if i == 0 || line[i-1] == ' ' || line[i-1] == '\t' {
				return line[:i]
			}
		}
	}
	return line
}

func countLeadingSpaces(s string) int {
	n := 0
	for _, r := range s {
		if r == ' ' {
			n++
		} else if r == '\t' {
			n += 2
		} else {
			break
		}
	}
	return n
}

func splitYAMLKV(s string) (string, string, bool) {
	inSingle := false
	inDouble := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
		} else if ch == '"' && !inSingle {
			inDouble = !inDouble
		} else if ch == ':' && !inSingle && !inDouble {
			if i+1 == len(s) || s[i+1] == ' ' || s[i+1] == '\t' {
				key := unquoteYAML(strings.TrimSpace(s[:i]))
				val := strings.TrimSpace(s[i+1:])
				return key, val, key != ""
			}
		}
	}
	return "", "", false
}

func unquoteYAML(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			return s[1 : len(s)-1]
		}
	}
	return s
}

func parseYAMLScalarOrFlow(raw string) any {
	clean := strings.TrimSpace(raw)
	if strings.HasPrefix(clean, "{") && strings.HasSuffix(clean, "}") {
		return parseYAMLFlowMap(clean)
	}
	if strings.HasPrefix(clean, "[") && strings.HasSuffix(clean, "]") {
		inner := strings.TrimSpace(clean[1 : len(clean)-1])
		if inner == "" {
			return []any{}
		}
		parts := splitYAMLFlow(inner, ',')
		arr := make([]any, 0, len(parts))
		for _, p := range parts {
			arr = append(arr, parseYAMLScalarOrFlow(p))
		}
		return arr
	}
	if clean == "true" {
		return true
	}
	if clean == "false" {
		return false
	}
	if n, err := strconv.Atoi(clean); err == nil {
		return n
	}
	return unquoteYAML(clean)
}

func parseYAMLFlowMap(raw string) map[string]any {
	inner := strings.TrimSpace(raw)
	if strings.HasPrefix(inner, "{") && strings.HasSuffix(inner, "}") {
		inner = strings.TrimSpace(inner[1 : len(inner)-1])
	}
	out := map[string]any{}
	if inner == "" {
		return out
	}
	for _, entry := range splitYAMLFlow(inner, ',') {
		if k, v, ok := splitYAMLKV(strings.TrimSpace(entry)); ok {
			out[k] = parseYAMLScalarOrFlow(v)
		}
	}
	return out
}

func splitYAMLFlow(s string, sep byte) []string {
	parts := []string{}
	depth := 0
	inSingle := false
	inDouble := false
	start := 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
		} else if ch == '"' && !inSingle {
			inDouble = !inDouble
		} else if !inSingle && !inDouble {
			switch ch {
			case '{', '[':
				depth++
			case '}', ']':
				if depth > 0 {
					depth--
				}
			case sep:
				if depth == 0 {
					parts = append(parts, s[start:i])
					start = i + 1
				}
			}
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func clashString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			s := strings.TrimSpace(fmt.Sprint(v))
			if s != "" && s != "<nil>" {
				return s
			}
		}
	}
	return ""
}

func clashInt(m map[string]any, key string) int {
	switch v := m[key].(type) {
	case int:
		return v
	case float64:
		return int(v)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(v))
		return n
	}
	return 0
}

func clashBool(m map[string]any, key string) bool {
	switch v := m[key].(type) {
	case bool:
		return v
	case string:
		b, _ := strconv.ParseBool(strings.TrimSpace(v))
		return b
	}
	return false
}

func clashMap(m map[string]any, key string) map[string]any {
	v, _ := m[key].(map[string]any)
	return v
}

func clashProxyToXrayOutbound(item map[string]any, index int) (map[string]any, error) {
	kind := strings.ToLower(clashString(item, "type"))
	server := clashString(item, "server")
	port := clashInt(item, "port")
	if server == "" || port < 1 || port > 65535 {
		return nil, fmt.Errorf("Clash YAML: отсутствует server или port")
	}
	if clashBool(item, "skip-cert-verify") {
		return nil, fmt.Errorf("skip-cert-verify: true не поддерживается Xray; нужен валидный сертификат и SNI")
	}
	rawName := clashString(item, "name")
	tag, country := cleanShareTag(rawName)
	if tag == "" {
		tag = fmt.Sprintf("%s-%d", kind, index)
	}
	network := strings.ToLower(firstNonEmpty(clashString(item, "network"), "tcp"))
	if network == "splithttp" {
		network = "xhttp"
	}
	stream := map[string]any{"network": network}
	if network == "ws" {
		wsOpts := clashMap(item, "ws-opts")
		ws := map[string]any{"path": firstNonEmpty(clashString(wsOpts, "path"), "/")}
		if headers := clashMap(wsOpts, "headers"); headers != nil {
			if host := clashString(headers, "Host", "host"); host != "" {
				ws["headers"] = map[string]any{"Host": host}
			}
		}
		stream["wsSettings"] = ws
	} else if network == "grpc" {
		grpcOpts := clashMap(item, "grpc-opts")
		stream["grpcSettings"] = map[string]any{"serviceName": clashString(grpcOpts, "grpc-service-name", "serviceName")}
	} else if network == "xhttp" {
		xOpts := clashMap(item, "xhttp-opts")
		xhttp := map[string]any{"path": firstNonEmpty(clashString(xOpts, "path"), "/"), "mode": firstNonEmpty(clashString(xOpts, "mode"), "auto")}
		if host := clashString(xOpts, "host"); host != "" {
			xhttp["host"] = host
		}
		stream["xhttpSettings"] = xhttp
	}

	sni := clashString(item, "servername", "sni")
	fp := clashString(item, "client-fingerprint")
	realityOpts := clashMap(item, "reality-opts")
	if realityOpts != nil && clashString(realityOpts, "public-key") != "" {
		stream["security"] = "reality"
		stream["realitySettings"] = map[string]any{
			"serverName":  sni,
			"fingerprint": firstNonEmpty(fp, "chrome"),
			"publicKey":   clashString(realityOpts, "public-key"),
			"shortId":     clashString(realityOpts, "short-id"),
			"spiderX":     clashString(realityOpts, "spider-x"),
		}
	} else if clashBool(item, "tls") || kind == "trojan" {
		stream["security"] = "tls"
		tlsSettings := map[string]any{}
		if sni != "" {
			tlsSettings["serverName"] = sni
		}
		if fp != "" {
			tlsSettings["fingerprint"] = fp
		}
		stream["tlsSettings"] = tlsSettings
	}

	var outbound map[string]any
	switch kind {
	case "vless":
		uuid := clashString(item, "uuid")
		if uuid == "" {
			return nil, fmt.Errorf("Clash VLESS: отсутствует uuid")
		}
		user := map[string]any{"id": uuid, "encryption": "none"}
		if flow := clashString(item, "flow"); flow != "" {
			user["flow"] = flow
		}
		outbound = map[string]any{
			"tag":            tag,
			"protocol":       "vless",
			"settings":       map[string]any{"vnext": []any{map[string]any{"address": server, "port": port, "users": []any{user}}}},
			"streamSettings": stream,
		}
	case "vmess":
		uuid := clashString(item, "uuid")
		if uuid == "" {
			return nil, fmt.Errorf("Clash VMess: отсутствует uuid")
		}
		outbound = map[string]any{
			"tag":      tag,
			"protocol": "vmess",
			"settings": map[string]any{"vnext": []any{map[string]any{
				"address": server,
				"port":    port,
				"users":   []any{map[string]any{"id": uuid, "security": firstNonEmpty(clashString(item, "cipher"), "auto")}},
			}}},
			"streamSettings": stream,
		}
	case "trojan":
		pass := clashString(item, "password")
		if pass == "" {
			return nil, fmt.Errorf("Clash Trojan: отсутствует password")
		}
		outbound = map[string]any{
			"tag":            tag,
			"protocol":       "trojan",
			"settings":       map[string]any{"servers": []any{map[string]any{"address": server, "port": port, "password": pass}}},
			"streamSettings": stream,
		}
	case "ss", "shadowsocks":
		cipher := clashString(item, "cipher")
		pass := clashString(item, "password")
		if cipher == "" || pass == "" {
			return nil, fmt.Errorf("Clash Shadowsocks: отсутствует cipher или password")
		}
		outbound = map[string]any{
			"tag":      tag,
			"protocol": "shadowsocks",
			"settings": map[string]any{"servers": []any{map[string]any{"address": server, "port": port, "method": cipher, "password": pass}}},
		}
	default:
		return nil, fmt.Errorf("Clash YAML: протокол %q пока не поддерживается Xray-импортом", kind)
	}
	if country != "" {
		outbound["country"] = country
	}
	return outbound, nil
}

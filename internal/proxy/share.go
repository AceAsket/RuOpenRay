package proxy

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

func OutboundSummary(outbound map[string]any) map[string]any {
	address, portValue := "", any("")
	switch strings.ToLower(strings.TrimSpace(fmt.Sprint(outbound["protocol"]))) {
	case "vless", "vmess", "shadowsocks", "trojan", "socks", "http":
		if host, ok := getNested(outbound, "settings", "address").(string); ok {
			address, portValue = host, getNested(outbound, "settings", "port")
		}
	}
	if vnext := asArray(getNested(outbound, "settings", "vnext")); len(vnext) > 0 {
		if first, ok := vnext[0].(map[string]any); ok {
			address = fmt.Sprint(first["address"])
			portValue = first["port"]
		}
	}
	if servers := asArray(getNested(outbound, "settings", "servers")); len(servers) > 0 {
		if first, ok := servers[0].(map[string]any); ok {
			address = fmt.Sprint(first["address"])
			portValue = first["port"]
		}
	}
	tag := fmt.Sprint(outbound["tag"])
	summary := map[string]any{
		"tag": tag, "protocol": outbound["protocol"], "address": address, "port": portValue,
		"network":  firstNonEmpty(fmt.Sprint(getNested(outbound, "streamSettings", "network")), "tcp"),
		"security": firstNonEmpty(fmt.Sprint(getNested(outbound, "streamSettings", "security")), "none"),
	}
	country := ""
	if country := normalizedCountry(fmt.Sprint(outbound["country"])); country != "" {
		summary["country"] = country
	} else if country := normalizedCountry(fmt.Sprint(getNested(outbound, "meta", "country"))); country != "" {
		summary["country"] = country
	}
	if value, ok := summary["country"].(string); ok {
		country = value
	}
	if displayTag := cleanCountryPrefixedTag(tag, country); displayTag != "" && displayTag != tag {
		summary["displayTag"] = displayTag
	}
	return summary
}

func OutboundDisplayTag(outbound map[string]any) string {
	tag := fmt.Sprint(outbound["tag"])
	country := normalizedCountry(fmt.Sprint(outbound["country"]))
	if country == "" {
		country = normalizedCountry(fmt.Sprint(getNested(outbound, "meta", "country")))
	}
	return firstNonEmpty(cleanCountryPrefixedTag(tag, country), tag)
}

func CloneOutboundWithTag(outbound map[string]any, tag string) map[string]any {
	body, _ := json.Marshal(outbound)
	var cloned map[string]any
	_ = json.Unmarshal(body, &cloned)
	if cloned == nil {
		cloned = map[string]any{}
	}
	cloned["tag"] = tag
	return cloned
}

func CloneOutboundWithTagAndDialerProxy(outbound map[string]any, tag string, dialerProxy string) map[string]any {
	cloned := CloneOutboundWithTag(outbound, tag)
	dialerProxy = strings.TrimSpace(dialerProxy)
	if dialerProxy == "" {
		return cloned
	}
	stream, _ := cloned["streamSettings"].(map[string]any)
	if stream == nil {
		stream = map[string]any{}
		cloned["streamSettings"] = stream
	}
	sockopt, _ := stream["sockopt"].(map[string]any)
	if sockopt == nil {
		sockopt = map[string]any{}
		stream["sockopt"] = sockopt
	}
	sockopt["dialerProxy"] = dialerProxy
	return cloned
}

func ReplaceOutboundByTag(items []any, tag string, outbound map[string]any) []any {
	next := []any{}
	replaced := false
	for _, item := range items {
		object, ok := item.(map[string]any)
		if ok && fmt.Sprint(object["tag"]) == tag {
			if !replaced {
				next = append(next, outbound)
				replaced = true
			}
			continue
		}
		next = append(next, item)
	}
	if !replaced {
		next = append([]any{outbound}, next...)
	}
	return next
}

func DecodeSubscription(body string) []string {
	var links []string
	for _, entry := range SubscriptionEntries(body) {
		if regexp.MustCompile(`(?i)^(vless|vmess|trojan|ss)://`).MatchString(entry) {
			links = append(links, entry)
		}
	}
	return links
}

func ParseShareLink(raw string) (map[string]any, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("пустая ссылка для импорта")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errors.New("некорректный формат ссылки")
	}
	if u.Scheme == "vless" || u.Scheme == "trojan" {
		q, err := url.ParseQuery(u.RawQuery)
		if err != nil {
			return nil, errors.New("некорректная кодировка параметров ссылки")
		}
		if u.Hostname() == "" || u.User == nil || u.User.Username() == "" {
			return nil, errors.New("в ссылке отсутствует сервер или идентификатор подключения")
		}
		for _, key := range []string{"allowInsecure", "insecure"} {
			for _, value := range q[key] {
				enabled, err := strconv.ParseBool(value)
				if err != nil {
					return nil, fmt.Errorf("%s должен быть true/false или 1/0", key)
				}
				if enabled {
					return nil, errors.New("allowInsecure=true удалён из Xray; нужен действительный сертификат сервера и правильный SNI")
				}
			}
		}
		for _, key := range []string{"ech", "echConfigList", "fm", "pcs", "vcn"} {
			if q.Get(key) != "" {
				return nil, fmt.Errorf("параметр %s пока не поддерживается импортом; используйте проверенный JSON-конфиг", key)
			}
		}
		switch q.Get("type") {
		case "", "tcp", "raw", "grpc", "ws", "xhttp", "splithttp":
		default:
			return nil, errors.New("транспорт ссылки пока не поддерживается импортом")
		}
		switch q.Get("security") {
		case "", "none", "tls", "reality":
		default:
			return nil, errors.New("режим безопасности ссылки пока не поддерживается импортом")
		}
		var extra map[string]any
		if values, ok := q["extra"]; ok {
			if len(values) != 1 || len(q["type"]) != 1 || (q.Get("type") != "xhttp" && q.Get("type") != "splithttp") {
				return nil, errors.New("extra допустим только один раз для транспорта XHTTP")
			}
			if strings.TrimSpace(values[0]) != "" {
				extra, err = parseXHTTPExtra(values[0])
			}
			if err != nil {
				return nil, err
			}
		}
		if u.Scheme == "vless" {
			return parseVless(u, extra), nil
		}
		return parseTrojan(u, extra), nil
	}
	switch u.Scheme {
	case "ss":
		return parseSS(u)
	case "vmess":
		outbound, err := parseVMess(u)
		if err != nil {
			return nil, errors.New("некорректная ссылка VMess")
		}
		return outbound, nil
	default:
		return nil, errors.New("неподдерживаемый протокол ссылки")
	}
}

func tagFromURL(u *url.URL, fallback string) string {
	tag, _ := tagAndCountryFromURL(u, fallback)
	return tag
}

func tagAndCountryFromURL(u *url.URL, fallback string) (string, string) {
	if u.Fragment != "" {
		if value, err := url.QueryUnescape(u.Fragment); err == nil {
			tag, country := cleanShareTag(value)
			if tag != "" {
				return tag, country
			}
		}
	}
	return fallback, ""
}

func cleanShareTag(value string) (string, string) {
	tag := strings.TrimSpace(value)
	if tag == "" {
		return "", ""
	}
	country, rest := flagCountryPrefix(tag)
	if country != "" {
		tag = strings.TrimLeft(strings.TrimSpace(rest), " \t\r\n-_·|")
		tag = cleanCountryPrefixedTag(tag, country)
	}
	return tag, country
}

func cleanCountryPrefixedTag(tag string, country string) string {
	tag = strings.TrimSpace(tag)
	country = normalizedCountry(country)
	if tag == "" || country == "" {
		return tag
	}
	code := strings.ToLower(country)
	lower := strings.ToLower(tag)
	if !strings.HasPrefix(lower, code) {
		return tag
	}
	rest := tag[len(code):]
	if !hasCountryPrefix(rest, country) {
		return tag
	}
	return strings.TrimLeft(strings.TrimSpace(rest), " \t\r\n-_·|")
}

func hasCountryPrefix(value string, country string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	if lower == "" {
		return false
	}
	prefixes := []string{strings.ToLower(country)}
	if country == "FI" {
		prefixes = append(prefixes, "fin", "finnish")
	}
	for _, prefix := range prefixes {
		if lower == prefix {
			return true
		}
		if strings.HasPrefix(lower, prefix) {
			rest := strings.TrimPrefix(lower, prefix)
			if rest != "" && strings.ContainsRune("-_ .|·", []rune(rest)[0]) {
				return true
			}
		}
	}
	return false
}

func flagCountryPrefix(value string) (string, string) {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) < 2 || !isRegionalIndicator(runes[0]) || !isRegionalIndicator(runes[1]) {
		return "", ""
	}
	code := string([]rune{
		rune('A') + (runes[0] - 0x1F1E6),
		rune('A') + (runes[1] - 0x1F1E6),
	})
	return code, string(runes[2:])
}

func isRegionalIndicator(value rune) bool {
	return value >= 0x1F1E6 && value <= 0x1F1FF
}

func normalizedCountry(value string) string {
	country := strings.ToUpper(strings.TrimSpace(value))
	if matched, _ := regexp.MatchString(`^[A-Z]{2}$`, country); matched {
		return country
	}
	return ""
}

func applyOutboundCountry(outbound map[string]any, country string) {
	if country = normalizedCountry(country); country != "" {
		outbound["country"] = country
	}
}

func parseVless(u *url.URL, extra map[string]any) map[string]any {
	q := u.Query()
	tag, country := tagAndCountryFromURL(u, "vless-out")
	user := map[string]any{"id": u.User.Username(), "encryption": firstNonEmpty(q.Get("encryption"), "none")}
	if flow := q.Get("flow"); flow != "" {
		user["flow"] = flow
	}
	stream := shareStreamSettings(u, "none", extra)
	outbound := map[string]any{
		"tag": tag, "protocol": "vless",
		"settings":       map[string]any{"vnext": []any{map[string]any{"address": u.Hostname(), "port": port(u, 443), "users": []any{user}}}},
		"streamSettings": stream,
	}
	applyOutboundCountry(outbound, country)
	if strings.EqualFold(q.Get("mux"), "true") || q.Get("mux") == "1" {
		mux := map[string]any{"enabled": true}
		if concurrency := q.Get("muxConcurrency"); concurrency != "" {
			if value, err := strconv.Atoi(concurrency); err == nil {
				mux["concurrency"] = value
			}
		}
		outbound["mux"] = mux
	}
	return outbound
}

// shareStreamSettings is shared by VLESS and Trojan subscription imports.
func shareStreamSettings(u *url.URL, defaultSecurity string, extra map[string]any) map[string]any {
	q := u.Query()
	network := firstNonEmpty(q.Get("type"), "tcp")
	security := firstNonEmpty(q.Get("security"), defaultSecurity)
	stream := map[string]any{"network": network, "security": security}
	serverName := firstNonEmpty(q.Get("sni"), q.Get("peer"), u.Hostname())
	if security == "tls" {
		tls := map[string]any{"serverName": serverName}
		if fingerprint := q.Get("fp"); fingerprint != "" {
			tls["fingerprint"] = fingerprint
		}
		var alpn []string
		for _, value := range strings.Split(q.Get("alpn"), ",") {
			if value = strings.TrimSpace(value); value != "" {
				alpn = append(alpn, value)
			}
		}
		if len(alpn) == 0 && network == "grpc" {
			alpn = []string{"h2"}
		}
		if len(alpn) > 0 {
			tls["alpn"] = alpn
		}
		if value := firstNonEmpty(q.Get("allowInsecure"), q.Get("insecure")); value != "" {
			if enabled, err := strconv.ParseBool(value); err == nil {
				tls["allowInsecure"] = enabled
			}
		}
		stream["tlsSettings"] = tls
	}
	if security == "reality" {
		reality := map[string]any{
			"serverName": serverName, "publicKey": q.Get("pbk"), "shortId": q.Get("sid"),
		}
		if fingerprint := q.Get("fp"); fingerprint != "" {
			reality["fingerprint"] = fingerprint
		}
		if spiderX := q.Get("spx"); spiderX != "" {
			reality["spiderX"] = spiderX
		}
		stream["realitySettings"] = reality
	}
	switch network {
	case "grpc":
		grpc := map[string]any{"serviceName": q.Get("serviceName"), "multiMode": q.Get("mode") == "multi"}
		if authority := q.Get("authority"); authority != "" {
			grpc["authority"] = authority
		}
		stream["grpcSettings"] = grpc
	case "ws":
		ws := map[string]any{"path": firstNonEmpty(q.Get("path"), "/")}
		if host := q.Get("host"); host != "" {
			ws["headers"] = map[string]any{"Host": host}
		}
		stream["wsSettings"] = ws
	case "xhttp", "splithttp":
		xhttp := map[string]any{"path": firstNonEmpty(q.Get("path"), "/"), "mode": firstNonEmpty(q.Get("mode"), "auto")}
		if host := q.Get("host"); host != "" {
			xhttp["host"] = host
		}
		if extra != nil {
			xhttp["extra"] = extra
		}
		stream["xhttpSettings"] = xhttp
	}
	if fragment := strings.TrimSpace(q.Get("fragment")); fragment != "" {
		stream["sockopt"] = map[string]any{"dialerProxy": FragmentOutboundTag(fragment)}
	}
	return stream
}

const FragmentTagPrefix = "ruopenray-fragment-"

func FragmentOutboundTag(raw string) string {
	encoded := base64.RawURLEncoding.EncodeToString([]byte(strings.TrimSpace(raw)))
	return FragmentTagPrefix + encoded
}

func FragmentOutboundFromTag(tag string) (map[string]any, bool) {
	if !strings.HasPrefix(tag, FragmentTagPrefix) {
		return nil, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(tag, FragmentTagPrefix))
	if err != nil {
		return nil, false
	}
	parts := strings.SplitN(strings.TrimSpace(string(raw)), ",", 3)
	length := "100-200"
	interval := "10-20"
	packets := "tlshello"
	if len(parts) > 0 && strings.TrimSpace(parts[0]) != "" {
		length = strings.TrimSpace(parts[0])
	}
	if len(parts) > 1 && strings.TrimSpace(parts[1]) != "" {
		interval = strings.TrimSpace(parts[1])
	}
	if len(parts) > 2 && strings.TrimSpace(parts[2]) != "" {
		packets = strings.TrimSpace(parts[2])
	}
	return map[string]any{
		"tag":      tag,
		"protocol": "freedom",
		"settings": map[string]any{"fragment": map[string]any{
			"length":   length,
			"interval": interval,
			"packets":  packets,
		}},
	}, true
}

func parseTrojan(u *url.URL, extra map[string]any) map[string]any {
	password := u.User.Username()
	if suffix, ok := u.User.Password(); ok {
		password += ":" + suffix
	}
	tag, country := tagAndCountryFromURL(u, "trojan-out")
	outbound := map[string]any{
		"tag": tag, "protocol": "trojan",
		"settings":       map[string]any{"servers": []any{map[string]any{"address": u.Hostname(), "port": port(u, 443), "password": password}}},
		"streamSettings": shareStreamSettings(u, "tls", extra),
	}
	applyOutboundCountry(outbound, country)
	return outbound
}

func decodeBase64Flexible(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	for _, enc := range []*base64.Encoding{
		base64.RawURLEncoding,
		base64.URLEncoding,
		base64.RawStdEncoding,
		base64.StdEncoding,
	} {
		if decoded, err := enc.DecodeString(raw); err == nil {
			return decoded, nil
		}
	}
	return nil, errors.New("invalid base64")
}

func parseSS(u *url.URL) (map[string]any, error) {
	q := u.Query()
	tag, country := tagAndCountryFromURL(u, "ss-out")
	address := strings.TrimSpace(u.Hostname())
	portNum := port(u, 443)
	method := strings.TrimSpace(q.Get("method"))
	password := ""

	if u.User != nil {
		if pw, hasPw := u.User.Password(); hasPw {
			method = strings.TrimSpace(u.User.Username())
			password = pw
		} else {
			userInfo := strings.TrimSpace(u.User.Username())
			if decoded, err := decodeBase64Flexible(userInfo); err == nil {
				if parts := strings.SplitN(string(decoded), ":", 2); len(parts) == 2 && strings.TrimSpace(parts[0]) != "" && parts[1] != "" {
					method = strings.TrimSpace(parts[0])
					password = parts[1]
				}
			}
			if password == "" && userInfo != "" {
				password = userInfo
				if method == "" {
					method = "2022-blake3-aes-128-gcm"
				}
			}
		}
	} else {
		rawBody := strings.TrimLeft(u.Opaque+u.Host+u.Path, "/")
		decoded, err := decodeBase64Flexible(rawBody)
		if err != nil {
			return nil, errors.New("некорректная ссылка Shadowsocks")
		}
		text := string(decoded)
		at := strings.LastIndex(text, "@")
		if at <= 0 || at+1 >= len(text) {
			return nil, errors.New("некорректная ссылка Shadowsocks")
		}
		creds := strings.SplitN(text[:at], ":", 2)
		if len(creds) != 2 || strings.TrimSpace(creds[0]) == "" || creds[1] == "" {
			return nil, errors.New("в ссылке Shadowsocks отсутствует метод шифрования или пароль")
		}
		host, portStr, splitErr := net.SplitHostPort(text[at+1:])
		if splitErr != nil || strings.TrimSpace(host) == "" {
			return nil, errors.New("в ссылке Shadowsocks отсутствует сервер или порт")
		}
		parsedPort, convErr := strconv.Atoi(portStr)
		if convErr != nil || parsedPort < 1 || parsedPort > 65535 {
			return nil, errors.New("некорректный порт в ссылке Shadowsocks")
		}
		method = strings.TrimSpace(creds[0])
		password = creds[1]
		address = strings.TrimSpace(host)
		portNum = parsedPort
	}

	if address == "" || method == "" || password == "" || portNum < 1 || portNum > 65535 {
		return nil, errors.New("в ссылке Shadowsocks отсутствуют обязательные параметры подключения")
	}

	outbound := map[string]any{
		"tag": tag, "protocol": "shadowsocks",
		"settings": map[string]any{"servers": []any{map[string]any{
			"address": address, "port": portNum, "method": method, "password": password,
		}}},
	}
	applyOutboundCountry(outbound, country)
	return outbound, nil
}

func parseVMess(u *url.URL) (map[string]any, error) {
	body := strings.TrimLeft(u.Opaque+u.Host+u.Path, "/")
	decoded, err := base64.RawStdEncoding.DecodeString(body)
	if err != nil {
		decoded, err = base64.StdEncoding.DecodeString(body)
	}
	if err != nil {
		return nil, err
	}
	var raw map[string]any
	if err := json.Unmarshal(decoded, &raw); err != nil {
		return nil, err
	}
	tag, country := cleanShareTag(firstNonEmpty(fmt.Sprint(raw["ps"]), "vmess-out"))
	tag = firstNonEmpty(tag, "vmess-out")
	outbound := map[string]any{
		"tag": tag, "protocol": "vmess",
		"settings": map[string]any{"vnext": []any{map[string]any{
			"address": raw["add"], "port": number(raw["port"], 443),
			"users": []any{map[string]any{"id": raw["id"], "alterId": number(raw["aid"], 0), "security": firstNonEmpty(fmt.Sprint(raw["scy"]), "auto")}},
		}}},
		"streamSettings": map[string]any{"network": firstNonEmpty(fmt.Sprint(raw["net"]), "tcp"), "security": firstNonEmpty(fmt.Sprint(raw["tls"]), "none")},
	}
	applyOutboundCountry(outbound, country)
	return outbound, nil
}

func asArray(value any) []any {
	items, _ := value.([]any)
	return items
}

func getNested(root map[string]any, path ...string) any {
	var current any = root
	for _, key := range path {
		object, ok := current.(map[string]any)
		if !ok {
			return nil
		}
		current = object[key]
	}
	return current
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" && value != "<nil>" {
			return value
		}
	}
	return ""
}

func port(u *url.URL, fallback int) int {
	return number(u.Port(), fallback)
}

func number(value any, fallback int) int {
	switch typed := value.(type) {
	case int:
		return typed
	case float64:
		return int(typed)
	case string:
		var out int
		if _, err := fmt.Sscanf(strings.TrimSpace(typed), "%d", &out); err == nil {
			return out
		}
	}
	return fallback
}

package main

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

type doctorCheck struct {
	ID        string `json:"id"`
	Category  string `json:"category"`
	Title     string `json:"title"`
	Status    string `json:"status"` // "ok", "warn", "fail"
	Detail    string `json:"detail"`
	FixLabel  string `json:"fixLabel,omitempty"`
	FixAction string `json:"fixAction,omitempty"`
}

func (s *serverState) runDoctorChecks() map[string]any {
	checks := make([]doctorCheck, 0, 10)
	now := time.Now()

	// 1. Xray core binary & running state
	svc := s.serviceStatus()
	core := s.coreStatus()
	coreAvail := boolPayload(core, "available", false)
	svcRunning := boolPayload(svc, "running", false)
	switch {
	case !coreAvail:
		checks = append(checks, doctorCheck{
			ID:        "xray-service",
			Category:  "core",
			Title:     "Ядро Xray-core",
			Status:    "fail",
			Detail:    "Бинарник Xray не найден на роутере. Установите ядро в разделе «Обновления».",
			FixLabel:  "Установить Xray",
			FixAction: "jump:settings/updates",
		})
	case !svcRunning:
		checks = append(checks, doctorCheck{
			ID:        "xray-service",
			Category:  "core",
			Title:     "Сервис Xray",
			Status:    "fail",
			Detail:    "Xray установлен, но сейчас остановлен — туннели и маршрутизация не работают.",
			FixLabel:  "Запустить Xray",
			FixAction: "fix:start-xray",
		})
	default:
		ver := strings.TrimSpace(fmt.Sprint(core["version"]))
		if ver == "" || ver == "<nil>" {
			ver = "установлен"
		}
		checks = append(checks, doctorCheck{
			ID:       "xray-service",
			Category: "core",
			Title:    "Сервис Xray",
			Status:   "ok",
			Detail:   fmt.Sprintf("Сервис запущен (Xray %s).", ver),
		})
	}

	// 2. Active Xray configuration & proxy outbounds
	cfg, cfgErr := s.readActiveConfig()
	proxyCount := 0
	rulesCount := 0
	hasLegacyAwgMark := false
	hasEncryptedXrayDNS := false
	hasPlainXrayDNS := false
	if cfgErr != nil {
		checks = append(checks, doctorCheck{
			ID:        "xray-config",
			Category:  "core",
			Title:     "Конфигурация Xray",
			Status:    "fail",
			Detail:    "Не удалось прочитать активный config.json: " + cfgErr.Error(),
			FixLabel:  "Открыть профили",
			FixAction: "jump:profiles",
		})
	} else {
		for _, item := range anySlice(cfg["outbounds"]) {
			ob, _ := item.(map[string]any)
			proto := strings.ToLower(strings.TrimSpace(fmt.Sprint(ob["protocol"])))
			tag := strings.TrimSpace(fmt.Sprint(ob["tag"]))
			if proto != "" && proto != "freedom" && proto != "blackhole" && proto != "dns" {
				proxyCount++
			}
			if tag == "out-amnezia" {
				if ss, ok := ob["streamSettings"].(map[string]any); ok {
					if so, ok := ss["sockopt"].(map[string]any); ok {
						if markNum, ok := so["mark"].(float64); ok && int(markNum) == 20992 {
							hasLegacyAwgMark = true
						}
					}
				}
			}
		}
		if routing, ok := cfg["routing"].(map[string]any); ok {
			rulesCount = len(anySlice(routing["rules"]))
		}
		if dnsObj, ok := cfg["dns"].(map[string]any); ok {
			for _, item := range anySlice(dnsObj["servers"]) {
				addr := ""
				switch v := item.(type) {
				case string:
					addr = strings.TrimSpace(v)
				case map[string]any:
					addr = strings.TrimSpace(fmt.Sprint(v["address"]))
				}
				if addr == "" || addr == "<nil>" || addr == "localhost" || addr == "fakedns" {
					continue
				}
				lower := strings.ToLower(addr)
				if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "https+local://") || strings.HasPrefix(lower, "tls://") || strings.HasPrefix(lower, "tcp://") || strings.HasPrefix(lower, "quic://") {
					hasEncryptedXrayDNS = true
				} else {
					hasPlainXrayDNS = true
				}
			}
		}
		if proxyCount == 0 {
			checks = append(checks, doctorCheck{
				ID:        "xray-config",
				Category:  "core",
				Title:     "Прокси-серверы в конфиге",
				Status:    "warn",
				Detail:    "В активном конфиге нет ни одного proxy-выхода (VLESS/VMess/Trojan/WARP).",
				FixLabel:  "Добавить сервер",
				FixAction: "jump:servers/list",
			})
		} else {
			checks = append(checks, doctorCheck{
				ID:       "xray-config",
				Category: "core",
				Title:    "Конфигурация Xray",
				Status:   "ok",
				Detail:   fmt.Sprintf("Валидный JSON: %d proxy-выход(ов), %d правил маршрутизации.", proxyCount, rulesCount),
			})
		}
	}

	// 3. Firewall LAN interception
	fw := s.firewallStatus()
	fwActive := boolPayload(fw, "active", false)
	fwMode := strings.ToUpper(strings.TrimSpace(fmt.Sprint(fw["routerMode"])))
	if fwMode == "" || fwMode == "<NIL>" {
		fwMode = "TPROXY"
	}
	deviceMode := strings.TrimSpace(fmt.Sprint(fw["deviceMode"]))
	devicesCount := len(anySlice(fw["devices"]))
	if list, ok := fw["devices"].([]string); ok {
		devicesCount = len(list)
	}
	switch {
	case !fwActive:
		checks = append(checks, doctorCheck{
			ID:        "lan-intercept",
			Category:  "network",
			Title:     "Перехват трафика LAN",
			Status:    "warn",
			Detail:    "Перехват LAN в nftables выключен — устройства сети идут в WAN напрямую, минуя Xray.",
			FixLabel:  "Настроить перехват",
			FixAction: "jump:routing/intercept",
		})
	case deviceMode == "selected" && devicesCount == 0:
		ksNote := ""
		if boolPayload(fw, "killSwitch", false) {
			ksNote = " (активен только Kill Switch)"
		}
		checks = append(checks, doctorCheck{
			ID:        "lan-intercept",
			Category:  "network",
			Title:     "Список выбранных устройств",
			Status:    "fail",
			Detail:    fmt.Sprintf("Включён режим «только выбранные устройства», но список пуст — обычный трафик LAN не перехватывается%s.", ksNote),
			FixLabel:  "Выбрать устройства",
			FixAction: "jump:routing/intercept",
		})
	default:
		scope := "вся сеть LAN"
		if deviceMode == "selected" {
			scope = fmt.Sprintf("выбранные устройства (%d)", devicesCount)
		} else if deviceMode == "exclude" && devicesCount > 0 {
			scope = fmt.Sprintf("вся LAN кроме %d искл.", devicesCount)
		}
		checks = append(checks, doctorCheck{
			ID:       "lan-intercept",
			Category: "network",
			Title:    "Перехват трафика LAN",
			Status:   "ok",
			Detail:   fmt.Sprintf("Активен (%s): %s.", fwMode, scope),
		})
	}

	// 4. Foreign TPROXY / REDIRECT conflict in PREROUTING
	foreignTables := s.detectForeignPreroutingInterceptors()
	if len(foreignTables) > 0 {
		checks = append(checks, doctorCheck{
			ID:        "foreign-tproxy",
			Category:  "network",
			Title:     "Конфликт стороннего TPROXY / REDIRECT",
			Status:    "warn",
			Detail:    fmt.Sprintf("В PREROUTING найдены сторонние правила перехвата в таблицах: %s. Они могут перехватывать пакеты вместо или до RuOpenRay.", strings.Join(foreignTables, ", ")),
			FixLabel:  "Открыть карту firewall",
			FixAction: "jump:routing/map",
		})
	} else {
		checks = append(checks, doctorCheck{
			ID:       "foreign-tproxy",
			Category: "network",
			Title:    "Сторонние перехватчики nftables",
			Status:   "ok",
			Detail:   "Конфликтующих сторонних TPROXY/REDIRECT таблиц в PREROUTING не обнаружено.",
		})
	}

	// 5. DNS path & leak hygiene
	lanDNS := s.lanDNSUpstreamStatus(nil)
	dnsConflict := boolPayload(lanDNS, "dnsPortConflict", false)
	adguardLan := boolPayload(lanDNS, "adguardLanActive", false)
	switch {
	case dnsConflict:
		checks = append(checks, doctorCheck{
			ID:        "dns-health",
			Category:  "dns",
			Title:     "Конфликт DNS-порта",
			Status:    "fail",
			Detail:    "Обнаружен конфликт порта DNS на роутере — клиенты могут терять разрешение имён.",
			FixLabel:  "Открыть LAN DNS",
			FixAction: "jump:dns/lan",
		})
	case !hasEncryptedXrayDNS && !adguardLan:
		detail := "В Xray не настроены шифрованные DoH/DoT/TCP DNS-серверы — запросы имён могут быть видны провайдеру."
		if hasPlainXrayDNS {
			detail = "Используется только незашифрованный UDP DNS — добавьте DoH-сервер (можно подобрать через Замер скорости DNS)."
		}
		checks = append(checks, doctorCheck{
			ID:        "dns-health",
			Category:  "dns",
			Title:     "Защита DNS-запросов",
			Status:    "warn",
			Detail:    detail,
			FixLabel:  "Настроить DNS",
			FixAction: "jump:dns/servers",
		})
	default:
		note := "Используется шифрованный DNS в Xray."
		if adguardLan {
			note = "Активен AdGuard Home для LAN-клиентов."
		}
		checks = append(checks, doctorCheck{
			ID:       "dns-health",
			Category: "dns",
			Title:    "Защита DNS-запросов",
			Status:   "ok",
			Detail:   note,
		})
	}

	// 6. Geo databases presence & freshness
	geo := s.geoStatus()
	filesMap, _ := geo["files"].(map[string]any)
	geoipInfo, _ := filesMap["geoip.dat"].(map[string]any)
	geositeInfo, _ := filesMap["geosite.dat"].(map[string]any)
	geoipExists := boolPayload(geoipInfo, "exists", false)
	geositeExists := boolPayload(geositeInfo, "exists", false)
	if !geoipExists || !geositeExists {
		checks = append(checks, doctorCheck{
			ID:        "geo-databases",
			Category:  "network",
			Title:     "Geo-базы (geoip / geosite)",
			Status:    "warn",
			Detail:    "Не найдены geoip.dat или geosite.dat — правила с geosite:/geoip: не смогут работать.",
			FixLabel:  "Открыть Geo-базы",
			FixAction: "jump:routing/geo",
		})
	} else {
		stale := false
		for _, info := range []map[string]any{geoipInfo, geositeInfo} {
			if rawMod, ok := info["modifiedAt"].(string); ok {
				if parsed, err := time.Parse(time.RFC3339, rawMod); err == nil && now.Sub(parsed) > 30*24*time.Hour {
					stale = true
				}
			}
		}
		if stale {
			checks = append(checks, doctorCheck{
				ID:        "geo-databases",
				Category:  "network",
				Title:     "Актуальность Geo-баз",
				Status:    "warn",
				Detail:    "Файлы geoip.dat / geosite.dat не обновлялись более 30 дней.",
				FixLabel:  "Обновить Geo-базы",
				FixAction: "jump:routing/geo",
			})
		} else {
			checks = append(checks, doctorCheck{
				ID:       "geo-databases",
				Category: "network",
				Title:    "Geo-базы (geoip / geosite)",
				Status:   "ok",
				Detail:   "Обе базы установлены и актуальны.",
			})
		}
	}

	// 7. AmneziaWG legacy mark check
	if hasLegacyAwgMark {
		checks = append(checks, doctorCheck{
			ID:        "amnezia-mark",
			Category:  "network",
			Title:     "Метка AmneziaWG (out-amnezia)",
			Status:    "warn",
			Detail:    "В out-amnezia найдена устаревшая метка 20992 вместо 0x52000000 — трафик через AWG может не уходить в туннель.",
			FixLabel:  "Обновить в AmneziaWG",
			FixAction: "jump:amnezia",
		})
	} else {
		checks = append(checks, doctorCheck{
			ID:       "amnezia-mark",
			Category: "network",
			Title:    "Метка AmneziaWG",
			Status:   "ok",
			Detail:   "Устаревших меток fwmark в out-amnezia не найдено.",
		})
	}

	// 8. System clock sanity (critical for TLS/Reality)
	if now.Year() < 2025 {
		checks = append(checks, doctorCheck{
			ID:        "system-clock",
			Category:  "system",
			Title:     "Системное время роутера",
			Status:    "fail",
			Detail:    fmt.Sprintf("Системные часы сбиты (%s) — TLS и VLESS Reality будут отклоняться из-за расхождения времени.", now.Format(time.RFC3339)),
			FixLabel:  "Синхронизировать NTP",
			FixAction: "fix:sync-ntp",
		})
	} else {
		checks = append(checks, doctorCheck{
			ID:       "system-clock",
			Category: "system",
			Title:    "Системное время (NTP)",
			Status:   "ok",
			Detail:   fmt.Sprintf("Часы роутера в норме (%s UTC).", now.UTC().Format("2006-01-02 15:04")),
		})
	}

	// 9. Flash storage headroom
	storage := s.storageReport()
	fsMap, _ := storage["filesystem"].(map[string]any)
	freeBytes := int64(0)
	switch v := fsMap["freeBytes"].(type) {
	case int64:
		freeBytes = v
	case uint64:
		freeBytes = int64(v)
	case float64:
		freeBytes = int64(v)
	}
	if freeBytes > 0 && freeBytes < 8*1024*1024 {
		checks = append(checks, doctorCheck{
			ID:        "storage-space",
			Category:  "system",
			Title:     "Свободное место на flash",
			Status:    "warn",
			Detail:    fmt.Sprintf("На разделе данных осталось менее 8 МБ (%d КБ) — очистите старые бэкапы или логи.", freeBytes/1024),
			FixLabel:  "Открыть хранилище",
			FixAction: "jump:settings/storage",
		})
	} else {
		checks = append(checks, doctorCheck{
			ID:       "storage-space",
			Category: "system",
			Title:    "Хранилище роутера",
			Status:   "ok",
			Detail:   "Свободного места достаточно для обновлений и резервных копий.",
		})
	}

	// 10. Default password hygiene
	if s.isDefaultPassword() {
		checks = append(checks, doctorCheck{
			ID:        "default-password",
			Category:  "security",
			Title:     "Пароль веб-панели",
			Status:    "warn",
			Detail:    "Используется стандартный пароль admin — рекомендуем сменить его в разделе «Доступ и токены».",
			FixLabel:  "Сменить пароль",
			FixAction: "jump:settings/security",
		})
	} else {
		checks = append(checks, doctorCheck{
			ID:       "default-password",
			Category: "security",
			Title:    "Пароль веб-панели",
			Status:   "ok",
			Detail:   "Задан пользовательский пароль доступа к панели.",
		})
	}

	okCount, warnCount, failCount := 0, 0, 0
	for _, c := range checks {
		switch c.Status {
		case "ok":
			okCount++
		case "warn":
			warnCount++
		case "fail":
			failCount++
		}
	}
	total := len(checks)
	score := 100
	if total > 0 {
		rawScore := (okCount*100 + warnCount*55) / total
		if rawScore < 0 {
			rawScore = 0
		}
		if rawScore > 100 {
			rawScore = 100
		}
		score = rawScore
	}
	return map[string]any{
		"ok":        true,
		"checkedAt": now.UTC().Format(time.RFC3339),
		"score":     score,
		"summary": map[string]int{
			"ok":    okCount,
			"warn":  warnCount,
			"fail":  failCount,
			"total": total,
		},
		"checks": checks,
	}
}

func (s *serverState) detectForeignPreroutingInterceptors() []string {
	snap := s.firewallMapSnapshot()
	if snap["ok"] != true {
		return nil
	}
	chains, _ := snap["chains"].([]map[string]any)
	if len(chains) == 0 {
		if rawList, ok := snap["chains"].([]any); ok {
			for _, item := range rawList {
				if m, ok := item.(map[string]any); ok {
					chains = append(chains, m)
				}
			}
		}
	}
	seen := map[string]bool{}
	tables := []string{}
	for _, ch := range chains {
		hook := strings.ToLower(strings.TrimSpace(fmt.Sprint(ch["hook"])))
		tbl := strings.TrimSpace(fmt.Sprint(ch["table"]))
		if hook != "prerouting" || tbl == "" || tbl == "ruopenray" || seen[tbl] {
			continue
		}
		for _, ruleAny := range anySlice(ch["rules"]) {
			rule, _ := ruleAny.(map[string]any)
			for _, exprAny := range anySlice(rule["expr"]) {
				expr, _ := exprAny.(map[string]any)
				if _, ok := expr["tproxy"]; ok {
					seen[tbl] = true
					tables = append(tables, tbl)
					break
				}
				if redir, ok := expr["redirect"].(map[string]any); ok {
					port := strings.TrimSpace(fmt.Sprint(redir["port"]))
					if port != "53" && port != "10536" {
						seen[tbl] = true
						tables = append(tables, tbl)
						break
					}
				}
			}
			if seen[tbl] {
				break
			}
		}
	}
	return tables
}

func (s *serverState) applyDoctorFix(action string) map[string]any {
	switch strings.TrimSpace(action) {
	case "fix:start-xray":
		res := s.serviceAction("start")
		ok := res["ok"] == true
		msg := "Сервис Xray запущен."
		if !ok {
			msg = "Не удалось запустить Xray: " + strings.TrimSpace(fmt.Sprint(res["stderr"]))
		}
		return map[string]any{
			"ok":      ok,
			"message": msg,
			"result":  res,
			"doctor":  s.runDoctorChecks(),
		}
	case "fix:sync-ntp":
		res := runTimeout(8*time.Second, "/etc/init.d/sysntpd", "restart")
		ok := res["ok"] == true
		msg := "Запущена синхронизация времени (sysntpd)."
		if !ok {
			msg = "Не удалось перезапустить sysntpd: " + strings.TrimSpace(fmt.Sprint(res["stderr"]))
		}
		return map[string]any{
			"ok":      ok,
			"message": msg,
			"result":  res,
			"doctor":  s.runDoctorChecks(),
		}
	default:
		return map[string]any{"ok": false, "error": "Неизвестное автоисправление Доктора"}
	}
}

func (s *serverState) supportSummaryPayload() map[string]any {
	doctor := s.runDoctorChecks()
	cfgSummary := map[string]any{"readable": false}
	if cfg, err := s.readActiveConfig(); err == nil {
		protos := map[string]int{}
		for _, item := range anySlice(cfg["outbounds"]) {
			ob, _ := item.(map[string]any)
			p := strings.ToLower(strings.TrimSpace(fmt.Sprint(ob["protocol"])))
			if p != "" && p != "<nil>" {
				protos[p]++
			}
		}
		rulesCount := 0
		balancersCount := 0
		if routing, ok := cfg["routing"].(map[string]any); ok {
			rulesCount = len(anySlice(routing["rules"]))
			balancersCount = len(anySlice(routing["balancers"]))
		}
		cfgSummary = map[string]any{
			"readable":         true,
			"outboundsByProto": protos,
			"rulesCount":       rulesCount,
			"balancersCount":   balancersCount,
		}
	}
	return map[string]any{
		"ok":          true,
		"generatedAt": time.Now().UTC().Format(time.RFC3339),
		"appVersion":  appVersion,
		"asset":       ruOpenRayAssetName(),
		"redacted":    true,
		"doctor":      doctor,
		"config":      cfgSummary,
		"firewall":    redactDiagnosticAny(s.firewallStatus(), nil, "", ""),
		"lanDns":      redactDiagnosticAny(s.lanDNSUpstreamStatus(nil), nil, "", ""),
		"warp":        redactDiagnosticAny(s.warpStatusMap(), nil, "", ""),
		"geo":         s.geoStatus(),
		"storage":     s.storageReport(),
	}
}

func (s *serverState) handleDoctorAPI(w http.ResponseWriter, r *http.Request, subpath string) {
	switch {
	case subpath == "" && r.Method == http.MethodGet:
		writeJSON(w, 200, s.runDoctorChecks())
	case subpath == "/fix" && r.Method == http.MethodPost:
		payload, err := readJSON(w, r)
		if err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		action := trimmedPayloadString(payload, "action")
		res := s.applyDoctorFix(action)
		s.recordAudit(r, "doctor-fix", res["ok"] == true, action)
		writeJSON(w, 200, res)
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "Неизвестный маршрут Doctor API"})
	}
}

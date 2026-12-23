package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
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
	svc := s.cachedXrayServiceStatus()
	if m := s.xrayPressure(svc); m != nil {
		checks = append(checks, pressureCheck(m))
	}
	coreVer := s.cachedXrayVersion()
	coreAvail := boolPayload(coreVer, "ok", false)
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
		stdout, _ := coreVer["stdout"].(string)
		ver := firstLine(stdout, "установлен")
		checks = append(checks, doctorCheck{
			ID:       "xray-service",
			Category: "core",
			Title:    "Сервис Xray",
			Status:   "ok",
			Detail:   fmt.Sprintf("Сервис запущен (%s).", ver),
		})
	}

	// 2. Active Xray configuration & proxy outbounds
	cfg, cfgErr := s.readActiveConfig()
	proxyCount := 0
	rulesCount := 0
	hasLegacyAwgMark := false
	hasEncryptedXrayDNS := false
	hasPlainXrayDNS := false
	unsupportedDoTAddrs := []string{}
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
				if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "https+local://") || strings.HasPrefix(lower, "quic://") || strings.HasPrefix(lower, "quic+local://") {
					hasEncryptedXrayDNS = true
				} else if strings.HasPrefix(lower, "tls://") {
					unsupportedDoTAddrs = append(unsupportedDoTAddrs, addr)
					hasPlainXrayDNS = true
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

	// 4. Foreign TPROXY / REDIRECT conflict in PREROUTING (including jump/goto child chains)
	foreignTables, nftChecked := s.detectForeignPreroutingInterceptors()
	switch {
	case !nftChecked:
		checks = append(checks, doctorCheck{
			ID:        "foreign-tproxy",
			Category:  "network",
			Title:     "Сторонние перехватчики nftables",
			Status:    "warn",
			Detail:    "Не удалось проверить сторонние правила перехвата: снимок nftables недоступен.",
			FixLabel:  "Открыть карту firewall",
			FixAction: "jump:routing/map",
		})
	case len(foreignTables) > 0:
		checks = append(checks, doctorCheck{
			ID:        "foreign-tproxy",
			Category:  "network",
			Title:     "Конфликт стороннего TPROXY / REDIRECT",
			Status:    "warn",
			Detail:    fmt.Sprintf("В PREROUTING найдены сторонние правила перехвата в таблицах: %s. Они могут перехватывать пакеты вместо или до RuOpenRay.", strings.Join(foreignTables, ", ")),
			FixLabel:  "Открыть карту firewall",
			FixAction: "jump:routing/map",
		})
	default:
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
	checks = append(checks, doctorDNSHealthCheck(lanDNS, hasEncryptedXrayDNS, hasPlainXrayDNS, unsupportedDoTAddrs))

	// 6. Geo databases presence & freshness
	geo := s.geoStatus()
	geoipInfo, _ := geo["geoip"].(map[string]any)
	geositeInfo, _ := geo["geosite"].(map[string]any)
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
	checks = append(checks, doctorStorageCheck(s.storageReport()))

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

func (s *serverState) detectForeignPreroutingInterceptors() ([]string, bool) {
	return detectForeignPreroutingInterceptorsFromSnapshot(s.firewallMap())
}

func detectForeignPreroutingInterceptorsFromSnapshot(snap *firewallMapSnapshot) ([]string, bool) {
	if snap == nil || !snap.OK || !snap.Available {
		return nil, false
	}
	byID := make(map[string]*firewallMapChain, len(snap.Chains))
	byTuple := make(map[string]*firewallMapChain, len(snap.Chains))
	chainKey := func(ch *firewallMapChain) string {
		if strings.TrimSpace(ch.ID) != "" {
			return ch.ID
		}
		return ch.Family + "\x00" + ch.Table + "\x00" + ch.Name
	}
	for i := range snap.Chains {
		ch := &snap.Chains[i]
		if strings.TrimSpace(ch.ID) != "" {
			byID[ch.ID] = ch
		}
		byTuple[ch.Family+"\x00"+ch.Table+"\x00"+ch.Name] = ch
	}

	seenTables := map[string]bool{}
	tables := []string{}
	for i := range snap.Chains {
		root := &snap.Chains[i]
		hook := strings.ToLower(strings.TrimSpace(root.Hook))
		tbl := strings.TrimSpace(root.Table)
		if hook != "prerouting" || tbl == "" || tbl == "ruopenray" || seenTables[tbl] {
			continue
		}
		visited := map[string]bool{chainKey(root): true}
		queue := []*firewallMapChain{root}
		found := false
		for len(queue) > 0 && !found {
			cur := queue[0]
			queue = queue[1:]
			for _, rule := range cur.Rules {
				var exprs []map[string]any
				if len(rule.Expr) > 0 {
					_ = json.Unmarshal(rule.Expr, &exprs)
				}
				for _, expr := range exprs {
					if _, ok := expr["tproxy"]; ok {
						found = true
						break
					}
					if redir, ok := expr["redirect"].(map[string]any); ok {
						port := strings.TrimSpace(fmt.Sprint(redir["port"]))
						if port != "53" && port != "10536" {
							found = true
							break
						}
					}
					for _, op := range []string{"jump", "goto"} {
						if branch, ok := expr[op].(map[string]any); ok {
							targetName := strings.TrimSpace(fmt.Sprint(branch["target"]))
							if targetName != "" && targetName != "<nil>" {
								if next := byTuple[cur.Family+"\x00"+cur.Table+"\x00"+targetName]; next != nil {
									k := chainKey(next)
									if !visited[k] {
										visited[k] = true
										queue = append(queue, next)
									}
								}
							}
						}
					}
				}
				if found {
					break
				}
				for _, target := range rule.Targets {
					kind := strings.ToLower(strings.TrimSpace(target.Kind))
					if kind != "jump" && kind != "goto" {
						continue
					}
					var next *firewallMapChain
					if strings.TrimSpace(target.ID) != "" {
						next = byID[target.ID]
					}
					if next == nil && strings.TrimSpace(target.Name) != "" {
						next = byTuple[cur.Family+"\x00"+cur.Table+"\x00"+target.Name]
					}
					if next != nil {
						k := chainKey(next)
						if !visited[k] {
							visited[k] = true
							queue = append(queue, next)
						}
					}
				}
			}
		}
		if found {
			seenTables[tbl] = true
			tables = append(tables, tbl)
		}
	}
	sort.Strings(tables)
	return tables, true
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

func doctorDNSHealthCheck(lanDNS map[string]any, hasEncryptedXrayDNS, hasPlainXrayDNS bool, unsupportedDoTAddrs []string) doctorCheck {
	dnsConflict := boolPayload(lanDNS, "dnsPortConflict", false)
	adguardLan := boolPayload(lanDNS, "adguardLanActive", false)
	adguardMap, _ := lanDNS["adguardHome"].(map[string]any)
	adguardPath := strings.ToLower(strings.TrimSpace(fmt.Sprint(adguardMap["dnsPath"])))
	adguardUsesXrayDNS := adguardPath == "xray-dns" || (boolPayload(adguardMap, "usesXray", false) && adguardPath != "doh-vpn")
	xrayDNSInUse := !adguardLan || adguardUsesXrayDNS
	chainNote := ""
	if adguardLan && adguardUsesXrayDNS {
		chainNote = " (цепочка LAN → AdGuard Home → Xray)"
	}

	switch {
	case dnsConflict:
		return doctorCheck{
			ID:        "dns-health",
			Category:  "dns",
			Title:     "Конфликт DNS-порта",
			Status:    "fail",
			Detail:    "Обнаружен конфликт порта DNS на роутере — клиенты могут терять разрешение имён.",
			FixLabel:  "Открыть LAN DNS",
			FixAction: "jump:dns/lan",
		}
	case xrayDNSInUse && len(unsupportedDoTAddrs) > 0:
		return doctorCheck{
			ID:        "dns-health",
			Category:  "dns",
			Title:     "Защита DNS-запросов",
			Status:    "warn",
			Detail:    fmt.Sprintf("В Xray DNS указан неподдерживаемый адрес DoT (%s)%s — Xray не поддерживает tls:// как шифрованный DNS; используйте DoH (https://) или AdGuard Home.", strings.Join(unsupportedDoTAddrs, ", "), chainNote),
			FixLabel:  "Настроить DNS",
			FixAction: "jump:dns/servers",
		}
	case xrayDNSInUse && !hasEncryptedXrayDNS:
		detail := fmt.Sprintf("В Xray не настроены шифрованные DoH/DoQ DNS-серверы%s — запросы имён могут быть видны провайдеру.", chainNote)
		if hasPlainXrayDNS {
			detail = fmt.Sprintf("Используется только незашифрованный DNS (UDP/TCP)%s — добавьте DoH-сервер (можно подобрать через Замер скорости DNS).", chainNote)
		}
		return doctorCheck{
			ID:        "dns-health",
			Category:  "dns",
			Title:     "Защита DNS-запросов",
			Status:    "warn",
			Detail:    detail,
			FixLabel:  "Настроить DNS",
			FixAction: "jump:dns/servers",
		}
	case xrayDNSInUse && hasEncryptedXrayDNS && hasPlainXrayDNS:
		return doctorCheck{
			ID:        "dns-health",
			Category:  "dns",
			Title:     "Защита DNS-запросов",
			Status:    "warn",
			Detail:    fmt.Sprintf("Смешанная конфигурация DNS в Xray%s: наряду с шифрованными серверами используются открытые (UDP/TCP), поэтому часть DNS-запросов может уходить без шифрования.", chainNote),
			FixLabel:  "Настроить DNS",
			FixAction: "jump:dns/servers",
		}
	default:
		note := "Используется шифрованный DNS в Xray."
		if adguardLan && !adguardUsesXrayDNS {
			note = "Активен AdGuard Home для LAN-клиентов."
		} else if adguardLan && adguardUsesXrayDNS {
			note = "Активна цепочка LAN → AdGuard Home → Xray с шифрованным DNS в Xray."
		}
		return doctorCheck{
			ID:       "dns-health",
			Category: "dns",
			Title:    "Защита DNS-запросов",
			Status:   "ok",
			Detail:   note,
		}
	}
}

func doctorStorageCheck(storage map[string]any) doctorCheck {
	diskMap, _ := storage["disk"].(map[string]any)
	if diskMap == nil || !boolPayload(diskMap, "ok", false) {
		return doctorCheck{
			ID:        "storage-space",
			Category:  "system",
			Title:     "Хранилище роутера",
			Status:    "warn",
			Detail:    "Не удалось получить показания свободного места на диске — проверьте раздел «Хранилище».",
			FixLabel:  "Открыть хранилище",
			FixAction: "jump:settings/storage",
		}
	}
	freeRaw, hasFree := diskMap["free"]
	if !hasFree || freeRaw == nil {
		return doctorCheck{
			ID:        "storage-space",
			Category:  "system",
			Title:     "Хранилище роутера",
			Status:    "warn",
			Detail:    "Метрика свободного места недоступна — проверьте раздел «Хранилище».",
			FixLabel:  "Открыть хранилище",
			FixAction: "jump:settings/storage",
		}
	}
	var freeBytes int64
	var parsed bool
	switch v := freeRaw.(type) {
	case int:
		freeBytes = int64(v)
		parsed = true
	case int64:
		freeBytes = v
		parsed = true
	case uint64:
		freeBytes = int64(v)
		parsed = true
	case float64:
		freeBytes = int64(v)
		parsed = true
	}
	if !parsed || freeBytes < 0 {
		return doctorCheck{
			ID:        "storage-space",
			Category:  "system",
			Title:     "Хранилище роутера",
			Status:    "warn",
			Detail:    "Некорректная метрика свободного места — проверьте раздел «Хранилище».",
			FixLabel:  "Открыть хранилище",
			FixAction: "jump:settings/storage",
		}
	}
	if freeBytes == 0 {
		return doctorCheck{
			ID:        "storage-space",
			Category:  "system",
			Title:     "На flash закончилось место",
			Status:    "fail",
			Detail:    "Свободного места 0 байт — сохранения конфигурации, бэкапы и обновления не смогут записаться. Срочно очистите хранилище.",
			FixLabel:  "Очистить хранилище",
			FixAction: "jump:settings/storage",
		}
	}
	if freeBytes < 8*1024*1024 {
		return doctorCheck{
			ID:        "storage-space",
			Category:  "system",
			Title:     "Свободное место на flash",
			Status:    "warn",
			Detail:    fmt.Sprintf("На разделе данных осталось менее 8 МБ (%d КБ) — очистите старые бэкапы или логи.", freeBytes/1024),
			FixLabel:  "Открыть хранилище",
			FixAction: "jump:settings/storage",
		}
	}
	return doctorCheck{
		ID:       "storage-space",
		Category: "system",
		Title:    "Хранилище роутера",
		Status:   "ok",
		Detail:   fmt.Sprintf("Свободного места достаточно (%d МБ свободно).", freeBytes/(1024*1024)),
	}
}

func supportGeoFileSummary(raw any, fallbackName string) map[string]any {
	m, _ := raw.(map[string]any)
	if m == nil {
		return map[string]any{"name": fallbackName, "exists": false}
	}
	name := strings.TrimSpace(fmt.Sprint(m["name"]))
	if name == "" || name == "<nil>" {
		name = fallbackName
	}
	out := map[string]any{
		"name":   name,
		"exists": boolPayload(m, "exists", false),
	}
	if size := numberAny(m["size"]); size > 0 {
		out["size"] = size
	}
	if mod, ok := m["modifiedAt"].(string); ok && mod != "" {
		out["modifiedAt"] = mod
	}
	if role := strings.TrimSpace(fmt.Sprint(m["role"])); role != "" && role != "<nil>" {
		out["role"] = role
	}
	return out
}

func (s *serverState) supportGeoSummary() map[string]any {
	geo := s.geoStatus()
	installed := []map[string]any{}
	if files, ok := geo["files"].([]map[string]any); ok {
		for _, f := range files {
			installed = append(installed, supportGeoFileSummary(f, ""))
		}
	} else {
		for _, raw := range anySlice(geo["files"]) {
			installed = append(installed, supportGeoFileSummary(raw, ""))
		}
	}
	customCount := len(s.geoCustomSources())
	overrideCount := len(s.geoPresetOverrides())
	return map[string]any{
		"geoip":                supportGeoFileSummary(geo["geoip"], "geoip.dat"),
		"geosite":              supportGeoFileSummary(geo["geosite"], "geosite.dat"),
		"installedFiles":       installed,
		"customSourcesCount":   customCount,
		"presetOverridesCount": overrideCount,
	}
}

func (s *serverState) supportWarpSummary() map[string]any {
	status := s.warpStatusMap()
	out := map[string]any{
		"configured":      boolPayload(status, "configured", false),
		"outboundPresent": boolPayload(status, "outboundPresent", false),
	}
	if mtu := numberAny(status["mtu"]); mtu > 0 {
		out["mtu"] = int(mtu)
	} else if defMtu := numberAny(status["defaultMtu"]); defMtu > 0 {
		out["mtu"] = int(defMtu)
	}
	if accType := strings.TrimSpace(fmt.Sprint(status["accountType"])); accType != "" && accType != "<nil>" {
		out["accountType"] = accType
	}
	dialer := strings.TrimSpace(fmt.Sprint(status["dialerProxy"]))
	activeDialer := strings.TrimSpace(fmt.Sprint(status["activeDialer"]))
	out["chained"] = (dialer != "" && dialer != "<nil>") || (activeDialer != "" && activeDialer != "<nil>")
	return out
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
		"warp":        s.supportWarpSummary(),
		"geo":         s.supportGeoSummary(),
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

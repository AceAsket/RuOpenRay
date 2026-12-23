package main

import (
	"fmt"
	"strconv"
	"strings"
)

// Never turn a disabled pool into an enabled one, or silently drop a UDP policy.
func migrateMultiplex(out, settings map[string]any, modern bool) error {
	legacy, native := out["mux"], settings["multiplex"]
	if legacy != nil && native != nil {
		return fmt.Errorf("одновременно заданы mux и settings.multiplex")
	}
	if modern && legacy == nil || !modern && native == nil {
		return nil
	}
	source := native
	if modern {
		source = legacy
	}
	mux, ok := source.(map[string]any)
	if !ok {
		return fmt.Errorf("ожидался объект multiplex или mux")
	}
	number := func(field string) (int, error) {
		if mux[field] == nil {
			return 0, nil
		}
		if _, ok := mux[field].(string); ok {
			return 0, fmt.Errorf("ожидалось число в %s", field)
		}
		n, err := strconv.ParseInt(fmt.Sprint(mux[field]), 10, 32)
		if err != nil || n < -32768 || n > 65535 {
			return 0, fmt.Errorf("ошибка в %s", field)
		}
		return int(n), nil
	}
	dest := map[string]any{}
	if policy := mux["xudpProxyUDP443"]; policy != nil {
		switch policy {
		case "reject", "allow", "skip", "":
			dest["xudpProxyUDP443"] = policy
		default:
			return fmt.Errorf("проверьте xudpProxyUDP443")
		}
	}
	protocol := strings.ToLower(stringValue(out["protocol"]))
	if modern {
		if !onlyCoreKeys(mux, "enabled", "concurrency", "xudpConcurrency", "xudpProxyUDP443") {
			return fmt.Errorf("нестандартные поля mux, проверьте параметры вручную")
		}
		enabled, valid := mux["enabled"].(bool)
		if !valid && mux["enabled"] != nil {
			return fmt.Errorf("проверьте mux.enabled")
		}
		delete(out, "mux")
		if !enabled {
			return nil
		}
		if protocol != "vless" && protocol != "vmess" {
			return fmt.Errorf("ядро поддерживает multiplex только для VLESS и VMess")
		}
		tcp, err := number("concurrency")
		if err != nil {
			return err
		}
		udp, err := number("xudpConcurrency")
		if err != nil {
			return err
		}
		// 26.11.9 used a TCP pool of 128 when enabled with no concurrency.
		if tcp == 0 {
			tcp = 128
		}
		if udp < 0 && tcp > 0 {
			return fmt.Errorf("xudpConcurrency < 0 запрещает UDP через mux, а новое ядро при нуле использует TCP-пул. Уточните политику UDP")
		}
		if tcp < 0 && udp <= 0 {
			return nil
		}
		dest["maxInnerConns"] = max(tcp, 0)
		dest["xudpMaxInnerConns"] = max(udp, 0)
		settings["multiplex"] = dest
	} else {
		if !onlyCoreKeys(mux, "maxInnerConns", "xudpMaxInnerConns", "maxReuseTimes", "xudpMaxReuseTimes", "xudpProxyUDP443") {
			return fmt.Errorf("нестандартные поля multiplex, проверьте параметры вручную")
		}
		if protocol != "vless" && protocol != "vmess" {
			return fmt.Errorf("неподдерживаемый протокол multiplex")
		}
		for _, key := range []string{"maxReuseTimes", "xudpMaxReuseTimes"} {
			n, err := number(key)
			if err != nil || n != 0 && n != 1024 {
				return fmt.Errorf("старое ядро не поддерживает заданный лимит %s", key)
			}
		}
		tcp, err := number("maxInnerConns")
		if err != nil {
			return err
		}
		udp, err := number("xudpMaxInnerConns")
		if err != nil {
			return err
		}
		if tcp < 0 || udp < 0 {
			return fmt.Errorf("лимиты multiplex не могут быть отрицательными")
		}
		delete(settings, "multiplex")
		if tcp == 0 && udp == 0 {
			return nil
		}
		if tcp == 0 {
			tcp = -1
		}
		dest["enabled"] = true
		dest["concurrency"] = tcp
		dest["xudpConcurrency"] = udp
		out["mux"] = dest
	}
	return nil
}

package main

import (
	"fmt"
	"maps"
	"reflect"
	"strings"

	rproxy "github.com/AceAsket/RuOpenRay/internal/proxy"
)

func installFragment(out, frag map[string]any, detach bool) error {
	if v := mapValue(out["streamSettings"])["finalmask"]; v != nil {
		if _, ok := v.(map[string]any); !ok {
			return fmt.Errorf("проверьте finalmask")
		}
	}
	if !onlyCoreKeys(frag, "length", "interval", "packets", "maxSplit") || frag["length"] == nil || frag["interval"] == nil {
		return fmt.Errorf("нестандартный fragment, проверьте параметры вручную")
	}
	stream := maps.Clone(mapValue(out["streamSettings"]))
	mask := maps.Clone(mapValue(stream["finalmask"]))
	tcp, ok := mask["tcp"].([]any)
	if !ok && mask["tcp"] != nil {
		return fmt.Errorf("проверьте finalmask.tcp")
	}
	for _, v := range tcp {
		if strings.EqualFold(stringValue(mapValue(v)["type"]), "fragment") {
			return fmt.Errorf("заданы два способа фрагментации")
		}
	}
	f := maps.Clone(frag)
	f["delay"] = f["interval"]
	delete(f, "interval")
	mask["tcp"] = append([]any{map[string]any{"type": "fragment", "settings": f}}, tcp...)
	stream["finalmask"] = mask
	if detach {
		sock := maps.Clone(mapValue(stream["sockopt"]))
		delete(sock, "dialerProxy")
		if len(sock) == 0 {
			delete(stream, "sockopt")
		} else {
			stream["sockopt"] = sock
		}
	}
	out["streamSettings"] = stream
	return nil
}

// Inline only exact, generated helpers. Keep tagged targets used elsewhere,
// including prefix selectors, custom transports and the default outbound.
func inlineFragments(cfg map[string]any, outs []any) (map[int]bool, error) {
	helpers := map[string]int{}
	for i, item := range outs {
		tag := stringValue(mapValue(item)["tag"])
		if !strings.HasPrefix(tag, rproxy.FragmentTagPrefix) {
			continue
		}
		if _, ok := helpers[tag]; ok {
			return nil, fmt.Errorf("повторяется тег выхода фрагментации")
		}
		helpers[tag] = i
	}
	removed := map[int]bool{}
	for tag, index := range helpers {
		helper, ok := rproxy.FragmentOutboundFromTag(tag)
		if !ok || index == 0 || !reflect.DeepEqual(helper, outs[index]) {
			continue
		}
		for i, item := range outs {
			out := mapValue(item)
			if fragmentDialerProxy(out) != tag {
				continue
			}
			switch strings.ToLower(stringValue(out["protocol"])) {
			case "vless", "vmess", "shadowsocks", "trojan", "socks", "http":
			default:
				continue
			}
			next := maps.Clone(out)
			if err := installFragment(next, mapValue(mapValue(helper["settings"])["fragment"]), true); err != nil {
				return nil, fmt.Errorf("выход №%d (%s): %w", i+1, stringValue(out["tag"]), err)
			}
			outs[i] = next
		}
		referenced := false
		for k, v := range cfg {
			if k != "outbounds" && referencesHelper(v, tag, false) {
				referenced = true
				break
			}
		}
		for i, v := range outs {
			if i != index && referencesHelper(v, tag, false) {
				referenced = true
				break
			}
		}
		if !referenced {
			removed[index] = true
		}
	}
	return removed, nil
}

func referencesHelper(v any, tag string, prefix bool) bool {
	switch x := v.(type) {
	case string:
		return x == tag || prefix && strings.HasPrefix(tag, x)
	case []any:
		for _, item := range x {
			if referencesHelper(item, tag, prefix) {
				return true
			}
		}
	case []string:
		for _, item := range x {
			if referencesHelper(item, tag, prefix) {
				return true
			}
		}
	case map[string]any:
		for k, item := range x {
			if k == tag || referencesHelper(item, tag, k == "selector" || k == "subjectSelector") {
				return true
			}
		}
	}
	return false
}

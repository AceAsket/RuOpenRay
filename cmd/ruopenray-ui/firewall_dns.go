package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	rfw "github.com/AceAsket/RuOpenRay/internal/firewall"
)

// OpenWrt can run one dnsmasq per network. Prefer the configured primary
// instance's confdir and never guess blindly across unrelated instances.
func dnsDropinPath() (string, error) {
	dir := "/tmp/dnsmasq.d"
	if runtime.GOOS != "windows" && commandExists("uci") {
		if confdir := strings.TrimSpace(cleanPayloadString(runTimeout(3*time.Second, "uci", "-q", "get", "dhcp.@dnsmasq[0].confdir"), "stdout")); confdir != "" {
			if info, err := os.Stat(confdir); err == nil && info.IsDir() {
				return filepath.Join(confdir, "ruopenray.conf"), nil
			}
		}
	}
	matches, _ := filepath.Glob("/tmp/dnsmasq.*.d")
	if len(matches) == 1 {
		dir = matches[0]
	} else if len(matches) > 1 {
		resolved := ""
		if runtime.GOOS != "windows" && commandExists("uci") {
			out := cleanPayloadString(runTimeout(3*time.Second, "uci", "-q", "show", "dhcp.@dnsmasq[0]"), "stdout")
			for _, line := range strings.Split(out, "\n") {
				if left, right, ok := strings.Cut(strings.TrimSpace(line), "="); ok && right == "dnsmasq" {
					cfgID := strings.TrimPrefix(left, "dhcp.")
					candidate := filepath.Join("/tmp", "dnsmasq."+cfgID+".d")
					for _, match := range matches {
						if match == candidate {
							resolved = match
							break
						}
					}
					break
				}
			}
		}
		if resolved == "" {
			return "", fmt.Errorf("несколько экземпляров dnsmasq, проверьте confdir")
		}
		dir = resolved
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", fmt.Errorf("не найден каталог конфигурации dnsmasq")
	}
	return filepath.Join(dir, "ruopenray.conf"), nil
}

func firewallDNSContent(payload map[string]any) (string, []string) {
	var out strings.Builder
	var blocks []string
	if boolPayload(payload, "killSwitch", false) {
		domains := sanitizeKillSwitchDomains(payload["killSwitchDomains"])
		if payload["killSwitchDomainMode"] == "nftset" {
			if payload["killSwitchDeviceMode"] != "selected" || len(stringList(payload["killSwitchDevices"])) > 0 {
				for _, d := range domains {
					out.WriteString("nftset=" + killSwitchNftsetEntry(d) + "\n")
				}
			}
		} else {
			blocks = domains
			for _, entry := range killSwitchDNSBlockEntries(domains) {
				out.WriteString("address=" + entry + "\n")
			}
		}
	}
	add := func(key, set string) {
		for _, d := range sanitizeKillSwitchDomains(payload[key]) {
			out.WriteString("nftset=" + routeNftsetEntry(d, set) + "\n")
		}
	}
	if payload["deviceMode"] != "selected" || len(stringList(payload["devices"])) > 0 {
		switch payload["bypassMode"] {
		case "bypass":
			add("directDomains", "bypass4")
		case "redirect":
			add("proxyDomains", "proxy4")
		}
		if rfw.PayloadString(payload, "amneziaPolicyMark", "") != "" {
			add("amneziaPolicyDomains", "amnezia4")
		}
	}
	return out.String(), blocks
}

func writeDNSDropin(content string) (bool, error) {
	path, e := dnsDropinPath()
	if e != nil {
		if content == "" {
			return false, nil
		}
		return false, e
	}
	prev, e := os.ReadFile(path)
	if e != nil && !os.IsNotExist(e) {
		return false, e
	}
	if string(prev) == content {
		return false, nil
	}
	if content == "" {
		return true, removeDurable(path)
	}
	return true, writeFileAtomic(path, []byte(content), 0644)
}

func (s *serverState) savedFirewallPayload(body string) map[string]any {
	meta := parseFirewallStatusMeta(body)
	for key := range meta {
		if strings.HasSuffix(key, "Geoip") || strings.HasSuffix(key, "Geosite") || strings.HasSuffix(key, "Ext") {
			return s.expandFirewallGeoPayload(meta)
		}
	}
	return meta
}

func (s *serverState) commitSavedFirewall(body string) map[string]any {
	payload := s.savedFirewallPayload(body)
	if exp := mapValue(payload["geoExpansion"]); exp != nil {
		var fatal []string
		for _, w := range stringList(exp["warnings"]) {
			if strings.Contains(w, "не найден") || strings.Contains(w, "не удалось разобрать") {
				fatal = append(fatal, w)
			}
		}
		if len(fatal) > 0 {
			return map[string]any{
				"ok":           false,
				"stderr":       "Не удалось раскрыть geo-списки для firewall: " + strings.Join(fatal, "; "),
				"geoExpansion": payload["geoExpansion"],
			}
		}
	}
	needsUpgrade := (strings.Contains(body, "set killswitch4") && !strings.Contains(body, "set killswitch6") && payload["killSwitchDomainMode"] == "nftset") ||
		(payload["routerMode"] == "redirect" && strings.Contains(body, "set killswitch6") && !strings.Contains(body, "chain killswitch6"))
	if payload["geoExpansion"] != nil || needsUpgrade {
		body, payload = rfw.NativeNft(payload)
	}
	return s.firewallCommit(body, rfw.HotplugScript(), payload)
}

// /tmp can disappear across a reboot. Restore from the journaled nft metadata.
func (s *serverState) restoreFirewallDNS() error {
	body, e := os.ReadFile(ruOpenRayFirewallNftPath)
	if e != nil && !os.IsNotExist(e) {
		return e
	}
	content, _ := firewallDNSContent(s.savedFirewallPayload(string(body)))
	_, e = writeDNSDropin(content)
	return e
}

func applyFirewallDNSMasqProtection(payload map[string]any) []map[string]any {
	if runtime.GOOS == "windows" || !commandExists("uci") {
		return nil
	}
	fail := func(e error) []map[string]any { return []map[string]any{{"ok": false, "stderr": e.Error()}} }
	content, blocks := firewallDNSContent(payload)
	old := readKillSwitchDNSBlockDomains()
	var legacy []string
	for _, v := range legacyNftsets() {
		if strings.Contains(v, "#inet#ruopenray#") {
			legacy = append(legacy, v)
		}
	}
	changed, e := writeDNSDropin(content)
	if e != nil {
		return fail(e)
	}
	// Migrate only entries created by previous releases, in private UCI deltas.
	oldEntries := []string{}
	if len(old) > 0 {
		current := strings.Fields(cleanPayloadString(runTimeout(5*time.Second, "uci", "-q", "get", "dhcp.@dnsmasq[0].address"), "stdout"))
		wanted := stringSet(killSwitchDNSBlockEntries(old))
		for _, v := range current {
			if wanted[v] {
				oldEntries = append(oldEntries, v)
			}
		}
	}
	if len(legacy)+len(oldEntries) > 0 {
		tx, e := beginDHCPEdit("/etc/config/dhcp", runTimeout)
		if e != nil {
			return fail(e)
		}
		defer os.RemoveAll(tx.dir)
		for k, entries := range map[string][]string{"address": oldEntries, "nftset": legacy} {
			step := tx.stageDNSList(k, entries, nil)
			if step["ok"] != true {
				return []map[string]any{step}
			}
		}
		step := tx.command([]string{"uci", "commit", "dhcp"})
		if step["ok"] != true {
			return []map[string]any{step}
		}
		changed = true
	}
	if !sameStringSet(old, blocks) {
		if len(blocks) == 0 {
			e = removeDurable(ruOpenRayKillSwitchDNSPath)
		} else {
			e = writeFileAtomic(ruOpenRayKillSwitchDNSPath, []byte(strings.Join(blocks, "\n")+"\n"), 0644)
		}
		if e != nil {
			return fail(e)
		}
	}
	if !changed && !strings.Contains(content, "nftset=") {
		return nil
	}
	if _, err := os.Stat("/etc/init.d/dnsmasq"); os.IsNotExist(err) {
		return nil
	}
	return []map[string]any{runTimeout(15*time.Second, "/etc/init.d/dnsmasq", "restart")}
}

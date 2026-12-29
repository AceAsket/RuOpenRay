package firewall

import (
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
)

const DefaultNftPath = "/etc/ruopenray-ui/firewall.nft"

func PayloadString(payload map[string]any, key, fallback string) string {
	value := strings.TrimSpace(fmt.Sprint(payload[key]))
	if value == "" || value == "<nil>" {
		return fallback
	}
	return value
}

var (
	lanInterfacePattern = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,15}$`)
	nftMarkPattern      = regexp.MustCompile(`^(0x[0-9a-fA-F]+|\d+)$`)
	metaDomainPattern   = regexp.MustCompile(`^[A-Za-z0-9._:*@-]+$`)
)

func sanitizeLanInterface(value string) string {
	clean := strings.TrimSpace(value)
	if !lanInterfacePattern.MatchString(clean) {
		return "br-lan"
	}
	return clean
}

func sanitizeMetaDomainList(value any) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, item := range stringList(value) {
		clean := strings.TrimSpace(item)
		if clean == "" || len(clean) > 255 || !metaDomainPattern.MatchString(clean) || seen[clean] {
			continue
		}
		seen[clean] = true
		out = append(out, clean)
	}
	return out
}

func PortList(payload map[string]any) []string {
	if PayloadString(payload, "portMode", "custom") == "all" {
		return []string{}
	}
	ports := []string{}
	for _, item := range stringList(payload["ports"]) {
		clean := strings.ReplaceAll(strings.TrimSpace(item), ":", "-")
		if start, end, ok := portRange(clean); ok && start >= 1 && end <= 65535 {
			if start == end {
				ports = append(ports, strconv.Itoa(start))
			} else {
				ports = append(ports, strconv.Itoa(start)+"-"+strconv.Itoa(end))
			}
		}
	}
	if len(ports) == 0 {
		return []string{"80", "443"}
	}
	return ports
}

func DNSIntercept(payload map[string]any) bool {
	return boolPayload(payload, "dnsIntercept", true)
}

func PortListCovers(ports []string, port int) bool {
	if len(ports) == 0 {
		return true
	}
	for _, item := range ports {
		start, end, ok := portRange(item)
		if ok && port >= start && port <= end {
			return true
		}
	}
	return false
}

func IPList(value any) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, item := range stringList(value) {
		ip := net.ParseIP(item)
		if ip == nil || ip.To4() == nil {
			continue
		}
		clean := ip.String()
		if !seen[clean] {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	return out
}

func CIDRList(value any) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, item := range stringList(value) {
		clean := strings.TrimSpace(item)
		if clean == "" {
			continue
		}
		if ip := net.ParseIP(clean); ip != nil {
			if ip.To4() == nil {
				continue
			}
			clean = ip.String()
		} else {
			ip, network, err := net.ParseCIDR(clean)
			if err != nil || ip.To4() == nil {
				continue
			}
			clean = network.String()
		}
		if !seen[clean] {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	return out
}

func CIDRList6(value any) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, item := range stringList(value) {
		clean := strings.TrimSpace(item)
		if clean == "" {
			continue
		}
		if ip := net.ParseIP(clean); ip != nil {
			if ip.To4() != nil || ip.To16() == nil {
				continue
			}
			clean = ip.String()
		} else {
			ip, network, err := net.ParseCIDR(clean)
			if err != nil || ip.To4() != nil || ip.To16() == nil {
				continue
			}
			clean = network.String()
		}
		if !seen[clean] {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	return out
}

func mergeCIDRLists(lists ...[]string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, list := range lists {
		for _, item := range list {
			clean := strings.TrimSpace(item)
			if clean == "" || seen[clean] {
				continue
			}
			seen[clean] = true
			out = append(out, clean)
		}
	}
	return out
}

func NftSet(items []string) string {
	if len(items) == 0 {
		return ""
	}
	return "{ " + strings.Join(items, ", ") + " }"
}

func NftMark(value string) string {
	clean := strings.TrimSpace(value)
	if nftMarkPattern.MatchString(clean) {
		return clean
	}
	return ""
}

func DportExpression(ports []string, protocol string) string {
	if len(ports) == 0 {
		return ""
	}
	if protocol == "tcp" {
		return " tcp dport " + NftSet(ports)
	}
	return " th dport " + NftSet(ports)
}

type DnatReplyBypass struct {
	IP    string
	Port  string
	Proto string
}

func DnatReplyBypassList(value any) []DnatReplyBypass {
	seen := map[string]bool{}
	out := []DnatReplyBypass{}
	add := func(ipText, portText, protoText string) {
		ipText = strings.TrimSpace(ipText)
		portText = strings.ReplaceAll(strings.TrimSpace(portText), ":", "-")
		protoText = strings.ToLower(strings.TrimSpace(protoText))
		ip := net.ParseIP(ipText)
		if ip == nil || ip.To4() == nil {
			return
		}
		start, end, ok := portRange(portText)
		if !ok || start == 0 || end == 0 {
			return
		}
		portText = strconv.Itoa(start)
		if start != end {
			portText += "-" + strconv.Itoa(end)
		}
		protos := []string{}
		for _, proto := range strings.Fields(strings.ReplaceAll(protoText, ",", " ")) {
			if proto == "tcp" || proto == "udp" {
				protos = append(protos, proto)
			}
		}
		if len(protos) == 0 {
			protos = []string{"tcp"}
		}
		for _, proto := range protos {
			key := ip.String() + "/" + proto + "/" + portText
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, DnatReplyBypass{IP: ip.String(), Port: portText, Proto: proto})
		}
	}
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			switch entry := item.(type) {
			case map[string]any:
				add(fmt.Sprint(entry["ip"]), fmt.Sprint(entry["port"]), fmt.Sprint(entry["proto"]))
			case map[string]string:
				add(entry["ip"], entry["port"], entry["proto"])
			case string:
				parts := strings.Split(entry, "/")
				if len(parts) == 3 {
					add(parts[0], parts[2], parts[1])
				}
			}
		}
	case []map[string]any:
		for _, entry := range typed {
			add(fmt.Sprint(entry["ip"]), fmt.Sprint(entry["port"]), fmt.Sprint(entry["proto"]))
		}
	case []DnatReplyBypass:
		for _, entry := range typed {
			add(entry.IP, entry.Port, entry.Proto)
		}
	case string:
		for _, item := range strings.Split(typed, ",") {
			parts := strings.Split(strings.TrimSpace(item), "/")
			if len(parts) == 3 {
				add(parts[0], parts[2], parts[1])
			}
		}
	}
	return out
}

func DnatReplyBypassMeta(items []DnatReplyBypass) []string {
	out := []string{}
	for _, item := range items {
		out = append(out, item.IP+"/"+item.Proto+"/"+item.Port)
	}
	return out
}

type ServiceBypass struct {
	IP    string
	Proto string
	Port  string
}

func ServiceBypassList(value any) []ServiceBypass {
	seen := map[string]bool{}
	out := []ServiceBypass{}
	add := func(ipText, protoText, portText string) {
		ipText = strings.TrimSpace(ipText)
		protoText = strings.ToLower(strings.TrimSpace(protoText))
		portText = strings.ReplaceAll(strings.TrimSpace(portText), ":", "-")
		cleanIP := ""
		if ipText != "" && ipText != "*" {
			ip := net.ParseIP(ipText)
			if ip == nil || ip.To4() == nil {
				return
			}
			cleanIP = ip.String()
		}
		start, end, ok := portRange(portText)
		if !ok || start < 1 || end > 65535 {
			return
		}
		normalizedPort := strconv.Itoa(start)
		if start != end {
			normalizedPort = strconv.Itoa(start) + "-" + strconv.Itoa(end)
		}
		protos := []string{}
		for _, proto := range strings.Fields(strings.ReplaceAll(protoText, ",", " ")) {
			if proto == "tcp" || proto == "udp" {
				protos = append(protos, proto)
			} else if proto == "all" || proto == "both" {
				protos = append(protos, "tcp", "udp")
			}
		}
		if len(protos) == 0 {
			protos = []string{"tcp", "udp"}
		}
		for _, proto := range protos {
			key := cleanIP + "/" + proto + "/" + normalizedPort
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, ServiceBypass{IP: cleanIP, Proto: proto, Port: normalizedPort})
		}
	}
	parseToken := func(raw string) {
		token := strings.TrimSpace(raw)
		if token == "" {
			return
		}
		parts := strings.Split(token, "/")
		switch len(parts) {
		case 3:
			add(parts[0], parts[1], parts[2])
		case 2:
			add("", parts[0], parts[1])
		}
	}
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			switch entry := item.(type) {
			case map[string]any:
				ipVal := strings.TrimSpace(fmt.Sprint(entry["ip"]))
				if ipVal == "<nil>" {
					ipVal = ""
				}
				add(ipVal, fmt.Sprint(entry["proto"]), fmt.Sprint(entry["port"]))
			case string:
				parseToken(entry)
			}
		}
	case []string:
		for _, item := range typed {
			parseToken(item)
		}
	case []ServiceBypass:
		for _, entry := range typed {
			add(entry.IP, entry.Proto, entry.Port)
		}
	case string:
		for _, item := range strings.FieldsFunc(typed, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' || r == ';' }) {
			parseToken(item)
		}
	}
	return out
}

func ServiceBypassMeta(items []ServiceBypass) []string {
	out := []string{}
	for _, item := range items {
		if item.IP != "" {
			out = append(out, item.IP+"/"+item.Proto+"/"+item.Port)
		} else {
			out = append(out, item.Proto+"/"+item.Port)
		}
	}
	return out
}

// PeerMarker is provisioned locally. A DSCP value alone must never exempt a
// LAN device from policy. Require the sending host's private IPv4 and MAC.
type PeerMarker struct {
	Source string `json:"source"`
	MAC    string `json:"mac"`
	DSCP   int    `json:"dscp"`
}

func (m PeerMarker) rule() string {
	ip := net.ParseIP(m.Source).To4()
	mac, err := net.ParseMAC(m.MAC)
	if !ip.IsPrivate() || err != nil || len(mac) != 6 || mac[0]&1 != 0 || m.DSCP < 1 || m.DSCP > 63 {
		return ""
	}
	return fmt.Sprintf("ip saddr %s ether saddr %s ip dscp 0x%02x ct direction original meta l4proto { tcp, udp } th dport != { 53, 80, 443, 853, 8080, 8085, 8443, 8888 } counter ip dscp set cs0 return comment \"RuOpenRay marked peers\"", ip, mac, m.DSCP)
}

func NativeNft(payload map[string]any) (string, map[string]any) {
	return NativeNftWithMarker(payload, PeerMarker{})
}

func NativeNftWithMarker(payload map[string]any, marker PeerMarker) (string, map[string]any) {
	routerMode := PayloadString(payload, "routerMode", "tproxy")
	if routerMode != "redirect" {
		routerMode = "tproxy"
	}
	bypassMode := PayloadString(payload, "bypassMode", "off")
	if bypassMode != "bypass" && bypassMode != "redirect" {
		bypassMode = "off"
	}
	deviceMode := PayloadString(payload, "deviceMode", "all")
	if deviceMode != "selected" && deviceMode != "exclude" {
		deviceMode = "all"
	}
	portMode := PayloadString(payload, "portMode", "custom")
	if portMode != "all" {
		portMode = "custom"
	}
	lanInterface := sanitizeLanInterface(PayloadString(payload, "lanInterface", "br-lan"))
	transparentPort := number(payload["transparentPort"], 52345)
	if transparentPort <= 0 || transparentPort > 65535 {
		transparentPort = 52345
	}
	ports := PortList(payload)
	devices := IPList(payload["devices"])
	selectedModeEmpty := deviceMode == "selected" && len(devices) == 0
	killSwitchDeviceMode := PayloadString(payload, "killSwitchDeviceMode", "all")
	if killSwitchDeviceMode != "selected" && killSwitchDeviceMode != "exclude" {
		killSwitchDeviceMode = "all"
	}
	killSwitchDevices := IPList(payload["killSwitchDevices"])
	killSwitchSelectedModeEmpty := killSwitchDeviceMode == "selected" && len(killSwitchDevices) == 0
	blockQuic := boolPayload(payload, "blockQuic", true)
	dnsIntercept := DNSIntercept(payload)
	killSwitch := boolPayload(payload, "killSwitch", false)
	killSwitchIPs := CIDRList(payload["killSwitchIps"])
	killSwitchIPs6 := CIDRList6(payload["killSwitchIps"])
	killSwitchDomains := sanitizeMetaDomainList(payload["killSwitchDomains"])
	killSwitchDomainMode := PayloadString(payload, "killSwitchDomainMode", "dns-block")
	if killSwitchDomainMode != "nftset" {
		killSwitchDomainMode = "dns-block"
	}
	directIPs := CIDRList(payload["directIps"])
	proxyIPs := CIDRList(payload["proxyIps"])
	amneziaPolicyIPs := CIDRList(payload["amneziaPolicyIps"])
	amneziaPolicyDomains := sanitizeMetaDomainList(payload["amneziaPolicyDomains"])
	amneziaPolicyMark := NftMark(PayloadString(payload, "amneziaPolicyMark", ""))
	directDomains := sanitizeMetaDomainList(payload["directDomains"])
	proxyDomains := sanitizeMetaDomainList(payload["proxyDomains"])
	ipv6Policy := PayloadString(payload, "ipv6Policy", "warn")
	if ipv6Policy != "block-lan-ipv6" {
		ipv6Policy = "warn"
	}
	routerBypassIPs := CIDRList(payload["routerBypassIps"])
	dnatReplyBypass := DnatReplyBypassList(payload["dnatReplyBypass"])
	serviceBypass := ServiceBypassList(payload["serviceBypass"])
	localBypass := mergeCIDRLists(
		[]string{"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.168.0.0/16", "224.0.0.0/3"},
		routerBypassIPs,
	)
	setLines := []string{}
	chainLines := []string{"  chain prerouting {"}
	if routerMode == "redirect" {
		chainLines = append(chainLines, "    type nat hook prerouting priority dstnat; policy accept;")
	} else {
		chainLines = append(chainLines, "    type filter hook prerouting priority mangle - 5; policy accept;")
	}
	chainLines = append(chainLines,
		fmt.Sprintf("    iifname != %q return", lanInterface),
	)
	for _, item := range dnatReplyBypass {
		chainLines = append(chainLines, fmt.Sprintf("    iifname %q ip saddr %s %s sport %s ct direction reply return comment \"RuOpenRay DNAT reply bypass\"", lanInterface, item.IP, item.Proto, item.Port))
	}
	for _, item := range serviceBypass {
		if item.IP != "" {
			chainLines = append(chainLines, fmt.Sprintf("    iifname %q ip saddr %s %s sport %s ct direction reply ct state established,related return comment \"RuOpenRay service bypass\"", lanInterface, item.IP, item.Proto, item.Port))
		} else {
			chainLines = append(chainLines, fmt.Sprintf("    iifname %q %s sport %s ct direction reply ct state established,related return comment \"RuOpenRay service bypass\"", lanInterface, item.Proto, item.Port))
		}
	}
	targetPrefix := fmt.Sprintf("    iifname %q ", lanInterface)
	if deviceMode == "selected" && len(devices) > 0 {
		targetPrefix += "ip saddr " + NftSet(devices) + " "
	}
	killSwitchPrefix := fmt.Sprintf("    iifname %q ", lanInterface)
	if killSwitchDeviceMode == "selected" && len(killSwitchDevices) > 0 {
		killSwitchPrefix += "ip saddr " + NftSet(killSwitchDevices) + " "
	}
	if killSwitchDeviceMode == "exclude" && len(killSwitchDevices) > 0 {
		killSwitchPrefix += "ip saddr != " + NftSet(killSwitchDevices) + " "
	}
	// Keep services on the router reachable. Kill Switch has its own device scope.
	if killSwitch {
		chainLines = append(chainLines, "    fib daddr type local return")
	}
	redirectKillSwitch6 := false
	if !killSwitchSelectedModeEmpty && killSwitch && (len(killSwitchIPs) > 0 || len(killSwitchIPs6) > 0 || (len(killSwitchDomains) > 0 && killSwitchDomainMode == "nftset")) {
		if len(killSwitchIPs6) > 0 || (len(killSwitchDomains) > 0 && killSwitchDomainMode == "nftset") {
			// IPv4 device selectors cannot identify a client's SLAAC addresses.
			// Fail closed on protected IPv6 traffic and AAAA answers for the LAN.
			if len(killSwitchIPs6) > 0 {
				setLines = append(setLines, "  set killswitch6 { type ipv6_addr; flags interval; auto-merge; elements = "+NftSet(killSwitchIPs6)+"; }")
			} else {
				setLines = append(setLines, "  set killswitch6 { type ipv6_addr; flags interval; }")
			}
			if routerMode == "redirect" {
				// nat chains only inspect the first packet of a flow; drop
				// protected IPv6 traffic in a filter hook so established flows fail closed too.
				redirectKillSwitch6 = true
			} else {
				chainLines = append(chainLines, "    ip6 daddr @killswitch6 counter drop comment \"RuOpenRay Kill Switch IPv6\"")
			}
		}
		if len(killSwitchIPs) > 0 {
			setLines = append(setLines, "  set killswitch4 { type ipv4_addr; flags interval; auto-merge; elements = "+NftSet(killSwitchIPs)+"; }")
		} else {
			setLines = append(setLines, "  set killswitch4 { type ipv4_addr; flags interval; }")
		}
		if routerMode == "redirect" {
			chainLines = append(chainLines,
				killSwitchPrefix+"ip daddr @killswitch4 meta l4proto tcp redirect to :"+strconv.Itoa(transparentPort)+" comment \"RuOpenRay Kill Switch\"",
				killSwitchPrefix+"ip daddr @killswitch4 meta l4proto udp drop comment \"RuOpenRay Kill Switch UDP guard\"",
			)
		} else {
			if !selectedModeEmpty && blockQuic {
				quicPrefix := killSwitchPrefix
				if deviceMode == "selected" {
					quicPrefix += "ip saddr " + NftSet(devices) + " "
				} else if deviceMode == "exclude" && len(devices) > 0 {
					quicPrefix += "ip saddr != " + NftSet(devices) + " "
				}
				chainLines = append(chainLines, quicPrefix+"ip daddr @killswitch4 udp dport 443 counter drop comment \"RuOpenRay Kill Switch QUIC\"")
			}
			// TPROXY is non-terminal. Never let a later policy replace the mark,
			// and drop the packet if no transparent listener accepted it.
			guard := killSwitchPrefix + "ip daddr @killswitch4 meta l4proto { tcp, udp } counter "
			chainLines = append(chainLines,
				guard+"tproxy ip to 127.0.0.1:"+strconv.Itoa(transparentPort)+" meta mark set 1 return comment \"RuOpenRay Kill Switch\"",
				guard+"drop comment \"RuOpenRay Kill Switch fallback\"",
			)
		}
	}
	if deviceMode == "exclude" && len(devices) > 0 {
		chainLines = append(chainLines, "    ip saddr "+NftSet(devices)+" return")
	}
	if selectedModeEmpty {
		chainLines = append(chainLines, "    return comment \"RuOpenRay selected device list is empty\"")
	}
	chainLines = append(chainLines, "    ip daddr "+NftSet(localBypass)+" return")
	if !selectedModeEmpty && (len(amneziaPolicyIPs) > 0 || len(amneziaPolicyDomains) > 0) && amneziaPolicyMark != "" {
		if len(amneziaPolicyIPs) > 0 {
			setLines = append(setLines, "  set amnezia4 { type ipv4_addr; flags interval; auto-merge; elements = "+NftSet(amneziaPolicyIPs)+"; }")
		} else {
			setLines = append(setLines, "  set amnezia4 { type ipv4_addr; flags interval; }")
		}
		chainLines = append(chainLines, targetPrefix+"ip daddr @amnezia4 meta mark set "+amneziaPolicyMark+" return comment \"RuOpenRay AWG policy\"")
	}
	if !selectedModeEmpty && bypassMode == "bypass" {
		setLines = append(setLines, "  set bypass4 { type ipv4_addr; flags interval; auto-merge; elements = "+NftSet(mergeCIDRLists(localBypass, directIPs))+"; }")
		chainLines = append(chainLines,
			"    ip daddr @bypass4 return",
		)
	}
	if !selectedModeEmpty && dnsIntercept && (routerMode == "redirect" || !PortListCovers(ports, 53)) {
		if routerMode == "redirect" {
			if !PortListCovers(ports, 53) {
				chainLines = append(chainLines, targetPrefix+"meta l4proto tcp tcp dport 53 redirect to :"+strconv.Itoa(transparentPort)+" comment \"RuOpenRay DNS Intercept\"")
			}
			chainLines = append(chainLines,
				targetPrefix+"meta l4proto udp udp dport 53 drop comment \"RuOpenRay DNS UDP guard\"",
			)
		} else {
			chainLines = append(chainLines, targetPrefix+"meta l4proto { tcp, udp } th dport 53 counter tproxy ip to 127.0.0.1:"+strconv.Itoa(transparentPort)+" meta mark set 1 comment \"RuOpenRay DNS Intercept\"")
		}
	}
	if !selectedModeEmpty && blockQuic {
		chainLines = append(chainLines, targetPrefix+"udp dport 443 drop comment \"RuOpenRay Block QUIC\"")
	}
	p2p := IPList(payload["p2pUdpBypass"])
	if !selectedModeEmpty && routerMode == "tproxy" {
		setLines = append(setLines, "  set p2p_udp_bypass4 { type ipv4_addr; flags timeout; timeout 15m; size 1024; }")
		if len(p2p) > 0 {
			chainLines = append(chainLines, "    ip saddr "+NftSet(p2p)+" udp dport != { 53, 443 } return comment \"RuOpenRay P2P UDP\"")
		}
		chainLines = append(chainLines, "    ip saddr @p2p_udp_bypass4 udp dport != { 53, 443 } return comment \"RuOpenRay temporary UDP bypass\"")
		if rule := marker.rule(); rule != "" {
			chainLines = append(chainLines, targetPrefix+rule)
		}
	}
	if !selectedModeEmpty && bypassMode == "redirect" {
		if len(proxyIPs) > 0 {
			setLines = append(setLines, "  set proxy4 { type ipv4_addr; flags interval; auto-merge; elements = "+NftSet(proxyIPs)+"; }")
		} else {
			setLines = append(setLines, "  set proxy4 { type ipv4_addr; flags interval; }")
		}
		targetPrefix += "ip daddr @proxy4 "
	}
	if !selectedModeEmpty {
		if routerMode == "redirect" {
			redirectMatch := "meta l4proto tcp"
			if len(ports) > 0 {
				redirectMatch = "tcp dport " + NftSet(ports)
			}
			chainLines = append(chainLines, targetPrefix+redirectMatch+" redirect to :"+strconv.Itoa(transparentPort))
		} else {
			chainLines = append(chainLines, targetPrefix+"meta l4proto { tcp, udp }"+DportExpression(ports, "meta")+" counter tproxy ip to 127.0.0.1:"+strconv.Itoa(transparentPort)+" meta mark set 1")
		}
	}
	chainLines = append(chainLines, "  }")
	if redirectKillSwitch6 {
		chainLines = append(chainLines,
			"  chain killswitch6 {",
			"    type filter hook prerouting priority mangle - 5; policy accept;",
			fmt.Sprintf("    iifname != %q return", lanInterface),
			"    fib daddr type local return",
			"    ip6 daddr @killswitch6 counter drop comment \"RuOpenRay Kill Switch IPv6\"",
			"  }",
		)
	}
	if ipv6Policy == "block-lan-ipv6" {
		chainLines = append(chainLines,
			"  chain forward {",
			"    type filter hook forward priority filter - 5; policy accept;",
			fmt.Sprintf("    iifname %q ip6 daddr != { ::1/128, fc00::/7, fe80::/10 } drop comment \"RuOpenRay IPv6 Leak Guard\"", lanInterface),
			"  }",
		)
	}
	meta := map[string]any{
		"routerMode": routerMode,
		"bypassMode": bypassMode,
		"deviceMode": deviceMode,
		"devices":    devices, "p2pUdpBypass": p2p,
		"ports":                ports,
		"portMode":             portMode,
		"blockQuic":            blockQuic,
		"dnsIntercept":         dnsIntercept,
		"lanInterface":         lanInterface,
		"transparentPort":      transparentPort,
		"killSwitch":           killSwitch,
		"killSwitchDeviceMode": killSwitchDeviceMode,
		"killSwitchDevices":    killSwitchDevices,
		"killSwitchIps":        killSwitchIPs,
		"killSwitchDomains":    killSwitchDomains,
		"killSwitchDomainMode": killSwitchDomainMode,
		"directIps":            directIPs,
		"proxyIps":             proxyIPs,
		"amneziaPolicyIps":     amneziaPolicyIPs,
		"amneziaPolicyDomains": amneziaPolicyDomains,
		"amneziaPolicyMark":    amneziaPolicyMark,
		"routerBypassIps":      routerBypassIPs,
		"dnatReplyBypass":      DnatReplyBypassMeta(dnatReplyBypass),
		"serviceBypass":        ServiceBypassMeta(serviceBypass),
		"directDomains":        directDomains,
		"proxyDomains":         proxyDomains,
		"ipv6Policy":           ipv6Policy,
		"path":                 DefaultNftPath,
	}
	compact := func(key string, expanded []string) string {
		if orig, ok := payload["geoOriginal"].(map[string][]string); ok {
			if key == "killSwitchIps" {
				return strings.Join(mergeCIDRLists(CIDRList(orig[key]), CIDRList6(orig[key])), ",")
			}
			if strings.HasSuffix(key, "Ips") {
				return strings.Join(CIDRList(orig[key]), ",")
			}
			return strings.Join(sanitizeMetaDomainList(orig[key]), ",")
		}
		return strings.Join(expanded, ",")
	}
	metaLine := fmt.Sprintf(
		"# ruopenray-meta routerMode=%s bypassMode=%s deviceMode=%s devices=%s portMode=%s ports=%s blockQuic=%t dnsIntercept=%t transparentPort=%d lanInterface=%s killSwitch=%t killSwitchDeviceMode=%s killSwitchDevices=%s killSwitchDomainMode=%s killSwitchIps=%s killSwitchDomains=%s directIps=%s proxyIps=%s amneziaPolicyIps=%s amneziaPolicyDomains=%s amneziaPolicyMark=%s routerBypassIps=%s dnatReplyBypass=%s serviceBypass=%s directDomains=%s proxyDomains=%s ipv6Policy=%s",
		routerMode,
		bypassMode,
		deviceMode,
		strings.Join(devices, ","),
		portMode,
		strings.Join(ports, ","),
		blockQuic,
		dnsIntercept,
		transparentPort,
		lanInterface,
		killSwitch,
		killSwitchDeviceMode,
		strings.Join(killSwitchDevices, ","),
		killSwitchDomainMode,
		compact("killSwitchIps", mergeCIDRLists(killSwitchIPs, killSwitchIPs6)),
		compact("killSwitchDomains", killSwitchDomains),
		compact("directIps", directIPs),
		compact("proxyIps", proxyIPs),
		strings.Join(amneziaPolicyIPs, ","),
		strings.Join(amneziaPolicyDomains, ","),
		amneziaPolicyMark,
		strings.Join(routerBypassIPs, ","),
		strings.Join(DnatReplyBypassMeta(dnatReplyBypass), ","),
		strings.Join(ServiceBypassMeta(serviceBypass), ","),
		compact("directDomains", directDomains),
		compact("proxyDomains", proxyDomains),
		ipv6Policy,
	)
	metaLine += " p2pUdpBypass=" + strings.Join(p2p, ",")
	for _, prefix := range []string{"direct", "proxy", "killSwitch"} {
		for _, suffix := range []string{"Geoip", "Geosite", "Ext"} {
			key := prefix + suffix
			refs := []string{}
			for _, ref := range stringList(payload[key]) {
				if ref != "" && len(ref) < 256 && !strings.ContainsAny(ref, " ,=\\#\r\n\t") {
					refs = append(refs, ref)
				}
			}
			if len(refs) > 0 {
				metaLine += " " + key + "=" + strings.Join(refs, ",")
				meta[key] = refs
			}
		}
	}
	lines := []string{metaLine, "table inet ruopenray {"}
	lines = append(lines, setLines...)
	lines = append(lines, chainLines...)
	lines = append(lines, "}")
	return strings.Join(lines, "\n") + "\n", meta
}

func HotplugScript() string {
	return `#!/bin/sh
case "$ACTION" in ifup|ifupdate|ifdown|reload|"") ;; *) exit 0 ;; esac
# The CLI shares the API/cron lock and performs nft --check + atomic replacement.
/usr/bin/ruopenray-ui --firewall-reload || {
    logger -t ruopenray "firewall reload failed; previous table retained or rollback reported"
    exit 1
}
`
}

func StepOK(step map[string]any) bool {
	return step["ok"] == true
}

func AllStepsOK(steps []map[string]any) bool {
	for _, step := range steps {
		if !StepOK(step) {
			return false
		}
	}
	return true
}

func stringList(value any) []string {
	var out []string
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			if clean := strings.TrimSpace(fmt.Sprint(item)); clean != "" && clean != "<nil>" {
				out = append(out, clean)
			}
		}
	case []string:
		for _, item := range typed {
			if clean := strings.TrimSpace(item); clean != "" {
				out = append(out, clean)
			}
		}
	case string:
		for _, item := range strings.Split(typed, ",") {
			if clean := strings.TrimSpace(item); clean != "" {
				out = append(out, clean)
			}
		}
	}
	return out
}

func boolPayload(payload map[string]any, key string, fallback bool) bool {
	value, ok := payload[key]
	if !ok {
		return fallback
	}
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		clean := strings.ToLower(strings.TrimSpace(typed))
		return clean == "true" || clean == "1" || clean == "yes" || clean == "on"
	default:
		return fmt.Sprint(value) == "1"
	}
}

func portRange(value string) (int, int, bool) {
	parts := strings.Split(value, "-")
	if len(parts) == 1 {
		port, err := strconv.Atoi(strings.TrimSpace(parts[0]))
		if err != nil || port < 0 || port > 65535 {
			return 0, 0, false
		}
		return port, port, true
	}
	if len(parts) != 2 {
		return 0, 0, false
	}
	start, startErr := strconv.Atoi(strings.TrimSpace(parts[0]))
	end, endErr := strconv.Atoi(strings.TrimSpace(parts[1]))
	if startErr != nil || endErr != nil || start < 0 || end > 65535 || start > end {
		return 0, 0, false
	}
	return start, end, true
}

func number(value any, fallback int) int {
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	}
	clean := strings.TrimSpace(fmt.Sprint(value))
	if clean == "" || clean == "<nil>" {
		return fallback
	}
	parsed, err := strconv.Atoi(clean)
	if err != nil {
		return fallback
	}
	return parsed
}

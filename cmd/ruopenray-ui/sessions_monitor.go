package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	sessionsConntrackPath = "/proc/net/nf_conntrack"
	sessionsClosedLimit   = 200
	sessionsMaxReturn     = 250
	sessionsMaxCloseBatch = 200
)

type sessionEntry struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Source  string `json:"source"`
	Proto   string `json:"proto"`
	State   string `json:"state"`
	SrcIP   string `json:"srcIp"`
	SrcPort int    `json:"srcPort"`
	DstIP   string `json:"dstIp"`
	DstPort int    `json:"dstPort"`
	Host    string `json:"host,omitempty"`
	Route   string `json:"route,omitempty"`
	Packets uint64 `json:"packets"`
	Bytes   uint64 `json:"bytes"`
	TTLSec  int    `json:"ttlSec,omitempty"`
	At      string `json:"at"`
}

func parseConntrackSessions(r io.Reader) []sessionEntry {
	now := time.Now().UTC().Format(time.RFC3339)
	items := []sessionEntry{}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 6 {
			continue
		}
		idx := 0
		if fields[0] == "ipv4" || fields[0] == "ipv6" {
			idx = 2
		}
		if idx >= len(fields) {
			continue
		}
		proto := strings.ToLower(fields[idx])
		if proto != "tcp" && proto != "udp" {
			continue
		}
		ttl := 0
		if idx+2 < len(fields) {
			ttl, _ = strconv.Atoi(fields[idx+2])
		}
		state := ""
		if proto == "tcp" && idx+3 < len(fields) && !strings.Contains(fields[idx+3], "=") {
			state = fields[idx+3]
		}
		var srcIP, dstIP string
		var sport, dport int
		var packets, bytes uint64
		for _, tok := range fields {
			if srcIP == "" && strings.HasPrefix(tok, "src=") {
				srcIP = strings.TrimPrefix(tok, "src=")
			} else if dstIP == "" && strings.HasPrefix(tok, "dst=") {
				dstIP = strings.TrimPrefix(tok, "dst=")
			} else if sport == 0 && strings.HasPrefix(tok, "sport=") {
				sport, _ = strconv.Atoi(strings.TrimPrefix(tok, "sport="))
			} else if dport == 0 && strings.HasPrefix(tok, "dport=") {
				dport, _ = strconv.Atoi(strings.TrimPrefix(tok, "dport="))
			} else if strings.HasPrefix(tok, "packets=") {
				v, _ := strconv.ParseUint(strings.TrimPrefix(tok, "packets="), 10, 64)
				packets += v
			} else if strings.HasPrefix(tok, "bytes=") {
				v, _ := strconv.ParseUint(strings.TrimPrefix(tok, "bytes="), 10, 64)
				bytes += v
			}
		}
		if net.ParseIP(srcIP) == nil || net.ParseIP(dstIP) == nil {
			continue
		}
		if state == "" {
			if strings.Contains(scanner.Text(), "[ASSURED]") {
				state = "ASSURED"
			} else if strings.Contains(scanner.Text(), "[UNREPLIED]") {
				state = "UNREPLIED"
			} else {
				state = "ACTIVE"
			}
		}
		id := fmt.Sprintf("%s:%s:%d->%s:%d", proto, srcIP, sport, dstIP, dport)
		items = append(items, sessionEntry{
			ID:      id,
			Status:  "active",
			Source:  "conntrack",
			Proto:   proto,
			State:   state,
			SrcIP:   srcIP,
			SrcPort: sport,
			DstIP:   dstIP,
			DstPort: dport,
			Packets: packets,
			Bytes:   bytes,
			TTLSec:  ttl,
			At:      now,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Bytes != items[j].Bytes {
			return items[i].Bytes > items[j].Bytes
		}
		return items[i].Packets > items[j].Packets
	})
	return items
}

func (s *serverState) readConntrackSessions() ([]sessionEntry, bool) {
	if runtime.GOOS == "windows" {
		return []sessionEntry{}, false
	}
	f, err := os.Open(sessionsConntrackPath)
	if err != nil {
		return []sessionEntry{}, false
	}
	defer f.Close()
	items := parseConntrackSessions(f)
	now := time.Now().UTC().Format(time.RFC3339)

	currentMap := make(map[string]sessionEntry, len(items))
	for _, item := range items {
		currentMap[item.ID] = item
	}
	s.conntrackSessionsMu.Lock()
	for id, prev := range s.sessionsPrevActive {
		if _, still := currentMap[id]; !still {
			prev.Status = "closed"
			prev.At = now
			s.sessionsClosed = append(s.sessionsClosed, prev)
		}
	}
	if len(s.sessionsClosed) > sessionsClosedLimit {
		s.sessionsClosed = s.sessionsClosed[len(s.sessionsClosed)-sessionsClosedLimit:]
	}
	s.sessionsPrevActive = currentMap
	s.conntrackSessionsMu.Unlock()
	return items, true
}

func sessionMatchesFilter(item sessionEntry, device, route, query string) bool {
	if device != "" && item.SrcIP != device {
		return false
	}
	if route != "" && !strings.EqualFold(item.Route, route) && !strings.Contains(strings.ToLower(item.Route), strings.ToLower(route)) {
		return false
	}
	if query != "" {
		q := strings.ToLower(query)
		hay := strings.ToLower(strings.Join([]string{item.SrcIP, item.DstIP, item.Host, item.Route, item.Proto, item.State, strconv.Itoa(item.DstPort)}, " "))
		if !strings.Contains(hay, q) {
			return false
		}
	}
	return true
}

func isProtectedAdminSession(item sessionEntry, panelPort string) bool {
	src := net.ParseIP(item.SrcIP)
	dst := net.ParseIP(item.DstIP)
	if (src != nil && src.IsLoopback()) || (dst != nil && dst.IsLoopback()) {
		return true
	}
	if item.DstPort == 22 || item.SrcPort == 22 {
		return true
	}
	if port, err := strconv.Atoi(strings.TrimSpace(panelPort)); err == nil && port > 0 {
		if item.DstPort == port || item.SrcPort == port {
			return true
		}
	}
	return false
}

func (s *serverState) xraySessionSnapshots() ([]sessionEntry, []sessionEntry) {
	closed := []sessionEntry{}
	blocked := []sessionEntry{}
	events, _, _, _ := s.domainMonitorEvents(nil, 200)
	for _, ev := range events {
		host := strings.TrimSpace(ev.Host)
		route := strings.TrimSpace(ev.Outbound)
		srcIP := strings.TrimSpace(ev.SourceIP)
		sport, _ := strconv.Atoi(strings.TrimSpace(ev.SourcePort))
		dport, _ := strconv.Atoi(strings.TrimSpace(ev.DestinationPort))
		proto := strings.ToLower(strings.TrimSpace(ev.Protocol))
		if proto == "" {
			proto = "tcp"
		}
		at := strings.TrimSpace(ev.Time)
		routeLower := strings.ToLower(route)
		rawLower := strings.ToLower(ev.Raw)
		isBlocked := strings.Contains(routeLower, "block") || strings.Contains(routeLower, "blackhole") || strings.Contains(routeLower, "reject") || strings.Contains(rawLower, "blocked")
		state := "logged"
		if isBlocked {
			state = "blocked"
		}
		entry := sessionEntry{
			ID:      fmt.Sprintf("xray:%s:%s:%s", srcIP, host, at),
			Source:  firstNonEmpty(ev.Source, "xray"),
			Proto:   proto,
			State:   state,
			SrcIP:   srcIP,
			SrcPort: sport,
			DstIP:   strings.TrimSpace(ev.DestinationIP),
			DstPort: dport,
			Host:    host,
			Route:   route,
			At:      at,
		}
		if isBlocked {
			entry.Status = "blocked"
			blocked = append(blocked, entry)
		} else {
			entry.Status = "closed"
			closed = append(closed, entry)
		}
	}
	return closed, blocked
}

func (s *serverState) sessionsReport(tab, device, route, query string) map[string]any {
	tab = strings.ToLower(strings.TrimSpace(tab))
	if tab != "closed" && tab != "blocked" {
		tab = "active"
	}
	activeAll, conntrackOK := s.readConntrackSessions()
	xrayClosed, xrayBlocked := s.xraySessionSnapshots()

	s.conntrackSessionsMu.Lock()
	closedAll := make([]sessionEntry, 0, len(s.sessionsClosed)+len(xrayClosed))
	for i := len(s.sessionsClosed) - 1; i >= 0; i-- {
		closedAll = append(closedAll, s.sessionsClosed[i])
	}
	s.conntrackSessionsMu.Unlock()
	closedAll = append(closedAll, xrayClosed...)

	deviceSet := map[string]bool{}
	routeSet := map[string]bool{}
	collectMeta := func(list []sessionEntry) {
		for _, item := range list {
			if item.SrcIP != "" {
				deviceSet[item.SrcIP] = true
			}
			if item.Route != "" {
				routeSet[item.Route] = true
			}
		}
	}
	collectMeta(activeAll)
	collectMeta(closedAll)
	collectMeta(xrayBlocked)

	devices := make([]string, 0, len(deviceSet))
	for ip := range deviceSet {
		devices = append(devices, ip)
	}
	sort.Strings(devices)
	routes := make([]string, 0, len(routeSet))
	for r := range routeSet {
		routes = append(routes, r)
	}
	sort.Strings(routes)

	filterList := func(list []sessionEntry) []sessionEntry {
		out := []sessionEntry{}
		for _, item := range list {
			if sessionMatchesFilter(item, device, route, query) {
				out = append(out, item)
				if len(out) >= sessionsMaxReturn {
					break
				}
			}
		}
		return out
	}

	activeFiltered := filterList(activeAll)
	closedFiltered := filterList(closedAll)
	blockedFiltered := filterList(xrayBlocked)

	var items []sessionEntry
	switch tab {
	case "closed":
		items = closedFiltered
	case "blocked":
		items = blockedFiltered
	default:
		items = activeFiltered
	}
	return map[string]any{
		"ok":                 true,
		"tab":                tab,
		"conntrackAvailable": conntrackOK,
		"canClose":           runtime.GOOS != "windows" && commandExists("conntrack"),
		"counts": map[string]int{
			"active":  len(activeAll),
			"closed":  len(closedAll),
			"blocked": len(xrayBlocked),
		},
		"devices": devices,
		"routes":  routes,
		"items":   items,
	}
}

func (s *serverState) closeSessions(payload map[string]any) map[string]any {
	if runtime.GOOS == "windows" || !commandExists("conntrack") {
		return map[string]any{"ok": false, "error": "Утилита conntrack недоступна на этой системе"}
	}
	mode := strings.ToLower(trimmedPayloadString(payload, "mode"))
	if mode == "single" {
		proto := strings.ToLower(trimmedPayloadString(payload, "proto"))
		if proto != "tcp" && proto != "udp" {
			return map[string]any{"ok": false, "error": "Поддерживаются только tcp и udp"}
		}
		srcIP := net.ParseIP(trimmedPayloadString(payload, "srcIp"))
		dstIP := net.ParseIP(trimmedPayloadString(payload, "dstIp"))
		sport, err1 := strconv.Atoi(trimmedPayloadString(payload, "srcPort"))
		dport, err2 := strconv.Atoi(trimmedPayloadString(payload, "dstPort"))
		if srcIP == nil || dstIP == nil || err1 != nil || err2 != nil || sport <= 0 || sport > 65535 || dport <= 0 || dport > 65535 {
			return map[string]any{"ok": false, "error": "Некорректные параметры соединения"}
		}
		entry := sessionEntry{Proto: proto, SrcIP: srcIP.String(), DstIP: dstIP.String(), SrcPort: sport, DstPort: dport}
		if isProtectedAdminSession(entry, s.cfg.Port) {
			return map[string]any{"ok": false, "error": "Защищённое соединение управления (SSH/панель/localhost) закрыть нельзя"}
		}
		res := runTimeout(4*time.Second, "conntrack", "-D", "-p", proto, "-s", srcIP.String(), "-d", dstIP.String(), "--sport", strconv.Itoa(sport), "--dport", strconv.Itoa(dport))
		if res["ok"] != true {
			return map[string]any{"ok": false, "error": firstNonEmpty(cleanPayloadString(res, "stderr"), "Не удалось закрыть соединение")}
		}
		return map[string]any{"ok": true, "closed": 1}
	}

	device := trimmedPayloadString(payload, "device")
	query := trimmedPayloadString(payload, "q")
	active, ok := s.readConntrackSessions()
	if !ok {
		return map[string]any{"ok": false, "error": "Таблица conntrack недоступна"}
	}
	closedCount := 0
	skippedAdmin := 0
	failed := 0
	for _, item := range active {
		if closedCount >= sessionsMaxCloseBatch {
			break
		}
		if !sessionMatchesFilter(item, device, "", query) {
			continue
		}
		if isProtectedAdminSession(item, s.cfg.Port) {
			skippedAdmin++
			continue
		}
		if item.SrcPort <= 0 || item.DstPort <= 0 {
			continue
		}
		res := runTimeout(2*time.Second, "conntrack", "-D", "-p", item.Proto, "-s", item.SrcIP, "-d", item.DstIP, "--sport", strconv.Itoa(item.SrcPort), "--dport", strconv.Itoa(item.DstPort))
		if res["ok"] == true {
			closedCount++
		} else {
			failed++
		}
	}
	s.recordFlightEvent("sessions-close", "info", fmt.Sprintf("Закрыто соединений: %d (защищено: %d, ошибок: %d)", closedCount, skippedAdmin, failed), nil)
	return map[string]any{
		"ok":           true,
		"closed":       closedCount,
		"skippedAdmin": skippedAdmin,
		"failed":       failed,
	}
}

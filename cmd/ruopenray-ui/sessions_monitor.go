package main

import (
	"bufio"
	"container/heap"
	"context"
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
	sessionsConntrackPath    = "/proc/net/nf_conntrack"
	sessionsClosedLimit      = 200
	sessionsMaxReturn        = 250
	sessionsMaxCloseAttempts = 200
	sessionsMaxScanLines     = 50000
	sessionsCloseBudget      = 15 * time.Second
)

type compactSession struct {
	Proto   string
	State   string
	SrcIP   string
	SrcPort int
	DstIP   string
	DstPort int
	Packets uint64
	Bytes   uint64
}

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

type sessionMinHeap []sessionEntry

func (h sessionMinHeap) Len() int { return len(h) }
func (h sessionMinHeap) Less(i, j int) bool {
	if h[i].Bytes != h[j].Bytes {
		return h[i].Bytes < h[j].Bytes
	}
	return h[i].Packets < h[j].Packets
}
func (h sessionMinHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *sessionMinHeap) Push(x any)   { *h = append(*h, x.(sessionEntry)) }
func (h *sessionMinHeap) Pop() any {
	old := *h
	n := len(old)
	item := old[n-1]
	*h = old[:n-1]
	return item
}

func parseConntrackLine(line, now string) (sessionEntry, bool) {
	fields := strings.Fields(line)
	if len(fields) < 6 {
		return sessionEntry{}, false
	}
	idx := 0
	if fields[0] == "ipv4" || fields[0] == "ipv6" {
		idx = 2
	}
	if idx >= len(fields) {
		return sessionEntry{}, false
	}
	proto := strings.ToLower(fields[idx])
	if proto != "tcp" && proto != "udp" {
		return sessionEntry{}, false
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
		return sessionEntry{}, false
	}
	if state == "" {
		if strings.Contains(line, "[ASSURED]") {
			state = "ASSURED"
		} else if strings.Contains(line, "[UNREPLIED]") {
			state = "UNREPLIED"
		} else {
			state = "ACTIVE"
		}
	}
	id := fmt.Sprintf("%s:%s:%d->%s:%d", proto, srcIP, sport, dstIP, dport)
	return sessionEntry{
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
	}, true
}

func parseConntrackSessions(r io.Reader) []sessionEntry {
	items, _, _ := scanConntrackTop(r, sessionsMaxReturn, "", "", false)
	return items
}

func scanConntrackTop(r io.Reader, limit int, device, query string, trackSnapshot bool) ([]sessionEntry, map[string]compactSession, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	if limit <= 0 {
		limit = sessionsMaxReturn
	}
	h := &sessionMinHeap{}
	heap.Init(h)
	var snapshot map[string]compactSession
	if trackSnapshot {
		snapshot = make(map[string]compactSession)
	}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)
	lines := 0
	for scanner.Scan() {
		lines++
		if lines > sessionsMaxScanLines {
			break
		}
		item, ok := parseConntrackLine(scanner.Text(), now)
		if !ok {
			continue
		}
		if trackSnapshot {
			snapshot[item.ID] = compactSession{
				Proto:   item.Proto,
				State:   item.State,
				SrcIP:   item.SrcIP,
				SrcPort: item.SrcPort,
				DstIP:   item.DstIP,
				DstPort: item.DstPort,
				Packets: item.Packets,
				Bytes:   item.Bytes,
			}
		}
		if !sessionMatchesFilter(item, device, "", query) {
			continue
		}
		if h.Len() < limit {
			heap.Push(h, item)
		} else if h.Len() > 0 && (item.Bytes > (*h)[0].Bytes || (item.Bytes == (*h)[0].Bytes && item.Packets > (*h)[0].Packets)) {
			(*h)[0] = item
			heap.Fix(h, 0)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, nil, err
	}
	out := make([]sessionEntry, h.Len())
	for i := len(out) - 1; i >= 0; i-- {
		out[i] = heap.Pop(h).(sessionEntry)
	}
	return out, snapshot, nil
}

func (s *serverState) appendClosedRingLocked(entry sessionEntry) {
	if len(s.sessionsClosed) != sessionsClosedLimit {
		s.sessionsClosed = make([]sessionEntry, sessionsClosedLimit)
		s.sessionsClosedHead = 0
		s.sessionsClosedLen = 0
	}
	s.sessionsClosed[s.sessionsClosedHead] = entry
	s.sessionsClosedHead = (s.sessionsClosedHead + 1) % sessionsClosedLimit
	if s.sessionsClosedLen < sessionsClosedLimit {
		s.sessionsClosedLen++
	}
}

func (s *serverState) snapshotClosedRing() []sessionEntry {
	s.conntrackSessionsMu.Lock()
	defer s.conntrackSessionsMu.Unlock()
	if s.sessionsClosedLen == 0 || len(s.sessionsClosed) != sessionsClosedLimit {
		return []sessionEntry{}
	}
	out := make([]sessionEntry, 0, s.sessionsClosedLen)
	for i := 0; i < s.sessionsClosedLen; i++ {
		idx := (s.sessionsClosedHead - 1 - i + sessionsClosedLimit) % sessionsClosedLimit
		out = append(out, s.sessionsClosed[idx])
	}
	return out
}

func (s *serverState) readConntrackSnapshot(device, query string, limit int) ([]sessionEntry, []string, int, bool, string) {
	if runtime.GOOS == "windows" {
		return []sessionEntry{}, []string{}, 0, false, ""
	}
	s.conntrackScanMu.Lock()
	defer s.conntrackScanMu.Unlock()
	f, err := os.Open(sessionsConntrackPath)
	if err != nil {
		return []sessionEntry{}, []string{}, 0, false, err.Error()
	}
	defer f.Close()
	items, currentMap, scanErr := scanConntrackTop(f, limit, device, query, true)
	if scanErr != nil {
		return []sessionEntry{}, []string{}, 0, false, scanErr.Error()
	}
	now := time.Now().UTC().Format(time.RFC3339)
	devicesMap := make(map[string]struct{})
	for _, cs := range currentMap {
		if cs.SrcIP != "" {
			devicesMap[cs.SrcIP] = struct{}{}
		}
	}
	devices := make([]string, 0, len(devicesMap))
	for ip := range devicesMap {
		devices = append(devices, ip)
	}
	sort.Strings(devices)

	s.conntrackSessionsMu.Lock()
	for id, prev := range s.sessionsPrevActive {
		if _, still := currentMap[id]; !still {
			s.appendClosedRingLocked(sessionEntry{
				ID:      id,
				Status:  "closed",
				Source:  "conntrack",
				Proto:   prev.Proto,
				State:   prev.State,
				SrcIP:   prev.SrcIP,
				SrcPort: prev.SrcPort,
				DstIP:   prev.DstIP,
				DstPort: prev.DstPort,
				Packets: prev.Packets,
				Bytes:   prev.Bytes,
				At:      now,
			})
		}
	}
	s.sessionsPrevActive = currentMap
	s.conntrackSessionsMu.Unlock()
	return items, devices, len(currentMap), true, ""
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

func isBlockedRouteTag(route, raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(route))
	if lower == "block" || lower == "blackhole" || lower == "reject" || strings.HasPrefix(lower, "block:") || strings.HasPrefix(lower, "blackhole:") {
		return true
	}
	return strings.Contains(strings.ToLower(raw), "[block]")
}

func (s *serverState) xraySessionSnapshots() ([]sessionEntry, []sessionEntry) {
	logged := []sessionEntry{}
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
		isBlocked := isBlockedRouteTag(route, ev.Raw)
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
			entry.Status = "logged"
			logged = append(logged, entry)
		}
	}
	return logged, blocked
}

func (s *serverState) sessionsReport(tab, device, route, query string) map[string]any {
	tab = strings.ToLower(strings.TrimSpace(tab))
	if tab != "closed" && tab != "blocked" && tab != "logged" {
		tab = "active"
	}
	activeRoute := route
	if tab == "active" || tab == "closed" {
		activeRoute = ""
	}
	activeItems, activeDevices, activeTotal, conntrackOK, scanErr := s.readConntrackSnapshot(device, query, sessionsMaxReturn)
	closedAll := s.snapshotClosedRing()
	xrayLogged, xrayBlocked := s.xraySessionSnapshots()

	deviceSet := make(map[string]bool, len(activeDevices))
	for _, ip := range activeDevices {
		deviceSet[ip] = true
	}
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
	collectMeta(closedAll)
	collectMeta(xrayLogged)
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

	filterList := func(list []sessionEntry, useRoute bool) []sessionEntry {
		out := []sessionEntry{}
		rf := ""
		if useRoute {
			rf = route
		}
		for _, item := range list {
			if sessionMatchesFilter(item, device, rf, query) {
				out = append(out, item)
				if len(out) >= sessionsMaxReturn {
					break
				}
			}
		}
		return out
	}

	var items []sessionEntry
	switch tab {
	case "closed":
		items = filterList(closedAll, false)
	case "blocked":
		items = filterList(xrayBlocked, true)
	case "logged":
		items = filterList(xrayLogged, true)
	default:
		items = activeItems
	}
	out := map[string]any{
		"ok":                 true,
		"tab":                tab,
		"routeFilterApplied": activeRoute != "",
		"conntrackAvailable": conntrackOK,
		"canClose":           runtime.GOOS != "windows" && commandExists("conntrack") && conntrackOK,
		"counts": map[string]int{
			"active":  activeTotal,
			"closed":  len(closedAll),
			"blocked": len(xrayBlocked),
			"logged":  len(xrayLogged),
		},
		"devices": devices,
		"routes":  routes,
		"items":   items,
	}
	if scanErr != "" {
		out["scanError"] = scanErr
	}
	return out
}

func (s *serverState) closeSessions(ctx context.Context, payload map[string]any) map[string]any {
	return s.closeSessionsWithRunner(ctx, payload, runTimeout)
}

func (s *serverState) closeSessionsWithRunner(ctx context.Context, payload map[string]any, run func(time.Duration, string, ...string) map[string]any) map[string]any {
	mode := strings.ToLower(trimmedPayloadString(payload, "mode"))
	if mode != "single" && mode != "all" {
		return map[string]any{"ok": false, "error": "Укажите явный режим: mode=single или mode=all"}
	}
	if runtime.GOOS != "windows" && !commandExists("conntrack") {
		return map[string]any{"ok": false, "error": "Утилита conntrack недоступна на этой системе"}
	}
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
		res := run(4*time.Second, "conntrack", "-D", "-p", proto, "-s", srcIP.String(), "-d", dstIP.String(), "--sport", strconv.Itoa(sport), "--dport", strconv.Itoa(dport))
		if res["ok"] != true {
			return map[string]any{"ok": false, "error": firstNonEmpty(cleanPayloadString(res, "stderr"), "Не удалось закрыть соединение")}
		}
		return map[string]any{"ok": true, "closed": 1, "failed": 0, "remaining": 0}
	}

	if !boolPayload(payload, "confirm", false) {
		return map[string]any{"ok": false, "error": "Подтвердите массовое закрытие соединений (confirm=true)"}
	}
	if trimmedPayloadString(payload, "route") != "" {
		return map[string]any{"ok": false, "error": "Фильтр по маршруту не поддерживается для активных conntrack-соединений"}
	}
	device := trimmedPayloadString(payload, "device")
	query := trimmedPayloadString(payload, "q")
	active, _, _, ok, scanErr := s.readConntrackSnapshot(device, query, sessionsMaxScanLines)
	if !ok {
		return map[string]any{"ok": false, "error": firstNonEmpty(scanErr, "Таблица conntrack недоступна")}
	}
	return s.executeBulkSessionClose(ctx, active, device, query, run)
}

func (s *serverState) executeBulkSessionClose(ctx context.Context, active []sessionEntry, device, query string, run func(time.Duration, string, ...string) map[string]any) map[string]any {
	if ctx == nil {
		ctx = context.Background()
	}
	deadline := time.Now().Add(sessionsCloseBudget)
	attempts := 0
	closedCount := 0
	skippedAdmin := 0
	failed := 0
	canceled := false
	targets := 0
	for _, item := range active {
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
		targets++
		if attempts >= sessionsMaxCloseAttempts || ctx.Err() != nil || time.Now().After(deadline) {
			if ctx.Err() != nil || time.Now().After(deadline) {
				canceled = true
			}
			continue
		}
		attempts++
		res := run(2*time.Second, "conntrack", "-D", "-p", item.Proto, "-s", item.SrcIP, "-d", item.DstIP, "--sport", strconv.Itoa(item.SrcPort), "--dport", strconv.Itoa(item.DstPort))
		if res["ok"] == true {
			closedCount++
		} else {
			failed++
		}
	}
	remaining := targets - attempts
	if remaining < 0 {
		remaining = 0
	}
	partial := closedCount > 0 && (failed > 0 || remaining > 0 || canceled)
	ok := failed == 0 && !canceled
	s.recordFlightEvent("sessions-close", "info", fmt.Sprintf("Закрытие сессий: закрыто %d, ошибок %d, осталось %d", closedCount, failed, remaining), map[string]any{
		"closed":       closedCount,
		"failed":       failed,
		"remaining":    remaining,
		"skippedAdmin": skippedAdmin,
	})
	out := map[string]any{
		"ok":           ok,
		"closed":       closedCount,
		"failed":       failed,
		"attempts":     attempts,
		"remaining":    remaining,
		"skippedAdmin": skippedAdmin,
		"partial":      partial,
		"canceled":     canceled,
	}
	if !ok {
		out["error"] = fmt.Sprintf("Ошибки закрытия соединений: закрыто %d, ошибок %d, не обработано %d", closedCount, failed, remaining)
	}
	return out
}

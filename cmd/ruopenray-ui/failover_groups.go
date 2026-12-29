package main

import (
	"context"
	"fmt"
	"math/bits"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Each group owns one Xray balancer. Its sole selector is the favorite.
// A temporary RoutingService override never rewrites rules, profiles or drafts.
type failoverGroup struct {
	BalancerTag       string   `json:"balancerTag"`
	Reserves          []string `json:"reserves"`
	DetectInstability bool     `json:"detectInstability,omitempty"`
}

const favoriteWindow = 5 * time.Minute

type groupHealth struct {
	Favorite    string    `json:"favorite"`
	Active      string    `json:"active"`
	Fails       int       `json:"consecutiveFails"`
	RecentFails int       `json:"recentFails,omitempty"`
	Switches    uint64    `json:"switchesTotal"`
	Error       string    `json:"lastError,omitempty"`
	CheckedAt   time.Time `json:"checkedAt"`
	StableSec   int       `json:"stableSec"`
	FavoriteOK  bool      `json:"favoriteOk"`
	since       time.Time
	history     uint32
	// A different connection behind the same tag must earn a new recovery window.
	revision string
	timedOut bool
}

func sameFailoverConfig(a, b failoverSettings) bool { return reflect.DeepEqual(a, b) }

func (h *groupHealth) sample(now time.Time, interval time.Duration, active, favorite bool) {
	if !active {
		h.Fails++
	} else {
		h.Fails = 0
	}
	h.Error = ""
	h.FavoriteOK = favorite
	if !favorite || h.Active == h.Favorite {
		h.since = time.Time{}
	} else if h.timedOut && !h.since.IsZero() && now.After(h.CheckedAt) && now.Sub(h.CheckedAt) > interval {
		h.since = h.since.Add(now.Sub(h.CheckedAt))
	} else if h.since.IsZero() || now.Before(h.CheckedAt) || now.Sub(h.CheckedAt) > interval+interval/2+5*time.Second {
		h.since = now
	}
	h.timedOut = false
	h.StableSec = 0
	if !h.since.IsZero() {
		h.StableSec = int(now.Sub(h.since) / time.Second)
	}
	h.CheckedAt = now
}

func (h *groupHealth) sampleGroup(now time.Time, cfg failoverSettings, g failoverGroup, active, favorite bool) {
	interval := time.Duration(cfg.IntervalSec) * time.Second
	if !g.DetectInstability || now.Before(h.CheckedAt) || now.Sub(h.CheckedAt) > interval+interval/2+5*time.Second {
		h.history = 0
		h.RecentFails = 0
	}
	h.sample(now, interval, active, favorite)
	if g.DetectInstability {
		window := 2*cfg.FailThreshold - 1
		h.history = (h.history << 1) & ((1 << window) - 1)
		if !active {
			h.history |= 1
		}
		h.RecentFails = bits.OnesCount32(h.history)
	}
}

func (h groupHealth) needsReserve(g failoverGroup, threshold int) bool {
	// Never switch on a successful round just because earlier probes failed.
	return h.Fails >= threshold || (g.DetectInstability && h.Fails > 0 && h.RecentFails >= threshold)
}

func (h groupHealth) choose(g failoverGroup, threshold int, probe func(string) bool) string {
	if h.Active != h.Favorite && h.StableSec >= int(favoriteWindow/time.Second) {
		return h.Favorite
	}
	if h.needsReserve(g, threshold) {
		// In unstable conditions advance through the list before revisiting
		// earlier exits. Wrap if the remaining reserves are down.
		start := 0
		if g.DetectInstability {
			start = slices.Index(g.Reserves, h.Active) + 1
		}
		for i := range g.Reserves {
			tag := g.Reserves[(start+i)%len(g.Reserves)]
			if tag != h.Active && probe(tag) {
				return tag
			}
		}
	}
	return ""
}

func safeGroupTag(v string) bool {
	return v != "" && len(v) <= 256 && !strings.HasPrefix(v, "-") && strings.IndexFunc(v, unicode.IsSpace) < 0 && !strings.ContainsRune(v, 0)
}

func groupFavorite(cfg map[string]any, g failoverGroup) (string, error) {
	if !safeGroupTag(g.BalancerTag) || len(g.Reserves) == 0 || len(g.Reserves) > 8 {
		return "", fmt.Errorf("Для группы укажите тег и от 1 до 8 резервных серверов")
	}
	var fav string
	for _, item := range asArray(mapValue(cfg["routing"])["balancers"]) {
		b := mapValue(item)
		if b["tag"] != g.BalancerTag {
			continue
		}
		sel := stringList(b["selector"])
		strategy := trimmedPayloadString(mapValue(b["strategy"]), "type")
		if fav != "" || len(sel) != 1 || !safeGroupTag(sel[0]) || (strategy != "" && strategy != "random") || trimmedPayloadString(b, "fallbackTag") != "" {
			return "", fmt.Errorf("Группа %s должна содержать один точный тег с выбором random без fallbackTag", g.BalancerTag)
		}
		fav = sel[0]
	}
	if fav == "" {
		return "", fmt.Errorf("Нет активного балансировщика %s", g.BalancerTag)
	}
	out := asArray(cfg["outbounds"])
	for _, o := range out {
		tag, _ := mapValue(o)["tag"].(string)
		if tag != fav && strings.HasPrefix(tag, fav) {
			return "", fmt.Errorf("Селектор %s совпадает с несколькими выходами", fav)
		}
	}
	seen := make(map[string]bool)
	for _, tag := range append([]string{fav}, g.Reserves...) {
		if seen[tag] || !safeGroupTag(tag) {
			return "", fmt.Errorf("Некорректный или повторный сервер в группе %s", g.BalancerTag)
		}
		seen[tag] = true
		switch activeOutboundByTag(out, tag)["protocol"] {
		case "vless", "vmess", "shadowsocks", "trojan", "hysteria", "hysteria2", "wireguard", "socks", "http":
		default:
			return "", fmt.Errorf("Выход %s отсутствует или не является VPN-сервером", tag)
		}
	}
	return fav, nil
}

func groupAPI(active map[string]any) (string, error) {
	if !routingServiceEnabled(active) {
		return "", fmt.Errorf("Для резервирования групп нужен локальный RoutingService Xray")
	}
	return routingAPIServer(active)
}

func validateFailoverGroups(active map[string]any, groups []failoverGroup) error {
	if _, err := groupAPI(active); err != nil {
		return err
	}
	if len(groups) > 8 {
		return fmt.Errorf("Допускается до 8 групп")
	}
	seen := map[string]bool{}
	for _, g := range groups {
		if seen[g.BalancerTag] {
			return fmt.Errorf("Группа %s указана дважды", g.BalancerTag)
		}
		seen[g.BalancerTag] = true
		if _, err := groupFavorite(active, g); err != nil {
			return err
		}
	}
	return nil
}

// 'api bi' prints a numbered override row (blank when unset) and the
// selector matches. Never infer a selection from missing or ambiguous output.
func parseGroupSelection(body string, fav string, reserves []string) (string, error) {
	var selected, override string
	var section string
	invalid := fmt.Errorf("Xray не подтвердил состав группы или активный выход")
	var gotOverride, gotSelect bool
	for _, line := range strings.Split(body, "\n") {
		switch strings.TrimSpace(line) {
		case "- Selecting Override:":
			section = "override"
			continue
		case "- Selects:":
			section = "select"
			continue
		case "":
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != "1" || len(fields) > 2 {
			return "", invalid
		}
		switch section {
		case "override":
			if gotOverride {
				return "", invalid
			}
			gotOverride = true
			if len(fields) == 2 {
				override = fields[1]
			}
		case "select":
			if gotSelect || len(fields) != 2 {
				return "", invalid
			}
			gotSelect = true
			selected = fields[1]
		default:
			return "", invalid
		}
	}
	if !gotOverride || !gotSelect || selected != fav {
		return "", invalid
	}
	if override == "" || override == fav {
		return fav, nil
	}
	for _, tag := range reserves {
		if tag == override {
			return tag, nil
		}
	}
	return "", invalid
}

func (s *serverState) groupSelection(server string, g failoverGroup, fav string) (string, error) {
	body, err := s.routingCommand(nil, "api", "bi", "--server="+server, "--timeout=3", g.BalancerTag)
	if err != nil {
		return "", fmt.Errorf("Не удалось прочитать балансировщик Xray")
	}
	return parseGroupSelection(string(body), fav, g.Reserves)
}

func (s *serverState) switchGroup(server string, g failoverGroup, fav, target string) error {
	args := []string{"api", "bo", "--server=" + server, "--timeout=3", "-b", g.BalancerTag}
	if target == fav {
		args = append(args, "-r")
	} else {
		args = append(args, target)
	}
	if _, err := s.routingCommand(nil, args...); err != nil {
		return fmt.Errorf("Xray отклонил переключение группы")
	}
	if got, err := s.groupSelection(server, g, fav); err != nil || got != target {
		return fmt.Errorf("Не удалось подтвердить переключение группы")
	}
	return nil
}

// Use RAM for frequent probes on flash-backed routers. Each outbound, including
// a backup shared between groups, is tested at most once per mode per round.
func (s *serverState) groupProbe(ctx context.Context, cfg failoverSettings, all []any, custom subscriptionCandidateProbe) func(string) bool {
	return s.groupProbeMode(ctx, cfg, all, custom, false)
}

func (s *serverState) groupProbeMode(ctx context.Context, cfg failoverSettings, all []any, custom subscriptionCandidateProbe, single bool) func(string) bool {
	var cache sync.Map
	return func(tag string) bool {
		check, _ := cache.LoadOrStore(tag, sync.OnceValue(func() bool {
			out := activeOutboundByTag(all, tag)
			if out == nil || ctx.Err() != nil {
				return false
			}
			if custom != nil {
				return custom(ctx, 0, out, all, subscriptionCandidateCheckOptions{mode: "http", probeURL: cfg.ProbeURL, timeoutMs: cfg.TimeoutMs, attempts: 1})["ok"] == true
			}
			dir, err := os.MkdirTemp("", "ruopenray-health-")
			if err != nil {
				return false
			}
			defer os.RemoveAll(dir)
			tmp := &serverState{cfg: s.cfg}
			tmp.cfg.DataDir = dir
			probeCtx, cancel := context.WithTimeout(ctx, 2*time.Duration(cfg.TimeoutMs)*time.Millisecond+time.Second)
			defer cancel()
			// Core compatibility conversion may modify nested transport settings.
			isolated := asArray(cloneJSONMap(map[string]any{"outbounds": all})["outbounds"])
			if single {
				// Compare the active server and candidates against the same URL
				// and timeout, with no warm-up, retries or alternate URL.
				_, ok, _ := tmp.httpOutboundSamples(probeCtx, activeOutboundByTag(isolated, tag), isolated, cfg.ProbeURL, cfg.TimeoutMs, 1, true)
				return ok
			}
			_, ok, _, _ := tmp.subscriptionTrafficProbeWithConfig(probeCtx, activeOutboundByTag(isolated, tag), isolated, cfg.ProbeURL, cfg.TimeoutMs, 1)
			return ok
		}))
		return check.(func() bool)()
	}
}

func (s *serverState) inspectGroup(ctx context.Context, active map[string]any, server, revision string, cfg failoverSettings, g failoverGroup, probe func(string) bool, h groupHealth) (groupHealth, string) {
	before := h
	failure := func(err error) (groupHealth, string) {
		if ctx.Err() != nil {
			before.timedOut = true
			before.Error = ctx.Err().Error()
			return before, ""
		}
		h.since = time.Time{}
		h.StableSec = 0
		h.FavoriteOK = false
		h.Error = err.Error()
		h.CheckedAt = time.Now()
		return h, ""
	}
	fav, err := groupFavorite(active, g)
	if err != nil {
		return failure(err)
	}
	current, err := s.groupSelection(server, g, fav)
	if err != nil {
		return failure(err)
	}
	if current != h.Active || fav != h.Favorite || revision != h.revision {
		h = groupHealth{Favorite: fav, Active: current, Switches: h.Switches, revision: revision}
	}
	ok := probe(current)
	favOK := ok
	if current != fav {
		favOK = probe(fav)
	}
	if ctx.Err() != nil {
		return failure(ctx.Err())
	}
	h.sampleGroup(time.Now(), cfg, g, ok, favOK)
	target := h.choose(g, cfg.FailThreshold, probe)
	if ctx.Err() != nil {
		return failure(ctx.Err())
	}
	if target == "" {
		if h.needsReserve(g, cfg.FailThreshold) {
			h.Error = "Нет доступного резерва. Текущий выход сохранён"
		}
		return h, ""
	}
	return s.commitGroupSwitch(ctx, server, revision, cfg, g, h, target, failure)
}

func (s *serverState) commitGroupSwitch(ctx context.Context, server, revision string, cfg failoverSettings, g failoverGroup, h groupHealth, target string, failure func(error) (groupHealth, string)) (groupHealth, string) {
	current, fav := h.Active, h.Favorite
	s.failoverControlMu.Lock()
	defer s.failoverControlMu.Unlock()
	unlock, err := s.beginMutation()
	if err != nil {
		return failure(fmt.Errorf("Панель занята. Переключение отложено"))
	}
	defer unlock()
	if ctx.Err() != nil || s.activeConfigRevision() != revision || !sameFailoverConfig(cfg, s.loadFailoverSettings()) {
		return failure(fmt.Errorf("Во время проверки изменились настройки или конфигурация"))
	}
	actual, err := s.groupSelection(server, g, fav)
	if err != nil || actual != current {
		return failure(fmt.Errorf("Выход изменился во время проверки"))
	}
	if err = s.switchGroup(server, g, fav, target); err != nil {
		return failure(err)
	}
	h.Active = target
	h.Fails = 0
	h.history = 0
	h.RecentFails = 0
	h.Switches++
	if target == fav {
		h.since = time.Time{}
		h.StableSec = 0
	}
	// Publish before releasing failoverControlMu. Settings can be edited
	// while other groups are still probing.
	s.failoverMu.Lock()
	if s.failoverGroups == nil {
		s.failoverGroups = make(map[string]groupHealth)
	}
	s.failoverGroups[g.BalancerTag] = h
	s.failoverSwitchesTotal++
	s.failoverLastSwitchAt = time.Now()
	s.failoverMu.Unlock()
	reason := "failover"
	if target == fav {
		reason = "recovery"
	}
	s.recordSwitchEvent(g.BalancerTag, current, target, reason, fmt.Sprintf("%s: %s → %s", g.BalancerTag, current, target))
	return h, fmt.Sprintf("%s: %s → %s", g.BalancerTag, current, target)
}

type groupCheckResult struct {
	health groupHealth
	detail string
}

// Require two different primaries to fail in this round and on a fresh
// confirmation. Keep normal thresholds for isolated faults and reserves.
func confirmJointFailure(results []groupCheckResult, confirm func(string) bool) []int {
	var failed []int
	distinct := map[string]bool{}
	for i, r := range results {
		h := r.health
		if h.Error == "" && h.Fails > 0 && h.Active != "" && h.Active == h.Favorite && !h.FavoriteOK {
			distinct[h.Active] = true
			failed = append(failed, i)
		}
	}
	if len(distinct) < 2 {
		return nil
	}
	// Each successful confirmation removes that primary from the outage.
	for tag := range distinct {
		if confirm(tag) {
			delete(distinct, tag)
		}
		if len(distinct) < 2 {
			return nil
		}
	}
	return slices.DeleteFunc(failed, func(i int) bool { return !distinct[results[i].health.Active] })
}

func (s *serverState) runGroupChecks(ctx context.Context, cfg failoverSettings, custom subscriptionCandidateProbe) map[string]any {
	fail := func(message string) map[string]any {
		s.failoverMu.Lock()
		s.failoverLastOK = false
		s.failoverLastCheckAt = time.Now()
		s.failoverLastError = message
		s.failoverMu.Unlock()
		return map[string]any{"ok": false, "error": message}
	}
	revision := s.activeConfigRevision()
	active, err := s.readActiveConfig()
	if err != nil || revision == "" || revision != s.activeConfigRevision() {
		return fail("Не удалось прочитать действующую конфигурацию Xray")
	}
	server, err := groupAPI(active)
	if err != nil {
		return fail(err.Error())
	}
	normal := s.groupProbe(ctx, cfg, asArray(active["outbounds"]), custom)
	single := s.groupProbeMode(ctx, cfg, asArray(active["outbounds"]), custom, true)
	// Run independent checks with at most two short-lived Xray processes.
	results := make([]groupCheckResult, len(cfg.Groups))
	slots := make(chan struct{}, 2)
	var wg sync.WaitGroup
	seen := map[string]bool{}
	for _, g := range cfg.Groups {
		if seen[g.BalancerTag] || len(cfg.Groups) > 8 {
			return fail("Некорректный список групп")
		}
		seen[g.BalancerTag] = true
	}
	s.failoverMu.Lock()
	tickManualGen := s.failoverManualGen
	s.failoverMu.Unlock()
	for i, g := range cfg.Groups {
		probe := normal
		if g.DetectInstability {
			probe = single
		}
		s.failoverMu.Lock()
		h := s.failoverGroups[g.BalancerTag]
		s.failoverMu.Unlock()
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			results[i].health, results[i].detail = s.inspectGroup(ctx, active, server, revision, cfg, g, probe, h)
		}()
	}
	wg.Wait()
	if cfg.FastJointFailure && ctx.Err() == nil {
		recheck := cfg
		targets := subscriptionProbeTargets(cfg.ProbeURL)
		recheck.ProbeURL = targets[len(targets)-1]
		confirm := s.groupProbeMode(ctx, recheck, asArray(active["outbounds"]), custom, true)
		for _, i := range confirmJointFailure(results, confirm) {
			if ctx.Err() != nil {
				break
			}
			g, h := cfg.Groups[i], results[i].health
			// A candidate must pass the original check, even if the second
			// target is reachable. Do not copy early failures into history.
			target := h.choose(g, 1, single)
			if target == "" || ctx.Err() != nil {
				continue
			}
			results[i].health, results[i].detail = s.commitGroupSwitch(ctx, server, revision, cfg, g, h, target, func(err error) (groupHealth, string) {
				h.Error = err.Error()
				return h, ""
			})
		}
	}
	notifySwitches := func() {
		for _, r := range results {
			if r.detail != "" {
				s.recordAudit(nil, "failover-switch", true, r.detail)
				_ = s.sendNotification("failover", "RuOpenRay — переключение VPN", r.detail)
			}
		}
	}
	s.failoverControlMu.Lock()
	if !sameFailoverConfig(cfg, s.loadFailoverSettings()) {
		s.failoverControlMu.Unlock()
		notifySwitches()
		return map[string]any{"ok": false, "skipped": true}
	}
	groups := make(map[string]groupHealth, len(results))
	now := time.Now()
	s.failoverMu.Lock()
	if s.failoverManualGen != tickManualGen {
		s.failoverMu.Unlock()
		s.failoverControlMu.Unlock()
		notifySwitches()
		return map[string]any{"ok": false, "skipped": true}
	}
	s.failoverConsecutiveFails = 0
	s.failoverLastError = ""
	s.failoverLastCheckAt = now
	for i, r := range results {
		tag := cfg.Groups[i].BalancerTag
		groups[tag] = r.health
		if r.health.Error != "" {
			s.failoverLastError = tag + ": " + r.health.Error
		}
		s.failoverConsecutiveFails = max(s.failoverConsecutiveFails, r.health.Fails)
	}
	s.failoverGroups = groups
	ok := s.failoverLastError == ""
	s.failoverLastOK = ok && s.failoverConsecutiveFails == 0
	s.failoverMu.Unlock()
	s.failoverControlMu.Unlock()
	notifySwitches()
	return map[string]any{"ok": ok, "groups": groups}
}

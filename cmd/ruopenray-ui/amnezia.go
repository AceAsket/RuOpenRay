package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	rfw "github.com/AceAsket/RuOpenRay/internal/firewall"
)

var (
	amneziaProfileIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
	amneziaPingHostPattern  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.:_-]{0,252}$`)
)

const (
	amneziaRouteTable     = "5200"
	amneziaRouteTableName = "ruopenray_awg"
	amneziaFwMark         = "0x52000000"
	amneziaLegacyFwMark   = "0x5200"
	amneziaInterfaceName  = "ruopenray-awg0"
	amneziaUserspaceMax   = 32 * 1024 * 1024
	amneziaUserspaceMin   = 128 * 1024
)

func amneziaHasPolicyRule(output string) bool {
	wantMark, err := strconv.ParseUint(amneziaFwMark, 0, 32)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(strings.ToLower(strings.TrimSpace(line)))
		if len(fields) < 7 || fields[1] != "from" || fields[2] != "all" || fields[3] != "fwmark" {
			continue
		}
		markRaw := strings.SplitN(fields[4], "/", 2)[0]
		gotMark, markErr := strconv.ParseUint(markRaw, 0, 32)
		if markErr != nil || gotMark != wantMark {
			continue
		}
		if (fields[5] == "lookup" || fields[5] == "table") &&
			(fields[6] == strings.ToLower(amneziaRouteTable) || fields[6] == strings.ToLower(amneziaRouteTableName)) {
			return true
		}
	}
	return false
}

func amneziaPolicyRuleCleanupCommand() string {
	return fmt.Sprintf("for mark in %s %s; do while ip rule del fwmark $mark table %s 2>/dev/null; do :; done; done", amneziaFwMark, amneziaLegacyFwMark, amneziaRouteTable)
}

func (s *serverState) cachedAmneziaStatus() map[string]any {
	return s.amneziaStatusCache.get(45*time.Second, s.amneziaStatus)
}

func (s *serverState) amneziaStatus() map[string]any {
	result := map[string]any{
		"ok":        true,
		"available": false,
		"running":   false,
		"active":    false,
		"summary":   "AmneziaWG не найден",
		"warnings":  []string{},
		"routePlan": amneziaRoutePlan(),
		"control":   s.amneziaControlStatus(),
	}
	if runtime.GOOS == "windows" {
		result["summary"] = "AmneziaWG проверяется только на роутере."
		return result
	}

	interfaces := amneziaInterfacesStatus()
	services := amneziaServicesStatus()
	wg := amneziaWGStatus()
	routing := amneziaRoutingStatus(interfaces)
	configs := amneziaConfigStatus()
	commands := amneziaCommandStatus()
	kernel := amneziaKernelStatus()
	glinet := amneziaGLInetStatus()
	userspace := s.amneziaUserspaceStatus()

	result["interfaces"] = interfaces
	result["services"] = services
	result["wg"] = wg
	result["routing"] = routing
	result["configs"] = configs
	result["commands"] = commands
	result["kernel"] = kernel
	result["glinet"] = glinet
	result["userspace"] = userspace
	clientConfig := s.amneziaClientConfigStatus(false)
	clientConfig["profiles"] = s.amneziaProfiles()
	result["clientConfig"] = clientConfig
	result["runtime"] = amneziaRuntimeStatus(clientConfig, interfaces, wg, commands)
	result["xrayIntegration"] = s.amneziaXrayIntegrationStatus()
	result["policy"] = s.amneziaPolicyStatus()

	wgInterfaces, _ := wg["interfaces"].([]string)
	available := len(amneziaInterfaceNames(interfaces)) > 0 ||
		len(wgInterfaces) > 0 ||
		boolMap(wg, "hasPeer") ||
		boolMap(configs, "found") ||
		boolMap(kernel, "installed") ||
		boolMap(kernel, "moduleFile") ||
		boolMap(commands, "awg") ||
		boolMap(userspace, "available") ||
		boolMap(services, "found") ||
		boolMap(glinet, "nativeWireGuard")
	running := len(amneziaRunningInterfaceNames(interfaces)) > 0 || boolMap(services, "running") || boolMap(wg, "hasPeer")
	active := running || boolMap(routing, "defaultViaTunnel") || boolMap(routing, "ipRule")

	result["available"] = available
	result["running"] = running
	result["active"] = active
	result["primaryInterface"] = amneziaPrimaryInterface(interfaces)
	result["warnings"] = amneziaWarnings(result)
	switch {
	case boolMap(routing, "defaultViaTunnel"):
		result["summary"] = "AmneziaWG найден и сейчас выглядит как глобальный маршрут по умолчанию"
	case active:
		result["summary"] = "AmneziaWG активен, RuOpenRay может подготовить отдельную политику маршрутизации"
	case available:
		result["summary"] = "AmneziaWG найден, но активный туннель или policy routing пока не видны"
	default:
		result["summary"] = "AmneziaWG не найден"
	}
	if len(result["warnings"].([]string)) > 0 {
		result["ok"] = false
	}
	return result
}

func amneziaRoutePlan() map[string]any {
	return map[string]any{
		"mode":        "managed-policy",
		"target":      "AmneziaWG",
		"table":       amneziaRouteTable,
		"tableName":   amneziaRouteTableName,
		"mark":        amneziaFwMark,
		"description": "RuOpenRay поднимает отдельный управляемый AWG-интерфейс, route table и fwmark. Весь роутер не переключается в AmneziaWG: туда идет только явно выбранный трафик.",
	}
}

func (s *serverState) amneziaXrayIntegrationStatus() map[string]any {
	result := map[string]any{
		"configPath":           s.cfg.ActiveConfig,
		"proxyOutbounds":       0,
		"balancers":            0,
		"rules":                0,
		"transparentReady":     false,
		"outAmneziaExists":     false,
		"outAmneziaMark":       0,
		"outAmneziaLegacyMark": false,
	}
	body, err := os.ReadFile(s.cfg.ActiveConfig)
	if err != nil {
		result["error"] = err.Error()
		return result
	}
	var config map[string]any
	if err := json.Unmarshal(body, &config); err != nil {
		result["error"] = err.Error()
		return result
	}
	systemTags := map[string]bool{"direct": true, "block": true, "dns-out": true, "ruopenray-api": true}
	systemProtocols := map[string]bool{"freedom": true, "blackhole": true, "dns": true}
	proxyOutbounds := 0
	for _, outbound := range anySlice(config["outbounds"]) {
		item, _ := outbound.(map[string]any)
		tag := strings.TrimSpace(fmt.Sprint(item["tag"]))
		protocol := strings.TrimSpace(fmt.Sprint(item["protocol"]))
		if tag == "out-amnezia" {
			result["outAmneziaExists"] = true
			stream, _ := item["streamSettings"].(map[string]any)
			sockopt, _ := stream["sockopt"].(map[string]any)
			mark := int(numberAny(sockopt["mark"]))
			result["outAmneziaMark"] = mark
			if mark != 0x52000000 {
				result["outAmneziaLegacyMark"] = true
			}
		}
		if tag != "" && !systemTags[tag] && !systemProtocols[protocol] {
			proxyOutbounds += 1
		}
	}
	result["proxyOutbounds"] = proxyOutbounds
	for _, inbound := range anySlice(config["inbounds"]) {
		item, _ := inbound.(map[string]any)
		if strings.TrimSpace(fmt.Sprint(item["tag"])) == "transparent_ipv4" {
			result["transparentReady"] = true
			break
		}
	}
	routing, _ := config["routing"].(map[string]any)
	result["rules"] = len(anySlice(routing["rules"]))
	result["balancers"] = len(anySlice(routing["balancers"]))
	return result
}

func (s *serverState) amneziaClientConfigPath() string {
	return filepath.Join(s.cfg.DataDir, "amneziawg", "client.conf")
}

func (s *serverState) amneziaProfilesDir() string {
	return filepath.Join(s.cfg.DataDir, "amneziawg", "profiles")
}

func (s *serverState) amneziaProfilesRegistryPath() string {
	return filepath.Join(s.cfg.DataDir, "amneziawg", "profiles.json")
}

func (s *serverState) amneziaUserspaceInstallPath() string {
	if !filepath.IsAbs(s.cfg.DataDir) {
		return filepath.Join("/etc/ruopenray-ui", "amneziawg", "bin", "amneziawg-go")
	}
	return filepath.Join(s.cfg.DataDir, "amneziawg", "bin", "amneziawg-go")
}

func (s *serverState) amneziaRuntimeDir() string {
	if !filepath.IsAbs(s.cfg.DataDir) {
		return filepath.Join("/etc/ruopenray-ui", "amneziawg", "runtime")
	}
	return filepath.Join(s.cfg.DataDir, "amneziawg", "runtime")
}

func (s *serverState) amneziaRuntimePath(name string) string {
	return filepath.Join(s.amneziaRuntimeDir(), name)
}

func (s *serverState) amneziaClientConfigStatus(includeRaw bool) map[string]any {
	path := s.amneziaClientConfigPath()
	result := map[string]any{
		"exists": false,
		"path":   path,
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return result
	}
	parsed := parseAmneziaClientConfig(string(body))
	result["exists"] = true
	result["updatedAt"] = fileModTimeRFC3339(path)
	result["summary"] = parsed.summary
	result["interface"] = parsed.iface
	result["peer"] = parsed.peer
	result["awgOptions"] = parsed.awgOptions
	result["obfuscationOptions"] = parsed.obfuscationOptions
	result["warnings"] = parsed.warnings
	result["preflight"] = s.amneziaPreflightForConfig(string(body))
	if includeRaw {
		result["rawOptions"] = parsed.rawOptions
		result["config"] = string(body)
	}
	return result
}

func (s *serverState) amneziaClientConfig() map[string]any {
	status := s.amneziaClientConfigStatus(true)
	status["profiles"] = s.amneziaProfiles()
	status["ok"] = true
	return status
}

func (s *serverState) saveAmneziaClientConfig(payload map[string]any) map[string]any {
	raw := trimmedPayloadString(payload, "config")
	if raw == "" {
		return map[string]any{"ok": false, "error": "Вставьте клиентский конфиг AmneziaWG."}
	}
	if len(raw) > 128*1024 {
		return map[string]any{"ok": false, "error": "Конфиг слишком большой."}
	}
	parsed := parseAmneziaClientConfig(raw)
	if len(parsed.errors) > 0 {
		return map[string]any{"ok": false, "error": strings.Join(parsed.errors, " ")}
	}
	path := s.amneziaClientConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	if err := writeFileAtomic(path, []byte(raw+"\n"), 0o600); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	name := trimmedPayloadString(payload, "name")
	if name == "" {
		name = "AmneziaWG"
	}
	if err := s.saveAmneziaProfile(raw, name, trimmedPayloadString(payload, "id"), true); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	s.clearAmneziaCache()
	return map[string]any{"ok": true, "status": s.amneziaStatus()}
}

func (s *serverState) deleteAmneziaClientConfig() map[string]any {
	path := s.amneziaClientConfigPath()
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	s.clearAmneziaCache()
	return map[string]any{"ok": true, "status": s.amneziaStatus()}
}

type amneziaProfileRegistry struct {
	ActiveID    string                 `json:"activeId"`
	SelectedIDs []string               `json:"selectedIds,omitempty"`
	Strategy    string                 `json:"strategy,omitempty"`
	Mode        string                 `json:"mode,omitempty"`
	Profiles    []amneziaProfileRecord `json:"profiles"`
	PolicyRules []amneziaPolicyRule    `json:"policyRules,omitempty"`
}

type amneziaProfileRecord struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	File      string `json:"file"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

type amneziaPolicyRule struct {
	ID        string   `json:"id"`
	Name      string   `json:"name,omitempty"`
	Type      string   `json:"type,omitempty"`
	Domain    []string `json:"domain,omitempty"`
	IP        []string `json:"ip,omitempty"`
	Source    []string `json:"source,omitempty"`
	Inbound   []string `json:"inboundTag,omitempty"`
	Port      string   `json:"port,omitempty"`
	Network   string   `json:"network,omitempty"`
	Target    string   `json:"target"`
	ProfileID string   `json:"profileId,omitempty"`
	Profile   string   `json:"profile,omitempty"`
	CreatedAt string   `json:"createdAt,omitempty"`
	UpdatedAt string   `json:"updatedAt,omitempty"`
}

func (s *serverState) amneziaProfiles() map[string]any {
	reg := s.loadAmneziaProfileRegistry()
	items := []map[string]any{}
	selectedIDs := s.amneziaSelectedProfileIDs(reg)
	selectedSet := map[string]bool{}
	for _, id := range selectedIDs {
		selectedSet[id] = true
	}
	for _, profile := range reg.Profiles {
		if invalidAmneziaProfileFile(profile.File) {
			continue
		}
		path := filepath.Join(s.amneziaProfilesDir(), profile.File)
		body, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		parsed := parseAmneziaClientConfig(string(body))
		active := profile.ID == reg.ActiveID
		items = append(items, amneziaProfileSummary(profile, parsed, active, active || selectedSet[profile.ID], fileModTimeRFC3339(path)))
	}
	if legacy := s.legacyAmneziaProfile(reg, selectedSet); legacy != nil {
		items = append(items, legacy)
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i]["active"] == true {
			return true
		}
		if items[j]["active"] == true {
			return false
		}
		if items[i]["selected"] == true && items[j]["selected"] != true {
			return true
		}
		if items[j]["selected"] == true && items[i]["selected"] != true {
			return false
		}
		return fmt.Sprint(items[i]["name"]) < fmt.Sprint(items[j]["name"])
	})
	return map[string]any{
		"activeId":    reg.ActiveID,
		"selectedIds": selectedIDs,
		"strategy":    amneziaProfileStrategy(reg.Strategy),
		"mode":        amneziaIntegrationMode(reg.Mode),
		"policyRules": normalizeAmneziaPolicyRules(reg.PolicyRules),
		"items":       items,
	}
}

func (s *serverState) legacyAmneziaProfile(reg amneziaProfileRegistry, selectedSet map[string]bool) map[string]any {
	path := s.amneziaClientConfigPath()
	body, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	if reg.ActiveID != "" {
		for _, profile := range reg.Profiles {
			if profile.ID == reg.ActiveID {
				return nil
			}
		}
	}
	parsed := parseAmneziaClientConfig(string(body))
	return amneziaProfileSummary(amneziaProfileRecord{
		ID:        "legacy",
		Name:      "Текущий client.conf",
		File:      filepath.Base(path),
		CreatedAt: fileModTimeRFC3339(path),
		UpdatedAt: fileModTimeRFC3339(path),
	}, parsed, reg.ActiveID == "" || reg.ActiveID == "legacy", reg.ActiveID == "" || reg.ActiveID == "legacy" || selectedSet["legacy"], fileModTimeRFC3339(path))
}

func amneziaProfileSummary(profile amneziaProfileRecord, parsed parsedAmneziaClientConfig, active bool, selected bool, updatedAt string) map[string]any {
	return map[string]any{
		"id":                 profile.ID,
		"name":               profile.Name,
		"active":             active,
		"selected":           selected,
		"summary":            parsed.summary,
		"interface":          parsed.iface,
		"peer":               parsed.peer,
		"obfuscationOptions": parsed.obfuscationOptions,
		"warnings":           parsed.warnings,
		"updatedAt":          firstNonEmpty(updatedAt, profile.UpdatedAt),
	}
}

func (s *serverState) loadAmneziaProfileRegistry() amneziaProfileRegistry {
	body, err := os.ReadFile(s.amneziaProfilesRegistryPath())
	if err != nil {
		return amneziaProfileRegistry{}
	}
	var reg amneziaProfileRegistry
	if err := json.Unmarshal(body, &reg); err != nil {
		log.Print("amnezia: invalid JSON data")
		return amneziaProfileRegistry{}
	}
	return normalizeAmneziaProfileRegistry(reg)
}

func (s *serverState) writeAmneziaProfileRegistry(reg amneziaProfileRegistry) error {
	if err := os.MkdirAll(filepath.Dir(s.amneziaProfilesRegistryPath()), 0o700); err != nil {
		return err
	}
	body, err := json.MarshalIndent(reg, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.amneziaProfilesRegistryPath(), append(body, '\n'), 0o600)
}

func (s *serverState) saveAmneziaProfile(raw, name, id string, active bool) error {
	reg := s.loadAmneziaProfileRegistry()
	now := time.Now().Format(time.RFC3339)
	id = strings.TrimSpace(id)
	if invalidAmneziaProfileID(id) || id == "legacy" {
		id = amneziaProfileID(name)
	}
	if name == "" {
		name = "AmneziaWG"
	}
	record := amneziaProfileRecord{
		ID:        id,
		Name:      name,
		File:      id + ".conf",
		CreatedAt: now,
		UpdatedAt: now,
	}
	found := false
	for idx := range reg.Profiles {
		if reg.Profiles[idx].ID == id {
			record.CreatedAt = reg.Profiles[idx].CreatedAt
			reg.Profiles[idx] = record
			found = true
			break
		}
	}
	if !found {
		reg.Profiles = append(reg.Profiles, record)
	}
	if active {
		reg.ActiveID = id
		reg.SelectedIDs = amneziaAppendUnique(reg.SelectedIDs, id)
	}
	if err := os.MkdirAll(s.amneziaProfilesDir(), 0o700); err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(s.amneziaProfilesDir(), record.File), []byte(strings.TrimSpace(raw)+"\n"), 0o600); err != nil {
		return err
	}
	return s.writeAmneziaProfileRegistry(reg)
}

func (s *serverState) loadAmneziaProfileConfig(id string) (string, bool) {
	if id == "" || id == "legacy" {
		body, err := os.ReadFile(s.amneziaClientConfigPath())
		return string(body), err == nil
	}
	reg := s.loadAmneziaProfileRegistry()
	for _, profile := range reg.Profiles {
		if profile.ID != id || invalidAmneziaProfileFile(profile.File) {
			continue
		}
		body, err := os.ReadFile(filepath.Join(s.amneziaProfilesDir(), profile.File))
		return string(body), err == nil
	}
	return "", false
}

func (s *serverState) loadAmneziaProfile(payload map[string]any) map[string]any {
	id := trimmedPayloadString(payload, "id")
	raw, ok := s.loadAmneziaProfileConfig(id)
	if !ok {
		return map[string]any{"ok": false, "error": "Профиль AmneziaWG не найден."}
	}
	status := s.amneziaClientConfigStatus(false)
	status["config"] = raw
	status["profiles"] = s.amneziaProfiles()
	status["ok"] = true
	return status
}

func (s *serverState) activateAmneziaProfile(payload map[string]any) map[string]any {
	id := trimmedPayloadString(payload, "id")
	raw, ok := s.loadAmneziaProfileConfig(id)
	if !ok {
		return map[string]any{"ok": false, "error": "Профиль AmneziaWG не найден."}
	}
	if err := os.MkdirAll(filepath.Dir(s.amneziaClientConfigPath()), 0o700); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	if err := writeFileAtomic(s.amneziaClientConfigPath(), []byte(strings.TrimSpace(raw)+"\n"), 0o600); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	reg := s.loadAmneziaProfileRegistry()
	reg.ActiveID = id
	if id == "legacy" {
		reg.ActiveID = ""
	}
	reg.SelectedIDs = amneziaAppendUnique(reg.SelectedIDs, id)
	if err := s.writeAmneziaProfileRegistry(reg); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	s.clearAmneziaCache()
	return map[string]any{"ok": true, "status": s.amneziaStatus()}
}

func (s *serverState) deleteAmneziaProfile(payload map[string]any) map[string]any {
	id := trimmedPayloadString(payload, "id")
	if id == "" || id == "legacy" {
		return s.deleteAmneziaClientConfig()
	}
	reg := s.loadAmneziaProfileRegistry()
	next := reg.Profiles[:0]
	removed := false
	for _, profile := range reg.Profiles {
		if profile.ID == id {
			removed = true
			if !invalidAmneziaProfileFile(profile.File) {
				_ = os.Remove(filepath.Join(s.amneziaProfilesDir(), profile.File))
			}
			continue
		}
		next = append(next, profile)
	}
	if !removed {
		return map[string]any{"ok": false, "error": "Профиль AmneziaWG не найден."}
	}
	reg.Profiles = next
	if reg.ActiveID == id {
		reg.ActiveID = ""
		_ = os.Remove(s.amneziaClientConfigPath())
	}
	reg.SelectedIDs = amneziaRemoveID(reg.SelectedIDs, id)
	if err := s.writeAmneziaProfileRegistry(reg); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	s.clearAmneziaCache()
	return map[string]any{"ok": true, "status": s.amneziaStatus()}
}

func (s *serverState) updateAmneziaProfilePool(payload map[string]any) map[string]any {
	reg := s.loadAmneziaProfileRegistry()
	reg.Strategy = amneziaProfileStrategy(trimmedPayloadString(payload, "strategy"))
	if value := cleanPayloadString(payload, "mode"); value != "" {
		reg.Mode = amneziaIntegrationMode(value)
	}
	reg.SelectedIDs = s.cleanAmneziaProfileIDs(stringList(payload["selectedIds"]))
	if len(reg.SelectedIDs) == 0 {
		reg.SelectedIDs = s.cleanAmneziaProfileIDs(stringList(payload["ids"]))
	}
	if len(reg.SelectedIDs) > 0 && !containsString(reg.SelectedIDs, firstNonEmpty(reg.ActiveID, "legacy")) {
		reg.ActiveID = reg.SelectedIDs[0]
	}
	if reg.ActiveID == "legacy" {
		reg.ActiveID = ""
	}
	if reg.ActiveID != "" {
		if raw, ok := s.loadAmneziaProfileConfig(reg.ActiveID); ok {
			if err := os.MkdirAll(filepath.Dir(s.amneziaClientConfigPath()), 0o700); err != nil {
				return map[string]any{"ok": false, "error": err.Error()}
			}
			if err := writeFileAtomic(s.amneziaClientConfigPath(), []byte(strings.TrimSpace(raw)+"\n"), 0o600); err != nil {
				return map[string]any{"ok": false, "error": err.Error()}
			}
		}
	}
	if err := s.writeAmneziaProfileRegistry(reg); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	s.clearAmneziaCache()
	return map[string]any{"ok": true, "status": s.amneziaStatus()}
}

func (s *serverState) updateAmneziaPolicyRules(payload map[string]any) map[string]any {
	reg := s.loadAmneziaProfileRegistry()
	reg.PolicyRules = normalizeAmneziaPolicyRules(amneziaPolicyRulesFromPayload(payload["rules"], reg.PolicyRules))
	if err := s.writeAmneziaProfileRegistry(reg); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	s.clearAmneziaCache()
	return map[string]any{"ok": true, "status": s.amneziaStatus()}
}

func (s *serverState) applyAmneziaPolicy(payload map[string]any) map[string]any {
	if runtime.GOOS == "windows" {
		return map[string]any{"ok": false, "error": "AmneziaWG policy routing applies only on the router."}
	}
	rules := s.loadAmneziaProfileRegistry().PolicyRules
	targets := amneziaPolicyIPv4Targets(rules)
	domains := amneziaPolicyConcreteDomains(rules)
	if len(targets) == 0 && len(domains) == 0 {
		return map[string]any{"ok": false, "error": "No concrete IP/CIDR/domain AmneziaWG policy targets to apply.", "policy": s.amneziaPolicyStatus(), "status": s.amneziaStatus()}
	}
	if !commandExists("ip") {
		return map[string]any{"ok": false, "error": "ip command is not available.", "policy": s.amneziaPolicyStatus(), "status": s.amneziaStatus()}
	}
	link := runTimeout(3*time.Second, "ip", "link", "show", "dev", amneziaInterfaceName)
	if link["ok"] != true {
		return map[string]any{"ok": false, "error": "Start AmneziaWG first: ruopenray-awg0 is not active.", "link": link, "policy": s.amneziaPolicyStatus(), "status": s.amneziaStatus()}
	}
	firewallStatus := s.cachedFirewallStatus()
	if !amneziaPolicyFirewallReady(firewallStatus) {
		return map[string]any{
			"ok":       false,
			"error":    "RuOpenRay firewall must be active and persistent before applying AmneziaWG policy targets.",
			"firewall": firewallStatus,
			"policy":   s.amneziaPolicyStatus(),
			"status":   s.amneziaStatus(),
		}
	}
	firewallPayload := amneziaFirewallPayloadFromStatus(firewallStatus)
	firewallPayload["amneziaPolicyIps"] = targets
	firewallPayload["amneziaPolicyDomains"] = domains
	firewallPayload["amneziaPolicyMark"] = amneziaFwMark
	firewallPayload[firewallCompatibilityConfirmKey] = boolPayload(payload, firewallCompatibilityConfirmKey, false)
	if blocked := s.firewallConfirmation(firewallPayload); blocked != nil {
		return blocked
	}
	previousMark := trimmedPayloadString(firewallStatus, "amneziaPolicyMark")
	steps := []map[string]any{runTimeout(4*time.Second, "ip", "route", "replace", "default", "dev", amneziaInterfaceName, "table", amneziaRouteTable)}
	if amneziaStepsOK(steps) {
		current := runTimeout(4*time.Second, "ip", "rule", "show")
		steps = append(steps, current)
		found := amneziaHasPolicyRule(trimmedPayloadString(current, "stdout"))
		if current["ok"] == true && !found {
			steps = append(steps, runTimeout(4*time.Second, "ip", "rule", "add", "fwmark", amneziaFwMark, "table", amneziaRouteTable, "pref", amneziaRouteTable))
		}
	}
	firewallResult := map[string]any{"ok": false}
	if amneziaStepsOK(steps) {
		firewallResult = s.applyFirewall(firewallPayload)
	}
	ok := amneziaStepsOK(steps) && firewallResult["ok"] == true
	if !ok && previousMark == "" {
		steps = append(steps,
			runTimeout(4*time.Second, "sh", "-c", amneziaPolicyRuleCleanupCommand()),
			runTimeout(4*time.Second, "ip", "route", "flush", "table", amneziaRouteTable),
		)
	}
	s.clearAmneziaCache()
	status := s.amneziaStatus()
	return map[string]any{
		"ok":       ok,
		"targets":  targets,
		"domains":  domains,
		"steps":    steps,
		"firewall": firewallResult,
		"policy":   status["policy"],
		"status":   status,
		"stdout":   concatCommandOutput(steps...),
		"message":  amneziaPolicyApplyMessage(ok, firewallResult),
	}
}

func amneziaPolicyFirewallReady(status map[string]any) bool {
	return status["active"] == true && status["persistent"] == true
}

func (s *serverState) rollbackAmneziaPolicy(payload map[string]any) map[string]any {
	if runtime.GOOS == "windows" {
		return map[string]any{"ok": false, "error": "AmneziaWG policy rollback applies only on the router."}
	}
	firewallStatus := s.cachedFirewallStatus()
	firewallResult := map[string]any{"ok": true, "skipped": true, "reason": "RuOpenRay firewall is not active or persistent."}
	if firewallStatus["active"] == true || firewallStatus["persistent"] == true {
		firewallPayload := amneziaFirewallPayloadFromStatus(firewallStatus)
		firewallPayload["amneziaPolicyIps"] = []string{}
		firewallPayload["amneziaPolicyDomains"] = []string{}
		firewallPayload["amneziaPolicyMark"] = ""
		firewallPayload[firewallCompatibilityConfirmKey] = boolPayload(payload, firewallCompatibilityConfirmKey, false)
		firewallResult = s.applyFirewall(firewallPayload)
		if firewallResult["ok"] != true {
			return firewallResult
		}
	}
	var routeNftsetSteps []map[string]any
	if firewallResult["skipped"] == true {
		if body, err := os.ReadFile(ruOpenRayFirewallNftPath); err == nil {
			saved := s.savedFirewallPayload(string(body))
			saved["amneziaPolicyIps"] = []string{}
			saved["amneziaPolicyDomains"] = []string{}
			saved["amneziaPolicyMark"] = ""
			routeNftsetSteps = applyFirewallDNSMasqProtection(saved)
		} else if os.IsNotExist(err) {
			if path, pathErr := dnsDropinPath(); pathErr == nil {
				if prev, readErr := os.ReadFile(path); readErr == nil {
					var keep []string
					changed := false
					for _, line := range strings.Split(strings.TrimSuffix(string(prev), "\n"), "\n") {
						if strings.Contains(line, "#inet#ruopenray#amnezia4") {
							changed = true
							continue
						}
						if line != "" {
							keep = append(keep, line)
						}
					}
					if changed {
						next := ""
						if len(keep) > 0 {
							next = strings.Join(keep, "\n") + "\n"
						}
						if _, writeErr := writeDNSDropin(next); writeErr != nil {
							routeNftsetSteps = []map[string]any{{"ok": false, "stderr": writeErr.Error()}}
						} else if commandExists("uci") {
							if _, statErr := os.Stat("/etc/init.d/dnsmasq"); statErr == nil {
								routeNftsetSteps = []map[string]any{runTimeout(15*time.Second, "/etc/init.d/dnsmasq", "restart")}
							}
						}
					}
				}
			}
		}
	}
	s.clearAmneziaCache()
	status := s.amneziaStatus()
	ok := (firewallResult["skipped"] == true || firewallResult["ok"] == true) && rfw.AllStepsOK(routeNftsetSteps)
	return map[string]any{
		"ok":               ok,
		"firewall":         firewallResult,
		"routeNftsetSteps": routeNftsetSteps,
		"policy":           status["policy"],
		"status":           status,
		"message":          amneziaPolicyRollbackMessage(ok),
	}
}

func (s *serverState) amneziaSelectedProfileIDs(reg amneziaProfileRegistry) []string {
	ids := s.cleanAmneziaProfileIDs(reg.SelectedIDs)
	if len(ids) > 0 {
		return ids
	}
	if reg.ActiveID != "" {
		return s.cleanAmneziaProfileIDs([]string{reg.ActiveID})
	}
	if _, ok := s.loadAmneziaProfileConfig("legacy"); ok {
		return []string{"legacy"}
	}
	return []string{}
}

func (s *serverState) cleanAmneziaProfileIDs(ids []string) []string {
	known := map[string]bool{}
	for _, profile := range s.loadAmneziaProfileRegistry().Profiles {
		known[profile.ID] = true
	}
	if _, ok := s.loadAmneziaProfileConfig("legacy"); ok {
		known["legacy"] = true
	}
	out := []string{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || !known[id] || containsString(out, id) {
			continue
		}
		out = append(out, id)
	}
	return out
}

func amneziaProfileStrategy(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "round-robin", "roundrobin", "rr":
		return "round-robin"
	case "fallback", "failover":
		return "fallback"
	case "random", "rand":
		return "random"
	default:
		return "single"
	}
}

func amneziaIntegrationMode(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "mixed", "split", "hybrid":
		return "mixed"
	case "amnezia-first", "amnezia", "awg":
		return "amnezia-first"
	case "xray-only", "xray":
		return "xray-only"
	default:
		return "standby"
	}
}

func normalizeAmneziaProfileRegistry(reg amneziaProfileRegistry) amneziaProfileRegistry {
	replacements := map[string]string{}
	used := map[string]bool{}
	for idx := range reg.Profiles {
		oldID := strings.TrimSpace(reg.Profiles[idx].ID)
		if invalidAmneziaProfileID(oldID) || used[oldID] {
			nextID := stableAmneziaProfileID(reg.Profiles[idx].Name)
			for suffix := 2; used[nextID]; suffix++ {
				nextID = fmt.Sprintf("%s-%d", stableAmneziaProfileID(reg.Profiles[idx].Name), suffix)
			}
			reg.Profiles[idx].ID = nextID
			if oldID != "" {
				replacements[oldID] = nextID
			}
		}
		if invalidAmneziaProfileFile(reg.Profiles[idx].File) {
			reg.Profiles[idx].File = reg.Profiles[idx].ID + ".conf"
		}
		used[reg.Profiles[idx].ID] = true
	}
	if next, ok := replacements[reg.ActiveID]; ok {
		reg.ActiveID = next
	}
	for idx, id := range reg.SelectedIDs {
		if next, ok := replacements[id]; ok {
			reg.SelectedIDs[idx] = next
		}
	}
	if invalidAmneziaProfileID(reg.ActiveID) {
		reg.ActiveID = ""
	}
	reg.SelectedIDs = amneziaCleanIDList(reg.SelectedIDs)
	reg.Strategy = amneziaProfileStrategy(reg.Strategy)
	reg.Mode = amneziaIntegrationMode(reg.Mode)
	reg.PolicyRules = normalizeAmneziaPolicyRules(reg.PolicyRules)
	return reg
}

func invalidAmneziaProfileID(id string) bool {
	id = strings.TrimSpace(id)
	return id == "" || id == "<nil>" || !amneziaProfileIDPattern.MatchString(id)
}

func invalidAmneziaProfileFile(name string) bool {
	name = strings.TrimSpace(name)
	return name == "" ||
		name == "<nil>" ||
		strings.Contains(name, "<nil>") ||
		strings.ContainsAny(name, `/\`) ||
		strings.Contains(name, "..") ||
		filepath.Base(name) != name ||
		!strings.HasSuffix(strings.ToLower(name), ".conf")
}

func stableAmneziaProfileID(name string) string {
	return slugID(name, "amneziawg")
}

func amneziaCleanIDList(values []string) []string {
	out := []string{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if invalidAmneziaProfileID(value) || containsString(out, value) {
			continue
		}
		out = append(out, value)
	}
	return out
}

func amneziaAppendUnique(values []string, id string) []string {
	id = strings.TrimSpace(id)
	if invalidAmneziaProfileID(id) || containsString(values, id) {
		return values
	}
	return append(values, id)
}

func amneziaRemoveID(values []string, id string) []string {
	out := values[:0]
	for _, value := range values {
		if value != id {
			out = append(out, value)
		}
	}
	return out
}

func amneziaPolicyRulesFromPayload(value any, existing []amneziaPolicyRule) []amneziaPolicyRule {
	created := map[string]string{}
	for _, rule := range existing {
		if rule.ID != "" && rule.CreatedAt != "" {
			created[rule.ID] = rule.CreatedAt
		}
	}
	rawRules, ok := value.([]any)
	if !ok {
		return []amneziaPolicyRule{}
	}
	now := time.Now().Format(time.RFC3339)
	out := []amneziaPolicyRule{}
	for _, raw := range rawRules {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		id := strings.TrimSpace(fmt.Sprint(item["id"]))
		name := strings.TrimSpace(cleanPayloadString(item, "name"))
		if id == "" || invalidAmneziaProfileID(id) {
			id = slugID(firstNonEmpty(name, fmt.Sprint(item["domain"]), fmt.Sprint(item["ip"]), fmt.Sprint(item["source"])), "awg-rule")
		}
		rule := amneziaPolicyRule{
			ID:        id,
			Name:      name,
			Type:      firstNonEmpty(strings.TrimSpace(cleanPayloadString(item, "type")), "field"),
			Domain:    stringList(item["domain"]),
			IP:        stringList(item["ip"]),
			Source:    stringList(item["source"]),
			Inbound:   stringList(item["inboundTag"]),
			Port:      strings.TrimSpace(cleanPayloadString(item, "port")),
			Network:   strings.TrimSpace(cleanPayloadString(item, "network")),
			Target:    amneziaPolicyTarget(cleanPayloadString(item, "target")),
			ProfileID: strings.TrimSpace(cleanPayloadString(item, "profileId")),
			Profile:   strings.TrimSpace(cleanPayloadString(item, "profile")),
			CreatedAt: firstNonEmpty(created[id], strings.TrimSpace(cleanPayloadString(item, "createdAt")), now),
			UpdatedAt: now,
		}
		if clean := strings.TrimSpace(cleanPayloadString(item, "updatedAt")); clean != "" {
			rule.UpdatedAt = clean
		}
		if amneziaPolicyRuleHasCondition(rule) {
			out = append(out, rule)
		}
	}
	return out
}

func normalizeAmneziaPolicyRules(rules []amneziaPolicyRule) []amneziaPolicyRule {
	out := []amneziaPolicyRule{}
	used := map[string]bool{}
	for _, rule := range rules {
		rule.ID = strings.TrimSpace(rule.ID)
		if invalidAmneziaProfileID(rule.ID) || used[rule.ID] {
			rule.ID = slugID(firstNonEmpty(rule.Name, strings.Join(rule.Domain, "-"), strings.Join(rule.IP, "-"), strings.Join(rule.Source, "-")), "awg-rule")
			for suffix := 2; used[rule.ID]; suffix++ {
				rule.ID = fmt.Sprintf("%s-%d", slugID(firstNonEmpty(rule.Name, "awg-rule"), "awg-rule"), suffix)
			}
		}
		rule.Type = firstNonEmpty(strings.TrimSpace(rule.Type), "field")
		rule.Target = amneziaPolicyTarget(rule.Target)
		rule.ProfileID = strings.TrimSpace(rule.ProfileID)
		rule.Profile = strings.TrimSpace(rule.Profile)
		rule.Domain = amneziaCleanValueList(rule.Domain)
		rule.IP = amneziaCleanValueList(rule.IP)
		rule.Source = amneziaCleanValueList(rule.Source)
		rule.Inbound = amneziaCleanValueList(rule.Inbound)
		rule.Port = strings.TrimSpace(rule.Port)
		rule.Network = strings.TrimSpace(rule.Network)
		if !amneziaPolicyRuleHasCondition(rule) {
			continue
		}
		used[rule.ID] = true
		out = append(out, rule)
	}
	return out
}

func amneziaCleanValueList(values []string) []string {
	out := []string{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || containsString(out, value) {
			continue
		}
		out = append(out, value)
	}
	return out
}

func amneziaPolicyTarget(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "direct", "amnezia-direct", "bypass-xray", "awg-direct":
		return "bypass-xray"
	default:
		return "bypass-xray"
	}
}

func amneziaPolicyRuleHasCondition(rule amneziaPolicyRule) bool {
	return len(rule.Domain) > 0 ||
		len(rule.IP) > 0 ||
		len(rule.Source) > 0 ||
		len(rule.Inbound) > 0 ||
		rule.Port != "" ||
		rule.Network != ""
}

func (s *serverState) amneziaPolicyStatus() map[string]any {
	rules := normalizeAmneziaPolicyRules(s.loadAmneziaProfileRegistry().PolicyRules)
	targets := amneziaPolicyIPv4Targets(rules)
	domains := amneziaPolicyConcreteDomains(rules)
	firewallStatus := s.cachedFirewallStatus()
	appliedTargets := amneziaCleanValueList(stringList(firewallStatus["amneziaPolicyIps"]))
	appliedDomains := amneziaCleanValueList(stringList(firewallStatus["amneziaPolicyDomains"]))
	nftsetStatus, _ := firewallStatus["amneziaPolicyNftset"].(map[string]any)
	result := map[string]any{
		"rules":                  len(rules),
		"ipTargets":              targets,
		"ipTargetCount":          len(targets),
		"domainTargets":          amneziaPolicyDomainTargetCount(rules),
		"domainNftsetTargets":    domains,
		"domainNftsetCount":      len(domains),
		"unsupportedDomainCount": amneziaPolicyUnsupportedDomainCount(rules),
		"sourceTargets":          amneziaPolicySourceTargetCount(rules),
		"appliedTargets":         appliedTargets,
		"appliedDomains":         appliedDomains,
		"appliedCount":           len(appliedTargets),
		"appliedDomainCount":     len(appliedDomains),
		"domainNftset":           nftsetStatus,
		"mark":                   firstNonEmpty(strings.TrimSpace(fmt.Sprint(firewallStatus["amneziaPolicyMark"])), amneziaFwMark),
		"firewallActive":         firewallStatus["active"] == true,
		"persistent":             firewallStatus["persistent"] == true && (len(appliedTargets) > 0 || len(appliedDomains) > 0),
		"active":                 firewallStatus["active"] == true && (len(appliedTargets) > 0 || len(appliedDomains) > 0),
		"routeTable":             amneziaRouteTable,
		"nftSet":                 "amnezia4",
		"warnings":               []string{},
	}
	warnings := []string{}
	if len(rules) > 0 && len(targets) == 0 && len(domains) == 0 {
		warnings = append(warnings, "Stored AWG policy has no concrete IPv4/CIDR/domain targets yet.")
	}
	if len(domains) > 0 {
		warnings = append(warnings, "Domain AWG policy uses dnsmasq nftset: entries appear after LAN clients resolve those domains.")
	}
	if unsupported := amneziaPolicyUnsupportedDomainCount(rules); unsupported > 0 {
		warnings = append(warnings, fmt.Sprintf("%d domain rules use geosite/regexp/ext or unsupported format and cannot be put into dnsmasq nftset yet.", unsupported))
	}
	if firewallStatus["active"] != true && firewallStatus["persistent"] != true {
		warnings = append(warnings, "RuOpenRay interception is not active, so LAN policy bypass is not installed.")
	}
	result["warnings"] = warnings
	return result
}

func amneziaPolicyIPv4Targets(rules []amneziaPolicyRule) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, rule := range normalizeAmneziaPolicyRules(rules) {
		for _, item := range rule.IP {
			clean, ok := amneziaNormalizeIPv4Target(item)
			if ok && !seen[clean] {
				seen[clean] = true
				out = append(out, clean)
			}
		}
	}
	return out
}

func amneziaNormalizeIPv4Target(value string) (string, bool) {
	clean := strings.TrimSpace(value)
	if clean == "" {
		return "", false
	}
	if ip := net.ParseIP(clean); ip != nil {
		if ip.To4() == nil {
			return "", false
		}
		return ip.String(), true
	}
	ip, network, err := net.ParseCIDR(clean)
	if err != nil || ip.To4() == nil {
		return "", false
	}
	return network.String(), true
}

func amneziaPolicyConcreteDomains(rules []amneziaPolicyRule) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, rule := range normalizeAmneziaPolicyRules(rules) {
		for _, item := range rule.Domain {
			clean, ok := normalizeNftsetDomain(item)
			if ok && !seen[clean] {
				seen[clean] = true
				out = append(out, clean)
			}
		}
	}
	return out
}

func amneziaPolicyUnsupportedDomainCount(rules []amneziaPolicyRule) int {
	total := 0
	for _, rule := range normalizeAmneziaPolicyRules(rules) {
		for _, item := range rule.Domain {
			if _, ok := normalizeNftsetDomain(item); !ok {
				total++
			}
		}
	}
	return total
}

func amneziaPolicyDomainTargetCount(rules []amneziaPolicyRule) int {
	total := 0
	for _, rule := range normalizeAmneziaPolicyRules(rules) {
		total += len(rule.Domain)
	}
	return total
}

func amneziaPolicySourceTargetCount(rules []amneziaPolicyRule) int {
	total := 0
	for _, rule := range normalizeAmneziaPolicyRules(rules) {
		total += len(rule.Source)
		total += len(rule.Inbound)
		if rule.Port != "" {
			total += 1
		}
		if rule.Network != "" {
			total += 1
		}
	}
	return total
}

func amneziaFirewallPayloadFromStatus(status map[string]any) map[string]any {
	payload := map[string]any{}
	keys := []string{
		"routerMode", "bypassMode", "deviceMode", "devices", "portMode", "ports",
		"blockQuic", "dnsIntercept", "transparentPort", "lanInterface", "ipv6Policy",
		"killSwitch", "killSwitchDeviceMode", "killSwitchDevices", "killSwitchDomainMode",
		"killSwitchIps", "killSwitchDomains", "directIps", "proxyIps", "routerBypassIps",
		"dnatReplyBypass", "serviceBypass", "directDomains", "proxyDomains", "amneziaPolicyDomains", "p2pUdpBypass", "killSwitchGeoip", "killSwitchGeosite", "killSwitchExt", "proxyGeosite", "proxyGeoip", "proxyExt", "directGeosite", "directGeoip", "directExt",
	}
	for _, key := range keys {
		if value, ok := status[key]; ok {
			payload[key] = value
		}
	}
	if strings.TrimSpace(fmt.Sprint(payload["routerMode"])) == "" || strings.TrimSpace(fmt.Sprint(payload["routerMode"])) == "<nil>" || payload["routerMode"] == "unknown" {
		payload["routerMode"] = "tproxy"
	}
	return payload
}

func amneziaStepsOK(steps []map[string]any) bool {
	for _, step := range steps {
		if step["ok"] != true {
			return false
		}
	}
	return true
}

func amneziaPolicyApplyMessage(ok bool, firewallResult map[string]any) string {
	if !ok {
		return "AmneziaWG policy не применена полностью."
	}
	if firewallResult["skipped"] == true {
		return "Route table AmneziaWG готова. RuOpenRay firewall не активен, поэтому LAN-bypass не установлен."
	}
	return "AmneziaWG policy применена: выбранные IP/CIDR и домены через dnsmasq nftset получают fwmark и обходят Xray в сторону AWG."
}

func amneziaPolicyRollbackMessage(ok bool) string {
	if ok {
		return "AmneziaWG policy снята из RuOpenRay firewall."
	}
	return "Не удалось полностью снять AmneziaWG policy."
}

func (s *serverState) amneziaPreflight(payload map[string]any) map[string]any {
	raw := trimmedPayloadString(payload, "config")
	if raw == "" {
		id := trimmedPayloadString(payload, "id")
		var ok bool
		raw, ok = s.loadAmneziaProfileConfig(id)
		if !ok {
			raw, _ = s.loadAmneziaProfileConfig("legacy")
		}
	}
	return map[string]any{"ok": true, "preflight": s.amneziaPreflightForConfig(raw)}
}

func (s *serverState) prepareAmnezia(payload map[string]any) map[string]any {
	preflight := s.amneziaPreflight(payload)
	return map[string]any{
		"ok":        true,
		"dryRun":    true,
		"preflight": preflight["preflight"],
		"message":   "Подготовка выполнена в режиме предварительной проверки. Интерфейсы, маршруты и firewall не изменялись.",
	}
}

func (s *serverState) prepareAmneziaUserspace(payload map[string]any) map[string]any {
	if runtime.GOOS == "windows" {
		return map[string]any{"ok": false, "error": "Userspace backend готовится только на роутере."}
	}
	target := s.amneziaUserspaceInstallPath()
	sourceURL := trimmedPayloadString(payload, "url")
	expectedSHA256, checksumOK := normalizeAmneziaSHA256(trimmedPayloadString(payload, "sha256"))
	plan := []string{
		"Создать каталог " + filepath.Dir(target) + ".",
		"Скачать amneziawg-go по указанному URL.",
		"Проверить размер файла и записать его как " + target + ".",
		"Поставить права 755 и обновить диагностику backend.",
		"Не запускать туннель и не менять маршруты/firewall.",
	}
	if sourceURL == "" {
		return map[string]any{
			"ok":      true,
			"dryRun":  true,
			"target":  target,
			"plan":    plan,
			"status":  s.amneziaUserspaceStatus(),
			"message": "URL не указан: показан только план подготовки userspace backend.",
		}
	}
	if _, err := validateExternalURL(sourceURL, true); err != nil {
		return map[string]any{"ok": false, "error": "Для бинарника amneziawg-go разрешен только внешний HTTPS URL: " + err.Error()}
	}
	if !checksumOK {
		return map[string]any{"ok": false, "error": "Укажите ожидаемый SHA-256 бинарника (64 шестнадцатеричных символа)."}
	}
	downloadURL := s.mirrorURL(sourceURL)
	if _, err := validateExternalURL(downloadURL, true); err != nil {
		return map[string]any{"ok": false, "error": err.Error(), "url": downloadURL}
	}
	client, cleanup := newSafeExternalHTTPClient(90*time.Second, true, nil)
	defer cleanup()
	resp, err := client.Get(downloadURL)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error(), "url": downloadURL}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return map[string]any{"ok": false, "error": fmt.Sprintf("download HTTP %d", resp.StatusCode), "url": downloadURL}
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	tmpFile, err := os.CreateTemp(filepath.Dir(target), ".amneziawg-go-*.tmp")
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	tmp := tmpFile.Name()
	keepTmp := false
	defer func() {
		if !keepTmp {
			_ = os.Remove(tmp)
		}
	}()
	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(tmpFile, hasher), io.LimitReader(resp.Body, amneziaUserspaceMax+1))
	syncErr := tmpFile.Sync()
	closeErr := tmpFile.Close()
	if copyErr != nil {
		return map[string]any{"ok": false, "error": copyErr.Error(), "url": downloadURL}
	}
	if syncErr != nil {
		return map[string]any{"ok": false, "error": syncErr.Error(), "url": downloadURL}
	}
	if closeErr != nil {
		return map[string]any{"ok": false, "error": closeErr.Error(), "url": downloadURL}
	}
	if written > amneziaUserspaceMax {
		return map[string]any{"ok": false, "error": "Файл слишком большой для amneziawg-go.", "url": downloadURL}
	}
	if written < amneziaUserspaceMin {
		return map[string]any{"ok": false, "error": "Файл слишком маленький, похоже на HTML/ошибку загрузки.", "url": downloadURL, "size": written}
	}
	actualSHA256 := hex.EncodeToString(hasher.Sum(nil))
	if actualSHA256 != expectedSHA256 {
		return map[string]any{
			"ok":             false,
			"error":          "SHA-256 загруженного amneziawg-go не совпадает с ожидаемым.",
			"url":            downloadURL,
			"expectedSHA256": expectedSHA256,
			"actualSHA256":   actualSHA256,
			"size":           written,
		}
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	if err := renameDurable(tmp, target); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	keepTmp = true
	s.clearAmneziaCache()
	return map[string]any{
		"ok":      true,
		"target":  target,
		"url":     downloadURL,
		"sha256":  actualSHA256,
		"size":    written,
		"status":  s.amneziaStatus(),
		"message": fmt.Sprintf("amneziawg-go сохранен: %s.", byteCount(written)),
	}
}

func normalizeAmneziaSHA256(value string) (string, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	if len(value) != sha256.Size*2 {
		return "", false
	}
	if _, err := hex.DecodeString(value); err != nil {
		return "", false
	}
	return value, true
}

func (s *serverState) startAmnezia(payload map[string]any) map[string]any {
	if runtime.GOOS == "windows" {
		return map[string]any{"ok": false, "error": "AmneziaWG запускается только на роутере."}
	}
	raw := trimmedPayloadString(payload, "config")
	if raw == "" {
		var ok bool
		id := trimmedPayloadString(payload, "id")
		raw, ok = s.loadAmneziaProfileConfig(id)
		if !ok {
			raw, ok = s.loadAmneziaProfileConfig("legacy")
		}
		if !ok {
			return map[string]any{"ok": false, "error": "Активный профиль AmneziaWG не найден."}
		}
	}
	preflight := s.amneziaPreflightForConfig(raw)
	if preflight["ok"] != true {
		return map[string]any{"ok": false, "error": "Preflight AmneziaWG не пройден.", "preflight": preflight}
	}
	backend := trimmedPayloadString(payload, "backend")
	if backend == "" || backend == "auto" {
		backend = trimmedPayloadString(preflight, "backend")
	}
	if backend == "glinet-native" || backend == "glinet-wireguard" {
		return map[string]any{"ok": false, "error": "Запуск через GL.iNet native пока не применяется автоматически: сначала нужен отдельный безопасный адаптер UCI.", "preflight": preflight}
	}
	setconf, run, err := s.amneziaRuntimeConfig(raw)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error(), "preflight": preflight}
	}
	steps := []map[string]any{s.stopAmneziaRuntimeStep()}
	if backend == "userspace-amneziawg-go" {
		command, _ := amneziaUserspaceCommand(s.amneziaUserspaceInstallPath())
		if command == "" {
			return map[string]any{"ok": false, "error": "amneziawg-go не найден.", "preflight": preflight}
		}
		if info, err := os.Stat(s.amneziaRuntimePath("amneziawg-go.log")); err == nil && info.Size() >= 512<<10 {
			if err := rotateLogFile(s.amneziaRuntimePath("amneziawg-go.log"), 1, 512<<10); err != nil {
				return map[string]any{"ok": false, "error": err.Error()}
			}
		}
		steps = append(steps, runTimeout(6*time.Second, "sh", "-c", fmt.Sprintf(
			"(%s -f %s </dev/null >>%s 2>&1 & echo $! >%s); sleep 1",
			amneziaShellQuote(command),
			amneziaShellQuote(amneziaInterfaceName),
			amneziaShellQuote(s.amneziaRuntimePath("amneziawg-go.log")),
			amneziaShellQuote(s.amneziaRuntimePath("amneziawg-go.pid")),
		)))
	} else {
		steps = append(steps, runTimeout(6*time.Second, "sh", "-c", fmt.Sprintf(
			"ip link add dev %s type amneziawg 2>/dev/null || ip link add dev %s type wireguard",
			amneziaShellQuote(amneziaInterfaceName),
			amneziaShellQuote(amneziaInterfaceName),
		)))
	}
	steps = append(steps, runTimeout(6*time.Second, "awg", "setconf", amneziaInterfaceName, setconf))
	for _, address := range run.addresses {
		steps = append(steps, runTimeout(4*time.Second, "ip", "addr", "add", address, "dev", amneziaInterfaceName))
	}
	if run.mtu != "" {
		steps = append(steps, runTimeout(4*time.Second, "ip", "link", "set", "mtu", run.mtu, "dev", amneziaInterfaceName))
	}
	steps = append(steps, runTimeout(4*time.Second, "ip", "link", "set", "up", "dev", amneziaInterfaceName))
	steps = append(steps, runTimeout(4*time.Second, "ip", "route", "replace", "default", "dev", amneziaInterfaceName, "table", amneziaRouteTable))
	steps = append(steps, runTimeout(4*time.Second, "sh", "-c", amneziaPolicyRuleCleanupCommand()))
	steps = append(steps, runTimeout(4*time.Second, "ip", "rule", "add", "fwmark", amneziaFwMark, "table", amneziaRouteTable, "pref", amneziaRouteTable))
	ok := true
	for _, step := range steps {
		if step["ok"] != true {
			ok = false
		}
	}
	if !ok {
		steps = append(steps, s.stopAmneziaRuntimeStep())
	}
	s.clearAmneziaCache()
	time.Sleep(350 * time.Millisecond)
	return map[string]any{
		"ok":        ok,
		"backend":   backend,
		"interface": amneziaInterfaceName,
		"preflight": preflight,
		"steps":     steps,
		"stdout":    concatCommandOutput(steps...),
		"status":    s.amneziaStatus(),
		"message":   firstNonEmpty(amneziaStartMessage(ok), "AmneziaWG обработан."),
	}
}

func (s *serverState) stopAmnezia(payload map[string]any) map[string]any {
	if runtime.GOOS == "windows" {
		return map[string]any{"ok": false, "error": "AmneziaWG останавливается только на роутере."}
	}
	policyRollback := s.rollbackAmneziaPolicy(payload)
	if policyRollback["ok"] != true {
		return policyRollback
	}
	step := s.stopAmneziaRuntimeStep()
	s.clearAmneziaCache()
	time.Sleep(350 * time.Millisecond)
	return map[string]any{
		"ok":      step["ok"] == true && policyRollback["ok"] == true,
		"policy":  policyRollback,
		"steps":   []map[string]any{step},
		"stdout":  concatCommandOutput(step),
		"status":  s.amneziaStatus(),
		"message": "AmneziaWG-интерфейс RuOpenRay остановлен.",
	}
}

type amneziaRuntimeConfig struct {
	addresses []string
	mtu       string
	endpoint  string
}

func (s *serverState) amneziaRuntimeConfig(raw string) (string, amneziaRuntimeConfig, error) {
	parsed := parseAmneziaClientConfig(raw)
	if len(parsed.errors) > 0 {
		return "", amneziaRuntimeConfig{}, fmt.Errorf(strings.Join(parsed.errors, " "))
	}
	if err := os.MkdirAll(s.amneziaRuntimeDir(), 0o700); err != nil {
		return "", amneziaRuntimeConfig{}, err
	}
	setconf := buildAmneziaSetconf(parsed)
	if strings.TrimSpace(setconf) == "" {
		return "", amneziaRuntimeConfig{}, fmt.Errorf("не удалось собрать awg setconf")
	}
	setconfPath := s.amneziaRuntimePath("client.setconf")
	if err := writeFileAtomic(setconfPath, []byte(setconf), 0o600); err != nil {
		return "", amneziaRuntimeConfig{}, err
	}
	addresses := []string{}
	for _, rawAddr := range splitAmneziaCSV(trimmedPayloadString(parsed.iface, "address")) {
		if strings.Contains(rawAddr, "/") {
			if _, _, err := net.ParseCIDR(rawAddr); err != nil {
				return "", amneziaRuntimeConfig{}, fmt.Errorf("некорректный Address в конфиге AmneziaWG: %q", rawAddr)
			}
		} else if net.ParseIP(rawAddr) == nil {
			return "", amneziaRuntimeConfig{}, fmt.Errorf("некорректный Address в конфиге AmneziaWG: %q", rawAddr)
		}
		addresses = append(addresses, rawAddr)
	}
	mtu := "1280"
	if rawMTU := trimmedPayloadString(parsed.iface, "mtu"); rawMTU != "" {
		parsedMTU, err := strconv.Atoi(rawMTU)
		if err != nil || parsedMTU < 576 || parsedMTU > 9000 {
			return "", amneziaRuntimeConfig{}, fmt.Errorf("некорректный MTU в конфиге AmneziaWG: %q", rawMTU)
		}
		mtu = strconv.Itoa(parsedMTU)
	}
	run := amneziaRuntimeConfig{
		addresses: addresses,
		mtu:       mtu,
		endpoint:  trimmedPayloadString(parsed.peer, "endpoint"),
	}
	return setconfPath, run, nil
}

func buildAmneziaSetconf(parsed parsedAmneziaClientConfig) string {
	var b strings.Builder
	writeSection := func(name string, values map[string]string, omit map[string]bool) {
		if len(values) == 0 {
			return
		}
		keys := sortedAmneziaConfigKeys(values)
		if len(keys) == 0 {
			return
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("[")
		b.WriteString(name)
		b.WriteString("]\n")
		for _, key := range keys {
			if omit[strings.ToLower(key)] {
				continue
			}
			value := strings.TrimSpace(values[key])
			if value == "" {
				continue
			}
			b.WriteString(key)
			b.WriteString(" = ")
			b.WriteString(value)
			b.WriteString("\n")
		}
	}
	writeSection("Interface", parsed.rawOptions["interface"], map[string]bool{
		"address": true, "dns": true, "mtu": true, "table": true, "saveconfig": true,
		"preup": true, "postup": true, "predown": true, "postdown": true,
	})
	writeSection("Peer", parsed.rawOptions["peer"], map[string]bool{})
	return b.String()
}

func sortedAmneziaConfigKeys(values map[string]string) []string {
	priority := map[string]int{
		"privatekey":          1,
		"listenport":          2,
		"fwmark":              3,
		"publickey":           1,
		"presharedkey":        2,
		"allowedips":          3,
		"endpoint":            4,
		"persistentkeepalive": 5,
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.SliceStable(keys, func(i, j int) bool {
		li := strings.ToLower(keys[i])
		lj := strings.ToLower(keys[j])
		pi := priority[li]
		pj := priority[lj]
		if pi != pj {
			if pi == 0 {
				pi = 1000
			}
			if pj == 0 {
				pj = 1000
			}
			return pi < pj
		}
		return li < lj
	})
	return keys
}

func splitAmneziaCSV(value string) []string {
	out := []string{}
	for _, item := range strings.Split(value, ",") {
		item = strings.TrimSpace(item)
		if item != "" && item != "<nil>" {
			out = append(out, item)
		}
	}
	return out
}

func (s *serverState) stopAmneziaRuntimeStep() map[string]any {
	if runtime.GOOS == "windows" {
		return map[string]any{"ok": false, "message": "not supported on windows"}
	}
	script := strings.Join([]string{
		fmt.Sprintf("pidfile=%s", amneziaShellQuote(s.amneziaRuntimePath("amneziawg-go.pid"))),
		fmt.Sprintf(`if [ -s "$pidfile" ]; then
 pid=$(cat "$pidfile")
 case "$pid" in ''|*[!0-9]*|0|1) ;; *)
  if [ -r "/proc/$pid/cmdline" ] && [ "$(tr '\000' '\n' < "/proc/$pid/cmdline" | sed -n '1{s|.*/||;p;}')" = amneziawg-go ] && [ "$(tr '\000' ' ' < "/proc/$pid/cmdline" | cut -d' ' -f2-)" = "-f %s " ]; then kill "$pid" 2>/dev/null || true; fi ;;
 esac
 rm -f "$pidfile"
fi`, amneziaInterfaceName),
		amneziaPolicyRuleCleanupCommand(),
		fmt.Sprintf("ip route flush table %s 2>/dev/null || true", amneziaRouteTable),
		fmt.Sprintf("ip link del dev %s 2>/dev/null || true", amneziaShellQuote(amneziaInterfaceName)),
	}, "; ")
	return runTimeout(8*time.Second, "sh", "-c", script)
}

func (s *serverState) amneziaControlStatus() map[string]any {
	status := map[string]any{
		"interface":  amneziaInterfaceName,
		"table":      amneziaRouteTable,
		"mark":       amneziaFwMark,
		"runtimeDir": s.amneziaRuntimeDir(),
		"managed":    false,
		"pidFile":    s.amneziaRuntimePath("amneziawg-go.pid"),
	}
	if runtime.GOOS == "windows" {
		return status
	}
	link := runTimeout(2*time.Second, "ip", "link", "show", "dev", amneziaInterfaceName)
	status["managed"] = link["ok"] == true
	if fileExists(s.amneziaRuntimePath("amneziawg-go.pid")) {
		status["userspacePidFile"] = true
	}
	return status
}

func (s *serverState) clearAmneziaCache() {
	s.amneziaStatusCache.invalidate()
}

func amneziaStartMessage(ok bool) string {
	if ok {
		return "AmneziaWG-интерфейс RuOpenRay поднят. Трафик пойдет туда только после правил с fwmark."
	}
	return "AmneziaWG не поднялся, выполнен откат runtime-интерфейса RuOpenRay."
}

func amneziaShellQuote(value string) string {
	if value == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func (s *serverState) amneziaPreflightForConfig(raw string) map[string]any {
	parsed := parseAmneziaClientConfig(raw)
	commands := amneziaCommandStatus()
	kernel := amneziaKernelStatus()
	glinet := amneziaGLInetStatus()
	userspace := s.amneziaUserspaceStatus()
	routing := amneziaRoutingStatus(amneziaInterfacesStatus())
	kernelReady := boolMap(commands, "awg") && (boolMap(kernel, "loaded") || boolMap(kernel, "installed") || boolMap(kernel, "moduleFile"))
	glinetReady := boolMap(glinet, "supportsNativeAmnezia") && boolMap(glinet, "nativeWireGuard")
	userspaceReady := boolMap(userspace, "available") && boolMap(userspace, "tunDevice") && boolMap(userspace, "awgSetconf")
	backendReady := kernelReady || glinetReady || userspaceReady
	keyWarnings := amneziaKeyWarnings(parsed)
	optionWarnings := amneziaAWGOptionWarnings(parsed)
	endpointHost, endpointPort := amneziaEndpointParts(fmt.Sprint(parsed.peer["endpoint"]))
	checks := []map[string]any{
		amneziaCheck("config", len(parsed.errors) == 0, "Клиентский конфиг", strings.Join(parsed.errors, " ")),
		amneziaCheck("backend", backendReady, "Backend запуска", amneziaBackendDetail(kernelReady, glinetReady, userspaceReady)),
		amneziaCheck("awg", boolMap(commands, "awg"), "Утилита awg", "Нужна для awg setconf и проверки интерфейса."),
		amneziaCheck("keys", len(keyWarnings) == 0, "Ключи WireGuard", strings.Join(keyWarnings, " ")),
		amneziaCheck("endpoint", endpointHost != "" && endpointPort != "", "Endpoint", "Укажите host:port. Маршрут к серверу определяется системной таблицей, отдельный маршрут через WAN не создаётся."),
		amneziaCheck("defaultRoute", !boolMap(routing, "defaultViaTunnel"), "Default route", "Туннель не должен забирать весь роутер без явного выбора."),
		amneziaCheck("mtuMss", true, "MTU и TCPMSS", "Планируем MTU 1280 и MSS clamp, чтобы снизить риск зависаний на некоторых провайдерах."),
	}
	warnings := append([]string{}, parsed.warnings...)
	warnings = append(warnings, optionWarnings...)
	if boolMap(glinet, "nativeWireGuard") && !boolMap(glinet, "supportsNativeAmnezia") {
		warnings = append(warnings, "Найден GL.iNet WireGuard-клиент, но прошивка не подтверждает native AmneziaWG 2.0. Безопаснее raw awg после установки kmod.")
	}
	ok := true
	for _, check := range checks {
		if check["ok"] != true {
			ok = false
		}
	}
	return map[string]any{
		"ok":      ok,
		"backend": amneziaRecommendedBackend(kernelReady, glinetReady, userspaceReady, glinet),
		"backends": map[string]any{
			"kernel":       kernelReady,
			"glinetNative": glinetReady,
			"userspace":    userspaceReady,
		},
		"userspace": userspace,
		"checks":    checks,
		"warnings":  warnings,
		"plan": []string{
			"Сохранить профиль AmneziaWG отдельно от Xray.",
			"Закрепить endpoint сервера через текущий WAN до включения policy routing.",
			"Поднять awg-интерфейс через kernel, GL.iNet native или amneziawg-go.",
			"Применить awg setconf, адрес интерфейса, MTU 1280 и TCPMSS clamp.",
			"Подготовить отдельный route table 5200 и fwmark 0x52000000 вне диапазона автоматических меток B4.",
			"Помечать только выбранные правила RuOpenRay, не меняя default route всего роутера.",
			"После health-check откатить интерфейс, маршруты и nft-метки, если туннель не отвечает.",
		},
	}
}

func amneziaCheck(id string, ok bool, label string, detail string) map[string]any {
	return map[string]any{"id": id, "ok": ok, "label": label, "detail": detail}
}

func amneziaBackendDetail(kernelReady, glinetReady, userspaceReady bool) string {
	ready := []string{}
	if kernelReady {
		ready = append(ready, "raw kmod-amneziawg")
	}
	if glinetReady {
		ready = append(ready, "GL.iNet native")
	}
	if userspaceReady {
		ready = append(ready, "amneziawg-go userspace")
	}
	if len(ready) > 0 {
		return "Готово: " + strings.Join(ready, ", ") + "."
	}
	return "Нужен хотя бы один путь: kmod-amneziawg, GL.iNet native AmneziaWG или amneziawg-go + /dev/net/tun + awg."
}

func amneziaRecommendedBackend(kernelReady, glinetReady, userspaceReady bool, glinet map[string]any) string {
	switch {
	case glinetReady:
		return "glinet-native"
	case kernelReady:
		return "raw-awg"
	case userspaceReady:
		return "userspace-amneziawg-go"
	}
	if backend := strings.TrimSpace(fmt.Sprint(glinet["recommendedBackend"])); backend != "" && backend != "<nil>" {
		return backend
	}
	return "not-ready"
}

func amneziaKeyWarnings(parsed parsedAmneziaClientConfig) []string {
	warnings := []string{}
	iface := parsed.rawOptions["interface"]
	peer := parsed.rawOptions["peer"]
	if key := firstMapValueCI(iface, "PrivateKey"); key != "" && !amneziaLooksLikeWGKey(key) {
		warnings = append(warnings, "PrivateKey не похож на base64-ключ WireGuard.")
	}
	if key := firstMapValueCI(peer, "PublicKey"); key != "" && !amneziaLooksLikeWGKey(key) {
		warnings = append(warnings, "PublicKey не похож на base64-ключ WireGuard.")
	}
	if key := firstMapValueCI(peer, "PresharedKey"); key != "" && !amneziaLooksLikeWGKey(key) {
		warnings = append(warnings, "PresharedKey не похож на base64-ключ WireGuard.")
	}
	return warnings
}

func amneziaLooksLikeWGKey(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	decoded, err := base64.StdEncoding.DecodeString(value)
	return err == nil && len(decoded) == 32
}

func amneziaAWGOptionWarnings(parsed parsedAmneziaClientConfig) []string {
	warnings := []string{}
	for _, section := range []string{"interface", "peer"} {
		for key, value := range parsed.rawOptions[section] {
			if !amneziaOptionLooksNumeric(key) {
				continue
			}
			if _, err := strconv.Atoi(strings.TrimSpace(value)); err != nil {
				warnings = append(warnings, fmt.Sprintf("%s=%s должен быть числом.", key, value))
			}
		}
	}
	return warnings
}

func amneziaOptionLooksNumeric(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	if lower == "jc" || lower == "jmin" || lower == "jmax" {
		return true
	}
	if len(lower) == 2 && lower[0] == 's' && lower[1] >= '0' && lower[1] <= '9' {
		return true
	}
	return false
}

func amneziaEndpointParts(endpoint string) (string, string) {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return "", ""
	}
	host, port, err := net.SplitHostPort(endpoint)
	if err == nil {
		return strings.Trim(host, "[]"), port
	}
	idx := strings.LastIndex(endpoint, ":")
	if idx <= 0 || idx >= len(endpoint)-1 {
		return strings.Trim(endpoint, "[]"), ""
	}
	return strings.Trim(endpoint[:idx], "[]"), endpoint[idx+1:]
}

func firstMapValueCI(values map[string]string, key string) string {
	if values == nil {
		return ""
	}
	for gotKey, value := range values {
		if strings.EqualFold(gotKey, key) {
			return value
		}
	}
	return ""
}

func amneziaProfileID(name string) string {
	base := slugID(name, "amneziawg")
	if base == "" {
		base = "amneziawg"
	}
	return fmt.Sprintf("%s-%d", base, time.Now().UnixNano())
}

type parsedAmneziaClientConfig struct {
	iface              map[string]any
	peer               map[string]any
	awgOptions         []string
	obfuscationOptions []string
	rawOptions         map[string]map[string]string
	summary            string
	warnings           []string
	errors             []string
}

func parseAmneziaClientConfig(raw string) parsedAmneziaClientConfig {
	sections := map[string]map[string]string{}
	rawSections := map[string]map[string]string{}
	current := ""
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.Contains(line, "]") {
			current = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(line, "["), "]")))
			if sections[current] == nil {
				sections[current] = map[string]string{}
			}
			if rawSections[current] == nil {
				rawSections[current] = map[string]string{}
			}
			continue
		}
		if current == "" || !strings.Contains(line, "=") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		rawKey := strings.TrimSpace(parts[0])
		key := strings.ToLower(rawKey)
		value := strings.TrimSpace(parts[1])
		if key != "" {
			sections[current][key] = value
			rawSections[current][rawKey] = value
		}
	}
	iface := sections["interface"]
	peer := sections["peer"]
	parsed := parsedAmneziaClientConfig{
		iface: map[string]any{
			"address":       iface["address"],
			"dns":           iface["dns"],
			"mtu":           iface["mtu"],
			"hasPrivateKey": iface["privatekey"] != "",
		},
		peer: map[string]any{
			"endpoint":        peer["endpoint"],
			"allowedIPs":      peer["allowedips"],
			"persistentKeep":  peer["persistentkeepalive"],
			"hasPublicKey":    peer["publickey"] != "",
			"hasPresharedKey": peer["presharedkey"] != "",
		},
		rawOptions: map[string]map[string]string{
			"interface": rawSections["interface"],
			"peer":      rawSections["peer"],
		},
	}
	if len(iface) == 0 {
		parsed.errors = append(parsed.errors, "Нет секции [Interface].")
	}
	if len(peer) == 0 {
		parsed.errors = append(parsed.errors, "Нет секции [Peer].")
	}
	if iface["privatekey"] == "" {
		parsed.errors = append(parsed.errors, "В [Interface] нет PrivateKey.")
	}
	if iface["address"] == "" {
		parsed.errors = append(parsed.errors, "В [Interface] нет Address.")
	}
	if peer["publickey"] == "" {
		parsed.errors = append(parsed.errors, "В [Peer] нет PublicKey.")
	}
	if peer["endpoint"] == "" {
		parsed.errors = append(parsed.errors, "В [Peer] нет Endpoint.")
	}
	awgOptions := amneziaObfuscationKeys(rawSections)
	parsed.obfuscationOptions = awgOptions
	parsed.awgOptions = awgOptions
	if len(parsed.awgOptions) == 0 {
		parsed.warnings = append(parsed.warnings, "AWG-параметры обфускации не найдены. Возможно, это обычный WireGuard-конфиг.")
	}
	if len(parsed.awgOptions) > 0 && !amneziaHasCoreAWGJunkOptions(parsed.awgOptions) {
		parsed.warnings = append(parsed.warnings, "Найдены нестандартные параметры, но нет Jc/Jmin/Jmax. Проверьте, что это полный AmneziaWG 2.0 конфиг.")
	}
	if amneziaHasSpacingSensitiveOptions(parsed.awgOptions) {
		for _, section := range rawSections {
			for key, value := range section {
				if strings.HasPrefix(strings.ToLower(key), "h") && strings.Contains(value, " - ") {
					parsed.warnings = append(parsed.warnings, "В H-параметрах есть пробелы вокруг дефиса. Некоторые клиенты AmneziaWG ожидают формат без пробелов.")
					break
				}
			}
		}
	}
	endpoint := peer["endpoint"]
	address := iface["address"]
	switch {
	case endpoint != "" && address != "":
		parsed.summary = fmt.Sprintf("%s → %s", address, endpoint)
	case endpoint != "":
		parsed.summary = endpoint
	case address != "":
		parsed.summary = address
	default:
		parsed.summary = "конфиг сохранен"
	}
	return parsed
}

func amneziaObfuscationKeys(sections map[string]map[string]string) []string {
	known := map[string]bool{
		"address":             true,
		"allowedips":          true,
		"dns":                 true,
		"endpoint":            true,
		"listenport":          true,
		"mtu":                 true,
		"persistentkeepalive": true,
		"postdown":            true,
		"postup":              true,
		"predown":             true,
		"presharedkey":        true,
		"preup":               true,
		"privatekey":          true,
		"publickey":           true,
		"table":               true,
	}
	seen := map[string]bool{}
	out := []string{}
	for _, sectionName := range []string{"interface", "peer"} {
		for key := range sections[sectionName] {
			lower := strings.ToLower(strings.TrimSpace(key))
			if lower == "" || known[lower] || seen[lower] {
				continue
			}
			seen[lower] = true
			out = append(out, key)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return strings.ToLower(out[i]) < strings.ToLower(out[j])
	})
	return out
}

func amneziaHasCoreAWGJunkOptions(keys []string) bool {
	need := map[string]bool{"jc": false, "jmin": false, "jmax": false}
	for _, key := range keys {
		lower := strings.ToLower(key)
		if _, ok := need[lower]; ok {
			need[lower] = true
		}
	}
	return need["jc"] && need["jmin"] && need["jmax"]
}

func amneziaHasSpacingSensitiveOptions(keys []string) bool {
	for _, key := range keys {
		lower := strings.ToLower(key)
		if strings.HasPrefix(lower, "h") || strings.HasPrefix(lower, "s") || strings.HasPrefix(lower, "i") {
			return true
		}
	}
	return false
}

func fileModTimeRFC3339(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return info.ModTime().Format(time.RFC3339)
}

func amneziaInterfacesStatus() []map[string]any {
	out := []map[string]any{}
	if commandExists("ip") {
		link := runTimeout(3*time.Second, "ip", "-o", "link", "show")
		for _, item := range parseIPLinkInterfaces(fmt.Sprint(link["stdout"])) {
			if !amneziaInterfaceNameLooksRelevant(item["name"].(string)) {
				continue
			}
			out = append(out, amneziaInterfaceDetails(item["name"].(string), item))
		}
	}
	if len(out) == 0 {
		for _, iface := range amneziaNetInterfaces() {
			out = append(out, iface)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return fmt.Sprint(out[i]["name"]) < fmt.Sprint(out[j]["name"])
	})
	return out
}

func amneziaInterfaceDetails(name string, link map[string]any) map[string]any {
	item := map[string]any{
		"name":    name,
		"running": boolMap(link, "up"),
		"state":   fmt.Sprint(link["state"]),
		"kind":    amneziaInterfaceKind(name),
	}
	if commandExists("ip") {
		addr := runTimeout(3*time.Second, "ip", "-o", "addr", "show", "dev", name)
		item["addresses"] = parseIPAddrAddresses(fmt.Sprint(addr["stdout"]))
		route := runTimeout(3*time.Second, "ip", "route", "show", "dev", name)
		item["routes"] = firstLines(fmt.Sprint(route["stdout"]), 6)
		stats := runTimeout(3*time.Second, "ip", "-s", "link", "show", "dev", name)
		item["stats"] = parseIPLinkStats(fmt.Sprint(stats["stdout"]))
	}
	return item
}

func parseIPLinkStats(text string) map[string]any {
	result := map[string]any{}
	lines := strings.Split(text, "\n")
	for idx, raw := range lines {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "RX:") && idx+1 < len(lines) {
			values := strings.Fields(strings.TrimSpace(lines[idx+1]))
			if len(values) >= 4 {
				result["rxBytes"] = parseInt64Default(values[0], 0)
				result["rxPackets"] = parseInt64Default(values[1], 0)
				result["rxErrors"] = parseInt64Default(values[2], 0)
				result["rxDropped"] = parseInt64Default(values[3], 0)
			}
		}
		if strings.HasPrefix(line, "TX:") && idx+1 < len(lines) {
			values := strings.Fields(strings.TrimSpace(lines[idx+1]))
			if len(values) >= 4 {
				result["txBytes"] = parseInt64Default(values[0], 0)
				result["txPackets"] = parseInt64Default(values[1], 0)
				result["txErrors"] = parseInt64Default(values[2], 0)
				result["txDropped"] = parseInt64Default(values[3], 0)
			}
		}
	}
	return result
}

func parseInt64Default(value string, fallback int64) int64 {
	parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil {
		return fallback
	}
	return parsed
}

func amneziaNetInterfaces() []map[string]any {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	out := []map[string]any{}
	for _, iface := range ifaces {
		if !amneziaInterfaceNameLooksRelevant(iface.Name) {
			continue
		}
		addresses := []string{}
		if addrs, err := iface.Addrs(); err == nil {
			for _, addr := range addrs {
				addresses = append(addresses, addr.String())
			}
		}
		out = append(out, map[string]any{
			"name":      iface.Name,
			"running":   iface.Flags&net.FlagUp != 0,
			"state":     iface.Flags.String(),
			"kind":      amneziaInterfaceKind(iface.Name),
			"addresses": addresses,
		})
	}
	return out
}

func amneziaServicesStatus() map[string]any {
	candidates := []string{
		"/etc/init.d/amneziawg",
		"/etc/init.d/awg",
		"/etc/init.d/wireguard",
		"/etc/init.d/wg-quick",
	}
	items := []map[string]any{}
	found := false
	running := false
	for _, path := range candidates {
		if !fileExists(path) {
			continue
		}
		status := runTimeout(3*time.Second, path, "status")
		text := concatCommandOutput(status)
		isRunning := amneziaServiceStatusTextRunning(text)
		items = append(items, map[string]any{
			"path":    path,
			"running": isRunning,
			"status":  status,
		})
		found = true
		running = running || isRunning
	}
	return map[string]any{"found": found, "running": running, "items": items}
}

func amneziaWGStatus() map[string]any {
	result := map[string]any{"available": false, "hasPeer": false, "interfaces": []string{}}
	command := ""
	switch {
	case commandExists("awg"):
		command = "awg"
	case commandExists("wg"):
		command = "wg"
	default:
		return result
	}
	show := runTimeout(4*time.Second, command, "show")
	text := strings.TrimSpace(fmt.Sprint(show["stdout"]))
	result["available"] = true
	result["command"] = command
	result["ok"] = show["ok"]
	result["interfaces"] = parseWGShowInterfaces(text)
	result["hasPeer"] = strings.Contains(text, "peer:")
	result["summary"] = firstLines(text, 18)
	if show["ok"] != true {
		result["stderr"] = concatCommandOutput(show)
	}
	return result
}

func amneziaRuntimeStatus(clientConfig map[string]any, interfaces []map[string]any, wg map[string]any, commands map[string]any) map[string]any {
	result := map[string]any{
		"protocol":              "AmneziaWG",
		"protocolVersion":       amneziaConfigProtocolVersion(clientConfig),
		"backend":               "",
		"backendVersion":        "",
		"backendReady":          false,
		"interface":             amneziaPrimaryInterface(interfaces),
		"interfaceRunning":      false,
		"peerCount":             0,
		"connected":             false,
		"latestHandshake":       "",
		"latestHandshakeAgoSec": -1,
		"rxBytes":               int64(0),
		"txBytes":               int64(0),
		"endpoint":              "",
		"endpointHost":          "",
		"endpointPort":          "",
		"endpointReachable":     false,
		"endpointLatencyMs":     -1,
		"errors":                []string{},
	}
	command := trimmedPayloadString(wg, "command")
	if command == "" && boolMap(commands, "awg") {
		command = "awg"
	} else if command == "" && boolMap(commands, "wg") {
		command = "wg"
	}
	result["backend"] = command
	result["backendReady"] = command != ""
	if command != "" {
		version := runTimeout(2*time.Second, command, "--version")
		versionText := firstLine(concatCommandOutput(version), "")
		result["backendVersion"] = versionText
		if version["ok"] != true && versionText != "" {
			result["errors"] = append(stringSlice(result["errors"]), versionText)
		}
	}
	for _, item := range interfaces {
		if fmt.Sprint(item["name"]) == result["interface"] {
			result["interfaceRunning"] = boolMap(item, "running")
			if stats, ok := item["stats"].(map[string]any); ok {
				result["rxBytes"] = numberAny(stats["rxBytes"])
				result["txBytes"] = numberAny(stats["txBytes"])
				result["rxPackets"] = numberAny(stats["rxPackets"])
				result["txPackets"] = numberAny(stats["txPackets"])
				result["rxErrors"] = numberAny(stats["rxErrors"])
				result["txErrors"] = numberAny(stats["txErrors"])
				result["rxDropped"] = numberAny(stats["rxDropped"])
				result["txDropped"] = numberAny(stats["txDropped"])
			}
			break
		}
	}
	if command != "" {
		show := runTimeout(4*time.Second, command, "show")
		parsed := parseWGShowRuntime(fmt.Sprint(show["stdout"]))
		for key, value := range parsed {
			result[key] = value
		}
		if show["ok"] != true {
			if text := strings.TrimSpace(concatCommandOutput(show)); text != "" {
				result["errors"] = append(stringSlice(result["errors"]), text)
			}
		}
	}
	if result["endpoint"] == "" {
		if peer, ok := clientConfig["peer"].(map[string]any); ok {
			result["endpoint"] = trimmedPayloadString(peer, "endpoint")
		}
	}
	host, port := amneziaEndpointParts(fmt.Sprint(result["endpoint"]))
	result["endpointHost"] = host
	result["endpointPort"] = port
	if host != "" {
		probe := amneziaEndpointPing(host)
		for key, value := range probe {
			result[key] = value
		}
	}
	result["connected"] = number(result["peerCount"], 0) > 0 && number(result["latestHandshakeAgoSec"], -1) >= 0
	return result
}

func amneziaConfigProtocolVersion(clientConfig map[string]any) string {
	options := stringSlice(clientConfig["obfuscationOptions"])
	if len(options) == 0 {
		options = stringSlice(clientConfig["awgOptions"])
	}
	if len(options) == 0 {
		return "WireGuard"
	}
	if amneziaHasAWG2Options(options) {
		return "AWG 2.0"
	}
	return "AWG 1.x"
}

func amneziaHasAWG2Options(options []string) bool {
	for _, option := range options {
		lower := strings.ToLower(strings.TrimSpace(option))
		if lower == "s3" || lower == "s4" || strings.HasPrefix(lower, "i") {
			return true
		}
	}
	return false
}

func parseWGShowRuntime(text string) map[string]any {
	result := map[string]any{
		"peerCount":             0,
		"latestHandshake":       "",
		"latestHandshakeAgoSec": -1,
	}
	peerCount := 0
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		lower := strings.ToLower(line)
		switch {
		case strings.HasPrefix(lower, "interface:"):
			result["interface"] = strings.TrimSpace(strings.TrimPrefix(line, "interface:"))
		case strings.HasPrefix(lower, "peer:"):
			peerCount += 1
		case strings.HasPrefix(lower, "endpoint:"):
			if _, seen := result["endpoint"]; !seen || strings.TrimSpace(fmt.Sprint(result["endpoint"])) == "" {
				result["endpoint"] = strings.TrimSpace(strings.TrimPrefix(line, "endpoint:"))
			}
		case strings.HasPrefix(lower, "latest handshake:"):
			value := strings.TrimSpace(strings.TrimPrefix(line, "latest handshake:"))
			result["latestHandshake"] = value
			result["latestHandshakeAgoSec"] = amneziaHandshakeAgeSeconds(value)
		case strings.HasPrefix(lower, "transfer:"):
			rx, tx := parseWGTransfer(strings.TrimSpace(strings.TrimPrefix(line, "transfer:")))
			result["rxBytes"] = rx
			result["txBytes"] = tx
		}
	}
	result["peerCount"] = peerCount
	return result
}

func amneziaHandshakeAgeSeconds(value string) int {
	lower := strings.ToLower(strings.TrimSpace(value))
	if lower == "" || lower == "never" {
		return -1
	}
	if lower == "now" {
		return 0
	}
	total := 0
	re := regexp.MustCompile(`(?i)(\d+)\s*(second|seconds|sec|secs|minute|minutes|min|mins|hour|hours|day|days)`)
	for _, match := range re.FindAllStringSubmatch(lower, -1) {
		n, _ := strconv.Atoi(match[1])
		switch match[2] {
		case "second", "seconds", "sec", "secs":
			total += n
		case "minute", "minutes", "min", "mins":
			total += n * 60
		case "hour", "hours":
			total += n * 3600
		case "day", "days":
			total += n * 86400
		}
	}
	if total == 0 {
		return -1
	}
	return total
}

func parseWGTransfer(value string) (int64, int64) {
	parts := strings.Split(value, ",")
	var rx, tx int64
	if len(parts) > 0 {
		rx = parseWGByteValue(strings.TrimSpace(strings.TrimSuffix(parts[0], "received")))
	}
	if len(parts) > 1 {
		tx = parseWGByteValue(strings.TrimSpace(strings.TrimSuffix(parts[1], "sent")))
	}
	return rx, tx
}

func parseWGByteValue(value string) int64 {
	fields := strings.Fields(strings.TrimSpace(value))
	if len(fields) == 0 {
		return 0
	}
	raw := strings.ReplaceAll(fields[0], ",", "")
	n, _ := strconv.ParseFloat(raw, 64)
	unit := ""
	if len(fields) > 1 {
		unit = strings.ToLower(fields[1])
	}
	multiplier := float64(1)
	switch unit {
	case "kib":
		multiplier = 1024
	case "mib":
		multiplier = 1024 * 1024
	case "gib":
		multiplier = 1024 * 1024 * 1024
	case "tib":
		multiplier = 1024 * 1024 * 1024 * 1024
	case "kb":
		multiplier = 1000
	case "mb":
		multiplier = 1000 * 1000
	case "gb":
		multiplier = 1000 * 1000 * 1000
	case "tb":
		multiplier = 1000 * 1000 * 1000 * 1000
	}
	return int64(n * multiplier)
}

func amneziaEndpointPing(host string) map[string]any {
	result := map[string]any{
		"endpointReachable": false,
		"endpointLatencyMs": -1,
	}
	host = strings.TrimSpace(host)
	if host == "" || strings.HasPrefix(host, "-") || (net.ParseIP(host) == nil && !amneziaPingHostPattern.MatchString(host)) {
		result["endpointError"] = "invalid endpoint host"
		return result
	}
	if !commandExists("ping") {
		result["endpointError"] = "ping not found"
		return result
	}
	ping := runTimeout(3*time.Second, "ping", "-c", "1", "-W", "2", host)
	text := concatCommandOutput(ping)
	result["endpointProbe"] = firstLines(text, 6)
	if ping["ok"] == true {
		result["endpointReachable"] = true
	}
	if latency := parsePingLatencyMs(text); latency >= 0 {
		result["endpointLatencyMs"] = latency
	}
	if ping["ok"] != true && text != "" {
		result["endpointError"] = text
	}
	return result
}

func parsePingLatencyMs(text string) int {
	re := regexp.MustCompile(`time[=<]([0-9]+(?:\.[0-9]+)?)\s*ms`)
	match := re.FindStringSubmatch(text)
	if len(match) < 2 {
		return -1
	}
	value, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		return -1
	}
	return int(value + 0.5)
}

func amneziaRoutingStatus(interfaces []map[string]any) map[string]any {
	result := map[string]any{
		"available":        commandExists("ip"),
		"ipRule":           false,
		"defaultViaTunnel": false,
		"table":            amneziaRouteTable,
		"mark":             amneziaFwMark,
	}
	if !commandExists("ip") {
		return result
	}
	names := amneziaInterfaceNames(interfaces)
	rules := runTimeout(3*time.Second, "ip", "rule", "show")
	rulesText := strings.ToLower(fmt.Sprint(rules["stdout"]))
	result["rules"] = firstLines(fmt.Sprint(rules["stdout"]), 12)
	result["ipRule"] = strings.Contains(rulesText, "lookup "+strings.ToLower(amneziaRouteTable)) ||
		strings.Contains(rulesText, strings.ToLower(amneziaRouteTableName)) ||
		strings.Contains(rulesText, strings.ToLower(amneziaFwMark))
	mainRoute := runTimeout(3*time.Second, "ip", "route", "show", "default")
	mainText := strings.TrimSpace(fmt.Sprint(mainRoute["stdout"]))
	result["defaultRoute"] = mainText
	for _, name := range names {
		if strings.Contains(mainText, " dev "+name) || strings.Contains(mainText, "dev "+name+" ") {
			result["defaultViaTunnel"] = true
			break
		}
	}
	tableRoute := runTimeout(3*time.Second, "ip", "route", "show", "table", amneziaRouteTable)
	plannedTableRoute := strings.TrimSpace(fmt.Sprint(tableRoute["stdout"]))
	if strings.EqualFold(plannedTableRoute, "Dump terminated") {
		plannedTableRoute = ""
	}
	result["plannedTableRoute"] = plannedTableRoute
	return result
}

func amneziaConfigStatus() map[string]any {
	candidates := []string{
		"/etc/config/amneziawg",
		"/etc/config/wireguard",
		"/etc/amnezia/amneziawg.conf",
		"/etc/amnezia/awg.conf",
		"/etc/wireguard/awg0.conf",
		"/etc/wireguard/wg0.conf",
	}
	paths := []string{}
	for _, path := range candidates {
		if fileExists(path) {
			paths = append(paths, path)
		}
	}
	return map[string]any{"found": len(paths) > 0, "paths": paths}
}

func amneziaCommandStatus() map[string]any {
	return map[string]any{
		"awg":     commandExists("awg"),
		"wg":      commandExists("wg"),
		"wgQuick": commandExists("wg-quick"),
		"ip":      commandExists("ip"),
		"nft":     commandExists("nft"),
	}
}

func (s *serverState) amneziaUserspaceStatus() map[string]any {
	command, commandSource := amneziaUserspaceCommand(s.amneziaUserspaceInstallPath())
	result := map[string]any{
		"available":      command != "",
		"command":        command,
		"commandSource":  commandSource,
		"installPath":    s.amneziaUserspaceInstallPath(),
		"tunDevice":      false,
		"tunModule":      false,
		"canCreateTun":   false,
		"awgSetconf":     commandExists("awg"),
		"recommendedMTU": "1280",
		"routeTable":     amneziaRouteTable,
		"mark":           amneziaFwMark,
		"rollback": []string{
			"Удалить ip rule/fwmark для таблицы AmneziaWG.",
			"Очистить route table 5200.",
			"Удалить awg-интерфейс или остановить amneziawg-go.",
			"Откатить временные nft-правила и MSS clamp.",
		},
	}
	if runtime.GOOS == "windows" {
		return result
	}
	if fileExists("/dev/net/tun") {
		result["tunDevice"] = true
	}
	if commandExists("modprobe") || commandExists("mknod") {
		result["canCreateTun"] = true
	}
	if mods, ok := loadedKernelModulesText(); ok {
		for _, line := range strings.Split(mods, "\n") {
			if strings.HasPrefix(line, "tun ") {
				result["tunModule"] = true
				result["tunLsmod"] = line
				break
			}
		}
	} else {
		loaded := runTimeout(3*time.Second, "sh", "-c", "lsmod 2>/dev/null | grep -E '^tun\\b' || true")
		if strings.TrimSpace(fmt.Sprint(loaded["stdout"])) != "" {
			result["tunModule"] = true
			result["tunLsmod"] = firstLines(fmt.Sprint(loaded["stdout"]), 3)
		}
	}
	if db, ok := installedPackagesDB(); ok {
		if ver, found := db["kmod-tun"]; found {
			result["tunModule"] = true
			result["tunPackage"] = strings.TrimSpace("kmod-tun - " + ver)
		}
	} else if commandExists("opkg") {
		pkg := runTimeout(3*time.Second, "sh", "-c", "opkg list-installed 2>/dev/null | grep -E '^kmod-tun ' || true")
		if text := strings.TrimSpace(fmt.Sprint(pkg["stdout"])); text != "" {
			result["tunModule"] = true
			result["tunPackage"] = text
		}
	}
	if command != "" {
		result["summary"] = "userspace backend найден"
	} else {
		result["summary"] = "amneziawg-go не найден"
	}
	return result
}

func amneziaUserspaceCommand(extraPaths ...string) (string, string) {
	if commandExists("amneziawg-go") {
		return "amneziawg-go", "PATH"
	}
	paths := append([]string{}, extraPaths...)
	paths = append(paths,
		"/usr/bin/amneziawg-go",
		"/usr/sbin/amneziawg-go",
		"/opt/bin/amneziawg-go",
		"/etc/ruopenray-ui/amneziawg-go",
		"/etc/ruopenray-ui/amneziawg/bin/amneziawg-go",
	)
	for _, path := range paths {
		if fileExists(path) {
			return path, "file"
		}
	}
	return "", ""
}

var (
	amneziaKernelCache integrationStatusCache
	amneziaGLInetCache integrationStatusCache
)

func amneziaKernelStatus() map[string]any {
	return amneziaKernelCache.get(5*time.Minute, func() map[string]any {
		result := map[string]any{
			"installed":  false,
			"loaded":     false,
			"moduleFile": false,
			"package":    "",
		}
		if db, ok := installedPackagesDB(); ok {
			if ver, found := db["kmod-amneziawg"]; found {
				result["installed"] = true
				result["package"] = strings.TrimSpace("kmod-amneziawg - " + ver)
			}
		} else if commandExists("opkg") {
			status := runTimeout(3*time.Second, "sh", "-c", "opkg list-installed 2>/dev/null | grep -E '^kmod-amneziawg ' || true")
			text := strings.TrimSpace(fmt.Sprint(status["stdout"]))
			if text != "" {
				result["installed"] = true
				result["package"] = text
			}
		}
		if mods, ok := loadedKernelModulesText(); ok {
			matched := []string{}
			for _, line := range strings.Split(mods, "\n") {
				lower := strings.ToLower(line)
				if strings.HasPrefix(lower, "amnezia") || strings.Contains(lower, "_amnezia") || strings.HasPrefix(lower, "awg") || strings.Contains(lower, "_awg") {
					matched = append(matched, line)
					if len(matched) >= 4 {
						break
					}
				}
			}
			if len(matched) > 0 {
				result["loaded"] = true
				result["lsmod"] = strings.Join(matched, "\n")
			}
		} else {
			loaded := runTimeout(3*time.Second, "sh", "-c", "lsmod 2>/dev/null | grep -Ei '(^|_)amnezia|(^|_)awg' || true")
			if strings.TrimSpace(fmt.Sprint(loaded["stdout"])) != "" {
				result["loaded"] = true
				result["lsmod"] = firstLines(fmt.Sprint(loaded["stdout"]), 4)
			}
		}
		module := runTimeout(3*time.Second, "sh", "-c", "find /lib/modules/$(uname -r) -iname '*amnezia*' -o -iname '*awg*' 2>/dev/null | head -5")
		if strings.TrimSpace(fmt.Sprint(module["stdout"])) != "" {
			result["moduleFile"] = true
			result["files"] = firstLines(fmt.Sprint(module["stdout"]), 5)
		}
		return result
	})
}

func amneziaGLInetStatus() map[string]any {
	return amneziaGLInetCache.get(5*time.Minute, func() map[string]any {
		result := map[string]any{
			"found":                  false,
			"version":                "",
			"supportsNativeAmnezia":  false,
			"nativeWireGuard":        false,
			"nativeAmneziaLikely":    false,
			"vpnClientService":       false,
			"recommendedBackend":     "raw-awg",
			"recommendedBackendNote": "RuOpenRay сохранит client.conf и будет готовить свой awg-интерфейс после установки совместимого kmod-amneziawg.",
			"warnings":               []string{},
		}
		version := firstReadableFileLine("/etc/glversion", "/etc/glinet_version", "/etc/glinet_release")
		if version != "" {
			result["found"] = true
			result["version"] = version
			result["supportsNativeAmnezia"] = versionAtLeast(version, 4, 9)
		}
		if fileExists("/etc/init.d/vpn-client") {
			result["found"] = true
			result["vpnClientService"] = true
			status := runTimeout(3*time.Second, "/etc/init.d/vpn-client", "status")
			result["vpnClientRunning"] = amneziaServiceStatusTextRunning(concatCommandOutput(status))
		}
		if result["found"] == true && commandExists("uci") {
			network := runTimeout(3*time.Second, "sh", "-c", "uci show network 2>/dev/null | grep -Ei 'wgclient|amnezia|gl_vpn_rules' || true")
			firewall := runTimeout(3*time.Second, "sh", "-c", "uci show firewall 2>/dev/null | grep -Ei 'wgclient|amnezia|gl_vpn_rules' || true")
			networkText := strings.TrimSpace(fmt.Sprint(network["stdout"]))
			firewallText := strings.TrimSpace(fmt.Sprint(firewall["stdout"]))
			if networkText != "" || firewallText != "" {
				result["found"] = true
			}
			result["network"] = firstLines(networkText, 20)
			result["firewall"] = firstLines(firewallText, 12)
			result["nativeWireGuard"] = strings.Contains(networkText, ".proto='wgclient'") || strings.Contains(networkText, `.proto="wgclient"`)
			result["disabled"] = strings.Contains(networkText, ".disabled='1'") || strings.Contains(networkText, `.disabled="1"`)
		}
		if db, ok := installedPackagesDB(); ok {
			matched := []string{}
			for pkg, ver := range db {
				lower := strings.ToLower(pkg)
				if strings.Contains(lower, "amneziawg") || strings.Contains(lower, "wireguard") ||
					(strings.HasPrefix(lower, "gl-sdk4-") && (strings.Contains(lower, "vpn") || strings.Contains(lower, "wireguard") || strings.Contains(lower, "amnezia"))) {
					matched = append(matched, strings.TrimSpace(pkg+" - "+ver))
					if strings.Contains(lower, "amnezia") {
						result["nativeAmneziaLikely"] = true
					}
					if len(matched) >= 30 {
						break
					}
				}
			}
			if len(matched) > 0 {
				sort.Strings(matched)
				result["packages"] = strings.Join(matched, "\n")
				result["found"] = true
			}
		} else if commandExists("opkg") {
			packages := runTimeout(3*time.Second, "sh", "-c", "opkg list-installed 2>/dev/null | grep -Ei 'gl-sdk4-(ui-)?(vpn|wireguard|amnezia)|amneziawg|wireguard' | head -30 || true")
			packageText := strings.TrimSpace(fmt.Sprint(packages["stdout"]))
			result["packages"] = firstLines(packageText, 30)
			if packageText != "" {
				result["found"] = true
			}
			if strings.Contains(strings.ToLower(packageText), "amnezia") {
				result["nativeAmneziaLikely"] = true
			}
		}
		if boolMap(result, "supportsNativeAmnezia") && boolMap(result, "nativeWireGuard") {
			result["recommendedBackend"] = "glinet-native"
			result["recommendedBackendNote"] = "На GL.iNet 4.9+ лучше использовать родной VPN-клиент как backend туннеля, а RuOpenRay пусть управляет только маршрутизацией выбранного трафика."
		} else if boolMap(result, "nativeWireGuard") {
			result["recommendedBackend"] = "glinet-wireguard"
			result["recommendedBackendNote"] = "Найден GL.iNet WireGuard-клиент. Для AmneziaWG 2.0 нативный режим обычно нужен на GL.iNet 4.9+, иначе безопаснее raw awg с совместимым kmod."
		}
		return result
	})
}

func amneziaWarnings(status map[string]any) []string {
	warnings := []string{}
	routing, _ := status["routing"].(map[string]any)
	if boolMap(routing, "defaultViaTunnel") {
		warnings = append(warnings, "AmneziaWG сейчас похож на глобальный default route. Для раздельной маршрутизации лучше отключить автозахват всего трафика и дать RuOpenRay управлять mark/ip rule.")
	}
	kernel, _ := status["kernel"].(map[string]any)
	commands, _ := status["commands"].(map[string]any)
	if boolMap(commands, "awg") && !boolMap(kernel, "installed") && !boolMap(kernel, "moduleFile") {
		warnings = append(warnings, "Утилита awg найдена, но kmod-amneziawg для текущего ядра не установлен. Конфиг можно сохранить, но туннель не поднимется до установки совместимого kernel module.")
	}
	if status["available"] == true && len(amneziaInterfaceNames(status["interfaces"])) == 0 {
		warnings = append(warnings, "Конфиги или команды AmneziaWG найдены, но активный awg/wg интерфейс не обнаружен.")
	}
	xrayInt, _ := status["xrayIntegration"].(map[string]any)
	if boolMap(xrayInt, "outAmneziaLegacyMark") {
		mark := int(numberAny(xrayInt["outAmneziaMark"]))
		warnings = append(warnings, fmt.Sprintf("Выход out-amnezia в активном конфиге Xray использует метку %d (0x%x), а таблица маршрутов AmneziaWG %s ждёт %s. Обновите out-amnezia и примените черновик.", mark, mark, amneziaRouteTable, amneziaFwMark))
	}
	return warnings
}

func parseIPLinkInterfaces(text string) []map[string]any {
	out := []map[string]any{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, ":", 3)
		if len(parts) < 2 {
			continue
		}
		name := strings.TrimSpace(parts[1])
		if at := strings.Index(name, "@"); at >= 0 {
			name = name[:at]
		}
		lower := strings.ToLower(line)
		state := ""
		if idx := strings.Index(lower, " state "); idx >= 0 {
			stateFields := strings.Fields(line[idx+7:])
			if len(stateFields) > 0 {
				state = stateFields[0]
			}
		}
		out = append(out, map[string]any{
			"name":  name,
			"up":    strings.Contains(line, "<") && strings.Contains(strings.SplitN(line, ">", 2)[0], "UP"),
			"state": state,
		})
	}
	return out
}

func parseIPAddrAddresses(text string) []string {
	out := []string{}
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		for i, field := range fields {
			if (field == "inet" || field == "inet6") && i+1 < len(fields) {
				out = append(out, fields[i+1])
			}
		}
	}
	return out
}

func parseWGShowInterfaces(text string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "interface:") {
			continue
		}
		name := strings.TrimSpace(strings.TrimPrefix(line, "interface:"))
		if name != "" && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

func amneziaInterfaceNames(value any) []string {
	items, _ := value.([]map[string]any)
	if items == nil {
		raw, _ := value.([]any)
		for _, item := range raw {
			if m, ok := item.(map[string]any); ok {
				items = append(items, m)
			}
		}
	}
	out := []string{}
	seen := map[string]bool{}
	for _, item := range items {
		name := strings.TrimSpace(fmt.Sprint(item["name"]))
		if name != "" && name != "<nil>" && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

func amneziaRunningInterfaceNames(value any) []string {
	items, _ := value.([]map[string]any)
	if items == nil {
		raw, _ := value.([]any)
		for _, item := range raw {
			if m, ok := item.(map[string]any); ok {
				items = append(items, m)
			}
		}
	}
	out := []string{}
	for _, item := range items {
		if boolMap(item, "running") {
			out = append(out, strings.TrimSpace(fmt.Sprint(item["name"])))
		}
	}
	return out
}

func amneziaPrimaryInterface(value any) string {
	names := amneziaRunningInterfaceNames(value)
	if len(names) == 0 {
		names = amneziaInterfaceNames(value)
	}
	if len(names) == 0 {
		return ""
	}
	return names[0]
}

func amneziaInterfaceNameLooksRelevant(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	return lower == amneziaInterfaceName ||
		strings.HasPrefix(lower, "awg") ||
		strings.Contains(lower, "awg") ||
		strings.HasPrefix(lower, "wg") ||
		strings.Contains(lower, "amnezia")
}

func amneziaInterfaceKind(name string) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == amneziaInterfaceName || strings.HasPrefix(lower, "awg") || strings.Contains(lower, "awg") || strings.Contains(lower, "amnezia") {
		return "AmneziaWG"
	}
	return "WireGuard"
}

func amneziaServiceStatusTextRunning(text string) bool {
	lower := strings.ToLower(text)
	if strings.Contains(lower, "inactive") || strings.Contains(lower, "stopped") || strings.Contains(lower, "not running") {
		return false
	}
	return strings.Contains(lower, "running") || strings.Contains(lower, "started") || strings.Contains(lower, " active")
}

func firstReadableFileLine(paths ...string) string {
	for _, path := range paths {
		body, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(body), "\n") {
			line = strings.TrimSpace(line)
			if line != "" {
				return line
			}
		}
	}
	return ""
}

func versionAtLeast(version string, major int, minor int) bool {
	parts := strings.SplitN(version, "-", 2)
	num := strings.Split(parts[0], ".")
	if len(num) < 2 {
		return false
	}
	gotMajor, err := strconv.Atoi(num[0])
	if err != nil {
		return false
	}
	gotMinor, err := strconv.Atoi(num[1])
	if err != nil {
		return false
	}
	if gotMajor != major {
		return gotMajor > major
	}
	return gotMinor >= minor
}

func firstLines(text string, limit int) []string {
	out := []string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		out = append(out, line)
		if len(out) >= limit {
			break
		}
	}
	return out
}

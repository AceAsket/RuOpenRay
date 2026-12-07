package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
)

var xrayCoreReleasesCache = struct {
	sync.Mutex
	loadedAt time.Time
	items    []map[string]any
}{
	items: []map[string]any{},
}

func xrayCoreReleases() ([]map[string]any, error) {
	xrayCoreReleasesCache.Lock()
	if len(xrayCoreReleasesCache.items) > 0 && time.Since(xrayCoreReleasesCache.loadedAt) < 10*time.Minute {
		cached := append([]map[string]any(nil), xrayCoreReleasesCache.items...)
		xrayCoreReleasesCache.Unlock()
		return cached, nil
	}
	xrayCoreReleasesCache.Unlock()

	req, _ := http.NewRequest(http.MethodGet, "https://api.github.com/repos/XTLS/Xray-core/releases?per_page=50", nil)
	req.Header.Set("accept", "application/vnd.github+json")
	req.Header.Set("user-agent", "RuOpenRay UI")
	client, cleanup := newSafeExternalHTTPClient(12*time.Second, true, nil)
	defer cleanup()
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("GitHub releases HTTP %d", resp.StatusCode)
	}
	var raw []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}
	releases := []map[string]any{}
	assetName := xrayAssetName()
	for _, item := range raw {
		tag := fmt.Sprint(item["tag_name"])
		assets := asArray(item["assets"])
		assetURL := ""
		for _, asset := range assets {
			if obj, ok := asset.(map[string]any); ok && fmt.Sprint(obj["name"]) == assetName {
				assetURL = fmt.Sprint(obj["browser_download_url"])
				break
			}
		}
		releases = append(releases, map[string]any{
			"tag": tag, "name": firstNonEmpty(fmt.Sprint(item["name"]), tag),
			"publishedAt": item["published_at"], "asset": assetName, "assetUrl": assetURL,
			"prerelease": item["prerelease"],
		})
	}
	xrayCoreReleasesCache.Lock()
	xrayCoreReleasesCache.items = append([]map[string]any(nil), releases...)
	xrayCoreReleasesCache.loadedAt = time.Now()
	xrayCoreReleasesCache.Unlock()
	return releases, nil
}

func xrayAssetName() string {
	switch runtime.GOARCH {
	case "amd64":
		return "Xray-linux-64.zip"
	case "386":
		return "Xray-linux-32.zip"
	case "arm64":
		return "Xray-linux-arm64-v8a.zip"
	case "arm":
		return "Xray-linux-arm32-v7a.zip"
	case "mipsle":
		return "Xray-linux-mips32le.zip"
	case "mips":
		return "Xray-linux-mips32.zip"
	case "mips64le":
		return "Xray-linux-mips64le.zip"
	case "mips64":
		return "Xray-linux-mips64.zip"
	default:
		return "Xray-linux-" + runtime.GOARCH + ".zip"
	}
}

func packageArchitecture(manager string) string {
	switch manager {
	case "apk":
		out := runTimeout(5*time.Second, "apk", "--print-arch")
		return firstLine(fmt.Sprint(out["stdout"]), "")
	case "opkg":
		out := runTimeout(5*time.Second, "opkg", "print-architecture")
		selected := ""
		for _, line := range strings.Split(fmt.Sprint(out["stdout"]), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 2 && fields[0] == "arch" && fields[1] != "all" && fields[1] != "noarch" {
				selected = fields[1]
			}
		}
		return selected
	default:
		return ""
	}
}

var installedPkgDBCache = struct {
	sync.Mutex
	loadedAt time.Time
	source   string
	path     string
	modTime  time.Time
	size     int64
	packages map[string]string
}{}

func invalidatePackageCaches() {
	installedPkgDBCache.Lock()
	installedPkgDBCache.packages = nil
	installedPkgDBCache.loadedAt = time.Time{}
	installedPkgDBCache.path = ""
	installedPkgDBCache.modTime = time.Time{}
	installedPkgDBCache.size = 0
	installedPkgDBCache.Unlock()

	tproxyModuleCache.Lock()
	tproxyModuleCache.result = nil
	tproxyModuleCache.loadedAt = time.Time{}
	tproxyModuleCache.dbPath = ""
	tproxyModuleCache.dbModTime = time.Time{}
	tproxyModuleCache.dbSize = 0
	tproxyModuleCache.Unlock()

	amneziaKernelCache.invalidate()
	amneziaGLInetCache.invalidate()
}

func packageDBStat() (string, string, time.Time, int64, bool) {
	if info, err := os.Stat("/lib/apk/db/installed"); err == nil && info.Size() > 0 {
		return "apk", "/lib/apk/db/installed", info.ModTime(), info.Size(), true
	}
	if info, err := os.Stat("/usr/lib/opkg/status"); err == nil && info.Size() > 0 {
		return "opkg", "/usr/lib/opkg/status", info.ModTime(), info.Size(), true
	}
	return "", "", time.Time{}, 0, false
}

// installedPackagesDB reads OpenWrt's apk or opkg installed package database directly
// in Go (<1ms, zero subprocesses) and immediately reloads when the DB file changes.
func installedPackagesDB() (map[string]string, bool) {
	if runtime.GOOS == "windows" {
		return nil, false
	}
	src, dbPath, modTime, size, ok := packageDBStat()
	if !ok {
		return nil, false
	}
	installedPkgDBCache.Lock()
	if installedPkgDBCache.packages != nil &&
		installedPkgDBCache.path == dbPath &&
		installedPkgDBCache.modTime.Equal(modTime) &&
		installedPkgDBCache.size == size &&
		time.Since(installedPkgDBCache.loadedAt) < 2*time.Minute {
		cached := installedPkgDBCache.packages
		installedPkgDBCache.Unlock()
		return cached, true
	}
	installedPkgDBCache.Unlock()

	body, err := os.ReadFile(dbPath)
	if err != nil || len(body) == 0 {
		return nil, false
	}
	var pkgs map[string]string
	if src == "apk" {
		pkgs = parseAPKInstalledDB(string(body))
	} else {
		pkgs = parseOPKGStatusDB(string(body))
	}
	installedPkgDBCache.Lock()
	installedPkgDBCache.packages = pkgs
	installedPkgDBCache.source = src
	installedPkgDBCache.path = dbPath
	installedPkgDBCache.modTime = modTime
	installedPkgDBCache.size = size
	installedPkgDBCache.loadedAt = time.Now()
	installedPkgDBCache.Unlock()
	return pkgs, true
}

func parseAPKInstalledDB(text string) map[string]string {
	pkgs := map[string]string{}
	var name, ver string
	flush := func() {
		if name != "" {
			pkgs[name] = ver
		}
		name, ver = "", ""
	}
	for _, line := range strings.Split(text, "\n") {
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, "P:") {
			name = strings.TrimSpace(line[2:])
		} else if strings.HasPrefix(line, "V:") {
			ver = strings.TrimSpace(line[2:])
		}
	}
	flush()
	return pkgs
}

func parseOPKGStatusDB(text string) map[string]string {
	pkgs := map[string]string{}
	var name, ver string
	installed := false
	flush := func() {
		if name != "" && installed {
			pkgs[name] = ver
		}
		name, ver, installed = "", "", false
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, "Package:") {
			name = strings.TrimSpace(line[len("Package:"):])
		} else if strings.HasPrefix(line, "Version:") {
			ver = strings.TrimSpace(line[len("Version:"):])
		} else if strings.HasPrefix(line, "Status:") && strings.Contains(line, "install") && !strings.Contains(line, "deinstall") && !strings.Contains(line, "not-installed") {
			installed = true
		}
	}
	flush()
	return pkgs
}

func loadedKernelModulesText() (string, bool) {
	if runtime.GOOS == "windows" {
		return "", false
	}
	body, err := os.ReadFile("/proc/modules")
	if err != nil {
		return "", false
	}
	return string(body), true
}

var tproxyModuleCache = struct {
	sync.Mutex
	loadedAt  time.Time
	manager   string
	dbPath    string
	dbModTime time.Time
	dbSize    int64
	result    map[string]any
}{}

func tproxyModuleStatus(manager string) map[string]any {
	required := []string{"kmod-nf-tproxy", "kmod-nft-tproxy", "kmod-nft-socket"}
	if runtime.GOOS == "windows" {
		return map[string]any{
			"ok":        true,
			"required":  required,
			"installed": []string{},
			"missing":   []string{},
			"detail":    "проверяется на OpenWrt",
		}
	}
	_, dbPath, dbMod, dbSize, hasDB := packageDBStat()
	tproxyModuleCache.Lock()
	if tproxyModuleCache.result != nil &&
		tproxyModuleCache.manager == manager &&
		(!hasDB || (tproxyModuleCache.dbPath == dbPath && tproxyModuleCache.dbModTime.Equal(dbMod) && tproxyModuleCache.dbSize == dbSize)) &&
		time.Since(tproxyModuleCache.loadedAt) < 5*time.Minute {
		cached := tproxyModuleCache.result
		tproxyModuleCache.Unlock()
		return cached
	}
	tproxyModuleCache.Unlock()

	installed := []string{}
	missing := []string{}
	if db, ok := installedPackagesDB(); ok {
		for _, pkg := range required {
			if _, found := db[pkg]; found {
				installed = append(installed, pkg)
			} else {
				missing = append(missing, pkg)
			}
		}
	} else {
		for _, pkg := range required {
			ok := false
			switch manager {
			case "apk":
				ok = runTimeout(5*time.Second, "apk", "info", "-e", pkg)["ok"] == true
			case "opkg":
				out := runTimeout(5*time.Second, "opkg", "status", pkg)
				ok = out["ok"] == true && strings.Contains(fmt.Sprint(out["stdout"]), "Status: install")
			}
			if ok {
				installed = append(installed, pkg)
			} else {
				missing = append(missing, pkg)
			}
		}
	}
	detail := "установлены: " + strings.Join(installed, ", ")
	if len(installed) == 0 {
		detail = "не установлены"
	}
	if len(missing) > 0 {
		detail = "не хватает: " + strings.Join(missing, ", ")
	}
	res := map[string]any{
		"ok":        len(missing) == 0,
		"required":  required,
		"installed": installed,
		"missing":   missing,
		"detail":    detail,
	}
	tproxyModuleCache.Lock()
	tproxyModuleCache.manager = manager
	tproxyModuleCache.dbPath = dbPath
	tproxyModuleCache.dbModTime = dbMod
	tproxyModuleCache.dbSize = dbSize
	tproxyModuleCache.result = res
	tproxyModuleCache.loadedAt = time.Now()
	tproxyModuleCache.Unlock()
	return res
}

var systemArchCache = struct {
	sync.Mutex
	items map[string]map[string]any
}{
	items: map[string]map[string]any{},
}

func systemArchitecture(manager string) map[string]any {
	systemArchCache.Lock()
	if cached, ok := systemArchCache.items[manager]; ok {
		copyMap := make(map[string]any, len(cached))
		for k, v := range cached {
			copyMap[k] = v
		}
		systemArchCache.Unlock()
		return copyMap
	}
	systemArchCache.Unlock()

	uname := runTimeout(5*time.Second, "uname", "-m")
	arch := map[string]any{
		"goos":           runtime.GOOS,
		"goarch":         runtime.GOARCH,
		"uname":          firstLine(fmt.Sprint(uname["stdout"]), runtime.GOARCH),
		"packageManager": manager,
		"packageArch":    packageArchitecture(manager),
		"githubAsset":    xrayAssetName(),
	}
	systemArchCache.Lock()
	stored := make(map[string]any, len(arch))
	for k, v := range arch {
		stored[k] = v
	}
	systemArchCache.items[manager] = stored
	systemArchCache.Unlock()
	return arch
}

func findReleaseAsset(version string) (string, string, error) {
	releases, err := xrayCoreReleases()
	if err != nil {
		return "", "", err
	}
	for _, release := range releases {
		if fmt.Sprint(release["tag"]) == version {
			url := strings.TrimSpace(fmt.Sprint(release["assetUrl"]))
			if url == "" {
				return "", "", fmt.Errorf("для %s нет ассета %s", version, xrayAssetName())
			}
			return url, fmt.Sprint(release["asset"]), nil
		}
	}
	return "", "", fmt.Errorf("релиз %s не найден среди последних 50", version)
}

func (s *serverState) updateCore(version string, keepBackup bool) map[string]any {
	if !coreUpdateMu.TryLock() {
		return map[string]any{"ok": false, "stderr": "Обновление Xray уже выполняется"}
	}
	defer coreUpdateMu.Unlock()
	before := firstLine(fmt.Sprint(runTimeout(5*time.Second, "xray", "version")["stdout"]), "xray не найден")
	if version != "" && version != "<nil>" {
		result := s.installCoreRelease(version, keepBackup)
		result["before"] = before
		result["after"] = firstLine(fmt.Sprint(runTimeout(5*time.Second, "xray", "version")["stdout"]), "xray не найден")
		result["packageManager"] = "github-release"
		return result
	}
	if commandExists("xray") && runtime.GOOS != "windows" {
		return map[string]any{"ok": false, "stderr": "Для обновления установленного Xray выберите релиз: пакетное обновление не поддерживает проверку и откат"}
	}
	if runtime.GOOS == "windows" {
		return map[string]any{
			"ok":             true,
			"packageManager": "dev-mode",
			"before":         before,
			"after":          before,
			"stdout":         "dev-mode: на OpenWrt будет выполнено обновление пакета xray-core",
		}
	}

	var manager string
	var update map[string]any
	var install map[string]any
	switch {
	case commandExists("apk"):
		manager = "apk"
		update = runTimeout(90*time.Second, "apk", "update")
		install = runTimeout(180*time.Second, "apk", "add", "--upgrade", "xray-core", "kmod-nf-tproxy", "kmod-nft-tproxy", "kmod-nft-socket")
	case commandExists("opkg"):
		manager = "opkg"
		update = runTimeout(90*time.Second, "opkg", "update")
		install = runTimeout(180*time.Second, "opkg", "install", "xray-core", "kmod-nf-tproxy", "kmod-nft-tproxy", "kmod-nft-socket")
	default:
		return map[string]any{"ok": false, "stderr": "Не найден пакетный менеджер apk или opkg"}
	}
	invalidatePackageCaches()
	s.firewallStatusCache.invalidate()

	after := firstLine(fmt.Sprint(runTimeout(5*time.Second, "xray", "version")["stdout"]), "xray не найден")
	enable := s.enableXrayServiceConfig()
	arch := systemArchitecture(manager)
	restart := s.serviceAction("restart")
	ok := update["ok"].(bool) && install["ok"].(bool) && enable["ok"].(bool) && restart["ok"].(bool)
	return map[string]any{
		"ok":             ok,
		"packageManager": manager,
		"arch":           arch,
		"before":         before,
		"after":          after,
		"update":         update,
		"install":        install,
		"enable":         enable,
		"restart":        restart,
		"stdout":         concatCommandOutput(update, install, enable, restart),
	}
}

package main

import (
	"fmt"
	"net"
	"os"
	"runtime"
	"strings"
	"time"

	rsystem "github.com/AceAsket/RuOpenRay/internal/system"
)

const minGeoUpdateFreeBytes uint64 = 8 << 20

func isGlobalUnicastIPv6(ip net.IP) bool {
	if ip == nil || ip.To4() != nil {
		return false
	}
	if !ip.IsGlobalUnicast() {
		return false
	}
	// Exclude IPv6 Unique Local Addresses (fc00::/7).
	if len(ip) == net.IPv6len && (ip[0]&0xfe) == 0xfc {
		return false
	}
	return true
}

func detectHostIPv6() ([]string, bool) {
	globalAddrs := []string{}
	seen := map[string]bool{}
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if !isGlobalUnicastIPv6(ip) {
				continue
			}
			text := ip.String()
			if !seen[text] {
				seen[text] = true
				globalAddrs = append(globalAddrs, text)
				if len(globalAddrs) >= 4 {
					break
				}
			}
		}
	}
	defaultRoute := false
	if runtime.GOOS == "linux" && commandExists("ip") {
		res := runTimeout(3*time.Second, "ip", "-6", "route", "show", "default")
		if res["ok"] == true && strings.TrimSpace(fmt.Sprint(res["stdout"])) != "" {
			defaultRoute = true
		}
	}
	return globalAddrs, defaultRoute
}

func buildIPv6LeakStatus(globalAddrs []string, defaultRoute bool, firewallActive bool, firewallBody string) map[string]any {
	hasGlobalIPv6 := len(globalAddrs) > 0 || defaultRoute
	lanIPv6Blocked := strings.Contains(firewallBody, "RuOpenRay IPv6 Leak Guard")
	policy := "warn"
	if lanIPv6Blocked {
		policy = "block-lan-ipv6"
	}
	leakRisk := firewallActive && hasGlobalIPv6 && !lanIPv6Blocked
	summary := "Глобальный IPv6 не обнаружен — риск обхода TPROXY по IPv6 отсутствует."
	if hasGlobalIPv6 && !firewallActive {
		summary = "Обнаружен глобальный IPv6; прозрачный firewall сейчас не активен."
	} else if lanIPv6Blocked {
		summary = "Обнаружен глобальный IPv6; защита LAN IPv6 включена в nftables."
	} else if leakRisk {
		summary = "Обнаружен глобальный IPv6 при активном IPv4 TPROXY — часть трафика устройств может обходить Xray по IPv6."
	}
	return map[string]any{
		"hasGlobalIpv6":  hasGlobalIPv6,
		"defaultRoute":   defaultRoute,
		"globalAddrs":    globalAddrs,
		"firewallActive": firewallActive,
		"lanIpv6Blocked": lanIPv6Blocked,
		"policy":         policy,
		"leakRisk":       leakRisk,
		"summary":        summary,
	}
}

func (s *serverState) ipv6StatusCached() map[string]any {
	now := time.Now()
	s.metricsMu.Lock()
	if s.ipv6Cache != nil && now.Sub(s.ipv6CacheAt) < 30*time.Second {
		cached := s.ipv6Cache
		s.metricsMu.Unlock()
		return cached
	}
	s.metricsMu.Unlock()

	globalAddrs, defaultRoute := detectHostIPv6()
	fwActive := false
	fwBody := ""
	if runtime.GOOS == "linux" {
		if body, err := os.ReadFile(ruOpenRayFirewallNftPath); err == nil {
			fwBody = string(body)
		}
		if commandExists("nft") {
			res := runTimeout(3*time.Second, "nft", "-t", "list", "table", "inet", "ruopenray")
			if res["ok"] == true {
				fwActive = true
				if strings.TrimSpace(fwBody) == "" {
					fwBody = fmt.Sprint(res["stdout"])
				}
			}
		}
	}
	status := buildIPv6LeakStatus(globalAddrs, defaultRoute, fwActive, fwBody)
	s.metricsMu.Lock()
	s.ipv6Cache = status
	s.ipv6CacheAt = now
	s.metricsMu.Unlock()
	return status
}

func recommendedCheckConcurrencyFor(memTotalBytes uint64, numCPU int) int {
	if numCPU < 1 {
		numCPU = 1
	}
	if memTotalBytes > 0 && memTotalBytes < 192<<20 {
		return 1
	}
	if (memTotalBytes > 0 && memTotalBytes < 384<<20) || numCPU <= 1 {
		return 2
	}
	if memTotalBytes > 0 && memTotalBytes < 768<<20 {
		if numCPU < 3 {
			return numCPU
		}
		return 3
	}
	if numCPU > 4 {
		return 4
	}
	if numCPU < 2 {
		return 2
	}
	return numCPU
}

func (s *serverState) resourceProfile() map[string]any {
	mem := rsystem.MemoryStats()
	totalF, _ := asFloatMetric(mem["total"])
	availF, _ := asFloatMetric(mem["available"])
	totalBytes := uint64(totalF)
	availBytes := uint64(availF)
	concurrency := recommendedCheckConcurrencyFor(totalBytes, runtime.NumCPU())
	lowRam := totalBytes > 0 && totalBytes < 256<<20
	return map[string]any{
		"memoryTotalMb":          int(totalBytes / (1024 * 1024)),
		"memoryAvailableMb":      int(availBytes / (1024 * 1024)),
		"cpuCount":               runtime.NumCPU(),
		"lowRamMode":             lowRam,
		"recommendedConcurrency": concurrency,
	}
}

func (s *serverState) checkGeoStorageHeadroom(minFree uint64) error {
	if minFree == 0 {
		minFree = minGeoUpdateFreeBytes
	}
	return checkStorage(s.cfg.GeoDir, minFree)
}

// Chunked downloads have no Content-Length. Bound the reader by free
// space instead of requiring a small supplemental DAT to fit its 64 MiB cap.
func geoDownloadLimit(dir string, length int64) (int64, error) {
	if length >= 0 {
		return maxGeoDataBytes, checkDownloadStorage(dir, length, maxGeoDataBytes, "")
	}
	if free, ok := asFloatMetric(rsystem.DiskInfo(dir)["free"]); ok {
		limit := int64(free) - int64(minGeoUpdateFreeBytes)
		if limit < 1024 {
			return 0, fmt.Errorf("недостаточно места для загрузки DAT")
		}
		return min(limit, int64(maxGeoDataBytes)), nil
	}
	return maxGeoDataBytes, nil
}

func checkDownloadStorage(dir string, length, limit int64, existing string) error {
	if length > limit {
		return fmt.Errorf("размер файла превышает лимит %d байт", limit)
	}
	if length < 0 {
		// Content-Length is unknown (chunked); require baseline free space and
		// let io.LimitReader + disk writes enforce the actual upper bound.
		length = 0
	}
	need := uint64(length) + minGeoUpdateFreeBytes
	if existing != "" {
		if info, err := os.Stat(existing); err == nil {
			need += uint64(info.Size())
		}
	}
	return checkStorage(dir, need)
}
func checkStorage(dir string, minFree uint64) error {
	disk := rsystem.DiskInfo(dir)
	totalF, okT := asFloatMetric(disk["total"])
	freeF, okF := asFloatMetric(disk["free"])
	if !okT || !okF || totalF <= 0 {
		return nil
	}
	if uint64(freeF) < minFree {
		return fmt.Errorf("недостаточно свободного места на диске для обновления: свободно %.1f МиБ, требуется не менее %.1f МиБ",
			freeF/(1024*1024), float64(minFree)/(1024*1024))
	}
	return nil
}

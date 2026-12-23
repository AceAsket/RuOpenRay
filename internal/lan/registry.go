package lan

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const deviceRegistryFilename = "devices.json"

var macPattern = regexp.MustCompile(`^([0-9a-f]{2}:){5}[0-9a-f]{2}$`)

var allowedDeviceIcons = map[string]bool{
	"device":  true,
	"phone":   true,
	"laptop":  true,
	"tv":      true,
	"console": true,
	"router":  true,
	"iot":     true,
	"server":  true,
}

type DeviceEntry struct {
	ID         string `json:"id"`
	MAC        string `json:"mac,omitempty"`
	IP         string `json:"ip,omitempty"`
	CustomName string `json:"customName"`
	Icon       string `json:"icon,omitempty"`
	Note       string `json:"note,omitempty"`
	UpdatedAt  string `json:"updatedAt,omitempty"`
}

func NormalizeMAC(raw string) string {
	clean := strings.ToLower(strings.TrimSpace(raw))
	clean = strings.ReplaceAll(clean, "-", ":")
	if macPattern.MatchString(clean) {
		return clean
	}
	return ""
}

func NormalizeIPv4(raw string) string {
	ip := net.ParseIP(strings.TrimSpace(raw))
	if ip == nil {
		return ""
	}
	v4 := ip.To4()
	if v4 == nil {
		return ""
	}
	return v4.String()
}

func NormalizeDeviceIcon(raw string) string {
	clean := strings.ToLower(strings.TrimSpace(raw))
	if allowedDeviceIcons[clean] {
		return clean
	}
	return "device"
}

func DeviceKey(mac, ip string) string {
	if cleanMAC := NormalizeMAC(mac); cleanMAC != "" {
		return cleanMAC
	}
	if cleanIP := NormalizeIPv4(ip); cleanIP != "" {
		return "ip:" + cleanIP
	}
	return ""
}

func deviceRegistryPath(dataDir string) string {
	return filepath.Join(dataDir, deviceRegistryFilename)
}

func LoadDeviceRegistry(dataDir string) []DeviceEntry {
	if strings.TrimSpace(dataDir) == "" {
		return []DeviceEntry{}
	}
	body, err := os.ReadFile(deviceRegistryPath(dataDir))
	if err != nil {
		return []DeviceEntry{}
	}
	var raw struct {
		Devices []DeviceEntry `json:"devices"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		log.Print("registry: invalid JSON data")
		return []DeviceEntry{}
	}
	out := make([]DeviceEntry, 0, len(raw.Devices))
	seen := map[string]bool{}
	for _, item := range raw.Devices {
		mac := NormalizeMAC(item.MAC)
		ip := NormalizeIPv4(item.IP)
		id := DeviceKey(mac, ip)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, DeviceEntry{
			ID:         id,
			MAC:        mac,
			IP:         ip,
			CustomName: truncateText(strings.TrimSpace(item.CustomName), 64),
			Icon:       NormalizeDeviceIcon(item.Icon),
			Note:       truncateText(strings.TrimSpace(item.Note), 160),
			UpdatedAt:  strings.TrimSpace(item.UpdatedAt),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CustomName != out[j].CustomName {
			return strings.ToLower(out[i].CustomName) < strings.ToLower(out[j].CustomName)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func SaveDeviceRegistry(dataDir string, entries []DeviceEntry) error {
	if strings.TrimSpace(dataDir) == "" {
		return fmt.Errorf("каталог данных не задан")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	payload := map[string]any{
		"version": 1,
		"devices": entries,
	}
	body, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	target := deviceRegistryPath(dataDir)
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, body, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

func normalizeDeviceID(raw string) string {
	clean := strings.ToLower(strings.TrimSpace(raw))
	if clean == "" {
		return ""
	}
	if strings.HasPrefix(clean, "ip:") {
		if ip := NormalizeIPv4(strings.TrimPrefix(clean, "ip:")); ip != "" {
			return "ip:" + ip
		}
		return ""
	}
	if mac := NormalizeMAC(clean); mac != "" {
		return mac
	}
	if ip := NormalizeIPv4(clean); ip != "" {
		return "ip:" + ip
	}
	return clean
}

func UpsertDeviceEntry(dataDir string, input DeviceEntry) (DeviceEntry, []DeviceEntry, error) {
	return UpsertDeviceEntryWithOriginalID(dataDir, input, "")
}

var ErrDeviceConflict = errors.New("конфликт записи устройства")

func UpsertDeviceEntryWithOriginalID(dataDir string, input DeviceEntry, originalID string) (DeviceEntry, []DeviceEntry, error) {
	mac := NormalizeMAC(input.MAC)
	ip := NormalizeIPv4(input.IP)
	id := DeviceKey(mac, ip)
	if id == "" {
		return DeviceEntry{}, nil, fmt.Errorf("укажите корректный IPv4 или MAC-адрес устройства")
	}
	name := truncateText(strings.TrimSpace(input.CustomName), 64)
	note := truncateText(strings.TrimSpace(input.Note), 160)
	if name == "" && note == "" {
		return DeviceEntry{}, nil, fmt.Errorf("укажите имя или заметку для устройства")
	}
	entry := DeviceEntry{
		ID:         id,
		MAC:        mac,
		IP:         ip,
		CustomName: name,
		Icon:       NormalizeDeviceIcon(input.Icon),
		Note:       note,
		UpdatedAt:  time.Now().UTC().Format(time.RFC3339),
	}
	list := LoadDeviceRegistry(dataDir)
	origID := normalizeDeviceID(originalID)
	if origID != "" {
		origIdx := -1
		for i := range list {
			if list[i].ID == origID {
				origIdx = i
				break
			}
		}
		if origIdx < 0 {
			return DeviceEntry{}, nil, fmt.Errorf("%w: исходная запись устройства уже удалена", ErrDeviceConflict)
		}
		for j := range list {
			if j == origIdx {
				continue
			}
			if list[j].ID == id || (mac != "" && list[j].MAC == mac) || (mac == "" && ip != "" && list[j].IP == ip && list[j].MAC == "") {
				return DeviceEntry{}, nil, fmt.Errorf("%w: устройство с таким адресом уже существует в реестре", ErrDeviceConflict)
			}
		}
		list[origIdx] = entry
		if err := SaveDeviceRegistry(dataDir, list); err != nil {
			return DeviceEntry{}, nil, err
		}
		return entry, LoadDeviceRegistry(dataDir), nil
	}
	updated := false
	for i := range list {
		if list[i].ID == id || (mac != "" && list[i].MAC == mac) || (mac == "" && ip != "" && list[i].IP == ip && list[i].MAC == "") {
			if entry.IP == "" {
				entry.IP = list[i].IP
			}
			if entry.MAC == "" {
				entry.MAC = list[i].MAC
				entry.ID = DeviceKey(entry.MAC, entry.IP)
			}
			list[i] = entry
			updated = true
			break
		}
	}
	if !updated {
		list = append(list, entry)
	}
	if err := SaveDeviceRegistry(dataDir, list); err != nil {
		return DeviceEntry{}, nil, err
	}
	return entry, LoadDeviceRegistry(dataDir), nil
}

func DeleteDeviceEntry(dataDir string, key string) ([]DeviceEntry, error) {
	cleanKey := strings.ToLower(strings.TrimSpace(key))
	if cleanKey == "" {
		return nil, fmt.Errorf("не указан идентификатор устройства")
	}
	targetID := normalizeDeviceID(cleanKey)
	list := LoadDeviceRegistry(dataDir)
	next := make([]DeviceEntry, 0, len(list))
	for _, item := range list {
		if item.ID == cleanKey || (targetID != "" && item.ID == targetID) {
			continue
		}
		next = append(next, item)
	}
	if err := SaveDeviceRegistry(dataDir, next); err != nil {
		return nil, err
	}
	return LoadDeviceRegistry(dataDir), nil
}

func MergeLeasesWithRegistry(leases []map[string]any, registry []DeviceEntry) []map[string]any {
	byMAC := make(map[string]DeviceEntry, len(registry))
	byIPOnly := make(map[string]DeviceEntry, len(registry))
	byIPAny := make(map[string]DeviceEntry, len(registry))
	for _, item := range registry {
		if item.MAC != "" {
			byMAC[item.MAC] = item
		}
		if item.IP != "" {
			byIPAny[item.IP] = item
			if item.MAC == "" {
				byIPOnly[item.IP] = item
			}
		}
	}
	matchedIDs := map[string]bool{}
	merged := make([]map[string]any, 0, len(leases)+len(registry))
	for _, lease := range leases {
		row := make(map[string]any, len(lease)+6)
		for k, v := range lease {
			row[k] = v
		}
		mac := NormalizeMAC(fmt.Sprint(lease["mac"]))
		ip := NormalizeIPv4(fmt.Sprint(lease["ip"]))
		dhcpName := strings.TrimSpace(fmt.Sprint(lease["name"]))
		if dhcpName == "<nil>" || dhcpName == "*" {
			dhcpName = ""
		}
		row["dhcpName"] = dhcpName
		var entry DeviceEntry
		var ok bool
		if mac != "" {
			entry, ok = byMAC[mac]
			if !ok && ip != "" {
				// Never reuse a different known MAC's registry entry on IP reassignment;
				// allow IP-only registry entries (without MAC) to match.
				entry, ok = byIPOnly[ip]
			}
		} else if ip != "" {
			entry, ok = byIPAny[ip]
		}
		if ok {
			matchedIDs[entry.ID] = true
			row["registryId"] = entry.ID
			row["customName"] = entry.CustomName
			row["icon"] = entry.Icon
			row["note"] = entry.Note
			if entry.CustomName != "" {
				row["name"] = entry.CustomName
			}
		} else {
			row["icon"] = "device"
		}
		merged = append(merged, row)
	}
	for _, entry := range registry {
		if matchedIDs[entry.ID] || entry.IP == "" {
			continue
		}
		merged = append(merged, map[string]any{
			"ip":         entry.IP,
			"mac":        entry.MAC,
			"name":       entry.CustomName,
			"customName": entry.CustomName,
			"dhcpName":   "",
			"icon":       entry.Icon,
			"note":       entry.Note,
			"registryId": entry.ID,
			"source":     "registry",
			"offline":    true,
			"remaining":  int64(0),
		})
	}
	return merged
}

func truncateText(value string, maxRunes int) string {
	runes := []rune(value)
	if len(runes) <= maxRunes {
		return value
	}
	return string(runes[:maxRunes])
}

package main

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/AceAsket/RuOpenRay/internal/lan"
)

func (s *serverState) handleDeviceRegistryAPI(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, 200, map[string]any{
			"ok":      true,
			"devices": lan.LoadDeviceRegistry(s.cfg.DataDir),
		})
	case http.MethodPost:
		payload, err := readJSON(w, r)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, lan.ErrDeviceConflict) {
				status = http.StatusConflict
			}
			writeJSON(w, status, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		entry, list, err := lan.UpsertDeviceEntryWithOriginalID(s.cfg.DataDir, lan.DeviceEntry{
			MAC:        trimmedPayloadString(payload, "mac"),
			IP:         trimmedPayloadString(payload, "ip"),
			CustomName: trimmedPayloadString(payload, "customName"),
			Icon:       trimmedPayloadString(payload, "icon"),
			Note:       trimmedPayloadString(payload, "note"),
		}, trimmedPayloadString(payload, "originalId"))
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, lan.ErrDeviceConflict) {
				status = http.StatusConflict
			}
			writeJSON(w, status, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		s.recordAudit(r, "device-registry-save", true, fmt.Sprintf("%s (%s)", entry.CustomName, entry.ID))
		writeJSON(w, 200, map[string]any{
			"ok":      true,
			"device":  entry,
			"devices": list,
			"leases":  dhcpLeases(s.cfg.DataDir),
		})
	case http.MethodDelete:
		payload, _ := readJSON(w, r)
		key := trimmedPayloadString(payload, "id")
		if key == "" {
			key = trimmedPayloadString(payload, "mac")
		}
		if key == "" {
			key = trimmedPayloadString(payload, "ip")
		}
		if key == "" {
			key = strings.TrimSpace(r.URL.Query().Get("id"))
		}
		list, err := lan.DeleteDeviceEntry(s.cfg.DataDir, key)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, lan.ErrDeviceConflict) {
				status = http.StatusConflict
			}
			writeJSON(w, status, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		s.recordAudit(r, "device-registry-delete", true, key)
		writeJSON(w, 200, map[string]any{
			"ok":      true,
			"devices": list,
			"leases":  dhcpLeases(s.cfg.DataDir),
		})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "Метод не поддерживается"})
	}
}

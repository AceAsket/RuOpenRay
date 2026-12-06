package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AceAsket/RuOpenRay/internal/lan"
)

func TestDeviceRegistryEditIPOnlyWithOriginalIDAndConflictProtection(t *testing.T) {
	dir := t.TempDir()
	s := &serverState{cfg: appConfig{DataDir: dir}}

	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/devices/registry", strings.NewReader(body))
		rec := httptest.NewRecorder()
		s.handleDeviceRegistryAPI(rec, req)
		return rec
	}

	// Create IP-only device
	recCreate := post(`{"ip":"192.168.50.40","customName":"Принтер","icon":"iot","note":"Кабинет"}`)
	if recCreate.Code != http.StatusOK {
		t.Fatalf("create failed: %d %s", recCreate.Code, recCreate.Body.String())
	}

	// Edit IP using originalId -> must update in place without duplicate
	recEdit := post(`{"originalId":"ip:192.168.50.40","ip":"192.168.50.41","customName":"Принтер","icon":"iot","note":"Кабинет"}`)
	if recEdit.Code != http.StatusOK {
		t.Fatalf("edit with originalId failed: %d %s", recEdit.Code, recEdit.Body.String())
	}
	entries := lan.LoadDeviceRegistry(dir)
	if len(entries) != 1 || entries[0].ID != "ip:192.168.50.41" || entries[0].IP != "192.168.50.41" || entries[0].CustomName != "Принтер" || entries[0].Icon != "iot" || entries[0].Note != "Кабинет" {
		t.Fatalf("expected single updated entry with preserved metadata, got %+v", entries)
	}

	// Add a second IP-only device
	if rec2 := post(`{"ip":"192.168.50.42","customName":"NAS","icon":"server","note":"Хранилище"}`); rec2.Code != http.StatusOK {
		t.Fatalf("create second failed: %d %s", rec2.Code, rec2.Body.String())
	}

	// Attempt to edit first device to conflicting IP of second -> must reject and preserve both entries intact
	recConflict := post(`{"originalId":"ip:192.168.50.41","ip":"192.168.50.42","customName":"Принтер","icon":"iot","note":"Кабинет"}`)
	if recConflict.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on IP conflict, got %d %s", recConflict.Code, recConflict.Body.String())
	}
	var conflictResp map[string]any
	_ = json.Unmarshal(recConflict.Body.Bytes(), &conflictResp)
	if conflictResp["ok"] != false {
		t.Fatalf("expected ok=false on conflict, got %+v", conflictResp)
	}
	afterConflict := lan.LoadDeviceRegistry(dir)
	if len(afterConflict) != 2 {
		t.Fatalf("expected both original entries preserved after conflict, got %+v", afterConflict)
	}
	byID := map[string]lan.DeviceEntry{}
	for _, e := range afterConflict {
		byID[e.ID] = e
	}
	if byID["ip:192.168.50.41"].CustomName != "Принтер" || byID["ip:192.168.50.42"].CustomName != "NAS" {
		t.Fatalf("conflict damaged original entries: %+v", afterConflict)
	}
}

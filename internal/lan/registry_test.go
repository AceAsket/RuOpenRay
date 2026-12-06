package lan

import "testing"

func TestDeviceRegistryCRUDAndMerge(t *testing.T) {
	dir := t.TempDir()
	entry, list, err := UpsertDeviceEntry(dir, DeviceEntry{
		MAC:        "AA-BB-CC-DD-EE-01",
		IP:         "192.168.50.10",
		CustomName: "Apple TV Гостиная",
		Icon:       "tv",
		Note:       "Через EU сервер",
	})
	if err != nil {
		t.Fatalf("UpsertDeviceEntry: %v", err)
	}
	if entry.ID != "aa:bb:cc:dd:ee:01" || entry.Icon != "tv" || len(list) != 1 {
		t.Fatalf("unexpected entry/list: %+v / %d", entry, len(list))
	}

	_, _, err = UpsertDeviceEntry(dir, DeviceEntry{
		IP:         "192.168.50.99",
		CustomName: "NAS",
		Icon:       "server",
	})
	if err != nil {
		t.Fatalf("UpsertDeviceEntry static IP: %v", err)
	}

	leases := []map[string]any{
		{"ip": "192.168.50.10", "mac": "aa:bb:cc:dd:ee:01", "name": "appletv-old", "source": "/tmp/dhcp.leases"},
		{"ip": "192.168.50.20", "mac": "aa:bb:cc:dd:ee:02", "name": "iphone", "source": "/tmp/dhcp.leases"},
	}
	merged := MergeLeasesWithRegistry(leases, LoadDeviceRegistry(dir))
	if len(merged) != 3 {
		t.Fatalf("expected 3 merged devices (2 leases + 1 static registry), got %d", len(merged))
	}
	if merged[0]["name"] != "Apple TV Гостиная" || merged[0]["dhcpName"] != "appletv-old" || merged[0]["icon"] != "tv" {
		t.Fatalf("expected registry overlay on lease 0, got %+v", merged[0])
	}
	if merged[2]["ip"] != "192.168.50.99" || merged[2]["offline"] != true || merged[2]["name"] != "NAS" {
		t.Fatalf("expected offline static device at index 2, got %+v", merged[2])
	}

	afterDelete, err := DeleteDeviceEntry(dir, "aa:bb:cc:dd:ee:01")
	if err != nil {
		t.Fatalf("DeleteDeviceEntry: %v", err)
	}
	if len(afterDelete) != 1 || afterDelete[0].IP != "192.168.50.99" {
		t.Fatalf("unexpected registry after delete: %+v", afterDelete)
	}
}

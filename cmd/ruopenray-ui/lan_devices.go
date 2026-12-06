package main

import "github.com/AceAsket/RuOpenRay/internal/lan"

func dhcpLeases(dataDir string) []map[string]any {
	report := dhcpLeaseReport(dataDir)
	if leases, ok := report["leases"].([]map[string]any); ok {
		return leases
	}
	return []map[string]any{}
}

func dhcpLeaseReport(dataDir string) map[string]any {
	report := lan.DHCPLeaseReport(dataDir)
	raw, _ := report["leases"].([]map[string]any)
	registry := lan.LoadDeviceRegistry(dataDir)
	report["leases"] = lan.MergeLeasesWithRegistry(raw, registry)
	report["registry"] = registry
	return report
}

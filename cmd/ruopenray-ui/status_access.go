package main

// Copy before filtering. The integration maps may be shared by the status cache.
func integrationSummary(src map[string]any) map[string]any {
	dst := map[string]any{}
	for _, key := range []string{"ok", "available", "active", "running", "enabled", "directEnabled", "authRequired"} {
		if v, ok := src[key].(bool); ok {
			dst[key] = v
		}
	}
	return dst
}

func statusForAccess(src map[string]any, readOnly bool) map[string]any {
	if !readOnly || src == nil {
		return src
	}
	dst := make(map[string]any, len(src))
	for key, value := range src {
		switch key {
		case "b4", "amnezia", "adguardHome":
			dst[key] = integrationSummary(mapValue(value))
		case "app":
			app := map[string]any{}
			for k, v := range mapValue(value) {
				if k != "defaultPassword" {
					app[k] = v
				}
			}
			dst[key] = app
		case "failover":
			dst[key] = integrationSummary(mapValue(value))
		case "links", "xrayResources":
			continue
		default:
			dst[key] = value
		}
	}
	return dst
}

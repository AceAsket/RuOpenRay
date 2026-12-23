package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

const mcpProtocolVersion = "2024-11-05"

type mcpToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type mcpResourceDef struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description"`
	MimeType    string `json:"mimeType"`
}

func mcpToolDefinitions() []mcpToolDef {
	emptySchema := map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}
	return []mcpToolDef{
		{
			Name:        "get_status",
			Description: "Return read-only RuOpenRay runtime status: Xray service, system CPU/RAM/zram metrics, active proxy traffic stats, and failover summary.",
			InputSchema: emptySchema,
		},
		{
			Name:        "get_firewall_status",
			Description: "Return read-only transparent proxy firewall state: TPROXY/REDIRECT mode, policy routing, Flow Offloading status, and service bypasses.",
			InputSchema: emptySchema,
		},
		{
			Name:        "get_firewall_map",
			Description: "Return read-only nftables chains, priorities, counters, and jump targets.",
			InputSchema: emptySchema,
		},
		{
			Name:        "get_domain_monitor",
			Description: "Return recent domains and LAN clients observed in Xray logs and AdGuard Home query log.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 1000, "description": "Maximum number of recent events to inspect (default 200)."},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "get_compat_status",
			Description: "Return compatibility overview for LAN DNS, AdGuard Home, B4 DPI bypass, and AmneziaWG without secrets.",
			InputSchema: emptySchema,
		},
		{
			Name:        "get_config_analysis",
			Description: "Validate active Xray routing rules, geo-files, and outbound references without exposing credentials or raw server secrets.",
			InputSchema: emptySchema,
		},
		{
			Name:        "get_storage_report",
			Description: "Return flash/RAM storage usage and log retention report.",
			InputSchema: emptySchema,
		},
		{
			Name:        "explain_route",
			Description: "Trace which Xray routing rule matches a domain or IP (including Go regexp, geosite/geoip DAT files, and later shadowed rules).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"target":   map[string]any{"type": "string", "description": "Domain, URL, or IP address to trace."},
					"network":  map[string]any{"type": "string", "enum": []string{"tcp", "udp"}},
					"port":     map[string]any{"type": "integer", "minimum": 1, "maximum": 65535},
					"source":   map[string]any{"type": "string", "description": "Optional LAN client IP."},
					"inbound":  map[string]any{"type": "string", "description": "Optional inbound tag."},
					"protocol": map[string]any{"type": "string", "description": "Optional sniffed protocol (e.g. bittorrent)."},
				},
				"required":             []string{"target"},
				"additionalProperties": false,
			},
		},
	}
}

func mcpResourceDefinitions() []mcpResourceDef {
	return []mcpResourceDef{
		{URI: "ruopenray://status", Name: "RuOpenRay Status", Description: "Live read-only status summary", MimeType: "application/json"},
		{URI: "ruopenray://firewall", Name: "Firewall Status", Description: "Active nftables, policy routing and Flow Offloading state", MimeType: "application/json"},
		{URI: "ruopenray://domains", Name: "Domain Monitor", Description: "Recent domains and LAN clients", MimeType: "application/json"},
		{URI: "ruopenray://analysis", Name: "Config Analysis", Description: "Routing and geo-file consistency report", MimeType: "application/json"},
	}
}

func mcpJSONRPCError(id any, code int, message string) map[string]any {
	return map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error": map[string]any{
			"code":    code,
			"message": message,
		},
	}
}

func mcpJSONRPCResult(id any, result any) map[string]any {
	return map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result":  result,
	}
}

func (s *serverState) handleMCP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "MCP endpoint принимает только POST JSON-RPC 2.0"})
		return
	}
	payload, err := readJSON(w, r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, mcpJSONRPCError(nil, -32700, "Parse error"))
		return
	}
	id, hasID := payload["id"]
	method := strings.TrimSpace(fmt.Sprint(payload["method"]))
	if method == "" || method == "<nil>" {
		writeJSON(w, http.StatusBadRequest, mcpJSONRPCError(id, -32600, "Invalid Request: missing method"))
		return
	}
	if strings.HasPrefix(method, "notifications/") && !hasID {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	params, _ := payload["params"].(map[string]any)
	switch method {
	case "initialize":
		writeJSON(w, http.StatusOK, mcpJSONRPCResult(id, map[string]any{
			"protocolVersion": mcpProtocolVersion,
			"capabilities": map[string]any{
				"tools":     map[string]any{"listChanged": false},
				"resources": map[string]any{"subscribe": false, "listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    "ruopenray-ui",
				"version": appVersion,
			},
		}))
	case "ping":
		writeJSON(w, http.StatusOK, mcpJSONRPCResult(id, map[string]any{}))
	case "tools/list":
		writeJSON(w, http.StatusOK, mcpJSONRPCResult(id, map[string]any{
			"tools": mcpToolDefinitions(),
		}))
	case "tools/call":
		name := strings.TrimSpace(fmt.Sprint(params["name"]))
		args, _ := params["arguments"].(map[string]any)
		data, callErr := s.mcpRunTool(name, args)
		if callErr != nil {
			writeJSON(w, http.StatusOK, mcpJSONRPCResult(id, map[string]any{
				"isError": true,
				"content": []map[string]any{{"type": "text", "text": callErr.Error()}},
			}))
			return
		}
		encoded, _ := json.MarshalIndent(data, "", "  ")
		writeJSON(w, http.StatusOK, mcpJSONRPCResult(id, map[string]any{
			"content":           []map[string]any{{"type": "text", "text": string(encoded)}},
			"structuredContent": data,
		}))
	case "resources/list":
		writeJSON(w, http.StatusOK, mcpJSONRPCResult(id, map[string]any{
			"resources": mcpResourceDefinitions(),
		}))
	case "resources/read":
		uri := strings.TrimSpace(fmt.Sprint(params["uri"]))
		data, readErr := s.mcpReadResource(uri)
		if readErr != nil {
			writeJSON(w, http.StatusOK, mcpJSONRPCError(id, -32602, readErr.Error()))
			return
		}
		encoded, _ := json.MarshalIndent(data, "", "  ")
		writeJSON(w, http.StatusOK, mcpJSONRPCResult(id, map[string]any{
			"contents": []map[string]any{
				{"uri": uri, "mimeType": "application/json", "text": string(encoded)},
			},
		}))
	default:
		writeJSON(w, http.StatusOK, mcpJSONRPCError(id, -32601, "Method not found: "+method))
	}
}

func (s *serverState) mcpRunTool(name string, args map[string]any) (any, error) {
	switch name {
	case "get_status":
		data, err := s.statusPayload()
		return statusForAccess(data, true), err
	case "get_firewall_status":
		return s.firewallStatus(), nil
	case "get_firewall_map":
		return s.firewallMap(), nil
	case "get_domain_monitor":
		limit := 200
		if args != nil {
			if parsed := number(args["limit"], 200); parsed >= 1 && parsed <= 1000 {
				limit = parsed
			}
		}
		return s.domainMonitorPayload(limit), nil
	case "get_compat_status":
		return statusForAccess(s.compatibilityStatus(), true), nil
	case "get_config_analysis":
		cfg, err := s.readActiveConfig()
		if err != nil {
			return nil, err
		}
		return s.analyzeConfig(cfg), nil
	case "get_storage_report":
		return s.storageReport(), nil
	case "explain_route":
		if args["config"] != nil {
			return nil, fmt.Errorf("Для чтения доступна только активная конфигурация")
		}
		return s.explainRoutePayload(args), nil
	default:
		return nil, fmt.Errorf("unknown read-only MCP tool: %s", name)
	}
}

func (s *serverState) mcpReadResource(uri string) (any, error) {
	switch uri {
	case "ruopenray://status":
		return s.mcpRunTool("get_status", nil)
	case "ruopenray://firewall":
		return s.mcpRunTool("get_firewall_status", nil)
	case "ruopenray://domains":
		return s.mcpRunTool("get_domain_monitor", map[string]any{"limit": 200})
	case "ruopenray://analysis":
		return s.mcpRunTool("get_config_analysis", nil)
	default:
		return nil, fmt.Errorf("unknown MCP resource URI: %s", uri)
	}
}

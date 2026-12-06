package main

const ruOpenRayAPIVersion = "0.2.0"

type apiEndpoint struct {
	method      string
	path        string
	tag         string
	summary     string
	description string
	request     string
	response    string
}

func apiVersionPayload() map[string]any {
	return map[string]any{
		"ok":         true,
		"name":       "RuOpenRay UI API",
		"apiVersion": ruOpenRayAPIVersion,
		"appVersion": appVersion,
		"openapi":    "/api/openapi.json",
		"auth": map[string]any{
			"type":        "bearer-or-cookie",
			"login":       "/api/login",
			"check":       "/api/auth/check",
			"cookieName":  "openray_session",
			"bearerUsage": "Authorization: Bearer <token>",
		},
	}
}

func openAPISpec() map[string]any {
	paths := map[string]any{}
	for _, endpoint := range apiEndpoints() {
		addOpenAPIEndpoint(paths, endpoint)
	}
	return map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{
			"title":       "RuOpenRay UI API",
			"version":     ruOpenRayAPIVersion,
			"description": "HTTP API for RuOpenRay UI integrations, diagnostics and router/Xray control.",
		},
		"servers": []map[string]any{
			{"url": "/api", "description": "Current RuOpenRay instance"},
		},
		"tags": []map[string]string{
			{"name": "Auth", "description": "Login and session checks"},
			{"name": "System", "description": "Version, status, diagnostics and service control"},
			{"name": "Config", "description": "Xray active config and draft management"},
			{"name": "Firewall", "description": "Traffic interception and nftables/firewall state"},
			{"name": "DNS", "description": "DNS servers, LAN DNS and DNS diagnostics"},
			{"name": "Routing", "description": "Routing rules, scenario presets and rule metadata"},
			{"name": "Servers", "description": "Outbound servers, subscriptions and proxy checks"},
			{"name": "Server mode", "description": "Managed inbound Xray/AWG endpoints, client policies and safety preflight"},
			{"name": "Profiles", "description": "Profile storage and activation"},
			{"name": "Diagnostics", "description": "Probes, live domain monitor and downloadable diagnostic package"},
			{"name": "AmneziaWG", "description": "AmneziaWG/WireGuard detection, managed interface control and split-routing integration"},
			{"name": "Compatibility", "description": "Local B4 API, opt-in direct NFQUEUE and component compatibility"},
			{"name": "Geo", "description": "GeoIP/geosite files and custom lists"},
			{"name": "Backups", "description": "Configuration backups and restore"},
		},
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"BearerAuth": map[string]any{
					"type":         "http",
					"scheme":       "bearer",
					"bearerFormat": "RuOpenRay session token",
				},
				"SessionCookie": map[string]any{
					"type": "apiKey",
					"in":   "cookie",
					"name": "openray_session",
				},
			},
			"schemas": openAPISchemas(),
		},
		"paths": paths,
	}
}

func apiEndpoints() []apiEndpoint {
	return []apiEndpoint{
		{"get", "/version", "System", "Get API and application version", "Public endpoint used by integrations to discover RuOpenRay.", "", "VersionResponse"},
		{"get", "/openapi.json", "System", "Get OpenAPI schema", "Public machine-readable OpenAPI 3.0 schema.", "", "Object"},
		{"post", "/login", "Auth", "Login with panel password", "Creates a session cookie and returns a token. Set remember=true for a signed long-lived token.", "LoginRequest", "LoginResponse"},
		{"post", "/logout", "Auth", "Revoke current session", "Revokes the bearer/cookie session and expires its cookie. Remembered session revocation persists across restarts.", "", "OkResponse"},
		{"get", "/auth/check", "Auth", "Check current session", "Returns ok=true when Authorization bearer token or session cookie is accepted.", "", "OkResponse"},
		{"get", "/status", "System", "Get router and Xray status", "Main dashboard snapshot: service state, resources, compatibility detectors, versions and warnings.", "", "Object"},
		{"get", "/setup/snapshot", "Backups", "Get wizard recovery snapshot", "Returns the private durable config/DNS/firewall snapshot and its revision. Requires authentication.", "", "Object"},
		{"post", "/setup/snapshot", "Backups", "Save wizard recovery snapshot", "Requires snapshot and expectedRevision. Rejects stale writers and replacement of an incomplete operation's original snapshot.", "GenericObject", "Object"},
		{"delete", "/setup/snapshot", "Backups", "Forget wizard recovery snapshot", "Requires expectedRevision; never removes a newer snapshot saved by another tab.", "GenericObject", "Object"},
		{"get", "/app/update-ready", "System", "Local self-update readiness probe", "Internal loopback readiness probe authorized via X-RuOpenRay-Update-Token.", "", "Object"},
		{"get", "/app/update-status", "System", "Get self-update watchdog result", "Reports independent readiness verification or rollback. Requires authentication; contains no update probe token.", "", "Object"},
		{"post", "/service", "System", "Control Xray service", "Start, stop or restart managed Xray service.", "GenericObject", "Object"},
		{"post", "/compat/stop-ruopenray", "System", "Stop RuOpenRay mode", "Disables RuOpenRay interception and stops managed Xray without deleting third-party services.", "", "Object"},
		{"get", "/compat/status", "Compatibility", "Get third-party compatibility status", "Reports detected AdGuard Home and B4 services with safe web links.", "", "Object"},
		{"post", "/compat/b4", "Compatibility", "Control B4 service", "Starts, stops, restarts, enables, disables or clears B4 tables on the router.", "GenericObject", "Object"},
		{"post", "/compat/b4/connect", "Compatibility", "Connect local B4 API", "Validates loopback URL and credentials before storing them privately. Password is never returned. Empty password preserves it only for the same URL and username; clearCredentials removes it.", "GenericObject", "Object"},
		{"post", "/compat/b4/api", "Compatibility", "Manage B4 sets and API actions", "Actions: check-domain (domain), set-enabled (id, revision, enabled), add-domain (id, revision, domain), remove-domain (id, revision, domain), reset-metrics, check-updates, update (optional version), restart-api. Set edits preserve methods and require optimistic revision checking; active edits undergo compatibility preflight.", "GenericObject", "Object"},
		{"post", "/compat/b4/direct", "Compatibility", "Control opt-in direct-b4 NFQUEUE", "enabled=true requires a live B4 NFQUEUE engine, external firewall mode and a prepared direct-b4 freedom outbound in active Xray configuration. Own table captures only marked TCP 80/443 and UDP 443 and their replies, with queue bypass; UDP 443 switches automatically from 9-packet limit to unlimited when any active B4 set uses udp.mode drop or reject. enabled=false removes only this table.", "GenericObject", "Object"},
		{"get", "/amnezia/status", "AmneziaWG", "Get AmneziaWG status", "Detects awg/wg interfaces, service state, routes and the future RuOpenRay split-routing plan.", "", "Object"},
		{"get", "/amnezia/config", "AmneziaWG", "Get saved AmneziaWG client config", "Returns the saved client config for editing.", "", "Object"},
		{"post", "/amnezia/config", "AmneziaWG", "Save AmneziaWG client config", "Validates and stores an AmneziaWG client config without starting the tunnel.", "GenericObject", "Object"},
		{"post", "/amnezia/config/delete", "AmneziaWG", "Delete saved AmneziaWG client config", "", "", "Object"},
		{"post", "/amnezia/profile/load", "AmneziaWG", "Load AmneziaWG profile", "Loads a saved profile config into the editor.", "GenericObject", "Object"},
		{"post", "/amnezia/profile/activate", "AmneziaWG", "Activate AmneziaWG profile", "Copies a saved profile to the active client config without starting the tunnel.", "GenericObject", "Object"},
		{"post", "/amnezia/profile/pool", "AmneziaWG", "Save AmneziaWG profile pool", "Stores selected AmneziaWG profiles, balancing strategy and Xray integration mode.", "GenericObject", "Object"},
		{"post", "/amnezia/policy", "AmneziaWG", "Save direct AmneziaWG policy rules", "Stores routing-section rules that bypass Xray and target AmneziaWG policy routing.", "GenericObject", "Object"},
		{"post", "/amnezia/policy/apply", "AmneziaWG", "Apply AmneziaWG policy routing", "Adds concrete IPv4/CIDR AWG rules to the managed RuOpenRay nftables chain and prepares route table 5200. Does not restart Xray.", "GenericObject", "Object"},
		{"post", "/amnezia/policy/rollback", "AmneziaWG", "Rollback AmneziaWG policy routing", "Removes the AWG bypass from the managed RuOpenRay nftables chain without deleting saved rules.", "GenericObject", "Object"},
		{"post", "/amnezia/profile/delete", "AmneziaWG", "Delete AmneziaWG profile", "", "GenericObject", "Object"},
		{"post", "/amnezia/preflight", "AmneziaWG", "Check AmneziaWG preflight", "Validates config, tools, kernel module and route safety without changing the system.", "GenericObject", "Object"},
		{"post", "/amnezia/prepare", "AmneziaWG", "Prepare AmneziaWG plan", "Dry-run preparation for future AmneziaWG routing. Does not start tunnel or change firewall.", "GenericObject", "Object"},
		{"post", "/amnezia/userspace/prepare", "AmneziaWG", "Prepare userspace AmneziaWG backend", "Downloads amneziawg-go from an explicit HTTPS URL after mandatory SHA-256 verification, or returns a dry-run plan. Does not start tunnel or change firewall.", "GenericObject", "Object"},
		{"post", "/amnezia/start", "AmneziaWG", "Start managed AmneziaWG interface", "Starts only RuOpenRay-managed AmneziaWG interface and route table. Does not change main default route.", "GenericObject", "Object"},
		{"post", "/amnezia/stop", "AmneziaWG", "Stop managed AmneziaWG interface", "Stops only RuOpenRay-managed AmneziaWG interface, userspace pid and route table.", "GenericObject", "Object"},

		{"get", "/config", "Config", "Get active Xray config", "Returns parsed /etc/xray/config.json.", "", "Object"},
		{"get", "/config/draft", "Config", "Get config draft", "Returns draft revision plus activeConfig and activeRevision from one protected snapshot. May return 409 while a mutation is running.", "", "Object"},
		{"post", "/config/draft", "Config", "Save config draft", "Requires expectedRevision from GET; empty string creates a new draft. Returns 409 on conflict and 428 when the precondition is missing.", "GenericObject", "Object"},
		{"delete", "/config/draft", "Config", "Clear config draft", "Requires JSON expectedRevision. A stale delete returns 409 and preserves the newer draft.", "GenericObject", "OkResponse"},
		{"post", "/config/test", "Config", "Validate config", "Runs Xray config validation and RuOpenRay geo/routing checks.", "ConfigRequest", "Object"},
		{"post", "/config/analyze", "Config", "Analyze config", "Returns a UI-oriented analysis of routes, outbounds, DNS and inbounds.", "ConfigRequest", "Object"},
		{"post", "/config/apply", "Config", "Apply config", "Validates, backs up and writes the config. Rule-list-only changes can use the local RoutingService without restart; other changes or unavailable preflight use the regular restart. Hot RPC failures restore the previous rules and config. Optional unique operationId correlates read-only progress; reusing a retained ID returns 409 with duplicate=true. Responses include operationId, progress and restart.mode (hot-routing or restart).", "ConfigApplyRequest", "Object"},
		{"post", "/config/routing-api", "Config", "Prepare local routing API", "Returns config with RoutingService on an existing loopback API or a new 127.0.0.1:10086 listener. Does not write a draft, active config or restart services. Client must use revision-guarded draft/apply endpoints to activate it once.", "ConfigRequest", "Object"},
		{"get", "/config/apply-progress", "Config", "Get apply progress", "Authenticated read-only progress; remains available while the single apply POST holds the mutation lock. Unknown operations return 404; terminal records are retained for up to 30 minutes, with a maximum of 16 records.", "", "ConfigApplyProgress"},

		{"get", "/firewall/status", "Firewall", "Get interception status", "Current RuOpenRay nftables/firewall, policy routing and LAN interception state.", "", "Object"},
		{"get", "/firewall/map", "Firewall", "Get nftables map", "Authenticated read-only nftables JSON snapshot: chains, priorities, ordered rules, counters and jump/goto targets. Set contents are omitted. Cached for 3 seconds; bounded to 8 MiB and 6 seconds. This is not a live packet trace or a verdict simulator.", "", "Object"},
		{"get", "/firewall/snapshot", "Firewall", "Get rollback snapshot", "Captures enough firewall/DNS state for setup rollback.", "", "Object"},
		{"post", "/firewall/preview", "Firewall", "Preview interception changes", "Returns commands and warnings without changing firewall.", "GenericObject", "Object"},
		{"post", "/firewall/apply", "Firewall", "Apply interception", "Applies RuOpenRay transparent proxy/firewall mode after compatibility preflight.", "GenericObject", "Object"},
		{"post", "/firewall/disable", "Firewall", "Disable interception", "Removes RuOpenRay-owned interception rules.", "", "Object"},
		{"post", "/firewall/restore", "Firewall", "Restore firewall snapshot", "Restores firewall/DNS state captured earlier.", "GenericObject", "Object"},

		{"get", "/dns/diagnostics", "DNS", "Get DNS diagnostics", "Reports dnsmasq, Xray DNS inbound/outbound, ports and AdGuard compatibility.", "", "Object"},
		{"get", "/dns/adguard", "DNS", "Get AdGuard integration", "Returns protection, upstreams, response statistics in ms, real-client LAN DNAT status and managed VPN bootstrap domains. Credentials are never returned.", "", "Object"},
		{"post", "/dns/adguard", "DNS", "Manage local AdGuard", "Configure loopback API, sync bootstrap, toggle protection, domain exceptions, or LAN real-client DNAT (action: client-redirect). upstream-check measures 1-8 public-IP HTTPS upstreams without applying them; upstream-save validates them in AdGuard and requires baseUpstreams matching upstreamSnapshot. Domain routes and other DNS settings are preserved.", "GenericObject", "Object"},
		{"post", "/dns/check", "DNS", "Check DNS server", "Tests DNS resolution through a selected DNS server.", "GenericObject", "Object"},
		{"get", "/dns/lan-upstream", "DNS", "Get LAN DNS mode", "Shows current dnsmasq upstream mode and Xray/AdGuard compatibility state.", "", "Object"},
		{"post", "/dns/lan-upstream", "DNS", "Apply LAN DNS mode", "Applies LAN DNS mode: Xray, AdGuard after Xray, external DNS/Pi-hole or OpenWrt resolver.", "GenericObject", "Object"},

		{"get", "/routing/disabled", "Routing", "List disabled route rules", "", "", "Object"},
		{"post", "/routing/disabled", "Routing", "Save disabled route rules", "", "GenericObject", "Object"},
		{"post", "/routing/explain", "Routing", "Explain routing rule match", "Evaluates routing rules top-to-bottom for a domain or IP, including Go regexp, geosite/geoip/ext DAT lookups, uncertain earlier rules, and later shadowed matches.", "GenericObject", "Object"},
		{"get", "/routing/names", "Routing", "Get route names/groups", "", "", "Object"},
		{"post", "/routing/names", "Routing", "Save route names/groups", "", "GenericObject", "Object"},
		{"get", "/routing/presets", "Routing", "List route scenarios", "Returns built-in/local/Git scenarios with icons and source metadata.", "", "Object"},
		{"post", "/routing/presets", "Routing", "Save local route scenarios", "", "GenericObject", "Object"},
		{"post", "/routing/preset-sources/check", "Routing", "Check route scenario source", "Validates external scenario source URL.", "GenericObject", "Object"},
		{"post", "/routing/preset-sources", "Routing", "Add route scenario source", "", "GenericObject", "Object"},
		{"post", "/routing/preset-sources/update", "Routing", "Update route scenario sources", "", "GenericObject", "Object"},
		{"post", "/routing/preset-sources/delete", "Routing", "Delete route scenario source", "", "GenericObject", "Object"},
		{"post", "/routing/preset-sources/toggle", "Routing", "Enable or disable route scenario source", "", "GenericObject", "Object"},

		{"get", "/server-meta", "Servers", "Get server metadata", "Country, labels, active server and user metadata for outbounds.", "", "Object"},
		{"post", "/server-meta", "Servers", "Save server metadata", "", "GenericObject", "Object"},
		{"post", "/outbounds/check", "Servers", "Check outbound proxies", "Runs connectivity checks for one or more outbound tags.", "GenericObject", "Object"},
		{"post", "/outbounds/check-history/settings", "Servers", "Save outbound check history settings", "", "GenericObject", "Object"},
		{"get", "/subscriptions", "Servers", "Get subscriptions", "Subscription pools, candidates, selected servers and refresh schedule.", "", "Object"},
		{"post", "/subscriptions/pool", "Servers", "Save subscription pool", "", "GenericObject", "Object"},
		{"post", "/subscriptions/delete", "Servers", "Delete subscription pool", "", "GenericObject", "Object"},
		{"post", "/subscriptions/select", "Servers", "Select subscription candidate", "", "GenericObject", "Object"},
		{"post", "/subscriptions/check-candidate", "Servers", "Check subscription candidate", "", "GenericObject", "Object"},
		{"post", "/subscriptions/export", "Servers", "Export subscription candidates", "", "GenericObject", "Object"},
		{"post", "/subscriptions/refresh", "Servers", "Refresh subscription", "", "GenericObject", "Object"},
		{"post", "/subscriptions/refresh-all", "Servers", "Refresh all subscriptions", "", "GenericObject", "Object"},
		{"post", "/subscriptions/schedule", "Servers", "Save subscription auto-refresh schedule", "", "GenericObject", "Object"},
		{"post", "/subscriptions/fallback", "Servers", "Run subscription fallback", "", "GenericObject", "Object"},
		{"get", "/subscriptions/fallback-progress", "Servers", "Get fallback progress", "", "", "Object"},

		{"get", "/server-mode", "Server mode", "Get inbound server mode", "Returns saved Xray/AWG inbound server configuration, safety preflight, managed Xray summary and available outbounds.", "", "Object"},
		{"post", "/server-mode", "Server mode", "Save inbound server mode", "Stores server-mode settings without changing active Xray config.", "GenericObject", "Object"},
		{"post", "/server-mode/client", "Server mode", "Create server-mode client", "Generates a VLESS client UUID/email for a selected inbound.", "GenericObject", "Object"},
		{"post", "/server-mode/client/export", "Server mode", "Export server-mode client", "Builds a VLESS URI and Xray outbound JSON for a selected server-mode client.", "GenericObject", "Object"},
		{"post", "/server-mode/reality-key", "Server mode", "Generate Reality key pair", "Runs xray x25519 and returns private/public keys.", "", "Object"},
		{"post", "/server-mode/preview", "Server mode", "Preview server-mode Xray patch", "Builds managed inbound/routing changes and validates the resulting Xray config without writing it.", "GenericObject", "Object"},
		{"post", "/server-mode/apply", "Server mode", "Apply server-mode Xray patch", "Writes managed inbound/routing changes to active Xray config after preflight. Xray restart is skipped unless restart=true is passed.", "GenericObject", "Object"},
		{"get", "/server-mode/awg/status", "Server mode", "Get AmneziaWG runtime status", "Checks the managed OpenWrt service and every configured AmneziaWG server interface.", "", "Object"},
		{"post", "/server-mode/awg/keypair", "Server mode", "Generate AmneziaWG key pair", "Generates a clamped X25519 key pair for an AmneziaWG server or client. The pair is returned once and is not persisted by this endpoint.", "", "Object"},
		{"post", "/server-mode/awg/apply", "Server mode", "Apply AmneziaWG runtime", "Writes private setconf files, installs the managed OpenWrt service, configures isolated UCI zones and starts enabled AmneziaWG server interfaces after confirmation.", "GenericObject", "Object"},
		{"post", "/server-mode/awg/disable", "Server mode", "Disable AmneziaWG runtime", "Stops and disables the managed AmneziaWG service and removes its isolated UCI firewall zones.", "", "Object"},
		{"get", "/server-mode/security", "Server mode", "Get server-mode client policy report", "Shows generated client access policy: egress, LAN, router, DNS and risk hints.", "", "Object"},
		{"post", "/server-mode/security", "Server mode", "Preview server-mode client policy report", "Shows generated client access policy for an unsaved server-mode draft.", "GenericObject", "Object"},
		{"get", "/server-mode/firewall/status", "Server mode", "Get server-mode WAN firewall status", "Lists RuOpenRay-managed UCI firewall rules for inbound Xray/AWG server ports.", "", "Object"},
		{"post", "/server-mode/firewall/preview", "Server mode", "Preview server-mode WAN firewall", "Builds UCI firewall commands for enabled inbound server ports without applying them.", "GenericObject", "Object"},
		{"post", "/server-mode/firewall/apply", "Server mode", "Apply server-mode WAN firewall", "Backs up UCI firewall, replaces only RuOpenRay-managed server-mode rules and reloads firewall.", "GenericObject", "Object"},
		{"post", "/server-mode/firewall/disable", "Server mode", "Disable server-mode WAN firewall", "Backs up UCI firewall, removes only RuOpenRay-managed server-mode WAN rules and reloads firewall.", "GenericObject", "Object"},

		{"get", "/profiles", "Profiles", "List profiles", "", "", "Object"},
		{"post", "/profiles", "Profiles", "Save profile", "", "GenericObject", "Object"},
		{"get", "/profiles/get", "Profiles", "Get profile", "Query parameter: name.", "", "Object"},
		{"post", "/profiles/delete", "Profiles", "Delete profile", "", "GenericObject", "Object"},
		{"post", "/profiles/activate", "Profiles", "Activate profile", "", "GenericObject", "Object"},

		{"get", "/diagnostics", "Diagnostics", "Get diagnostics snapshot", "Router, Xray, DNS, B4, firewall and service diagnostics.", "", "Object"},
		{"get", "/diagnostics/package", "Diagnostics", "Download diagnostic package", "Returns a gzipped tar archive (.tar.gz) with sanitized config, status, command outputs and log tails.", "", "Gzip"},
		{"post", "/diagnostics/http-probe", "Diagnostics", "Run router HTTP probe", "", "GenericObject", "Object"},
		{"post", "/diagnostics/domain-probe", "Diagnostics", "Run domain proxy probe", "", "GenericObject", "Object"},
		{"post", "/diagnostics/tls-stability", "Diagnostics", "Compare repeated TLS 1.2/1.3 HTTPS requests", "Uses isolated SOCKS Xray processes and verifies certificates and up to 1 MiB of each response body. Compares direct, selected proxy and an optional fragment-free copy. Does not alter active configuration. target, tag, attempts (1-10), timeoutMs (1000-8000), compareFragment; per-route budget <=40s.", "GenericObject", "Object"},
		{"post", "/diagnostics/dpi-probe", "Diagnostics", "Run DPI/connectivity probe", "", "GenericObject", "Object"},
		{"get", "/domain-monitor", "Diagnostics", "Get live domain monitor", "Query parameter: limit. Combines Xray access/DNS logs, optional dnsmasq logread queries and AdGuard Home /control/querylog.", "", "Object"},
		{"post", "/domain-monitor", "Diagnostics", "Control live domain monitor", "Starts, stops or clears the monitor.", "GenericObject", "Object"},
		{"get", "/logs", "Diagnostics", "Read RuOpenRay logs", "Returns text/plain. Query parameters select log kind and line count.", "", "Text"},
		{"post", "/sni/scan", "Diagnostics", "Scan SNI proximity", "", "GenericObject", "Object"},
		{"get", "/dhcp/leases", "Diagnostics", "List DHCP leases", "", "", "Object"},

		{"get", "/geo/status", "Geo", "Get geodata status", "", "", "Object"},
		{"get", "/geo/catalog", "Geo", "Read geodata catalog", "Query parameters: kind, code, full, file.", "", "Object"},
		{"post", "/geo/catalog", "Geo", "Save geodata catalog category", "", "GenericObject", "Object"},
		{"post", "/geo/audit", "Geo", "Audit geodata/rules", "", "GenericObject", "Object"},
		{"post", "/geo/sources", "Geo", "Save custom geodata sources", "", "GenericObject", "Object"},
		{"post", "/geo/preset-overrides", "Geo", "Save geodata preset overrides", "", "GenericObject", "Object"},
		{"post", "/geo/lists", "Geo", "Save user geo lists", "", "GenericObject", "Object"},
		{"post", "/geo/update", "Geo", "Update geodata", "", "GenericObject", "Object"},
		{"post", "/geo/upload", "Geo", "Upload geodata file", "multipart/form-data upload.", "MultipartForm", "Object"},
		{"get", "/geo/download", "Geo", "Download geodata file", "Query parameter: file.", "", "Binary"},
		{"post", "/geo/delete", "Geo", "Delete geodata file", "", "GenericObject", "Object"},
		{"post", "/geo/schedule", "Geo", "Save geodata update schedule", "", "GenericObject", "Object"},
		{"post", "/geo/cleanup", "Geo", "Cleanup geodata backups", "", "", "Object"},

		{"post", "/import", "Servers", "Import server link", "", "GenericObject", "Object"},
		{"post", "/import/preview", "Servers", "Preview import", "", "GenericObject", "Object"},
		{"post", "/import/subscription", "Servers", "Import subscription", "", "GenericObject", "Object"},

		{"get", "/settings/logging", "System", "Get logging settings", "Returns Xray log levels, access/error/DNS flags, RAM access.log flag (accessLogInRam) and rotation policy.", "", "Object"},
		{"post", "/settings/logging", "System", "Save logging settings", "Updates Xray logging settings including optional managed RAM access.log (/var/run/ruopenray-access.log) and rotation limits.", "GenericObject", "Object"},
		{"post", "/settings/logging/clear", "System", "Clear log files", "", "", "Object"},
		{"get", "/settings/service", "System", "Get service settings", "", "", "Object"},
		{"post", "/settings/service", "System", "Save service settings", "", "GenericObject", "Object"},
		{"post", "/settings/password", "Auth", "Change panel password", "", "GenericObject", "Object"},
		{"get", "/storage/report", "System", "Get storage report", "", "", "Object"},
		{"post", "/storage/cleanup", "System", "Cleanup storage", "", "GenericObject", "Object"},
		{"get", "/install/plan", "System", "Get install plan", "", "", "Object"},
		{"get", "/network/tcp-fast-open", "System", "Get TCP Fast Open status", "", "", "Object"},
		{"post", "/network/tcp-fast-open", "System", "Set TCP Fast Open", "", "GenericObject", "Object"},
		{"get", "/xray/stats", "System", "Get Xray traffic stats", "", "", "Object"},
		{"post", "/xray/stats/settings", "System", "Save Xray stats settings", "", "GenericObject", "Object"},
		{"post", "/xray/stats/reset", "System", "Reset Xray traffic stats", "", "", "Object"},
		{"get", "/core/releases", "System", "List Xray-core releases", "", "", "Object"},
		{"post", "/core/update", "System", "Update Xray-core", "", "GenericObject", "Object"},
		{"get", "/app/releases", "System", "Get RuOpenRay UI release", "", "", "Object"},
		{"post", "/app/update", "System", "Update RuOpenRay UI", "", "GenericObject", "Object"},
		{"post", "/backup", "Backups", "Create active config backup", "", "", "Object"},
		{"post", "/backup/full", "Backups", "Create full backup bundle", "", "", "Object"},
		{"get", "/backup/latest", "Backups", "Get latest backup", "", "", "Object"},
		{"post", "/backup/restore", "Backups", "Restore backup", "", "GenericObject", "Object"},
		{"post", "/backup/full/check", "Backups", "Verify a full backup", "Checks manifest, SHA-256, allowed paths and Xray configuration. path must be a ZIP inside the configured backup directory; does not restore files.", "GenericObject", "Object"},
		{"get", "/backup/full/download", "Backups", "Download a private full backup", "Authenticated attachment download. Query path must refer to a regular ZIP inside the configured backup directory. The archive contains secrets.", "", "Zip"},
		{"post", "/backup/full/restore", "Backups", "Restore a verified full backup offline", "Requires offline:true and stopped Xray/AdGuard processes. Creates a rollback archive before restoring files. Does not start services or reload network; restart services and apply UCI during a maintenance window.", "GenericObject", "Object"},
		{"get", "/metrics", "Diagnostics", "Get Prometheus metrics", "Prometheus text exposition metrics (supports admin or read-only token).", "", "Text"},
		{"post", "/mcp", "Diagnostics", "Read-only MCP JSON-RPC 2.0", "Model Context Protocol endpoint exposing strictly read-only router status, firewall, domain monitor, compatibility, and config analysis tools/resources (supports admin session or read-only token).", "GenericObject", "Object"},
		{"get", "/health/history", "Diagnostics", "Get outbound health history", "Per-outbound check history, uptime percentages, and recovery/degradation transitions.", "", "Object"},
		{"get", "/settings/readonly-token", "Auth", "Get read-only token status", "Returns status and prefix of the monitoring read-only token without exposing the secret.", "", "Object"},
		{"post", "/settings/readonly-token", "Auth", "Generate or revoke read-only token", "Creates or revokes a read-only integration token (action=generate|revoke).", "GenericObject", "Object"},
		{"get", "/settings/tls", "Settings", "Get built-in HTTPS/TLS status", "Reports active scheme, UCI tls_enabled setting, and certificate source.", "", "Object"},
		{"post", "/settings/tls", "Settings", "Save built-in HTTPS/TLS setting to UCI", "Validates optional custom cert/key paths and persists tls_enabled to OpenWrt UCI.", "GenericObject", "Object"},
		{"get", "/events/logs", "Diagnostics", "Stream live logs (SSE)", "Server-Sent Events stream for Xray logs.", "", "EventStream"},
		{"get", "/events/domain-monitor", "Diagnostics", "Stream domain monitor (SSE)", "Server-Sent Events stream for live domain monitor updates.", "", "EventStream"},
		{"get", "/auth/sessions", "Auth", "List active sessions", "Returns metadata for active panel sessions without exposing raw session tokens.", "", "Object"},
		{"post", "/auth/sessions/revoke-all", "Auth", "Revoke active sessions", "Revokes all sessions or all sessions except the current one (keepCurrent=true|false).", "GenericObject", "Object"},
		{"get", "/audit-log", "Auth", "Get administrative audit log", "Returns recent administrative actions, logins, settings changes, and failover switches.", "", "Object"},
		{"get", "/backup/portable", "Backups", "Export portable JSON state bundle", "Exports routing metadata and settings. Query includeSecrets=1 adds Xray config, profiles, subscriptions and integration credentials.", "", "Object"},
		{"post", "/backup/portable/preview", "Backups", "Preview portable JSON restore diff", "Validates bundle format and Xray config and computes a structured diff without writing to disk.", "GenericObject", "Object"},
		{"post", "/backup/portable/restore", "Backups", "Restore portable JSON state bundle", "Validates Xray config, creates safety backup, and selectively restores components while preserving existing secrets if redacted.", "GenericObject", "Object"},
		{"get", "/settings/failover", "System", "Get failover watchdog settings and status", "Returns failover watchdog configuration and live consecutive failure / switch counters.", "", "Object"},
		{"post", "/settings/failover", "System", "Save failover watchdog settings", "Updates opt-in tunnel failover watchdog interval, failure threshold, cooldown, target pool tag, and low-disk alert threshold.", "GenericObject", "Object"},
		{"get", "/settings/notifications", "System", "Get notification settings", "Returns notification channel settings with secret tokens redacted (hasTelegramToken / hasWebhookToken).", "", "Object"},
		{"post", "/settings/notifications", "System", "Save notification settings", "Configures Telegram, ntfy, or generic webhook alerts; secrets are encrypted at rest with AES-256-GCM.", "GenericObject", "Object"},
		{"post", "/settings/notifications/test", "System", "Send test notification", "Sends a test alert through the configured notification provider.", "", "Object"},
		{"get", "/backup/history", "Backups", "List config revision history", "Returns up to 20 recent Xray JSON config backups sorted newest-first with rule and outbound counts.", "", "Object"},
		{"get", "/devices/registry", "Routing", "List named LAN devices", "Returns custom names, icons, and notes persisted for LAN devices.", "", "Object"},
		{"post", "/devices/registry", "Routing", "Upsert named LAN device", "Saves or updates a LAN device alias, icon, and note keyed by MAC or IPv4.", "GenericObject", "Object"},
		{"delete", "/devices/registry", "Routing", "Delete named LAN device", "Removes a custom LAN device alias from the registry.", "GenericObject", "Object"},
		{"post", "/dns/speedtest", "DNS", "Run DNS speed test", "Concurrently benchmarks DoH, DoT, and UDP DNS resolvers from the router and returns results sorted by latency.", "GenericObject", "Object"},
		{"get", "/warp", "Servers", "Get Cloudflare WARP status", "Returns sanitized Cloudflare WARP profile metadata and out-warp presence without exposing private keys.", "", "Object"},
		{"post", "/warp/register", "Servers", "Register Cloudflare WARP keys", "Generates an X25519 keypair, registers a Cloudflare WARP profile, and returns the out-warp draft.", "GenericObject", "Object"},
		{"post", "/warp/config", "Servers", "Save Cloudflare WARP settings", "Updates or imports Cloudflare WARP endpoint, MTU, dialerProxy chaining, or WireGuard keys.", "GenericObject", "Object"},
		{"post", "/warp/outbound-draft", "Servers", "Build out-warp Xray outbound draft", "Builds an Xray wireguard outbound (with optional dialerProxy chaining) for the saved WARP profile.", "GenericObject", "Object"},
		{"delete", "/warp", "Servers", "Remove Cloudflare WARP profile", "Deletes the saved Cloudflare WARP profile from router storage.", "", "Object"},
		{"get", "/diagnostics/doctor", "Diagnostics", "Run Router Health Doctor", "Runs 10 deterministic router checks (Xray, firewall, foreign TPROXY, DNS, geo, AmneziaWG mark, NTP clock, flash storage, password) with 1-click remediation hints.", "", "Object"},
		{"post", "/diagnostics/doctor/fix", "Diagnostics", "Apply safe 1-click Doctor fix", "Runs an allowlisted safe remediation action (fix:start-xray or fix:sync-ntp) and returns the refreshed Doctor report.", "GenericObject", "Object"},
		{"get", "/diagnostics/support-summary", "Diagnostics", "Get redacted Support Bundle JSON summary", "Returns a compact, redacted diagnostic JSON report suitable for pasting into chat or issue trackers without leaking secrets.", "", "Object"},
	}
}

func addOpenAPIEndpoint(paths map[string]any, endpoint apiEndpoint) {
	item, _ := paths[endpoint.path].(map[string]any)
	if item == nil {
		item = map[string]any{}
		paths[endpoint.path] = item
	}
	responses := map[string]any{
		"200": map[string]any{
			"description": "OK",
			"content":     openAPIResponseContent(endpoint.response),
		},
		"400": map[string]any{
			"description": "Bad request",
			"content":     openAPIJSONRef("ErrorResponse"),
		},
		"401": map[string]any{
			"description": "Unauthorized",
			"content":     openAPIJSONRef("ErrorResponse"),
		},
		"404": map[string]any{
			"description": "Not found",
			"content":     openAPIJSONRef("ErrorResponse"),
		},
		"500": map[string]any{
			"description": "Internal error",
			"content":     openAPIJSONRef("ErrorResponse"),
		},
	}
	if endpoint.method != "get" {
		responses["403"] = map[string]any{"description": "CSRF check failed", "content": openAPIJSONRef("ErrorResponse")}
		responses["413"] = map[string]any{"description": "Payload too large", "content": openAPIJSONRef("ErrorResponse")}
		if apiMutatesState(endpoint.path) {
			responses["409"] = map[string]any{"description": "Conflict or another mutation is in progress", "content": openAPIJSONRef("ErrorResponse")}
		}
	}
	switch endpoint.path {
	case "/firewall/map":
		responses["405"] = map[string]any{"description": "Method not allowed", "content": openAPIJSONRef("ErrorResponse")}
	case "/config/apply":
		responses["422"] = map[string]any{"description": "Validation failed", "content": openAPIJSONRef("ErrorResponse")}
	case "/config/draft", "/setup/snapshot":
		if endpoint.method != "get" {
			responses["428"] = map[string]any{"description": "Precondition required (missing expectedRevision)", "content": openAPIJSONRef("ErrorResponse")}
		}
	case "/login", "/sni/scan":
		responses["429"] = map[string]any{"description": "Rate limited or busy", "content": openAPIJSONRef("ErrorResponse")}
	}
	operation := map[string]any{
		"tags":        []string{endpoint.tag},
		"summary":     endpoint.summary,
		"description": endpoint.description,
		"responses":   responses,
	}
	if endpoint.path != "/version" && endpoint.path != "/openapi.json" && endpoint.path != "/login" && endpoint.path != "/app/update-ready" {
		operation["security"] = []map[string][]string{{"BearerAuth": {}}, {"SessionCookie": {}}}
	}
	if endpoint.request != "" {
		operation["requestBody"] = map[string]any{
			"required": true,
			"content":  openAPIRequestContent(endpoint.request),
		}
	}
	switch endpoint.path {
	case "/backup/full/download":
		operation["parameters"] = []map[string]any{{"name": "path", "in": "query", "required": true, "schema": map[string]string{"type": "string"}}}
	case "/config/apply-progress":
		operation["parameters"] = []map[string]any{{"name": "operationId", "in": "query", "required": true, "schema": map[string]any{"type": "string", "pattern": "^[A-Za-z0-9_-]{1,96}$"}}}
	case "/profiles/get":
		operation["parameters"] = []map[string]any{{"name": "name", "in": "query", "required": true, "schema": map[string]string{"type": "string"}}}
	case "/domain-monitor":
		if endpoint.method == "get" {
			operation["parameters"] = []map[string]any{{"name": "limit", "in": "query", "required": false, "schema": map[string]string{"type": "integer"}}}
		}
	case "/logs":
		operation["parameters"] = []map[string]any{
			{"name": "kind", "in": "query", "required": false, "schema": map[string]string{"type": "string"}},
			{"name": "lines", "in": "query", "required": false, "schema": map[string]string{"type": "integer"}},
			{"name": "q", "in": "query", "required": false, "schema": map[string]string{"type": "string"}},
			{"name": "level", "in": "query", "required": false, "schema": map[string]string{"type": "string"}},
			{"name": "sort", "in": "query", "required": false, "schema": map[string]string{"type": "string"}},
		}
	case "/geo/catalog":
		if endpoint.method == "get" {
			operation["parameters"] = []map[string]any{
				{"name": "kind", "in": "query", "required": false, "schema": map[string]string{"type": "string"}},
				{"name": "code", "in": "query", "required": false, "schema": map[string]string{"type": "string"}},
				{"name": "full", "in": "query", "required": false, "schema": map[string]string{"type": "boolean"}},
				{"name": "file", "in": "query", "required": false, "schema": map[string]string{"type": "string"}},
			}
		}
	case "/geo/download":
		operation["parameters"] = []map[string]any{{"name": "file", "in": "query", "required": true, "schema": map[string]string{"type": "string"}}}
	case "/app/releases":
		operation["parameters"] = []map[string]any{{"name": "channel", "in": "query", "required": false, "schema": map[string]string{"type": "string"}}}
	case "/subscriptions/fallback-progress":
		operation["parameters"] = []map[string]any{{"name": "tag", "in": "query", "required": false, "schema": map[string]string{"type": "string"}}}
	}
	item[endpoint.method] = operation
}

func openAPISchemas() map[string]any {
	return map[string]any{
		"OkResponse": map[string]any{
			"type":       "object",
			"properties": map[string]any{"ok": map[string]string{"type": "boolean"}},
		},
		"ErrorResponse": map[string]any{
			"type":       "object",
			"properties": map[string]any{"ok": map[string]string{"type": "boolean"}, "error": map[string]string{"type": "string"}},
		},
		"LoginRequest": map[string]any{
			"type":       "object",
			"required":   []string{"password"},
			"properties": map[string]any{"password": map[string]string{"type": "string"}, "remember": map[string]string{"type": "boolean"}},
		},
		"LoginResponse": map[string]any{
			"type":       "object",
			"properties": map[string]any{"ok": map[string]string{"type": "boolean"}, "token": map[string]string{"type": "string"}},
		},
		"VersionResponse": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"ok":         map[string]string{"type": "boolean"},
				"name":       map[string]string{"type": "string"},
				"apiVersion": map[string]string{"type": "string"},
				"appVersion": map[string]string{"type": "string"},
				"openapi":    map[string]string{"type": "string"},
				"auth":       map[string]string{"type": "object"},
			},
		},
		"ConfigRequest": map[string]any{
			"type":       "object",
			"properties": map[string]any{"config": map[string]string{"type": "object"}},
		},
		"ConfigApplyRequest": map[string]any{
			"type": "object", "required": []string{"config"},
			"properties": map[string]any{
				"config":                 map[string]string{"type": "object"},
				"expectedConfigRevision": map[string]string{"type": "string"},
				"expectedDraftRevision":  map[string]string{"type": "string"},
				"operationId":            map[string]string{"type": "string", "pattern": "^[A-Za-z0-9_-]{1,96}$"},
			},
		},
		"ConfigApplyProgress": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"ok":          map[string]string{"type": "boolean"},
				"operationId": map[string]string{"type": "string"},
				"active":      map[string]string{"type": "boolean"},
				"terminal":    map[string]string{"type": "boolean"},
				"stage":       map[string]any{"type": "string", "enum": append(append([]string{}, configApplyStages...), "complete", "failed")},
				"outcome":     map[string]any{"type": "string", "enum": []string{"", "healthy", "inconclusive", "rolled_back", "rollback_failed", "failed"}},
				"sequence":    map[string]string{"type": "integer"},
				"startedAt":   map[string]string{"type": "string", "format": "date-time"},
				"updatedAt":   map[string]string{"type": "string", "format": "date-time"},
				"stages": map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{
					"id":     map[string]any{"type": "string", "enum": configApplyStages},
					"status": map[string]any{"type": "string", "enum": []string{"pending", "running", "done", "failed", "skipped"}},
				}}},
			},
		},
		"GenericObject": map[string]string{"type": "object"},
		"Object":        map[string]string{"type": "object"},
	}
}

func openAPIRequestContent(schemaName string) map[string]any {
	if schemaName == "MultipartForm" {
		return map[string]any{
			"multipart/form-data": map[string]any{"schema": map[string]string{"type": "object"}},
		}
	}
	return openAPIJSONRef(schemaName)
}

func openAPIResponseContent(schemaName string) map[string]any {
	switch schemaName {
	case "Gzip":
		return map[string]any{"application/gzip": map[string]any{"schema": map[string]string{"type": "string", "format": "binary"}}}
	case "Zip":
		return map[string]any{"application/zip": map[string]any{"schema": map[string]string{"type": "string", "format": "binary"}}}
	case "Binary":
		return map[string]any{"application/octet-stream": map[string]any{"schema": map[string]string{"type": "string", "format": "binary"}}}
	case "Text":
		return map[string]any{"text/plain": map[string]any{"schema": map[string]string{"type": "string"}}}
	case "EventStream":
		return map[string]any{"text/event-stream": map[string]any{"schema": map[string]string{"type": "string"}}}
	default:
		return openAPIJSONRef(schemaName)
	}
}

func openAPIJSONRef(schemaName string) map[string]any {
	if schemaName == "" {
		schemaName = "Object"
	}
	return map[string]any{
		"application/json": map[string]any{
			"schema": map[string]string{"$ref": "#/components/schemas/" + schemaName},
		},
	}
}

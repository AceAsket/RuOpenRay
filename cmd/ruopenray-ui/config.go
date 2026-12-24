package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	rsystem "github.com/AceAsket/RuOpenRay/internal/system"
)

type appConfig struct {
	DataDir      string
	ProfilesDir  string
	BackupDir    string
	ActiveConfig string
	ServiceName  string
	GeoDir       string
	Host         string
	Port         string
	Password     string
	TLSEnabled   bool
	TLSCert      string
	TLSKey       string
}

type serverState struct {
	stopping             <-chan struct{}
	fallbackRunning      sync.Mutex
	monitorMu            sync.Mutex
	monitorOther         map[int]*integrationStatusCache
	resourceMu           sync.Mutex
	resources            map[string]any
	resourceAt           time.Time
	resourcePID          string
	cfg                  appConfig
	sessionsMu           sync.RWMutex
	draftMu              sync.Mutex
	setupSnapshotMu      sync.Mutex
	geoStaging           bool
	geoLiveDir           string
	geoPendingValidators map[string]geoHTTPValidator
	sessions             map[string]bool
	sessionUntil         map[string]time.Time
	sessionMeta          map[string]sessionMeta
	rememberKey          string
	sessionGeneration    sessionGeneration
	defaultPassChecked   string
	defaultPassIsDefault bool
	revokedMemory        map[string]time.Time
	revokedCache         map[string]time.Time
	revokedCacheLoaded   bool
	revokedCacheMod      time.Time
	loginMu              sync.Mutex
	loginAttempts        map[string]loginAttempt
	started              time.Time
	systemSampler        *rsystem.Sampler
	metricsMu            sync.Mutex
	prevXrayStats        map[string]uint64
	prevXrayStatsAt      time.Time
	coreVersionCache     map[string]any
	coreVersionAt        time.Time
	serviceCache         map[string]any
	serviceAt            time.Time
	xrayStatsCache       map[string]any
	xrayStatsAt          time.Time
	ipv6Cache            map[string]any
	ipv6CacheAt          time.Time
	b4StatusCache        integrationStatusCache
	amneziaStatusCache   integrationStatusCache
	logCache             map[string]logCacheEntry
	fallbackMu           sync.Mutex
	adguardMu            sync.Mutex
	backupMu             sync.Mutex
	tlsProbeMu           sync.Mutex
	backupPaths          map[string]string
	b4Mu                 sync.Mutex
	b4ControlMu          sync.Mutex
	b4Token              string
	b4LoginAfter         time.Time
	b4LoginKey           string
	fallbackProgress     map[string]any
	applyProgressMu      sync.Mutex
	applyProgress        map[string]*configApplyOperation
	applyProgressOrder   uint64
	firewallMapMu        sync.Mutex
	firewallMapCache     *firewallMapSnapshot
	firewallMapAt        time.Time

	firewallStatusCache    integrationStatusCache
	lanDnsStatusCache      integrationStatusCache
	storageReportCache     integrationStatusCache
	geoStatusCache         integrationStatusCache
	telemetryMu            sync.Mutex
	switchHistory          []switchHistoryEntry
	switchHistoryLoaded    bool
	switchHistoryErr       string
	flightEvents           []flightEvent
	flightEventsLoaded     bool
	flightEventsErr        string
	flightLastRAMSpike     time.Time
	flightLastKey          string
	flightLastAt           time.Time
	failoverManualGen      uint64
	conntrackScanMu        sync.Mutex
	conntrackSessionsMu    sync.Mutex
	sessionsPrevActive     map[string]compactSession
	sessionsClosed         []sessionEntry
	sessionsClosedHead     int
	sessionsClosedLen      int
	p2pLastDetectedKey     string
	p2pLastDetectedAt      time.Time
	domainMonitorCache1000 integrationStatusCache
	domainMonitorCache1200 integrationStatusCache
	logMaintMu             sync.Mutex
	dnsmasqLogQueriesMu    sync.Mutex
	dnsmasqLogQueriesAt    time.Time
	dnsmasqLogQueriesVal   bool
	dnsmasqLogQueriesSet   bool
	serviceSettingsMu      sync.Mutex
	serviceSettingsGen     uint64
	serviceSettingsCache   map[string]any
	serviceSettingsAt      time.Time
	appReleaseMu           sync.Mutex
	appReleaseCache        map[string]cachedAppRelease

	subscriptionChecksMu     sync.Mutex
	outboundChecksMu         sync.Mutex
	readOnlyMu               sync.RWMutex
	readOnlyLoaded           bool
	readOnlyMod              time.Time
	readOnlyRecord           *readOnlyTokenRecord
	sseMu                    sync.Mutex
	sseClients               int
	auditMu                  sync.Mutex
	auditMemory              []auditEntry
	failoverMu               sync.Mutex
	failoverControlMu        sync.Mutex
	failoverGroups           map[string]groupHealth
	failoverConsecutiveFails int
	failoverSwitchesTotal    uint64
	failoverLastSwitchAt     time.Time
	failoverLastError        string
	failoverLastCheckAt      time.Time
	failoverLastOK           bool
	notifyMu                 sync.Mutex
	notifyLastSent           map[string]time.Time

	adguardQueryLogMu  sync.Mutex
	adguardQueryLogAt  time.Time
	adguardQueryLogRaw map[string]any
	adguardQueryLogURL string
	adguardQueryLogErr string

	adGuardConfigOverride string
}

type sessionMeta struct {
	ID        string `json:"id"`
	RemoteIP  string `json:"remoteIp"`
	UserAgent string `json:"userAgent"`
	CreatedAt string `json:"createdAt"`
	LastSeen  string `json:"lastSeen"`
	Remember  bool   `json:"remember"`
}

func (s *serverState) addSession(token string) {
	s.addSessionMeta(token, "", "", false)
}

func (s *serverState) addSessionMeta(token, remoteIP, userAgent string, remember bool) {
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	if s.sessions == nil {
		s.sessions = map[string]bool{}
	}
	if !remember {
		s.sessions[token] = true
	}
	if s.sessionUntil == nil {
		s.sessionUntil = map[string]time.Time{}
	}
	if s.sessionMeta == nil {
		s.sessionMeta = map[string]sessionMeta{}
	}
	now := time.Now()
	for key, until := range s.sessionUntil {
		if now.After(until) {
			delete(s.sessionUntil, key)
			delete(s.sessions, key)
			delete(s.sessionMeta, key)
		}
	}
	for len(s.sessions) > 1024 {
		for key := range s.sessions {
			if key == token {
				continue
			}
			delete(s.sessions, key)
			delete(s.sessionUntil, key)
			delete(s.sessionMeta, key)
			break
		}
	}
	if remember {
		s.sessionUntil[token] = now.Add(rememberSessionTTL)
	} else {
		s.sessionUntil[token] = now.Add(12 * time.Hour)
	}
	ua := strings.TrimSpace(userAgent)
	if len(ua) > 96 {
		ua = ua[:96]
	}
	id := draftRevision([]byte(token))
	if len(id) > 12 {
		id = id[:12]
	}
	nowStr := now.UTC().Format(time.RFC3339)
	s.sessionMeta[token] = sessionMeta{
		ID:        id,
		RemoteIP:  remoteIP,
		UserAgent: ua,
		CreatedAt: nowStr,
		LastSeen:  nowStr,
		Remember:  remember,
	}
}

func (s *serverState) touchSession(token, remoteIP, userAgent string) {
	if token == "" {
		return
	}
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	if s.sessionMeta == nil {
		s.sessionMeta = map[string]sessionMeta{}
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)
	meta, ok := s.sessionMeta[token]
	if !ok {
		id := draftRevision([]byte(token))
		if len(id) > 12 {
			id = id[:12]
		}
		ua := strings.TrimSpace(userAgent)
		if len(ua) > 96 {
			ua = ua[:96]
		}
		meta = sessionMeta{
			ID:        id,
			RemoteIP:  remoteIP,
			UserAgent: ua,
			CreatedAt: nowStr,
			Remember:  strings.HasPrefix(token, "remember."),
		}
	}
	meta.LastSeen = nowStr
	if remoteIP != "" {
		meta.RemoteIP = remoteIP
	}
	s.sessionMeta[token] = meta
}

func (s *serverState) listActiveSessions(currentToken string) []map[string]any {
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	now := time.Now()
	out := make([]map[string]any, 0, len(s.sessionMeta))
	for tok, meta := range s.sessionMeta {
		if until, limited := s.sessionUntil[tok]; limited && now.After(until) {
			delete(s.sessionUntil, tok)
			delete(s.sessions, tok)
			delete(s.sessionMeta, tok)
			continue
		}
		if !meta.Remember && !s.sessions[tok] {
			delete(s.sessionMeta, tok)
			continue
		}
		out = append(out, map[string]any{
			"id":        meta.ID,
			"remoteIp":  meta.RemoteIP,
			"userAgent": meta.UserAgent,
			"createdAt": meta.CreatedAt,
			"lastSeen":  meta.LastSeen,
			"remember":  meta.Remember,
			"current":   tok == currentToken,
		})
	}
	return out
}

func (s *serverState) hasSession(token string) bool {
	s.sessionsMu.RLock()
	defer s.sessionsMu.RUnlock()
	until, limited := s.sessionUntil[token]
	return s.sessions != nil && s.sessions[token] && (!limited || time.Now().Before(until))
}

func (s *serverState) clearSessions() {
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	s.sessions = map[string]bool{}
	s.sessionUntil = map[string]time.Time{}
	s.sessionMeta = map[string]sessionMeta{}
}

func (s *serverState) sessionCount() int {
	s.sessionsMu.RLock()
	defer s.sessionsMu.RUnlock()
	return len(s.sessions)
}

func getenv(names []string, fallback string) string {
	for _, name := range names {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			return value
		}
	}
	return fallback
}

func loadAppConfig() appConfig {
	options := appUCIOptions()
	fallback := func(key, value string) string {
		if option := strings.TrimSpace(options[key]); option != "" {
			return option
		}
		return value
	}
	cfg := appConfig{
		DataDir:      getenv([]string{"RUOPENRAY_DATA_DIR", "OPENRAY_DATA_DIR"}, fallback("data_dir", "data")),
		ServiceName:  getenv([]string{"RUOPENRAY_XRAY_SERVICE", "OPENRAY_XRAY_SERVICE"}, fallback("xray_service", "xray")),
		GeoDir:       getenv([]string{"RUOPENRAY_GEO_DIR", "OPENRAY_GEO_DIR"}, fallback("geo_dir", "")),
		Host:         getenv([]string{"RUOPENRAY_HOST", "OPENRAY_HOST"}, fallback("host", "127.0.0.1")),
		Port:         getenv([]string{"RUOPENRAY_PORT", "OPENRAY_PORT"}, fallback("port", "9090")),
		Password:     getenv([]string{"RUOPENRAY_PASSWORD", "RUOPENRAY_TOKEN", "OPENRAY_PASSWORD", "OPENRAY_TOKEN"}, fallback("password", "")),
		ActiveConfig: getenv([]string{"RUOPENRAY_ACTIVE_CONFIG", "OPENRAY_ACTIVE_CONFIG"}, fallback("active_config", "")),
		ProfilesDir:  getenv([]string{"RUOPENRAY_PROFILES_DIR", "OPENRAY_PROFILES_DIR"}, ""),
		BackupDir:    getenv([]string{"RUOPENRAY_BACKUP_DIR", "OPENRAY_BACKUP_DIR"}, fallback("backup_dir", "")),
		TLSEnabled:   parseBoolEnv(getenv([]string{"RUOPENRAY_TLS_ENABLED"}, fallback("tls_enabled", "0"))),
		TLSCert:      getenv([]string{"RUOPENRAY_TLS_CERT"}, fallback("tls_cert", "")),
		TLSKey:       getenv([]string{"RUOPENRAY_TLS_KEY"}, fallback("tls_key", "")),
	}
	if cfg.ActiveConfig == "" {
		cfg.ActiveConfig = filepath.Join(cfg.DataDir, "config.json")
	}
	if cfg.ProfilesDir == "" {
		cfg.ProfilesDir = filepath.Join(cfg.DataDir, "profiles")
	}
	if cfg.BackupDir == "" {
		cfg.BackupDir = filepath.Join(cfg.DataDir, "backups")
	}
	if cfg.GeoDir == "" {
		cfg.GeoDir = defaultGeoDir()
	}
	return cfg
}

func parseBoolEnv(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func defaultGeoDir() string {
	for _, candidate := range []string{"/usr/share/xray", "/usr/local/share/xray"} {
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate
		}
	}
	return "/usr/share/xray"
}

func (s *serverState) ensureData() error {
	if err := os.MkdirAll(s.cfg.ProfilesDir, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(s.cfg.BackupDir, 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(s.cfg.ActiveConfig); err == nil {
		return s.prepareActiveLogFiles()
	}
	if err := os.MkdirAll(filepath.Dir(s.cfg.ActiveConfig), 0o755); err != nil {
		return err
	}
	body, _ := json.MarshalIndent(defaultConfig(), "", "  ")
	if err := os.WriteFile(s.cfg.ActiveConfig, body, 0o600); err != nil {
		return err
	}
	if err := s.prepareActiveLogFiles(); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(s.cfg.ProfilesDir, "default.json"), body, 0o600); err != nil {
		return err
	}
	return s.writeActiveProfileName("default")
}

func defaultConfig() map[string]any {
	return map[string]any{
		"log": map[string]any{"loglevel": "warning"},
		"inbounds": []any{map[string]any{
			"tag": "socks-in", "port": 10808, "listen": "127.0.0.1", "protocol": "socks",
			"settings": map[string]any{"udp": true},
		}},
		"outbounds": []any{
			map[string]any{"tag": "direct", "protocol": "freedom"},
			map[string]any{"tag": "block", "protocol": "blackhole"},
		},
		"routing": map[string]any{"domainStrategy": "AsIs", "rules": []any{}},
	}
}

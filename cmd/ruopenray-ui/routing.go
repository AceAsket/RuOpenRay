package main

import (
	"crypto/tls"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	rrouting "github.com/AceAsket/RuOpenRay/internal/routing"
)

func (s *serverState) disabledRouteRulesPath() string {
	return filepath.Join(s.cfg.DataDir, "disabled-routes.json")
}

func (s *serverState) disabledRouteRules() []map[string]any {
	return rrouting.LoadDisabledRules(s.disabledRouteRulesPath())
}

func (s *serverState) saveDisabledRouteRules(payload map[string]any) map[string]any {
	raw, valid := payload["rules"].([]any)
	if !valid {
		return map[string]any{"ok": false, "error": "rules должен быть массивом"}
	}
	rules, err := rrouting.SaveDisabledRules(s.disabledRouteRulesPath(), raw)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	return map[string]any{"ok": true, "rules": rules}
}

func routerHTTPProbe(payload map[string]any) map[string]any {
	rawURL := strings.TrimSpace(fmt.Sprint(payload["url"]))
	if rawURL == "" || rawURL == "<nil>" {
		rawURL = "https://www.gstatic.com/generate_204"
	}
	if _, err := validateExternalURL(rawURL, false); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	timeoutSeconds := 8
	if rawTimeout := strings.TrimSpace(fmt.Sprint(payload["timeout"])); rawTimeout != "" && rawTimeout != "<nil>" {
		if parsedTimeout, err := strconv.Atoi(rawTimeout); err == nil {
			timeoutSeconds = parsedTimeout
		}
	}
	if timeoutSeconds < 2 {
		timeoutSeconds = 2
	}
	if timeoutSeconds > 30 {
		timeoutSeconds = 30
	}
	timeout := time.Duration(timeoutSeconds) * time.Second
	client, cleanup := newSafeExternalHTTPClient(timeout, false, nil)
	defer cleanup()
	if boolPayload(payload, "insecure", false) {
		client.Transport.(*http.Transport).TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	} // Explicit opt-in for this probe only.
	resp, err := client.Get(rawURL)
	if err != nil {
		return map[string]any{"ok": false, "stderr": err.Error(), "error": err.Error(), "tool": "http"}
	}
	defer resp.Body.Close()
	code := strconv.Itoa(resp.StatusCode)
	return map[string]any{"ok": true, "url": rawURL, "status": code, "stdout": code, "code": 0, "tool": "http"}
}

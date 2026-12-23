package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
)

type geoHTTPValidator struct {
	URL          string `json:"url"`
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"lastModified,omitempty"`
	SHA256       string `json:"sha256,omitempty"`
}

func (s *serverState) geoHTTPValidatorsPath() string {
	return filepath.Join(s.cfg.DataDir, "geo-http-validators.json")
}

func (s *serverState) loadGeoHTTPValidators() map[string]geoHTTPValidator {
	body, err := os.ReadFile(s.geoHTTPValidatorsPath())
	if err != nil {
		return map[string]geoHTTPValidator{}
	}
	var out map[string]geoHTTPValidator
	if err := json.Unmarshal(body, &out); err != nil || out == nil {
		log.Print("geo_http_cache: invalid validator cache JSON")
		return map[string]geoHTTPValidator{}
	}
	return out
}

func (s *serverState) saveGeoHTTPValidators(validators map[string]geoHTTPValidator) error {
	if s.cfg.DataDir == "" {
		return nil
	}
	if err := os.MkdirAll(s.cfg.DataDir, 0o700); err != nil {
		return err
	}
	body, err := json.MarshalIndent(validators, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.geoHTTPValidatorsPath(), body, 0o600)
}

func (s *serverState) geoValidatorForDownload(name, downloadURL string) (*geoHTTPValidator, bool) {
	if s.cfg.DataDir == "" || name == "" || downloadURL == "" {
		return nil, false
	}
	validators := s.loadGeoHTTPValidators()
	v, ok := validators[name]
	if !ok || v.URL != downloadURL || v.SHA256 == "" || (v.ETag == "" && v.LastModified == "") {
		return nil, false
	}
	liveDir := s.geoLiveDir
	if liveDir == "" {
		if s.geoStaging {
			return nil, false
		}
		liveDir = s.cfg.GeoDir
	}
	sha, err := regularFileSHA(filepath.Join(liveDir, name))
	if err != nil || sha != v.SHA256 {
		return nil, false
	}
	return &v, true
}

func (s *serverState) recordGeoPendingValidator(name string, v geoHTTPValidator) {
	if name == "" || v.URL == "" || v.SHA256 == "" || (v.ETag == "" && v.LastModified == "") {
		return
	}
	if s.geoStaging {
		if s.geoPendingValidators == nil {
			s.geoPendingValidators = map[string]geoHTTPValidator{}
		}
		s.geoPendingValidators[name] = v
		return
	}
	validators := s.loadGeoHTTPValidators()
	validators[name] = v
	if err := s.saveGeoHTTPValidators(validators); err != nil {
		log.Printf("geo_http_cache: save failed: %v", err)
	}
}

func (s *serverState) commitGeoPendingValidators(updates map[string]geoHTTPValidator) {
	if len(updates) == 0 {
		return
	}
	validators := s.loadGeoHTTPValidators()
	for name, v := range updates {
		validators[name] = v
	}
	if err := s.saveGeoHTTPValidators(validators); err != nil {
		log.Printf("geo_http_cache: commit failed: %v", err)
	}
}

func (s *serverState) geoUpdateSkipsUnusedGeoip(payload map[string]any) bool {
	if !boolPayload(payload, "skipUnusedGeoip", false) {
		return false
	}
	cfg, err := s.readActiveConfig()
	if err != nil {
		return false
	}
	routing, _ := cfg["routing"].(map[string]any)
	for _, raw := range asArray(routing["rules"]) {
		rule, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		for _, value := range asArray(rule["ip"]) {
			ref := strings.ToLower(strings.TrimSpace(fmt.Sprint(value)))
			if strings.HasPrefix(ref, "geoip:") {
				return false
			}
		}
	}
	if body, readErr := os.ReadFile(ruOpenRayFirewallNftPath); readErr == nil {
		meta := parseFirewallStatusMeta(string(body))
		for _, key := range []string{"directGeoip", "proxyGeoip", "killSwitchGeoip"} {
			if len(stringList(meta[key])) > 0 {
				return false
			}
		}
	} else if !os.IsNotExist(readErr) {
		return false
	}
	return true
}

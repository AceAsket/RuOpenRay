package main

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
)

func (s *serverState) sealSubscriptionURL(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if strings.HasPrefix(raw, secretBoxPrefix) {
		if _, err := s.decryptSecret(raw); err != nil {
			return "", err
		}
		return raw, nil
	}
	enc, err := s.encryptSecret(raw)
	if err != nil || !strings.HasPrefix(enc, secretBoxPrefix) {
		return "", errors.New("не удалось защитить URL подписки")
	}
	return enc, nil
}

// Called under the startup mutation lock. Preserve unknown fields and numeric precision.
func (s *serverState) migrateSubscriptionURLs() error {
	path := s.subscriptionStorePath()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var doc map[string]json.RawMessage
	if err = json.Unmarshal(data, &doc); err != nil {
		return err
	}
	if doc["pools"] == nil {
		return nil
	}
	var pools []map[string]json.RawMessage
	if err = json.Unmarshal(doc["pools"], &pools); err != nil {
		return err
	}
	changed := false
	for _, p := range pools {
		if p["url"] == nil {
			continue
		}
		var raw string
		if err = json.Unmarshal(p["url"], &raw); err != nil {
			return err
		}
		if raw == "" || strings.HasPrefix(raw, secretBoxPrefix) {
			continue
		}
		enc, e := s.sealSubscriptionURL(raw)
		if e != nil {
			return e
		}
		p["url"], _ = json.Marshal(enc)
		changed = true
	}
	if !changed {
		return nil
	}
	doc["pools"], err = json.Marshal(pools)
	if err != nil {
		return err
	}
	data, err = json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data, 0600)
}

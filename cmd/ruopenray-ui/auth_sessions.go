package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type loginAttempt struct {
	Count int
	Until time.Time
}

func (s *serverState) panelPassword() string {
	s.sessionsMu.RLock()
	defer s.sessionsMu.RUnlock()
	return s.cfg.Password
}

func (s *serverState) rememberSigningKey() (string, error) {
	return s.rememberSigningKeyFor(true)
}

func (s *serverState) rememberSigningKeyFor(create bool) (string, error) {
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	if s.cfg.DataDir == "" {
		return s.cfg.Password, nil
	} // In-memory embeddings/tests.
	if s.rememberKey == "" {
		path := filepath.Join(s.cfg.DataDir, "auth-signing-key")
		body, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			if !create {
				return "", err
			}
			if err = os.MkdirAll(s.cfg.DataDir, 0700); err != nil {
				return "", err
			}
			key := make([]byte, 32)
			if _, err = rand.Read(key); err != nil {
				return "", err
			}
			body = []byte(hex.EncodeToString(key))
			if err = writeFileAtomic(path, body, 0600); err != nil {
				return "", err
			}
		} else if err != nil {
			return "", err
		}
		decoded, err := hex.DecodeString(string(body))
		if err != nil || len(decoded) != 32 {
			return "", fmt.Errorf("Некорректный ключ авторизации")
		}
		s.rememberKey = string(body)
	}
	return s.rememberKey + ":" + s.cfg.Password, nil
}

func requestSessionToken(r *http.Request) string {
	if header := r.Header.Get("Authorization"); strings.HasPrefix(strings.ToLower(header), "bearer ") {
		return strings.TrimSpace(header[7:])
	}
	cookie, err := r.Cookie("openray_session")
	if err != nil {
		return ""
	}
	return cookie.Value
}

func (s *serverState) reloadAuthStateAfterRestore() {
	reloaded := loadAppConfig().Password
	s.sessionsMu.Lock()
	if reloaded != "" {
		s.cfg.Password = reloaded
	}
	s.rememberKey = ""
	s.revokedCache = nil
	s.revokedCacheLoaded = false
	s.revokedCacheMod = time.Time{}
	s.sessions = map[string]bool{}
	s.sessionUntil = map[string]time.Time{}
	s.sessionMeta = map[string]sessionMeta{}
	s.defaultPassChecked = ""
	s.sessionsMu.Unlock()
	s.readOnlyMu.Lock()
	s.readOnlyLoaded = false
	s.readOnlyRecord = nil
	s.readOnlyMod = time.Time{}
	s.readOnlyMu.Unlock()
}

func (s *serverState) revokedSessionsLocked() (map[string]time.Time, error) {
	if s.cfg.DataDir == "" {
		if s.revokedMemory == nil {
			s.revokedMemory = map[string]time.Time{}
		}
		return s.revokedMemory, nil
	}
	path := filepath.Join(s.cfg.DataDir, "auth-revoked.json")
	info, statErr := os.Stat(path)
	if os.IsNotExist(statErr) {
		s.revokedCache = map[string]time.Time{}
		s.revokedCacheLoaded = true
		s.revokedCacheMod = time.Time{}
		return s.revokedCache, nil
	}
	if statErr != nil {
		return nil, statErr
	}
	if s.revokedCacheLoaded && info.ModTime().Equal(s.revokedCacheMod) && s.revokedCache != nil {
		now := time.Now()
		for key, until := range s.revokedCache {
			if now.After(until) {
				delete(s.revokedCache, key)
			}
		}
		return s.revokedCache, nil
	}
	values := map[string]time.Time{}
	body, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		s.revokedCache = values
		s.revokedCacheLoaded = true
		s.revokedCacheMod = time.Time{}
		return values, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(body, &values); err != nil {
		return nil, err
	}
	if values == nil {
		return nil, fmt.Errorf("Некорректное хранилище отозванных сессий")
	}
	now := time.Now()
	for key, until := range values {
		if now.After(until) {
			delete(values, key)
		}
	}
	s.revokedCache = values
	s.revokedCacheLoaded = true
	s.revokedCacheMod = info.ModTime()
	return values, nil
}

func (s *serverState) sessionRevoked(token string) bool {
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	values, err := s.revokedSessionsLocked()
	return err != nil || time.Now().Before(values[draftRevision([]byte(token))])
}

func (s *serverState) revokeSession(token string) error {
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	if strings.HasPrefix(token, "remember.") {
		values, err := s.revokedSessionsLocked()
		if err != nil {
			return err
		}
		if len(values) >= 4096 {
			return fmt.Errorf("Лимит отозванных сессий; измените пароль для выхода всех устройств")
		}
		values[draftRevision([]byte(token))] = time.Now().Add(rememberSessionTTL)
		if s.cfg.DataDir != "" {
			path := filepath.Join(s.cfg.DataDir, "auth-revoked.json")
			body, _ := json.Marshal(values)
			if err = writeFileAtomic(path, body, 0600); err != nil {
				return err
			}
			s.revokedCache = values
			s.revokedCacheLoaded = true
			if info, statErr := os.Stat(path); statErr == nil {
				s.revokedCacheMod = info.ModTime()
			}
		}
	}
	delete(s.sessions, token)
	delete(s.sessionUntil, token)
	delete(s.sessionMeta, token)
	return nil
}

func (s *serverState) loginLimited(r *http.Request, failed bool, reset bool) bool {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	key, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		key = r.RemoteAddr
	}
	now := time.Now()
	if s.loginAttempts == nil {
		s.loginAttempts = map[string]loginAttempt{}
	}
	for address, attempt := range s.loginAttempts {
		if now.After(attempt.Until) {
			delete(s.loginAttempts, address)
		}
	}
	if reset {
		delete(s.loginAttempts, key)
		return false
	}
	attempt := s.loginAttempts[key]
	if attempt.Count >= 5 {
		return true
	}
	if failed {
		if len(s.loginAttempts) >= 256 && attempt.Count == 0 {
			return true
		}
		if attempt.Count == 0 {
			attempt.Until = now.Add(time.Minute)
		}
		attempt.Count++
		s.loginAttempts[key] = attempt
	}
	return false
}

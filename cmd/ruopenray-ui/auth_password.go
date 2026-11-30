package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	passwordHashPrefix     = "pbkdf2-sha256$"
	passwordHashIterations = 60000
	passwordSaltBytes      = 16
	passwordKeyBytes       = 32
)

type storedAuthRecord struct {
	Version      int    `json:"version"`
	PasswordHash string `json:"passwordHash"`
	UpdatedAt    string `json:"updatedAt"`
}

func pbkdf2SHA256(password, salt []byte, iter, keyLen int) []byte {
	prf := func(key, data []byte) []byte {
		mac := hmac.New(sha256.New, key)
		mac.Write(data)
		return mac.Sum(nil)
	}
	hashLen := sha256.Size
	numBlocks := (keyLen + hashLen - 1) / hashLen
	var buf [4]byte
	dk := make([]byte, 0, numBlocks*hashLen)
	u := make([]byte, hashLen)
	for block := 1; block <= numBlocks; block++ {
		binary.BigEndian.PutUint32(buf[:], uint32(block))
		mac := hmac.New(sha256.New, password)
		mac.Write(salt)
		mac.Write(buf[:])
		sum := mac.Sum(nil)
		copy(u, sum)
		t := make([]byte, hashLen)
		copy(t, u)
		for i := 1; i < iter; i++ {
			u = prf(password, u)
			for x := range t {
				t[x] ^= u[x]
			}
		}
		dk = append(dk, t...)
	}
	return dk[:keyLen]
}

func isPasswordHash(stored string) bool {
	return strings.HasPrefix(stored, passwordHashPrefix)
}

func hashPanelPassword(plain string) (string, error) {
	salt := make([]byte, passwordSaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	dk := pbkdf2SHA256([]byte(plain), salt, passwordHashIterations, passwordKeyBytes)
	return fmt.Sprintf("%s%d$%s$%s", passwordHashPrefix, passwordHashIterations, hex.EncodeToString(salt), hex.EncodeToString(dk)), nil
}

func verifyPasswordHash(stored, candidate string) bool {
	if stored == "" {
		return false
	}
	if !isPasswordHash(stored) {
		return subtle.ConstantTimeCompare([]byte(candidate), []byte(stored)) == 1
	}
	parts := strings.Split(stored, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations < 10000 || iterations > 1000000 {
		return false
	}
	salt, err := hex.DecodeString(parts[2])
	if err != nil || len(salt) < 8 || len(salt) > 64 {
		return false
	}
	expected, err := hex.DecodeString(parts[3])
	if err != nil || len(expected) != passwordKeyBytes {
		return false
	}
	actual := pbkdf2SHA256([]byte(candidate), salt, iterations, len(expected))
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

func (s *serverState) authRecordPath() string {
	return filepath.Join(s.cfg.DataDir, "auth.json")
}

func (s *serverState) readStoredPasswordHash() string {
	if s.cfg.DataDir == "" {
		return ""
	}
	body, err := os.ReadFile(s.authRecordPath())
	if err != nil {
		return ""
	}
	var record storedAuthRecord
	if json.Unmarshal(body, &record) != nil {
		return ""
	}
	if isPasswordHash(record.PasswordHash) {
		return record.PasswordHash
	}
	return ""
}

func (s *serverState) writeStoredPasswordHash(hashed string) error {
	if s.cfg.DataDir == "" || !isPasswordHash(hashed) {
		return nil
	}
	if err := os.MkdirAll(s.cfg.DataDir, 0o700); err != nil {
		return err
	}
	body, err := json.MarshalIndent(storedAuthRecord{
		Version:      1,
		PasswordHash: hashed,
		UpdatedAt:    time.Now().UTC().Format(time.RFC3339),
	}, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.authRecordPath(), body, 0o600)
}

func (s *serverState) verifyPanelPassword(candidate string) bool {
	return verifyPasswordHash(s.panelPassword(), candidate)
}

func (s *serverState) isDefaultPassword() bool {
	stored := s.panelPassword()
	if stored == "" {
		return false
	}
	s.sessionsMu.RLock()
	if s.defaultPassChecked == stored {
		res := s.defaultPassIsDefault
		s.sessionsMu.RUnlock()
		return res
	}
	s.sessionsMu.RUnlock()
	isDef := verifyPasswordHash(stored, "admin")
	s.sessionsMu.Lock()
	s.defaultPassChecked = stored
	s.defaultPassIsDefault = isDef
	s.sessionsMu.Unlock()
	return isDef
}

// migratePlaintextPasswordToHash upgrades a plaintext UCI password to PBKDF2-SHA256
// in auth.json and UCI so plaintext credentials do not remain on disk or in UCI backups.
// Explicit environment overrides (RUOPENRAY_PASSWORD) are left untouched in memory.
func (s *serverState) migratePlaintextPasswordToHash() {
	if s.cfg.DataDir == "" {
		return
	}
	envOverride := strings.TrimSpace(getenv([]string{"RUOPENRAY_PASSWORD", "RUOPENRAY_TOKEN", "OPENRAY_PASSWORD", "OPENRAY_TOKEN"}, ""))
	if envOverride != "" {
		return
	}
	current := s.panelPassword()
	if current == "" {
		if saved := s.readStoredPasswordHash(); saved != "" {
			s.sessionsMu.Lock()
			s.cfg.Password = saved
			s.sessionsMu.Unlock()
		}
		return
	}
	if isPasswordHash(current) {
		if s.readStoredPasswordHash() != current {
			_ = s.writeStoredPasswordHash(current)
		}
		return
	}
	hashed, err := hashPanelPassword(current)
	if err != nil {
		return
	}
	if err := s.writeStoredPasswordHash(hashed); err != nil {
		return
	}
	if runtime.GOOS != "windows" && commandExists("uci") {
		set := runTimeout(5*time.Second, "uci", "set", "ruopenray-ui.main.password="+hashed)
		if set["ok"] == true {
			commit := runTimeout(5*time.Second, "uci", "commit", "ruopenray-ui")
			if commit["ok"] == true {
				_ = os.Chmod("/etc/config/ruopenray-ui", 0o600)
				s.sessionsMu.Lock()
				s.cfg.Password = hashed
				s.sessionsMu.Unlock()
			}
		}
		return
	}
	s.sessionsMu.Lock()
	s.cfg.Password = hashed
	s.sessionsMu.Unlock()
}

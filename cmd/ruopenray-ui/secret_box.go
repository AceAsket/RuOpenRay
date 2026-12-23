package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const secretBoxPrefix = "enc:v1:"

func (s *serverState) secretBoxKey() ([]byte, error) {
	if s.cfg.DataDir == "" {
		return nil, nil
	}
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	path := filepath.Join(s.cfg.DataDir, "auth-signing-key")
	body, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		if err = os.MkdirAll(s.cfg.DataDir, 0o700); err != nil {
			return nil, err
		}
		raw := make([]byte, 32)
		if _, err = rand.Read(raw); err != nil {
			return nil, err
		}
		body = []byte(hex.EncodeToString(raw))
		if err = writeFileAtomic(path, body, 0o600); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if decoded, e := hex.DecodeString(strings.TrimSpace(string(body))); e != nil || len(decoded) != 32 {
		return nil, fmt.Errorf("Неверный ключ хранилища")
	}
	sum := sha256.Sum256([]byte("ruopenray-secret-box-v1:" + strings.TrimSpace(string(body))))
	return sum[:], nil
}

func (s *serverState) encryptSecret(plain string) (string, error) {
	if strings.HasPrefix(plain, secretBoxPrefix) {
		if _, err := s.decryptSecret(plain); err != nil {
			return "", err
		}
		return plain, nil
	}
	if plain == "" {
		return plain, nil
	}
	key, err := s.secretBoxKey()
	if err != nil || len(key) == 0 {
		if err == nil {
			err = fmt.Errorf("ключ шифрования недоступен")
		}
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return secretBoxPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

func (s *serverState) decryptSecret(stored string) (string, error) {
	if stored == "" || !strings.HasPrefix(stored, secretBoxPrefix) {
		return stored, nil
	}
	key, err := s.secretBoxKey()
	if err != nil || len(key) == 0 {
		return "", fmt.Errorf("ключ расшифровки секретов недоступен")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, secretBoxPrefix))
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", fmt.Errorf("повреждённый зашифрованный секрет")
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

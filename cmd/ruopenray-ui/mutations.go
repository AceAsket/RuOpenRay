package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

var mutationLocks sync.Map
var errMutationBusy = errors.New("Выполняется другая операция изменения настроек. Дождитесь её завершения и повторите запрос.")

func apiMutatesState(path string) bool {
	switch path {
	case "/logout",
		"/mcp",
		"/routing/explain",
		"/config/test", "/config/analyze", "/config/routing-api",
		"/firewall/preview",
		"/diagnostics/http-probe", "/diagnostics/domain-probe", "/diagnostics/tls-stability", "/diagnostics/dpi-probe",
		"/geo/audit",
		"/import/preview",
		"/subscriptions/check-candidate", "/subscriptions/export", "/subscriptions/fallback",
		"/routing/preset-sources/check",
		"/server-mode/preview", "/server-mode/client", "/server-mode/client/export", "/server-mode/reality-key", "/server-mode/awg/keypair", "/server-mode/security", "/server-mode/firewall/preview",
		"/dns/check", "/dns/speedtest",
		"/outbounds/check",
		"/sni/scan",
		"/backup/full/check", "/backup/portable/preview",
		"/settings/notifications/test",
		"/amnezia/preflight", "/amnezia/prepare", "/amnezia/profile/load":
		return false
	}
	return true
}

// Entrypoints acquire once, before reading state. Internal helpers never acquire
// this lock recursively. Linux flock also excludes cron and CLI processes.
func (s *serverState) beginMutation() (func(), error) {
	key, err := filepath.Abs(s.cfg.DataDir)
	if err != nil {
		return nil, err
	}
	value, _ := mutationLocks.LoadOrStore(key, &sync.Mutex{})
	mu := value.(*sync.Mutex)
	if !mu.TryLock() {
		return nil, errMutationBusy
	}
	// Firewall, service and UCI resources are router-wide even when two panel
	// instances use different DataDir values.
	name := filepath.Join(os.TempDir(), "ruopenray-operation.lock")
	unlockFile, err := lockMutationFile(name)
	if err != nil {
		mu.Unlock()
		return nil, err
	}
	if err := s.recoverPendingTransactions(); err != nil {
		unlockFile()
		mu.Unlock()
		return nil, fmt.Errorf("автовосстановление незавершённой операции: %w", err)
	}
	return func() { unlockFile(); mu.Unlock() }, nil
}

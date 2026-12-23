package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

var coreUpdateMu sync.Mutex

func requireInstalledCore(target, initScript string) error {
	if _, err := os.Stat(target); err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("Сначала установите пакет xray-core через мастер установки OpenWrt. Обновление из GitHub доступно после установки пакета")
		}
		return err
	}
	if _, err := os.Stat(initScript); err != nil {
		return fmt.Errorf("Для обновления из GitHub нужен управляемый сервис Xray. Установите пакет xray-core через мастер OpenWrt")
	}
	return nil
}

func boundedDownload(address string, limit int64) ([]byte, error) {
	return boundedDownloadWithTimeout(address, limit, 90*time.Second)
}

func boundedDownloadWithTimeout(address string, limit int64, timeout time.Duration) ([]byte, error) {
	if _, err := validateExternalURL(address, true); err != nil {
		return nil, err
	}
	client, cleanup := newSafeExternalHTTPClient(timeout, true, nil)
	defer cleanup()
	resp, err := client.Get(address)
	if err != nil {
		return nil, fmt.Errorf("не удалось скачать файл")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("файл превышает допустимый размер")
	}
	return body, nil
}

func downloadToTempFileWithSHA(dir, address string, limit int64, timeout time.Duration) (string, string, error) {
	if _, err := validateExternalURL(address, true); err != nil {
		return "", "", err
	}
	client, cleanup := newSafeExternalHTTPClient(timeout, true, nil)
	defer cleanup()
	resp, err := client.Get(address)
	if err != nil {
		return "", "", fmt.Errorf("не удалось скачать файл")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("download HTTP %d", resp.StatusCode)
	}
	if err := checkDownloadStorage(dir, resp.ContentLength, limit, ""); err != nil {
		return "", "", err
	}
	f, err := os.CreateTemp(dir, ".ruopenray-core-*.zip")
	if err != nil {
		return "", "", err
	}
	name := f.Name()
	ok := false
	defer func() {
		_ = f.Close()
		if !ok {
			_ = os.Remove(name)
		}
	}()
	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(f, hasher), io.LimitReader(resp.Body, limit+1))
	if copyErr != nil {
		return "", "", copyErr
	}
	if written > limit {
		return "", "", fmt.Errorf("файл превышает допустимый размер")
	}
	if err := f.Close(); err != nil {
		return "", "", err
	}
	ok = true
	return name, hex.EncodeToString(hasher.Sum(nil)), nil
}

func verifyCoreDigestHex(actualHex string, digest []byte) error {
	match := regexp.MustCompile(`(?im)^SHA(?:2)?-256\s*=\s*([a-f0-9]{64})\s*$`).FindSubmatch(digest)
	if len(match) != 2 {
		return fmt.Errorf("в официальном .dgst отсутствует SHA-256")
	}
	if !strings.EqualFold(actualHex, string(match[1])) {
		return fmt.Errorf("SHA-256 архива Xray не совпадает")
	}
	return nil
}

func verifyCoreDigest(body, digest []byte) error {
	sum := sha256.Sum256(body)
	return verifyCoreDigestHex(hex.EncodeToString(sum[:]), digest)
}

// Stage on the destination filesystem, flush and close before any rename.
func stageExecutable(target string, body []byte) (string, error) {
	staged, _, _, err := stageExecutableFromReader(target, bytes.NewReader(body), int64(len(body)))
	return staged, err
}

func stageExecutableFromReader(target string, src io.Reader, maxBytes int64) (string, int64, string, error) {
	f, err := os.CreateTemp(filepath.Dir(target), ".xray-update-*")
	if err != nil {
		return "", 0, "", err
	}
	name := f.Name()
	ok := false
	defer func() {
		_ = f.Close()
		if !ok {
			_ = os.Remove(name)
		}
	}()
	if err = f.Chmod(0700); err != nil {
		return "", 0, "", err
	}
	hasher := sha256.New()
	reader := src
	if maxBytes > 0 {
		reader = io.LimitReader(src, maxBytes+1)
	}
	written, err := io.Copy(io.MultiWriter(f, hasher), reader)
	if err != nil {
		return "", 0, "", err
	}
	if maxBytes > 0 && written > maxBytes {
		return "", 0, "", fmt.Errorf("файл превышает допустимый размер")
	}
	if err = f.Sync(); err != nil {
		return "", 0, "", err
	}
	if err = f.Close(); err != nil {
		return "", 0, "", err
	}
	if err = syncDirectory(filepath.Dir(target)); err != nil {
		return "", 0, "", err
	}
	ok = true
	return name, written, hex.EncodeToString(hasher.Sum(nil)), nil
}

func stageExecutableCopy(src, target string) (string, string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", "", err
	}
	defer in.Close()
	staged, _, sum, err := stageExecutableFromReader(target, in, 0)
	return staged, sum, err
}

// Preparation and the mandatory rollback copy precede replacement/restart.
// A stopped service stays stopped. A failed rollback keeps its backup for recovery.
func replaceCoreTransaction(target, staged string, keep bool, prepare func() error, activate func(rollback bool) error) (string, error) {
	if err := prepare(); err != nil {
		return "", err
	}
	backup, _, err := stageExecutableCopy(target, target)
	if err != nil {
		return "", fmt.Errorf("резервная копия: %w", err)
	}
	if err = os.Chmod(staged, 0755); err == nil {
		err = os.Rename(staged, target)
		if err == nil {
			_ = syncDirectory(filepath.Dir(target))
		}
	}
	if err != nil {
		_ = os.Remove(backup)
		return "", err
	}
	if err = activate(false); err != nil {
		// Reuse the prepared copy: rollback must not require extra free disk space.
		copyErr := os.Chmod(backup, 0755)
		if copyErr == nil {
			copyErr = os.Rename(backup, target)
			if copyErr == nil {
				_ = syncDirectory(filepath.Dir(target))
			}
		}
		if copyErr != nil {
			return backup, fmt.Errorf("%v; восстановление бинарника не удалось: %w; копия: %s", err, copyErr, backup)
		}
		backup = ""

		if rollbackErr := activate(true); rollbackErr != nil {
			return backup, fmt.Errorf("%v; прежний бинарник восстановлен в %s, но сервис не прошёл проверку: %w", err, target, rollbackErr)
		}
		return backup, fmt.Errorf("%v; выполнен откат к прежнему Xray", err)
	}
	if !keep {
		_ = os.Remove(backup)
		backup = ""
	}
	return backup, nil
}

func (s *serverState) installCoreRelease(version string, keepBackup bool) map[string]any {
	fail := func(err error) map[string]any { return map[string]any{"ok": false, "stderr": err.Error()} }
	if runtime.GOOS != "linux" {
		return fail(fmt.Errorf("обновление ядра доступно только на Linux"))
	}
	const target = "/usr/bin/xray"
	serviceName := firstNonEmpty(strings.TrimSpace(s.cfg.ServiceName), "xray")
	if err := requireInstalledCore(target, "/etc/init.d/"+serviceName); err != nil {
		return fail(err)
	}
	status := s.xrayServiceStatus()
	running := status["running"] == true
	if running && (status["managed"] != true || serviceName != "xray") {
		return fail(fmt.Errorf("Xray запущен вне управляемого сервиса; автоматическая замена отменена"))
	}
	assetURL, assetName, err := findReleaseAsset(version)
	if err != nil {
		return fail(err)
	}
	zipPath, zipSHA, err := downloadToTempFileWithSHA(filepath.Dir(target), s.mirrorURL(assetURL), 128<<20, 90*time.Second)
	if err != nil {
		return fail(err)
	}
	defer os.Remove(zipPath)
	// Fetch the checksum directly from the official release, independently of mirrors.
	digest, err := boundedDownload(assetURL+".dgst", 16<<10)
	if err != nil {
		return fail(err)
	}
	if err = verifyCoreDigestHex(zipSHA, digest); err != nil {
		return fail(err)
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fail(err)
	}
	var staged string
	var stagedSize int64
	for _, file := range zr.File {
		if file.Name != "xray" {
			continue
		}
		if file.UncompressedSize64 > 256<<20 {
			_ = zr.Close()
			return fail(fmt.Errorf("слишком большой файл xray"))
		}
		if err := checkDownloadStorage(filepath.Dir(target), int64(file.UncompressedSize64), 256<<20, target); err != nil {
			_ = zr.Close()
			return fail(err)
		}
		rc, openErr := file.Open()
		if openErr != nil {
			_ = zr.Close()
			return fail(openErr)
		}
		staged, stagedSize, _, err = stageExecutableFromReader(target, rc, 256<<20)
		_ = rc.Close()
		break
	}
	_ = zr.Close()
	_ = os.Remove(zipPath)
	if err != nil {
		return fail(err)
	}
	if staged == "" || stagedSize == 0 {
		if staged != "" {
			_ = os.Remove(staged)
		}
		return fail(fmt.Errorf("недопустимый бинарник в архиве Xray"))
	}
	defer os.Remove(staged)
	return s.installStagedCore(target, staged, version, assetName, keepBackup, status)
}

// Called only after the release digest has been verified.
func (s *serverState) installStagedCore(target, staged, version, assetName string, keepBackup bool, status map[string]any) map[string]any {
	fail := func(err error) map[string]any { return map[string]any{"ok": false, "stderr": err.Error()} }
	running := status["running"] == true
	candidate := runTimeout(5*time.Second, staged, "version")
	if candidate["ok"] != true {
		return fail(fmt.Errorf("не удалось проверить версию нового Xray"))
	}
	level := formatForCore(fmt.Sprint(candidate["stdout"]))
	if level == coreUnknown {
		return fail(fmt.Errorf("не удалось определить совместимость нового Xray"))
	}
	var migration coreConfigMigration
	defer migration.cleanup()
	baseline := s.captureRuntimeHealth(s.runtimeHealthConfig(s.cfg.ActiveConfig))
	var functional map[string]any
	// Log maintenance can normalize paths and rewrite the active config.
	s.logMaintMu.Lock()
	defer s.logMaintMu.Unlock()
	prepare := func() error {
		if err := s.prepareCoreMigration(&migration, staged, level, false); err != nil {
			return err
		}
		latest := s.xrayServiceStatus()
		if latest["running"] != status["running"] || latest["pid"] != status["pid"] {
			return fmt.Errorf("состояние Xray изменилось во время подготовки")
		}
		return nil
	}
	activate := func(rollback bool) error {
		s.metricsMu.Lock()
		s.coreVersionCache = nil
		s.serviceCache = nil
		s.metricsMu.Unlock()
		s.b4ControlMu.Lock()
		err := migration.apply(rollback)
		s.b4ControlMu.Unlock()
		if err != nil {
			return err
		}
		if !running {
			return nil
		}
		result := runTimeout(30*time.Second, "/etc/init.d/"+s.cfg.ServiceName, "restart")
		if result["ok"] != true {
			return fmt.Errorf("перезапуск Xray не удался")
		}
		// Require a managed process with an unchanged PID for five consecutive seconds.
		var last any
		stable := 0
		for i := 0; i < 15; i++ {
			time.Sleep(time.Second)
			now := s.xrayServiceStatus()
			executable, _ := os.Readlink(fmt.Sprintf("/proc/%v/exe", now["pid"]))
			if executable == target && now["managed"] == true && now["pid"] != nil && fmt.Sprint(now["pid"]) != "0" {
				if now["pid"] == last {
					stable++
				} else {
					stable = 0
				}
				last = now["pid"]
				if stable >= 5 {
					functional = compareRuntimeHealth(baseline, s.captureRuntimeHealth(s.runtimeHealthConfig(s.cfg.ActiveConfig)))
					if functional["ok"] != true {
						return fmt.Errorf("новое ядро не прошло функциональную проверку DNS/VPN")
					}
					return nil
				}
			} else {
				stable = 0
				last = nil
			}
		}
		return fmt.Errorf("Xray не прошёл проверку стабильности процесса")
	}
	backup, err := replaceCoreTransaction(target, staged, keepBackup, prepare, activate)
	s.metricsMu.Lock()
	s.coreVersionCache = nil
	s.serviceCache = nil
	s.metricsMu.Unlock()
	if err != nil {
		result := fail(err)
		result["backup"] = backup
		result["configBackup"] = migration.backup
		result["health"] = functional
		return result
	}
	return map[string]any{"ok": true, "stdout": fmt.Sprintf("Установлен %s из %s; SHA-256 и конфигурация проверены", version, assetName), "backup": backup, "backupEnabled": keepBackup, "migratedOutbounds": migration.count, "configBackup": migration.backup, "health": functional}
}

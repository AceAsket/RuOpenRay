package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Stage both directions before touching the executable. Even a full overlay
// after activation must not prevent restoring the old configuration.
type coreConfigFile struct {
	path, dir, candidate, original string
	changed                        bool
}

type coreConfigMigration struct {
	before, after []byte
	files         []coreConfigFile
	count         int
	backup        string
}

func sameConfigPath(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	x, e := os.Stat(a)
	y, f := os.Stat(b)
	return e == nil && f == nil && os.SameFile(x, y)
}

func (m *coreConfigMigration) cleanup() {
	for _, f := range m.files {
		_ = os.Remove(f.candidate)
		_ = os.Remove(f.original)
		_ = os.Remove(f.dir)
	}
}

func (m *coreConfigMigration) stage(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("миграция требует обычный файл: %s", path)
	}
	// Xray requires a .json suffix even with -format json. Keep candidates
	// outside a potential -confdir scan, on the same filesystem for rename.
	dir, err := os.MkdirTemp(filepath.Dir(path), ".ruopenray-core-*")
	if err != nil {
		return err
	}
	f := coreConfigFile{path: path, dir: dir, candidate: filepath.Join(dir, "candidate.json"), original: filepath.Join(dir, "original")}
	m.files = append(m.files, f)
	if err := writeFileAtomic(f.candidate, m.after, 0600); err != nil {
		return err
	}
	return writeFileAtomic(f.original, m.before, 0600)
}

func (m *coreConfigMigration) apply(rollback bool) error {
	var restoreErr error
	for i := range m.files {
		f := &m.files[i]
		if rollback && !f.changed {
			continue
		}
		want, src := m.before, f.candidate
		if rollback {
			want, src = m.after, f.original
		}
		current, err := os.ReadFile(f.path)
		if err == nil && !bytes.Equal(current, want) {
			err = fmt.Errorf("файл изменился во время миграции: %s", f.path)
		}
		if err == nil {
			err = os.Rename(src, f.path)
			if err == nil {
				f.changed = !rollback
				err = errors.Join(syncDirectory(filepath.Dir(f.path)), syncDirectory(f.dir))
			}
		}
		if err != nil {
			if !rollback {
				return err
			}
			restoreErr = errors.Join(restoreErr, err)
		}
	}
	return restoreErr
}

func (s *serverState) prepareCoreMigration(m *coreConfigMigration, binary string, level coreFormat, startup bool) error {
	config, err := os.ReadFile(s.cfg.ActiveConfig)
	if err != nil {
		return err
	}
	m.before = config
	if err = validateCoreUpdateSniffingConfig(config); err != nil {
		return err
	}
	testPath := s.cfg.ActiveConfig
	if level != coreUnknown {
		var cfg map[string]any
		d := json.NewDecoder(bytes.NewReader(config))
		d.UseNumber()
		if err = d.Decode(&cfg); err != nil {
			return err
		}
		changes, err := convertCoreConfig(cfg, level)
		m.count = len(changes)
		if err != nil {
			return err
		}
		if m.count > 0 {
			if m.after, err = json.MarshalIndent(cfg, "", "  "); err != nil {
				return err
			}
			if err = m.stage(s.cfg.ActiveConfig); err != nil {
				return err
			}
			testPath = m.files[0].candidate
			// Only update a matching profile. Independent edits and inactive
			// profiles are converted later when they are applied.
			path := s.profilePath(s.currentProfileName())
			if body, e := os.ReadFile(path); e == nil && !sameConfigPath(path, s.cfg.ActiveConfig) && bytes.Equal(body, config) {
				if err = m.stage(path); err != nil {
					return err
				}
			}
		}
	}
	if startup && m.count == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "run", "-test", "-format", "json", "-config", testPath)
	cmd.Env = s.xrayEnv()
	if output, e := cmd.CombinedOutput(); e != nil {
		return fmt.Errorf("ядро не принимает конфигурацию: %w: %s", e, strings.TrimSpace(string(output)))
	}
	current, err := os.ReadFile(s.cfg.ActiveConfig)
	if err != nil || !bytes.Equal(config, current) {
		return fmt.Errorf("конфигурация изменилась во время подготовки, повторите обновление")
	}
	if m.count > 0 {
		m.backup, err = s.backupActive("config-before-core")
	}
	return err
}

// Also handle a core replaced outside RuOpenRay by the package manager.
// Do not change the service's running state on panel startup.
func (s *serverState) migrateInstalledCore() error {
	if _, err := os.Stat(s.cfg.ActiveConfig); os.IsNotExist(err) {
		return nil
	}
	level := s.installedCoreFormat()
	if level == coreUnknown {
		return nil
	}
	var m coreConfigMigration
	defer m.cleanup()
	if err := s.prepareCoreMigration(&m, "xray", level, true); err != nil {
		return err
	}
	s.b4ControlMu.Lock()
	defer s.b4ControlMu.Unlock()
	if err := m.apply(false); err != nil {
		return errors.Join(err, m.apply(true))
	}
	return nil
}

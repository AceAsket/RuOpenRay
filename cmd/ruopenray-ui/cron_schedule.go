package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func saveCronSchedule(path string, schedule map[string]any, marker, line string) map[string]any {
	fail := func(err error) map[string]any { return map[string]any{"ok": false, "stderr": err.Error()} }
	data, err := json.MarshalIndent(schedule, "", "  ")
	if err != nil {
		return fail(err)
	}
	unlock, err := lockRuntimeFile("crontab.lock")
	if err != nil {
		return fail(err)
	}
	defer unlock()
	if runtime.GOOS == "windows" {
		err = writeFileAtomic(path, data, 0600)
	} else {
		err = updateCrontab("/etc/crontabs/root", path, data, marker, line, func() error {
			if _, statErr := os.Stat("/etc/init.d/cron"); os.IsNotExist(statErr) {
				return nil
			}
			r := runTimeout(10*time.Second, "/etc/init.d/cron", "restart")
			if r["ok"] != true {
				return fmt.Errorf("не удалось перезапустить cron: %v", r["stderr"])
			}
			return nil
		})
	}
	if err != nil {
		return fail(err)
	}
	return map[string]any{"ok": true, "stdout": "Расписание обновлено"}
}

func updateCrontab(tab, path string, data []byte, marker, line string, restart func() error) error {
	if err := os.MkdirAll(filepath.Dir(tab), 0755); err != nil {
		return err
	}
	original, err := os.ReadFile(tab)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	before, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	restore := func(p string, b []byte) error {
		if b == nil {
			if err := os.Remove(p); !os.IsNotExist(err) {
				return err
			}
			return nil
		}
		return writeFileAtomic(p, b, 0600)
	}
	var lines []string
	for _, l := range strings.Split(strings.TrimSuffix(string(original), "\n"), "\n") {
		if !strings.HasSuffix(strings.TrimSpace(l), marker) && (len(original) > 0 || l != "") {
			lines = append(lines, l)
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	content := strings.Join(lines, "\n")
	if content != "" {
		content += "\n"
	}
	if err := writeFileAtomic(path, data, 0600); err != nil {
		return err
	}
	if err := writeFileAtomic(tab, []byte(content), 0600); err != nil {
		return errors.Join(err, restore(path, before))
	}
	if err := restart(); err != nil {
		var rbRestartErr error
		if !errors.Is(err, os.ErrNotExist) {
			rbRestartErr = restart()
		}
		return errors.Join(err, restore(tab, original), restore(path, before), rbRestartErr)
	}
	return nil
}

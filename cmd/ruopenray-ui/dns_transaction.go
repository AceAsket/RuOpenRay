package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Keep UCI's delta and commit entirely in a private directory. Never run
// revert on the shared package, including on failure before the commit.
type dhcpEdit struct {
	path, dir         string
	before, installed []byte
	mode              os.FileMode
	run               func(time.Duration, string, ...string) map[string]any
}

func beginDHCPEdit(path string, run func(time.Duration, string, ...string) map[string]any) (*dhcpEdit, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("Недопустимый файл DHCP")
	}
	original, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	t := &dhcpEdit{path: path, before: original, mode: info.Mode().Perm(), run: run}
	if err = t.check(original); err != nil {
		return nil, err
	}
	t.dir, err = os.MkdirTemp("", "ruopenray-dhcp-")
	if err != nil {
		return nil, err
	}
	if err = os.Mkdir(filepath.Join(t.dir, "delta"), 0700); err == nil {
		err = os.WriteFile(filepath.Join(t.dir, "dhcp"), original, 0600)
	}
	if err != nil {
		os.RemoveAll(t.dir)
		return nil, err
	}
	return t, nil
}

func (t *dhcpEdit) check(expected []byte) error {
	r := t.run(5*time.Second, "uci", "changes", "dhcp")
	if r["ok"] != true || strings.TrimSpace(fmt.Sprint(r["stdout"])) != "" {
		return errors.New("Не удалось подтвердить отсутствие несохранённых изменений DHCP")
	}
	current, err := os.ReadFile(t.path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, expected) {
		return errors.New("Настройки DHCP изменены другим процессом")
	}
	return nil
}

func (t *dhcpEdit) command(cmd []string) map[string]any {
	if cmd[0] == "/etc/init.d/dnsmasq" {
		return t.run(15*time.Second, cmd[0], cmd[1:]...)
	}
	args := []string{"-c", t.dir, "-t", filepath.Join(t.dir, "delta")}
	var preserve []string
	if len(cmd) == 4 && cmd[1] == "-q" && cmd[2] == "delete" {
		// Absent list/option is a normal case. Failure to read the section itself is not.
		option := t.run(5*time.Second, "uci", append(args, "-q", "get", cmd[3])...)
		if option["ok"] != true && option["code"] == 1 && t.run(5*time.Second, "uci", append(args, "get", "dhcp.@dnsmasq[0]")...)["ok"] == true {
			return map[string]any{"ok": true, "skipped": true}
		}
		if cmd[3] == "dhcp.@dnsmasq[0].server" {
			if option["ok"] != true {
				return option
			}
			for _, v := range strings.Fields(fmt.Sprint(option["stdout"])) {
				if strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "/#/") {
					preserve = append(preserve, v)
				}
			}
		}
	}
	step := t.run(10*time.Second, "uci", append(args, cmd[1:]...)...)
	for _, v := range preserve {
		if step["ok"] != true {
			return step
		}
		step = t.run(10*time.Second, "uci", append(args, "add_list", cmd[3]+"="+v)...)
	}
	if step["ok"] == true && cmd[1] == "commit" {
		candidate, err := os.ReadFile(filepath.Join(t.dir, "dhcp"))
		if err == nil && len(candidate) == 0 {
			err = errors.New("Пустая конфигурация DHCP")
		}
		if err == nil {
			err = t.check(t.before)
		}
		if err == nil {
			err = writeFileAtomic(t.path, candidate, t.mode)
			if err == nil {
				t.installed = candidate
			}
		}
		if err != nil {
			return map[string]any{"ok": false, "stderr": err.Error()}
		}
	}
	return step
}

func (t *dhcpEdit) finish(result map[string]any) {
	defer os.RemoveAll(t.dir)
	if result["ok"] == true || t.installed == nil {
		return
	}
	err := t.check(t.installed)
	if err == nil {
		err = writeFileAtomic(t.path, t.before, t.mode)
	}
	if err != nil {
		result["rollback"] = map[string]any{"ok": false, "error": err.Error()}
		return
	}
	result["rollback"] = t.run(15*time.Second, "/etc/init.d/dnsmasq", "restart")
}

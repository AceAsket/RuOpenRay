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

func checkFirewallDraft() error {
	result := runTimeout(4*time.Second, "uci", "changes", "firewall")
	if result["ok"] != true || result["stdout"] != "" {
		return errors.New("Сначала примените или отмените отложенные изменения firewall в UCI, затем повторите переключение DNS")
	}
	return nil
}

func replaceFirewallFile(path string, expected, next []byte, mode os.FileMode) error {
	unlock, err := lockMutationFile(path)
	if err != nil {
		return err
	}
	defer unlock()
	current, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, expected) {
		return errors.New("Конфигурация firewall изменилась во время применения")
	}
	return writeFileAtomic(path, next, mode)
}

// UCI -t still reads /tmp/.uci/firewall. A private package name isolates
// both its staging and its commit from all LuCI/CLI deltas.
func applyAdGuardClientFirewallRule(enabled bool, lanIP string, port int) (func() error, error) {
	const path = "/etc/config/firewall"
	if err := checkFirewallDraft(); err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	before, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "ruopenray-fw-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	pkg := "rrfw_" + strings.TrimPrefix(filepath.Base(dir), "ruopenray-fw-")
	staged := filepath.Join(dir, pkg)
	if err = os.WriteFile(staged, before, 0600); err != nil {
		return nil, err
	}
	delta := filepath.Join(dir, "delta")
	if err = os.Mkdir(delta, 0700); err != nil {
		return nil, err
	}
	uci := func(args ...string) error {
		result := runTimeout(5*time.Second, "uci", append([]string{"-c", dir, "-t", delta}, args...)...)
		if result["ok"] != true {
			return fmt.Errorf("UCI %s: %v", args[0], result["stdout"])
		}
		return nil
	}
	section := pkg + "." + adGuardClientFirewallSection
	if enabled {
		for _, setting := range []string{"=redirect", ".name=" + adGuardClientFirewallComment, ".src=lan", ".src_dip=" + lanIP, ".src_dport=53", fmt.Sprintf(".dest_port=%d", port), ".proto=tcp udp", ".target=DNAT", ".family=ipv4", ".enabled=1"} {
			if err = uci("set", section+setting); err != nil {
				return nil, err
			}
		}
	} else if err = uci("get", section); err == nil {
		if err = uci("delete", section); err != nil {
			return nil, err
		}
	} else if err = uci("show", pkg); err != nil {
		return nil, err
	}
	// The relay listens on IPv4. Deny both router-bound and forwarded
	// IPv6 DNS while client redirection is enabled.
	for _, forward := range []bool{false, true} {
		name := section + "_dns6"
		if forward {
			name += "_forward"
		}
		if enabled {
			target := ".target=REJECT"
			if forward {
				target = ".target=DROP"
			}
			settings := []string{"=rule", ".name=RuOpenRay DNS IPv6", ".src=lan", ".dest_port=53", ".proto=tcp udp", target, ".family=ipv6", ".enabled=1"}
			if forward {
				settings = append(settings, ".dest=*")
			}
			for _, opt := range settings {
				if e := uci("set", name+opt); e != nil {
					return nil, e
				}
			}
		} else if uci("get", name) == nil {
			if e := uci("delete", name); e != nil {
				return nil, e
			}
		}
	}
	if err = uci("commit", pkg); err != nil {
		return nil, err
	}
	next, err := os.ReadFile(staged)
	if err != nil {
		return nil, err
	}
	if err = checkFirewallDraft(); err != nil {
		return nil, err
	}
	if err = replaceFirewallFile(path, before, next, info.Mode().Perm()); err != nil {
		return nil, err
	}
	hadRuOpenRay := hasRuOpenRayNftTable()
	undo := func() error {
		if err := replaceFirewallFile(path, next, before, info.Mode().Perm()); err != nil {
			return err
		}
		return reloadFirewallPreservingRuOpenRayWith(hadRuOpenRay)
	}
	err = reloadFirewallPreservingRuOpenRayWith(hadRuOpenRay)
	if err == nil && commandExists("fw4") {
		active, checkErr := liveAdGuardRedirect()
		if checkErr != nil {
			err = checkErr
		} else if active != enabled {
			err = errors.New("Активное правило DNS не соответствует запросу после reload firewall")
		}
	}
	if err != nil {
		return nil, errors.Join(err, undo())
	}
	return undo, nil
}

func liveAdGuardRedirect() (bool, error) {
	if !commandExists("fw4") {
		return adGuardClientRedirectRuleActive(), nil
	}
	res := runTimeout(4*time.Second, "nft", "list", "chain", "inet", "fw4", "dstnat_lan")
	if res["ok"] != true {
		if strings.Contains(fmt.Sprint(res["stdout"]), "No such file or directory") {
			return false, nil
		}
		return false, errors.New("Не удалось проверить активное правило DNS в fw4")
	}
	return strings.Contains(fmt.Sprint(res["stdout"]), adGuardClientFirewallComment), nil
}

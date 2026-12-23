package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	rproxy "github.com/AceAsket/RuOpenRay/internal/proxy"
)

const oldCoreJSON = `{"outbounds":[{"protocol":"vless","tag":"vpn","settings":{"vnext":[{"address":"vpn.example.net","port":443,"users":[{"id":"test-id","flow":"xtls-rprx-vision","encryption":"none"}]}]}}],"other":9007199254740993}`

func TestFlatCoreOutbounds(t *testing.T) {
	for _, proto := range []string{"vless", "vmess", "shadowsocks", "trojan", "http", "socks"} {
		t.Run(proto, func(t *testing.T) {
			key := "servers"
			user := map[string]any{"email": "x@example.net", "level": 1}
			server := map[string]any{"address": "vpn.example.net", "port": 443}
			switch proto {
			case "vless", "vmess":
				key = "vnext"
				user["id"] = "test-id"
				user["security"] = "auto"
			case "http", "socks":
				user["user"] = "test-user"
				user["pass"] = "test-pass"
			default:
				server["password"] = "test-pass"
				user = nil
			}
			if user != nil {
				server["users"] = []any{user}
			}
			source := map[string]any{"tag": "proxy", "protocol": proto, "settings": map[string]any{key: []any{server}, "extra": true}, "streamSettings": map[string]any{"network": "tcp"}}
			other := map[string]any{"protocol": "dns", "settings": map[string]any{"servers": []any{"1.1.1.1"}}}
			outs := []any{source, other}
			cfg := map[string]any{"outbounds": outs}
			before, _ := json.Marshal(outs)
			if n, err := flattenOutbounds(cfg); err != nil || n != 1 {
				t.Fatalf("%d: %v", n, err)
			}
			after, _ := json.Marshal(outs)
			if !bytes.Equal(before, after) {
				t.Fatal("mutated shared input")
			}
			result := mapValue(anySlice(cfg["outbounds"])[0])
			got := mapValue(result["settings"])
			if got[key] != nil || got["users"] != nil || got["extra"] != true || got["port"] != 443 || got["address"] != server["address"] || !reflect.DeepEqual(result["streamSettings"], source["streamSettings"]) {
				t.Fatal("lost settings")
			}
			for k, v := range user {
				if got[k] != v {
					t.Fatalf("missing %s", k)
				}
			}
			if got["password"] != server["password"] {
				t.Fatal("lost password")
			}
			if rproxy.OutboundSummary(result)["address"] != server["address"] || !reflect.DeepEqual(adGuardConfigDomains(cfg), []string{"vpn.example.net"}) {
				t.Fatal("flat address invisible")
			}
			if n, err := flattenOutbounds(cfg); err != nil || n != 0 {
				t.Fatal("second conversion changed config")
			}
		})
	}
}

func TestFlatCoreRejectsLossyConversion(t *testing.T) {
	for _, bad := range []string{
		`{"vnext":[]}`, `{"vnext":[{},{}]}`, `{"vnext":[{"users":[{"id":"SECRET"},{"id":"two"}]}]}`,
		`{"address":"SECRET","vnext":[{"address":"two","users":[{"id":"id"}]}]}`,
		`{"vnext":[{"address":"vpn","users":[]}]}`,
	} {
		var cfg map[string]any
		if err := json.Unmarshal([]byte(oldCoreJSON), &cfg); err != nil {
			t.Fatal(err)
		}
		var invalid map[string]any
		if err := json.Unmarshal([]byte(bad), &invalid); err != nil {
			t.Fatal(err)
		}
		cfg["outbounds"] = append(anySlice(cfg["outbounds"]), map[string]any{"tag": "invalid", "protocol": "vless", "settings": invalid})
		before, _ := json.Marshal(cfg)
		if n, err := flattenOutbounds(cfg); err == nil || n != 0 || !strings.Contains(err.Error(), "invalid") || strings.Contains(err.Error(), "SECRET") {
			t.Fatalf("bad migration: %d %v", n, err)
		}
		after, _ := json.Marshal(cfg)
		if !bytes.Equal(before, after) {
			t.Fatal("partial migration")
		}
	}
}

func TestFlatCoreProfileAndProbes(t *testing.T) {
	for _, version := range []string{"26.3.27", "26.11.9", "26.12.22", "27.1.1"} {
		t.Run(version, func(t *testing.T) {
			s := reliabilityState(t)
			s.coreVersionCache = map[string]any{"stdout": "Xray " + version + " (test)"}
			s.coreVersionAt = time.Now()
			flat := version == "26.12.22" || version == "27.1.1"
			for _, dest := range []string{"probe", "active", "profile"} {
				var cfg map[string]any
				if err := json.Unmarshal([]byte(oldCoreJSON), &cfg); err != nil {
					t.Fatal(err)
				}
				var body []byte
				var err error
				switch dest {
				case "probe":
					var b bytes.Buffer
					if err = s.encodeProbeConfig(&b, cfg); err != nil {
						t.Fatal(err)
					}
					body = b.Bytes()
				case "active":
					if err = s.writeActiveConfigRaw(cfg); err != nil {
						t.Fatal(err)
					}
					body, err = os.ReadFile(s.cfg.ActiveConfig)
				case "profile":
					if _, err = s.saveProfileConfig("saved", cfg); err != nil {
						t.Fatal(err)
					}
					body, err = os.ReadFile(s.profilePath("saved"))
				}
				if err != nil || bytes.Contains(body, []byte("vnext")) == flat || !bytes.Contains(body, []byte("test-id")) {
					t.Fatalf("wrong format: %s %v", dest, err)
				}
			}
		})
	}
}

func TestCoreConfigMigrationTransaction(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires executable fixture")
	}
	for _, scenario := range []string{"upgrade", "health-failed", "invalid", "concurrent", "profile-edited", "startup"} {
		t.Run(scenario, func(t *testing.T) {
			s := reliabilityState(t)
			profile := s.profilePath("default")
			for _, path := range []string{s.cfg.ActiveConfig, profile} {
				if err := os.WriteFile(path, []byte(oldCoreJSON), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "profile-edited" {
				if err := os.WriteFile(profile, []byte("{}"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "startup" {
				s.coreVersionAt = time.Now()
				s.coreVersionCache = map[string]any{"stdout": "Xray 26.12.22"}
				for i := 0; i < 2; i++ {
					if err := s.migrateInstalledCore(); err != nil {
						t.Fatal(err)
					}
				}
				files, _ := filepath.Glob(filepath.Join(s.cfg.BackupDir, "config-before-core-*.json"))
				if len(files) != 1 {
					t.Fatal("unexpected startup backup count")
				}
			} else {
				target := filepath.Join(s.cfg.DataDir, "xray")
				if err := os.WriteFile(target, []byte("old"), 0755); err != nil {
					t.Fatal(err)
				}
				script := "#!/bin/sh\n! grep -q vnext \"$6\" && grep -q test-id \"$6\"\n"
				if scenario == "invalid" {
					script = "#!/bin/sh\nexit 1\n"
				}
				staged, err := stageExecutable(target, []byte(script))
				if err != nil {
					t.Fatal(err)
				}
				var m coreConfigMigration
				defer m.cleanup()
				_, err = replaceCoreTransaction(target, staged, false, func() error {
					if err := s.prepareCoreMigration(&m, staged, coreModern, false); err != nil {
						return err
					}
					if scenario == "concurrent" {
						return os.WriteFile(s.cfg.ActiveConfig, []byte("{}"), 0600)
					}
					return nil
				}, func(rollback bool) error {
					if err := m.apply(rollback); err != nil {
						return err
					}
					if !rollback && scenario == "health-failed" {
						return fmt.Errorf("unhealthy")
					}
					return nil
				})
				fail := scenario == "invalid" || scenario == "health-failed" || scenario == "concurrent"
				exe, _ := os.ReadFile(target)
				if (err != nil) != fail || (string(exe) == "old") != fail {
					t.Fatalf("transaction %v", err)
				}
				if scenario != "invalid" {
					body, e := os.ReadFile(m.backup)
					if e != nil || string(body) != oldCoreJSON {
						t.Fatal("backup missing or changed")
					}
				}
			}
			for _, path := range []string{s.cfg.ActiveConfig, profile} {
				body, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				switch {
				case scenario == "profile-edited" && path == profile, scenario == "concurrent" && path != profile:
					if string(body) != "{}" {
						t.Fatal("overwrote concurrent edit")
					}
				case scenario == "invalid" || scenario == "health-failed" || scenario == "concurrent":
					if string(body) != oldCoreJSON {
						t.Fatal("failed to restore original bytes")
					}
				default:
					if bytes.Contains(body, []byte("vnext")) || !bytes.Contains(body, []byte("9007199254740993")) {
						t.Fatal("missing conversion or precision loss")
					}
				}
			}
		})
	}
}

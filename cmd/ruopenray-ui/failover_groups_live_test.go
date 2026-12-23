package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestLiveGroupOverride(t *testing.T) {
	if os.Getenv("ROR_GROUP_LAB") != "1" {
		t.Skip("requires local Xray with RoutingService")
	}
	d := t.TempDir()
	path := filepath.Join(d, "local.json")
	s := &serverState{cfg: appConfig{DataDir: d, ActiveConfig: path}}
	port, err := freeLocalPort()
	if err != nil {
		t.Fatal(err)
	}
	api := fmt.Sprintf("127.0.0.1:%d", port)
	fi := "primary-fi-via-entry-long-selector-for-the-lab"
	de := "primary-de"
	backups := []string{"reserve-ee", "reserve-nl", "reserve-se"}
	var outs []any
	for _, tag := range append([]string{fi, de}, backups...) {
		outs = append(outs, map[string]any{"tag": tag, "protocol": "socks", "settings": map[string]any{"address": "127.0.0.1", "port": 1}})
	}
	var bals, rules []any
	cfg := defaultFailoverSettings()
	cfg.Enabled = true
	cfg.IntervalSec = 30
	for _, fav := range []string{fi, de} {
		tag := "grp-" + fav
		cfg.Groups = append(cfg.Groups, failoverGroup{tag, backups})
		bals = append(bals, map[string]any{"tag": tag, "selector": []string{fav}, "strategy": map[string]any{"type": "random"}})
		rules = append(rules, map[string]any{"type": "field", "inboundTag": []string{fav}, "balancerTag": tag})
	}
	raw, _ := json.Marshal(map[string]any{"api": map[string]any{"tag": "api", "listen": api, "services": []any{"RoutingService"}}, "outbounds": outs, "routing": map[string]any{"balancers": bals, "rules": rules}})
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err = s.saveFailoverSettings(cfg); err != nil {
		t.Fatal(err)
	}
	x := exec.Command("xray", "run", "-c", path)
	x.Stderr = os.Stderr
	x.Stdout = os.Stderr
	if err = x.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { x.Process.Kill(); x.Wait() }()
	if err = waitTCPPort("127.0.0.1", port, 3000); err != nil {
		t.Fatal(err)
	}
	down := map[string]bool{}
	tick := func(want1, want2 string) {
		t.Helper()
		res := s.runFailoverTick(context.Background(), func(_ context.Context, _ int, o map[string]any, _ []any, _ subscriptionCandidateCheckOptions) map[string]any {
			return map[string]any{"ok": !down[o["tag"].(string)]}
		}, true)
		groups := s.failoverGroups
		for i, want := range []string{want1, want2} {
			g := cfg.Groups[i]
			h := groups[g.BalancerTag]
			if h.Active != want {
				t.Fatalf("expected %s, got %+v: %v", want, h, res)
			}
			actual, e := s.groupSelection(api, g, h.Favorite)
			if e != nil || actual != want {
				t.Fatalf("API mismatch %q %v", actual, e)
			}
		}
		t.Log("verified", want1, want2, "stable seconds", groups["grp-"+fi].StableSec, groups["grp-"+de].StableSec)
	}
	tick(fi, de)
	down[fi] = true
	tick(fi, de)
	tick(fi, de)
	tick(backups[0], de)
	down[backups[0]] = true
	down[de] = true
	tick(backups[0], de)
	tick(backups[0], de)
	tick(backups[1], backups[1])
	down[backups[1]] = true
	tick(backups[1], backups[1])
	tick(backups[1], backups[1])
	tick(backups[2], backups[2])
	down[backups[2]] = true
	tick(backups[2], backups[2])
	tick(backups[2], backups[2])
	tick(backups[2], backups[2])
	down = map[string]bool{}
	tick(backups[2], backups[2])
	if os.Getenv("ROR_GROUP_REALTIME") == "1" {
		for i := 1; i <= 9; i++ {
			time.Sleep(30 * time.Second)
			tick(backups[2], backups[2])
		}
		time.Sleep(30 * time.Second)
	} else {
		for k, h := range s.failoverGroups {
			h.since = time.Now().Add(-favoriteWindow)
			s.failoverGroups[k] = h
		}
	}
	tick(fi, de)
	if s.failoverSwitchesTotal != 7 {
		t.Fatal(s.failoverSwitchesTotal)
	}
}

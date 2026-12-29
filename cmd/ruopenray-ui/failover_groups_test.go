package main

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestFailoverIndependentWindows(t *testing.T) {
	start := time.Now()
	g := failoverGroup{BalancerTag: "group-fi", Reserves: []string{"ee", "nl", "se"}}
	h := groupHealth{Active: "ee", Favorite: "fi"}
	other := groupHealth{Active: "ee", Favorite: "de"}
	for sec := 0; sec <= 450; sec += 30 {
		now := start.Add(time.Duration(sec) * time.Second)
		h.sample(now, 30*time.Second, true, sec != 120)
		other.sample(now, 30*time.Second, true, true)
		if (other.choose(g, 3, nil) == "de") != (sec >= 300) {
			t.Fatalf("DE %d %+v", sec, other)
		}
		if (h.choose(g, 3, nil) == "fi") != (sec >= 450) {
			t.Fatalf("FI %d %+v", sec, h)
		}
	}
	h.sample(start.Add(550*time.Second), 30*time.Second, true, true)
	if h.StableSec != 0 {
		t.Fatal("probe gap counted as uptime")
	}
}
func TestFailoverPriorityAndExhaustion(t *testing.T) {
	g := failoverGroup{BalancerTag: "bal", Reserves: []string{"ee", "nl", "se"}}
	h := groupHealth{Active: "fi", Favorite: "fi"}
	h.Fails = 2
	if h.choose(g, 3, nil) != "" {
		t.Fatal("early switch")
	}
	h.Fails++
	if got := h.choose(g, 3, func(tag string) bool { return tag != "ee" }); got != "nl" {
		t.Fatal(got)
	}
	h.Active = "nl"
	if got := h.choose(g, 3, func(tag string) bool { return tag != "ee" }); got != "se" {
		t.Fatal(got)
	}
	if h.choose(g, 3, func(string) bool { return false }) != "" {
		t.Fatal("all down")
	}
	h.sample(time.Now(), 30*time.Second, true, false)
	if h.Fails != 0 || h.StableSec != 0 {
		t.Fatal("reset")
	}
}
func TestFailoverOnlyKnownSelections(t *testing.T) {
	input := "- Selecting Override:\n  1   ee \n - Selects:\n 1  fi\n"
	if tag, err := parseGroupSelection(input, "fi", []string{"ee"}); err != nil || tag != "ee" {
		t.Fatal(tag, err)
	}
	for _, bad := range []string{"", input + "2 fi-2\n", input + input, "1 ee", "- Selecting Override:\n1 direct\n- Selects:\n1 fi", "- Selecting Override:\n1\n- Selects:\n1 de"} {
		if _, err := parseGroupSelection(bad, "fi", []string{"ee"}); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
func TestFailoverGroupSettings(t *testing.T) {
	d := t.TempDir()
	s := &serverState{cfg: appConfig{ActiveConfig: filepath.Join(d, "active.json"), DataDir: d}}
	if err := os.WriteFile(s.cfg.ActiveConfig, []byte(`{"api":{"services":["RoutingService"],"listen":"127.0.0.1:10085"},"outbounds":[{"tag":"fi","protocol":"vless"},{"tag":"ee","protocol":"vless"},{"tag":"lt","protocol":"vless"},{"tag":"direct","protocol":"freedom"}],"routing":{"balancers":[{"tag":"group","selector":["fi"]}]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	group := failoverGroup{BalancerTag: "group", Reserves: []string{"ee"}}
	set := func(g ...failoverGroup) bool {
		return s.updateFailoverSettings(map[string]any{"enabled": true, "groups": g})["ok"] == true
	}
	if !set(group) || set(group, group) {
		t.Fatal("group validation")
	}
	for _, bad := range []string{"ee2", "fi", "direct", "", "--help"} {
		if set(failoverGroup{BalancerTag: "group", Reserves: []string{bad}}) {
			t.Error(bad)
		}
	}
	if s.loadFailoverSettings().Groups[0].Reserves[0] != "ee" {
		t.Fatal("bad settings replaced good ones")
	}
	s.failoverGroups = map[string]groupHealth{"group": {Favorite: "fi", Active: "ee", StableSec: 111, Switches: 3}}
	if r := s.updateFailoverSettings(map[string]any{"intervalSec": 300}); r["ok"] != true || s.failoverGroups["group"].StableSec != 111 {
		t.Fatal("unrelated edits reset active group", r)
	}
	if set(failoverGroup{BalancerTag: "group", Reserves: []string{"lt"}}) {
		t.Fatal("removed active reserve")
	}
	if r := s.updateFailoverSettings(map[string]any{"enabled": false, "groups": []failoverGroup{}}); r["ok"] == true {
		t.Fatal("disabled and removed active reserve")
	}
	active, _ := s.readActiveConfig()
	active["outbounds"] = append(asArray(active["outbounds"]), map[string]any{"tag": "fi-extra", "protocol": "vless"})
	if _, err := groupFavorite(active, group); err == nil {
		t.Fatal("ambiguous prefix")
	}
}
func TestFailoverSharedBackupProbe(t *testing.T) {
	s := &serverState{}
	var calls atomic.Int32
	check := s.groupProbe(context.Background(), defaultFailoverSettings(), []any{map[string]any{"tag": "ee"}}, func(context.Context, int, map[string]any, []any, subscriptionCandidateCheckOptions) map[string]any {
		calls.Add(1)
		return map[string]any{"ok": true}
	})
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !check("ee") {
				t.Error("shared probe")
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
}

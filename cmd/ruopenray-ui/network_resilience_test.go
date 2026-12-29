package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestFDWarningBoundaryAndRearm(t *testing.T) {
	var alert fdAlert
	for _, tt := range []struct {
		used       int
		warn, emit bool
	}{
		{24575, false, false}, {24576, true, true}, {29000, true, false}, {23900, false, false},
		{24576, true, false}, {21000, false, false}, {24576, true, true},
	} {
		status := pressureCheck(map[string]any{"fd": tt.used, "fdLimit": 32768})
		if (status.Status == "warn") != tt.warn || alert.crossing(tt.used, 32768) != tt.emit {
			t.Fatalf("wrong warning for %+v", tt)
		}
	}
	if xrayFDHigh(100, 0) {
		t.Fatal("missing limit")
	}
}

func TestJointFailureNeedsTwoDistinctConfirmedFavorites(t *testing.T) {
	unavailable := func(tag string) groupCheckResult {
		return groupCheckResult{health: groupHealth{Active: tag, Favorite: tag, Fails: 1}}
	}
	a, b, c := unavailable("a"), unavailable("b"), unavailable("c")
	for _, other := range []groupCheckResult{a, {}, {health: groupHealth{Active: "backup", Favorite: "b", Fails: 1}}, {health: groupHealth{Active: "b", Favorite: "b", Fails: 1, Error: "bad selection"}}} {
		if got := confirmJointFailure([]groupCheckResult{a, other}, nil); len(got) != 0 {
			t.Fatal(got)
		}
	}
	recovered := func(tag string) bool { return tag == "b" }
	if got := confirmJointFailure([]groupCheckResult{a, b}, recovered); len(got) != 0 {
		t.Fatal(got)
	}
	if got := confirmJointFailure([]groupCheckResult{a, b, c}, recovered); !slices.Equal(got, []int{0, 2}) {
		t.Fatal(got)
	}
}

func TestLocalPeerMarker(t *testing.T) {
	dir := t.TempDir()
	s := &serverState{cfg: appConfig{DataDir: dir}}
	p := map[string]any{"routerMode": "tproxy", "lanInterface": "br-lan", "p2pDscp": 17}
	for _, tc := range []struct {
		config string
		ok     bool
	}{
		{"", false},
		{`{"source":"192.168.1.9","mac":"02:00:00:00:00:01","dscp":17}`, true},
		{`{"source":"192.168.1.9","mac":"02:00:00:00:00:01","dscp":0}`, false},
		{`{"source":"192.168.1.9","mac":"not-a-mac","dscp":17}`, false},
		{`{"source":"1.1.1.1","mac":"02:00:00:00:00:01","dscp":17}`, false},
		{`{"source":"192.168.1.9 return","mac":"02:00:00:00:00:01","dscp":17}`, false},
	} {
		if tc.config != "" {
			if err := os.WriteFile(filepath.Join(dir, "p2p-dscp.json"), []byte(tc.config), 0600); err != nil {
				t.Fatal(err)
			}
		}
		body, _ := s.nativeNft(p)
		if strings.Contains(body, "RuOpenRay marked peers") != tc.ok {
			t.Fatal(body)
		}
		if tc.ok {
			for _, term := range []string{"ip saddr 192.168.1.9 ether saddr 02:00:00:00:00:01 ip dscp 0x11", "ct direction original", "th dport != { 53, 80, 443, 853", "ip dscp set cs0 return"} {
				if !strings.Contains(body, term) {
					t.Fatal(body)
				}
			}
			if strings.Index(body, "RuOpenRay marked peers") >= strings.LastIndex(body, "counter tproxy ip") {
				t.Fatal(body)
			}
		}
	}
}

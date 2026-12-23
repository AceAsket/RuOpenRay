package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestSeparateGeoTargets(t *testing.T) {
	geoip, geosite := separateGeoTargets("runet")
	if geoip != "runet-geoip.dat" || geosite != "runet-geosite.dat" {
		t.Fatalf("unexpected targets: %s %s", geoip, geosite)
	}
}

func TestNormalizeGeoPresetOverridesKeepsMode(t *testing.T) {
	overrides := normalizeGeoPresetOverrides(map[string]map[string]any{
		"runetfreedom": {"mode": "separate", "target": "runet"},
	})
	if overrides["runetfreedom"]["mode"] != "separate" {
		t.Fatalf("expected separate mode, got %#v", overrides["runetfreedom"])
	}
}

func TestGeoDownloadUsesETagAndHandles304(t *testing.T) {
	s := reliabilityState(t)
	s.cfg.GeoDir = t.TempDir()
	cfgBody := []byte(`{"routing":{"rules":[{"type":"field","domain":["ext:allow-domains.dat:russia-inside"],"outboundTag":"direct"}]}}`)
	if err := os.WriteFile(s.cfg.ActiveConfig, cfgBody, 0o600); err != nil {
		t.Fatal(err)
	}
	payload := validGeoFixture(t, "etag-v1")
	var hits, notModified int
	var gotINM, gotIMS string
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		gotINM = r.Header.Get("If-None-Match")
		gotIMS = r.Header.Get("If-Modified-Since")
		if gotINM == `"geo-v1"` {
			notModified++
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"geo-v1"`)
		w.Header().Set("Last-Modified", "Wed, 23 Dec 2026 20:00:00 GMT")
		_, _ = w.Write(payload)
	}))
	defer remote.Close()

	run := func() map[string]any {
		return s.runGeoTransaction(false, false, func(stage *serverState) map[string]any {
			upd := stage.downloadGeoFile("allow-domains.dat", remote.URL+"/allow-domains.dat", false)
			return map[string]any{"ok": upd["ok"] == true, "updates": []map[string]any{upd}}
		})
	}
	first := run()
	if first["ok"] != true || hits != 1 || notModified != 0 {
		t.Fatalf("first run: hits=%d 304=%d res=%#v", hits, notModified, first)
	}
	second := run()
	if second["ok"] != true || second["unchanged"] != true || notModified != 1 || gotINM != `"geo-v1"` || gotIMS == "" {
		t.Fatalf("second run: hits=%d 304=%d inm=%q ims=%q res=%#v", hits, notModified, gotINM, gotIMS, second)
	}
	if err := os.Remove(filepath.Join(s.cfg.GeoDir, "allow-domains.dat")); err != nil {
		t.Fatal(err)
	}
	third := run()
	if third["ok"] != true || gotINM != "" || notModified != 1 {
		t.Fatalf("third run after delete: hits=%d 304=%d inm=%q res=%#v", hits, notModified, gotINM, third)
	}
}

func TestGeoUpdateSkipsUnusedGeoip(t *testing.T) {
	s := reliabilityState(t)
	s.cfg.GeoDir = t.TempDir()
	s.geoStaging = true
	s.geoLiveDir = s.cfg.GeoDir
	data := validGeoFixture(t, "skip-geoip")
	var geoipHits, geositeHits int
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/geoip.dat" {
			geoipHits++
		} else {
			geositeHits++
		}
		_, _ = w.Write(data)
	}))
	defer remote.Close()
	if err := os.WriteFile(s.cfg.ActiveConfig, []byte(`{"routing":{"rules":[{"type":"field","domain":["geosite:youtube"],"outboundTag":"direct"}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	res := s.updateGeoStaged(map[string]any{
		"preset":          "custom",
		"geoipUrl":        remote.URL + "/geoip.dat",
		"geositeUrl":      remote.URL + "/geosite.dat",
		"skipUnusedGeoip": true,
	})
	if res["ok"] != true || geoipHits != 0 || geositeHits != 1 {
		t.Fatalf("expected geoip skipped: geoipHits=%d geositeHits=%d res=%#v", geoipHits, geositeHits, res)
	}
	if err := os.WriteFile(s.cfg.ActiveConfig, []byte(`{"routing":{"rules":[{"type":"field","ip":["geoip:private"],"outboundTag":"direct"}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	res2 := s.updateGeoStaged(map[string]any{
		"preset":          "custom",
		"geoipUrl":        remote.URL + "/geoip.dat",
		"geositeUrl":      remote.URL + "/geosite.dat",
		"skipUnusedGeoip": true,
	})
	if res2["ok"] != true || geoipHits != 1 || geositeHits != 2 {
		t.Fatalf("expected geoip downloaded when referenced: geoipHits=%d geositeHits=%d res=%#v", geoipHits, geositeHits, res2)
	}
}

func TestGeoSchedulePreservesSkipUnusedGeoipWhenOmitted(t *testing.T) {
	s := reliabilityState(t)
	seed := []byte(`{"enabled":false,"interval":"daily","weekday":"0","time":"04:30","preset":"loyalsoldier","presets":["loyalsoldier"],"customSourceIds":[],"backup":false,"skipUnusedGeoip":true}`)
	if err := os.WriteFile(s.geoSchedulePath(), seed, 0o600); err != nil {
		t.Fatal(err)
	}
	res := s.saveGeoSchedule(map[string]any{"enabled": false, "interval": "daily", "time": "04:30", "presets": []string{"loyalsoldier"}})
	if res["ok"] != true {
		t.Fatalf("saveGeoSchedule failed: %#v", res)
	}
	if s.geoSchedule()["skipUnusedGeoip"] != true {
		t.Fatalf("expected skipUnusedGeoip preserved as true, got %#v", s.geoSchedule()["skipUnusedGeoip"])
	}
	resOff := s.saveGeoSchedule(map[string]any{"enabled": false, "interval": "daily", "time": "04:30", "presets": []string{"loyalsoldier"}, "skipUnusedGeoip": false})
	if resOff["ok"] != true || s.geoSchedule()["skipUnusedGeoip"] != false {
		t.Fatalf("expected explicit false to clear skipUnusedGeoip, got %#v", s.geoSchedule()["skipUnusedGeoip"])
	}
}

func TestExtraGeoPresetUsesSavedDownloadURL(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		name := "current editor"
		if legacy {
			name = "legacy editor"
		}
		t.Run(name, func(t *testing.T) {
			s := reliabilityState(t)
			s.cfg.GeoDir = t.TempDir()
			s.geoStaging = true
			want := validGeoFixture(t, "override")
			remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/new.dat" {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				_, _ = w.Write(want)
			}))
			defer remote.Close()
			override := map[string]any{"geositeUrl": remote.URL + "/new.dat"}
			if legacy {
				override["url"] = override["geositeUrl"]
				override["geositeUrl"] = remote.URL + "/old.dat"
			}
			saved := s.saveGeoPresetOverrides(map[string]any{
				"overrides": map[string]any{"antifilter-community": override},
			})
			if saved["ok"] != true {
				t.Fatal(saved)
			}
			result := s.updateGeoStaged(map[string]any{"preset": "antifilter-community"})
			if result["ok"] != true {
				t.Fatal(result["stderr"])
			}
			actual, err := os.ReadFile(filepath.Join(s.cfg.GeoDir, "LoyalsoldierSite.dat"))
			if err != nil || !bytes.Equal(actual, want) {
				t.Fatalf("extra DAT was not downloaded from the saved URL: %v", err)
			}
		})
	}
}

func TestGeoSaveHandlersRejectEmptyPayload(t *testing.T) {
	s := reliabilityState(t)
	s.cfg.GeoDir = t.TempDir()

	if res := s.saveGeoCustomSources(map[string]any{}); res["ok"] == true {
		t.Fatalf("empty saveGeoCustomSources payload must fail: %#v", res)
	}
	if res := s.saveGeoUserLists(map[string]any{}); res["ok"] == true {
		t.Fatalf("empty saveGeoUserLists payload must fail: %#v", res)
	}
	if res := s.saveGeoPresetOverrides(map[string]any{}); res["ok"] == true {
		t.Fatalf("empty saveGeoPresetOverrides payload must fail: %#v", res)
	}
}

func TestGeoPresetOverridesAndDownloadRejectTraversal(t *testing.T) {
	overrides := normalizeGeoPresetOverrides(map[string]map[string]any{
		"runetfreedom": {"mode": "invalid-mode", "target": "../etc/passwd"},
	})
	if len(overrides) != 0 {
		t.Fatalf("invalid mode and non-.dat traversal target should be stripped, got %#v", overrides)
	}

	s := reliabilityState(t)
	s.cfg.GeoDir = t.TempDir()
	if err := s.downloadGeoFile("https://example.com/test.dat", "../escape.dat"); err == nil {
		t.Fatalf("downloadGeoFile must reject path traversal target")
	}
}

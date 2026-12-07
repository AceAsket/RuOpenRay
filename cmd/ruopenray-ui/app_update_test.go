package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseAppReleaseIgnoresTinyAssetSize(t *testing.T) {
	raw := map[string]any{
		"tag_name": "v0.3.8",
		"assets": []any{
			map[string]any{
				"name":                 ruOpenRayAssetName(),
				"browser_download_url": "https://example.test/ruopenray-ui",
				"size":                 float64(8),
			},
		},
	}
	release := parseAppRelease(raw)
	if got := release["assetSize"]; got != 0 {
		t.Fatalf("assetSize = %v, want 0 for suspicious tiny asset", got)
	}
}

func TestParseAppReleaseKeepsBinaryAssetSize(t *testing.T) {
	raw := map[string]any{
		"tag_name": "v0.3.8",
		"assets": []any{
			map[string]any{
				"name":                 ruOpenRayAssetName(),
				"browser_download_url": "https://example.test/ruopenray-ui",
				"size":                 float64(8 * 1024 * 1024),
			},
		},
	}
	release := parseAppRelease(raw)
	if got := release["assetSize"]; got != 8*1024*1024 {
		t.Fatalf("assetSize = %v, want %d", got, 8*1024*1024)
	}
}

func TestFetchAppLatestReleaseStableUsesLatestEndpoint(t *testing.T) {
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.URL.RequestURI())
		if r.URL.Path == "/releases/latest" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name":   "v0.7.4",
				"name":       "v0.7.4",
				"prerelease": false,
				"draft":      false,
			})
			return
		}
		http.Error(w, "unexpected endpoint", http.StatusInternalServerError)
	}))
	defer srv.Close()

	rel, err := fetchAppLatestRelease(srv.Client(), srv.URL, "stable")
	if err != nil {
		t.Fatalf("fetchAppLatestRelease stable failed: %v", err)
	}
	if rel["tag"] != "v0.7.4" || rel["channel"] != "stable" {
		t.Fatalf("got %#v, want tag=v0.7.4 channel=stable", rel)
	}
	if len(hits) != 1 || hits[0] != "/releases/latest" {
		t.Fatalf("unexpected requests: %#v", hits)
	}
}

func TestFetchAppLatestReleaseStablePaginatesPast100Prereleases(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			// Simulate a prerelease tag accidentally published without GitHub's prerelease flag.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name":   "v0.8.0-rc.1",
				"name":       "v0.8.0-rc.1",
				"prerelease": false,
				"draft":      false,
			})
		case "/releases":
			page := r.URL.Query().Get("page")
			if page == "1" {
				items := make([]map[string]any, 0, appReleasePageSize)
				for i := appReleasePageSize; i >= 1; i-- {
					items = append(items, map[string]any{
						"tag_name":   fmt.Sprintf("v0.8.0-test.%d", i),
						"name":       fmt.Sprintf("v0.8.0-test.%d", i),
						"prerelease": true,
						"draft":      false,
					})
				}
				_ = json.NewEncoder(w).Encode(items)
				return
			}
			if page == "2" {
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{
						"tag_name":   "v0.7.4",
						"name":       "v0.7.4",
						"prerelease": false,
						"draft":      false,
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	rel, err := fetchAppLatestRelease(srv.Client(), srv.URL, "stable")
	if err != nil {
		t.Fatalf("fetchAppLatestRelease paginated stable failed: %v", err)
	}
	if rel["tag"] != "v0.7.4" {
		t.Fatalf("got tag=%v, want v0.7.4 from page 2", rel["tag"])
	}
}

func TestFetchAppLatestReleaseStableReturnsEmptyOn404(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()

	rel, err := fetchAppLatestRelease(srv.Client(), srv.URL, "stable")
	if err != nil {
		t.Fatalf("fetchAppLatestRelease 404 returned err: %v", err)
	}
	if rel["tag"] != "" || rel["update"] != false {
		t.Fatalf("got %#v, want empty release result", rel)
	}
}

func TestFetchAppLatestReleaseTestScansAllPagesForHigherVersion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/releases" {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Query().Get("page") {
		case "1":
			items := make([]map[string]any, 0, appReleasePageSize)
			for i := appReleasePageSize; i >= 1; i-- {
				items = append(items, map[string]any{
					"tag_name":   fmt.Sprintf("v0.7.%d", i),
					"name":       fmt.Sprintf("v0.7.%d", i),
					"prerelease": false,
					"draft":      false,
				})
			}
			_ = json.NewEncoder(w).Encode(items)
		case "2":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"tag_name":   "v0.8.0-rc.1",
					"name":       "v0.8.0-rc.1",
					"prerelease": true,
					"draft":      false,
				},
			})
		default:
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		}
	}))
	defer srv.Close()

	rel, err := fetchAppLatestRelease(srv.Client(), srv.URL, "test")
	if err != nil {
		t.Fatalf("fetchAppLatestRelease test failed: %v", err)
	}
	if rel["tag"] != "v0.8.0-rc.1" || rel["channel"] != "test" {
		t.Fatalf("got %#v, want tag=v0.8.0-rc.1 channel=test", rel)
	}
}

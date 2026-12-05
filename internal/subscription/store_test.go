package subscription

import (
	"path/filepath"
	"testing"
)

func TestPoolHWIDRequiresConsent(t *testing.T) {
	on, off := true, false
	for _, choice := range []*bool{nil, &off, &on} {
		pool := Pool{SendHWID: choice}
		want := choice == &on
		if PoolSendHWID(pool) != want || PublicPool(pool)["sendHwid"] != want {
			t.Fatalf("pool HWID consent should be %t", want)
		}
	}
}

func TestUpsertPoolReplacesExisting(t *testing.T) {
	store := Store{Pools: []Pool{{Tag: "proxy", URL: "old"}, {Tag: "other", URL: "keep"}}}
	next := UpsertPool(store, Pool{Tag: "proxy", URL: "new"})
	if len(next.Pools) != 2 {
		t.Fatalf("pool count = %d, want 2", len(next.Pools))
	}
	if next.Pools[0].URL != "new" || next.Pools[1].URL != "keep" {
		t.Fatalf("unexpected pools: %#v", next.Pools)
	}
}

func TestSaveLoadStoreKeepsEmptyPoolsArray(t *testing.T) {
	path := filepath.Join(t.TempDir(), "subscriptions.json")
	if err := SaveStore(path, Store{}); err != nil {
		t.Fatalf("SaveStore returned error: %v", err)
	}
	loaded := LoadStore(path)
	if loaded.Pools == nil {
		t.Fatal("LoadStore returned nil Pools, want empty slice")
	}
}

func TestRemovePoolDeletesByTag(t *testing.T) {
	store := Store{Pools: []Pool{{Tag: "first", URL: "drop"}, {Tag: "second", URL: "keep"}}}
	next, removed := RemovePool(store, "first")
	if !removed {
		t.Fatal("RemovePool removed = false, want true")
	}
	if len(next.Pools) != 1 || next.Pools[0].Tag != "second" {
		t.Fatalf("unexpected pools after remove: %#v", next.Pools)
	}
}

func TestPublicPoolActiveCandidate(t *testing.T) {
	pool := Pool{
		Tag:    "proxy",
		Active: 1,
		Candidates: []map[string]any{
			{"tag": "one", "protocol": "vless"},
			{"tag": "two", "protocol": "trojan"},
		},
	}
	public := PublicPool(pool)
	if public["count"] != 2 {
		t.Fatalf("count = %v, want 2", public["count"])
	}
	active, ok := public["activeCandidate"].(map[string]any)
	if !ok || active["tag"] != "two" {
		t.Fatalf("unexpected active candidate: %#v", public["activeCandidate"])
	}
}

func TestPublicPoolMissingActiveCandidate(t *testing.T) {
	pool := Pool{
		Tag:           "proxy",
		Active:        -1,
		ActiveMissing: true,
		MissingCandidate: map[string]any{
			"tag":      "gone",
			"protocol": "vless",
			"settings": map[string]any{
				"vnext": []any{map[string]any{"address": "gone.example", "port": 443}},
			},
		},
		Candidates: []map[string]any{{"tag": "new", "protocol": "vless"}},
	}
	public := PublicPool(pool)
	if public["activeMissing"] != true {
		t.Fatalf("activeMissing = %v, want true", public["activeMissing"])
	}
	active, ok := public["activeCandidate"].(map[string]any)
	if !ok || len(active) != 0 {
		t.Fatalf("active candidate should be empty when missing: %#v", public["activeCandidate"])
	}
	missing, ok := public["missingCandidate"].(map[string]any)
	if !ok || missing["tag"] != "gone" || missing["address"] != "gone.example" {
		t.Fatalf("unexpected missing candidate: %#v", public["missingCandidate"])
	}
}

func TestPublicPoolMasksURLPassword(t *testing.T) {
	pool := Pool{Tag: "private", URL: "https://user:secret@example.com/sub"}
	public := PublicPool(pool)
	if public["url"] != "https://user:masked@example.com/sub" {
		t.Fatalf("url = %v, want masked password", public["url"])
	}
}

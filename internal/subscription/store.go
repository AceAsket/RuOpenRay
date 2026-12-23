package subscription

import (
	"encoding/json"
	"log"
	"net/url"
	"os"
	"path/filepath"

	"github.com/AceAsket/RuOpenRay/internal/proxy"
)

type Pool struct {
	Tag              string                      `json:"tag"`
	URL              string                      `json:"url"`
	UserAgent        string                      `json:"userAgent,omitempty"`
	SendHWID         *bool                       `json:"sendHwid,omitempty"`
	Format           string                      `json:"format,omitempty"`
	ProfileTitle     string                      `json:"profileTitle,omitempty"`
	UserInfo         *proxy.SubscriptionUserInfo `json:"userInfo,omitempty"`
	Warnings         []string                    `json:"warnings,omitempty"`
	Active           int                         `json:"active"`
	ActiveMissing    bool                        `json:"activeMissing,omitempty"`
	MissingCandidate map[string]any              `json:"missingCandidate,omitempty"`
	UpdatedAt        string                      `json:"updatedAt"`
	Candidates       []map[string]any            `json:"candidates"`
}

func PoolSendHWID(pool Pool) bool {
	return pool.SendHWID != nil && *pool.SendHWID
}

type Store struct {
	Pools []Pool `json:"pools"`
}

func LoadStore(path string) Store {
	var store Store
	body, err := os.ReadFile(path)
	if err == nil {
		if err := json.Unmarshal(body, &store); err != nil {
			log.Print("subscription store: invalid JSON")
			store = Store{}
		}
	}
	if store.Pools == nil {
		store.Pools = []Pool{}
	}
	return store
}

func SaveStore(path string, store Store) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	body, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, body, 0o600)
}

func MaskURL(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if rawURL == "" {
		return ""
	}
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return "[masked]"
	}
	return parsed.Scheme + "://" + parsed.Host + "/…"
}

func PublicPool(pool Pool) map[string]any {
	candidates := []map[string]any{}
	for _, candidate := range pool.Candidates {
		candidates = append(candidates, proxy.OutboundSummary(candidate))
	}
	active := map[string]any{}
	if pool.Active >= 0 && pool.Active < len(pool.Candidates) {
		active = proxy.OutboundSummary(pool.Candidates[pool.Active])
	}
	missing := map[string]any{}
	if pool.ActiveMissing && pool.MissingCandidate != nil {
		missing = proxy.OutboundSummary(pool.MissingCandidate)
	}
	out := map[string]any{
		"tag": pool.Tag, "url": MaskURL(pool.URL), "active": pool.Active, "updatedAt": pool.UpdatedAt,
		"count": len(pool.Candidates), "activeCandidate": active, "activeMissing": pool.ActiveMissing,
		"missingCandidate": missing, "candidates": candidates,
		"sendHwid": PoolSendHWID(pool),
	}
	if pool.UserAgent != "" {
		out["userAgent"] = pool.UserAgent
	}
	if pool.Format != "" {
		out["format"] = pool.Format
	}
	if pool.ProfileTitle != "" {
		out["profileTitle"] = pool.ProfileTitle
	}
	if pool.UserInfo != nil {
		out["userInfo"] = pool.UserInfo
	}
	if len(pool.Warnings) > 0 {
		out["warnings"] = pool.Warnings
	}
	return out
}

func PublicPools(store Store) []map[string]any {
	pools := []map[string]any{}
	for _, pool := range store.Pools {
		pools = append(pools, PublicPool(pool))
	}
	return pools
}

func FindPoolIndex(store Store, tag string) int {
	for index, pool := range store.Pools {
		if pool.Tag == tag {
			return index
		}
	}
	return -1
}

func UpsertPool(store Store, pool Pool) Store {
	for index := range store.Pools {
		if store.Pools[index].Tag == pool.Tag {
			store.Pools[index] = pool
			return store
		}
	}
	store.Pools = append([]Pool{pool}, store.Pools...)
	return store
}

func RemovePool(store Store, tag string) (Store, bool) {
	next := Store{Pools: []Pool{}}
	removed := false
	for _, pool := range store.Pools {
		if pool.Tag == tag {
			removed = true
			continue
		}
		next.Pools = append(next.Pools, pool)
	}
	return next, removed
}

func NormalizeActive(active int, candidates int) int {
	if candidates <= 0 || active < 0 || active >= candidates {
		return 0
	}
	return active
}

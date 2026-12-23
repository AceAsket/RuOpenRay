package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	rproxy "github.com/AceAsket/RuOpenRay/internal/proxy"
	rsubscription "github.com/AceAsket/RuOpenRay/internal/subscription"
)

func (s *serverState) subscriptionStorePath() string {
	return filepath.Join(s.cfg.DataDir, "subscriptions.json")
}

func (s *serverState) readSubscriptionStore() rsubscription.Store {
	store := rsubscription.LoadStore(s.subscriptionStorePath())
	for i := range store.Pools {
		if strings.HasPrefix(store.Pools[i].URL, secretBoxPrefix) {
			if plain, err := s.decryptSecret(store.Pools[i].URL); err == nil {
				store.Pools[i].URL = plain
			}
		}
	}
	return store
}

// Call under the mutation lock after network checks finish. Unrelated pool
// edits can be kept, but the checked pool and its proxy dependencies must match.
func (s *serverState) checkedSubscriptionState(pool rsubscription.Pool, outbounds []any) (map[string]any, rsubscription.Store, int, error) {
	cfg, err := s.readActiveConfig()
	if err != nil {
		return nil, rsubscription.Store{}, -1, err
	}
	store := s.readSubscriptionStore()
	index := rsubscription.FindPoolIndex(store, pool.Tag)
	if index < 0 || !reflect.DeepEqual(store.Pools[index], pool) || !reflect.DeepEqual(asArray(cfg["outbounds"]), outbounds) {
		return nil, rsubscription.Store{}, -1, errSubscriptionCheckStale
	}
	return cfg, store, index, nil
}

var errSubscriptionCheckStale = fmt.Errorf("Подписка или серверы изменились во время проверки. Запустите проверку снова.")

func (s *serverState) writeSubscriptionStore(store rsubscription.Store) error {
	var outbounds []any
	for _, pool := range store.Pools {
		for _, outbound := range pool.Candidates {
			outbounds = append(outbounds, outbound)
		}
	}
	return s.withAdGuardBootstrap(map[string]any{"outbounds": outbounds}, func() error { return s.writeSubscriptionStoreRaw(store) })
}

func (s *serverState) writeSubscriptionStoreRaw(store rsubscription.Store) error {
	if err := os.MkdirAll(s.cfg.DataDir, 0700); err != nil {
		return err
	}
	stored := store
	if len(store.Pools) > 0 {
		stored.Pools = make([]rsubscription.Pool, len(store.Pools))
		copy(stored.Pools, store.Pools)
		for i := range stored.Pools {
			enc, err := s.sealSubscriptionURL(stored.Pools[i].URL)
			if err != nil {
				return err
			}
			stored.Pools[i].URL = enc
		}
	}
	body, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.subscriptionStorePath(), body, 0600)
}

func (s *serverState) subscriptionReport() map[string]any {
	store := s.readSubscriptionStore()
	return map[string]any{"ok": true, "pools": rsubscription.PublicPools(store), "schedule": s.subscriptionSchedule()}
}

func (s *serverState) saveSubscriptionPool(w http.ResponseWriter, r *http.Request) {
	payload, _ := readJSON(w, r)
	tag := strings.TrimSpace(fmt.Sprint(payload["tag"]))
	if tag == "" || tag == "<nil>" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "Укажите стабильный outbound tag для подписки"})
		return
	}
	candidates := []map[string]any{}
	for _, item := range asArray(payload["outbounds"]) {
		if outbound, ok := item.(map[string]any); ok && fmt.Sprint(outbound["tag"]) != "" {
			candidates = append(candidates, outbound)
		}
	}
	if len(candidates) == 0 {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "В подписке нет кандидатов для pool"})
		return
	}
	active := rsubscription.NormalizeActive(number(payload["active"], 0), len(candidates))
	store := s.readSubscriptionStore()
	rawURL := trimmedPayloadString(payload, "url")
	previousConsent := false
	if index := rsubscription.FindPoolIndex(store, tag); index >= 0 && store.Pools[index].URL == rawURL {
		previousConsent = rsubscription.PoolSendHWID(store.Pools[index])
	}
	sendHWID := boolPayload(payload, "sendHwid", previousConsent)
	var userInfo *rproxy.SubscriptionUserInfo
	if rawInfo, ok := payload["userInfo"].(map[string]any); ok && len(rawInfo) > 0 {
		rawBytes, _ := json.Marshal(rawInfo)
		var parsed rproxy.SubscriptionUserInfo
		if json.Unmarshal(rawBytes, &parsed) == nil {
			userInfo = &parsed
		}
	}
	pool := rsubscription.Pool{
		Tag:           tag,
		URL:           rawURL,
		UserAgent:     trimmedPayloadString(payload, "userAgent"),
		SendHWID:      &sendHWID,
		Format:        trimmedPayloadString(payload, "format"),
		ProfileTitle:  trimmedPayloadString(payload, "profileTitle"),
		UserInfo:      userInfo,
		Warnings:      stringList(payload["warnings"]),
		Active:        active,
		ActiveMissing: false,
		UpdatedAt:     time.Now().Format(time.RFC3339),
		Candidates:    candidates,
	}
	store = rsubscription.UpsertPool(store, pool)
	if err := s.writeSubscriptionStore(store); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "pool": rsubscription.PublicPool(pool)})
}

func (s *serverState) deleteSubscriptionPool(w http.ResponseWriter, r *http.Request) {
	payload, _ := readJSON(w, r)
	tag := strings.TrimSpace(fmt.Sprint(payload["tag"]))
	if tag == "" || tag == "<nil>" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "Укажите подписку для удаления"})
		return
	}
	store, removed := rsubscription.RemovePool(s.readSubscriptionStore(), tag)
	if !removed {
		writeJSON(w, 404, map[string]any{"ok": false, "error": "Подписка не найдена"})
		return
	}
	if err := s.writeSubscriptionStore(store); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "tag": tag})
}

func (s *serverState) selectSubscriptionCandidate(w http.ResponseWriter, r *http.Request) {
	payload, _ := readJSON(w, r)
	tag := strings.TrimSpace(fmt.Sprint(payload["tag"]))
	store := s.readSubscriptionStore()
	previousStore := rsubscription.Store{Pools: append([]rsubscription.Pool(nil), store.Pools...)}
	poolIndex := rsubscription.FindPoolIndex(store, tag)
	if poolIndex < 0 {
		writeJSON(w, 404, map[string]any{"ok": false, "error": "Subscription pool не найден"})
		return
	}
	pool := store.Pools[poolIndex]
	if len(pool.Candidates) == 0 {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "В pool нет серверов"})
		return
	}
	selected := number(payload["index"], -1)
	if selected < 0 || selected >= len(pool.Candidates) {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "Выбранный сервер подписки не найден"})
		return
	}

	cfg, err := s.readActiveConfig()
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	outbounds := asArray(cfg["outbounds"])
	cfg["outbounds"] = rproxy.ReplaceOutboundByTag(outbounds, pool.Tag, cloneSubscriptionOutbound(pool.Candidates[selected], activeOutboundByTag(outbounds, pool.Tag), pool.Tag))
	test := s.validateConfig(cfg)
	if test["ok"] != true {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "Xray отклонил конфигурацию выбранного сервера", "test": test})
		return
	}
	backup, err := s.backupActive("subscription-select")
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "Не удалось создать резервную копию"})
		return
	}
	_, restoreProfile, err := s.writeCandidateProfile(cfg, backup)
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error(), "backup": backup})
		return
	}

	pool.Active = selected
	pool.ActiveMissing = false
	pool.MissingCandidate = nil
	pool.UpdatedAt = time.Now().Format(time.RFC3339)
	store.Pools[poolIndex] = pool
	if err := s.writeSubscriptionStore(store); err != nil {
		restoreErr := s.restoreSubscriptionConfig(backup)
		profileErr := restoreProfile()
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error(), "backup": backup, "restoreError": fmt.Sprint(restoreErr), "profileRollbackError": fmt.Sprint(profileErr)})
		return
	}
	restart := map[string]any{"ok": true, "stdout": "Xray не перезапущен"}
	if boolPayload(payload, "restart", true) {
		restart = s.restartSubscriptionWithRollback(backup)
	}
	if restart["ok"] != true {
		if err := restoreProfile(); err != nil {
			restart["profileRollbackError"] = err.Error()
		}
		if err := s.writeSubscriptionStoreRaw(previousStore); err != nil {
			restart["storeRollbackError"] = err.Error()
		}
	}
	writeJSON(w, 200, map[string]any{
		"ok": restart["ok"], "pool": rsubscription.PublicPool(pool),
		"selected": rproxy.OutboundSummary(pool.Candidates[selected]), "backup": backup, "restart": restart,
	})
}

type subscriptionCandidateCheckOptions struct {
	mode      string
	probeURL  string
	timeoutMs int
	attempts  int
	robust    bool
}

type subscriptionCandidateProbe func(context.Context, int, map[string]any, []any, subscriptionCandidateCheckOptions) map[string]any

func normalizeSubscriptionCandidateCheckOptions(payload map[string]any) subscriptionCandidateCheckOptions {
	checkMode := strings.ToLower(firstNonEmpty(fmt.Sprint(payload["mode"]), "http"))
	if checkMode != "endpoint" && checkMode != "http" {
		checkMode = "http"
	}
	robust := boolPayload(payload, "robust", false)
	probeURL := firstNonEmpty(fmt.Sprint(payload["url"]), "https://www.gstatic.com/generate_204")
	timeoutMs := number(payload["timeoutMs"], 5000)
	attempts := number(payload["attempts"], 1)
	if timeoutMs < 300 {
		timeoutMs = 300
	}
	if robust && checkMode == "http" && timeoutMs < 5000 {
		timeoutMs = 5000
	}
	if timeoutMs > 15000 {
		timeoutMs = 15000
	}
	if attempts < 1 {
		attempts = 1
	}
	if robust && (checkMode == "http" || checkMode == "endpoint") && attempts < 3 {
		attempts = 3
	}
	if attempts > 5 {
		attempts = 5
	}
	return subscriptionCandidateCheckOptions{
		mode:      checkMode,
		probeURL:  probeURL,
		timeoutMs: timeoutMs,
		attempts:  attempts,
		robust:    robust,
	}
}

func (s *serverState) checkSubscriptionCandidateResult(ctx context.Context, index int, candidate map[string]any, all []any, options subscriptionCandidateCheckOptions) map[string]any {
	summary := rproxy.OutboundSummary(candidate)
	result := map[string]any{
		"index":    index,
		"tag":      summary["tag"],
		"protocol": summary["protocol"],
		"address":  summary["address"],
		"port":     summary["port"],
		"network":  summary["network"],
		"security": summary["security"],
		"method":   options.mode,
		"url":      options.probeURL,
	}
	ok := false
	var err error
	address := fmt.Sprint(summary["address"])
	portValue := number(summary["port"], 0)
	endpointTimeoutMs := options.timeoutMs
	if options.mode != "endpoint" && endpointTimeoutMs > 3000 {
		endpointTimeoutMs = 3000
	}
	if portValue > 0 && address != "" {
		pingTimeoutMs := endpointTimeoutMs
		if pingTimeoutMs > 1500 {
			pingTimeoutMs = 1500
		}
		ping := directPingProbe(address, pingTimeoutMs)
		result["ping"] = ping
		result["pingOk"] = ping["ok"] == true
		if pingLatency := number(ping["latencyMs"], 0); pingLatency > 0 {
			result["pingLatencyMs"] = pingLatency
		}
	}
	if options.mode == "endpoint" {
		latency, endpointOK, endpointErr := directEndpointTCPProbe(ctx, address, portValue, endpointTimeoutMs, options.attempts)
		ok = endpointOK
		err = endpointErr
		result["endpointOk"] = endpointOK
		if endpointOK {
			result["endpointLatencyMs"] = latency
			result["latencyMs"] = latency
		}
	} else {
		latency, endpointOK, endpointErr := directEndpointTCPProbe(ctx, address, portValue, endpointTimeoutMs, 1)
		result["endpointOk"] = endpointOK
		if endpointOK {
			result["endpointLatencyMs"] = latency
		}
		if endpointErr != nil {
			result["endpointError"] = endpointErr.Error()
		}
		latency, httpOK, probeResults, httpErr := s.subscriptionTrafficProbeWithConfig(ctx, candidate, all, options.probeURL, options.timeoutMs, options.attempts)
		result["probeResults"] = probeResults
		if httpErr != nil {
			result["errorCode"] = subscriptionProbeCode(httpErr)
		}
		ok = httpOK
		err = httpErr
		result["httpOk"] = httpOK
		if httpOK {
			result["httpLatencyMs"] = latency
			result["latencyMs"] = latency
		}
	}
	result["ok"] = ok
	result["checkedAt"] = time.Now().UTC().Format(time.RFC3339Nano)
	if err != nil {
		result["error"] = err.Error()
	}
	return result
}

func (s *serverState) checkSubscriptionCandidate(w http.ResponseWriter, r *http.Request) {
	s.checkSubscriptionCandidateWithProbe(w, r, s.checkSubscriptionCandidateResult)
}

func (s *serverState) checkSubscriptionCandidateWithProbe(w http.ResponseWriter, r *http.Request, probe subscriptionCandidateProbe) {
	payload, _ := readJSON(w, r)
	tag := strings.TrimSpace(fmt.Sprint(payload["tag"]))
	index := number(payload["index"], -1)
	store := s.readSubscriptionStore()
	poolIndex := rsubscription.FindPoolIndex(store, tag)
	if poolIndex < 0 {
		writeJSON(w, 404, map[string]any{"ok": false, "error": "Subscription pool не найден"})
		return
	}
	pool := store.Pools[poolIndex]
	if index < 0 || index >= len(pool.Candidates) {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "Сервер подписки не найден"})
		return
	}
	cfg, err := s.readActiveConfig()
	if err != nil && !os.IsNotExist(err) {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "Не удалось прочитать активную конфигурацию"})
		return
	}
	outbounds := asArray(cfg["outbounds"])
	candidate := cloneSubscriptionOutbound(pool.Candidates[index], activeOutboundByTag(outbounds, pool.Tag), fmt.Sprint(pool.Candidates[index]["tag"]))
	result := probe(r.Context(), index, candidate, outbounds, normalizeSubscriptionCandidateCheckOptions(payload))
	if r.Context().Err() != nil {
		return
	}
	saveError := ""
	if err := s.saveSubscriptionCandidateCheckResults(tag, []map[string]any{result}); err != nil {
		saveError = err.Error()
	}
	response := map[string]any{"ok": true, "tag": tag, "index": index, "result": result, "saved": saveError == ""}
	if saveError != "" {
		response["saveError"] = saveError
	}
	writeJSON(w, 200, response)
}

func subscriptionCandidateTag(poolTag string, candidate map[string]any, index int) string {
	prefix := slugID(poolTag, "subscription")
	base := slugID(rproxy.OutboundDisplayTag(candidate), fmt.Sprintf("server-%d", index+1))
	tag := strings.Trim(prefix+"-"+base, "-")
	if len(tag) > 96 {
		tag = strings.Trim(tag[:96], "-")
	}
	if tag == "" {
		return fmt.Sprintf("subscription-server-%d", index+1)
	}
	return tag
}

func (s *serverState) exportSubscriptionCandidates(w http.ResponseWriter, r *http.Request) {
	payload, _ := readJSON(w, r)
	tag := strings.TrimSpace(fmt.Sprint(payload["tag"]))
	store := s.readSubscriptionStore()
	poolIndex := rsubscription.FindPoolIndex(store, tag)
	if poolIndex < 0 {
		writeJSON(w, 404, map[string]any{"ok": false, "error": "Subscription pool не найден"})
		return
	}
	pool := store.Pools[poolIndex]
	if len(pool.Candidates) == 0 {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "В pool нет серверов"})
		return
	}

	selected := []int{}
	if boolPayload(payload, "all", false) {
		for index := range pool.Candidates {
			selected = append(selected, index)
		}
	} else {
		seen := map[int]bool{}
		for _, value := range asArray(payload["indexes"]) {
			index := number(value, -1)
			if index >= 0 && index < len(pool.Candidates) && !seen[index] {
				selected = append(selected, index)
				seen[index] = true
			}
		}
	}
	if len(selected) == 0 {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "Выберите хотя бы один сервер подписки"})
		return
	}

	outbounds := []map[string]any{}
	items := []map[string]any{}
	for _, index := range selected {
		candidate := pool.Candidates[index]
		cloned := rproxy.CloneOutboundWithTag(candidate, subscriptionCandidateTag(pool.Tag, candidate, index))
		outbounds = append(outbounds, cloned)
		items = append(items, rproxy.OutboundSummary(cloned))
	}
	writeJSON(w, 200, map[string]any{"ok": true, "tag": pool.Tag, "count": len(outbounds), "outbounds": outbounds, "items": items})
}

func (s *serverState) subscriptionPayloadFromURL(rawURL string, userAgent string, sendHWID bool) (subscriptionFetchResult, error) {
	hwid := ""
	if sendHWID {
		hwid = s.stableSubscriptionHWID()
	}
	fetched, err := fetchSubscriptionPayload(rawURL, subscriptionFetchOptions{UserAgent: userAgent, SendHWID: sendHWID, HWID: hwid})
	if err != nil {
		return subscriptionFetchResult{}, err
	}
	if fetched.Payload.Report.Skipped > 0 {
		return fetched, fmt.Errorf("Обновление отменено: пропущено %d из %d записей (запись %d: %s). Рабочие серверы сохранены; подробности доступны в предпросмотре импорта", fetched.Payload.Report.Skipped, fetched.Payload.Report.Total, fetched.Payload.Report.Issues[0].Entry, fetched.Payload.Report.Issues[0].Message)
	}
	return fetched, nil
}

// Several logical exits can share a host and port. Never let the first
// matching endpoint override a unique provider tag later in the feed.
func subscriptionEndpointMatch(left, right map[string]any) bool {
	a, b := rproxy.OutboundSummary(left), rproxy.OutboundSummary(right)
	host := stringValue(a["address"])
	port := number(a["port"], 0)
	return host != "" && port > 0 && host == stringValue(b["address"]) &&
		port == number(b["port"], 0) && stringValue(left["protocol"]) == stringValue(right["protocol"])
}

type subscriptionActivePreserveResult struct {
	active           int
	preserved        bool
	missingCandidate map[string]any
}

func preserveSubscriptionActive(previous rsubscription.Pool, candidates []map[string]any) subscriptionActivePreserveResult {
	active := previous.MissingCandidate
	if !previous.ActiveMissing && previous.Active >= 0 && previous.Active < len(previous.Candidates) {
		active = previous.Candidates[previous.Active]
	}
	if active == nil {
		if previous.ActiveMissing || len(candidates) == 0 {
			return subscriptionActivePreserveResult{active: -1}
		}
		return subscriptionActivePreserveResult{active: rsubscription.NormalizeActive(previous.Active, len(candidates)), preserved: true}
	}

	missing := subscriptionActivePreserveResult{active: -1, missingCandidate: active}
	if tag := trimmedPayloadString(active, "tag"); tag != "" {
		match := -1
		for i, candidate := range candidates {
			if trimmedPayloadString(candidate, "tag") == tag {
				if match >= 0 {
					return missing
				}
				match = i
			}
		}
		if match >= 0 {
			return subscriptionActivePreserveResult{active: match, preserved: true}
		}
	}

	// Allow a rename only for a one-to-one endpoint in both snapshots.
	if previous.ActiveMissing {
		return missing
	}
	for i, candidate := range previous.Candidates {
		if i != previous.Active && subscriptionEndpointMatch(active, candidate) {
			return missing
		}
	}
	match := -1
	for i, candidate := range candidates {
		if subscriptionEndpointMatch(active, candidate) {
			if match >= 0 {
				return missing
			}
			match = i
		}
	}
	if match < 0 {
		return missing
	}
	return subscriptionActivePreserveResult{active: match, preserved: true}
}

func (s *serverState) refreshSubscriptionPoolInStore(store rsubscription.Store, poolIndex int, overrideURL string) (rsubscription.Store, map[string]any) {
	if poolIndex < 0 || poolIndex >= len(store.Pools) {
		return store, map[string]any{"ok": false, "status": 404, "error": "Subscription pool не найден"}
	}
	pool := store.Pools[poolIndex]
	rawURL := strings.TrimSpace(firstNonEmpty(overrideURL, pool.URL))
	if rawURL == "" || rawURL == "<nil>" {
		return store, map[string]any{"ok": false, "status": 400, "tag": pool.Tag, "error": "У подписки нет URL для обновления"}
	}
	if strings.HasPrefix(rawURL, secretBoxPrefix) {
		return store, map[string]any{"ok": false, "error": "Не удалось расшифровать URL подписки. Проверьте ключ хранилища."}
	}
	sendHWID := rawURL == pool.URL && rsubscription.PoolSendHWID(pool)
	fetched, err := s.subscriptionPayloadFromURL(rawURL, pool.UserAgent, sendHWID)
	if err != nil {
		return store, map[string]any{"ok": false, "status": 500, "tag": pool.Tag, "error": err.Error()}
	}
	candidates := fetched.Payload.Outbounds
	links := fetched.Payload.Report.Total
	if len(candidates) == 0 {
		return store, map[string]any{"ok": false, "status": 400, "tag": pool.Tag, "error": "В подписке не найдены поддерживаемые серверы", "links": links}
	}
	before := len(pool.Candidates)
	previousActive := store.Pools[poolIndex]
	preserve := preserveSubscriptionActive(previousActive, candidates)
	pool.URL = rawURL
	pool.SendHWID = &sendHWID
	pool.Format = fetched.Payload.Format
	if fetched.ProfileTitle != "" {
		pool.ProfileTitle = fetched.ProfileTitle
	}
	if fetched.UserInfo != nil {
		pool.UserInfo = fetched.UserInfo
	}
	pool.Warnings = fetched.Payload.Warnings
	pool.Candidates = candidates
	pool.Active = preserve.active
	pool.ActiveMissing = !preserve.preserved && preserve.missingCandidate != nil
	pool.MissingCandidate = preserve.missingCandidate
	pool.UpdatedAt = time.Now().Format(time.RFC3339)
	store.Pools[poolIndex] = pool
	result := map[string]any{"ok": true, "tag": pool.Tag, "before": before, "links": links, "count": len(candidates), "pool": rsubscription.PublicPool(pool), "activePreserved": preserve.preserved}
	if pool.ActiveMissing {
		result["activeMissing"] = true
		result["missingCandidate"] = rproxy.OutboundSummary(preserve.missingCandidate)
	}
	return store, result
}

func (s *serverState) applySubscriptionActiveOutbounds(store rsubscription.Store, poolIndexes []int, restart bool) map[string]any {
	cfg, err := s.readActiveConfig()
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	outbounds := asArray(cfg["outbounds"])
	checkTraffic := restart && s.xrayServiceStatus()["running"] == true
	updated := 0
	skipped := 0
	for _, poolIndex := range poolIndexes {
		if poolIndex < 0 || poolIndex >= len(store.Pools) {
			skipped++
			continue
		}
		pool := store.Pools[poolIndex]
		if pool.Tag == "" || pool.ActiveMissing || pool.Active < 0 || pool.Active >= len(pool.Candidates) {
			skipped++
			continue
		}
		candidate := cloneSubscriptionOutbound(pool.Candidates[pool.Active], activeOutboundByTag(outbounds, pool.Tag), pool.Tag)
		next := rproxy.ReplaceOutboundByTag(outbounds, pool.Tag, candidate)
		oldJSON, _ := json.Marshal(outbounds)
		newJSON, _ := json.Marshal(next)
		if bytes.Equal(oldJSON, newJSON) {
			skipped++
			continue
		}
		if checkTraffic {
			if _, ok, probes, probeErr := s.subscriptionTrafficProbeWithConfig(context.Background(), candidate, outbounds, "", 5000, 1); !ok {
				return map[string]any{"ok": false, "error": "Рабочая конфигурация сохранена. " + probeErr.Error(), "errorCode": subscriptionProbeCode(probeErr), "probeResults": probes}
			}
		}
		outbounds = next
		updated++
	}
	if updated == 0 {
		return map[string]any{"ok": true, "updated": 0, "skipped": skipped, "restart": map[string]any{"ok": true, "stdout": "Xray не перезапускался"}}
	}
	cfg["outbounds"] = outbounds
	test := s.validateConfig(cfg)
	if test["ok"] != true {
		return map[string]any{"ok": false, "error": "Xray отклонил обновлённую конфигурацию; рабочая конфигурация сохранена", "test": test}
	}
	backup, err := s.backupActive("subscription-refresh")
	if err != nil {
		return map[string]any{"ok": false, "error": "Не удалось создать резервную копию; обновление отменено"}
	}
	_, restoreProfile, err := s.writeCandidateProfile(cfg, backup)
	if err != nil {
		return map[string]any{"ok": false, "updated": updated, "skipped": skipped, "backup": backup, "error": err.Error()}
	}
	restartResult := map[string]any{"ok": true, "stdout": "Xray не перезапускался"}
	if restart {
		restartResult = s.restartSubscriptionWithRollback(backup)
	}
	if restartResult["ok"] != true {
		if err := restoreProfile(); err != nil {
			restartResult["profileRollbackError"] = err.Error()
		}
	}
	return map[string]any{"ok": restartResult["ok"], "updated": updated, "skipped": skipped, "backup": backup, "restart": restartResult, "error": restartResult["stderr"]}
}

func activeOutboundDialerProxy(outbounds []any, tag string) string {
	return fragmentDialerProxy(activeOutboundByTag(outbounds, tag))
}

func (s *serverState) refreshSubscriptionPool(w http.ResponseWriter, r *http.Request) {
	payload, _ := readJSON(w, r)
	tag := strings.TrimSpace(fmt.Sprint(payload["tag"]))
	store := s.readSubscriptionStore()
	previousStore := rsubscription.Store{Pools: append([]rsubscription.Pool(nil), store.Pools...)}
	poolIndex := rsubscription.FindPoolIndex(store, tag)
	overrideURL := ""
	if value, ok := payload["url"]; ok {
		overrideURL = strings.TrimSpace(fmt.Sprint(value))
	}
	store, result := s.refreshSubscriptionPoolInStore(store, poolIndex, overrideURL)
	if result["ok"] != true {
		writeJSON(w, number(result["status"], 500), result)
		return
	}
	if err := s.writeSubscriptionStore(store); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if _, ok := payload["applyActive"]; !ok || boolPayload(payload, "applyActive", false) {
		apply := s.applySubscriptionActiveOutbounds(store, []int{poolIndex}, boolPayload(payload, "restart", true))
		result["activeApply"] = apply
		if apply["ok"] == false {
			if err := s.writeSubscriptionStoreRaw(previousStore); err != nil {
				result["storeRollbackError"] = err.Error()
			}
			result["ok"] = false
			result["error"] = apply["error"]
			writeJSON(w, 500, result)
			return
		}
	}
	writeJSON(w, 200, result)
}

func (s *serverState) refreshAllSubscriptions(applyActive bool, restart bool) map[string]any {
	store := s.readSubscriptionStore()
	previousStore := rsubscription.Store{Pools: append([]rsubscription.Pool(nil), store.Pools...)}
	results := []map[string]any{}
	updatedIndexes := []int{}
	updated := 0
	failed := 0
	for index := range store.Pools {
		nextStore, result := s.refreshSubscriptionPoolInStore(store, index, "")
		results = append(results, result)
		if result["ok"] == true {
			store = nextStore
			updatedIndexes = append(updatedIndexes, index)
			updated++
			continue
		}
		failed++
	}
	if updated > 0 {
		if err := s.writeSubscriptionStore(store); err != nil {
			return map[string]any{"ok": false, "error": err.Error(), "updated": updated, "failed": failed, "total": len(results), "results": results, "pools": rsubscription.PublicPools(store)}
		}
	}
	result := map[string]any{"ok": failed == 0, "updated": updated, "failed": failed, "total": len(results), "results": results, "pools": rsubscription.PublicPools(store)}
	if applyActive && updated > 0 {
		apply := s.applySubscriptionActiveOutbounds(store, updatedIndexes, restart)
		result["activeApply"] = apply
		if apply["ok"] == false {
			if err := s.writeSubscriptionStoreRaw(previousStore); err != nil {
				result["storeRollbackError"] = err.Error()
			}
			result["ok"] = false
			result["error"] = apply["error"]
		}
	}
	return result
}

func (s *serverState) refreshAllSubscriptionsHTTP(w http.ResponseWriter, r *http.Request) {
	payload, _ := readJSON(w, r)
	applyActive := true
	if _, ok := payload["applyActive"]; ok {
		applyActive = boolPayload(payload, "applyActive", false)
	}
	writeJSON(w, 200, s.refreshAllSubscriptionsAndRecord(applyActive, boolPayload(payload, "restart", true)))
}

func (s *serverState) setSubscriptionFallbackProgress(progress map[string]any) {
	s.fallbackMu.Lock()
	defer s.fallbackMu.Unlock()
	if progress == nil {
		s.fallbackProgress = nil
		return
	}
	next := map[string]any{}
	for key, value := range progress {
		next[key] = value
	}
	next["updatedAt"] = time.Now().Format(time.RFC3339)
	s.fallbackProgress = next
}

func (s *serverState) subscriptionFallbackProgress(tag string) map[string]any {
	s.fallbackMu.Lock()
	defer s.fallbackMu.Unlock()
	if s.fallbackProgress == nil {
		return map[string]any{"ok": true, "active": false}
	}
	if tag != "" && fmt.Sprint(s.fallbackProgress["tag"]) != tag {
		return map[string]any{"ok": true, "active": false}
	}
	next := map[string]any{"ok": true, "active": true}
	for key, value := range s.fallbackProgress {
		next[key] = value
	}
	return next
}

func (s *serverState) fallbackSubscription(w http.ResponseWriter, r *http.Request) {
	s.fallbackSubscriptionWithProbe(w, r, s.checkSubscriptionCandidateResult)
}

func (s *serverState) fallbackSubscriptionWithProbe(w http.ResponseWriter, r *http.Request, probe subscriptionCandidateProbe) {
	payload, _ := readJSON(w, r)
	payload["robust"] = true
	payload["mode"] = "http"
	tag := strings.TrimSpace(fmt.Sprint(payload["tag"]))
	store := s.readSubscriptionStore()
	poolIndex := rsubscription.FindPoolIndex(store, tag)
	if poolIndex < 0 {
		writeJSON(w, 404, map[string]any{"ok": false, "error": "Subscription pool не найден"})
		return
	}
	pool := store.Pools[poolIndex]
	if len(pool.Candidates) == 0 {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "В pool нет кандидатов"})
		return
	}
	options := normalizeSubscriptionCandidateCheckOptions(payload)
	cfg, err := s.readActiveConfig()
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	outbounds := asArray(cfg["outbounds"])
	current := activeOutboundByTag(outbounds, pool.Tag)

	results := []map[string]any{}
	selected := -1
	if !s.fallbackRunning.TryLock() {
		writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": "Уже идёт подбор резерва"})
		return
	}
	defer s.fallbackRunning.Unlock()
	s.setSubscriptionFallbackProgress(map[string]any{
		"tag": tag, "total": len(pool.Candidates), "checked": 0, "currentStep": 0,
	})
	defer s.setSubscriptionFallbackProgress(nil)
	for step := 1; step <= len(pool.Candidates); step++ {
		select {
		case <-r.Context().Done():
			return
		default:
		}
		index := (pool.Active + step) % len(pool.Candidates)
		candidate := cloneSubscriptionOutbound(pool.Candidates[index], current, fmt.Sprint(pool.Candidates[index]["tag"]))
		summary := rproxy.OutboundSummary(candidate)
		s.setSubscriptionFallbackProgress(map[string]any{
			"tag": tag, "total": len(pool.Candidates), "checked": len(results),
			"currentStep": step, "currentIndex": index, "currentTag": summary["tag"],
			"currentAddress": summary["address"], "currentPort": summary["port"],
		})
		result := probe(r.Context(), index, candidate, outbounds, options)
		if r.Context().Err() != nil {
			return
		}
		ok := result["ok"] == true
		results = append(results, result)
		_ = s.saveSubscriptionCandidateCheckResults(tag, []map[string]any{result})
		s.setSubscriptionFallbackProgress(map[string]any{
			"tag": tag, "total": len(pool.Candidates), "checked": len(results),
			"currentStep": step, "currentIndex": index, "currentTag": summary["tag"],
			"currentAddress": summary["address"], "currentPort": summary["port"], "lastOk": ok,
		})
		if ok {
			selected = index
			break
		}
	}
	if selected < 0 {
		writeJSON(w, 200, map[string]any{"ok": false, "pool": rsubscription.PublicPool(pool), "results": results, "error": "Живой кандидат не найден"})
		return
	}

	unlock, lockErr := s.beginMutation()
	if lockErr != nil {
		writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "busy": true, "retryable": true, "error": lockErr.Error(), "results": results})
		return
	}
	defer unlock()

	latestCfg, store, poolIndex, cfgErr := s.checkedSubscriptionState(pool, outbounds)
	if cfgErr != nil {
		code := http.StatusInternalServerError
		if cfgErr == errSubscriptionCheckStale {
			code = http.StatusConflict
		}
		writeJSON(w, code, map[string]any{"ok": false, "error": cfgErr.Error(), "results": results})
		return
	}
	latestOutbounds := asArray(latestCfg["outbounds"])
	latestCfg["outbounds"] = rproxy.ReplaceOutboundByTag(latestOutbounds, pool.Tag, cloneSubscriptionOutbound(pool.Candidates[selected], current, pool.Tag))
	if test := s.validateConfig(latestCfg); test["ok"] != true {
		writeJSON(w, 422, map[string]any{"ok": false, "error": "Конфигурация кандидата не прошла проверку Xray", "test": test, "results": results})
		return
	}
	backup, backupErr := s.backupActive("subscription-fallback")
	if backupErr != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": backupErr.Error(), "results": results})
		return
	}
	_, restoreProfile, writeErr := s.writeCandidateProfile(latestCfg, backup)
	if writeErr != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": writeErr.Error(), "backup": backup, "results": results})
		return
	}
	previousPool := store.Pools[poolIndex]
	pool.Active = selected
	pool.ActiveMissing = false
	pool.MissingCandidate = nil
	pool.UpdatedAt = time.Now().Format(time.RFC3339)
	store.Pools[poolIndex] = pool
	if err := s.writeSubscriptionStore(store); err != nil {
		restoreErr := s.restoreSubscriptionConfig(backup)
		profileErr := restoreProfile()
		reply := map[string]any{"ok": false, "error": err.Error(), "backup": backup, "results": results}
		if restoreErr != nil {
			reply["restoreError"] = restoreErr.Error()
		}
		if profileErr != nil {
			reply["profileRollbackError"] = profileErr.Error()
		}
		writeJSON(w, 500, reply)
		return
	}
	restart := map[string]any{"ok": true, "stdout": "Xray не перезапущен"}
	if boolPayload(payload, "restart", true) {
		restart = s.restartSubscriptionWithRollback(backup)
		if restart["ok"] != true {
			store.Pools[poolIndex] = previousPool
			if err := s.writeSubscriptionStoreRaw(store); err != nil {
				restart["storeRollbackError"] = err.Error()
			}
			if restoreProfile != nil {
				restart["profileRollbackOK"] = restoreProfile() == nil
			}
			pool = previousPool
		}
	}
	writeJSON(w, 200, map[string]any{"ok": restart["ok"], "pool": rsubscription.PublicPool(pool), "selected": rproxy.OutboundSummary(pool.Candidates[selected]), "results": results, "backup": backup, "restart": restart})
}

func (s *serverState) checkOutbounds(w http.ResponseWriter, r *http.Request) {
	payload, _ := readJSON(w, r)
	cfg, err := s.readActiveConfig()
	if err != nil {
		respond(w, nil, err)
		return
	}
	options := normalizeSubscriptionCandidateCheckOptions(payload)
	filter := map[string]bool{}
	for _, tag := range asArray(payload["tags"]) {
		filter[fmt.Sprint(tag)] = true
	}

	results := []map[string]any{}
	outbounds := asArray(cfg["outbounds"])
	ctx, cancel := context.WithTimeout(r.Context(), 105*time.Second)
	defer cancel()
	for _, item := range outbounds {
		if ctx.Err() != nil {
			break
		}
		outbound, ok := item.(map[string]any)
		if !ok {
			continue
		}
		summary := rproxy.OutboundSummary(outbound)
		tag := fmt.Sprint(summary["tag"])
		if len(filter) > 0 && !filter[tag] {
			continue
		}
		protocol := fmt.Sprint(summary["protocol"])
		system := protocol == "freedom" || protocol == "blackhole" || protocol == "dns" || tag == "direct" || tag == "block" || tag == "dns-out"
		if system && len(filter) == 0 {
			continue
		}
		if system || stringsTrim(summary["address"]) == "" || number(summary["port"], 0) <= 0 {
			summary["method"] = options.mode
			summary["checkedAt"] = time.Now().UTC().Format(time.RFC3339Nano)
			summary["ok"] = false
			summary["skipped"] = true
			summary["error"] = "Нет endpoint для проверки"
			results = append(results, summary)
			continue
		}
		result := s.checkSubscriptionCandidateResult(ctx, -1, outbound, outbounds, options)
		if ctx.Err() != nil {
			break
		}
		delete(result, "index")
		results = append(results, result)
	}
	response := map[string]any{"ok": ctx.Err() == nil, "timeoutMs": options.timeoutMs, "attempts": options.attempts, "mode": options.mode, "url": options.probeURL, "results": results, "saved": true}
	if ctx.Err() != nil {
		response["error"] = "Истекло общее время проверки прокси. Показаны завершённые проверки."
	}
	s.outboundChecksMu.Lock()
	saveErr := s.saveOutboundCheckResults(results)
	s.outboundChecksMu.Unlock()
	if saveErr != nil {
		response["saved"] = false
		response["saveError"] = saveErr.Error()
	}
	writeJSON(w, 200, response)
}

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const notifyDedupCooldown = 10 * time.Minute

// Overridden in unit tests to point Telegram requests at httptest.NewServer.
var telegramAPIBase = "https://api.telegram.org"

type notifyEvents struct {
	Failover          bool `json:"failover"`
	Degraded          bool `json:"degraded"`
	LowDisk           bool `json:"lowDisk"`
	SubscriptionError bool `json:"subscriptionError"`
}

type notifySettings struct {
	Enabled          bool         `json:"enabled"`
	Provider         string       `json:"provider"`
	TelegramBotToken string       `json:"telegramBotToken,omitempty"`
	TelegramChatID   string       `json:"telegramChatId,omitempty"`
	NtfyURL          string       `json:"ntfyUrl,omitempty"`
	NtfyTopic        string       `json:"ntfyTopic,omitempty"`
	WebhookURL       string       `json:"webhookUrl,omitempty"`
	WebhookToken     string       `json:"webhookToken,omitempty"`
	Events           notifyEvents `json:"events"`
}

func defaultNotifySettings() notifySettings {
	return notifySettings{
		Enabled:  false,
		Provider: "telegram",
		NtfyURL:  "https://ntfy.sh",
		Events: notifyEvents{
			Failover:          true,
			Degraded:          true,
			LowDisk:           true,
			SubscriptionError: true,
		},
	}
}

func (s *serverState) notifySettingsPath() string {
	return filepath.Join(s.cfg.DataDir, "notifications.json")
}

func (s *serverState) loadNotifySettings() notifySettings {
	cfg := defaultNotifySettings()
	if s.cfg.DataDir == "" {
		return cfg
	}
	body, err := os.ReadFile(s.notifySettingsPath())
	if err != nil {
		return cfg
	}
	if err := json.Unmarshal(body, &cfg); err != nil {
		return defaultNotifySettings()
	}
	if cfg.TelegramBotToken != "" {
		if plain, decErr := s.decryptSecret(cfg.TelegramBotToken); decErr == nil {
			cfg.TelegramBotToken = plain
		} else {
			return defaultNotifySettings()
		}
	}
	if cfg.WebhookToken != "" {
		if plain, decErr := s.decryptSecret(cfg.WebhookToken); decErr == nil {
			cfg.WebhookToken = plain
		} else {
			return defaultNotifySettings()
		}
	}
	cfg.Provider = normalizeNotifyProvider(cfg.Provider)
	if strings.TrimSpace(cfg.NtfyURL) == "" {
		cfg.NtfyURL = "https://ntfy.sh"
	}
	return cfg
}

func (s *serverState) saveNotifySettings(cfg notifySettings) error {
	if s.cfg.DataDir == "" {
		return errors.New("каталог данных не настроен")
	}
	if err := os.MkdirAll(s.cfg.DataDir, 0o700); err != nil {
		return err
	}
	stored := cfg
	stored.Provider = normalizeNotifyProvider(stored.Provider)
	if stored.TelegramBotToken != "" {
		if enc, err := s.encryptSecret(stored.TelegramBotToken); err == nil {
			stored.TelegramBotToken = enc
		} else {
			return err
		}
	}
	if stored.WebhookToken != "" {
		if enc, err := s.encryptSecret(stored.WebhookToken); err == nil {
			stored.WebhookToken = enc
		} else {
			return err
		}
	}
	body, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.notifySettingsPath(), body, 0o600)
}

func normalizeNotifyProvider(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "ntfy":
		return "ntfy"
	case "webhook":
		return "webhook"
	default:
		return "telegram"
	}
}

func publicNotifySettings(cfg notifySettings) map[string]any {
	return map[string]any{
		"enabled":          cfg.Enabled,
		"provider":         normalizeNotifyProvider(cfg.Provider),
		"telegramChatId":   cfg.TelegramChatID,
		"hasTelegramToken": strings.TrimSpace(cfg.TelegramBotToken) != "",
		"ntfyUrl":          firstNonEmpty(cfg.NtfyURL, "https://ntfy.sh"),
		"ntfyTopic":        cfg.NtfyTopic,
		"webhookUrl":       cfg.WebhookURL,
		"hasWebhookToken":  strings.TrimSpace(cfg.WebhookToken) != "",
		"events": map[string]any{
			"failover":          cfg.Events.Failover,
			"degraded":          cfg.Events.Degraded,
			"lowDisk":           cfg.Events.LowDisk,
			"subscriptionError": cfg.Events.SubscriptionError,
		},
	}
}

func (s *serverState) notifySettingsPayload() map[string]any {
	cfg := s.loadNotifySettings()
	return map[string]any{
		"ok":       true,
		"settings": publicNotifySettings(cfg),
	}
}

func (s *serverState) updateNotifySettings(payload map[string]any) map[string]any {
	prev := s.loadNotifySettings()
	next := prev
	next.Enabled = boolPayload(payload, "enabled", prev.Enabled)
	if rawProvider := trimmedPayloadString(payload, "provider"); rawProvider != "" {
		next.Provider = normalizeNotifyProvider(rawProvider)
	}
	if _, ok := payload["telegramChatId"]; ok {
		next.TelegramChatID = trimmedPayloadString(payload, "telegramChatId")
	}
	if _, ok := payload["ntfyUrl"]; ok {
		next.NtfyURL = firstNonEmpty(trimmedPayloadString(payload, "ntfyUrl"), "https://ntfy.sh")
	}
	if _, ok := payload["ntfyTopic"]; ok {
		next.NtfyTopic = trimmedPayloadString(payload, "ntfyTopic")
	}
	if _, ok := payload["webhookUrl"]; ok {
		next.WebhookURL = trimmedPayloadString(payload, "webhookUrl")
	}
	clearSecrets := boolPayload(payload, "clearSecrets", false)
	if clearSecrets {
		next.TelegramBotToken = ""
		next.WebhookToken = ""
	}
	if tok := trimmedPayloadString(payload, "telegramBotToken"); tok != "" {
		next.TelegramBotToken = tok
	}
	if tok := trimmedPayloadString(payload, "webhookToken"); tok != "" {
		next.WebhookToken = tok
	}
	if ev, ok := payload["events"].(map[string]any); ok {
		next.Events.Failover = boolPayload(ev, "failover", prev.Events.Failover)
		next.Events.Degraded = boolPayload(ev, "degraded", prev.Events.Degraded)
		next.Events.LowDisk = boolPayload(ev, "lowDisk", prev.Events.LowDisk)
		next.Events.SubscriptionError = boolPayload(ev, "subscriptionError", prev.Events.SubscriptionError)
	}
	if err := validateNotifySettings(next); err != nil {
		return map[string]any{"ok": false, "error": err.Error(), "settings": publicNotifySettings(prev)}
	}
	if err := s.saveNotifySettings(next); err != nil {
		return map[string]any{"ok": false, "error": err.Error(), "settings": publicNotifySettings(prev)}
	}
	return map[string]any{"ok": true, "settings": publicNotifySettings(next)}
}

func validateNotifySettings(cfg notifySettings) error {
	if strings.TrimSpace(cfg.NtfyURL) != "" {
		if _, err := validateExternalURL(cfg.NtfyURL, false); err != nil {
			return fmt.Errorf("некорректный ntfyUrl: %w", err)
		}
	}
	if strings.TrimSpace(cfg.WebhookURL) != "" {
		if _, err := validateExternalURL(cfg.WebhookURL, false); err != nil {
			return fmt.Errorf("некорректный webhookUrl: %w", err)
		}
	}
	if !cfg.Enabled {
		return nil
	}
	switch normalizeNotifyProvider(cfg.Provider) {
	case "telegram":
		if strings.TrimSpace(cfg.TelegramBotToken) == "" || strings.TrimSpace(cfg.TelegramChatID) == "" {
			return errors.New("для Telegram укажите Bot Token и Chat ID")
		}
	case "ntfy":
		if strings.TrimSpace(cfg.NtfyTopic) == "" {
			return errors.New("для ntfy укажите topic")
		}
	case "webhook":
		if strings.TrimSpace(cfg.WebhookURL) == "" {
			return errors.New("для Webhook укажите URL")
		}
	}
	return nil
}

func (cfg notifySettings) allowsEvent(eventKey string) bool {
	switch eventKey {
	case "test":
		return true
	case "failover":
		return cfg.Events.Failover
	case "degraded":
		return cfg.Events.Degraded
	case "lowDisk":
		return cfg.Events.LowDisk
	case "subscriptionError":
		return cfg.Events.SubscriptionError
	default:
		return true
	}
}

func (s *serverState) shouldThrottleNotification(eventKey string) bool {
	if eventKey == "test" {
		return false
	}
	s.notifyMu.Lock()
	defer s.notifyMu.Unlock()
	if s.notifyLastSent == nil {
		s.notifyLastSent = map[string]time.Time{}
	}
	if last, ok := s.notifyLastSent[eventKey]; ok && time.Since(last) < notifyDedupCooldown {
		return true
	}
	return false
}

func (s *serverState) markNotificationSent(eventKey string) {
	if eventKey == "test" {
		return
	}
	s.notifyMu.Lock()
	defer s.notifyMu.Unlock()
	if s.notifyLastSent == nil {
		s.notifyLastSent = map[string]time.Time{}
	}
	s.notifyLastSent[eventKey] = time.Now()
}

func (s *serverState) sendNotification(eventKey, title, message string) map[string]any {
	cfg := s.loadNotifySettings()
	return s.sendNotificationWithConfig(cfg, eventKey, title, message)
}

func (s *serverState) sendNotificationWithConfig(cfg notifySettings, eventKey, title, message string) map[string]any {
	if eventKey != "test" {
		if !cfg.Enabled || !cfg.allowsEvent(eventKey) {
			return map[string]any{"ok": true, "skipped": true}
		}
		if s.shouldThrottleNotification(eventKey) {
			return map[string]any{"ok": true, "throttled": true}
		}
	}
	provider := normalizeNotifyProvider(cfg.Provider)
	client, closeIdle := newSafeExternalHTTPClient(10*time.Second, false, nil)
	defer closeIdle()

	var req *http.Request
	var err error
	switch provider {
	case "telegram":
		if strings.TrimSpace(cfg.TelegramBotToken) == "" || strings.TrimSpace(cfg.TelegramChatID) == "" {
			return map[string]any{"ok": false, "error": "Telegram Bot Token или Chat ID не настроены"}
		}
		endpoint := strings.TrimRight(telegramAPIBase, "/") + "/bot" + cfg.TelegramBotToken + "/sendMessage"
		if _, err = validateExternalURL(endpoint, false); err != nil {
			return map[string]any{"ok": false, "error": "некорректный адрес Telegram API"}
		}
		body, _ := json.Marshal(map[string]any{
			"chat_id":                  cfg.TelegramChatID,
			"text":                     strings.TrimSpace(title + "\n" + message),
			"disable_web_page_preview": true,
		})
		req, err = http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
		}
	case "ntfy":
		topic := strings.Trim(strings.TrimSpace(cfg.NtfyTopic), "/")
		if topic == "" {
			return map[string]any{"ok": false, "error": "ntfy topic не настроен"}
		}
		base := strings.TrimRight(firstNonEmpty(cfg.NtfyURL, "https://ntfy.sh"), "/")
		endpoint := base + "/" + topic
		if _, err = validateExternalURL(endpoint, false); err != nil {
			return map[string]any{"ok": false, "error": "некорректный адрес ntfy"}
		}
		req, err = http.NewRequest(http.MethodPost, endpoint, strings.NewReader(strings.TrimSpace(message)))
		if err == nil {
			req.Header.Set("Title", strings.TrimSpace(title))
			req.Header.Set("Content-Type", "text/plain; charset=utf-8")
			if strings.TrimSpace(cfg.WebhookToken) != "" {
				req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.WebhookToken))
			}
		}
	default:
		endpoint := strings.TrimSpace(cfg.WebhookURL)
		if endpoint == "" {
			return map[string]any{"ok": false, "error": "Webhook URL не настроен"}
		}
		if _, err = validateExternalURL(endpoint, false); err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
		body, _ := json.Marshal(map[string]any{
			"source":    "ruopenray",
			"version":   appVersion,
			"event":     eventKey,
			"title":     title,
			"message":   message,
			"timestamp": time.Now().UTC().Format(time.RFC3339),
		})
		req, err = http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
			if strings.TrimSpace(cfg.WebhookToken) != "" {
				req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.WebhookToken))
			}
		}
	}
	if err != nil {
		return map[string]any{"ok": false, "error": sanitizeNotifyError(err.Error(), cfg)}
	}
	req.Header.Set("User-Agent", "RuOpenRay/"+appVersion)
	resp, err := client.Do(req)
	if err != nil {
		return map[string]any{"ok": false, "error": sanitizeNotifyError(err.Error(), cfg)}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return map[string]any{"ok": false, "status": resp.StatusCode, "error": fmt.Sprintf("провайдер %s вернул HTTP %d", provider, resp.StatusCode)}
	}
	s.markNotificationSent(eventKey)
	return map[string]any{"ok": true, "provider": provider, "status": resp.StatusCode}
}

func sanitizeNotifyError(raw string, cfg notifySettings) string {
	out := raw
	if cfg.TelegramBotToken != "" {
		out = strings.ReplaceAll(out, cfg.TelegramBotToken, "***")
	}
	if cfg.WebhookToken != "" {
		out = strings.ReplaceAll(out, cfg.WebhookToken, "***")
	}
	return out
}

func (s *serverState) testNotification() map[string]any {
	cfg := s.loadNotifySettings()
	cfg.Enabled = true
	res := s.sendNotificationWithConfig(cfg, "test", "RuOpenRay — тест уведомлений", fmt.Sprintf("Тестовое сообщение от RuOpenRay v%s (%s)", appVersion, time.Now().UTC().Format(time.RFC3339)))
	return res
}

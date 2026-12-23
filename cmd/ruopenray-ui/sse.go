package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

const maxConcurrentSSEClients = 8

func (s *serverState) acquireSSEClient() bool {
	s.sseMu.Lock()
	defer s.sseMu.Unlock()
	if s.sseClients >= maxConcurrentSSEClients {
		return false
	}
	s.sseClients++
	return true
}

func (s *serverState) releaseSSEClient() {
	s.sseMu.Lock()
	if s.sseClients > 0 {
		s.sseClients--
	}
	s.sseMu.Unlock()
}

func (s *serverState) serveSSE(w http.ResponseWriter, r *http.Request, eventName string, interval time.Duration, snapshot func() (any, string)) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "Streaming не поддерживается"})
		return
	}
	if !s.acquireSSEClient() {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"ok": false, "error": "Слишком много активных потоков событий"})
		return
	}
	defer s.releaseSSEClient()

	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)

	send := func(lastDigest string) (string, bool) {
		if !s.authed(r) {
			return lastDigest, false
		}
		payload, digest := snapshot()
		if digest != "" && digest == lastDigest {
			return lastDigest, true
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return lastDigest, true
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventName, raw); err != nil {
			return lastDigest, false
		}
		flusher.Flush()
		return digest, true
	}

	lastDigest, alive := send("")
	if !alive {
		return
	}
	if interval < time.Second {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-s.stopping:
			return
		case <-r.Context().Done():
			return
		case <-ticker.C:
			lastDigest, alive = send(lastDigest)
			if !alive {
				return
			}
		case <-keepalive.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

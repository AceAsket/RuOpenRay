package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func init() {
	allowLoopbackExternalHTTP = true
}

func TestSafeExternalHTTPBlocksLoopbackAndRedirects(t *testing.T) {
	prev := allowLoopbackExternalHTTP
	allowLoopbackExternalHTTP = false
	defer func() { allowLoopbackExternalHTTP = prev }()

	if _, err := validateExternalURL("http://127.0.0.1:9090/api/status", false); err == nil {
		t.Fatal("accepted loopback IP")
	}
	if _, err := validateExternalURL("http://localhost:80/", false); err == nil {
		t.Fatal("accepted localhost")
	}
	if _, err := validateExternalURL("http://169.254.169.254/latest/meta-data", false); err == nil {
		t.Fatal("accepted link-local IP")
	}
	if _, err := validateExternalURL("file:///etc/passwd", false); err == nil {
		t.Fatal("accepted file:// scheme")
	}
	if _, err := validateExternalURL("http://example.com/file", true); err == nil {
		t.Fatal("accepted http when https required")
	}
	if _, err := validateExternalURL("https://example.com/file", true); err != nil {
		t.Fatalf("rejected valid https URL: %v", err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, cleanup := newSafeExternalHTTPClient(2*time.Second, false, nil)
	defer cleanup()
	if _, err := client.Get(server.URL); err == nil {
		t.Fatal("safe HTTP client connected to loopback server")
	}
}

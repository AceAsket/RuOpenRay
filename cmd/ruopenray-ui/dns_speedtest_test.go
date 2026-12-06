package main

import (
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBuildAndParseDNSQuery(t *testing.T) {
	query, txID, err := buildDNSAQuery("cloudflare.com")
	if err != nil {
		t.Fatalf("buildDNSAQuery: %v", err)
	}
	if len(query) < 20 {
		t.Fatalf("query too short: %d", len(query))
	}
	resp := make([]byte, len(query))
	copy(resp, query)
	binary.BigEndian.PutUint16(resp[2:4], 0x8180) // standard response, NOERROR
	binary.BigEndian.PutUint16(resp[6:8], 2)      // 2 answers
	answers, err := parseDNSResponseAnswers(resp, txID)
	if err != nil {
		t.Fatalf("parseDNSResponseAnswers: %v", err)
	}
	if answers != 2 {
		t.Fatalf("expected 2 answers, got %d", answers)
	}
}

func TestRunDNSSpeedTestWithMockDoH(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, 512)
		n, _ := r.Body.Read(buf)
		if n < 12 {
			w.WriteHeader(400)
			return
		}
		resp := make([]byte, n)
		copy(resp, buf[:n])
		binary.BigEndian.PutUint16(resp[2:4], 0x8180)
		binary.BigEndian.PutUint16(resp[6:8], 1)
		w.Header().Set("Content-Type", "application/dns-message")
		_, _ = w.Write(resp)
	}))
	defer srv.Close()

	results := runDNSSpeedTest(context.Background(), []dnsSpeedCandidate{
		{ID: "mock-doh", Name: "Mock DoH", Address: srv.URL, Protocol: "doh", Target: srv.URL},
	}, "example.com")
	if len(results) != 1 || !results[0].OK || results[0].Answers != 1 || results[0].LatencyMs < 1 || !results[0].XraySupported {
		t.Fatalf("unexpected speedtest result: %+v", results)
	}
	dotRes := probeDNSCandidate(context.Background(), dnsSpeedCandidate{
		ID: "cloudflare-dot", Name: "Cloudflare DoT", Address: "tls://1.1.1.1:853", Protocol: "dot", Target: "127.0.0.1:1",
	}, "example.com")
	if dotRes.XraySupported {
		t.Fatalf("DoT candidate must be marked XraySupported=false, got %+v", dotRes)
	}
}

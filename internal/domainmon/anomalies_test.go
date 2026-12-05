package domainmon

import (
	"testing"
	"time"
)

func TestAggregateDomainAnomalies(t *testing.T) {
	base := time.Now().Add(-30 * time.Second)
	events := []Event{}

	// 1. Retry storm (30 TCP connections in 25 seconds to same CDN host).
	for i := 0; i < 30; i++ {
		ts := base.Add(time.Duration(i) * 800 * time.Millisecond)
		events = append(events, Event{
			Time:      ts.Format("15:04:05"),
			Timestamp: ts.UnixNano(),
			Protocol:  "TCP",
			SourceIP:  "192.168.50.10",
			Host:      "supporter-files.nexus-cdn.com",
			Outbound:  "cloudone",
			Source:    "xray",
			Raw:       "accepted tcp:supporter-files.nexus-cdn.com:443 [cloudone]",
		})
	}

	// 2. Error storm (4 failed/rejected out of 6).
	for i := 0; i < 6; i++ {
		raw := "accepted tcp:broken.example.com:443 [cloudone]"
		if i < 4 {
			raw = "rejected tcp:broken.example.com:443 i/o timeout [cloudone]"
		}
		ts := base.Add(time.Duration(i) * time.Second)
		events = append(events, Event{
			Time:      ts.Format("15:04:05"),
			Timestamp: ts.UnixNano(),
			Protocol:  "TCP",
			SourceIP:  "192.168.50.10",
			Host:      "broken.example.com",
			Outbound:  "cloudone",
			Source:    "xray",
			Raw:       raw,
		})
	}

	// 3. Outbound flap (5 hits split across direct and proxy).
	for i := 0; i < 5; i++ {
		out := "direct"
		if i%2 == 1 {
			out = "cloudone"
		}
		ts := base.Add(time.Duration(i) * time.Second)
		events = append(events, Event{
			Time:      ts.Format("15:04:05"),
			Timestamp: ts.UnixNano(),
			Protocol:  "TCP",
			SourceIP:  "192.168.50.10",
			Host:      "flapping.example.com",
			Outbound:  out,
			Source:    "xray",
			Raw:       "accepted tcp:flapping.example.com:443 [" + out + "]",
		})
	}

	// 4. Normal healthy traffic (should NOT trigger anomaly).
	for i := 0; i < 5; i++ {
		ts := base.Add(time.Duration(i) * time.Second)
		events = append(events, Event{
			Time:      ts.Format("15:04:05"),
			Timestamp: ts.UnixNano(),
			Protocol:  "TCP",
			SourceIP:  "192.168.50.10",
			Host:      "healthy.example.com",
			Outbound:  "direct",
			Source:    "xray",
			Raw:       "accepted tcp:healthy.example.com:443 [direct]",
		})
	}

	agg := AggregateDomainEvents(events)
	byHost := map[string]Aggregate{}
	for _, item := range agg {
		byHost[item.Host] = item
	}

	if byHost["broken.example.com"].Anomaly != "error-storm" {
		t.Fatalf("broken.example.com anomaly = %q, want error-storm", byHost["broken.example.com"].Anomaly)
	}
	if byHost["supporter-files.nexus-cdn.com"].Anomaly != "retry-storm" {
		t.Fatalf("nexus-cdn anomaly = %q, want retry-storm", byHost["supporter-files.nexus-cdn.com"].Anomaly)
	}
	if byHost["flapping.example.com"].Anomaly != "outbound-flap" {
		t.Fatalf("flapping anomaly = %q, want outbound-flap", byHost["flapping.example.com"].Anomaly)
	}
	if byHost["healthy.example.com"].Anomaly != "" {
		t.Fatalf("healthy.example.com should not have anomaly, got %q", byHost["healthy.example.com"].Anomaly)
	}

	anomalies := Anomalies(agg)
	if len(anomalies) != 3 || anomalies[0].Host != "broken.example.com" {
		t.Fatalf("unexpected Anomalies order/count: %+v", anomalies)
	}
	stats := Stats(events, agg)
	if stats["anomalies"] != 3 {
		t.Fatalf("stats anomalies = %v, want 3", stats["anomalies"])
	}
}

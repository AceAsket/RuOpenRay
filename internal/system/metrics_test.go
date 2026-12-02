package system

import "testing"

func TestParseUintField(t *testing.T) {
	if got := ParseUintField(" 42 "); got != 42 {
		t.Fatalf("ParseUintField = %d, want 42", got)
	}
	if got := ParseUintField("bad"); got != 0 {
		t.Fatalf("ParseUintField invalid = %d, want 0", got)
	}
}

func TestMemoryStatsShape(t *testing.T) {
	stats := MemoryStats()
	if len(stats) == 0 {
		t.Skip("/proc/meminfo is not available")
	}
	for _, key := range []string{"total", "available", "used", "usedPercent"} {
		if _, ok := stats[key]; !ok {
			t.Fatalf("MemoryStats missing %s: %#v", key, stats)
		}
	}
}

func TestRouterUptimeNonNegative(t *testing.T) {
	if got := RouterUptimeSeconds(); got < 0 {
		t.Fatalf("RouterUptimeSeconds = %f, want non-negative", got)
	}
}

func TestSamplerMetricsShape(t *testing.T) {
	stats := NewSampler().Metrics()
	for _, key := range []string{"cpu", "memory", "tcp", "conntrack", "disk", "traffic", "uptime"} {
		if _, ok := stats[key]; !ok {
			t.Fatalf("Metrics missing %s: %#v", key, stats)
		}
	}
}

func TestTCPFastOpenStatusShape(t *testing.T) {
	status := TCPFastOpenStatus()
	for _, key := range []string{"ok", "available", "enabled", "value"} {
		if _, ok := status[key]; !ok {
			t.Fatalf("TCPFastOpenStatus missing %s: %#v", key, status)
		}
	}
}

func TestNthSpaceField(t *testing.T) {
	tcpLine := []byte("   0: 0100007F:1B58 00000000:0000 01 00000000:00000000")
	if got := string(nthSpaceField(tcpLine, 3)); got != "01" {
		t.Fatalf("nthSpaceField tcp state = %q, want 01", got)
	}
	ctLine := []byte("ipv4     2 udp      17 179 src=192.168.50.10 dst=1.1.1.1")
	if got := string(nthSpaceField(ctLine, 2)); got != "udp" {
		t.Fatalf("nthSpaceField conntrack proto = %q, want udp", got)
	}
	if got := nthSpaceField(ctLine, 99); got != nil {
		t.Fatalf("nthSpaceField out of bounds = %q, want nil", string(got))
	}
}

func TestSamplerMetricsCachesWithinWindow(t *testing.T) {
	s := NewSampler()
	first := s.Metrics()
	second := s.Metrics()
	if first["uptime"] != second["uptime"] {
		t.Fatalf("expected cached Metrics snapshot within 2s window: %v vs %v", first["uptime"], second["uptime"])
	}
}

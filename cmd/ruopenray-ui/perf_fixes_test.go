package main

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParseProcNetListenInodesAndSockstatGuard(t *testing.T) {
	tcpSample := strings.Join([]string{
		"  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode",
		"   0: 0100007F:1B58 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 55101 1 00000000 100 0 0 10 0",
		"   1: 0100007F:1B58 0100007F:C123 01 00000000:00000000 00:00000000 00000000     0        0 55102 1 00000000 100 0 0 10 0",
		"   2: 00000000:0035 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 55103 1 00000000 100 0 0 10 0",
	}, "\n")
	inodes := parseProcNetListenInodes(strings.NewReader(tcpSample), 7000, false)
	if len(inodes) != 1 || !inodes["socket:[55101]"] {
		t.Fatalf("unexpected tcp listen inodes for 7000: %#v", inodes)
	}
	dnsInodes := parseProcNetListenInodes(strings.NewReader(tcpSample), 53, false)
	if len(dnsInodes) != 1 || !dnsInodes["socket:[55103]"] {
		t.Fatalf("unexpected tcp listen inodes for 53: %#v", dnsInodes)
	}

	udpSample := strings.Join([]string{
		"  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode ref pointer drops",
		"   0: 0100007F:2928 00000000:0000 07 00000000:00000000 00:00000000 00000000     0        0 66201 2 00000000 0",
		"   1: 0100007F:2928 08080808:0035 01 00000000:00000000 00:00000000 00000000     0        0 66202 2 00000000 0",
	}, "\n")
	udpInodes := parseProcNetListenInodes(strings.NewReader(udpSample), 10536, true)
	if len(udpInodes) != 1 || !udpInodes["socket:[66201]"] {
		t.Fatalf("unexpected udp listen inodes for 10536: %#v", udpInodes)
	}

	dir := t.TempDir()
	heavySockstat := filepath.Join(dir, "sockstat-heavy")
	if err := os.WriteFile(heavySockstat, []byte("sockets: used 42152\nTCP: inuse 2010\nUDP: inuse 39981 mem 316\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if procNetUDPCountSafe(heavySockstat, "UDP") {
		t.Fatal("expected sockstat guard to skip /proc/net/udp scan when 39981 UDP sockets are open")
	}
	lightSockstat := filepath.Join(dir, "sockstat-light")
	if err := os.WriteFile(lightSockstat, []byte("sockets: used 80\nUDP: inuse 18 mem 4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !procNetUDPCountSafe(lightSockstat, "UDP") {
		t.Fatal("expected sockstat guard to allow /proc/net/udp scan when only 18 UDP sockets are open")
	}
}

func TestRunTimeoutKillsChildProcessGroupOnLinux(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("process group kill test runs on Linux")
	}
	start := time.Now()
	res := runTimeout(250*time.Millisecond, "sh", "-c", "sleep 20")
	elapsed := time.Since(start)
	if res["ok"] == true || res["code"] != 124 {
		t.Fatalf("expected timeout code 124, got %#v", res)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("runTimeout blocked on orphaned child for %v (want < 2s)", elapsed)
	}
}

func TestHandleStaticPooledGzipAndFast304(t *testing.T) {
	s := &serverState{}
	const workers = 12
	var wg sync.WaitGroup
	etags := make([]string, workers)
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/app.js", nil)
			req.Header.Set("Accept-Encoding", "gzip")
			rec := httptest.NewRecorder()
			s.handleStatic(rec, req)
			if rec.Code != http.StatusOK {
				t.Errorf("worker %d status = %d", idx, rec.Code)
				return
			}
			if rec.Header().Get("Content-Encoding") != "gzip" {
				t.Errorf("worker %d missing gzip encoding", idx)
				return
			}
			gz, err := gzip.NewReader(rec.Body)
			if err != nil {
				errs[idx] = err
				return
			}
			body, err := io.ReadAll(gz)
			_ = gz.Close()
			if err != nil || len(body) < 100 {
				errs[idx] = err
				return
			}
			etags[idx] = rec.Header().Get("ETag")
		}(i)
	}
	wg.Wait()
	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d gzip decode failed: %v", i, errs[i])
		}
		if etags[i] == "" || etags[i] != etags[0] {
			t.Fatalf("worker %d etag mismatch: %q vs %q", i, etags[i], etags[0])
		}
	}

	req304 := httptest.NewRequest(http.MethodGet, "/app.js", nil)
	req304.Header.Set("Accept-Encoding", "gzip")
	req304.Header.Set("If-None-Match", etags[0])
	rec304 := httptest.NewRecorder()
	s.handleStatic(rec304, req304)
	if rec304.Code != http.StatusNotModified || rec304.Body.Len() != 0 {
		t.Fatalf("expected fast 304 Not Modified with empty body, got code=%d len=%d", rec304.Code, rec304.Body.Len())
	}
}

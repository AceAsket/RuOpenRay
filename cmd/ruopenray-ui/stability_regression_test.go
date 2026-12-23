package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	rfw "github.com/AceAsket/RuOpenRay/internal/firewall"
)

func TestReadinessWaitsForDelayedPorts(t *testing.T) {
	for _, dns := range []bool{false, true} {
		l, e := net.Listen("tcp4", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		addr := l.Addr().String()
		port := l.Addr().(*net.TCPAddr).Port
		l.Close()
		in := map[string]any{"listen": "127.0.0.1", "port": port, "protocol": "socks"}
		if dns {
			in["tag"] = "ruopenray_dns_in"
			in["protocol"] = "dokodemo-door"
		}
		cfg := map[string]any{"inbounds": []any{in}}
		calls := 0
		result := waitManagedXray(cfg, time.Second, 10*time.Millisecond, func(time.Duration) map[string]any {
			calls++
			if calls == 8 {
				ln, err := net.Listen("tcp4", addr)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { ln.Close() })
			}
			return map[string]any{"managed": true, "pid": 42}
		})
		if result["ok"] != true || calls < 8 {
			t.Fatalf("early readiness (%d): %v", calls, result)
		}
	}
}
func TestReadinessWaitsForDNSUDPAfterTCP(t *testing.T) {
	udp, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := udp.LocalAddr().(*net.UDPAddr).Port
	addr := udp.LocalAddr().String()
	ln, err := net.Listen("tcp4", addr)
	udp.Close()
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	cfg := map[string]any{"inbounds": []any{map[string]any{
		"tag": "ruopenray_dns_in", "listen": "127.0.0.1", "port": port,
		"protocol": "dokodemo-door", "settings": map[string]any{"network": "tcp,udp"},
	}}}
	calls := 0
	result := waitManagedXray(cfg, 2*time.Second, 10*time.Millisecond, func(time.Duration) map[string]any {
		calls++
		if calls == 8 {
			socket, err := net.ListenPacket("udp4", addr)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { socket.Close() })
		}
		return map[string]any{"managed": true, "pid": os.Getpid()}
	})
	if result["ok"] != true || calls < 8 {
		t.Fatalf("DNS readiness (%d): %v", calls, result)
	}
}

func TestGeoSymlinkTransactionRecovery(t *testing.T) {
	s := reliabilityState(t)
	s.cfg.GeoDir = t.TempDir()
	target := filepath.Join(s.cfg.GeoDir, "original")
	old := validGeoFixture(t, "before")
	if e := os.WriteFile(target, old, 0644); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(s.cfg.GeoDir, "geoip.dat")
	if e := os.Symlink("original", path); e != nil {
		t.Skip(e)
	}
	result := s.runGeoTransaction(false, false, func(stage *serverState) map[string]any {
		if _, e := os.Lstat(filepath.Join(stage.cfg.GeoDir, "geoip.dat")); !os.IsNotExist(e) {
			t.Fatal("symlink staged during prepare")
		}
		return map[string]any{"ok": true}
	})
	if result["unchanged"] != true {
		t.Fatal(result)
	}
	result = s.runGeoTransactionWithRename(true, false, func(stage *serverState) map[string]any {
		err := os.WriteFile(filepath.Join(stage.cfg.GeoDir, "geoip.dat"), validGeoFixture(t, "after"), 0644)
		return map[string]any{"ok": err == nil}
	}, func(from, to string) error {
		if e := renameDurable(from, to); e != nil {
			t.Fatal(e)
		}
		return fmt.Errorf("simulated failure")
	})
	if link, e := os.Readlink(path); result["ok"] != false || link != "original" || e != nil {
		t.Fatal(link, e, result)
	}
	if data, _ := os.ReadFile(target); string(data) != string(old) {
		t.Fatal("changed link target")
	}
}
func TestResourceLimitsAndPressure(t *testing.T) {
	cfg := map[string]any{"inbounds": []any{map[string]any{}}}
	t.Setenv("RUOPENRAY_XRAY_CONN_IDLE", "")
	applyIdleDefault(cfg)
	if getNested(cfg, "policy", "levels", "0", "connIdle") != 60 {
		t.Fatal(cfg)
	}
	t.Setenv("RUOPENRAY_XRAY_CONN_IDLE", "10")
	applyIdleDefault(cfg)
	if getNested(cfg, "policy", "levels", "0", "connIdle") != 60 {
		t.Fatal("overrode policy")
	}
	ip, n := busiestUDP(strings.NewReader("ipv4 2 udp 17 src=192.168.1.3 dst=8.8.8.8 src=8.8.8.8\nipv4 2 tcp 6 src=192.168.1.1\nipv4 2 udp 17 src=192.168.1.3\n"))
	if ip != "192.168.1.3" || n != 2 {
		t.Fatal(ip, n)
	}
	if pressureCheck(map[string]any{"fd": 8100, "fdLimit": 8192}).Status != "warn" {
		t.Fatal("fd pressure not detected")
	}
}
func TestP2PAndKillSwitchOrder(t *testing.T) {
	p := map[string]any{"routerMode": "tproxy", "deviceMode": "exclude", "devices": []string{"192.168.1.4"}, "p2pUdpBypass": []string{"192.168.1.3"}, "killSwitch": true, "killSwitchDomainMode": "nftset", "killSwitchDomains": []string{"example.org"}}
	body, _ := rfw.NativeNft(p)
	pos := -1
	for _, term := range []string{"flags timeout", "fib daddr type local", "ip6 daddr @killswitch6", "ip daddr @killswitch4 udp dport 443 counter drop", "meta mark set 1 return", "counter drop comment \"RuOpenRay Kill Switch fallback\"", "ip saddr { 192.168.1.4 } return", "udp dport 443 drop", "ip saddr { 192.168.1.3 } udp dport !=", "ip saddr @p2p_udp_bypass4 udp", "meta l4proto { tcp, udp } th dport { 80, 443 }"} {
		idx := strings.Index(body, term)
		if idx <= pos {
			t.Fatalf("missing/out of order %s\n%s", term, body)
		}
		pos = idx
	}
	content, _ := firewallDNSContent(p)
	if !strings.Contains(content, ",6#inet#ruopenray#killswitch6") {
		t.Fatal(content)
	}
}
func TestGroupTimeoutPreservesWindow(t *testing.T) {
	s := reliabilityState(t)
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	h := groupHealth{Active: "backup", Favorite: "main", StableSec: 222, since: time.Now().Add(-222 * time.Second)}
	next, _ := s.inspectGroup(ctx, nil, "", "", failoverSettings{}, failoverGroup{}, nil, h)
	if next.StableSec != 222 || next.since != h.since {
		t.Fatal(next)
	}
}

func TestCronFailureRestoresBothFiles(t *testing.T) {
	dir := t.TempDir()
	tab, path := filepath.Join(dir, "root"), filepath.Join(dir, "schedule")
	for _, present := range []bool{false, true} {
		if present {
			for _, file := range []string{tab, path} {
				if err := os.WriteFile(file, []byte("original"), 0600); err != nil {
					t.Fatal(err)
				}
			}
		}
		calls := 0
		err := updateCrontab(tab, path, []byte("new"), "# job", "1 2 * * * cmd # job", func() error {
			calls++
			if calls == 1 {
				return fmt.Errorf("restart")
			}
			return nil
		})
		if calls != 2 || err == nil {
			t.Fatal(calls, err)
		}
		for _, file := range []string{tab, path} {
			data, err := os.ReadFile(file)
			if present && string(data) != "original" || !present && !os.IsNotExist(err) {
				t.Fatal(file, err)
			}
		}
	}
}
func TestDNSConditionalServersKept(t *testing.T) {
	var added []string
	tx := dhcpEdit{dir: t.TempDir(), run: func(_ time.Duration, _ string, args ...string) map[string]any {
		if args[len(args)-2] == "add_list" {
			added = append(added, args[len(args)-1])
		}
		return map[string]any{"ok": true, "stdout": "1.1.1.1 /corp.example/10.0.0.1 /10.in-addr.arpa/10.0.0.2"}
	}}
	result := tx.command([]string{"uci", "-q", "delete", "dhcp.@dnsmasq[0].server"})
	if result["ok"] != true || len(added) != 2 || !strings.HasSuffix(added[1], "=/10.in-addr.arpa/10.0.0.2") {
		t.Fatal(result, added)
	}
}
func TestFirewallMetaRetainsRefsOnly(t *testing.T) {
	domains := make([]string, 20000)
	for i := range domains {
		domains[i] = fmt.Sprintf("d%d.example.org", i)
	}
	p := map[string]any{"killSwitch": true, "killSwitchDomainMode": "nftset", "killSwitchGeosite": []string{"test"}, "killSwitchDomains": domains, "geoOriginal": map[string][]string{"killSwitchDomains": {"manual.example.org"}}}
	body, meta := rfw.NativeNft(p)
	parsed := parseFirewallStatusMeta(body)
	if len(body) > 8192 || fmt.Sprint(parsed["killSwitchGeosite"]) != "[test]" || fmt.Sprint(parsed["killSwitchDomains"]) != "[manual.example.org]" {
		t.Fatal(len(body), len(stringList(parsed["killSwitchDomains"])))
	}
	content, _ := firewallDNSContent(meta)
	if n := strings.Count(content, "nftset="); n != len(domains) {
		t.Fatal(n)
	}
}
func TestStockXrayLimitsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "xray")
	stock := "procd_open_instance x\nprocd_set_param env XRAY_LOCATION_ASSET=\"$datadir\"\nprocd_set_param limits nofile=\"1000000 1000000\"\n"
	if err := os.WriteFile(path, []byte(stock), 0755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := configureXrayLimits(path); err != nil {
			t.Fatal(err)
		}
	}
	original, _ := os.ReadFile(path + ".ruopenray-original")
	body, _ := os.ReadFile(path)
	if string(original) != stock || strings.Count(string(body), "GOMEMLIMIT=") != 1 || strings.Contains(string(body), "config_load ruopenray-ui") || !strings.Contains(string(body), `xray_fd="8192"`) {
		t.Fatal(string(body))
	}
}

func TestGeoPresetsUseSmallSupplementalFiles(t *testing.T) {
	s := reliabilityState(t)
	targets := map[string]string{"itdoginfo": "allow-domains.dat", "runetfreedom": "ru-blocked-site.dat", "runetfreedom-ip": "ru-blocked-ip.dat"}
	for _, p := range s.geoPresets() {
		id := fmt.Sprint(p["id"])
		if name, ok := targets[id]; ok {
			if p["target"] != name || !strings.HasPrefix(fmt.Sprint(p["mode"]), "extra-") || !strings.HasPrefix(fmt.Sprint(p["ruleHint"]), "ext:"+name+":") {
				t.Fatal(p)
			}
			delete(targets, id)
		}
	}
	if len(targets) > 0 {
		t.Fatal(targets)
	}
}

func TestServerModeTLSUsesValidatedFiles(t *testing.T) {
	inbound := serverModeXrayInbound{ID: "secure", Enabled: true, Security: "tls", TLSServerName: "finalmask.example.test"}
	if serverModeCertificatePair(inbound) {
		t.Fatal("missing certificate accepted")
	}
	cert, key := finalmaskTestCertificate(t, t.TempDir())
	inbound.TLSCertificateFile = cert
	inbound.TLSKeyFile = cert
	if serverModeCertificatePair(inbound) {
		t.Fatal("invalid key accepted")
	}
	inbound.TLSKeyFile = key
	if !serverModeCertificatePair(inbound) {
		t.Fatal("valid pair rejected")
	}
	cfg := serverModePatchConfig(map[string]any{}, serverModeConfig{Enabled: true, Xray: []serverModeXrayInbound{inbound}})
	stream := mapValue(mapValue(asArray(cfg["inbounds"])[0])["streamSettings"])
	pair := mapValue(asArray(mapValue(stream["tlsSettings"])["certificates"])[0])
	if pair["keyFile"] != key || pair["certificateFile"] != cert || firstServerModeSNI(inbound) != inbound.TLSServerName {
		t.Fatal(pair)
	}
}

type abortResponseWriter struct {
	*httptest.ResponseRecorder
}

func (w abortResponseWriter) Write([]byte) (int, error) {
	panic(http.ErrAbortHandler)
}

func TestHandleAPIRepanicErrAbortHandler(t *testing.T) {
	s := reliabilityState(t)
	defer func() {
		if got := recover(); got != http.ErrAbortHandler {
			t.Fatalf("recover() = %#v, want http.ErrAbortHandler", got)
		}
	}()
	s.handleAPI(abortResponseWriter{ResponseRecorder: httptest.NewRecorder()}, httptest.NewRequest(http.MethodGet, "/api/version", nil))
}

func TestParseAdGuardHomeConfigInlineCommentAndStateReset(t *testing.T) {
	body := strings.Join([]string{
		"dns:",
		"  bind_hosts: [127.0.0.1] # loopback",
		"  upstream_dns: [1.1.1.1, 8.8.8.8] # public",
		"  port: 5353",
		"  - 9.9.9.9",
		"  - 1.0.0.1",
	}, "\n")
	host, port, upstreams := parseAdGuardHomeConfig(body)
	if host != "127.0.0.1" || port != 5353 || strings.Join(upstreams, ",") != "1.1.1.1,8.8.8.8" {
		t.Fatalf("got host=%q port=%d upstreams=%v", host, port, upstreams)
	}
}

func TestGeoPresetOverridesLegacyExtraGeoIPURL(t *testing.T) {
	s := reliabilityState(t)
	if err := os.MkdirAll(filepath.Dir(s.geoPresetOverridesPath()), 0700); err != nil {
		t.Fatal(err)
	}
	const legacy = `{"runetfreedom-ip":{"url":"https://example.org/custom-geoip.dat"}}`
	if err := os.WriteFile(s.geoPresetOverridesPath(), []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	for _, p := range s.geoPresets() {
		if p["id"] == "runetfreedom-ip" {
			if p["geoipUrl"] != "https://example.org/custom-geoip.dat" {
				t.Fatalf("geoipUrl = %#v", p["geoipUrl"])
			}
			return
		}
	}
	t.Fatal("runetfreedom-ip preset missing")
}

func TestCheckDownloadStorageUnknownLength(t *testing.T) {
	if err := checkDownloadStorage(t.TempDir(), -1, 1<<50, ""); err != nil {
		t.Fatalf("chunked download rejected against full cap: %v", err)
	}
}

func TestNftUsesTproxyIgnoresCommentsAndQuotes(t *testing.T) {
	commentOnly := "table inet ruopenray {\n  chain prerouting {\n    # tproxy enabled\n    meta l4proto tcp redirect to :52345 comment \"not tproxy rule\"\n  }\n}\n"
	if nftUsesTproxy(commentOnly) {
		t.Fatal("comment or quoted string falsely detected as tproxy")
	}
	real := "table inet ruopenray {\n  chain prerouting {\n    meta l4proto { tcp, udp } tproxy ip to 127.0.0.1:52345 meta mark set 1\n  }\n}\n"
	if !nftUsesTproxy(real) {
		t.Fatal("real tproxy rule not detected")
	}
}

func TestOwnedFirewallRuleAllowsTrailingAttributes(t *testing.T) {
	if !ownedFirewallRule("32765:\tfrom all fwmark 0x1/0x1 lookup 100 proto static") {
		t.Fatal("valid owned rule with proto suffix rejected")
	}
	if ownedFirewallRule("32765:\tfrom 192.168.1.2 fwmark 0x1/0x1 lookup 100") {
		t.Fatal("source-scoped rule falsely owned")
	}
}

func TestAmneziaHasPolicyRuleStructural(t *testing.T) {
	if !amneziaHasPolicyRule("5200:\tfrom all fwmark 0x52000000/0xffffffff lookup 5200") {
		t.Fatal("exact masked rule not matched")
	}
	if !amneziaHasPolicyRule("5200:\tfrom all fwmark 0x52000000 lookup ruopenray_awg") {
		t.Fatal("named table rule not matched")
	}
	if amneziaHasPolicyRule("5200:\tfrom 192.168.1.5 fwmark 0x52000000 lookup 5200") {
		t.Fatal("source-scoped rule falsely matched")
	}
}

func TestBuildDNSAQueryRejectsOversizedDomain(t *testing.T) {
	long := strings.Repeat("a.", 130) + "com"
	if _, _, err := buildDNSAQuery(long); err == nil {
		t.Fatal("oversized domain accepted")
	}
}

func TestSafeWarpDialerTagAllowsSpaces(t *testing.T) {
	if !safeWarpDialerTag("NL Server") {
		t.Fatal("valid outbound tag with space rejected")
	}
	for _, bad := range []string{"", "out-warp", "bad\nline"} {
		if safeWarpDialerTag(bad) {
			t.Fatalf("invalid tag %q accepted", bad)
		}
	}
}

func TestRedactDiagnosticAnyMasksNonStringSensitiveAndJSONAuth(t *testing.T) {
	out := redactDiagnosticAny(map[string]any{
		"chatId":  123456789,
		"alterId": 64,
		"enabled": true,
		"note":    `{"authorization": "Bearer secret-tok-1"} chat_id=987654`,
	}, nil, "", "").(map[string]any)
	if out["chatId"] != "[masked]" || out["alterId"] != "[masked]" || out["enabled"] != true {
		t.Fatalf("unexpected non-string redaction: %#v", out)
	}
	if strings.Contains(fmt.Sprint(out["note"]), "secret-tok-1") || strings.Contains(fmt.Sprint(out["note"]), "987654") {
		t.Fatalf("secret leaked in redacted text: %q", out["note"])
	}
}

func TestGroupHealthTimeoutPausesRecoveryWindow(t *testing.T) {
	base := time.Now().Add(-10 * time.Minute)
	h := groupHealth{
		Active:    "backup",
		Favorite:  "main",
		since:     base.Add(-200 * time.Second),
		StableSec: 200,
		CheckedAt: base,
		timedOut:  true,
	}
	h.sample(base.Add(2*time.Minute), 60*time.Second, true, true)
	if h.StableSec != 200 || h.timedOut {
		t.Fatalf("expected recovery window paused across timeout, got StableSec=%d timedOut=%v", h.StableSec, h.timedOut)
	}
}

package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func applyIdleDefault(cfg map[string]any) {
	idle, err := strconv.Atoi(os.Getenv("RUOPENRAY_XRAY_CONN_IDLE"))
	if err != nil || idle < 0 || idle > 86400 {
		idle = 60
	}
	if idle == 0 || len(asArray(cfg["inbounds"])) == 0 {
		return
	}
	for _, key := range []string{"policy", "levels", "0"} {
		if cfg[key] == nil {
			cfg[key] = map[string]any{}
		}
		next, ok := cfg[key].(map[string]any)
		if !ok {
			return
		}
		cfg = next
	}
	if _, ok := cfg["connIdle"]; !ok {
		cfg["connIdle"] = idle
	}
}

// The stock init script constructs the child's environment in procd, so
// exporting variables in the UI process alone has no effect on the daemon.
// Only modify the known stock stanza. Keep the original outside rc.d.
func configureXrayLimits(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	s := string(b)
	const asset = `procd_set_param env XRAY_LOCATION_ASSET="$datadir"`
	const limit = `procd_set_param limits nofile="1000000 1000000"`
	if strings.Contains(s, "# RuOpenRay resource limits") || strings.Count(s, asset) != 1 || strings.Count(s, limit) != 1 || !strings.Contains(s, "procd_open_instance") {
		return nil
	}
	if _, err = os.Stat(path + ".ruopenray-original"); os.IsNotExist(err) {
		if err = writeFileAtomic(path+".ruopenray-original", b, 0600); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	s = strings.Replace(s, asset, `# RuOpenRay resource limits
	xray_mem="$(uci -q get ruopenray-ui.main.xray_memlimit 2>/dev/null || true)"; case "$xray_mem" in ''|*[[:space:]]*) xray_mem="96MiB" ;; esac
	xray_gc="$(uci -q get ruopenray-ui.main.xray_gc 2>/dev/null || true)"; case "$xray_gc" in ''|*[[:space:]]*) xray_gc="60" ;; esac
	xray_fd="$(uci -q get ruopenray-ui.main.xray_nofile 2>/dev/null || true)"; case "$xray_fd" in ''|*[[:space:]]*) xray_fd="8192" ;; esac
	procd_set_param env XRAY_LOCATION_ASSET="$datadir" "GOMEMLIMIT=$xray_mem" "GOGC=$xray_gc"`, 1)
	s = strings.Replace(s, limit, `procd_set_param limits nofile="$xray_fd $xray_fd"`, 1)
	return writeFileAtomic(path, []byte(s), info.Mode().Perm())
}

func busiestUDP(r io.Reader) (string, int) {
	scan := bufio.NewScanner(io.LimitReader(r, 16<<20))
	counts := map[string]int{}
	top, n := "", 0
	for scan.Scan() {
		line := scan.Text()
		if !strings.Contains(line, "udp ") {
			continue
		}
		_, rest, ok := strings.Cut(line, "src=")
		if !ok {
			continue
		}
		src, _, _ := strings.Cut(rest, " ")
		ip := net.ParseIP(src)
		if ip == nil || ip.To4() == nil || !ip.IsPrivate() || (len(counts) >= 2048 && counts[src] == 0) {
			continue
		}
		counts[src]++
		if counts[src] > n {
			top, n = src, counts[src]
		}
	}
	return top, n
}

func readXrayPressure(pid string) map[string]any {
	m := map[string]any{}
	read := func(path string) string { b, _ := os.ReadFile("/proc/" + path); return strings.TrimSpace(string(b)) }
	assign := func(key, raw string) {
		if value, e := strconv.ParseInt(raw, 10, 64); e == nil {
			m[key] = value
		}
	}
	for k, p := range map[string]string{"conntrack": "nf_conntrack_count", "conntrackMax": "nf_conntrack_max"} {
		assign(k, read("sys/net/netfilter/"+p))
	}
	if v := strings.Fields(read("sys/fs/file-nr")); len(v) >= 3 {
		assign("fileAllocated", v[0])
		assign("fileMax", v[2])
	}
	for _, suffix := range []string{"", "6"} {
		for _, line := range strings.Split(read("net/sockstat"+suffix), "\n") {
			if v := strings.Fields(line); len(v) > 2 && v[0] == "UDP"+suffix+":" && v[1] == "inuse" {
				assign("udp"+suffix+"InUse", v[2])
			}
		}
	}
	assign("oomScore", read(pid+"/oom_score"))
	for _, line := range strings.Split(read(pid+"/status"), "\n") {
		if v := strings.Fields(line); len(v) > 1 && v[0] == "VmRSS:" {
			assign("rssKiB", v[1])
		}
	}
	if used, limit, ok := readXrayFD(pid); ok {
		m["fd"], m["fdLimit"] = used, limit
	}
	if f, e := os.Open("/proc/net/nf_conntrack"); e == nil {
		ip, n := busiestUDP(f)
		_ = f.Close()
		if n > 0 {
			m["topUdpSource"] = ip
			m["topUdpFlows"] = n
		}
	}
	return m
}

func readXrayFD(pid string) (int, int, bool) {
	if n, err := strconv.Atoi(pid); err != nil || n <= 0 {
		return 0, 0, false
	}
	raw, err := os.ReadFile(filepath.Join("/proc", pid, "limits"))
	if err != nil {
		return 0, 0, false
	}
	limit := 0
	for _, line := range strings.Split(string(raw), "\n") {
		if v := strings.Fields(line); len(v) >= 4 && strings.HasPrefix(line, "Max open files") {
			limit, _ = strconv.Atoi(v[3])
			break
		}
	}
	d, err := os.Open(filepath.Join("/proc", pid, "fd"))
	if err != nil {
		return 0, 0, false
	}
	defer d.Close()
	count := 0
	for {
		names, err := d.Readdirnames(256)
		count += len(names)
		if err != nil || len(names) == 0 {
			return count, limit, limit > 0 && (err == nil || err == io.EOF)
		}
	}
}

func (s *serverState) xrayPressure(svc map[string]any) map[string]any {
	pid := fmt.Sprint(svc["pid"])
	if n, err := strconv.Atoi(pid); err != nil || n <= 0 {
		return nil
	}
	s.resourceMu.Lock()
	defer s.resourceMu.Unlock()
	if pid != s.resourcePID || time.Since(s.resourceAt) > 30*time.Second {
		s.resources = readXrayPressure(pid)
		s.resourceAt = time.Now()
		s.resourcePID = pid
	}
	return s.resources
}

func pressureCheck(m map[string]any) doctorCheck {
	status := "ok"
	if xrayFDHigh(number(m["fd"], 0), number(m["fdLimit"], 0)) {
		status = "warn"
	}
	for _, pair := range [][2]string{{"conntrack", "conntrackMax"}, {"fileAllocated", "fileMax"}} {
		used, total := number(m[pair[0]], 0), number(m[pair[1]], 0)
		if total > 0 && float64(used)/float64(total) >= 0.8 {
			status = "warn"
		}
	}
	if number(m["udpInUse"], 0) > 4096 || number(m["udp6InUse"], 0) > 4096 || number(m["oomScore"], 0) >= 700 {
		status = "warn"
	}
	value := func(k string) string {
		if v, ok := m[k]; ok {
			return fmt.Sprint(v)
		}
		return "—"
	}
	detail := fmt.Sprintf("Xray FD %s/%s, RSS %s КиБ, OOM %s. Система: файлы %s/%s, UDP %s, UDP6 %s, conntrack %s/%s.", value("fd"), value("fdLimit"), value("rssKiB"), value("oomScore"), value("fileAllocated"), value("fileMax"), value("udpInUse"), value("udp6InUse"), value("conntrack"), value("conntrackMax"))
	if m["topUdpSource"] != nil {
		detail += fmt.Sprintf(" Больше всего UDP-соединений в выборке conntrack: %v (%v).", m["topUdpSource"], m["topUdpFlows"])
	}
	return doctorCheck{ID: "xray-resources", Category: "core", Title: "Сокеты и память Xray", Status: status, Detail: detail}
}

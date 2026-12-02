package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	rsystem "github.com/AceAsket/RuOpenRay/internal/system"
)

const (
	// Scanning /proc/net/udp with tens of thousands of sockets stalls the kernel
	// for tens of seconds on embedded routers. Skip UDP scan above this ceiling.
	maxProcNetUDPSockets = 4096
	// Daemons open their listening and log descriptors shortly after startup.
	procLowFDScanLimit = 96
	// Bound ReadDir on /proc/<pid>/fd so a process with 40k+ sockets cannot
	// allocate huge slices or burn kernel stime.
	procFDDirReadCap = 512
)

func parseProcSockstatUDPInuse(text string, key string) int {
	prefix := key + ":"
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 3 && fields[0] == prefix && fields[1] == "inuse" {
			if n, err := strconv.Atoi(fields[2]); err == nil && n >= 0 {
				return n
			}
		}
	}
	return -1
}

func procNetUDPCountSafe(path, key string) bool {
	body, err := os.ReadFile(path)
	if err != nil {
		return true
	}
	count := parseProcSockstatUDPInuse(string(body), key)
	return count < 0 || count <= maxProcNetUDPSockets
}

func parseProcNetListenInodes(r io.Reader, port int, isUDP bool) map[string]bool {
	inodes := map[string]bool{}
	if port <= 0 || port > 65535 || r == nil {
		return inodes
	}
	portSuffix := []byte(fmt.Sprintf(":%04X", port))
	wantState := []byte("0A")
	if isUDP {
		wantState = []byte("07")
	}
	scanner := bufio.NewScanner(r)
	first := true
	for scanner.Scan() {
		if first {
			first = false
			continue
		}
		fields := bytes.Fields(scanner.Bytes())
		if len(fields) < 10 {
			continue
		}
		if !bytes.HasSuffix(fields[1], portSuffix) || !bytes.Equal(fields[3], wantState) {
			continue
		}
		if isUDP && !bytes.HasSuffix(fields[2], []byte(":0000")) {
			continue
		}
		inode := string(fields[9])
		if inode == "" || inode == "0" {
			continue
		}
		inodes["socket:["+inode+"]"] = true
	}
	return inodes
}

func readProcNetListenInodes(path string, port int, isUDP bool) map[string]bool {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	return parseProcNetListenInodes(f, port, isUDP)
}

func mergeInodeSet(dst, src map[string]bool) map[string]bool {
	if len(src) == 0 {
		return dst
	}
	if dst == nil {
		dst = map[string]bool{}
	}
	for k := range src {
		dst[k] = true
	}
	return dst
}

func pidOwnsAnySocket(pid string, targets map[string]bool) bool {
	fdBase := filepath.Join("/proc", pid, "fd")
	for fd := 3; fd <= procLowFDScanLimit; fd++ {
		target, err := os.Readlink(filepath.Join(fdBase, strconv.Itoa(fd)))
		if err == nil && targets[target] {
			return true
		}
	}
	dir, err := os.Open(fdBase)
	if err != nil {
		return false
	}
	defer dir.Close()
	names, _ := dir.Readdirnames(procFDDirReadCap)
	if len(names) >= procFDDirReadCap {
		return false
	}
	for _, name := range names {
		if n, err := strconv.Atoi(name); err == nil && n >= 3 && n <= procLowFDScanLimit {
			continue
		}
		target, err := os.Readlink(filepath.Join(fdBase, name))
		if err == nil && targets[target] {
			return true
		}
	}
	return false
}

func findSocketOwnersInProc(targets map[string]bool) []string {
	if len(targets) == 0 {
		return nil
	}
	pids, err := rsystem.NumericProcDirs()
	if err != nil {
		return nil
	}
	owners := []string{}
	for _, pid := range pids {
		// Kernel threads have empty cmdline and never own user sockets.
		if cmdline, err := os.ReadFile(filepath.Join("/proc", pid, "cmdline")); err != nil || len(cmdline) == 0 {
			continue
		}
		if pidOwnsAnySocket(pid, targets) {
			comm := rsystem.ProcComm(pid)
			if comm == "" {
				comm = "unknown"
			}
			owners = append(owners, pid+"/"+comm)
		}
	}
	return owners
}

func listenPortOwners(port int, includeUDP bool) (bool, []string) {
	if runtime.GOOS != "linux" || port <= 0 || port > 65535 {
		return false, nil
	}
	inodes := mergeInodeSet(nil, readProcNetListenInodes("/proc/net/tcp", port, false))
	inodes = mergeInodeSet(inodes, readProcNetListenInodes("/proc/net/tcp6", port, false))
	if includeUDP && len(inodes) == 0 {
		if procNetUDPCountSafe("/proc/net/sockstat", "UDP") {
			inodes = mergeInodeSet(inodes, readProcNetListenInodes("/proc/net/udp", port, true))
		}
		if procNetUDPCountSafe("/proc/net/sockstat6", "UDP6") {
			inodes = mergeInodeSet(inodes, readProcNetListenInodes("/proc/net/udp6", port, true))
		}
	}
	if len(inodes) == 0 {
		return false, nil
	}
	return true, findSocketOwnersInProc(inodes)
}

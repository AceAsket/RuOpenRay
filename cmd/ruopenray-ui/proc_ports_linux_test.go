package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestDNSPortOwnersIncludeBothTransports(t *testing.T) {
	if raw := os.Getenv("RUOPENRAY_TEST_UDP_LISTEN"); raw != "" {
		conn, err := net.ListenPacket("udp4", raw)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		fmt.Println("UDP_READY")
		_, _ = io.Copy(io.Discard, os.Stdin)
		return
	}
	tcp, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcp.Close()
	child := exec.Command(os.Args[0], "-test.run=^TestDNSPortOwnersIncludeBothTransports$")
	child.Env = append(os.Environ(), "RUOPENRAY_TEST_UDP_LISTEN="+tcp.Addr().String())
	hold, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Close()
	out, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { child.Process.Kill(); child.Wait() }()
	ready, err := bufio.NewReader(out).ReadString('\n')
	if err != nil || strings.TrimSpace(ready) != "UDP_READY" {
		t.Fatal("UDP listener did not start", err)
	}
	used, owners := listenPortOwners(tcp.Addr().(*net.TCPAddr).Port, true)
	if !used || !strings.Contains(strings.Join(owners, ","), fmt.Sprintf("%d/", child.Process.Pid)) || !strings.Contains(strings.Join(owners, ","), fmt.Sprintf("%d/", os.Getpid())) {
		t.Fatal("mixed TCP/UDP owners", owners)
	}
	t.Log("both TCP and UDP owners identified")
}

//go:build !linux

package main

import (
	"os/exec"
	"time"
)

func checkRAMLogPath(string) error { return nil }

func prepareTimeoutCommand(cmd *exec.Cmd) {
	cmd.WaitDelay = 250 * time.Millisecond
}

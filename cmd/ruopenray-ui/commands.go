package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

func commandExitCode(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return 1
}

func run(name string, args ...string) map[string]any {
	return runTimeout(30*time.Second, name, args...)
}

func runTimeout(timeout time.Duration, name string, args ...string) map[string]any {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	prepareTimeoutCommand(cmd)
	var out, diagnostic commandOutput
	cmd.Stdout = &out
	cmd.Stderr = &diagnostic
	err := cmd.Run()
	if out.overflow || diagnostic.overflow || len(out.data)+len(diagnostic.data) > commandOutputLimit {
		return map[string]any{"ok": false, "code": 1, "stdout": "", "stderr": "вывод команды превысил 2 МиБ", "message": "вывод команды превысил 2 МиБ"}
	}
	result := map[string]any{"ok": err == nil, "code": commandExitCode(err), "stdout": cleanCommandStdout(string(out.data)), "stderr": cleanCommandStdout(string(diagnostic.data)), "message": ""}
	if ctx.Err() == context.DeadlineExceeded {
		result["ok"] = false
		result["code"] = 124
		result["stderr"] = "команда превысила лимит времени"
		result["message"] = ctx.Err().Error()
		return result
	}
	if err != nil {
		result["message"] = err.Error()
		if result["stderr"] == "" {
			result["stderr"] = err.Error()
		}
	}
	return result
}

func cleanCommandStdout(output string) string {
	lines := []string{}
	for _, line := range strings.Split(output, "\n") {
		clean := strings.TrimSpace(line)
		if clean == "" {
			continue
		}
		if strings.Contains(clean, "ubus call service delete") && strings.Contains(clean, "(Not found)") {
			continue
		}
		lines = append(lines, clean)
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func concatCommandOutput(items ...map[string]any) string {
	var lines []string
	for _, item := range items {
		if item == nil {
			continue
		}
		if stdout := strings.TrimSpace(fmt.Sprint(item["stdout"])); stdout != "" && stdout != "<nil>" {
			lines = append(lines, stdout)
		}
		if stderr := strings.TrimSpace(fmt.Sprint(item["stderr"])); stderr != "" && stderr != "<nil>" {
			lines = append(lines, stderr)
		}
	}
	return strings.Join(lines, "\n\n")
}

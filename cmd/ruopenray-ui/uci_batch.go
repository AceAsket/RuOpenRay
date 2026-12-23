package main

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
)

// Only allow the grammar used by dnsmasq address and nftset entries. Quote
// the value so the '#' separators never begin a UCI comment.
func dnsListDelta(option string, before, after []string) (string, error) {
	if option != "nftset" && option != "address" {
		return "", errors.New("неизвестный список DHCP")
	}
	var buf strings.Builder
	delta := func(action string, from, to []string) error {
		seen := make(map[string]bool, len(to))
		for _, v := range to {
			seen[v] = true
		}
		for _, v := range from {
			if seen[v] {
				continue
			}
			seen[v] = true
			if len(v) > 512 || !strings.HasPrefix(v, "/") {
				return errors.New("недопустимая запись dnsmasq")
			}
			for _, c := range v {
				if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("/.:#_-*,", c)) {
					return errors.New("недопустимый символ в списке dnsmasq")
				}
			}
			buf.WriteString(action + " dhcp.@dnsmasq[0]." + option + "='" + v + "'\n")
			if buf.Len() > commandOutputLimit {
				return errors.New("слишком большой список dnsmasq")
			}
		}
		return nil
	}
	if err := delta("del_list", before, after); err != nil {
		return "", err
	}
	if err := delta("add_list", after, before); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func (t *dhcpEdit) stageDNSList(option string, before, after []string) map[string]any {
	script, err := dnsListDelta(option, before, after)
	if err == nil && script != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "uci", "-c", t.dir, "-t", t.dir+"/delta", "batch")
		cmd.Stdin = strings.NewReader(script)
		prepareTimeoutCommand(cmd)
		_, err = boundedOutput(cmd)
		if err == nil {
			// Some UCI versions report a successful batch even if one command failed.
			r := t.command([]string{"uci", "-q", "get", "dhcp.@dnsmasq[0]." + option})
			if r["ok"] != true && (len(after) > 0 || r["code"] != 1 || t.command([]string{"uci", "get", "dhcp.@dnsmasq[0]"})["ok"] != true) {
				err = errors.New("не удалось проверить список dnsmasq")
			}
			present := map[string]bool{}
			for _, v := range strings.Fields(cleanPayloadString(r, "stdout")) {
				present[v] = true
			}
			expected := map[string]bool{}
			for _, v := range after {
				expected[v] = true
				if !present[v] {
					err = errors.New("список dnsmasq применён не полностью")
				}
			}
			for _, v := range before {
				if !expected[v] && present[v] {
					err = errors.New("не удалось удалить старые правила dnsmasq")
				}
			}
		}
	}
	if err != nil {
		return map[string]any{"ok": false, "stderr": err.Error()}
	}
	return map[string]any{"ok": true, "changes": strings.Count(script, "\n")}
}

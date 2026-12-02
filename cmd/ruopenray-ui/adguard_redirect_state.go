package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Keep only the DNS fields changed by the switch. AdGuard may rewrite their
// formatting or users may edit other upstreams while the redirect is active.
type redirectField struct{ Before, After string }
type redirectOwnership struct {
	ConfigPath string
	Fields     map[string]redirectField
}

func dnsFieldSpan(lines []string, key string) (int, int) {
	start, end, _, indent := findAdGuardDNSSection(lines)
	if start < 0 {
		return len(lines), len(lines)
	}
	for i := start + 1; i < end; i++ {
		line := lines[i]
		if !strings.HasPrefix(line, strings.Repeat(" ", indent)+key+":") {
			continue
		}
		j := i + 1
		for n := j; n < end; n++ {
			trimmed := strings.TrimSpace(lines[n])
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			if !strings.HasPrefix(trimmed, "- ") {
				break
			}
			j = n + 1
		}
		return i, j
	}
	return end, end
}

func captureRedirectOwnership(path, before, after string) redirectOwnership {
	state := redirectOwnership{path, map[string]redirectField{}}
	for _, k := range []string{"bind_hosts", "local_ptr_upstreams", "upstream_dns", "use_private_ptr_resolvers", "aaaa_disabled"} {
		field := func(body string) string {
			lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
			i, j := dnsFieldSpan(lines, k)
			return strings.Join(lines[i:j], "\n")
		}
		if a, b := field(before), field(after); a != b {
			state.Fields[k] = redirectField{a, b}
		}
	}
	return state
}

func fieldValues(field string) []string {
	if field == "" {
		return nil
	}
	lines := strings.Split(field, "\n")
	_, value, _ := strings.Cut(lines[0], ":")
	if inline, ok := parseYAMLInlineList(value); ok {
		return inline
	}
	if len(lines) == 1 {
		return []string{cleanYAMLScalar(value)}
	}
	var values []string
	for _, line := range lines[1:] {
		if item, ok := strings.CutPrefix(strings.TrimSpace(line), "- "); ok {
			values = append(values, cleanYAMLScalar(item))
		}
	}
	return values
}

func (s redirectOwnership) restore(body string) (string, error) {
	for key, field := range s.Fields {
		lines := strings.Split(body, "\n")
		i, j := dnsFieldSpan(lines, key)
		current := fieldValues(strings.Join(lines[i:j], "\n"))
		after := fieldValues(field.After)
		if slices.Equal(current, after) {
			var replacement []string
			if field.Before != "" {
				replacement = strings.Split(field.Before, "\n")
			}
			body = strings.Join(slices.Replace(lines, i, j, replacement...), "\n")
		} else if i != j && (key == "upstream_dns" || key == "bind_hosts" || key == "local_ptr_upstreams") {
			before := fieldValues(field.Before)
			var err error
			body, err = adGuardYAMLSetDNSList(body, key, func(items []string) []string {
				return slices.DeleteFunc(items, func(item string) bool { return slices.Contains(after, item) && !slices.Contains(before, item) })
			})
			if err != nil {
				return "", err
			}
		}
	}
	return body, nil
}

func (s *serverState) redirectOwnershipPath() string {
	return filepath.Join(s.cfg.DataDir, "adguard-client-redirect.json")
}

func (s *serverState) saveRedirectOwnership(record *redirectOwnership) error {
	if record == nil {
		err := os.Remove(s.redirectOwnershipPath())
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	body, err := json.Marshal(record)
	if err != nil {
		return err
	}
	return writeFileAtomic(s.redirectOwnershipPath(), body, 0600)
}

func (s *serverState) readRedirectOwnership(path string) (*redirectOwnership, error) {
	body, err := os.ReadFile(s.redirectOwnershipPath())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var state redirectOwnership
	if err = json.Unmarshal(body, &state); err != nil {
		return nil, err
	}
	if state.ConfigPath != path || state.Fields == nil {
		return nil, errors.New("Сохранённые настройки относятся к другой конфигурации AdGuard")
	}
	return &state, nil
}

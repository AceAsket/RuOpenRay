package webcss

import (
	"bytes"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"strings"
)

var bundleCSSImportPattern = regexp.MustCompile(`(?i)^@import(?:\s+url\(\s*(?:['"]([^'"]+)['"]|([^)'"\s]+))\s*\)|\s*['"]([^'"]+)['"])\s*;\s*$`)
var bundleCSSURLPattern = regexp.MustCompile(`(?is)^url\(\s*("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|(?:\\.|[^\\()'"\s])*)\s*\)`)
var urlSchemePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

// Keep the CSS spelling (quotes, escapes, query and fragment). Browsers
// resolve dot segments relative to the final styles.css at the bundle root.
func writeBundleURL(out *bytes.Buffer, currentRel string, token []byte, start, end int) {
	if start < end && (token[start] == '\'' || token[start] == '"') {
		start++
		end--
	}
	dir, _ := path.Split(currentRel)
	target := bytes.TrimSpace(token[start:end])
	if len(target) != end-start {
		out.Write(token[:start])
		token = append(append([]byte{}, target...), token[end:]...)
		start = 0
	}
	if len(target) > 0 && (dir != "" || target[0] == '?') && target[0] != '/' && target[0] != '#' && !urlSchemePattern.Match(target) {
		if target[0] == '?' {
			dir = currentRel
		}
		out.Write(token[:start])
		out.WriteString("./")
		out.WriteString((&url.URL{Path: dir}).EscapedPath())
		token = token[start:]
	}
	out.Write(token)
}

func isCSSIdentByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '-'
}

func findCSSStatementEnd(data []byte, start int) int {
	inSingle := false
	inDouble := false
	parenDepth := 0
	for i := start; i < len(data); i++ {
		c := data[i]
		if inSingle {
			if c == '\\' && i+1 < len(data) {
				i++
			} else if c == '\'' {
				inSingle = false
			}
			continue
		}
		if inDouble {
			if c == '\\' && i+1 < len(data) {
				i++
			} else if c == '"' {
				inDouble = false
			}
			continue
		}
		switch c {
		case '\'':
			inSingle = true
		case '"':
			inDouble = true
		case '(':
			parenDepth++
		case ')':
			if parenDepth > 0 {
				parenDepth--
			}
		case ';':
			if parenDepth == 0 {
				return i
			}
		case '{':
			if parenDepth == 0 {
				return -1
			}
		}
	}
	return -1
}

// Bundle expands styles.css from the web root and reports the CSS files it includes.
func Bundle(source fs.FS) ([]byte, map[string]bool, error) {
	const entryRel = "styles.css"
	raw, err := fs.ReadFile(source, entryRel)
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", entryRel, err)
	}
	inlined := map[string]bool{}
	stack := map[string]bool{entryRel: true}
	expanded, err := inlineBundleCSSFile(source, entryRel, raw, inlined, stack)
	if err != nil {
		return nil, nil, err
	}
	return minifyCSSLines(expanded), inlined, nil
}

func inlineBundleCSSFile(source fs.FS, currentRel string, raw []byte, inlined map[string]bool, stack map[string]bool) ([]byte, error) {
	cleaned := stripCSSComments(raw)
	var out bytes.Buffer
	out.Grow(len(cleaned))
	inSingle := false
	inDouble := false
	for i := 0; i < len(cleaned); i++ {
		c := cleaned[i]
		if inSingle {
			out.WriteByte(c)
			if c == '\\' && i+1 < len(cleaned) {
				i++
				out.WriteByte(cleaned[i])
			} else if c == '\'' {
				inSingle = false
			}
			continue
		}
		if inDouble {
			out.WriteByte(c)
			if c == '\\' && i+1 < len(cleaned) {
				i++
				out.WriteByte(cleaned[i])
			} else if c == '"' {
				inDouble = false
			}
			continue
		}
		if c == '\'' {
			inSingle = true
			out.WriteByte(c)
			continue
		}
		if c == '"' {
			inDouble = true
			out.WriteByte(c)
			continue
		}
		if c == '@' && (i == 0 || !isCSSIdentByte(cleaned[i-1])) && i+7 <= len(cleaned) && strings.EqualFold(string(cleaned[i:i+7]), "@import") && (i+7 == len(cleaned) || !isCSSIdentByte(cleaned[i+7])) {
			end := findCSSStatementEnd(cleaned, i+7)
			if end < 0 {
				return nil, fmt.Errorf("unterminated css @import directive in %s", currentRel)
			}
			directive := strings.TrimSpace(string(cleaned[i : end+1]))
			match := bundleCSSImportPattern.FindStringSubmatch(directive)
			if len(match) != 4 {
				return nil, fmt.Errorf("unsupported css @import directive in %s: %s", currentRel, directive)
			}
			target := strings.TrimSpace(match[1])
			if target == "" {
				target = strings.TrimSpace(match[2])
			}
			if target == "" {
				target = strings.TrimSpace(match[3])
			}
			if idx := strings.IndexAny(target, "?#"); idx >= 0 {
				target = target[:idx]
			}
			lowerTarget := strings.ToLower(target)
			if target == "" || strings.HasPrefix(target, "/") || strings.HasPrefix(target, "//") || strings.HasPrefix(lowerTarget, "http:") || strings.HasPrefix(lowerTarget, "https:") || strings.HasPrefix(lowerTarget, "data:") {
				return nil, fmt.Errorf("invalid css import %q in %s", target, currentRel)
			}
			rel := path.Join(path.Dir(currentRel), target)
			if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || strings.HasPrefix(rel, "/") {
				return nil, fmt.Errorf("invalid css import path %q in %s", target, currentRel)
			}
			if stack[rel] {
				return nil, fmt.Errorf("cyclic css import %s -> %s", currentRel, rel)
			}
			part, err := fs.ReadFile(source, rel)
			if err != nil {
				return nil, fmt.Errorf("read imported css %s (from %s): %w", rel, currentRel, err)
			}
			inlined[rel] = true
			stack[rel] = true
			nested, err := inlineBundleCSSFile(source, rel, part, inlined, stack)
			delete(stack, rel)
			if err != nil {
				return nil, err
			}
			if out.Len() > 0 && out.Bytes()[out.Len()-1] != '\n' {
				out.WriteByte('\n')
			}
			out.Write(nested)
			if len(nested) == 0 || nested[len(nested)-1] != '\n' {
				out.WriteByte('\n')
			}
			i = end
			continue
		}
		if (c == 'u' || c == 'U') && (i == 0 || !isCSSIdentByte(cleaned[i-1])) {
			if loc := bundleCSSURLPattern.FindSubmatchIndex(cleaned[i:]); loc != nil {
				writeBundleURL(&out, currentRel, cleaned[i:i+loc[1]], loc[2], loc[3])
				i += loc[1] - 1
				continue
			}
		}
		out.WriteByte(c)
	}
	return out.Bytes(), nil
}

func stripCSSComments(raw []byte) []byte {
	var stripped bytes.Buffer
	stripped.Grow(len(raw))
	inSingle := false
	inDouble := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if inSingle {
			stripped.WriteByte(c)
			if c == '\\' && i+1 < len(raw) {
				i++
				stripped.WriteByte(raw[i])
			} else if c == '\'' {
				inSingle = false
			}
			continue
		}
		if inDouble {
			stripped.WriteByte(c)
			if c == '\\' && i+1 < len(raw) {
				i++
				stripped.WriteByte(raw[i])
			} else if c == '"' {
				inDouble = false
			}
			continue
		}
		if c == '\'' {
			inSingle = true
			stripped.WriteByte(c)
			continue
		}
		if c == '"' {
			inDouble = true
			stripped.WriteByte(c)
			continue
		}
		if c == '/' && i+1 < len(raw) && raw[i+1] == '*' {
			i += 2
			for i+1 < len(raw) && !(raw[i] == '*' && raw[i+1] == '/') {
				i++
			}
			i++
			continue
		}
		stripped.WriteByte(c)
	}
	return stripped.Bytes()
}

func minifyCSSLines(stripped []byte) []byte {
	var out bytes.Buffer
	out.Grow(len(stripped))
	for _, line := range strings.Split(string(stripped), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		out.WriteString(trimmed)
		out.WriteByte('\n')
	}
	return out.Bytes()
}

// Minify drops comments and empty lines from a standalone stylesheet.
func Minify(raw []byte) []byte {
	return minifyCSSLines(stripCSSComments(raw))
}

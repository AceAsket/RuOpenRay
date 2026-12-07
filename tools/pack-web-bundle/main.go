package main

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var bundleCSSImportPattern = regexp.MustCompile(`(?i)^@import(?:\s+url\(\s*(?:['"]([^'"]+)['"]|([^)'"\s]+))\s*\)|\s*['"]([^'"]+)['"])\s*;\s*$`)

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

func inlineBundleStylesCSS(srcRoot string, entryRel string, raw []byte) ([]byte, map[string]bool, error) {
	inlined := map[string]bool{}
	stack := map[string]bool{entryRel: true}
	expanded, err := inlineBundleCSSFile(srcRoot, entryRel, raw, inlined, stack)
	if err != nil {
		return nil, nil, err
	}
	return minifyCSSLines(expanded), inlined, nil
}

func inlineBundleCSSFile(srcRoot string, currentRel string, raw []byte, inlined map[string]bool, stack map[string]bool) ([]byte, error) {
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
			lowerTarget := strings.ToLower(target)
			if target == "" || strings.HasPrefix(target, "/") || strings.HasPrefix(target, "//") || strings.HasPrefix(lowerTarget, "http:") || strings.HasPrefix(lowerTarget, "https:") || strings.HasPrefix(lowerTarget, "data:") {
				return nil, fmt.Errorf("invalid css import %q in %s", target, currentRel)
			}
			rel := filepath.ToSlash(filepath.Clean(filepath.Join(filepath.Dir(currentRel), filepath.FromSlash(target))))
			if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || strings.HasPrefix(rel, "/") {
				return nil, fmt.Errorf("invalid css import path %q in %s", target, currentRel)
			}
			if stack[rel] {
				return nil, fmt.Errorf("cyclic css import %s -> %s", currentRel, rel)
			}
			part, err := os.ReadFile(filepath.Join(srcRoot, filepath.FromSlash(rel)))
			if err != nil {
				return nil, fmt.Errorf("read imported css %s (from %s): %w", rel, currentRel, err)
			}
			inlined[rel] = true
			stack[rel] = true
			nested, err := inlineBundleCSSFile(srcRoot, rel, part, inlined, stack)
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

func minifyCSS(raw []byte) []byte {
	return minifyCSSLines(stripCSSComments(raw))
}

func packWebBundle(srcRoot string, outPath string) (int, int64, int64, error) {
	var files []string
	err := filepath.WalkDir(srcRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(srcRoot, path)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return 0, 0, 0, fmt.Errorf("walk %s: %w", srcRoot, err)
	}
	sort.Strings(files)

	rawCSS, err := os.ReadFile(filepath.Join(srcRoot, "styles.css"))
	if err != nil {
		return 0, 0, 0, fmt.Errorf("read styles.css: %w", err)
	}
	bundledCSS, inlinedCSS, err := inlineBundleStylesCSS(srcRoot, "styles.css", rawCSS)
	if err != nil {
		return 0, 0, 0, err
	}

	tmpPath := outPath + ".tmp"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("create %s: %w", tmpPath, err)
	}
	zw := zip.NewWriter(f)
	zw.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(out, flate.BestCompression)
	})

	var rawTotal int64
	packedCount := 0
	for _, rel := range files {
		if inlinedCSS[rel] {
			continue
		}
		var data []byte
		if rel == "styles.css" {
			data = bundledCSS
		} else {
			full := filepath.Join(srcRoot, filepath.FromSlash(rel))
			data, err = os.ReadFile(full)
			if err != nil {
				_ = zw.Close()
				_ = f.Close()
				_ = os.Remove(tmpPath)
				return 0, 0, 0, fmt.Errorf("read %s: %w", full, err)
			}
			if strings.HasSuffix(rel, ".css") {
				data = minifyCSS(data)
			}
		}
		rawTotal += int64(len(data))
		method := zip.Deflate
		if strings.HasSuffix(rel, ".png") {
			method = zip.Store
		}
		hdr := &zip.FileHeader{
			Name:     "web/" + rel,
			Method:   method,
			Modified: time.Unix(0, 0).UTC(),
		}
		hdr.SetMode(0o644)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			_ = f.Close()
			_ = os.Remove(tmpPath)
			return 0, 0, 0, fmt.Errorf("zip header %s: %w", rel, err)
		}
		if _, err := w.Write(data); err != nil {
			_ = zw.Close()
			_ = f.Close()
			_ = os.Remove(tmpPath)
			return 0, 0, 0, fmt.Errorf("zip write %s: %w", rel, err)
		}
		packedCount++
	}
	if err := zw.Close(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return 0, 0, 0, fmt.Errorf("close zip: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return 0, 0, 0, fmt.Errorf("close file: %w", err)
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		_ = os.Remove(tmpPath)
		return 0, 0, 0, fmt.Errorf("rename %s: %w", outPath, err)
	}
	info, err := os.Stat(outPath)
	if err != nil {
		return packedCount, rawTotal, 0, err
	}
	return packedCount, rawTotal, info.Size(), nil
}

func main() {
	srcRoot := filepath.Join("cmd", "ruopenray-ui", "web")
	outPath := filepath.Join("cmd", "ruopenray-ui", "web_bundle.zip")
	count, rawTotal, packedSize, err := packWebBundle(srcRoot, outPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Packed %d web assets: %d bytes -> %d bytes (saved %d bytes)\n", count, rawTotal, packedSize, rawTotal-packedSize)
}

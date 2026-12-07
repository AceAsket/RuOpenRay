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

var bundleCSSImportPattern = regexp.MustCompile(`^@import\s+url\(['"]\.\/([^'"]+\.css)['"]\);\s*$`)

func inlineBundleStylesCSS(srcRoot string, raw []byte) ([]byte, map[string]bool, error) {
	inlined := map[string]bool{}
	var out bytes.Buffer
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if match := bundleCSSImportPattern.FindStringSubmatch(trimmed); len(match) == 2 {
			rel := filepath.ToSlash(filepath.Clean(match[1]))
			if rel == "." || strings.HasPrefix(rel, "../") || strings.HasPrefix(rel, "/") {
				return nil, nil, fmt.Errorf("invalid css import path %q", match[1])
			}
			part, err := os.ReadFile(filepath.Join(srcRoot, filepath.FromSlash(rel)))
			if err != nil {
				return nil, nil, fmt.Errorf("read imported css %s: %w", rel, err)
			}
			inlined[rel] = true
			out.Write(part)
			if len(part) == 0 || part[len(part)-1] != '\n' {
				out.WriteByte('\n')
			}
			continue
		}
		if strings.HasPrefix(strings.ToLower(trimmed), "@import") {
			return nil, nil, fmt.Errorf("unsupported css @import directive: %s", trimmed)
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return minifyCSS(out.Bytes()), inlined, nil
}

func minifyCSS(raw []byte) []byte {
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
	var out bytes.Buffer
	out.Grow(stripped.Len())
	for _, line := range strings.Split(stripped.String(), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		out.WriteString(trimmed)
		out.WriteByte('\n')
	}
	return out.Bytes()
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

	var inlinedCSS map[string]bool
	var bundledCSS []byte
	rawCSS, cssErr := os.ReadFile(filepath.Join(srcRoot, "styles.css"))
	if cssErr == nil {
		var inlineErr error
		bundledCSS, inlinedCSS, inlineErr = inlineBundleStylesCSS(srcRoot, rawCSS)
		if inlineErr != nil {
			return 0, 0, 0, inlineErr
		}
	} else if !os.IsNotExist(cssErr) {
		return 0, 0, 0, fmt.Errorf("read styles.css: %w", cssErr)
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
		if rel == "styles.css" && len(bundledCSS) > 0 {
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

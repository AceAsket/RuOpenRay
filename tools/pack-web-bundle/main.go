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

var bundleCSSImportPattern = regexp.MustCompile(`^@import\s+url\(['"]\.\/(styles\/[A-Za-z0-9._-]+\.css)['"]\);\s*$`)

func inlineBundleStylesCSS(srcRoot string, raw []byte) ([]byte, map[string]bool) {
	inlined := map[string]bool{}
	var out bytes.Buffer
	for _, line := range strings.Split(string(raw), "\n") {
		if match := bundleCSSImportPattern.FindStringSubmatch(strings.TrimSpace(line)); len(match) == 2 {
			rel := match[1]
			if part, err := os.ReadFile(filepath.Join(srcRoot, filepath.FromSlash(rel))); err == nil {
				inlined[rel] = true
				out.Write(part)
				if len(part) == 0 || part[len(part)-1] != '\n' {
					out.WriteByte('\n')
				}
				continue
			}
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return minifyCSS(out.Bytes()), inlined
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

func main() {
	srcRoot := filepath.Join("cmd", "ruopenray-ui", "web")
	outPath := filepath.Join("cmd", "ruopenray-ui", "web_bundle.zip")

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
		fmt.Fprintf(os.Stderr, "walk %s: %v\n", srcRoot, err)
		os.Exit(1)
	}
	sort.Strings(files)

	tmpPath := outPath + ".tmp"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "create %s: %v\n", tmpPath, err)
		os.Exit(1)
	}
	zw := zip.NewWriter(f)
	zw.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(out, flate.BestCompression)
	})

	var inlinedCSS map[string]bool
	var bundledCSS []byte
	if rawCSS, err := os.ReadFile(filepath.Join(srcRoot, "styles.css")); err == nil {
		bundledCSS, inlinedCSS = inlineBundleStylesCSS(srcRoot, rawCSS)
	}

	var rawTotal int64
	for _, rel := range files {
		if inlinedCSS[rel] {
			continue
		}
		var data []byte
		if rel == "styles.css" && len(bundledCSS) > 0 {
			data = bundledCSS
		} else {
			full := filepath.Join(srcRoot, filepath.FromSlash(rel))
			var err error
			data, err = os.ReadFile(full)
			if err != nil {
				_ = zw.Close()
				_ = f.Close()
				_ = os.Remove(tmpPath)
				fmt.Fprintf(os.Stderr, "read %s: %v\n", full, err)
				os.Exit(1)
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
			fmt.Fprintf(os.Stderr, "zip header %s: %v\n", rel, err)
			os.Exit(1)
		}
		if _, err := w.Write(data); err != nil {
			_ = zw.Close()
			_ = f.Close()
			_ = os.Remove(tmpPath)
			fmt.Fprintf(os.Stderr, "zip write %s: %v\n", rel, err)
			os.Exit(1)
		}
	}
	if err := zw.Close(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		fmt.Fprintf(os.Stderr, "close zip: %v\n", err)
		os.Exit(1)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		fmt.Fprintf(os.Stderr, "close file: %v\n", err)
		os.Exit(1)
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		_ = os.Remove(tmpPath)
		fmt.Fprintf(os.Stderr, "rename %s: %v\n", outPath, err)
		os.Exit(1)
	}
	info, _ := os.Stat(outPath)
	fmt.Printf("Packed %d web assets: %d bytes -> %d bytes (saved %d bytes)\n", len(files), rawTotal, info.Size(), rawTotal-info.Size())
}

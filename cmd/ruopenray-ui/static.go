package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

//go:embed web/*
var embeddedFiles embed.FS

var (
	stylesBundleOnce  sync.Once
	stylesBundleBytes []byte
	cssImportPattern  = regexp.MustCompile(`(?m)^@import\s+url\(['"]\.\/(styles\/[A-Za-z0-9._-]+\.css)['"]\);\s*$`)
	staticETagCache   sync.Map
)

func bundledStylesCSS() []byte {
	stylesBundleOnce.Do(func() {
		raw, err := embeddedFiles.ReadFile("web/styles.css")
		if err != nil {
			return
		}
		var out bytes.Buffer
		for _, line := range strings.Split(string(raw), "\n") {
			if match := cssImportPattern.FindStringSubmatch(strings.TrimSpace(line)); len(match) == 2 {
				if part, err := embeddedFiles.ReadFile("web/" + match[1]); err == nil {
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
		stylesBundleBytes = out.Bytes()
	})
	return stylesBundleBytes
}

func staticETag(key string, body []byte) string {
	if cached, ok := staticETagCache.Load(key); ok {
		return cached.(string)
	}
	sum := sha256.Sum256(body)
	tag := `"` + hex.EncodeToString(sum[:8]) + `"`
	staticETagCache.Store(key, tag)
	return tag
}

func (s *serverState) handleStatic(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: https://api.iconify.design; connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	path := strings.TrimPrefix(r.URL.Path, "/")
	if path == "" {
		path = "index.html"
	}
	fullPath := "web/" + filepath.ToSlash(path)
	info, statErr := fs.Stat(embeddedFiles, fullPath)
	if statErr != nil || info.IsDir() || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	var body []byte
	var err error
	if path == "styles.css" {
		body = bundledStylesCSS()
	}
	if len(body) == 0 {
		body, err = embeddedFiles.ReadFile(fullPath)
		if err != nil {
			http.NotFound(w, r)
			return
		}
	}
	if ctype := mime.TypeByExtension(filepath.Ext(path)); ctype != "" {
		w.Header().Set("content-type", ctype)
	}
	w.Header().Set("cache-control", "no-cache")
	w.Header().Set("x-ruopenray-version", appVersion)
	if path == "index.html" {
		versionQuery := "?v=" + strings.NewReplacer(" ", "-", "\"", "", "'", "").Replace(appVersion)
		text := string(body)
		text = strings.ReplaceAll(text, `href="/styles.css"`, `href="/styles.css`+versionQuery+`"`)
		text = strings.ReplaceAll(text, `src="/app.js"`, `src="/app.js`+versionQuery+`"`)
		body = []byte(text)
	}
	etag := staticETag(path+"@"+appVersion, body)
	w.Header().Set("ETag", etag)
	if strings.TrimSpace(r.Header.Get("If-None-Match")) == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if len(body) >= 512 && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		gz, gzErr := gzip.NewWriterLevel(w, gzip.BestSpeed)
		if gzErr == nil {
			_, _ = gz.Write(body)
			_ = gz.Close()
			return
		}
	}
	_, _ = w.Write(body)
}

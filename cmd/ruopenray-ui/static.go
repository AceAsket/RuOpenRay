package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

var (
	stylesBundleOnce  sync.Once
	stylesBundleBytes []byte
	stylesBundleGzip  []byte
	cssImportPattern  = regexp.MustCompile(`(?m)^@import\s+url\(['"]\.\/(styles\/[A-Za-z0-9._-]+\.css)['"]\);\s*$`)
	staticETagCache   sync.Map

	staticGzipPool = sync.Pool{
		New: func() any {
			gz, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
			return gz
		},
	}
)

func bundledStylesCSS() ([]byte, []byte) {
	stylesBundleOnce.Do(func() {
		raw, err := fs.ReadFile(embeddedFiles, "web/styles.css")
		if err != nil {
			return
		}
		var out bytes.Buffer
		for _, line := range strings.Split(string(raw), "\n") {
			if match := cssImportPattern.FindStringSubmatch(strings.TrimSpace(line)); len(match) == 2 {
				if part, err := fs.ReadFile(embeddedFiles, "web/"+match[1]); err == nil {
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
		var gzBuf bytes.Buffer
		if gz, gzErr := gzip.NewWriterLevel(&gzBuf, gzip.BestSpeed); gzErr == nil {
			_, _ = gz.Write(stylesBundleBytes)
			if gz.Close() == nil {
				stylesBundleGzip = gzBuf.Bytes()
			}
		}
	})
	return stylesBundleBytes, stylesBundleGzip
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
	if ctype := mime.TypeByExtension(filepath.Ext(path)); ctype != "" {
		w.Header().Set("content-type", ctype)
	}
	w.Header().Set("cache-control", "no-cache")
	w.Header().Set("x-ruopenray-version", appVersion)
	cacheKey := path + "@" + appVersion
	if cachedTag, ok := staticETagCache.Load(cacheKey); ok {
		etag := cachedTag.(string)
		w.Header().Set("ETag", etag)
		if strings.TrimSpace(r.Header.Get("If-None-Match")) == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	var body []byte
	var precompressed []byte
	var err error
	if path == "styles.css" {
		body, precompressed = bundledStylesCSS()
	}
	if len(body) == 0 {
		body, err = fs.ReadFile(embeddedFiles, fullPath)
		if err != nil {
			http.NotFound(w, r)
			return
		}
	}
	if path == "index.html" {
		safeVersion := strings.NewReplacer(" ", "-", "\"", "", "'", "", "<", "", ">", "", "&", "").Replace(appVersion)
		versionQuery := "?v=" + safeVersion
		text := string(body)
		text = strings.ReplaceAll(text, `href="/styles.css"`, `href="/styles.css`+versionQuery+`"`)
		text = strings.ReplaceAll(text, `src="/app.js"`, `src="/app.js`+versionQuery+`"`)
		text = strings.Replace(text, `</head>`, `  <meta name="ruopenray-version" content="`+safeVersion+`" />`+"\n  </head>", 1)
		body = []byte(text)
	}
	etag := staticETag(cacheKey, body)
	w.Header().Set("ETag", etag)
	if strings.TrimSpace(r.Header.Get("If-None-Match")) == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if len(body) >= 512 && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		if len(precompressed) > 0 {
			_, _ = w.Write(precompressed)
			return
		}
		if gz, ok := staticGzipPool.Get().(*gzip.Writer); ok && gz != nil {
			gz.Reset(w)
			_, _ = gz.Write(body)
			_ = gz.Close()
			gz.Reset(io.Discard)
			staticGzipPool.Put(gz)
			return
		}
	}
	_, _ = w.Write(body)
}

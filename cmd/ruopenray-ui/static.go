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
	"strings"
	"sync"
)

var (
	stylesBundleOnce  sync.Once
	stylesBundleBytes []byte
	stylesBundleGzip  []byte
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
		raw, err := readStylesCSS(embeddedFiles)
		if err != nil {
			return
		}
		stylesBundleBytes = raw
		var gzBuf bytes.Buffer
		if gz, gzErr := gzip.NewWriterLevel(&gzBuf, gzip.BestCompression); gzErr == nil {
			_, _ = gz.Write(stylesBundleBytes)
			if gz.Close() == nil {
				stylesBundleGzip = gzBuf.Bytes()
			}
		}
	})
	return stylesBundleBytes, stylesBundleGzip
}

type staticValidator struct {
	tag          string
	compressible bool
}

func (v staticValidator) selectEncoding(w http.ResponseWriter, r *http.Request) (bool, bool) {
	tag := v.tag
	zipped := v.compressible && acceptsGzip(r)
	if zipped {
		tag = strings.TrimSuffix(tag, "\"") + "-gzip\""
		w.Header().Set("Content-Encoding", "gzip")
	}
	w.Header().Set("ETag", tag)
	return zipped, staticTagMatches(r, tag)
}

func staticTagMatches(r *http.Request, etag string) bool {
	for _, line := range r.Header.Values("If-None-Match") {
		for _, part := range strings.Split(line, ",") {
			tag := strings.TrimSpace(part)
			if tag == "*" || strings.TrimPrefix(tag, "W/") == etag {
				return true
			}
		}
	}
	return false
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
	ext := strings.ToLower(filepath.Ext(path))
	ctype := mime.TypeByExtension(ext)
	if ctype == "" {
		ctype = map[string]string{".ico": "image/x-icon", ".woff2": "font/woff2", ".mjs": "text/javascript; charset=utf-8", ".webmanifest": "application/manifest+json"}[ext]
	}
	if ctype != "" {
		w.Header().Set("content-type", ctype)
	}
	w.Header().Set("cache-control", "no-cache")
	w.Header().Set("x-ruopenray-version", appVersion)
	cacheKey := path + "@" + appVersion
	w.Header().Add("Vary", "Accept-Encoding")
	cached, ok := staticETagCache.Load(cacheKey)
	var gzipOK, matched bool
	if ok {
		gzipOK, matched = cached.(staticValidator).selectEncoding(w, r)
		if matched {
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
	if !ok {
		sum := sha256.Sum256(body)
		v := staticValidator{tag: "\"" + hex.EncodeToString(sum[:8]) + "\"", compressible: len(body) >= 512}
		staticETagCache.Store(cacheKey, v)
		gzipOK, matched = v.selectEncoding(w, r)
		if matched {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	if gzipOK {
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

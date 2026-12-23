package main

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOpenAPISpecCoversDiagnosticsGzipAndParameters(t *testing.T) {
	spec := openAPISpec()
	paths, _ := spec["paths"].(map[string]any)
	if len(paths) == 0 {
		t.Fatal("OpenAPI paths map is empty")
	}
	if _, ok := paths["/app/update-ready"]; !ok {
		t.Fatal("/app/update-ready missing from OpenAPI spec")
	}
	pkgPath, _ := paths["/diagnostics/package"].(map[string]any)
	pkgGet, _ := pkgPath["get"].(map[string]any)
	responses, _ := pkgGet["responses"].(map[string]any)
	okResp, _ := responses["200"].(map[string]any)
	content, _ := okResp["content"].(map[string]any)
	if _, ok := content["application/gzip"]; !ok {
		t.Fatalf("/diagnostics/package must declare application/gzip, got %#v", content)
	}
	for _, route := range []string{"/profiles/get", "/geo/catalog", "/geo/download", "/logs", "/domain-monitor"} {
		item, _ := paths[route].(map[string]any)
		op, _ := item["get"].(map[string]any)
		if params, _ := op["parameters"].([]map[string]any); len(params) == 0 {
			t.Fatalf("%s missing OpenAPI query parameters", route)
		}
	}
}

func TestHandleStaticInlinesCSSSupportsETagGzipAndBlocksDirs(t *testing.T) {
	s := &serverState{}

	dirRec := httptest.NewRecorder()
	s.handleStatic(dirRec, httptest.NewRequest(http.MethodGet, "/styles", nil))
	if dirRec.Code != http.StatusNotFound {
		t.Fatalf("directory path should return 404, got %d", dirRec.Code)
	}

	cssReq := httptest.NewRequest(http.MethodGet, "/styles.css", nil)
	cssReq.Header.Set("Accept-Encoding", "gzip")
	cssRec := httptest.NewRecorder()
	s.handleStatic(cssRec, cssReq)
	if cssRec.Code != http.StatusOK || cssRec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzipped styles.css, got code=%d enc=%q", cssRec.Code, cssRec.Header().Get("Content-Encoding"))
	}
	etag := cssRec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("missing ETag on styles.css")
	}
	gz, err := gzip.NewReader(cssRec.Body)
	if err != nil {
		t.Fatalf("invalid gzip body: %v", err)
	}
	decoded, err := io.ReadAll(gz)
	_ = gz.Close()
	if err != nil || strings.Contains(string(decoded), "@import url(") || len(decoded) < 1000 {
		t.Fatalf("styles.css did not inline @import stylesheets: err=%v len=%d", err, len(decoded))
	}

	req304 := httptest.NewRequest(http.MethodGet, "/styles.css", nil)
	req304.Header.Set("Accept-Encoding", "gzip")
	req304.Header.Set("If-None-Match", "\"other\", W/"+etag)
	rec304 := httptest.NewRecorder()
	s.handleStatic(rec304, req304)
	identity := httptest.NewRecorder()
	req304.Header.Del("Accept-Encoding")
	s.handleStatic(identity, req304)
	if identity.Code != http.StatusOK || identity.Header().Get("ETag") == etag || identity.Header().Get("Vary") != "Accept-Encoding" || rec304.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatal("caches must distinguish gzip and identity")
	}
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("matching ETag should return 304, got %d", rec304.Code)
	}
}

func TestAPICSRFRejectsCrossSiteCookiePost(t *testing.T) {
	s := reliabilityState(t)
	s.addSession("cookie-tok")
	req := httptest.NewRequest(http.MethodPost, "/api/service", strings.NewReader(`{"action":"restart"}`))
	req.Host = "192.168.1.1:9090"
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "openray_session", Value: "cookie-tok"})
	rec := httptest.NewRecorder()
	s.handleAPI(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-site cookie POST should be rejected with 403, got %d %s", rec.Code, rec.Body.String())
	}
}

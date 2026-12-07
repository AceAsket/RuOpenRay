package main

import (
	"archive/zip"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackWebBundleResolvesImportedResourceURLs(t *testing.T) {
	root := t.TempDir()
	const unchanged = `.absolute{background:url(/logo.svg),url(//cdn.example/logo.svg),url(https://cdn.example/logo.svg)}
.inline{mask:url(#icon);background:url('data:image/svg+xml,a(b)')}
.literal::after{content:"url(./example.svg)"}`
	files := map[string]string{
		"styles.css":   "@import './styles/a.css';",
		"styles/a.css": "@import './sub/b.css';\n.parent{background:url('./dot.svg')}",
		"styles/sub/b.css": `.child{background:URL( "./dot.svg?v=2#icon" )}
.font{src:url(../fonts/menu.woff2)}
` + unchanged,
		"styles/dot.svg":          "parent image",
		"styles/sub/dot.svg":      "child image",
		"styles/fonts/menu.woff2": "font",
	}
	for name, content := range files {
		dest := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	archive := filepath.Join(t.TempDir(), "web.zip")
	if _, _, _, err := packWebBundle(root, archive); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	b, err := fs.ReadFile(zr, "web/styles.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	base := &url.URL{Path: "/panel/styles.css"}
	for _, tt := range []struct{ prefix, suffix, content, query, fragment string }{
		{".parent{background:url('", "')", "parent image", "", ""},
		{`.child{background:URL( "`, `" )`, "child image", "v=2", "icon"},
		{".font{src:url(", ")", "font", "", ""},
	} {
		_, rest, found := strings.Cut(css, tt.prefix)
		href, _, closed := strings.Cut(rest, tt.suffix)
		if !found || !closed {
			t.Fatalf("missing URL for %s in %s", tt.prefix, css)
		}
		resolved, err := base.Parse(href)
		if err != nil {
			t.Fatal(err)
		}
		got, err := fs.ReadFile(zr, "web/"+strings.TrimPrefix(resolved.Path, "/panel/"))
		if err != nil || string(got) != tt.content || resolved.RawQuery != tt.query || resolved.Fragment != tt.fragment {
			t.Errorf("%s resolves to %s: got %q, err=%v; want %q, query %q, fragment %q", tt.prefix, resolved, got, err, tt.content, tt.query, tt.fragment)
		}
	}
	if !strings.Contains(css, unchanged) {
		t.Errorf("absolute URLs, fragments or string literals changed in %s", css)
	}
}

func TestPackWebBundleFailsOnMissingImportedCSS(t *testing.T) {
	srcDir := t.TempDir()
	outZip := filepath.Join(t.TempDir(), "web_bundle.zip")
	if err := os.WriteFile(filepath.Join(srcDir, "styles.css"), []byte("@import url('./styles/missing.css');\n"), 0o644); err != nil {
		t.Fatalf("write styles.css: %v", err)
	}
	if _, _, _, err := packWebBundle(srcDir, outZip); err == nil {
		t.Fatal("packWebBundle succeeded despite missing imported CSS file")
	}
	if _, err := os.Stat(outZip); !os.IsNotExist(err) {
		t.Fatalf("expected no output zip on error, stat err = %v", err)
	}
}

func TestPackWebBundleInlinesImportedCSS(t *testing.T) {
	srcDir := t.TempDir()
	outZip := filepath.Join(t.TempDir(), "web_bundle.zip")
	stylesDir := filepath.Join(srcDir, "styles")
	if err := os.MkdirAll(stylesDir, 0o755); err != nil {
		t.Fatalf("mkdir styles: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stylesDir, "01-base.css"), []byte("/* comment */\nbody {\n  color: red;\n}\n"), 0o644); err != nil {
		t.Fatalf("write 01-base.css: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "styles.css"), []byte("@import url('./styles/01-base.css');\n"), 0o644); err != nil {
		t.Fatalf("write styles.css: %v", err)
	}
	if _, _, _, err := packWebBundle(srcDir, outZip); err != nil {
		t.Fatalf("packWebBundle failed: %v", err)
	}
	zr, err := zip.OpenReader(outZip)
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	defer zr.Close()
	foundStyles := false
	for _, f := range zr.File {
		if f.Name == "web/styles/01-base.css" {
			t.Fatalf("inlined CSS file %s should not be duplicated in bundle", f.Name)
		}
		if f.Name == "web/styles.css" {
			foundStyles = true
			rc, err := f.Open()
			if err != nil {
				t.Fatalf("open web/styles.css: %v", err)
			}
			body, err := io.ReadAll(rc)
			_ = rc.Close()
			if err != nil {
				t.Fatalf("read web/styles.css: %v", err)
			}
			text := string(body)
			if strings.Contains(text, "@import") {
				t.Fatalf("bundled styles.css still contains @import: %s", text)
			}
			if !strings.Contains(text, "color: red;") {
				t.Fatalf("bundled styles.css missing inlined rule: %s", text)
			}
		}
	}
	if !foundStyles {
		t.Fatal("web/styles.css missing from bundle")
	}
}

func TestPackWebBundleFailsWhenStylesCSSMissing(t *testing.T) {
	srcDir := t.TempDir()
	outZip := filepath.Join(t.TempDir(), "web_bundle.zip")
	if err := os.WriteFile(filepath.Join(srcDir, "index.html"), []byte(`<link rel="stylesheet" href="/styles.css">`), 0o644); err != nil {
		t.Fatalf("write index.html: %v", err)
	}
	if _, _, _, err := packWebBundle(srcDir, outZip); err == nil {
		t.Fatal("packWebBundle succeeded despite missing styles.css")
	}
	if _, err := os.Stat(outZip); !os.IsNotExist(err) {
		t.Fatalf("expected no output zip when styles.css is missing, stat err = %v", err)
	}
}

func TestPackWebBundleFailsOnMissingNestedImportedCSS(t *testing.T) {
	srcDir := t.TempDir()
	outZip := filepath.Join(t.TempDir(), "web_bundle.zip")
	stylesDir := filepath.Join(srcDir, "styles")
	if err := os.MkdirAll(stylesDir, 0o755); err != nil {
		t.Fatalf("mkdir styles: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "styles.css"), []byte("@import url('./styles/a.css');\n"), 0o644); err != nil {
		t.Fatalf("write styles.css: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stylesDir, "a.css"), []byte("@import url('./missing-nested.css');\n.a { color: blue; }\n"), 0o644); err != nil {
		t.Fatalf("write a.css: %v", err)
	}
	if _, _, _, err := packWebBundle(srcDir, outZip); err == nil {
		t.Fatal("packWebBundle succeeded despite missing nested imported CSS file")
	}
	if _, err := os.Stat(outZip); !os.IsNotExist(err) {
		t.Fatalf("expected no output zip on missing nested CSS, stat err = %v", err)
	}
}

func TestPackWebBundleInlinesNestedImportedCSS(t *testing.T) {
	srcDir := t.TempDir()
	outZip := filepath.Join(t.TempDir(), "web_bundle.zip")
	stylesDir := filepath.Join(srcDir, "styles")
	if err := os.MkdirAll(stylesDir, 0o755); err != nil {
		t.Fatalf("mkdir styles: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "styles.css"), []byte("@import url('./styles/a.css');\n"), 0o644); err != nil {
		t.Fatalf("write styles.css: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stylesDir, "a.css"), []byte("@import url('./b.css');\n.a { color: blue; }\n"), 0o644); err != nil {
		t.Fatalf("write a.css: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stylesDir, "b.css"), []byte(".b { color: green; }\n"), 0o644); err != nil {
		t.Fatalf("write b.css: %v", err)
	}
	if _, _, _, err := packWebBundle(srcDir, outZip); err != nil {
		t.Fatalf("packWebBundle failed: %v", err)
	}
	zr, err := zip.OpenReader(outZip)
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name == "web/styles/a.css" || f.Name == "web/styles/b.css" {
			t.Fatalf("nested inlined CSS %s should not be duplicated in bundle", f.Name)
		}
		if f.Name == "web/styles.css" {
			rc, err := f.Open()
			if err != nil {
				t.Fatalf("open web/styles.css: %v", err)
			}
			body, err := io.ReadAll(rc)
			_ = rc.Close()
			if err != nil {
				t.Fatalf("read web/styles.css: %v", err)
			}
			text := string(body)
			if strings.Contains(text, "@import") {
				t.Fatalf("bundled styles.css still contains @import: %s", text)
			}
			if !strings.Contains(text, "color: green;") || !strings.Contains(text, "color: blue;") {
				t.Fatalf("bundled styles.css missing nested rules: %s", text)
			}
		}
	}
}

func TestPackWebBundleFailsOnCyclicCSSImport(t *testing.T) {
	srcDir := t.TempDir()
	outZip := filepath.Join(t.TempDir(), "web_bundle.zip")
	stylesDir := filepath.Join(srcDir, "styles")
	if err := os.MkdirAll(stylesDir, 0o755); err != nil {
		t.Fatalf("mkdir styles: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "styles.css"), []byte("@import url('./styles/a.css');\n"), 0o644); err != nil {
		t.Fatalf("write styles.css: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stylesDir, "a.css"), []byte("@import url('./b.css');\n"), 0o644); err != nil {
		t.Fatalf("write a.css: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stylesDir, "b.css"), []byte("@import url('./a.css');\n"), 0o644); err != nil {
		t.Fatalf("write b.css: %v", err)
	}
	if _, _, _, err := packWebBundle(srcDir, outZip); err == nil {
		t.Fatal("packWebBundle succeeded despite cyclic CSS import")
	}
}

func TestPackWebBundleFailsOnSameLineCharsetAndMissingImport(t *testing.T) {
	srcDir := t.TempDir()
	outZip := filepath.Join(t.TempDir(), "web_bundle.zip")
	stylesDir := filepath.Join(srcDir, "styles")
	if err := os.MkdirAll(stylesDir, 0o755); err != nil {
		t.Fatalf("mkdir styles: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "styles.css"), []byte("@import url('./styles/a.css');\n"), 0o644); err != nil {
		t.Fatalf("write styles.css: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stylesDir, "a.css"), []byte("@charset \"UTF-8\"; @import url('./missing.css');\n.a { color: blue; }\n"), 0o644); err != nil {
		t.Fatalf("write a.css: %v", err)
	}
	if _, _, _, err := packWebBundle(srcDir, outZip); err == nil {
		t.Fatal("packWebBundle succeeded despite missing @import after @charset on the same line")
	}
	if _, err := os.Stat(outZip); !os.IsNotExist(err) {
		t.Fatalf("expected no output zip on error, stat err = %v", err)
	}
}

func TestPackWebBundleInlinesSameLineCharsetAndMultipleImports(t *testing.T) {
	srcDir := t.TempDir()
	outZip := filepath.Join(t.TempDir(), "web_bundle.zip")
	stylesDir := filepath.Join(srcDir, "styles")
	if err := os.MkdirAll(stylesDir, 0o755); err != nil {
		t.Fatalf("mkdir styles: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "styles.css"), []byte("@charset \"UTF-8\"; @import url('./styles/a.css');\n"), 0o644); err != nil {
		t.Fatalf("write styles.css: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stylesDir, "a.css"), []byte("@import url('./b.css');@import './c.css';\n.a::after { content: \"@import url('./not-a-file.css');\"; }\n"), 0o644); err != nil {
		t.Fatalf("write a.css: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stylesDir, "b.css"), []byte(".b { color: green; }\n"), 0o644); err != nil {
		t.Fatalf("write b.css: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stylesDir, "c.css"), []byte(".c { color: purple; }\n"), 0o644); err != nil {
		t.Fatalf("write c.css: %v", err)
	}
	if _, _, _, err := packWebBundle(srcDir, outZip); err != nil {
		t.Fatalf("packWebBundle failed: %v", err)
	}
	zr, err := zip.OpenReader(outZip)
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name == "web/styles/a.css" || f.Name == "web/styles/b.css" || f.Name == "web/styles/c.css" {
			t.Fatalf("inlined CSS %s should not be duplicated in bundle", f.Name)
		}
		if f.Name == "web/styles.css" {
			rc, err := f.Open()
			if err != nil {
				t.Fatalf("open web/styles.css: %v", err)
			}
			body, err := io.ReadAll(rc)
			_ = rc.Close()
			if err != nil {
				t.Fatalf("read web/styles.css: %v", err)
			}
			text := string(body)
			if !strings.Contains(text, "color: green;") || !strings.Contains(text, "color: purple;") {
				t.Fatalf("bundled styles.css missing inlined rules: %s", text)
			}
			if !strings.Contains(text, `content: "@import url('./not-a-file.css');"`) {
				t.Fatalf("CSS string literal containing @import was altered: %s", text)
			}
		}
	}
}

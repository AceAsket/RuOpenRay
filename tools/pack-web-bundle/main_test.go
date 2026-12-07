package main

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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

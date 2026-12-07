//go:build !embed_zip

package main

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestRawStylesResolveImportedURLs(t *testing.T) {
	files := fstest.MapFS{
		"web/styles.css":     {Data: []byte(`@import 'theme/dark.css';`)},
		"web/theme/dark.css": {Data: []byte(`.icon{background:url(icon.svg)}`)},
	}
	css, err := readStylesCSS(files)
	if err != nil || !strings.Contains(string(css), "url(./theme/icon.svg)") {
		t.Fatalf("raw CSS = %q, err = %v", css, err)
	}

	// Raw builds also serve changes that use CSS import syntax outside the bundler's subset.
	entry := `@import 'theme/dark.css' screen;`
	files["web/styles.css"].Data = []byte(entry)
	css, err = readStylesCSS(files)
	if err != nil || string(css) != entry {
		t.Fatalf("raw CSS fallback = %q, err = %v", css, err)
	}
}

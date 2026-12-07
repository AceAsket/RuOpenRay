//go:build !embed_zip

package main

import (
	"embed"
	"io/fs"

	"github.com/AceAsket/RuOpenRay/internal/webcss"
)

//go:embed web/*
var rawEmbeddedFiles embed.FS

var embeddedFiles fs.FS = rawEmbeddedFiles

func readStylesCSS(files fs.FS) ([]byte, error) {
	web, err := fs.Sub(files, "web")
	if err != nil {
		return nil, err
	}
	css, _, err := webcss.Bundle(web)
	if err != nil {
		// In a raw build the browser can still load imports individually.
		return fs.ReadFile(web, "styles.css")
	}
	return css, nil
}

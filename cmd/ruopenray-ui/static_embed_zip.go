//go:build embed_zip

package main

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"io/fs"
)

//go:embed web_bundle.zip
var webBundleZip []byte

var embeddedFiles fs.FS = mustOpenWebBundle()

func readStylesCSS(files fs.FS) ([]byte, error) {
	return fs.ReadFile(files, "web/styles.css")
}

func mustOpenWebBundle() fs.FS {
	reader, err := zip.NewReader(bytes.NewReader(webBundleZip), int64(len(webBundleZip)))
	if err != nil {
		panic("invalid embedded web_bundle.zip: " + err.Error())
	}
	return reader
}

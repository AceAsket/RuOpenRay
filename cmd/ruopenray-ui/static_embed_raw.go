//go:build !embed_zip

package main

import (
	"embed"
	"io/fs"
)

//go:embed web/*
var rawEmbeddedFiles embed.FS

var embeddedFiles fs.FS = rawEmbeddedFiles

package main

import (
	"archive/zip"
	"compress/flate"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"
)

func main() {
	srcRoot := filepath.Join("cmd", "ruopenray-ui", "web")
	outPath := filepath.Join("cmd", "ruopenray-ui", "web_bundle.zip")

	var files []string
	err := filepath.WalkDir(srcRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(srcRoot, path)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "walk %s: %v\n", srcRoot, err)
		os.Exit(1)
	}
	sort.Strings(files)

	tmpPath := outPath + ".tmp"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "create %s: %v\n", tmpPath, err)
		os.Exit(1)
	}
	zw := zip.NewWriter(f)
	zw.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(out, flate.BestCompression)
	})

	var rawTotal int64
	for _, rel := range files {
		full := filepath.Join(srcRoot, filepath.FromSlash(rel))
		data, err := os.ReadFile(full)
		if err != nil {
			_ = zw.Close()
			_ = f.Close()
			_ = os.Remove(tmpPath)
			fmt.Fprintf(os.Stderr, "read %s: %v\n", full, err)
			os.Exit(1)
		}
		rawTotal += int64(len(data))
		hdr := &zip.FileHeader{
			Name:     "web/" + rel,
			Method:   zip.Deflate,
			Modified: time.Unix(0, 0).UTC(),
		}
		hdr.SetMode(0o644)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			_ = f.Close()
			_ = os.Remove(tmpPath)
			fmt.Fprintf(os.Stderr, "zip header %s: %v\n", rel, err)
			os.Exit(1)
		}
		if _, err := w.Write(data); err != nil {
			_ = zw.Close()
			_ = f.Close()
			_ = os.Remove(tmpPath)
			fmt.Fprintf(os.Stderr, "zip write %s: %v\n", rel, err)
			os.Exit(1)
		}
	}
	if err := zw.Close(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		fmt.Fprintf(os.Stderr, "close zip: %v\n", err)
		os.Exit(1)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		fmt.Fprintf(os.Stderr, "close file: %v\n", err)
		os.Exit(1)
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		_ = os.Remove(tmpPath)
		fmt.Fprintf(os.Stderr, "rename %s: %v\n", outPath, err)
		os.Exit(1)
	}
	info, _ := os.Stat(outPath)
	fmt.Printf("Packed %d web assets: %d bytes -> %d bytes (saved %d bytes)\n", len(files), rawTotal, info.Size(), rawTotal-info.Size())
}

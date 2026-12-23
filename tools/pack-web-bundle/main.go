package main

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/AceAsket/RuOpenRay/internal/webcss"
)

// Only the embedded bundle needs a small brand mark. Keep the original
// asset available for future layouts and downsample in premultiplied RGBA.
func panelIcon(data []byte) ([]byte, error) {
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	const n = 96
	b := src.Bounds()
	if b.Dx() <= n || b.Dy() <= n {
		return data, nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			var r, g, blue, a, count uint64
			for j := y * b.Dy() / n; j < (y+1)*b.Dy()/n; j++ {
				for i := x * b.Dx() / n; i < (x+1)*b.Dx()/n; i++ {
					rr, gg, bb, aa := src.At(b.Min.X+i, b.Min.Y+j).RGBA()
					r += uint64(rr)
					g += uint64(gg)
					blue += uint64(bb)
					a += uint64(aa)
					count++
				}
			}
			dst.SetRGBA(x, y, color.RGBA{R: uint8(r / count >> 8), G: uint8(g / count >> 8), B: uint8(blue / count >> 8), A: uint8(a / count >> 8)})
		}
	}
	var buf bytes.Buffer
	err = png.Encode(&buf, dst)
	return buf.Bytes(), err
}

func packWebBundle(srcRoot string, outPath string) (int, int64, int64, error) {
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
		return 0, 0, 0, fmt.Errorf("walk %s: %w", srcRoot, err)
	}
	sort.Strings(files)

	bundledCSS, inlinedCSS, err := webcss.Bundle(os.DirFS(srcRoot))
	if err != nil {
		return 0, 0, 0, err
	}

	tmpPath := outPath + ".tmp"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("create %s: %w", tmpPath, err)
	}
	zw := zip.NewWriter(f)
	zw.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(out, flate.BestCompression)
	})

	var rawTotal int64
	packedCount := 0
	for _, rel := range files {
		if inlinedCSS[rel] {
			continue
		}
		var data []byte
		if rel == "styles.css" {
			data = bundledCSS
		} else {
			full := filepath.Join(srcRoot, filepath.FromSlash(rel))
			data, err = os.ReadFile(full)
			if err == nil && rel == "assets/ruopenray-icon-512.png" {
				data, err = panelIcon(data)
			}
			if err != nil {
				_ = zw.Close()
				_ = f.Close()
				_ = os.Remove(tmpPath)
				return 0, 0, 0, fmt.Errorf("read %s: %w", full, err)
			}
			if strings.HasSuffix(rel, ".css") {
				data = webcss.Minify(data)
			}
		}
		rawTotal += int64(len(data))
		method := zip.Deflate
		if strings.HasSuffix(rel, ".png") {
			method = zip.Store
		}
		hdr := &zip.FileHeader{
			Name:     "web/" + rel,
			Method:   method,
			Modified: time.Unix(0, 0).UTC(),
		}
		hdr.SetMode(0o644)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			_ = f.Close()
			_ = os.Remove(tmpPath)
			return 0, 0, 0, fmt.Errorf("zip header %s: %w", rel, err)
		}
		if _, err := w.Write(data); err != nil {
			_ = zw.Close()
			_ = f.Close()
			_ = os.Remove(tmpPath)
			return 0, 0, 0, fmt.Errorf("zip write %s: %w", rel, err)
		}
		packedCount++
	}
	if err := zw.Close(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return 0, 0, 0, fmt.Errorf("close zip: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return 0, 0, 0, fmt.Errorf("close file: %w", err)
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		_ = os.Remove(tmpPath)
		return 0, 0, 0, fmt.Errorf("rename %s: %w", outPath, err)
	}
	info, err := os.Stat(outPath)
	if err != nil {
		return packedCount, rawTotal, 0, err
	}
	return packedCount, rawTotal, info.Size(), nil
}

func main() {
	srcRoot := filepath.Join("cmd", "ruopenray-ui", "web")
	outPath := filepath.Join("cmd", "ruopenray-ui", "web_bundle.zip")
	count, rawTotal, packedSize, err := packWebBundle(srcRoot, outPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Packed %d web assets: %d bytes -> %d bytes (saved %d bytes)\n", count, rawTotal, packedSize, rawTotal-packedSize)
}

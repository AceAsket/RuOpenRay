package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestDNSListDeltaChunks(t *testing.T) {
	before := make([]string, 0, 120)
	for i := 0; i < 120; i++ {
		before = append(before, fmt.Sprintf("/example-%03d.test/4#inet#ruopenray#bypass4", i))
	}
	chunks, err := dnsListDeltaChunks("nftset", before, nil, 1024)
	if err != nil {
		t.Fatalf("dnsListDeltaChunks() error = %v", err)
	}
	if len(chunks) < 2 {
		t.Fatalf("expected multiple chunks, got %d", len(chunks))
	}
	totalLines := 0
	for i, chunk := range chunks {
		if len(chunk) > 1024 {
			t.Fatalf("chunk %d exceeds limit: %d bytes", i, len(chunk))
		}
		totalLines += strings.Count(chunk, "\n")
	}
	if totalLines != len(before) {
		t.Fatalf("total lines = %d, want %d", totalLines, len(before))
	}
}

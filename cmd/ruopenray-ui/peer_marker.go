package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	rfw "github.com/AceAsket/RuOpenRay/internal/firewall"
)

func (s *serverState) nativeNft(payload map[string]any) (string, map[string]any) {
	var marker rfw.PeerMarker
	if s.cfg.DataDir != "" {
		b, err := os.ReadFile(filepath.Join(s.cfg.DataDir, "p2p-dscp.json"))
		if err == nil && json.Unmarshal(b, &marker) != nil {
			marker = rfw.PeerMarker{}
		}
	}
	return rfw.NativeNftWithMarker(payload, marker)
}

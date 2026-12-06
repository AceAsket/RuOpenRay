//go:build linux

package system

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

func diskInfoPlatform(path string) (map[string]any, bool) {
	target := path
	if _, err := os.Stat(target); err != nil {
		target = filepath.Dir(target)
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(target, &st); err != nil {
		return nil, false
	}
	bsize := uint64(st.Bsize)
	total := uint64(st.Blocks) * bsize
	free := uint64(st.Bavail) * bsize
	used := uint64(0)
	if total >= uint64(st.Bfree)*bsize {
		used = total - uint64(st.Bfree)*bsize
	}
	pct := 0
	if total > 0 {
		pct = int((used*100 + total/2) / total)
		if pct > 100 {
			pct = 100
		}
	}
	return map[string]any{
		"ok":          true,
		"path":        path,
		"total":       int64(total),
		"used":        int64(used),
		"free":        int64(free),
		"usedPercent": fmt.Sprintf("%d%%", pct),
	}, true
}

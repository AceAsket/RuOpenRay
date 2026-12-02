//go:build linux

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

func checkRAMLogPath(path string) error {
	if path != managedRamAccessLogPath {
		return nil
	}
	dir, err := os.Stat(filepath.Dir(path))
	if err != nil {
		return err
	}
	if !dir.IsDir() || dir.Mode().Perm()&0022 != 0 || dir.Sys().(*syscall.Stat_t).Uid != 0 {
		return fmt.Errorf("небезопасный каталог RAM-журнала: %s", filepath.Dir(path))
	}
	for _, name := range append([]string{path}, rotatedLogPaths(path, 5)...) {
		info, err := os.Lstat(name)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Nlink != 1 {
			return fmt.Errorf("небезопасный файл RAM-журнала: %s", name)
		}
	}
	return nil
}

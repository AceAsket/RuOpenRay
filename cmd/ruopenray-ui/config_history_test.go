package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestListConfigHistory(t *testing.T) {
	dir := t.TempDir()
	backupDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		t.Fatal(err)
	}
	oldFile := filepath.Join(backupDir, "config-before-apply-20260101.json")
	newFile := filepath.Join(backupDir, "config-before-restore-20260102.json")
	if err := os.WriteFile(oldFile, []byte(`{"outbounds":[{"tag":"direct"}],"routing":{"rules":[{"outboundTag":"direct"}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newFile, []byte(`{"outbounds":[{"tag":"proxy"},{"tag":"direct"}],"routing":{"rules":[{"outboundTag":"proxy"},{"outboundTag":"direct"}],"balancers":[{"tag":"eu"}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t1 := time.Now().Add(-2 * time.Hour)
	t2 := time.Now().Add(-1 * time.Hour)
	_ = os.Chtimes(oldFile, t1, t1)
	_ = os.Chtimes(newFile, t2, t2)

	s := &serverState{cfg: appConfig{DataDir: dir, BackupDir: backupDir}}
	items := s.listConfigHistory(10)
	if len(items) != 2 {
		t.Fatalf("expected 2 history items, got %d", len(items))
	}
	if items[0].Name != filepath.Base(newFile) || items[0].RulesCount != 2 || items[0].OutboundsCount != 2 || items[0].BalancersCount != 1 {
		t.Fatalf("unexpected newest history item: %+v", items[0])
	}
	if items[0].Reason != "Перед откатом" || items[1].Reason != "Перед применением" {
		t.Fatalf("unexpected reasons: %q / %q", items[0].Reason, items[1].Reason)
	}
}

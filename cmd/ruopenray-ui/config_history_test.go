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
	if items[0].ValidationState != "valid" || !items[0].ValidJSON {
		t.Fatalf("expected valid state for small valid backup, got %+v", items[0])
	}
}

func TestListConfigHistoryDistinguishesLargeUncheckedFromCorruptedJSON(t *testing.T) {
	dir := t.TempDir()
	backupDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		t.Fatal(err)
	}
	largeFile := filepath.Join(backupDir, "config-before-apply-large.json")
	pad := make([]byte, 2*1024*1024+512)
	for i := range pad {
		pad[i] = 'a'
	}
	largeBody := append(append([]byte(`{"routing":{"rules":[{"domain":["`), pad...), []byte(`"]}]}}`)...)
	if err := os.WriteFile(largeFile, largeBody, 0o600); err != nil {
		t.Fatal(err)
	}
	badFile := filepath.Join(backupDir, "config-before-apply-bad.json")
	if err := os.WriteFile(badFile, []byte(`{"broken": `), 0o600); err != nil {
		t.Fatal(err)
	}
	t1 := time.Now().Add(-2 * time.Minute)
	t2 := time.Now().Add(-1 * time.Minute)
	_ = os.Chtimes(badFile, t1, t1)
	_ = os.Chtimes(largeFile, t2, t2)

	s := &serverState{cfg: appConfig{DataDir: dir, BackupDir: backupDir}}
	items := s.listConfigHistory(10)
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}
	if items[0].Name != filepath.Base(largeFile) || items[0].ValidationState != "unchecked" {
		t.Fatalf("expected large backup to be unchecked (not invalid), got %+v", items[0])
	}
	if items[1].Name != filepath.Base(badFile) || items[1].ValidationState != "invalid" || items[1].ValidJSON {
		t.Fatalf("expected corrupted small backup to be invalid, got %+v", items[1])
	}
}

func TestDescribeConfigBackupReasonForRealFilenames(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{name: "config-before-profile-20261206-120000.json", want: "Переключение профиля"},
		{name: "config-before-apply-20261206-120000.json", want: "Перед применением"},
		{name: "config-before-restore-20261206-120000.json", want: "Перед откатом"},
		{name: "config-before-subscription-20261206-120000.json", want: "Обновление подписки"},
	}
	for _, tc := range cases {
		if got := describeConfigBackupReason(tc.name); got != tc.want {
			t.Fatalf("describeConfigBackupReason(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
}

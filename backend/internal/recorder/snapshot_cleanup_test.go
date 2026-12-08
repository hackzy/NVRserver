package recorder

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"nvrserver/internal/config"
)

func TestCleanupSnapshots(t *testing.T) {
	dir := t.TempDir()
	oldDir := filepath.Join(dir, "2026-11-01")
	newDir := filepath.Join(dir, "2026-12-08")
	for _, d := range []string{oldDir, newDir} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	oldFile := filepath.Join(oldDir, "CH1_old.jpg")
	newFile := filepath.Join(newDir, "CH1_new.jpg")
	if err := os.WriteFile(oldFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().AddDate(0, 0, -8)
	_ = os.Chtimes(oldFile, past, past)
	_ = os.Chtimes(oldDir, past, past)

	m := &Manager{cfg: &config.Config{Storage: config.Storage{SnapshotRoot: dir}}}
	m.cleanupSnapshots()

	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Fatalf("过期快照没有被删除: %v", err)
	}
	if _, err := os.Stat(newFile); err != nil {
		t.Fatalf("新快照被误删: %v", err)
	}
	if _, err := os.Stat(newDir); err != nil {
		t.Fatalf("新日期目录被误删: %v", err)
	}
}

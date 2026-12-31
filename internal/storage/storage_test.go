package storage

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/peacedeath/nfqws-rework/internal/config"
)

func TestDefaultsCreatedAndValid(t *testing.T) {
	s := New(t.TempDir())
	if err := s.EnsureLayout(); err != nil {
		t.Fatal(err)
	}
	cfg, err := s.LoadConfig()
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if err := config.ValidateConfig(cfg); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}
	if _, err := s.LoadCatalog(); err != nil {
		t.Fatalf("catalog: %v", err)
	}
	if _, err := s.LoadStrategies(); err != nil {
		t.Fatalf("strategies: %v", err)
	}
	if _, err := s.LoadSets(); err != nil {
		t.Fatalf("sets: %v", err)
	}
}

func TestSaveCreatesBackupAndRestores(t *testing.T) {
	s := New(t.TempDir())
	if err := s.EnsureLayout(); err != nil {
		t.Fatal(err)
	}
	v1 := config.SetsFile{Version: 1, Sets: []config.Set{{ID: "first", Name: "First"}}}
	if err := s.SaveSets(v1); err != nil {
		t.Fatal(err)
	}
	v2 := config.SetsFile{Version: 1, Sets: []config.Set{{ID: "second", Name: "Second"}}}
	if err := s.SaveSets(v2); err != nil {
		t.Fatal(err)
	}
	backups, err := s.BackupList("sets.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(backups) != 1 {
		t.Fatalf("want 1 backup, got %v", backups)
	}
	// Откат к первой версии.
	if err := s.RestoreBackup("sets.json", backups[0]); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadSets()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Sets) != 1 || got.Sets[0].ID != "first" {
		t.Fatalf("restore failed: %+v", got)
	}
	// Восстановление само создаёт бэкап текущей (второй) версии.
	backups, _ = s.BackupList("sets.json")
	if len(backups) < 2 {
		t.Fatalf("restore must keep safety backup, got %v", backups)
	}
}

func TestRestoreRejectsBadName(t *testing.T) {
	s := New(t.TempDir())
	if err := s.EnsureLayout(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../config.json", "evil.bak/x", "foo.txt", ""} {
		if err := s.RestoreBackup("config.json", bad); err == nil {
			t.Errorf("bad backup name %q accepted", bad)
		}
	}
}

func TestLoadCorruptJSONReturnsError(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	if err := s.EnsureLayout(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sets.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoadSets(); err == nil {
		t.Fatal("expected error for corrupt JSON")
	}
}

func TestBackupRotationKeepsLimit(t *testing.T) {
	s := New(t.TempDir())
	if err := s.EnsureLayout(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxBackupsPerFile+5; i++ {
		v := config.SetsFile{Version: 1, Sets: []config.Set{{ID: "x", Notes: string(rune('a' + i%26))}}}
		if err := s.SaveSets(v); err != nil {
			t.Fatal(err)
		}
	}
	backups, err := s.BackupList("sets.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(backups) > maxBackupsPerFile {
		t.Fatalf("backup rotation broken: %d > %d", len(backups), maxBackupsPerFile)
	}
}

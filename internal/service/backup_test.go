package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"akvarell/internal/aqua"
)

// The window's and the page's backup actions: back up now, set the options (location and
// scripts kept as the file has them), restore by name.
func TestBackupDo(t *testing.T) {
	dir := t.TempDir()
	t.Cleanup(aqua.UsePluginDirForTest(dir))
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"d5_brightness": 40, "backup": {"post_snapshot_script": "sync.sh"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{}
	rep := s.backupDo(aqua.BackupOp{Action: "now"}, nil)
	if !rep.OK || len(rep.List) != 1 || rep.List[0].Reason != aqua.BackupManual {
		t.Fatalf("now: %+v", rep)
	}
	name := rep.List[0].Name

	rep = s.backupDo(aqua.BackupOp{Action: "set", Options: json.RawMessage(`{"weekly": 8, "post_snapshot_script": "evil.sh"}`)}, nil)
	if !rep.OK || rep.Options.Weekly != 8 || rep.Options.PostSnapshotScript != "sync.sh" {
		t.Fatalf("set: ok %v %q weekly %d script %q", rep.OK, rep.Error, rep.Options.Weekly, rep.Options.PostSnapshotScript)
	}
	if rep = s.backupDo(aqua.BackupOp{Action: "set", Options: json.RawMessage(`{"daily_hour": 30}`)}, nil); rep.OK {
		t.Error("daily_hour 30 accepted")
	}

	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"d5_brightness": 90, "backup": {"weekly": 8, "post_snapshot_script": "sync.sh"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// Only the backups in the folder: no path, and no other file that's in there.
	if err := os.WriteFile(filepath.Join(dir, "backups", "other.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"../../" + name, "../config.json", filepath.Join(dir, "backups", name), "other.json", "..", ""} {
		if rep = s.backupDo(aqua.BackupOp{Action: "restore", File: f}, nil); rep.OK {
			t.Errorf("restored %q", f)
		}
	}
	rep = s.backupDo(aqua.BackupOp{Action: "restore", File: name}, nil)
	if !rep.OK {
		t.Fatalf("restore: %s", rep.Error)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "config.json"))
	if !strings.Contains(string(raw), `"d5_brightness": 40`) {
		t.Errorf("not restored: %s", raw)
	}
	pre := 0
	for _, f := range rep.List {
		if f.Reason == aqua.BackupPreRestore {
			pre++
		}
	}
	if pre != 1 {
		t.Errorf("%d pre-restore backups, want 1", pre)
	}
}

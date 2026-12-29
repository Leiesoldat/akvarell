package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"akvarell/internal/aqua"
)

// The plugin runs as root, and the settings window runs as the desktop user: what the window
// asks for must never decide which folder root reads, writes and deletes in.
func TestBackupLocationNotFromTheWindow(t *testing.T) {
	plugin, theirs, secretDir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Cleanup(aqua.UsePluginDirForTest(plugin))
	if err := os.WriteFile(filepath.Join(plugin, "config.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(secretDir, "secret")
	if err := os.WriteFile(secret, []byte("only for root"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Server{}
	for name, options := range map[string]string{
		"path":        `{"path": "` + theirs + `"}`,
		"in a preset": `{"use_template": "mine", "templates": {"mine": {"path": "` + theirs + `"}}}`,
	} {
		_ = s.backupDo(aqua.BackupOp{Action: "set", Options: json.RawMessage(options)}, nil)
		s.backupRunner().Tick()
		_ = s.backupDo(aqua.BackupOp{Action: "now"}, nil)
		if ents, _ := os.ReadDir(theirs); len(ents) > 0 {
			t.Errorf("%s: root wrote %s into a folder the window chose", name, ents[0].Name())
		}
		if raw, _ := os.ReadFile(filepath.Join(plugin, "config.json")); strings.Contains(string(raw), theirs) {
			t.Errorf("%s: saved: %s", name, raw)
		}
	}
}

// Scripts are set with sudo only, in a preset as well.
func TestBackupScriptsNotFromAPreset(t *testing.T) {
	plugin := t.TempDir()
	t.Cleanup(aqua.UsePluginDirForTest(plugin))
	if err := os.WriteFile(filepath.Join(plugin, "config.json"), []byte(`{"backup": {"templates": {"mine": {"pruning_script": "ok.sh"}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{}
	rep := s.backupDo(aqua.BackupOp{Action: "set", Options: json.RawMessage(
		`{"use_template": "mine", "templates": {"mine": {"daily": 3, "pre_snapshot_script": "x.sh", "pruning_script": "y.sh"}}}`)}, nil)
	if !rep.OK || rep.Options.Daily != 3 || rep.Options.PreSnapshotScript != "" || rep.Options.PruningScript != "ok.sh" {
		t.Errorf("ok %v %q daily %d scripts %q %q", rep.OK, rep.Error, rep.Options.Daily, rep.Options.PreSnapshotScript, rep.Options.PruningScript)
	}
}

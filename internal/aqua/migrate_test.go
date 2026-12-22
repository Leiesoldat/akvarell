package aqua

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// oldInstall is a 1.x plugin folder with a backup location inside it, next to a CoolerControl
// folder.
func oldInstall(t *testing.T) Migration {
	t.Helper()
	root := t.TempDir()
	m := Migration{OldDir: filepath.Join(root, "aquapx"), NewDir: filepath.Join(root, "akvarell"), CCDir: writeCC(t, nil)}
	for f, s := range map[string]string{
		"aquapx-plugin":     "program",
		"config.json":       `{"backup":{"path":"` + m.OldDir + `/backups2"},"note":"aquapx"}`,
		"backup-state.json": `{"dir":"` + m.OldDir + `"}`,
		"backups2/aquapx-2026-12-21T120000-weekly.json": "{}",
	} {
		p := filepath.Join(m.OldDir, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return m
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMigration(t *testing.T) {
	m := oldInstall(t)
	if !m.Needed() {
		t.Fatal("1.x install not found")
	}
	ccBefore := read(t, filepath.Join(m.CCDir, "config.toml"))
	originals, err := m.Run(ccTestDevices(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if m.Needed() {
		t.Error("the old folder is still there")
	}
	if got, want := read(t, filepath.Join(m.NewDir, "config.json")), `{"backup":{"path":"`+m.NewDir+`/backups2"},"note":"aquapx"}`; got != want {
		t.Errorf("config.json %s, want %s", got, want)
	}
	if got, want := read(t, filepath.Join(m.NewDir, "backup-state.json")), `{"dir":"`+m.NewDir+`"}`; got != want {
		t.Errorf("backup-state.json %s, want %s", got, want)
	}
	if l, err := ListBackups(filepath.Join(m.NewDir, "backups2")); err != nil || len(l) != 1 || l[0].Reason != "weekly" {
		t.Errorf("1.x backups listed as %v, %v", l, err)
	}
	if _, err := os.Stat(filepath.Join(m.NewDir, "aquapx-plugin")); err == nil {
		t.Error("the old program is still there")
	}
	if read(t, filepath.Join(originals, "config.toml")) != ccBefore {
		t.Error("the original config.toml wasn't kept")
	}
	if read(t, filepath.Join(m.CCDir, "config.toml")) == ccBefore {
		t.Error("the CoolerControl settings weren't moved")
	}
}

// A device with settings that isn't connected stops it, unless told to go on; the device's
// settings then stay as they are.
func TestMigrationMissing(t *testing.T) {
	m := oldInstall(t)
	devs := ccTestDevices()[:2] // no Farbwerk
	before := readAll(t, m.CCDir)
	_, err := m.Run(devs, time.Now())
	var missing *MissingError
	if !errors.As(err, &missing) || len(missing.Names) != 1 || missing.Names[0] != tFW {
		t.Fatalf("err %v, want the Farbwerk missing", err)
	}
	if !m.Needed() || !sameFiles(before, readAll(t, m.CCDir)) {
		t.Fatal("something was changed")
	}
	m.WithoutMissing = true
	if _, err := m.Run(devs, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(m.CCDir, "modes.json")); got != before["modes.json"] {
		t.Errorf("the missing device's settings changed: %s", got)
	}
}

// When it can't finish, the plugin's folder is back as it was.
func TestMigrationUndo(t *testing.T) {
	m := oldInstall(t)
	cfg := read(t, filepath.Join(m.OldDir, "config.json"))
	cc := readAll(t, m.CCDir)
	now := time.Now()
	// The copy of the originals is in the way.
	if err := os.WriteFile(filepath.Join(m.OldDir, "coolercontrol-originals-"+now.Format("2006-01-02T150405")), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Run(ccTestDevices(), now); err == nil {
		t.Fatal("no error")
	}
	if !m.Needed() || read(t, filepath.Join(m.OldDir, "config.json")) != cfg || !sameFiles(cc, readAll(t, m.CCDir)) {
		t.Error("not everything is back as it was")
	}
	if err := os.Mkdir(m.NewDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Plan(ccTestDevices()); err == nil {
		t.Error("both folders there: no error")
	}
}

package aqua

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// usePluginDir points Akvarell's files (config.json and the state files) at a temporary folder.
func usePluginDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	old := fwPluginDir
	fwPluginDir = dir
	t.Cleanup(func() { fwPluginDir = old })
	return dir
}

func setD5CRC(cfg []byte) {
	c := CRC16USB(cfg[1:offCRC])
	cfg[offCRC], cfg[offCRC+1] = byte(c>>8), byte(c)
}

// A backup holds the D5 Next's whole report and Akvarell's files; a restore puts back only the
// parts Akvarell owns: a pump setting changed since stays (issue #12's problem), lighting goes
// back.
func TestBackupRestoreD5OwnedOnly(t *testing.T) {
	dir := usePluginDir(t)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"d5_brightness": 40, "backup": {"weekly": 4}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	f := &fakeD5{cfg: fakeD5Config()}
	d := &D5Next{dev: f}
	b, err := TakeBackup(BackupDevices{D5Next: d, Serials: map[string]string{"d5next": "12345"}}, BackupManual, "1.2.0")
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Devices) != 1 || b.Devices[0].Type != "d5next" || b.Devices[0].Serial != "12345" {
		t.Fatalf("devices %+v", b.Devices)
	}
	if _, ok := b.Files["config.json"]; !ok {
		t.Fatal("config.json not in the backup")
	}
	path, err := WriteBackup(filepath.Join(dir, "backups"), b)
	if err != nil {
		t.Fatal(err)
	}

	// Since then: the lighting and a pump setting changed on the device, the settings and the
	// backup options changed in the file.
	const pumpByte = 0x40
	f.cfg[offEffect] = 0x0b
	f.cfg[offBright] = 0x10
	f.cfg[pumpByte] = 0x99
	setD5CRC(f.cfg)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"d5_brightness": 90, "backup": {"weekly": 8}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	back, err := ReadBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	res, err := back.Restore(BackupDevices{D5Next: d})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(res.Restored, " "), "d5next") {
		t.Errorf("restored %v", res.Restored)
	}
	saved, _ := hex.DecodeString(b.Devices[0].Config)
	if f.cfg[offEffect] != saved[offEffect] || f.cfg[offBright] != saved[offBright] {
		t.Error("the lighting wasn't put back")
	}
	if f.cfg[pumpByte] != 0x99 {
		t.Error("the restore undid a pump setting (not Akvarell's to write)")
	}
	var s map[string]json.RawMessage
	raw, _ := os.ReadFile(filepath.Join(dir, "config.json"))
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	if string(s["d5_brightness"]) != "40" {
		t.Errorf("settings not restored: d5_brightness %s", s["d5_brightness"])
	}
	if !strings.Contains(string(s["backup"]), "8") {
		t.Errorf("the backup options were restored too: %s (they should stay as they are now)", s["backup"])
	}
}

// The Farbwerk is all lighting: all of it goes back.
func TestBackupRestoreFarbwerk(t *testing.T) {
	usePluginDir(t)
	fw, fake := newFakeFW(t)
	b, err := TakeBackup(BackupDevices{Farbwerk: fw}, BackupManual, "")
	if err != nil {
		t.Fatal(err)
	}
	before := append([]byte(nil), fake.cfg...)
	fake.cfg[5] ^= 0xff
	c := CRC16USB(fake.cfg[1:fwOffCRC])
	fake.cfg[fwOffCRC], fake.cfg[fwOffCRC+1] = byte(c>>8), byte(c)
	if _, err := b.Restore(BackupDevices{Farbwerk: fw}); err != nil {
		t.Fatal(err)
	}
	if fake.cfg[5] != before[5] {
		t.Error("the Farbwerk's config wasn't put back")
	}
}

// A device in the backup that isn't connected is skipped and reported; a saved config of the
// wrong length is refused; a different serial is a warning.
func TestRestoreSkipsAndChecks(t *testing.T) {
	usePluginDir(t)
	cfg := fakeD5Config()
	b := &Backup{Format: BackupFormat, Taken: time.Now().Format(time.RFC3339), Reason: BackupManual, Devices: []BackupDevice{
		{Type: "leakshield", Config: hex.EncodeToString(make([]byte, lsLen))},
		{Type: "d5next", Serial: "AAA", Config: hex.EncodeToString(cfg)},
	}}
	d := &D5Next{dev: &fakeD5{cfg: fakeD5Config()}}
	res, err := b.Restore(BackupDevices{D5Next: d, Serials: map[string]string{"d5next": "BBB"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Skipped) != 1 || !strings.Contains(res.Skipped[0], "leakshield") {
		t.Errorf("skipped %v, want the LEAKSHIELD (not connected)", res.Skipped)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "serial") {
		t.Errorf("warnings %v, want the serial", res.Warnings)
	}
	bad := &Backup{Format: BackupFormat, Devices: []BackupDevice{{Type: "d5next", Config: "00ff"}}}
	if _, err := bad.Restore(BackupDevices{D5Next: d}); err == nil {
		t.Error("a config of the wrong length was restored")
	}
}

// Two backups of the same profile have the same content key, whatever their time, reason or
// backup options; a lighting change gives another; a change outside Akvarell's parts doesn't.
func TestBackupContentKey(t *testing.T) {
	cfg := fakeD5Config()
	mk := func(cfg []byte, settings string, reason string) *Backup {
		return &Backup{Format: BackupFormat, Taken: time.Now().Format(time.RFC3339), Reason: reason,
			Devices: []BackupDevice{{Type: "d5next", Config: hex.EncodeToString(cfg)}},
			Files:   map[string]json.RawMessage{"config.json": json.RawMessage(settings)}}
	}
	a := mk(cfg, `{"d5_brightness":40,"backup":{"weekly":4},"saved_at":1}`, "weekly")
	b := mk(cfg, `{"backup":{"weekly":8},"d5_brightness":40,"saved_at":2}`, BackupManual)
	if a.ContentKey() != b.ContentKey() {
		t.Error("the same profile gave different keys")
	}
	other := append([]byte(nil), cfg...)
	other[0x40] ^= 0xff // a pump byte
	if a.ContentKey() != mk(other, `{"d5_brightness":40}`, "weekly").ContentKey() {
		t.Error("a change outside Akvarell's parts changed the key")
	}
	other[offEffect] ^= 0x01
	if a.ContentKey() == mk(other, `{"d5_brightness":40}`, "weekly").ContentKey() {
		t.Error("a lighting change didn't change the key")
	}
}

// Backups are listed newest first from their file names; other files are ignored.
func TestListBackups(t *testing.T) {
	dir := t.TempDir()
	t1 := time.Date(2026, 12, 21, 20, 30, 0, 0, time.Local)
	for _, n := range []string{BackupName(t1, "weekly"), BackupName(t1.Add(time.Hour), BackupManual), "notes.txt", "akvarell-bad.json"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := ListBackups(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Reason != BackupManual || got[1].Reason != "weekly" || !got[1].Taken.Equal(t1) {
		t.Fatalf("listed %+v", got)
	}
	if none, err := ListBackups(filepath.Join(dir, "missing")); err != nil || len(none) != 0 {
		t.Errorf("a missing folder: %v, %v", none, err)
	}
}

// A newer format is refused.
func TestReadBackupFormat(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b.json")
	if err := os.WriteFile(p, []byte(`{"format": 99}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadBackup(p); err == nil {
		t.Error("format 99 accepted")
	}
}

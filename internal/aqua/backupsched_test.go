package aqua

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLastBoundary(t *testing.T) {
	o := DefaultBackupOptions()
	loc := time.Local
	// Wednesday 2026-12-23 10:07.
	now := time.Date(2026, 12, 23, 10, 7, 0, 0, loc)
	cases := map[string]time.Time{
		"frequently": time.Date(2026, 12, 23, 10, 0, 0, 0, loc),
		"hourly":     time.Date(2026, 12, 23, 10, 0, 0, 0, loc),
		"daily":      time.Date(2026, 12, 22, 23, 59, 0, 0, loc), // today's 23:59 hasn't come yet
		"weekly":     time.Date(2026, 12, 21, 23, 30, 0, 0, loc), // Monday
		"monthly":    time.Date(2026, 12, 1, 0, 0, 0, 0, loc),
		"yearly":     time.Date(2026, 1, 1, 0, 0, 0, 0, loc),
	}
	for level, want := range cases {
		if got := lastBoundary(level, o, now); !got.Equal(want) {
			t.Errorf("%s: %v, want %v", level, got, want)
		}
	}
	// The 31st in a 30-day month is its last day.
	o.MonthlyMday = 31
	if got := lastBoundary("monthly", o, time.Date(2026, 11, 30, 12, 0, 0, 0, loc)); got.Day() != 30 {
		t.Errorf("monthly on the 31st in November: %v", got)
	}
	// Next due: the weekly after Monday 23:30 is the next Monday.
	if got := nextBoundary("weekly", DefaultBackupOptions(), now); !got.Equal(time.Date(2026, 12, 28, 23, 30, 0, 0, loc)) {
		t.Errorf("next weekly %v", got)
	}
}

func TestParseBackupOptions(t *testing.T) {
	o, err := ParseBackupOptions(nil)
	if err != nil || o.Weekly != 4 || o.Monthly != 6 || o.Daily != 0 || !o.SkipUnchanged {
		t.Fatalf("defaults %+v %v", o, err)
	}
	o, err = ParseBackupOptions(json.RawMessage(`{"use_template": "production", "monthly": 9}`))
	if err != nil || o.Hourly != 36 || o.Daily != 30 || o.Monthly != 9 {
		t.Errorf("preset then options: %+v %v", o, err)
	}
	o, err = ParseBackupOptions(json.RawMessage(`{"use_template": "mine", "templates": {"mine": {"daily": 3}}}`))
	if err != nil || o.Daily != 3 {
		t.Errorf("the user's template: %+v %v", o, err)
	}
	if _, err := ParseBackupOptions(json.RawMessage(`{"daily_hour": 25}`)); err == nil {
		t.Error("daily_hour 25 accepted")
	}
	if _, err := ParseBackupOptions(json.RawMessage(`{"pre_snapshot_script": "/usr/bin/reboot"}`)); err == nil {
		t.Error("a script path accepted (only names in the scripts folder)")
	}
	raw, err := SetBackupOption(nil, "weekly", "8")
	if err != nil {
		t.Fatal(err)
	}
	raw, err = SetBackupOption(raw, "skip_unchanged", "no")
	if err != nil {
		t.Fatal(err)
	}
	o, _ = ParseBackupOptions(raw)
	if o.Weekly != 8 || o.SkipUnchanged {
		t.Errorf("set options: %+v", o)
	}
	if _, err := SetBackupOption(raw, "weekly", "lots"); err == nil {
		t.Error("a word accepted for a count")
	}
	if _, err := SetBackupOption(raw, "nosuch", "1"); err == nil {
		t.Error("an unknown option accepted")
	}
	if d, _ := ParseBackupAge("28h"); d != 28*time.Hour {
		t.Errorf("28h = %v", d)
	}
}

// writeBackupOptions sets config.json's backup options.
func writeBackupOptions(t *testing.T, dir, opts string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"d5_brightness": 50, "backup": `+opts+`}`), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The scheduler takes each due level once per period, skips one that would hold the same
// profile, and prunes each level to its count.
func TestBackupRunnerSchedule(t *testing.T) {
	dir := usePluginDir(t)
	writeBackupOptions(t, dir, `{"daily": 2, "weekly": 0, "monthly": 0, "skip_unchanged": false}`)
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.Local)
	var logs []string
	r := &BackupRunner{Devices: func() BackupDevices { return BackupDevices{} }, Now: func() time.Time { return now },
		Logf: func(f string, a ...any) { logs = append(logs, f) }}
	st := r.Tick()
	if st.LastError != "" {
		t.Fatal(st.LastError)
	}
	list, _ := ListBackups(filepath.Join(dir, "backups"))
	if len(list) != 1 || list[0].Reason != "daily" {
		t.Fatalf("first tick: %+v", list)
	}
	now = now.Add(time.Hour) // the same period: nothing new
	r.Tick()
	if list, _ = ListBackups(filepath.Join(dir, "backups")); len(list) != 1 {
		t.Fatalf("a second backup in the same period: %d", len(list))
	}
	for day := 1; day <= 3; day++ { // three more days: pruned to 2
		now = now.Add(24 * time.Hour)
		r.Tick()
	}
	if list, _ = ListBackups(filepath.Join(dir, "backups")); len(list) != 2 {
		t.Fatalf("%d daily backups kept, want 2", len(list))
	}
	// A manual backup is never pruned.
	b, _ := TakeBackup(BackupDevices{}, BackupManual, "")
	if _, err := WriteBackup(filepath.Join(dir, "backups"), b); err != nil {
		t.Fatal(err)
	}
	now = now.Add(24 * time.Hour)
	r.Tick()
	manual := 0
	list, _ = ListBackups(filepath.Join(dir, "backups"))
	for _, f := range list {
		if f.Reason == BackupManual {
			manual++
		}
	}
	if manual != 1 {
		t.Errorf("manual backups after pruning: %d, want 1", manual)
	}
}

func TestBackupRunnerSkipUnchanged(t *testing.T) {
	dir := usePluginDir(t)
	writeBackupOptions(t, dir, `{"daily": 5, "weekly": 0, "monthly": 0}`)
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.Local)
	r := &BackupRunner{Devices: func() BackupDevices { return BackupDevices{} }, Now: func() time.Time { return now },
		Logf: func(string, ...any) {}}
	r.Tick()
	now = now.Add(24 * time.Hour)
	st := r.Tick() // nothing changed: skipped, but the period counts as done
	list, _ := ListBackups(filepath.Join(dir, "backups"))
	if len(list) != 1 {
		t.Fatalf("%d backups, want 1 (the second skipped)", len(list))
	}
	for _, l := range st.Levels {
		if l.Level == "daily" && !l.Newest.Equal(now) {
			t.Errorf("a skipped day doesn't count as taken: newest %v", l.Newest)
		}
	}
	writeBackupOptions(t, dir, `{"daily": 5, "weekly": 0, "monthly": 0, "use_template": ""}`)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"d5_brightness": 60, "backup": {"daily": 5, "weekly": 0, "monthly": 0}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	now = now.Add(24 * time.Hour)
	r.Tick() // the settings changed: taken
	if list, _ = ListBackups(filepath.Join(dir, "backups")); len(list) != 2 {
		t.Fatalf("%d backups after a change, want 2", len(list))
	}
}

// Changing the location moves the backups there.
func TestBackupRunnerMoves(t *testing.T) {
	dir := usePluginDir(t)
	writeBackupOptions(t, dir, `{"daily": 5, "weekly": 0, "monthly": 0}`)
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.Local)
	r := &BackupRunner{Devices: func() BackupDevices { return BackupDevices{} }, Now: func() time.Time { return now },
		Logf: func(string, ...any) {}}
	r.Tick()
	to := filepath.Join(t.TempDir(), "elsewhere")
	writeBackupOptions(t, dir, `{"daily": 5, "weekly": 0, "monthly": 0, "path": "`+to+`"}`)
	st := r.Tick()
	if st.Dir != to || st.LastError != "" {
		t.Fatalf("dir %s, error %q", st.Dir, st.LastError)
	}
	if moved, _ := ListBackups(to); len(moved) != 1 {
		t.Errorf("%d backups in the new folder, want 1", len(moved))
	}
	if left, _ := ListBackups(filepath.Join(dir, "backups")); len(left) != 0 {
		t.Errorf("%d backups left in the old folder", len(left))
	}
}

// Monitoring: a level with no backup within its crit age is critical.
func TestBackupMonitor(t *testing.T) {
	dir := usePluginDir(t)
	writeBackupOptions(t, dir, `{"autosnap": false, "daily": 3, "weekly": 0, "monthly": 0}`)
	r := &BackupRunner{Devices: func() BackupDevices { return BackupDevices{} }, Logf: func(string, ...any) {}}
	st := r.Tick()
	if st.State != "crit" {
		t.Errorf("state %s, want crit (daily on, no backups, autosnap off)", st.State)
	}
	writeBackupOptions(t, dir, `{"autosnap": false, "daily": 3, "weekly": 0, "monthly": 0, "monitor_dont_crit": true}`)
	if st = r.Tick(); st.State != "warn" {
		t.Errorf("state %s, want warn with monitor_dont_crit", st.State)
	}
}

// Scripts run only from the scripts folder, owned by root (here: by this user, for the test)
// and not writable by others; the pre script can stop the backup.
func TestBackupScripts(t *testing.T) {
	dir := usePluginDir(t)
	old := backupScriptOwner
	backupScriptOwner = os.Getuid()
	t.Cleanup(func() { backupScriptOwner = old })
	sd := BackupScriptDir()
	if err := os.MkdirAll(sd, 0o755); err != nil {
		t.Fatal(err)
	}
	mark := filepath.Join(dir, "ran")
	if err := os.WriteFile(filepath.Join(sd, "post.sh"), []byte("#!/bin/sh\necho \"$AKVARELL_BACKUP_TYPE $AKVARELL_SCRIPT\" > "+mark+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sd, "fail.sh"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeBackupOptions(t, dir, `{"daily": 5, "weekly": 0, "monthly": 0, "post_snapshot_script": "post.sh"}`)
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.Local)
	r := &BackupRunner{Devices: func() BackupDevices { return BackupDevices{} }, Now: func() time.Time { return now },
		Logf: func(string, ...any) {}}
	r.Tick()
	got, err := os.ReadFile(mark)
	if err != nil || strings.TrimSpace(string(got)) != "daily post_snapshot_script" {
		t.Fatalf("post script: %q %v", got, err)
	}
	// A failing pre script with no_inconsistent_snapshot: no backup.
	writeBackupOptions(t, dir, `{"daily": 5, "weekly": 0, "monthly": 0, "skip_unchanged": false, "pre_snapshot_script": "fail.sh", "no_inconsistent_snapshot": true}`)
	now = now.Add(24 * time.Hour)
	r.Tick()
	if list, _ := ListBackups(filepath.Join(dir, "backups")); len(list) != 1 {
		t.Errorf("%d backups, want 1 (the second stopped by the pre script)", len(list))
	}
	// A script writable by others isn't run.
	if err := os.Chmod(filepath.Join(sd, "post.sh"), 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := backupScriptPath("post.sh"); err == nil {
		t.Error("a world-writable script would be run")
	}
}

// The settings window can't set scripts: they stay as the file has them.
func TestKeepBackupScripts(t *testing.T) {
	cur := json.RawMessage(`{"weekly": 4, "post_snapshot_script": "sync.sh"}`)
	in := json.RawMessage(`{"weekly": 8, "post_snapshot_script": "evil.sh", "pre_snapshot_script": "x.sh"}`)
	var got map[string]any
	if err := json.Unmarshal(KeepBackupScripts(cur, in), &got); err != nil {
		t.Fatal(err)
	}
	if got["weekly"] != float64(8) || got["post_snapshot_script"] != "sync.sh" || got["pre_snapshot_script"] != nil {
		t.Errorf("got %v", got)
	}
}

// The first run takes a weekly and a monthly backup even though they're alike (each level
// keeps its own copies), and the plugin's runtime keys in config.json (the plugin log, results)
// don't count as a change.
func TestBackupRunnerLevelsAndRuntimeKeys(t *testing.T) {
	dir := usePluginDir(t)
	writeBackupOptions(t, dir, `{}`) // the defaults: 4 weekly, 6 monthly
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.Local)
	r := &BackupRunner{Devices: func() BackupDevices { return BackupDevices{} }, Now: func() time.Time { return now },
		Logf: func(string, ...any) {}}
	r.Tick()
	list, _ := ListBackups(filepath.Join(dir, "backups"))
	if len(list) != 2 {
		t.Fatalf("first run: %d backups, want a weekly and a monthly", len(list))
	}
	b, err := ReadBackup(list[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	// Only the plugin log changed: the next weekly is skipped.
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"d5_brightness": 50, "backup": {}, "log_result": {"text": "lots"}, "saved_at": 5}`), 0o644); err != nil {
		t.Fatal(err)
	}
	now = now.Add(7 * 24 * time.Hour)
	r.Tick()
	if list, _ = ListBackups(filepath.Join(dir, "backups")); len(list) != 2 {
		t.Errorf("%d backups: the plugin log counted as a change", len(list))
	}
	if strings.Contains(string(b.Files["config.json"]), "log_result") {
		t.Error("the backup holds the plugin's runtime keys")
	}
}

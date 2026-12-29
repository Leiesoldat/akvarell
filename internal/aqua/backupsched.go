package aqua

// Scheduled backups, pruning and monitoring, as Sanoid does them for snapshots: each level
// (frequently, hourly, daily, weekly, monthly, yearly) is taken once per period at its set
// time and keeps its own count of backups. The plugin calls BackupRunner.Tick about once a
// minute.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// backupStatePath is where the scheduler keeps what it has done, in the plugin's folder (so
// it doesn't move with the backups).
func backupStatePath() string {
	return filepath.Join(filepath.Dir(SettingsPath()), "backup-state.json")
}

// BackupScriptDir is the only folder backup scripts are run from: in the plugin's folder,
// which only root can write to. A script option names a file in it.
func BackupScriptDir() string { return filepath.Join(filepath.Dir(SettingsPath()), "backup-scripts") }

type backupState struct {
	Dir  string               `json:"dir,omitempty"`  // the folder the backups are in
	Done map[string]time.Time `json:"done,omitempty"` // each level's last period handled (taken or skipped)
}

func loadBackupState() backupState {
	var st backupState
	if raw, err := os.ReadFile(backupStatePath()); err == nil {
		_ = json.Unmarshal(raw, &st)
	}
	if st.Done == nil {
		st.Done = map[string]time.Time{}
	}
	return st
}

func saveBackupState(st backupState) error {
	b, _ := json.MarshalIndent(st, "", "  ")
	return saveFile(backupStatePath(), append(b, '\n'))
}

// lastBoundary is the start of level's current period: its most recent set time at or before
// now (Sanoid's hourly_min, daily_hour / daily_min, weekly_wday ..., in local time).
func lastBoundary(level string, o BackupOptions, now time.Time) time.Time {
	loc := now.Location()
	y, mo, d := now.Date()
	at := func(y int, mo time.Month, d, h, m int) time.Time { return time.Date(y, mo, d, h, m, 0, 0, loc) }
	clampDay := func(y int, mo time.Month, d int) int {
		last := time.Date(y, mo+1, 0, 0, 0, 0, 0, loc).Day()
		if d > last {
			return last
		}
		return d
	}
	switch level {
	case "frequently":
		p := time.Duration(o.FrequentPeriod) * time.Minute
		midnight := at(y, mo, d, 0, 0)
		return midnight.Add(now.Sub(midnight) / p * p)
	case "hourly":
		t := at(y, mo, d, now.Hour(), o.HourlyMin)
		if t.After(now) {
			t = t.Add(-time.Hour)
		}
		return t
	case "daily":
		t := at(y, mo, d, o.DailyHour, o.DailyMin)
		if t.After(now) {
			t = t.AddDate(0, 0, -1)
		}
		return t
	case "weekly":
		wd := o.WeeklyWday % 7
		back := (int(now.Weekday()) - wd + 7) % 7
		t := at(y, mo, d-back, o.WeeklyHour, o.WeeklyMin)
		if t.After(now) {
			t = t.AddDate(0, 0, -7)
		}
		return t
	case "monthly":
		t := at(y, mo, clampDay(y, mo, o.MonthlyMday), o.MonthlyHour, o.MonthlyMin)
		if t.After(now) {
			py, pm := y, mo-1
			if pm < 1 {
				py, pm = y-1, 12
			}
			t = at(py, pm, clampDay(py, pm, o.MonthlyMday), o.MonthlyHour, o.MonthlyMin)
		}
		return t
	case "yearly":
		m := time.Month(o.YearlyMon)
		t := at(y, m, clampDay(y, m, o.YearlyMday), o.YearlyHour, o.YearlyMin)
		if t.After(now) {
			t = at(y-1, m, clampDay(y-1, m, o.YearlyMday), o.YearlyHour, o.YearlyMin)
		}
		return t
	}
	return now
}

// BackupLevelStatus is one level's monitoring state.
type BackupLevelStatus struct {
	Level  string    `json:"level"`
	Keep   int       `json:"keep"`
	Count  int       `json:"count"`           // backups of this level on disk
	Newest time.Time `json:"newest,omitzero"` // newest backup of this level (or skipped period)
	State  string    `json:"state"`           // ok, warn, crit, off
	Next   time.Time `json:"next,omitzero"`   // when the next one is due
}

// BackupStatus is the scheduler's state for the settings window and the plugin page.
type BackupStatus struct {
	Dir       string              `json:"dir"`
	Levels    []BackupLevelStatus `json:"levels"`
	Capacity  int                 `json:"capacity"` // % of the backup folder's filesystem used
	CapState  string              `json:"capacity_state"`
	State     string              `json:"state"` // the worst of the levels and the capacity
	LastError string              `json:"last_error,omitempty"`
	Checked   time.Time           `json:"checked"`
}

// BackupRunner takes the scheduled backups, prunes and monitors.
type BackupRunner struct {
	// Devices returns the open devices (taken fresh each time: they come and go).
	Devices func() BackupDevices
	Version string
	Now     func() time.Time // time.Now if nil
	Logf    func(format string, args ...any)

	mu       sync.Mutex
	status   BackupStatus
	lastSeen map[string]string // last logged monitoring state per level, so changes are logged once
}

func (r *BackupRunner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *BackupRunner) logf(format string, args ...any) {
	if r.Logf != nil {
		r.Logf(format, args...)
		return
	}
	log.Printf(format, args...)
}

// Status is the latest status (from the last Tick).
func (r *BackupRunner) Status() BackupStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.status
}

// Tick does what's due: moves the backups if the location changed, takes the levels whose
// period has started, prunes, and updates the status. It returns the status.
func (r *BackupRunner) Tick() BackupStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	st := BackupStatus{Checked: now, State: "ok", CapState: "ok"}
	set, err := LoadSettings(SettingsPath())
	if err != nil {
		st.LastError = err.Error()
	}
	o, err := ParseBackupOptions(set.Backup)
	if err != nil {
		st.LastError = err.Error()
		r.logf("backup: %v (using the defaults)", err)
		o = DefaultBackupOptions()
	}
	state := loadBackupState()
	dir, err := backupLocation(o.Path)
	if err != nil {
		st.LastError = fmt.Sprintf("%v; using %s", err, dir)
		if st.LastError != r.status.LastError { // once, not every minute
			r.logf("backup: %s", st.LastError)
		}
	}
	if state.Dir != "" && state.Dir != dir {
		// The folder they were in may be one the window chose before 2.0.1: don't touch it then.
		if old, err := backupLocation(state.Dir); err != nil && old != state.Dir {
			r.logf("backup: the backups in %s stay there; new ones go to %s", state.Dir, dir)
			state.Dir = dir
		}
	}
	if state.Dir != "" && state.Dir != dir {
		if n, err := MoveBackups(state.Dir, dir); err != nil {
			st.LastError = fmt.Sprintf("can't use %s: %v; backups stay in %s", dir, err, state.Dir)
			r.logf("backup: %s", st.LastError)
			dir = state.Dir
		} else if n > 0 {
			r.logf("backup: moved %d backups from %s to %s", n, state.Dir, dir)
		}
	}
	state.Dir = dir
	st.Dir = dir

	if o.Autosnap {
		for _, level := range BackupLevels {
			if o.Count(level) <= 0 {
				continue
			}
			b := lastBoundary(level, o, now)
			if !state.Done[level].Before(b) {
				continue
			}
			if err := r.take(o, dir, level); err != nil {
				st.LastError = err.Error()
				r.logf("backup: %s: %v", level, err)
				continue // try again at the next tick
			}
			state.Done[level] = now
		}
	}
	if o.Autoprune {
		if err := r.prune(o, dir); err != nil {
			st.LastError = err.Error()
			r.logf("backup: pruning: %v", err)
		}
	}
	if err := saveBackupState(state); err != nil && st.LastError == "" {
		st.LastError = err.Error()
	}
	r.monitor(o, dir, state, now, &st, true)
	r.status = st
	return st
}

// Peek is the status now, without taking or pruning anything (for the settings window and
// the plugin page between ticks).
func (r *BackupRunner) Peek() BackupStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	st := BackupStatus{Checked: now, State: "ok", CapState: "ok", LastError: r.status.LastError}
	set, _ := LoadSettings(SettingsPath())
	o, err := ParseBackupOptions(set.Backup)
	if err != nil {
		st.LastError = err.Error()
		o = DefaultBackupOptions()
	}
	state := loadBackupState()
	st.Dir = BackupDir()
	r.monitor(o, st.Dir, state, now, &st, false)
	return st
}

// take takes one scheduled backup of level, with the scripts, skipping it if unchanged.
func (r *BackupRunner) take(o BackupOptions, dir, level string) error {
	b, err := TakeBackup(r.Devices(), level, r.Version)
	b.Taken = r.now().Format(time.RFC3339)
	if err != nil {
		r.logf("backup: %s: %v", level, err) // a device that couldn't be read; the rest is kept
	}
	// Skip unchanged compares with the same level's newest backup only: each level keeps its
	// own copies, so the first weekly and monthly backups are both taken even when they're
	// alike, and pruning one level never leaves another without its backup.
	if o.SkipUnchanged {
		if newest := newestBackupOf(dir, level); newest != nil && newest.ContentKey() == b.ContentKey() {
			r.logf("backup: %s: nothing changed since the last %s backup; skipped", level, level)
			return nil
		}
	}
	env := []string{"AKVARELL_BACKUP_TYPE=" + level}
	preFailed := false
	if o.PreSnapshotScript != "" {
		if err := runBackupScript(o, o.PreSnapshotScript, "pre_snapshot_script", env); err != nil {
			r.logf("backup: %v", err)
			preFailed = true
			if o.NoInconsistentSnapshot {
				return fmt.Errorf("pre_snapshot_script failed; no backup taken (no_inconsistent_snapshot)")
			}
		}
	}
	path, err := WriteBackup(dir, b)
	if err != nil {
		return err
	}
	r.logf("backup: %s backup %s", level, filepath.Base(path))
	if o.PostSnapshotScript != "" && (!preFailed || o.ForcePostSnapshotScript) {
		if err := runBackupScript(o, o.PostSnapshotScript, "post_snapshot_script", append(env, "AKVARELL_BACKUP_FILE="+path)); err != nil {
			r.logf("backup: %v", err)
		}
	}
	return nil
}

// newestBackupOf reads the newest backup of reason in dir (nil if none can be read).
func newestBackupOf(dir, reason string) *Backup {
	list, err := ListBackups(dir)
	if err != nil {
		return nil
	}
	for _, f := range list {
		if f.Reason != reason {
			continue
		}
		if b, err := ReadBackup(f.Path); err == nil {
			return b
		}
	}
	return nil
}

// prune removes each level's backups past its count, oldest first (manual, pre-restore and
// pre-migration backups are never pruned). With prune_defer, only once the filesystem is that
// full.
func (r *BackupRunner) prune(o BackupOptions, dir string) error {
	if o.PruneDefer > 0 {
		if used, err := diskUsed(dir); err == nil && used < o.PruneDefer {
			return nil
		}
	}
	list, err := ListBackups(dir)
	if err != nil {
		return err
	}
	var errs []error
	for _, level := range BackupLevels {
		keep := o.Count(level)
		n := 0
		for _, f := range list { // newest first
			if f.Reason != level {
				continue
			}
			n++
			if n <= keep {
				continue
			}
			env := []string{"AKVARELL_BACKUP_TYPE=" + level, "AKVARELL_BACKUP_FILE=" + f.Path}
			if o.PrePruningScript != "" {
				if err := runBackupScript(o, o.PrePruningScript, "pre_pruning_script", env); err != nil {
					r.logf("backup: %v; keeping %s", err, f.Name)
					continue
				}
			}
			if err := os.Remove(f.Path); err != nil {
				errs = append(errs, err)
				continue
			}
			r.logf("backup: pruned %s", f.Name)
			if o.PruningScript != "" {
				if err := runBackupScript(o, o.PruningScript, "pruning_script", env); err != nil {
					r.logf("backup: %v", err)
				}
			}
		}
	}
	return errors.Join(errs...)
}

// monitor fills in each level's state and the capacity, and logs changes.
func (r *BackupRunner) monitor(o BackupOptions, dir string, state backupState, now time.Time, st *BackupStatus, logChanges bool) {
	list, _ := ListBackups(dir)
	worst := func(a, b string) string {
		rank := map[string]int{"off": 0, "ok": 1, "warn": 2, "crit": 3}
		if rank[b] > rank[a] {
			return b
		}
		return a
	}
	if r.lastSeen == nil {
		r.lastSeen = map[string]string{}
	}
	for _, level := range BackupLevels {
		ls := BackupLevelStatus{Level: level, Keep: o.Count(level), State: "off"}
		for _, f := range list {
			if f.Reason == level {
				ls.Count++
				if ls.Newest.IsZero() {
					ls.Newest = f.Taken
				}
			}
		}
		if d := state.Done[level]; d.After(ls.Newest) {
			ls.Newest = d // a skipped (unchanged) period counts as taken
		}
		if ls.Keep > 0 && o.Autosnap {
			ls.Next = nextBoundary(level, o, now)
		}
		if o.Monitor && ls.Keep > 0 {
			ls.State = "ok"
			age := now.Sub(ls.Newest)
			warn, _ := ParseBackupAge(o.Threshold(level, "warn"))
			crit, _ := ParseBackupAge(o.Threshold(level, "crit"))
			switch {
			case crit > 0 && !o.MonitorDontCrit && (ls.Newest.IsZero() || age > crit):
				ls.State = "crit"
			case warn > 0 && !o.MonitorDontWarn && (ls.Newest.IsZero() || age > warn):
				ls.State = "warn"
			}
		}
		if logChanges {
			if ls.State != r.lastSeen[level] && (ls.State == "warn" || ls.State == "crit") {
				r.logf("backup: %s backups: %s (newest %s)", level, ls.State, ageText(ls.Newest, now))
			}
			r.lastSeen[level] = ls.State
		}
		st.Levels = append(st.Levels, ls)
		st.State = worst(st.State, ls.State)
	}
	if used, err := diskUsed(dir); err == nil {
		st.Capacity = used
		if o.Monitor {
			switch {
			case o.CapacityCrit > 0 && !o.MonitorDontCrit && used >= o.CapacityCrit:
				st.CapState = "crit"
			case o.CapacityWarn > 0 && !o.MonitorDontWarn && used >= o.CapacityWarn:
				st.CapState = "warn"
			}
		}
		if logChanges {
			if st.CapState != r.lastSeen["capacity"] && st.CapState != "ok" {
				r.logf("backup: the backup folder's filesystem is %d%% full (%s)", used, st.CapState)
			}
			r.lastSeen["capacity"] = st.CapState
		}
		st.State = worst(st.State, st.CapState)
	}
}

// nextBoundary is when level is next due.
func nextBoundary(level string, o BackupOptions, now time.Time) time.Time {
	b := lastBoundary(level, o, now)
	for step := time.Minute; step < 400*24*time.Hour; step *= 2 {
		if nb := lastBoundary(level, o, now.Add(step)); nb.After(b) {
			// narrow down to the first time the boundary moves
			lo, hi := now, now.Add(step)
			for hi.Sub(lo) > time.Second {
				mid := lo.Add(hi.Sub(lo) / 2)
				if lastBoundary(level, o, mid).After(b) {
					hi = mid
				} else {
					lo = mid
				}
			}
			return lastBoundary(level, o, hi)
		}
	}
	return time.Time{}
}

func ageText(t, now time.Time) string {
	if t.IsZero() {
		return "none yet"
	}
	return now.Sub(t).Round(time.Minute).String() + " ago"
}

// diskUsed is the % of dir's filesystem in use (dir or its nearest existing parent).
func diskUsed(dir string) (int, error) {
	for p := dir; ; p = filepath.Dir(p) {
		var fs syscall.Statfs_t
		if err := syscall.Statfs(p, &fs); err == nil {
			if fs.Blocks == 0 {
				return 0, nil
			}
			return int(100 - fs.Bavail*100/fs.Blocks), nil
		}
		if p == filepath.Dir(p) {
			return 0, fmt.Errorf("no filesystem for %s", dir)
		}
	}
}

// runBackupScript runs a backup script: a file named in the options, in BackupScriptDir, owned
// by root and not writable by group or others (the folder too), with the timeout.
func runBackupScript(o BackupOptions, name, which string, env []string) error {
	path, err := backupScriptPath(name)
	if err != nil {
		return fmt.Errorf("%s %q not run: %w", which, name, err)
	}
	ctx := context.Background()
	if o.ScriptTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(o.ScriptTimeout)*time.Second)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, path)
	env = append(env, "AKVARELL_SCRIPT="+which)
	for _, v := range env { // under their 1.x names too, for scripts written then
		env = append(env, strings.Replace(v, "AKVARELL_", "AQUAPX_", 1))
	}
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("%s %q: timed out after %ds", which, name, o.ScriptTimeout)
		}
		return fmt.Errorf("%s %q failed: %v", which, name, err)
	}
	return nil
}

// backupScriptOwner is the owner scripts must have (root; a var for tests).
var backupScriptOwner = 0

func backupScriptPath(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, "/\\") || name == "." || name == ".." {
		return "", fmt.Errorf("give the name of a file in %s", BackupScriptDir())
	}
	dir := BackupScriptDir()
	for _, p := range []string{dir, filepath.Join(dir, name)} {
		fi, err := os.Stat(p)
		if err != nil {
			return "", err
		}
		sys, ok := fi.Sys().(*syscall.Stat_t)
		if !ok || int(sys.Uid) != backupScriptOwner {
			return "", fmt.Errorf("%s isn't owned by root", p)
		}
		if fi.Mode().Perm()&0o022 != 0 {
			return "", fmt.Errorf("%s is writable by group or others", p)
		}
	}
	return filepath.Join(dir, name), nil
}

// SetBackupDir records that the backups are now in dir (after the CLI moved them), so the
// plugin doesn't try to move them again.
func SetBackupDir(dir string) error {
	st := loadBackupState()
	st.Dir = dir
	return saveBackupState(st)
}

// MoveBackups moves the backups from old to dir (created if missing), after checking Akvarell
// can write there, and returns how many it moved. Across filesystems they're copied, then
// removed from old. Both folders must be ones only root can change (see CheckBackupDir).
func MoveBackups(old, dir string) (int, error) {
	for _, d := range []string{old, dir} {
		if d == defaultBackupDir() {
			continue
		}
		if _, err := CheckBackupDir(d); err != nil {
			return 0, err
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	probe := filepath.Join(dir, ".akvarell-write-test")
	if err := writeBackupFile(probe, nil); err != nil {
		return 0, fmt.Errorf("can't write there (%w); if it's outside the plugin's folder, the plugin's systemd service may need to be allowed to write to it (see Backups in the wiki)", err)
	}
	_ = os.Remove(probe)
	list, err := ListBackups(old)
	if err != nil {
		return 0, err
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Taken.Before(list[j].Taken) })
	n := 0
	for _, f := range list {
		to := filepath.Join(dir, f.Name)
		if err := os.Rename(f.Path, to); err == nil {
			n++
			continue
		}
		raw, err := readBackupFile(f.Path)
		if err != nil {
			return n, err
		}
		if err := writeBackupFile(to, raw); err != nil {
			return n, err
		}
		if err := os.Remove(f.Path); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

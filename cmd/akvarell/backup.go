package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"akvarell/internal/aqua"
)

// cliVersion is set by release builds like the plugin's version.
var cliVersion = "dev"

// openBackupDevices opens the devices that are connected (the others are left out).
func openBackupDevices() (aqua.BackupDevices, func()) {
	devs := aqua.BackupDevices{Serials: aqua.DeviceSerials()}
	var closers []func()
	if d, err := aqua.OpenD5Next(); err == nil {
		devs.D5Next = d
		closers = append(closers, func() { d.Close() })
	}
	if l, err := aqua.OpenLeakshield(); err == nil {
		devs.Leakshield = l
		closers = append(closers, func() { l.Close() })
	}
	if f, err := aqua.OpenFarbwerk(); err == nil {
		devs.Farbwerk = f
		closers = append(closers, func() { f.Close() })
	}
	if h, err := aqua.OpenHighFlowNext(); err == nil {
		devs.HighFlowNext = h
		closers = append(closers, func() { h.Close() })
	}
	return devs, func() {
		for _, c := range closers {
			c()
		}
	}
}

func takeBackup(devs aqua.BackupDevices, reason string) string {
	b, err := aqua.TakeBackup(devs, reason, cliVersion)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: %v\n", err)
	}
	path, err := aqua.WriteBackup(aqua.BackupDir(), b)
	if err != nil {
		if os.IsPermission(err) {
			fatal(fmt.Errorf("%w (the backups are in the plugin's folder: run it with sudo, e.g. sudo /usr/local/bin/akvarell %s)", err, strings.Join(os.Args[1:], " ")))
		}
		fatal(err)
	}
	var kinds []string
	for _, d := range b.Devices {
		kinds = append(kinds, d.Type)
	}
	fmt.Printf("backed up to %s (devices: %s)\n", path, strings.Join(kinds, ", "))
	return path
}

func runBackup(args []string) {
	if args[0] == "restore" {
		if len(args) != 2 {
			usage()
		}
		path := args[1]
		if !strings.Contains(path, "/") {
			path = filepath.Join(aqua.BackupDir(), path)
		}
		b, err := aqua.ReadBackup(path)
		if err != nil {
			fatal(err)
		}
		devs, closeAll := openBackupDevices()
		defer closeAll()
		takeBackup(devs, aqua.BackupPreRestore) // so the restore can be undone
		res, err := b.Restore(devs)
		for _, w := range res.Warnings {
			fmt.Fprintln(os.Stderr, "warning:", w)
		}
		if len(res.Restored) > 0 {
			fmt.Println("restored:", strings.Join(res.Restored, ", "))
		}
		if len(res.Skipped) > 0 {
			fmt.Println("skipped:", strings.Join(res.Skipped, ", "))
		}
		if err != nil {
			fatal(err)
		}
		return
	}
	switch {
	case len(args) == 1 || (len(args) == 2 && args[1] == "now"):
		devs, closeAll := openBackupDevices()
		defer closeAll()
		takeBackup(devs, aqua.BackupManual)
	case len(args) == 2 && args[1] == "options":
		showBackupOptions()
	case len(args) >= 3 && args[1] == "set":
		setBackupOptions(args[2:])
	case len(args) == 2 && args[1] == "list":
		list, err := aqua.ListBackups(aqua.BackupDir())
		if err != nil {
			fatal(err)
		}
		if len(list) == 0 {
			fmt.Println("no backups in", aqua.BackupDir())
			return
		}
		for _, f := range list {
			fmt.Printf("%s  %-12s  %6.1f KB  %s\n", f.Taken.Format("2006-01-02 15:04:05"), f.Reason, float64(f.Size)/1024, f.Name)
		}
	default:
		usage()
	}
}

func showBackupOptions() {
	set, err := aqua.LoadSettings(aqua.SettingsPath())
	if err != nil {
		fatal(err)
	}
	o, err := aqua.ParseBackupOptions(set.Backup)
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning:", err)
	}
	var given map[string]json.RawMessage
	_ = json.Unmarshal(set.Backup, &given)
	all := map[string]json.RawMessage{}
	b, _ := json.Marshal(o)
	_ = json.Unmarshal(b, &all)
	for _, name := range aqua.BackupOptionNames() {
		v := string(all[name])
		if v == `""` {
			v = "(none)"
		}
		mark := ""
		if _, ok := given[name]; ok {
			mark = "  (set)"
		}
		fmt.Printf("%-28s %s%s\n", name, v, mark)
	}
	if p := aqua.BackupPathSet(set.Backup); p != "" {
		if _, err := aqua.CheckBackupDir(p); err != nil {
			fmt.Fprintln(os.Stderr, "\nwarning:", err)
		}
	}
	fmt.Printf("\nbackups in %s; scripts from %s\n", aqua.BackupDir(), aqua.BackupScriptDir())
}

func setBackupOptions(pairs []string) {
	path := aqua.SettingsPath()
	oldDir := aqua.BackupDir()
	err := aqua.UpdateSettings(path, func(s *aqua.Settings) error {
		raw := s.Backup
		for _, p := range pairs {
			name, value, ok := strings.Cut(p, "=")
			if !ok {
				return fmt.Errorf("%q: give name=value", p)
			}
			var err error
			if raw, err = aqua.SetBackupOption(raw, strings.TrimSpace(name), strings.TrimSpace(value)); err != nil {
				return err
			}
		}
		if p := aqua.BackupPathSet(raw); p != "" && p != aqua.BackupPathSet(s.Backup) {
			if _, err := aqua.CheckBackupDir(p); err != nil {
				return err // nothing is saved
			}
		}
		s.Backup = raw
		return nil
	})
	if err != nil {
		fatal(err)
	}
	if newDir := aqua.BackupDir(); newDir != oldDir {
		n, err := aqua.MoveBackups(oldDir, newDir)
		if err != nil {
			fatal(fmt.Errorf("the location is set, but %v; the plugin will keep using %s and retry", err, oldDir))
		}
		if err := aqua.SetBackupDir(newDir); err != nil {
			fmt.Fprintln(os.Stderr, "warning:", err)
		}
		fmt.Printf("moved %d backups to %s\n", n, newDir)
	}
	showBackupOptions()
}

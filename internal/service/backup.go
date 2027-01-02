package service

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"akvarell/internal/aqua"
)

// backupTick is how often the backup scheduler checks what's due.
var backupTick = time.Minute

// backupRunner is the plugin's backup scheduler (created by RunBackups).
func (s *Server) backupRunner() *aqua.BackupRunner {
	s.backupOnce.Do(func() {
		s.backups = &aqua.BackupRunner{Devices: s.backupDevices, Version: pluginVersion}
	})
	return s.backups
}

// backupDevices are the devices open now, with their USB serials.
func (s *Server) backupDevices() aqua.BackupDevices {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return aqua.BackupDevices{D5Next: s.dev, Leakshield: s.ls, Farbwerk: s.fw, HighFlowNext: s.hfn, Serials: aqua.DeviceSerials()}
}

// RunBackups takes the scheduled backups, prunes and monitors them (see aqua.BackupRunner)
// until stop is closed (nil: forever).
func (s *Server) RunBackups(stop <-chan struct{}) {
	r := s.backupRunner()
	for {
		r.Tick()
		select {
		case <-stop:
			return
		case <-time.After(backupTick):
		}
	}
}

// backupDo carries out a backup action from the settings window or the plugin page and
// answers with the status, the options and the list. A restore that would change the LEAKSHIELD's
// alarms asks approve first (nil: they're approved already, by CoolerControl's sign-in), and
// leaves them as they are without it.
func (s *Server) backupDo(op aqua.BackupOp, approve approver) aqua.BackupReply {
	r := s.backupRunner()
	rep := aqua.BackupReply{At: op.At, OK: true}
	fail := func(err error) {
		rep.OK, rep.Error = false, err.Error()
	}
	switch op.Action {
	case "", "status":
	case "now":
		b, err := aqua.TakeBackup(s.backupDevices(), aqua.BackupManual, pluginVersion)
		if err != nil {
			log.Printf("backup: %v", err)
		}
		path, werr := aqua.WriteBackup(aqua.BackupDir(), b)
		if werr != nil {
			fail(werr)
			break
		}
		rep.Message = "Backed up to " + filepath.Base(path)
		log.Printf("backup: manual backup %s", filepath.Base(path))
	case "restore":
		// Only one of the backups in the folder: its path comes from the list, not from the request.
		list, err := aqua.ListBackups(aqua.BackupDir())
		if err != nil {
			fail(err)
			break
		}
		i := slices.IndexFunc(list, func(f aqua.BackupFile) bool { return f.Name == op.File })
		if i < 0 {
			fail(fmt.Errorf("there's no backup %q", op.File))
			break
		}
		name := list[i].Name
		b, err := aqua.ReadBackup(list[i].Path)
		if err != nil {
			fail(err)
			break
		}
		devs := s.backupDevices()
		restore, keptAlarms := b.Restore, ""
		if approve != nil {
			changes, err := b.AlarmChanges(devs)
			if err == nil && len(changes) > 0 {
				err = approve(changes)
			}
			if err != nil {
				restore, keptAlarms = b.RestoreKeepingAlarms, err.Error()
			}
		}
		pre, err := aqua.TakeBackup(devs, aqua.BackupPreRestore, pluginVersion)
		if err != nil {
			log.Printf("backup: %v", err)
		}
		if _, err := aqua.WriteBackup(aqua.BackupDir(), pre); err != nil {
			fail(fmt.Errorf("couldn't take the backup before restoring, so nothing was restored: %w", err))
			break
		}
		res, err := restore(devs)
		if keptAlarms != "" {
			res.Warnings = append(res.Warnings, "the LEAKSHIELD's alarms weren't restored and stay as they are: "+keptAlarms)
			log.Printf("backup: the LEAKSHIELD's alarms weren't restored: %s", keptAlarms)
		}
		rep.Restore = &res
		if err != nil {
			fail(err)
		}
		rep.Message = "Restored " + name + " (a backup was taken first, so it can be undone)"
		log.Printf("backup: restored %s: %s; skipped: %s", name, strings.Join(res.Restored, ", "), strings.Join(res.Skipped, ", "))
		s.wakeSettings() // apply the restored settings now
	case "set":
		err := aqua.UpdateSettings(aqua.SettingsPath(), func(st *aqua.Settings) error {
			// Windows from before 2.0.1 still offer a location: say why it isn't taken.
			if p := aqua.BackupPathSet(op.Options); p != "" && p != aqua.BackupPathSet(st.Backup) {
				return fmt.Errorf("nothing was saved: the backup location can only be changed with sudo, " +
					"since the plugin writes there as root: sudo /usr/local/bin/akvarell backup set path=/var/backups/akvarell")
			}
			raw := aqua.KeepSudoOptions(st.Backup, op.Options) // the location and the scripts
			if _, err := aqua.ParseBackupOptions(raw); err != nil {
				return err
			}
			st.Backup = raw
			return nil
		})
		if err != nil {
			fail(err)
			break
		}
		rep.Message = "Saved"
		log.Printf("backup: options saved")
	default:
		fail(fmt.Errorf("unknown backup action %q", op.Action))
	}
	rep.Status = r.Peek()
	set, _ := aqua.LoadSettings(aqua.SettingsPath())
	rep.Set = set.Backup
	rep.Options, _ = aqua.ParseBackupOptions(set.Backup)
	rep.List, _ = aqua.ListBackups(aqua.BackupDir())
	if rep.List == nil {
		rep.List = []aqua.BackupFile{}
	}
	for name := range aqua.BackupPresets {
		rep.Presets = append(rep.Presets, name)
	}
	for name := range rep.Options.Templates {
		rep.Presets = append(rep.Presets, name)
	}
	sort.Strings(rep.Presets)
	rep.Scripts = []string{}
	if ents, err := os.ReadDir(aqua.BackupScriptDir()); err == nil {
		for _, e := range ents {
			if !e.IsDir() {
				rep.Scripts = append(rep.Scripts, e.Name())
			}
		}
	}
	return rep
}

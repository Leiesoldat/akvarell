package main

import (
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"

	"akvarell/internal/aqua"
)

// runLSAlarms handles "akvarell ls alarms ...": the LEAKSHIELD's alarm settings.
func runLSAlarms(l *aqua.Leakshield, args []string) {
	switch {
	case len(args) == 0:
		_, cfg, err := l.Read()
		if err != nil {
			fatal(err)
		}
		showLSAlarms(cfg)
		s, err := aqua.ReadLSStatus()
		if err != nil {
			fatal(err)
		}
		active := "none"
		if a := s.Active(); len(a) > 0 {
			active = strings.Join(a, ", ")
		}
		fmt.Printf("\nactive now: %s (fill level %.1f %%)\n", active, s.FillPct)
	case args[0] == "set" && len(args) > 1:
		cfg, err := l.SetAlarms(args[1:])
		if err != nil {
			fatal(err)
		}
		showLSAlarms(cfg)
	case args[0] == "restore" && len(args) == 2:
		cfg, err := l.RestoreAlarms(lsBackupConfig(args[1]))
		if err != nil {
			fatal(err)
		}
		showLSAlarms(cfg)
	case len(args) == 1 && args[0] != "set" && args[0] != "restore" && args[0] != "help":
		cfg := lsBackupConfig(args[0])
		showLSAlarms(cfg)
	default:
		fmt.Println("alarm settings:")
		for _, a := range aqua.LSAlarmSettings {
			fmt.Printf("  %-24s %s\n", a.Name, a.Values)
		}
		fatal(fmt.Errorf("usage: akvarell ls alarms [<backup> | set <name>=<value> ... | restore <backup>]"))
	}
}

func showLSAlarms(cfg []byte) {
	for _, a := range aqua.LSAlarmSettings {
		fmt.Printf("%-36s %-22s %s\n", a.Label, a.Get(cfg), a.Name)
	}
	if aqua.LSNoLeakAction(cfg) {
		fmt.Println("\nnote: neither leak alarm has an action, so a leak doesn't switch the computer off")
	}
}

// lsBackupConfig is the LEAKSHIELD's config report in a backup (a file, or a name from
// "backup list").
func lsBackupConfig(name string) []byte {
	return backupConfig(name, "leakshield", "LEAKSHIELD", aqua.CheckLeakshieldConfig)
}

func backupConfig(name, typ, label string, check func([]byte) error) []byte {
	if !strings.Contains(name, "/") {
		name = filepath.Join(aqua.BackupDir(), name)
	}
	b, err := aqua.ReadBackup(name)
	if err != nil {
		fatal(err)
	}
	for _, d := range b.Devices {
		if d.Type != typ {
			continue
		}
		cfg, err := hex.DecodeString(d.Config)
		if err == nil {
			err = check(cfg)
		}
		if err != nil {
			fatal(fmt.Errorf("the %s's config in the backup is damaged: %w", label, err))
		}
		return cfg
	}
	fatal(fmt.Errorf("the backup has no %s in it", label))
	return nil
}

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"time"

	"akvarell/internal/aqua"
)

// runMigrate moves an aquapx 1.x install to Akvarell: the plugin folder, and the saved
// CoolerControl settings to the devices' new UIDs. --check only shows what would change, also
// for a copy of CoolerControl's folder. install.sh runs both.
func runMigrate(args []string) {
	m := aqua.Migration{OldDir: aqua.OldPluginDir, NewDir: aqua.PluginDir(), CCDir: aqua.CCConfigDir}
	check, folder := false, false
	for _, a := range args {
		switch {
		case a == "--check":
			check = true
		case a == "--without-missing":
			m.WithoutMissing = true
		case a != "" && a[0] != '-' && !folder:
			m.CCDir, folder = a, true
		default:
			usage()
		}
	}
	if folder && !check {
		usage() // a copy can only be checked
	}
	if !folder && !m.Needed() {
		fmt.Println("no aquapx 1.x install to migrate")
		return
	}
	devs := aqua.ConnectedCCDevices()
	var plan *aqua.CCPlan
	var err error
	if folder {
		plan, err = aqua.PlanCCMigration(m.CCDir, devs)
	} else {
		plan, err = m.Plan(devs)
	}
	showCCPlan(plan, devs)
	if err != nil {
		migrateFailed(err)
	}
	if check {
		fmt.Println("\nThis only shows the plan; nothing was changed.")
		return
	}
	if exec.Command("systemctl", "is-active", "--quiet", "coolercontrold").Run() == nil {
		fatal(errors.New("coolercontrold is running and would overwrite the changes; run install.sh, which stops it first"))
	}
	aqua.WithPluginDir(m.OldDir, func() {
		bdevs, closeAll := openBackupDevices()
		defer closeAll()
		takeBackup(bdevs, aqua.BackupPreMigration)
	})
	originals, err := m.Run(devs, time.Now())
	if err != nil {
		fatal(fmt.Errorf("the migration failed and was undone: %w", err))
	}
	fmt.Printf("moved the plugin's folder to %s\n", m.NewDir)
	if originals != "" {
		fmt.Printf("moved the CoolerControl settings; the original files are in %s\n", originals)
	}
}

func migrateFailed(err error) {
	fmt.Fprintln(os.Stderr, "akvarell: nothing was changed:", err)
	if os.IsPermission(err) {
		fmt.Fprintln(os.Stderr, "Run it with sudo.")
	}
	var missing *aqua.MissingError
	if errors.As(err, &missing) {
		fmt.Fprintln(os.Stderr, "Connect it and try again, since its settings can only be moved while it's connected. If you\n"+
			"no longer have it, go on without it (its CoolerControl settings stay behind):\n"+
			"  sudo bash install.sh --without-missing")
	}
	os.Exit(1)
}

// showCCPlan prints what a migration changes in CoolerControl's files, by device.
func showCCPlan(plan *aqua.CCPlan, devs []aqua.CCConnected) {
	for i, m := range plan.Moves {
		serial := devs[i].Serial
		if serial == "" {
			serial = "none reported"
		}
		fmt.Printf("%s (serial: %s)\n", m.Name, serial)
		switch {
		case m.Done:
			fmt.Println("  already under the new UID")
		case m.From != "":
			fmt.Printf("  %s\n  -> %s\n", m.From, m.To)
			var files []string
			for f := range m.Refs {
				files = append(files, f)
			}
			slices.Sort(files)
			for _, f := range files {
				fmt.Printf("  %s: %d\n", f, m.Refs[f])
			}
		case len(m.Left) == 0:
			fmt.Println("  no saved CoolerControl settings")
		}
		for _, uid := range m.Left {
			fmt.Printf("  other old UID with settings, not moved: %s\n", uid)
		}
	}
	for _, n := range plan.Missing {
		fmt.Printf("%s\n  not connected, but has saved CoolerControl settings\n", n)
	}
}

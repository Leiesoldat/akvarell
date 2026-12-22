package main

import (
	"fmt"
	"os"
	"slices"

	"aquapx/internal/aqua"
)

// runCCPlan shows what moving the saved CoolerControl settings to the devices' new UIDs would
// change, without changing anything: in CoolerControl's folder, or in a copy of it.
func runCCPlan(args []string) {
	if len(args) > 1 {
		usage()
	}
	dir := aqua.CCConfigDir
	if len(args) == 1 {
		dir = args[0]
	}
	devs := aqua.ConnectedCCDevices()
	if len(devs) == 0 {
		fatal(fmt.Errorf("no devices connected"))
	}
	plan, err := aqua.PlanCCMigration(dir, devs)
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
		fmt.Printf("%s\n  not connected, but has saved CoolerControl settings; they can't be moved without it\n", n)
	}
	if err != nil {
		if os.IsPermission(err) {
			err = fmt.Errorf("%w (run it with sudo)", err)
		}
		fatal(err)
	}
	fmt.Println("\nThis only shows the plan; nothing was changed.")
}

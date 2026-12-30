package main

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"strconv"
	"strings"

	"akvarell/internal/aqua"
)

// runLSDisplay handles "akvarell ls display ...": the LEAKSHIELD's display.
func runLSDisplay(l *aqua.Leakshield, args []string) {
	var cfg []byte
	var err error
	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}
	switch {
	case cmd == "":
		if cfg, err = l.Config(); err != nil {
			fatal(err)
		}
		showLSDisplay(cfg)
	case cmd == "set" && len(args) > 1:
		if cfg, err = l.SetDisplay(args[1:]); err != nil {
			fatal(err)
		}
		showLSDisplay(cfg)
	case cmd == "page" && len(args) > 1:
		n, err := strconv.Atoi(args[1])
		if err != nil || n < 1 || n > aqua.LSPages {
			fatal(fmt.Errorf("page %q: want 1 to %d", args[1], aqua.LSPages))
		}
		if len(args) > 2 {
			cfg, err = l.SetPage(n, args[2:])
		} else {
			cfg, err = l.Config()
		}
		if err != nil {
			fatal(err)
		}
		page := aqua.LSPage(cfg, n)
		for _, s := range aqua.LSPageShown(page) {
			fmt.Printf("%-10s %s\n", s.Name, s.Get(page))
		}
	case cmd == "screen" && len(args) <= 3:
		page, file := 0, ""
		for _, a := range args[1:] {
			if n, err := strconv.Atoi(a); err == nil && page == 0 {
				if n < 1 || n > aqua.LSPages {
					fatal(fmt.Errorf("page %d: want 1 to %d", n, aqua.LSPages))
				}
				page = n
			} else {
				file = a
			}
		}
		im, on, err := l.Screen(page)
		if err != nil {
			fatal(err)
		}
		if file == "" {
			printScreen(im)
		} else if err := writePNG(file, im); err != nil {
			fatal(err)
		}
		fmt.Printf("page %d\n", on)
	case cmd == "restore" && len(args) == 2:
		if cfg, err = l.RestoreDisplay(lsSavedConfig(args[1])); err != nil {
			fatal(err)
		}
		showLSDisplay(cfg)
	case len(args) == 1 && cmd != "set" && cmd != "page" && cmd != "restore" && cmd != "help":
		showLSDisplay(lsSavedConfig(cmd))
	default:
		fmt.Println("settings of the whole display:")
		for _, s := range aqua.LSDisplaySettings {
			fmt.Printf("  %-16s %s\n", s.Name, s.Values)
		}
		fmt.Println("settings of a page:")
		for _, s := range aqua.LSPageSettings[:9] { // those of the first value; 2 to 4 are the same
			fmt.Printf("  %-16s %s\n", s.Name, s.Values)
		}
		fmt.Println("  and the same for 2 to 4, as far as the template has them")
		fmt.Printf("sources: %s\nicons:   %s\ntexts:   %s\n", strings.Join(aqua.LSSources, " "),
			strings.Join(aqua.LSIcons, " "), strings.Join(aqua.LSTexts, " "))
		fatal(fmt.Errorf("usage: akvarell ls display [<backup> | set <name>=<value> ... | page <1-10> [<name>=<value> ...] | screen [1-10] [file.png] | restore <backup>]"))
	}
}

func showLSDisplay(cfg []byte) {
	for _, s := range aqua.LSDisplaySettings {
		fmt.Printf("%-16s %s\n", s.Name, s.Get(cfg))
	}
	for n := 1; n <= aqua.LSPages; n++ {
		page := aqua.LSPage(cfg, n)
		var ps []string
		for _, s := range aqua.LSPageShown(page)[1:] {
			ps = append(ps, s.Name+"="+s.Get(page))
		}
		fmt.Printf("page %-2d %-15s %s\n", n, aqua.LSPageSettings[0].Get(page), strings.Join(ps, " "))
	}
}

// lsSavedConfig is the config report in a backup, or in a file from "ls probe" (.bin).
func lsSavedConfig(name string) []byte {
	if !strings.HasSuffix(name, ".bin") {
		return lsBackupConfig(name)
	}
	cfg, err := os.ReadFile(name)
	if err == nil {
		err = aqua.CheckLeakshieldConfig(cfg)
	}
	if err != nil {
		fatal(err)
	}
	return cfg
}

// printScreen draws the picture with half blocks, two rows of pixels a line.
func printScreen(im *image.Gray) {
	for y := 0; y < aqua.LSScreenH; y += 2 {
		var b strings.Builder
		for x := range aqua.LSScreenW {
			i := 0
			if im.GrayAt(x, y).Y > 0 {
				i = 1
			}
			if im.GrayAt(x, y+1).Y > 0 {
				i += 2
			}
			b.WriteRune([]rune(" ▀▄█")[i])
		}
		fmt.Println(b.String())
	}
}

func writePNG(name string, im image.Image) error {
	f, err := os.Create(name)
	if err != nil {
		return err
	}
	if err := png.Encode(f, im); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

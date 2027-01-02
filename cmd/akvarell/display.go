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
	case cmd == "text" && (len(args) == 1 || len(args) == 3):
		if len(args) == 3 {
			if err := l.SetText(args[1], args[2]); err != nil {
				fatal(err)
			}
		}
		texts, err := l.Texts()
		if err != nil {
			fatal(err)
		}
		for i, name := range aqua.LSTexts {
			if len(args) == 1 || args[1] == name {
				fmt.Printf("%-18s %s\n", name, aqua.LSText(texts, i))
			}
		}
	case cmd == "picture" && len(args) > 1:
		if err := runLSPicture(l, args[1], args[2:]); err != nil {
			fatal(err)
		}
	case cmd == "restore" && len(args) == 2:
		if cfg, err = l.RestoreDisplay(lsSavedConfig(args[1])); err != nil {
			fatal(err)
		}
		showLSDisplay(cfg)
	case len(args) == 1 && cmd != "set" && cmd != "page" && cmd != "text" && cmd != "picture" && cmd != "restore" && cmd != "help":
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
		fatal(fmt.Errorf("usage: akvarell ls display [<backup> | set <name>=<value> ... | page <1-10> [<name>=<value> ...] | screen [1-10] [file.png] | text [<name> <text>] | " +
			"picture <icon or logo> [<image file> [from=<1-100>] [invert] | original | save <file.png>] | restore <backup>]"))
	}
}

// runLSPicture shows, saves or changes an icon or the logo.
func runLSPicture(l *aqua.Leakshield, name string, args []string) error {
	w, h, err := aqua.LSPictureSize(name)
	if err != nil {
		return fmt.Errorf("%w; there are: %s", err, strings.Join(aqua.LSPictures(), " "))
	}
	save := len(args) == 2 && args[0] == "save"
	if len(args) > 0 && !save {
		var im *image.Gray
		if args[0] == "original" && len(args) == 1 {
			im, err = aqua.LSOriginal(name)
		} else {
			im, err = pictureFile(args, w, h)
		}
		if err == nil {
			err = l.SetPicture(name, im)
		}
		if err != nil {
			return err
		}
	}
	rep, err := l.Texts()
	if err != nil {
		return err
	}
	im, err := aqua.LSPicture(rep, name)
	if err != nil {
		return err
	}
	if save {
		return writePNG(args[1], im)
	}
	printScreen(im)
	return nil
}

// pictureFile is an image file in w x h black and white pixels: <file> [from=<percent>] [invert].
func pictureFile(args []string, w, h int) (*image.Gray, error) {
	from, invert := 50, false
	for _, a := range args[1:] {
		v, ok := strings.CutPrefix(a, "from=")
		n, err := strconv.Atoi(v)
		switch {
		case ok && err == nil && n >= 1 && n <= 100:
			from = n
		case a == "invert":
			invert = true
		default:
			return nil, fmt.Errorf("%q: want from=<1-100> or invert", a)
		}
	}
	f, err := os.Open(args[0])
	if err != nil {
		return nil, err
	}
	defer f.Close()
	im, err := aqua.ReadPicture(f, w, h)
	if err != nil {
		return nil, err
	}
	return aqua.Lit(im, from, invert), nil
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

func lsSavedConfig(name string) []byte {
	return savedConfig(name, "leakshield", "LEAKSHIELD", aqua.CheckLeakshieldConfig)
}

// savedConfig is a device's config report in a backup, or in a file from its "probe" (.bin).
func savedConfig(name, typ, label string, check func([]byte) error) []byte {
	if !strings.HasSuffix(name, ".bin") {
		return backupConfig(name, typ, label, check)
	}
	cfg, err := os.ReadFile(name)
	if err == nil {
		err = check(cfg)
	}
	if err != nil {
		fatal(err)
	}
	return cfg
}

// runD5Display handles "akvarell d5 display ...": the D5 Next's display.
func runD5Display(d *aqua.D5Next, args []string) {
	saved := func(name string) []byte { return savedConfig(name, "d5next", "D5 Next", aqua.CheckD5NextConfig) }
	var cfg []byte
	var err error
	switch {
	case len(args) == 0:
		cfg, err = d.Config()
	case args[0] == "set" && len(args) > 1:
		cfg, err = d.SetDisplay(args[1:])
	case args[0] == "restore" && len(args) == 2:
		cfg, err = d.RestoreDisplay(saved(args[1]))
	case len(args) == 1 && args[0] != "set" && args[0] != "restore" && args[0] != "help":
		cfg = saved(args[0])
	default:
		for _, s := range aqua.D5DisplaySettings {
			fmt.Printf("  %-28s %s\n", s.Name, s.Values)
		}
		fmt.Printf("sources: %s\n", strings.Join(aqua.D5ChartSources, " "))
		err = fmt.Errorf("usage: akvarell d5 display [<backup> | set <name>=<value> ... | restore <backup>]")
	}
	if err != nil {
		fatal(err)
	}
	for _, s := range aqua.D5DisplaySettings {
		fmt.Printf("%-28s %s\n", s.Name, s.Get(cfg))
	}
}

// printScreen draws the picture with half blocks, two rows of pixels a line.
func printScreen(im *image.Gray) {
	for y := 0; y < im.Bounds().Dy(); y += 2 {
		var b strings.Builder
		for x := range im.Bounds().Dx() {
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

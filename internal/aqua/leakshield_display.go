package aqua

// The LEAKSHIELD's display: its settings and ten pages in the config report (0x03), and the page
// the display is showing, read back as a picture (report 0x05). Decoded 2026-12-30 from aquasuite
// captures changing one setting at a time; see re/PROTOCOL.md.

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Offsets in the config report.
const (
	lsOffPageTime   = 63 // u16 BE, 1/10 s
	lsOffDispBright = 65 // 0 maximum, 1 medium, 2 low
	lsOffDispIdle   = 66 // the same, 3 off
	lsOffDispFlags  = 72 // lsDisp* bits
	lsOffPages      = 73 // LSPages records of lsPageLen bytes

	// Which of these two is which follows from aquasuite's order only: not confirmed on hardware.
	lsDispNoPageChange = 0x01
	lsDispRotate       = 0x08

	lsDispInvert       = 0x02 // only while 0x04 is set
	lsDispNoAutoInvert = 0x04
	lsDispFlags        = lsDispNoPageChange | lsDispInvert | lsDispNoAutoInvert | lsDispRotate

	// LSPages is the number of display pages.
	LSPages   = 10
	lsPageLen = 46

	// Offsets in a page's record. Icons, texts and sources are 0xff for none.
	lsPageTemplate = 0
	lsPageFlags    = 1
	lsPageIcons    = 2  // 4 bytes
	lsPageTexts    = 6  // 4 bytes
	lsPageSources  = 14 // 4 bytes, the source's index times 4
	lsPageDecimals = 22 // 4 bytes
	lsPageLimits   = 30 // 4 pairs of u16 BE: a bar's ends

	lsPageStandby = 0x01 // shown in standby
	lsPageNormal  = 0x02 // shown in normal operation
	lsNone        = 0xff
)

// lsDisplayOwned are the display settings' parts of the config report.
var lsDisplayOwned = []span{
	{at: lsOffPageTime, n: lsOffDispIdle + 1 - lsOffPageTime},
	{at: lsOffDispFlags, n: 1, mask: lsDispFlags},
	{at: lsOffPages, n: LSPages * lsPageLen},
}

// LSTemplate is a page template: which of a page's four icons, texts and sources it shows.
type LSTemplate struct {
	Name, Label           string
	Texts, Icons, Sources int
	Limits                bool // its sources have a bar with a minimum and maximum
}

// LSTemplates are the templates in the device's (and aquasuite's) order.
var LSTemplates = []LSTemplate{
	{Name: "logo", Label: "Logo"},
	{Name: "chart", Label: "Chart", Sources: 1},
	{Name: "one-value", Label: "One value", Texts: 1, Icons: 1, Sources: 1},
	{Name: "two-values", Label: "Two values", Texts: 2, Icons: 2, Sources: 2},
	{Name: "four-values", Label: "Four values", Texts: 4, Sources: 4},
	{Name: "three-values-1", Label: "Three values 1", Texts: 1, Icons: 2, Sources: 3},
	{Name: "three-values-2", Label: "Three values 2", Texts: 1, Icons: 1, Sources: 3},
	{Name: "date-time", Label: "Date and time"},
	{Name: "two-bars", Label: "Two bars", Texts: 2, Icons: 2, Sources: 2, Limits: true},
	{Name: "four-bars-1", Label: "Four bars 1", Icons: 2, Sources: 4, Limits: true},
	{Name: "four-bars-2", Label: "Four bars 2", Texts: 1, Sources: 4, Limits: true},
	{Name: "value-bar", Label: "Value and bar", Texts: 1, Sources: 1, Limits: true},
	{Name: "value-time", Label: "Value and time", Texts: 1, Icons: 1, Sources: 1},
	{Name: "state", Label: "LEAKSHIELD state"},
}

// The names of what a page can show, by the number stored.
var (
	LSIcons = []string{"fan", "flow", "gauge", "sensor-temp", "chip-temp", "water-temp", "warning",
		"rotation", "beaker", "plus-minus", "clock", "cpu", "data", "disc", "power", "pump"}
	LSSources = []string{"pressure", "fill-level", "volume-change", "pressure-change", "pump-speed", "flow",
		"sensor-a", "sensor-b", "sensor-1", "sensor-2", "sensor-3", "sensor-4", "sensor-5", "sensor-6",
		"sensor-7", "sensor-8", "sensor-9", "sensor-10", "sensor-11", "sensor-12"}
	// LSTexts are the texts' names before anyone renames them: the texts themselves are in report
	// 0x08, which only says what a number reads as on the display.
	LSTexts = slices.Concat(LSSources, lsNumbered("name", 1, 15), []string{"temp-range"},
		lsNumbered("led-controller", 2, 4), []string{"strip"})

	lsBrightness = []string{"maximum", "medium", "low", "off"}
	// lsWhole are the sources aquasuite shows without decimals.
	lsWhole = []string{"volume-change", "pump-speed"}
)

func lsNumbered(name string, from, to int) []string {
	var out []string
	for i := from; i <= to; i++ {
		out = append(out, fmt.Sprintf("%s-%d", name, i))
	}
	return out
}

// LSDisplaySetting is a display setting, or one of a page's: how it's shown and set.
type LSDisplaySetting struct {
	Name, Values string

	get func(b []byte) string
	set func(b []byte, v string) error
}

// Get is the setting's value in b: the config report, or a page's record (LSPage).
func (s LSDisplaySetting) Get(b []byte) string { return s.get(b) }

func lsDispSwitch(name string, off int, bit byte, inverted bool) LSDisplaySetting {
	a := lsBit(name, "", off, bit, inverted)
	return LSDisplaySetting{Name: name, Values: a.Values, get: a.get, set: a.set}
}

// lsChoice is one of names in a byte (step times its place), 0xff being "none" if none is set.
func lsChoice(name, values string, off int, names []string, step int, none bool) LSDisplaySetting {
	return LSDisplaySetting{Name: name, Values: values,
		get: func(b []byte) string {
			switch v := int(b[off]); {
			case none && v == lsNone:
				return "none"
			case v%step == 0 && v/step < len(names):
				return names[v/step]
			default:
				return fmt.Sprintf("unknown (0x%02x)", v)
			}
		},
		set: func(b []byte, v string) error {
			if none && v == "none" {
				b[off] = lsNone
				return nil
			}
			i := slices.Index(names, v)
			if i < 0 {
				return fmt.Errorf("%s: %q isn't one of %s", name, v, strings.Join(names, ", "))
			}
			b[off] = byte(i * step)
			return nil
		}}
}

func lsWholeNumber(name string, lo, hi int, get func(b []byte) int, set func(b []byte, n int)) LSDisplaySetting {
	return LSDisplaySetting{Name: name, Values: fmt.Sprintf("%d-%d", lo, hi),
		get: func(b []byte) string { return strconv.Itoa(get(b)) },
		set: func(b []byte, v string) error {
			n, err := strconv.Atoi(v)
			if err != nil || n < lo || n > hi {
				return fmt.Errorf("%s: want %d to %d, not %q", name, lo, hi, v)
			}
			set(b, n)
			return nil
		}}
}

// LSDisplaySettings are the settings for the whole display, in aquasuite's order.
var LSDisplaySettings = []LSDisplaySetting{
	lsChoice("brightness", "maximum|medium|low", lsOffDispBright, lsBrightness[:3], 1, false),
	lsChoice("idle-brightness", "maximum|medium|low|off", lsOffDispIdle, lsBrightness, 1, false),
	lsDispSwitch("page-change", lsOffDispFlags, lsDispNoPageChange, true),
	{Name: "page-time", Values: "3-300 s",
		get: func(cfg []byte) string {
			return strconv.FormatFloat(float64(be16(cfg[lsOffPageTime:]))/10, 'f', -1, 64) + " s"
		},
		set: func(cfg []byte, v string) error {
			n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(v, "s")), 64)
			if err != nil || !(n >= 3 && n <= 300) {
				return fmt.Errorf("page-time: want 3 to 300 s, not %q", v)
			}
			putBE16(cfg[lsOffPageTime:], uint16(math.Round(n*10)))
			return nil
		}},
	lsDispSwitch("rotate", lsOffDispFlags, lsDispRotate, false),
	{Name: "invert", Values: "on|off|auto",
		get: func(cfg []byte) string {
			switch f := cfg[lsOffDispFlags]; {
			case f&lsDispNoAutoInvert == 0:
				return "auto"
			case f&lsDispInvert != 0:
				return "on"
			}
			return "off"
		},
		set: func(cfg []byte, v string) error {
			bits, ok := map[string]byte{"auto": 0, "off": lsDispNoAutoInvert, "on": lsDispNoAutoInvert | lsDispInvert}[v]
			if !ok {
				return fmt.Errorf("invert: want on, off or auto, not %q", v)
			}
			cfg[lsOffDispFlags] = cfg[lsOffDispFlags]&^(lsDispInvert|lsDispNoAutoInvert) | bits
			return nil
		}},
}

// LSPageSettings are a page's settings. Icons, texts and sources are numbered from the top left;
// a template shows only some of them (LSPageShown), and the others are kept.
var LSPageSettings = lsPageSettings()

func lsPageSettings() []LSDisplaySetting {
	names := make([]string, len(LSTemplates))
	for i, t := range LSTemplates {
		names[i] = t.Name
	}
	out := []LSDisplaySetting{
		lsChoice("template", strings.Join(names, "|"), lsPageTemplate, names, 1, false),
		lsDispSwitch("normal", lsPageFlags, lsPageNormal, false),
		lsDispSwitch("standby", lsPageFlags, lsPageStandby, false),
	}
	for i := range 4 {
		n := strconv.Itoa(i + 1)
		dec, lim := lsPageDecimals+i, lsPageLimits+4*i
		src := lsChoice("source"+n, "<source>|none", lsPageSources+i, LSSources, 4, true)
		pick := src.set
		src.set = func(p []byte, v string) error {
			err := pick(p, v)
			if err == nil && slices.Contains(lsWhole, v) {
				p[dec] = 0 // as aquasuite does
			}
			return err
		}
		limit := func(name string, at int) LSDisplaySetting {
			return lsWholeNumber(name+n, 0, 65535,
				func(p []byte) int { return int(be16(p[at:])) },
				func(p []byte, v int) { putBE16(p[at:], uint16(v)) })
		}
		out = append(out,
			lsChoice("text"+n, "<text>|none", lsPageTexts+i, LSTexts, 1, true),
			lsChoice("icon"+n, "<icon>|none", lsPageIcons+i, LSIcons, 1, true),
			src,
			lsWholeNumber("decimals"+n, 0, 2,
				func(p []byte) int { return int(p[dec]) }, func(p []byte, v int) { p[dec] = byte(v) }),
			limit("min", lim), limit("max", lim+2))
	}
	return out
}

// LSPage is page n's (1-10) record in a config report.
func LSPage(cfg []byte, n int) []byte {
	at := lsOffPages + (n-1)*lsPageLen
	return cfg[at : at+lsPageLen : at+lsPageLen]
}

// LSPageShown are the settings that matter for the page's template.
func LSPageShown(page []byte) []LSDisplaySetting {
	t := int(page[lsPageTemplate])
	if t >= len(LSTemplates) {
		return LSPageSettings
	}
	tpl := LSTemplates[t]
	limits := 0
	if tpl.Limits {
		limits = tpl.Sources
	}
	has := map[string]int{"text": tpl.Texts, "icon": tpl.Icons, "source": tpl.Sources, "decimals": tpl.Sources,
		"min": limits, "max": limits}
	var out []LSDisplaySetting
	for _, s := range LSPageSettings {
		if n, numbered := has[strings.TrimRight(s.Name, "1234")]; !numbered || int(s.Name[len(s.Name)-1]-'0') <= n {
			out = append(out, s)
		}
	}
	return out
}

// lsSetDisplay changes settings ("name=value") in b, all or none.
func lsSetDisplay(b []byte, list []LSDisplaySetting, changes []string) error {
	out := slices.Clone(b)
	for _, c := range changes {
		name, v, ok := strings.Cut(c, "=")
		i := slices.IndexFunc(list, func(s LSDisplaySetting) bool { return s.Name == name })
		if !ok || i < 0 {
			return fmt.Errorf("no display setting %q (want name=value)", c)
		}
		if err := list[i].set(out, strings.ToLower(v)); err != nil {
			return err
		}
	}
	copy(b, out)
	return nil
}

func checkLSPage(n int) error {
	if n < 1 || n > LSPages {
		return fmt.Errorf("page %d: the LEAKSHIELD has pages 1 to %d", n, LSPages)
	}
	return nil
}

// SetDisplay changes settings of the whole display ("name=value") and returns the config as
// written.
func (l *Leakshield) SetDisplay(changes []string) ([]byte, error) {
	return l.editConfig(func(cfg []byte) error { return lsSetDisplay(cfg, LSDisplaySettings, changes) })
}

// SetPage changes settings of page n (1-10) and returns the config as written.
func (l *Leakshield) SetPage(n int, changes []string) ([]byte, error) {
	if err := checkLSPage(n); err != nil {
		return nil, err
	}
	return l.editConfig(func(cfg []byte) error { return lsSetDisplay(LSPage(cfg, n), LSPageSettings, changes) })
}

// RestoreDisplay puts back only the display settings of saved, a whole config report.
func (l *Leakshield) RestoreDisplay(saved []byte) ([]byte, error) {
	if err := CheckLeakshieldConfig(saved); err != nil {
		return nil, err
	}
	return l.editConfig(func(cfg []byte) error {
		copyOwned(cfg, saved, lsDisplayOwned)
		return nil
	})
}

// The display's picture.
const (
	lsScreenReport = 0x05
	lsTextReport   = 0x08 // texts, logo and icons
	lsScreenLen    = 1028 // report ID, the page (from 0), the picture, 00 01
	LSScreenW      = 128
	LSScreenH      = 64

	// lsBigReport is the length aquasuite asks for with report 0x05 and writes with 0x08.
	lsBigReport = 3091
)

// lsShowPage is the command (output report 0x02) that turns the display to a page for a while.
// Nothing is saved.
func lsShowPage(n int, d time.Duration) []byte {
	b := []byte{0x02, 0, 0, 0, 0x04, 0, byte(n - 1), 0, 0, 0, 0}
	putBE16(b[7:], uint16(d/(100*time.Millisecond)))
	putBE16(b[9:], CRC16USB(b[1:9]))
	return b
}

// Screen is what the display shows now, and the page (1-10). With n not 0 it's turned to that
// page first, for 30 s as in aquasuite.
func (l *Leakshield) Screen(n int) (*image.Gray, int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if n != 0 {
		if err := checkLSPage(n); err != nil {
			return nil, 0, err
		}
		if _, err := l.dev.Write(lsShowPage(n, 30*time.Second)); err != nil {
			return nil, 0, fmt.Errorf("show page %d: %w", n, err)
		}
		time.Sleep(250 * time.Millisecond) // it's drawn by then in aquasuite's captures
	}
	buf := make([]byte, lsBigReport)
	buf[0] = lsScreenReport
	got, err := l.dev.GetFeatureReport(buf)
	if err != nil {
		return nil, 0, fmt.Errorf("get report 0x05: %w", err)
	}
	if got != lsScreenLen || buf[0] != lsScreenReport {
		return nil, 0, fmt.Errorf("get report 0x05: %d bytes, not %d", got, lsScreenLen)
	}
	return lsPicture(buf[2:]), int(buf[1]) + 1, nil
}

// lsPicture is the display's picture: eight rows of bytes, each a column of 8 pixels, the lowest
// bit on top.
func lsPicture(b []byte) *image.Gray {
	im := image.NewGray(image.Rect(0, 0, LSScreenW, LSScreenH))
	for y := range LSScreenH {
		for x := range LSScreenW {
			if b[y/8*LSScreenW+x]>>(y%8)&1 != 0 {
				im.SetGray(x, y, color.Gray{Y: 255})
			}
		}
	}
	return im
}

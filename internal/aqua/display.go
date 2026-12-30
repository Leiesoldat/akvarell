package aqua

// What the devices' display settings have in common.

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// The display's switches, in one byte on the LEAKSHIELD and the D5 Next. Invert only counts with
// automatic inversion off. That dispNoPageChange is the automatic page change isn't confirmed on
// hardware (see re/PROTOCOL.md).
const (
	dispRotate       = 0x01
	dispNoPageChange = 0x02
	dispInvert       = 0x04
	dispNoAutoInvert = 0x08

	dispNone = 0xff // no icon, text or source
)

// dispBrightness are the brightness levels; "off" is only for idle.
var dispBrightness = []string{"maximum", "medium", "low", "off"}

// DisplaySetting is a display setting, or one of a page's: how it's shown and set.
type DisplaySetting struct {
	Name, Values string

	get func(b []byte) string
	set func(b []byte, v string) error
}

// Get is the setting's value in b: the config report, or a page's record (LSPage).
func (s DisplaySetting) Get(b []byte) string { return s.get(b) }

func dispSwitch(name string, off int, bit byte, inverted bool) DisplaySetting {
	a := lsBit(name, "", off, bit, inverted)
	return DisplaySetting{Name: name, Values: a.Values, get: a.get, set: a.set}
}

// dispChoice is one of names in a byte (step times its place), 0xff being "none" if none is set.
func dispChoice(name, values string, off int, names []string, step int, none bool) DisplaySetting {
	return DisplaySetting{Name: name, Values: values,
		get: func(b []byte) string {
			switch v := int(b[off]); {
			case none && v == dispNone:
				return "none"
			case v%step == 0 && v/step < len(names):
				return names[v/step]
			default:
				return fmt.Sprintf("unknown (0x%02x)", v)
			}
		},
		set: func(b []byte, v string) error {
			if none && v == "none" {
				b[off] = dispNone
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

func dispNumber(name string, lo, hi int, get func(b []byte) int, set func(b []byte, n int)) DisplaySetting {
	return DisplaySetting{Name: name, Values: fmt.Sprintf("%d-%d", lo, hi),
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

// pageTime is the time per page, stored as u16 BE in 1/scale seconds.
func pageTime(off, scale, lo, hi int) DisplaySetting {
	return DisplaySetting{Name: "page-time", Values: fmt.Sprintf("%d-%d s", lo, hi),
		get: func(cfg []byte) string {
			return strconv.FormatFloat(float64(be16(cfg[off:]))/float64(scale), 'f', -1, 64) + " s"
		},
		set: func(cfg []byte, v string) error {
			n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(v, "s")), 64)
			if err != nil || !(n >= float64(lo) && n <= float64(hi)) {
				return fmt.Errorf("page-time: want %d to %d s, not %q", lo, hi, v)
			}
			putBE16(cfg[off:], uint16(math.Round(n*float64(scale))))
			return nil
		}}
}

// setDisplay changes settings ("name=value") in b, all or none.
func setDisplay(b []byte, list []DisplaySetting, changes []string) error {
	out := slices.Clone(b)
	for _, c := range changes {
		name, v, ok := strings.Cut(c, "=")
		i := slices.IndexFunc(list, func(s DisplaySetting) bool { return s.Name == name })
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

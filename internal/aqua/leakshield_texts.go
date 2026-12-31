package aqua

// The LEAKSHIELD's texts, logo and icons: feature report 0x08, always read and written whole
// (reading it confirmed on hardware 2026-12-30). See re/PROTOCOL.md.

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"slices"
	"time"
)

const (
	lsTextLen = 24 // a text's field, zero-padded
	// LSTextMax is the longest text: one byte is left for the end.
	LSTextMax = lsTextLen - 1
)

const (
	lsOffIcons = 1985
	// LSIconSize is an icon's width and height: 23 columns of 3 bytes, the lowest bit on top.
	LSIconSize = 23
	lsIconLen  = LSIconSize * 3
)

var lsTexts = configReport{lsTextReport, lsBigReport, lsBigReport - 2}

// Texts reads the report with the texts, logo and icons.
func (l *Leakshield) Texts() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.readTexts()
}

func (l *Leakshield) readTexts() ([]byte, error) {
	buf := lsTexts.newBuf()
	var n int
	var err error
	for try := range 5 { // it stalls for a moment after a write, as with readConfig
		buf[0] = lsTextReport
		if n, err = l.dev.GetFeatureReport(buf); err == nil {
			break
		}
		time.Sleep(time.Duration(100*(try+1)) * time.Millisecond)
	}
	if err != nil {
		return nil, fmt.Errorf("get report 0x08: %w", err)
	}
	if buf[0] != lsTextReport {
		return nil, fmt.Errorf("get report 0x08: got report 0x%02x", buf[0])
	}
	if err := lsTexts.check(buf, n, ""); err != nil {
		return nil, err
	}
	return buf, nil
}

func lsTextField(rep []byte, i int) []byte { return rep[1+i*lsTextLen : 1+(i+1)*lsTextLen] }

// LSText is text i (by LSTexts) in the report.
func LSText(rep []byte, i int) string {
	t, _, _ := bytes.Cut(lsTextField(rep, i), []byte{0})
	return string(t)
}

// LSIcon is icon i (by LSIcons) in the report.
func LSIcon(rep []byte, i int) *image.Gray {
	b := rep[lsOffIcons+i*lsIconLen:]
	im := image.NewGray(image.Rect(0, 0, LSIconSize, LSIconSize))
	for x := range LSIconSize {
		for y := range LSIconSize {
			if b[3*x+y/8]>>(y%8)&1 != 0 {
				im.SetGray(x, y, color.Gray{Y: 255})
			}
		}
	}
	return im
}

func lsPutText(rep []byte, i int, text string) error {
	if len(text) == 0 || len(text) > LSTextMax {
		return fmt.Errorf("a text has 1 to %d characters, not %d", LSTextMax, len(text))
	}
	for _, c := range []byte(text) {
		if c < ' ' || c > '~' {
			return fmt.Errorf("%q: only plain English letters, digits and signs are known to work", text)
		}
	}
	f := lsTextField(rep, i)
	clear(f)
	copy(f, text)
	return nil
}

// SetText changes the text called name in LSTexts, as shown on every page that uses it.
func (l *Leakshield) SetText(name, text string) error {
	i := slices.Index(LSTexts, name)
	if i < 0 {
		return fmt.Errorf("no text %q", name)
	}
	return l.editTexts(func(rep []byte) error { return lsPutText(rep, i, text) })
}

// restoreTexts puts back a whole report from Texts.
func (l *Leakshield) restoreTexts(saved []byte) error {
	if err := lsTexts.check(saved, len(saved), ""); err != nil {
		return err
	}
	return l.editTexts(func(rep []byte) error { copy(rep[1:], saved[1:]); return nil })
}

// editTexts writes nothing if edit leaves the report as it is.
func (l *Leakshield) editTexts(edit func(rep []byte) error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	rep, err := l.readTexts()
	if err != nil {
		return err
	}
	before := slices.Clone(rep)
	if err := edit(rep); err != nil {
		return err
	}
	if bytes.Equal(before, rep) {
		return nil
	}
	lsTexts.seal(rep)
	if _, err := l.dev.SendFeatureReport(rep); err != nil {
		return fmt.Errorf("set report 0x08: %w", err)
	}
	if _, err := l.dev.Write(saveReport); err != nil {
		return fmt.Errorf("save report 0x02 (output): %w", err)
	}
	return nil
}

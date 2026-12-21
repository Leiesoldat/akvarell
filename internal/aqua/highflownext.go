package aqua

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"

	ghid "github.com/sstallion/go-hid"
)

// High Flow Next: same config-report protocol as the D5 Next (report 0x03, CRC-16/USB over
// [1:len-2] big-endian in the last two bytes), but a different, larger layout: 682 bytes made
// of eight ~70-byte LED-group blocks. Each block carries a palette of color slots at a 4-byte
// stride, each slot being [hue uint16 BE][0xffff marker]. Setting every slot to one hue turns
// the whole indicator that color while leaving its onboard effect (the rotating flow
// indicator, whose speed tracks flow rate) running.
//
// Reverse-engineered live on hardware 2026-08-11 (no captures exist for this device — the
// OpenRGB #2111 set is D5 Next only), by forcing candidate hue-range values to 0 and observing
// the indicator turn red. Sensors (flow/temp/quality) were verified unaffected by the write.
const (
	hfnVID = 0x0c70
	hfnPID = 0xf012

	hfnReport = 0x03
	hfnLen    = 682
	hfnCRCOff = hfnLen - 2 // 680
)

// hfnBlocks are the LED-group block start offsets; hfnColorLo/Hi bound the palette window
// within each block.
var hfnBlocks = []int{98, 168, 238, 308, 378, 448, 518, 588}

const (
	hfnColorLo = 40
	hfnColorHi = 62
)

// HighFlowNext is an open connection to the flow meter's HID interface.
type HighFlowNext struct {
	dev hidDev
	// mu serializes read-modify-write cycles — see D5Next.mu (concurrent feature reports on
	// one hidapi handle EPIPE and wedge the device); also with other programs (devLock).
	mu devLock
}

// OpenHighFlowNext opens the High Flow Next (Enumerate+OpenPath — see OpenD5Next).
func OpenHighFlowNext() (*HighFlowNext, error) {
	if err := hidInit(); err != nil {
		return nil, fmt.Errorf("hid init: %w", err)
	}
	var path string
	err := ghid.Enumerate(hfnVID, hfnPID, func(info *ghid.DeviceInfo) error {
		if path == "" {
			path = info.Path
		}
		return nil
	})
	if err != nil {
		_ = hidExit()
		return nil, fmt.Errorf("enumerate %04x:%04x: %w", hfnVID, hfnPID, err)
	}
	if path == "" {
		_ = hidExit()
		return nil, fmt.Errorf("High Flow Next %04x:%04x not found", hfnVID, hfnPID)
	}
	dev, err := ghid.OpenPath(path)
	if err != nil {
		_ = hidExit()
		return nil, fmt.Errorf("open High Flow Next: %w", err)
	}
	r := newReopening("High Flow Next", pathDev{dev, path}, reopener(OpenHighFlowNext, func(f *HighFlowNext) hidDev { return f.dev }))
	return &HighFlowNext{dev: r, mu: devLock{label: "High Flow Next", path: r.Path}}, nil
}

// Close releases the device.
func (f *HighFlowNext) Close() error {
	if f.dev != nil {
		_ = f.dev.Close()
	}
	return hidExit()
}

// ReadConfig returns the live config report, gated on its CRC self-checking (which also
// confirms the layout matches before any write).
func (f *HighFlowNext) readConfig() ([]byte, error) {
	buf := make([]byte, hfnLen)
	buf[0] = hfnReport
	n, err := f.dev.GetFeatureReport(buf)
	if err != nil {
		return nil, fmt.Errorf("get report 0x03: %w", err)
	}
	if n != hfnLen {
		return nil, fmt.Errorf("unexpected config length %d (want %d)", n, hfnLen)
	}
	calc := CRC16USB(buf[1:hfnCRCOff])
	stored := uint16(buf[hfnCRCOff])<<8 | uint16(buf[hfnCRCOff+1])
	if calc != stored {
		return nil, fmt.Errorf("config CRC self-check failed (calc=%04x stored=%04x): refusing to write", calc, stored)
	}
	return buf, nil
}

// writeConfig recomputes the CRC, writes the config back and commits it (save report).
func (f *HighFlowNext) writeConfig(cfg []byte) error { return f.writeConfigSave(cfg, true) }

// writeConfigSave is writeConfig with the save report optional: without it the change applies
// live but isn't persisted (for the status loop's frequent recolors).
func (f *HighFlowNext) writeConfigSave(cfg []byte, save bool) error {
	if len(cfg) != hfnLen {
		return fmt.Errorf("bad config length %d", len(cfg))
	}
	c := CRC16USB(cfg[1:hfnCRCOff])
	cfg[hfnCRCOff] = byte(c >> 8)
	cfg[hfnCRCOff+1] = byte(c)
	if _, err := f.dev.SendFeatureReport(cfg); err != nil {
		return fmt.Errorf("set report 0x03: %w", err)
	}
	if !save {
		return nil
	}
	if _, err := f.dev.SendFeatureReport(saveReport); err != nil {
		return fmt.Errorf("save report 0x02: %w", err)
	}
	return nil
}

// colorEntries returns the offset of every color record in every block. A record is FOUR
// bytes — [hue uint16 BE][saturation][value] — laid out at a stride of 4 from hfnColorLo, so a
// block holds six of them. Together they cover both rendered layers (the base/background
// color and the effect/spinner palette), which is why all of them must be written: setting
// only some gives e.g. a white spinner on a red background.
//
// NOTE: an earlier version walked this window at stride 2 treating any small value as a hue,
// which silently wrote hues into the saturation/value bytes. The record stride is 4.
func colorEntries() []int {
	var out []int
	for _, s := range hfnBlocks {
		for off := hfnColorLo; off+3 < hfnColorHi+4; off += 4 {
			i := s + off
			if i+3 < hfnCRCOff {
				out = append(out, i)
			}
		}
	}
	return out
}

// SetColor writes one color into every color record — hue, saturation AND value — so both
// rendered layers match, and saves it. Saturation is what makes white possible (white is
// hue-less: sat 0); writing hue alone renders hue 0 as RED, not white. The device keeps running
// its own flow-indicator effect (speed tracks flow) in the chosen color.
func (f *HighFlowNext) SetColor(r, g, b byte) error { return f.setColor(r, g, b, true) }

// SetColorLive is SetColor without the save report (applies live, not persisted).
func (f *HighFlowNext) SetColorLive(r, g, b byte) error { return f.setColor(r, g, b, false) }

func (f *HighFlowNext) setColor(r, g, b byte, save bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	cfg, err := f.readConfig()
	if err != nil {
		return err
	}
	pattern := hfnColorPattern(cfg, HFNPatternPath())
	if err := hfnApplyColor(cfg, r, g, b, pattern); err != nil {
		return err
	}
	return f.writeConfigSave(cfg, save)
}

// HFNPatternPath is where the High Flow Next's spinner pattern is kept (see
// hfnColorPattern), shared by the plugin and the CLI, next to the Farbwerk's state.
func HFNPatternPath() string {
	return filepath.Join(filepath.Dir(FarbwerkStatePath()), "highflownext-pattern.json")
}

// hfnColorPattern returns the spinner's brightness pattern: each color record's brightness as
// a fraction of the brightest. It's kept outside the device (issue #14): a dark color rounds
// the dim records to 0 on the device, and black zeroes them all, so a pattern read back
// afterwards would have lost the contrast for good (and the save report stores that on the
// High Flow Next). So it's read from the device once, while its records still have
// contrast, saved at path, and used for every color from then on. With no saved pattern and
// no contrast on the device (every record alike), every record gets the full color.
func hfnColorPattern(cfg []byte, path string) []float64 {
	n := len(colorEntries())
	if b, err := os.ReadFile(path); err == nil {
		var p []float64
		if json.Unmarshal(b, &p) == nil && len(p) == n {
			return p
		}
		log.Printf("High Flow Next: spinner pattern %s doesn't match this device; reading it again", path)
	}
	p, ok := hfnPatternOf(cfg)
	if !ok {
		flat := make([]float64, n)
		for i := range flat {
			flat[i] = 1
		}
		log.Printf("High Flow Next: its color records have no brightness contrast to keep (the spinner may need restoring in aquasuite)")
		return flat
	}
	if b, err := json.Marshal(p); err == nil {
		if err := saveFile(path, b); err != nil {
			log.Printf("High Flow Next: couldn't save the spinner pattern to %s: %v", path, err)
		}
	}
	return p
}

// hfnPatternOf reads the brightness pattern from cfg's color records; ok is false when they
// have no contrast (all equal, or all 0).
func hfnPatternOf(cfg []byte) ([]float64, bool) {
	entries := colorEntries()
	var peak, low byte = 0, 255
	for _, i := range entries {
		peak = max(peak, cfg[i+3])
		low = min(low, cfg[i+3])
	}
	if peak == 0 || peak == low {
		return nil, false
	}
	p := make([]float64, len(entries))
	for k, i := range entries {
		p[k] = float64(cfg[i+3]) / float64(peak)
	}
	return p, true
}

// hfnApplyColor writes an RGB color into every color record of cfg.
//
// The spinner is rendered by brightness CONTRAST between records (dim background entries vs
// bright highlight entries), so the records keep their brightness ratios: record k gets the
// color's value times pattern[k] (its brightness relative to the brightest, see
// hfnColorPattern). The pattern is kept outside the device, so dark colors and black don't
// wear it away.
func hfnApplyColor(cfg []byte, r, g, b byte, pattern []float64) error {
	h, s, v := rgbToHSV(r, g, b)
	hue := uint16(math.Round(h/360*hueFull)) % hueFull
	sat := byte(math.Round(s * 255))
	entries := colorEntries()
	if len(entries) == 0 {
		return fmt.Errorf("no color records found (unexpected layout)")
	}
	if len(pattern) != len(entries) {
		return fmt.Errorf("spinner pattern has %d records, the device %d", len(pattern), len(entries))
	}
	for k, i := range entries {
		cfg[i] = byte(hue >> 8)
		cfg[i+1] = byte(hue)
		cfg[i+2] = sat
		cfg[i+3] = byte(math.Round(255 * v * math.Min(math.Max(pattern[k], 0), 1)))
	}
	return nil
}

// Records returns the current color records as (hue, sat, val) triples, for dump/status.
func (f *HighFlowNext) Records() ([][3]int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cfg, err := f.readConfig()
	if err != nil {
		return nil, err
	}
	var out [][3]int
	for _, i := range colorEntries() {
		out = append(out, [3]int{int(uint16(cfg[i])<<8 | uint16(cfg[i+1])), int(cfg[i+2]), int(cfg[i+3])})
	}
	return out, nil
}

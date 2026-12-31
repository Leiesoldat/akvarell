package aqua

// The D5 Next's display in its config report. Decoded 2026-12-30 from aquasuite captures changing
// one setting at a time; see re/PROTOCOL.md. The pump and fan settings are in the same report, from
// byte 65 on, so everything here stays below that (tested).

import (
	"fmt"
	"slices"
	"strconv"
)

const (
	d5OffTempUnit   = 6  // 0 °C, 1 °F
	d5OffFlowUnit   = 7  // 0 liters, 4 UK gallons, 2 US gallons
	d5OffPageTime   = 8  // u16 BE, s
	d5OffPages      = 10 // u32 BE, a bit per page shown
	d5OffDispBright = 18
	d5OffDispIdle   = 19
	d5OffDispFlags  = 24 // disp* bits
	d5OffCharts     = 26 // four records, 4 bytes apart: source, u16 BE interval in 1/10 s
	d5Charts        = 4
	d5ChartLen      = 4

	// Going by aquasuite's order only. 0x02 isn't the automatic page change (tested on hardware
	// 2026-12-30), so it's the touch interface, the only switch left.
	d5DispTouch  = 0x02
	d5DispNoKeys = 0x10
	d5DispFlags  = dispRotate | d5DispTouch | dispInvert | dispNoAutoInvert | d5DispNoKeys
)

// d5DisplayOwned are the display settings' parts of the config report.
var d5DisplayOwned = []span{
	{at: d5OffTempUnit, n: d5OffPages + 4 - d5OffTempUnit},
	{at: d5OffDispBright, n: 2},
	{at: d5OffDispFlags, n: 1, mask: d5DispFlags},
	{at: d5OffCharts, n: d5Charts*d5ChartLen - 1},
}

// d5Pages are the D5 Next's pages and their bits, in aquasuite's order.
var d5Pages = []struct {
	name string
	bit  int
}{
	{"info", 0}, {"pump-speed-flow", 1}, {"pump-power", 2}, {"pump-speed-water-temp", 3}, {"fan-power-speed", 4},
	{"fan-voltage-power", 5}, {"fan-speed-water-temp", 6}, {"pump-fan-speed", 7}, {"pump-fan-power", 8},
	{"pump-fan-output", 9}, {"water-temp-flow", 10}, {"chart1", 11}, {"chart2", 12}, {"chart3", 13}, {"chart4", 14},
	{"fan-summary", 30}, {"pump-summary", 31},
}

// D5ChartSources are what a chart can show, by the number stored.
var D5ChartSources = []string{"water-temp", "flow", "fan-output", "fan-voltage", "fan-current", "fan-power",
	"fan-speed", "fan-controller", "pump-output", "pump-voltage", "pump-current", "pump-power", "pump-speed",
	"pump-controller", "voltage-12v", "voltage-5v"}

// d5Intervals are the times between a chart's points. aquasuite stores 1 for its 0.5 s.
var d5Intervals = []struct {
	name string
	v    uint16
}{{"0.5s", 1}, {"1s", 10}, {"5s", 50}, {"10s", 100}, {"30s", 300}, {"1min", 600}, {"5min", 3000}, {"10min", 6000}}

// D5DisplaySettings are the display's settings, in aquasuite's order. The last ones, page-*, say
// which pages are shown.
var D5DisplaySettings = d5DisplaySettings()

func d5DisplaySettings() []DisplaySetting {
	out := []DisplaySetting{
		dispChoice("brightness", "maximum|medium|low", d5OffDispBright, dispBrightness[:3], 1, false),
		dispChoice("idle-brightness", "maximum|medium|low|off", d5OffDispIdle, dispBrightness, 1, false),
		pageTime(d5OffPageTime, 1, 3, 300),
		dispSwitch("rotate", d5OffDispFlags, dispRotate, false),
		dispSwitch("auto-invert", d5OffDispFlags, dispNoAutoInvert, true),
		dispSwitch("invert", d5OffDispFlags, dispInvert, false),
		dispSwitch("keys", d5OffDispFlags, d5DispNoKeys, true),
		dispSwitch("touch", d5OffDispFlags, d5DispTouch, false),
		dispChoice("temperature-unit", "c|f", d5OffTempUnit, []string{"c", "f"}, 1, false),
		// UK is 4 and US 2, going by the order in aquasuite's list.
		dispChoice("flow-unit", "liters|gallons-us|gallons-uk", d5OffFlowUnit, []string{"liters", "gallons-us", "gallons-uk"}, 2, false),
	}
	for i := range d5Charts {
		at, name := d5OffCharts+i*d5ChartLen, "chart"+strconv.Itoa(i+1)
		out = append(out, dispChoice(name+"-source", "<source>", at, D5ChartSources, 1, false),
			DisplaySetting{Name: name + "-interval", Values: "0.5s|1s|5s|10s|30s|1min|5min|10min",
				get: func(cfg []byte) string {
					v := be16(cfg[at+1:])
					for _, iv := range d5Intervals {
						if iv.v == v {
							return iv.name
						}
					}
					return fmt.Sprintf("unknown (%d)", v)
				},
				set: func(cfg []byte, v string) error {
					for _, iv := range d5Intervals {
						if iv.name == v {
							putBE16(cfg[at+1:], iv.v)
							return nil
						}
					}
					return fmt.Errorf("%s-interval: %q isn't one of 0.5s, 1s, 5s, 10s, 30s, 1min, 5min, 10min", name, v)
				}})
	}
	for _, p := range d5Pages {
		out = append(out, dispSwitch("page-"+p.name, d5OffPages+3-p.bit/8, 1<<(p.bit%8), false))
	}
	return out
}

// Config reads the config report.
func (d *D5Next) Config() ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.readConfig()
}

// SetDisplay changes display settings ("name=value") and returns the config as written.
func (d *D5Next) SetDisplay(changes []string) ([]byte, error) {
	return d.editDisplay(func(cfg []byte) error { return setDisplay(cfg, D5DisplaySettings, changes) })
}

// RestoreDisplay puts back only the display settings of saved, a whole config report.
func (d *D5Next) RestoreDisplay(saved []byte) ([]byte, error) {
	if err := CheckD5NextConfig(saved); err != nil {
		return nil, err
	}
	return d.editDisplay(func(cfg []byte) error {
		copyOwned(cfg, saved, d5DisplayOwned)
		return nil
	})
}

func (d *D5Next) editDisplay(edit func(cfg []byte) error) ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	cfg, err := d.readConfig()
	if err != nil {
		return nil, err
	}
	before := slices.Clone(cfg)
	if err := edit(cfg); err != nil {
		return nil, err
	}
	if slices.Equal(before, cfg) {
		return cfg, nil
	}
	return cfg, d.writeConfig(cfg)
}

// CheckD5NextConfig checks the length and CRC of a saved config report.
func CheckD5NextConfig(cfg []byte) error { return d5Config.check(cfg, len(cfg), "") }

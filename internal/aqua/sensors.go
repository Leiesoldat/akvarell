package aqua

import "strconv"

// sensorReads is every reading the plugin offers by name, in one place: the Blend modes
// (BlendSources) and the on-device data sources (D5NextSources, LeakshieldSources) take their
// live readings from here, so a sensor is read the same way wherever it's shown. Water
// temperature, flow, pump and fan come from the D5 Next's kernel driver (the LEAKSHIELD's
// driver doesn't expose pump speed, so the LEAKSHIELD's Pump Speed shows the D5 Next's);
// pressure from the LEAKSHIELD's.
var sensorReads = func() map[string]func() float64 {
	m := map[string]func() float64{
		"cputemp":   CPUTemp,
		"gputemp":   GPUTemp,
		"water":     func() float64 { return hwmonLabeled("d5next", "temp", "coolant", 1000) },
		"flow":      func() float64 { return hwmonLabeled("d5next", "fan", "flow", 10) },
		"pumpspeed": func() float64 { return hwmonLabeled("d5next", "fan", "pump", 1) },
		"pumpduty":  func() float64 { return hwmonPercent("d5next", "pwm1") },
		"fanspeed":  func() float64 { return hwmonLabeled("d5next", "fan", "fan", 1) },
		"fanduty":   func() float64 { return hwmonPercent("d5next", "pwm2") },
		// What its pages and the charts show (D5Electrical): the driver has microwatts, mV and mA.
		"pumpwatts": func() float64 { return hwmonLabeled("d5next", "power", "pump", 1e6) },
		"fanwatts":  func() float64 { return hwmonLabeled("d5next", "power", "fan", 1e6) },
		"fanvolts":  func() float64 { return hwmonLabeled("d5next", "in", "fan", 1000) },
		"pumpamps":  func() float64 { return hwmonLabeled("d5next", "curr", "pump", 1) },
		"fanamps":   func() float64 { return hwmonLabeled("d5next", "curr", "fan", 1) },
		// The LEAKSHIELD driver reports pressure in thousandths of a mbar (raw 9500 = 9.5
		// mbar, checked against the user's loop).
		"pressure": func() float64 { return hwmonLabeled("leakshield", "", "pressure", 1000) },
	}
	// The D5 Next's software sensors 1-8 as the plugin fed them, read back through the kernel
	// driver's "Virtual sensor N".
	for i := 1; i <= D5SoftSensors; i++ {
		n := strconv.Itoa(i)
		m["soft"+n] = func() float64 { return hwmonLabeled("d5next", "temp", "virtual sensor "+n, 1000) }
	}
	return m
}()

// sensorRead is the reading called name (see sensorReads); it panics on an unknown name, which
// only a typo in the tables below can cause (caught by the tests).
func sensorRead(name string) func() float64 {
	r, ok := sensorReads[name]
	if !ok {
		panic("aqua: no sensor reading " + name)
	}
	return r
}

// Reading is a reading that's only shown, not a source for the lighting.
type Reading struct {
	Name, Label, Unit string
	Read              func() float64
}

// D5Electrical are the readings on the D5 Next's pages that no lighting follows.
var D5Electrical = []Reading{
	{"pumpwatts", "Pump power", "W", sensorRead("pumpwatts")},
	{"pumpamps", "Pump current", "mA", sensorRead("pumpamps")},
	{"fanwatts", "Fan power", "W", sensorRead("fanwatts")},
	{"fanvolts", "Fan voltage", "V", sensorRead("fanvolts")},
	{"fanamps", "Fan current", "mA", sensorRead("fanamps")},
}

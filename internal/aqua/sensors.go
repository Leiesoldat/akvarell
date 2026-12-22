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

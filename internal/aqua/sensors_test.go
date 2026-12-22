package aqua

import "testing"

// Every Blend source and on-device data source has a reading, taken from the one sensor table
// under its own name.
func TestSensorTable(t *testing.T) {
	names := map[string]bool{}
	for _, s := range BlendSources {
		if s.Read == nil {
			t.Errorf("Blend source %s has no reading", s.Name)
		}
		names[s.Name] = true
	}
	for _, srcs := range [][]DataSource{D5NextSources, LeakshieldSources} {
		for _, s := range srcs {
			if s.Read == nil {
				t.Errorf("data source %s has no reading", s.Name)
			}
			names[s.Name] = true
		}
	}
	for name := range names {
		if _, ok := sensorReads[name]; !ok {
			t.Errorf("source %s isn't in sensorReads", name)
		}
	}
	defer func() {
		if recover() == nil {
			t.Error("an unknown sensor name didn't panic")
		}
	}()
	sensorRead("nosuch")
}

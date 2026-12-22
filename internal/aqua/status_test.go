package aqua

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fakeCard creates /sys/class/drm/cardN/device with the given driver, load and VRAM.
func fakeCard(t *testing.T, root, card, driver, busy, vram string) {
	t.Helper()
	dev := filepath.Join(root, card, "device")
	drv := filepath.Join(root, "drivers", driver)
	for _, d := range []string{dev, drv} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(drv, filepath.Join(dev, "driver")); err != nil {
		t.Fatal(err)
	}
	write := func(name, v string) {
		if v != "" {
			if err := os.WriteFile(filepath.Join(dev, name), []byte(v+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	write("gpu_busy_percent", busy)
	write("mem_info_vram_total", vram)
}

func withDRM(t *testing.T) string {
	root := t.TempDir()
	old := drmRoot
	drmRoot = root
	t.Cleanup(func() { drmRoot = old })
	return root
}

// The discrete card (most VRAM) is used, not an integrated one the desktop keeps busy.
func TestAMDGPUBusyPrefersDiscrete(t *testing.T) {
	root := withDRM(t)
	fakeCard(t, root, "card0", "amdgpu", "90", "536870912")   // iGPU, 512 MiB
	fakeCard(t, root, "card1", "amdgpu", "35", "17163091968") // dGPU, 16 GiB
	fakeCard(t, root, "card2", "i915", "99", "")              // not amdgpu
	if got := amdGPUBusy(); got != 35 {
		t.Fatalf("busy = %d, want 35 (the discrete card)", got)
	}
}

// A value that isn't a percentage is ignored, not converted.
func TestAMDGPUBusyRejectsBadValue(t *testing.T) {
	root := withDRM(t)
	fakeCard(t, root, "card0", "amdgpu", "9999999999999", "17163091968")
	if got := amdGPUBusy(); got != -1 {
		t.Fatalf("busy = %d for an out-of-range value, want -1", got)
	}
}

func TestAMDGPUBusyNone(t *testing.T) {
	root := withDRM(t)
	fakeCard(t, root, "card0", "nouveau", "50", "")
	if got := amdGPUBusy(); got != -1 {
		t.Fatalf("busy = %d without an amdgpu card, want -1", got)
	}
}

// The load modes' threshold and smoothing come from the settings, else the defaults.
func TestLoadTuning(t *testing.T) {
	defer SetLoadTuning(nil)
	sys := LoadModes["sysload"]
	th, a := sys.Tuned(3 * time.Second)
	if th != 50 || a < 0.29 || a > 0.32 {
		t.Errorf("defaults: %g %%, weight %.3f (want 50 %%, about 0.3 for 3 s samples)", th, a)
	}
	zero, long := 0.0, 60.0
	SetLoadTuning(map[string]LoadTuning{"sysload": {Threshold: 75}, "status": {Smoothing: &zero}})
	if th, a = sys.Tuned(3 * time.Second); th != 75 || a < 0.29 || a > 0.32 {
		t.Errorf("threshold only: %g %%, weight %.3f (smoothing should stay the default)", th, a)
	}
	if th, a = LoadModes["status"].Tuned(time.Second); th != 20 || a != 1 {
		t.Errorf("no smoothing: %g %%, weight %g (want 20 %%, 1)", th, a)
	}
	SetLoadTuning(map[string]LoadTuning{"sysload": {Smoothing: &long}})
	if _, a = sys.Tuned(time.Second); a > 0.02 {
		t.Errorf("60 s smoothing: weight %.3f per 1 s sample, want small", a)
	}
	if CheckLoadTuning(map[string]LoadTuning{"sysload": {Threshold: 150}}) == nil {
		t.Error("150 % accepted")
	}
	if CheckLoadTuning(map[string]LoadTuning{"nosuch": {}}) == nil {
		t.Error("an unknown mode accepted")
	}
}

package aqua

import (
	"os"
	"path/filepath"
	"testing"
)

// hfnTestConfig is a config whose color records have the spinner's brightness contrast:
// alternating bright (200) and dim (50) records.
func hfnTestConfig() []byte {
	cfg := make([]byte, hfnLen)
	for k, i := range colorEntries() {
		if k%2 == 0 {
			cfg[i+3] = 200
		} else {
			cfg[i+3] = 50
		}
	}
	return cfg
}

func hfnVals(cfg []byte) []byte {
	var out []byte
	for _, i := range colorEntries() {
		out = append(out, cfg[i+3])
	}
	return out
}

// hfnTestPattern is hfnTestConfig's spinner pattern.
func hfnTestPattern(t *testing.T) []float64 {
	t.Helper()
	p, ok := hfnPatternOf(hfnTestConfig())
	if !ok {
		t.Fatal("test config has no contrast")
	}
	return p
}

// Repeated writes must not compound: a dim color followed by white is full brightness again,
// with the records' contrast intact.
func TestHFNColorDoesNotCompound(t *testing.T) {
	cfg := hfnTestConfig()
	p := hfnTestPattern(t)
	for _, c := range [][3]byte{{128, 0, 0}, {64, 64, 0}, {255, 255, 255}} {
		if err := hfnApplyColor(cfg, c[0], c[1], c[2], p); err != nil {
			t.Fatal(err)
		}
	}
	for k, v := range hfnVals(cfg) {
		want := byte(255)
		if k%2 == 1 {
			want = 64 // 50/200 of 255, rounded
		}
		if v != want {
			t.Fatalf("record %d value %d, want %d", k, v, want)
		}
	}
}

// A half-brightness color puts the brightest record at half and keeps the others' ratio.
func TestHFNColorKeepsContrast(t *testing.T) {
	cfg := hfnTestConfig()
	if err := hfnApplyColor(cfg, 0, 0, 128, hfnTestPattern(t)); err != nil {
		t.Fatal(err)
	}
	v := hfnVals(cfg)
	if v[0] != 128 || v[1] != 32 {
		t.Fatalf("values %d/%d, want 128/32", v[0], v[1])
	}
}

// Issue #14: a dark color (which rounds the dim records to 0 on the device) or black, then
// white, must bring back the original contrast: the pattern is saved outside the device the
// first time and used from then on, not read back from the darkened records.
func TestHFNDarkColorKeepsPattern(t *testing.T) {
	path := filepath.Join(t.TempDir(), "highflownext-pattern.json")
	for _, dark := range [][3]byte{{0x10, 0x10, 0x10}, {0, 0, 0}} {
		_ = os.Remove(path)
		cfg := hfnTestConfig()
		for _, c := range [][3]byte{dark, {0xff, 0xff, 0xff}} {
			if err := hfnApplyColor(cfg, c[0], c[1], c[2], hfnColorPattern(cfg, path)); err != nil {
				t.Fatal(err)
			}
		}
		for k, v := range hfnVals(cfg) {
			want := byte(255)
			if k%2 == 1 {
				want = 64
			}
			if v != want {
				t.Fatalf("after %v then white: record %d value %d, want %d", dark, k, v, want)
			}
		}
	}
}

// With no saved pattern and no contrast on the device, every record gets the full color.
func TestHFNNoContrastIsFlat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "highflownext-pattern.json")
	cfg := hfnTestConfig()
	_ = hfnApplyColor(cfg, 0, 0, 0, hfnTestPattern(t)) // a device already darkened (1.0)
	if err := hfnApplyColor(cfg, 0, 255, 0, hfnColorPattern(cfg, path)); err != nil {
		t.Fatal(err)
	}
	for k, v := range hfnVals(cfg) {
		if v != 255 {
			t.Fatalf("record %d value %d after black then green, want 255", k, v)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("saved a pattern with no contrast")
	}
}

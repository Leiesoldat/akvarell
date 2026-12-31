package aqua

import (
	"bytes"
	"encoding/hex"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// Every write aquasuite made, read as settings and made again on the write before it, gives the
// same bytes; the steps read as they were made.
func TestD5DisplayWrites(t *testing.T) {
	raw, err := os.ReadFile("testdata/d5_display.txt")
	if err != nil {
		t.Fatal(err)
	}
	var prev []byte
	var steps []string
	n, last := 0, ""
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		k, h, _ := strings.Cut(line, " ")
		b, err := hex.DecodeString(h)
		if err != nil || len(b) != 41 {
			t.Fatalf("bad line %q", line)
		}
		cfg := make([]byte, d5nLen)
		copy(cfg, b)
		n++
		if n == 1 {
			// As in aquasuite's screenshots of the same day.
			for name, want := range map[string]string{"page-time": "10 s", "temperature-unit": "c", "flow-unit": "liters",
				"chart1-source": "water-temp", "chart2-source": "flow", "chart3-source": "fan-speed", "chart4-source": "pump-speed",
				"chart1-interval": "1s", "chart2-interval": "1s", "chart3-interval": "1s", "chart4-interval": "1s"} {
				for _, s := range D5DisplaySettings {
					if s.Name == name && s.Get(cfg) != want {
						t.Errorf("%s is %s, want %s", name, s.Get(cfg), want)
					}
				}
			}
		}
		if k == last {
			ch := lsDisplayChanges(prev, cfg, D5DisplaySettings)
			steps = append(steps, strings.Join(ch, " "))
			got := slices.Clone(prev)
			if err := setDisplay(got, D5DisplaySettings, ch); err != nil || !bytes.Equal(got, cfg) {
				t.Errorf("write %d: %v: %v", n, ch, err)
			}
		}
		prev, last = cfg, k
	}
	if n != 80 {
		t.Errorf("%d writes", n)
	}
	for i, want := range map[int]string{0: "brightness=maximum", 7: "page-time=off", 11: "rotate=on", 13: "auto-invert=off",
		14: "invert=on", 21: "temperature-unit=f", 23: "flow-unit=gallons-uk", 24: "flow-unit=gallons-us",
		26: "page-info=off", 41: "page-fan-summary=off", 42: "page-pump-summary=off",
		46: "chart1-source=fan-output", 61: "chart1-interval=0.5s", 67: "chart1-interval=10min",
		69: "page-time=29 s", 70: "keys=off", 71: "keys=on", 72: "touch=on", 73: "touch=off",
		74: "flow-unit=gallons-us", 75: "flow-unit=liters"} {
		if steps[i] != want {
			t.Errorf("step %d: %q, want %q", i, steps[i], want)
		}
	}
}

// The display's settings stay clear of the pump's and the fan's, and a refused write keeps a pump
// setting another program made meanwhile.
func TestD5DisplayLeavesThePump(t *testing.T) {
	for _, s := range d5DisplayOwned {
		if s.at+s.n > 65 {
			t.Errorf("%+v reaches into the fan and pump settings", s)
		}
	}
	old := d5RetryDelay
	d5RetryDelay = time.Millisecond
	t.Cleanup(func() { d5RetryDelay = old })
	f := &fakeD5{cfg: fakeD5Config(), refuse: 1}
	f.other = func(cfg []byte) { cfg[0x97] = 0x99; d5Config.seal(cfg) }
	was := slices.Clone(f.cfg)
	d := &D5Next{dev: f}
	if _, err := d.SetDisplay([]string{"brightness=low", "chart4-source=flow", "page-chart4=off"}); err != nil {
		t.Fatal(err)
	}
	was[0x97] = 0x99
	for i := 1; i < offCRC; i++ {
		if f.cfg[i] != was[i] && i != d5OffDispBright && i != d5OffCharts+12 && i != d5OffPages+2 {
			t.Errorf("byte %d: %02x, was %02x", i, f.cfg[i], was[i])
		}
	}
	if f.cfg[d5OffDispBright] != 2 || f.cfg[0x97] != 0x99 {
		t.Errorf("brightness %d, pump byte %02x", f.cfg[d5OffDispBright], f.cfg[0x97])
	}
	saved := slices.Clone(was)
	for i := 1; i < offCRC; i++ {
		saved[i] ^= 0x01
	}
	d5Config.seal(saved)
	now := slices.Clone(f.cfg)
	if _, err := d.RestoreDisplay(saved); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(f.cfg[41:offCRC], now[41:offCRC]) || f.cfg[d5OffDispBright] != saved[d5OffDispBright] {
		t.Error("the restore changed more or less than the display")
	}
}

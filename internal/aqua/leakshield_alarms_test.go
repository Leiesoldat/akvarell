package aqua

import (
	"bytes"
	"encoding/hex"
	"errors"
	"log"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

type lsAlarmWrite struct {
	capture string
	cfg     []byte
}

// loadLSAlarmWrites reads the captured writes into whole reports (zero outside the alarms).
func loadLSAlarmWrites(t *testing.T) []lsAlarmWrite {
	t.Helper()
	raw, err := os.ReadFile("testdata/leakshield_alarms.txt")
	if err != nil {
		t.Fatal(err)
	}
	var out []lsAlarmWrite
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		a, err1 := hex.DecodeString(f[1])
		b, err2 := hex.DecodeString(f[2])
		if len(f) != 3 || err1 != nil || err2 != nil {
			t.Fatalf("bad line %q", line)
		}
		cfg := make([]byte, lsLen)
		copy(cfg[533:], a)
		copy(cfg[715:], b)
		out = append(out, lsAlarmWrite{f[0], cfg})
	}
	return out
}

// Each captured change, made with the setting's name on the write before it, gives aquasuite's
// write byte for byte.
func TestLeakshieldAlarmWrites(t *testing.T) {
	steps := map[string][]string{
		"1": {"leak-rate=149", "leak-pump-time=240", "leak-pump-time=200", "leak-pump-time=99", "leak-pump-time=100",
			"leak-pump-time=240", "leak-pump-time=99", "leak-buzzer=on", "leak-buzzer=off",
			"leak-action=power-short", "leak-action=power-long", "leak-action=shortcut:win+l", "leak-action=none", "leak=off", "leak=on"},
		"2": {"alarm1-action=power-long", "alarm1-action=shortcut:win+d", "alarm1-action=none",
			"alarm2-action=power-short", "alarm2-action=power-long", "alarm2-action=shortcut:win+d", "alarm2-action=none"},
		"3": {"fill-warning=off", "fill-alarm=on", "fill-alarm=off", "fill-warning=on",
			"fill-warning-action=power-short", "fill-warning-action=power-long", "", "fill-warning-buzzer=on", "fill-warning-buzzer=off",
			"fill-warning-level=95", "fill-warning-level=29.9", "fill-warning=off", "fill-alarm=on",
			"fill-alarm-action=power-short", "fill-alarm-action=power-long", "fill-alarm-action=shortcut:win+e",
			"fill-alarm-buzzer=on", "fill-alarm-buzzer=off", "fill-alarm-level=20.1", "fill-alarm-level=95", "fill-alarm-level=20.48", "fill-alarm=off"},
		"4": {"standby-actions=off", "", "", "", "", "", ""}, // the rest are standby settings that aren't alarms
		"6": {"standby-actions=off", "buzzer=on", "buzzer-until-confirmed=on", "buzzer-until-confirmed=off", "buzzer=off"},
		"7": {"system-action=none"},
	}
	ws := loadLSAlarmWrites(t)
	seen := map[string]int{}
	for i, w := range ws {
		n := seen[w.capture]
		seen[w.capture]++
		if n == 0 {
			continue // a capture's first write has nothing before it
		}
		if n > len(steps[w.capture]) {
			t.Fatalf("capture %s: more writes than steps", w.capture)
		}
		step := steps[w.capture][n-1]
		if step == "" {
			continue
		}
		cfg := bytes.Clone(ws[i-1].cfg)
		if err := lsSetAlarms(cfg, []string{step}); err != nil {
			t.Errorf("capture %s, write %d: %v", w.capture, n, err)
			continue
		}
		if !bytes.Equal(cfg, w.cfg) {
			t.Errorf("capture %s, write %d, %s:\n got %x %x\nwant %x %x", w.capture, n, step, cfg[533:571], cfg[715], w.cfg[533:571], w.cfg[715])
		}
	}
	for c, s := range steps {
		if seen[c] != len(s)+1 {
			t.Errorf("capture %s: %d writes for %d steps", c, seen[c], len(s))
		}
	}
}

// Every setting reads back as it was set, and only its own bytes change.
func TestLeakshieldAlarmSettings(t *testing.T) {
	ws := loadLSAlarmWrites(t)
	base := ws[len(ws)-1].cfg
	want := map[string]string{"leak": "on", "leak-rate": "149 ml/h", "leak-pump-time": "99 s", "leak-action": "none",
		"alarm1-action": "none", "fill-warning": "off", "fill-warning-level": "30 %", "fill-alarm-level": "20 %",
		"standby-actions": "off", "buzzer": "off", "system-action": "none"}
	for _, a := range LSAlarmSettings {
		if w, ok := want[a.Name]; ok && a.Get(base) != w {
			t.Errorf("%s: %q, want %q", a.Name, a.Get(base), w)
		}
		vs := []string{a.Get(base)}
		switch {
		case a.Values == "on|off":
			vs = []string{"on", "off"}
		case strings.HasSuffix(a.Name, "-action"):
			vs = []string{"none", "power-short", "power-long", "shortcut:win+alt+shift+ctrl+f12", "shortcut:0"}
		}
		for _, v := range vs {
			cfg := bytes.Clone(base)
			if err := lsSetAlarms(cfg, []string{a.Name + "=" + v}); err != nil {
				t.Errorf("%s=%s: %v", a.Name, v, err)
			} else if a.Get(cfg) != v {
				t.Errorf("%s=%s reads back as %s", a.Name, v, a.Get(cfg))
			}
			owned := bytes.Clone(base)
			copyOwned(owned, cfg, lsAlarmOwned)
			if !bytes.Equal(owned, cfg) {
				t.Errorf("%s changed bytes a backup wouldn't restore", a.Name)
			}
		}
	}
	for _, bad := range []string{"leak-rate=0", "leak-rate=301", "leak-rate=NaN", "leak-pump-time=241", "fill-alarm-level=96", "leak=maybe",
		"alarm1-action=explode", "alarm1-action=shortcut", "alarm1-action=none:x", "alarm1-action=shortcut:win+sleep",
		"nothing=1", "leak"} {
		cfg := bytes.Clone(base)
		if err := lsSetAlarms(cfg, []string{"leak=off", bad}); err == nil {
			t.Errorf("%s accepted", bad)
		}
		if !bytes.Equal(cfg, base) {
			t.Errorf("%s: refused, but something changed", bad)
		}
	}
}

func lsStatusReportWith(active byte) []byte {
	b := make([]byte, lsStatusLen)
	b[0], b[71], b[72], b[768], b[772] = 1, 0x08, 0x56, active, active
	return b
}

func TestLeakshieldStatus(t *testing.T) {
	for active, want := range map[byte]string{0: "", 1: "Fill level warning", 2: "Fill level alarm",
		3: "Fill level warning, Fill level alarm", 0x20: "another alarm (0x20)"} {
		s, ok := parseLSStatus(lsStatusReportWith(active))
		if !ok || strings.Join(s.Active(), ", ") != want || s.FillPct != 21.34 {
			t.Errorf("0x%02x: %v %v, fill %v", active, ok, s.Active(), s.FillPct)
		}
	}
	if _, ok := parseLSStatus(make([]byte, 100)); ok {
		t.Error("a short report was accepted")
	}
}

type fakeLSStatus struct {
	reports []LSStatus
	stop    chan struct{}
	last    bool
}

func (f *fakeLSStatus) Close() error { return nil }
func (f *fakeLSStatus) next() (LSStatus, error) {
	if len(f.reports) == 0 {
		if f.last {
			close(f.stop)
		}
		return LSStatus{}, errors.New("gone")
	}
	s := f.reports[0]
	f.reports = f.reports[1:]
	return s, nil
}

// An alarm is logged once when it starts and once when it ends, also across a reopened device.
func TestWatchLSAlarms(t *testing.T) {
	var out bytes.Buffer
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	stop := make(chan struct{})
	n := 0
	watchLSAlarms(stop, func() (lsStatusSource, error) {
		n++
		if n == 1 {
			return &fakeLSStatus{reports: []LSStatus{{}, {active: 1}, {active: 1}}}, nil
		}
		return &fakeLSStatus{reports: []LSStatus{{active: 1}, {}, {}}, stop: stop, last: true}, nil
	}, time.Millisecond)
	if strings.Count(out.String(), "ALARM: Fill level warning") != 1 || strings.Count(out.String(), "alarm over: Fill level warning") != 1 ||
		strings.Count(out.String(), "watching its alarms again (active: Fill level warning)") != 1 {
		t.Errorf("log:\n%s", out.String())
	}
}

// A wait cut short by a signal goes on (seen on hardware 2026-12-22: every few seconds), but not
// past the time limit, and never with a negative timeout.
func TestLSStatusInterrupted(t *testing.T) {
	defer func(d time.Duration) { lsStatusWait = d }(lsStatusWait)
	lsStatusWait = 30 * time.Millisecond
	n := 0
	r := &lsStatusReader{read: func(p []byte, timeout time.Duration) (int, error) {
		if timeout < 0 {
			t.Fatalf("timeout %v", timeout)
		}
		if n++; n <= 3 {
			return -1, errors.New("Interrupted system call")
		}
		return copy(p, lsStatusReportWith(1)), nil
	}}
	if s, err := r.next(); err != nil || len(s.Active()) != 1 {
		t.Errorf("after 3 interruptions: %v, %v", s.Active(), err)
	}
	r.read = func([]byte, time.Duration) (int, error) { return -1, syscall.EINTR }
	if _, err := r.next(); err == nil {
		t.Error("only interruptions: no error")
	}
	r.read = func([]byte, time.Duration) (int, error) { return -1, syscall.ENODEV }
	if _, err := r.next(); !errors.Is(err, syscall.ENODEV) {
		t.Errorf("device gone: %v", err)
	}
}

func TestLSStatusLevel(t *testing.T) {
	for active, want := range map[byte]int{
		0: LevelOK, lsAlarmFillWarn: LevelWarning, lsAlarmLeakRate: LevelWarning, lsAlarmLeakPumpTime: LevelWarning,
		lsAlarmFill: LevelAlarm, lsAlarmFill | lsAlarmFillWarn: LevelAlarm, 0x40: LevelAlarm,
	} {
		if got := (LSStatus{active: active}).Level(); got != want {
			t.Errorf("0x%02x: level %d, want %d", active, got, want)
		}
	}
}

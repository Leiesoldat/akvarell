package aqua

// The LEAKSHIELD's alarms: their settings in the config report (0x03) and which ones are active,
// from its status report (0x01, sent twice a second on the config interface). The device evaluates
// the alarms and runs their actions by itself, with no program running. Decoded 2026-12-22 from
// aquasuite captures changing one setting at a time; see re/PROTOCOL.md.

import (
	"errors"
	"fmt"
	"log"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	ghid "github.com/sstallion/go-hid"
)

// Offsets in the config report.
const (
	lsOffStandby     = 533 // bit 0x08: no alarm actions in standby (0x01 / 0x02 / others: when it enters standby)
	lsOffAlarmOn     = 536 // which alarms are on (lsAlarm* bits)
	lsOffAlarmBuzz   = 538 // which ones sound the buzzer (the same bits)
	lsOffFillWarnAt  = 539 // u16 BE, 1/100 %
	lsOffFillWarnAct = 541 // an action record
	lsOffFillAlarmAt = 545 // u16 BE, 1/100 %
	lsOffFillAlrmAct = 547
	lsOffLeakRate    = 551 // u16 BE, ml/h
	lsOffLeakAct     = 553
	lsOffAlarm1Act   = 557
	lsOffAlarm2Act   = 561
	lsOffSystemAct   = 565
	lsOffPumpTime    = 570 // one byte, seconds a day (captured up to 240); 569 is always 0x64, not decoded
	lsOffBuzzer      = 715 // 0x80: buzzer off for all alarms; 0x40: buzzer until confirmed

	lsStandbyNoActions  = 0x08
	lsBuzzerOff         = 0x80
	lsBuzzerUntilOK     = 0x40
	lsAlarmFillWarn     = 0x01
	lsAlarmFill         = 0x02
	lsAlarmLeakRate     = 0x04 // aquasuite sets both leak bits together
	lsAlarmLeakPumpTime = 0x08
	lsAlarmLeak         = lsAlarmLeakRate | lsAlarmLeakPumpTime
)

// lsAlarmOwned are the alarm settings' parts of the config report.
var lsAlarmOwned = []span{
	{at: lsOffStandby, n: 1, mask: lsStandbyNoActions},
	{at: lsOffAlarmOn, n: 1},
	{at: lsOffAlarmBuzz, n: lsOffSystemAct + 4 - lsOffAlarmBuzz}, // buzzer, triggers and actions
	{at: lsOffPumpTime, n: 1},
	{at: lsOffBuzzer, n: 1, mask: lsBuzzerOff | lsBuzzerUntilOK},
}

// An action record is 4 bytes: the action, then the shortcut's modifiers and key as on a USB
// keyboard (HID usage IDs), kept while another action is chosen.
var lsActions = []string{"none", "power-short", "power-long", "shortcut"}

var lsModifiers = []struct {
	name string
	bit  byte
}{{"win", 0x08}, {"alt", 0x04}, {"shift", 0x02}, {"ctrl", 0x01}}

// lsKeyName names a key's HID usage ID ("" for one not offered here).
func lsKeyName(u uint16) string {
	switch {
	case u >= 0x04 && u <= 0x1d:
		return string(rune('a' + u - 0x04))
	case u >= 0x1e && u <= 0x26:
		return string(rune('1' + u - 0x1e))
	case u == 0x27:
		return "0"
	case u >= 0x3a && u <= 0x45:
		return fmt.Sprintf("f%d", u-0x3a+1)
	}
	return ""
}

func lsActionText(rec []byte) string {
	if int(rec[0]) >= len(lsActions) {
		return fmt.Sprintf("unknown (0x%02x)", rec[0])
	}
	a := lsActions[rec[0]]
	if a != "shortcut" {
		return a
	}
	var ps []string
	for _, m := range lsModifiers {
		if rec[1]&m.bit != 0 {
			ps = append(ps, m.name)
		}
	}
	key := be16(rec[2:])
	switch name := lsKeyName(key); {
	case key == 0:
		ps = append(ps, "(no key)")
	case name == "":
		ps = append(ps, fmt.Sprintf("key 0x%04x", key))
	default:
		ps = append(ps, name)
	}
	return a + ":" + strings.Join(ps, "+")
}

func lsPutAction(rec []byte, v string) error {
	name, keys, hasKeys := strings.Cut(strings.ToLower(v), ":")
	n := slices.Index(lsActions, name)
	if n < 0 || hasKeys != (name == "shortcut") {
		return fmt.Errorf("action %q: want none, power-short, power-long or shortcut:<keys> (e.g. shortcut:win+l)", v)
	}
	if hasKeys {
		ps := strings.Split(keys, "+")
		var mods byte
		for _, p := range ps[:len(ps)-1] {
			i := slices.IndexFunc(lsModifiers, func(m struct {
				name string
				bit  byte
			}) bool {
				return m.name == p
			})
			if i < 0 {
				return fmt.Errorf("shortcut %q: %q isn't win, alt, shift or ctrl", keys, p)
			}
			mods |= lsModifiers[i].bit
		}
		key := uint16(0)
		for u := uint16(1); u < 0x100 && key == 0; u++ {
			if lsKeyName(u) == ps[len(ps)-1] {
				key = u
			}
		}
		if key == 0 {
			return fmt.Errorf("shortcut %q: the key has to be a letter, a digit or f1-f12", keys)
		}
		rec[1] = mods
		putBE16(rec[2:], key)
	}
	rec[0] = byte(n)
	return nil
}

func be16(b []byte) uint16       { return uint16(b[0])<<8 | uint16(b[1]) }
func putBE16(b []byte, v uint16) { b[0], b[1] = byte(v>>8), byte(v) }

// LSAlarmSetting is one alarm setting: how it's shown and set.
type LSAlarmSetting struct {
	Name   string // as in "ls alarms set"
	Label  string
	Values string // what it takes
	// For a settings page: LSSwitch, LSNumber (whole, Min to Max, in Unit) or LSAction.
	Kind     string
	Min, Max int
	Unit     string

	get func(cfg []byte) string
	set func(cfg []byte, v string) error
}

const (
	LSSwitch = "switch"
	LSNumber = "number"
	LSAction = "action"
)

func lsBit(name, label string, off int, bit byte, inverted bool) LSAlarmSetting {
	return LSAlarmSetting{Name: name, Label: label, Values: "on|off", Kind: LSSwitch,
		get: func(cfg []byte) string {
			if (cfg[off]&bit == bit) != inverted {
				return "on"
			}
			return "off"
		},
		set: func(cfg []byte, v string) error {
			if v != "on" && v != "off" {
				return fmt.Errorf("%s: want on or off, not %q", name, v)
			}
			if (v == "on") != inverted {
				cfg[off] |= bit
			} else {
				cfg[off] &^= bit
			}
			return nil
		}}
}

// lsNumber is a u16 trigger, stored as the value times scale and shown as a whole number, as
// in aquasuite (its slider can store 29.9 % and show 30 %). The limits are the highest values
// seen in captures.
func lsNumber(name, label, unit string, off int, scale float64, lo, hi int) LSAlarmSetting {
	return LSAlarmSetting{Name: name, Label: label, Values: fmt.Sprintf("%d-%d %s", lo, hi, unit),
		Kind: LSNumber, Min: lo, Max: hi, Unit: unit,
		get: func(cfg []byte) string {
			return fmt.Sprintf("%.0f %s", float64(be16(cfg[off:]))/scale, unit)
		},
		set: func(cfg []byte, v string) error {
			n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(v, unit)), 64)
			if err != nil || !(n >= float64(lo) && n <= float64(hi)) {
				return fmt.Errorf("%s: want %d to %d %s, not %q", name, lo, hi, unit, v)
			}
			putBE16(cfg[off:], uint16(math.Round(n*scale)))
			return nil
		}}
}

// lsPumpTime is the one trigger in a single byte.
var lsPumpTime = LSAlarmSetting{Name: "leak-pump-time", Label: "  daily pump time above", Values: "1-240 s",
	Kind: LSNumber, Min: 1, Max: 240, Unit: "s",
	get: func(cfg []byte) string { return fmt.Sprintf("%d s", cfg[lsOffPumpTime]) },
	set: func(cfg []byte, v string) error {
		n, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(v, "s")))
		if err != nil || n < 1 || n > 240 {
			return fmt.Errorf("leak-pump-time: want 1 to 240 s, not %q", v)
		}
		cfg[lsOffPumpTime] = byte(n)
		return nil
	}}

func lsAction(name, label string, off int) LSAlarmSetting {
	return LSAlarmSetting{Name: name, Label: label, Values: "none|power-short|power-long|shortcut:<keys>", Kind: LSAction,
		get: func(cfg []byte) string { return lsActionText(cfg[off : off+4]) },
		set: func(cfg []byte, v string) error {
			if err := lsPutAction(cfg[off:off+4], v); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			return nil
		}}
}

// LSAlarmSettings are the LEAKSHIELD's alarm settings, in aquasuite's order.
var LSAlarmSettings = []LSAlarmSetting{
	lsBit("standby-actions", "Alarm actions in standby", lsOffStandby, lsStandbyNoActions, true),
	lsBit("buzzer", "Alarm buzzer (all alarms)", lsOffBuzzer, lsBuzzerOff, true),
	lsBit("buzzer-until-confirmed", "Buzzer until confirmed", lsOffBuzzer, lsBuzzerUntilOK, false),
	lsBit("leak", "Leak warning", lsOffAlarmOn, lsAlarmLeak, false),
	lsNumber("leak-rate", "  leak rate above", "ml/h", lsOffLeakRate, 1, 1, 300),
	lsPumpTime,
	lsAction("leak-action", "  action", lsOffLeakAct),
	lsBit("leak-buzzer", "  buzzer", lsOffAlarmBuzz, lsAlarmLeak, false),
	lsAction("alarm1-action", "Leak Alarm 1 (minor leaks): action", lsOffAlarm1Act),
	lsAction("alarm2-action", "Leak Alarm 2 (large leaks): action", lsOffAlarm2Act),
	lsBit("fill-warning", "Fill level warning", lsOffAlarmOn, lsAlarmFillWarn, false),
	lsNumber("fill-warning-level", "  below", "%", lsOffFillWarnAt, 100, 1, 95),
	lsAction("fill-warning-action", "  action", lsOffFillWarnAct),
	lsBit("fill-warning-buzzer", "  buzzer", lsOffAlarmBuzz, lsAlarmFillWarn, false),
	lsBit("fill-alarm", "Fill level alarm", lsOffAlarmOn, lsAlarmFill, false),
	lsNumber("fill-alarm-level", "  below", "%", lsOffFillAlarmAt, 100, 1, 95),
	lsAction("fill-alarm-action", "  action", lsOffFillAlrmAct),
	lsBit("fill-alarm-buzzer", "  buzzer", lsOffAlarmBuzz, lsAlarmFill, false),
	lsAction("system-action", "System alarms: action", lsOffSystemAct),
}

// Get is the setting's value in a config report.
func (a LSAlarmSetting) Get(cfg []byte) string { return a.get(cfg) }

// lsSetAlarms changes settings ("name=value") in cfg, all or none.
func lsSetAlarms(cfg []byte, changes []string) error {
	out := slices.Clone(cfg)
	for _, c := range changes {
		name, v, ok := strings.Cut(c, "=")
		i := slices.IndexFunc(LSAlarmSettings, func(a LSAlarmSetting) bool { return a.Name == name })
		if !ok || i < 0 {
			return fmt.Errorf("no alarm setting %q (want name=value)", c)
		}
		if err := LSAlarmSettings[i].set(out, v); err != nil {
			return err
		}
	}
	copy(cfg, out)
	return nil
}

// LSNoLeakAction reports whether neither of the leak alarms does anything (a leak is then only
// shown by the device).
func LSNoLeakAction(cfg []byte) bool { return cfg[lsOffAlarm1Act] == 0 && cfg[lsOffAlarm2Act] == 0 }

// Config reads the config report.
func (l *Leakshield) Config() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.readConfig()
}

// SetAlarms changes alarm settings ("name=value") and returns the config as written.
func (l *Leakshield) SetAlarms(changes []string) ([]byte, error) {
	return l.editConfig(func(cfg []byte) error { return lsSetAlarms(cfg, changes) })
}

// RestoreAlarms puts back only the alarm settings of saved, a whole config report from a backup.
func (l *Leakshield) RestoreAlarms(saved []byte) ([]byte, error) {
	if len(saved) != lsLen {
		return nil, fmt.Errorf("the saved config is %d bytes, not %d", len(saved), lsLen)
	}
	return l.editConfig(func(cfg []byte) error {
		copyOwned(cfg, saved, lsAlarmOwned)
		return nil
	})
}

func (l *Leakshield) editConfig(edit func(cfg []byte) error) ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.quiet()
	cfg, err := l.readConfig()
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
	if err := l.writeConfigSave(cfg, false); err != nil {
		return nil, err
	}
	time.Sleep(lsSettle)
	return cfg, l.save()
}

// The status report.
const (
	lsStatusReport    = 0x01
	lsStatusLen       = 837
	lsStatusOffFill   = 71  // u16 BE, 1/100 %
	lsStatusOffAlarms = 768 // active alarms, the lsAlarm* bits (772 changed along with it)
)

// LSStatus is the alarm part of a status report.
type LSStatus struct {
	FillPct float64
	active  byte
}

// Active names the active alarms.
func (s LSStatus) Active() []string {
	var out []string
	rest := s.active
	for _, a := range []struct {
		bit  byte
		name string
	}{
		{lsAlarmFillWarn, "Fill level warning"},
		{lsAlarmFill, "Fill level alarm"},
		// Not seen active: by the bits' use in the settings, where the two above match.
		{lsAlarmLeakRate, "Leak warning (leak rate)"},
		{lsAlarmLeakPumpTime, "Leak warning (daily pump time)"},
	} {
		if rest&a.bit != 0 {
			out = append(out, a.name)
			rest &^= a.bit
		}
	}
	if rest != 0 {
		out = append(out, fmt.Sprintf("another alarm (0x%02x)", rest))
	}
	return out
}

// Alarm levels, for CoolerControl's "Alarm Status" sensor. No data is a level of its own, and
// 0, the value CoolerControl fills in when a plugin stops answering, so an alert on the sensor
// notices that too. The gaps leave room for an alert's limits: "less than 1, greater than 4".
const (
	LevelNoData  = 0
	LevelOK      = 1
	LevelWarning = 5
	LevelAlarm   = 10
)

// Level is the most serious active alarm's level. One that isn't known counts as an alarm.
func (s LSStatus) Level() int {
	const warnings = lsAlarmFillWarn | lsAlarmLeak
	switch {
	case s.active&^warnings != 0:
		return LevelAlarm
	case s.active != 0:
		return LevelWarning
	}
	return LevelOK
}

func parseLSStatus(b []byte) (LSStatus, bool) {
	if len(b) != lsStatusLen || b[0] != lsStatusReport {
		return LSStatus{}, false
	}
	return LSStatus{FillPct: float64(be16(b[lsStatusOffFill:])) / 100, active: b[lsStatusOffAlarms]}, true
}

// lsStatusReader reads the status reports, over a handle of its own: hidraw gives every open
// handle each report, so the kernel driver and the config handle aren't disturbed.
type lsStatusReader struct {
	dev  hidDev
	read func(p []byte, timeout time.Duration) (int, error)
}

func openLSStatus() (*lsStatusReader, error) {
	dev, _, err := openHID("LEAKSHIELD", lsVID, lsPID,
		func(info *ghid.DeviceInfo) bool { return info.InterfaceNbr == lsInterface }, " (permissions? try sudo or the udev rule)")
	if err != nil {
		return nil, err
	}
	r, ok := dev.hidDev.(interface {
		ReadWithTimeout(p []byte, timeout time.Duration) (int, error)
	})
	if !ok {
		_ = closeHID(dev)
		return nil, errors.New("LEAKSHIELD: can't read its status reports")
	}
	return &lsStatusReader{dev, r.ReadWithTimeout}, nil
}

func (r *lsStatusReader) Close() error { return closeHID(r.dev) }

// lsStatusWait is how long next waits for a status report.
var lsStatusWait = 5 * time.Second

// interrupted reports whether a signal cut a wait short. Go's runtime sends its own threads
// signals all the time, and hidapi's poll() then fails with EINTR; the handle is fine.
func interrupted(err error) bool {
	return err != nil && (errors.Is(err, syscall.EINTR) || strings.Contains(strings.ToLower(err.Error()), "interrupted system call"))
}

// next waits for a status report (they come twice a second).
func (r *lsStatusReader) next() (LSStatus, error) {
	buf := make([]byte, lsStatusLen+1)
	for deadline := time.Now().Add(lsStatusWait); ; {
		// Never below 0: hidapi takes a negative timeout as "wait forever".
		n, err := r.read(buf, max(time.Until(deadline), 0))
		if interrupted(err) && time.Now().Before(deadline) {
			continue
		}
		if err != nil {
			return LSStatus{}, fmt.Errorf("LEAKSHIELD status: %w", err)
		}
		if s, ok := parseLSStatus(buf[:n]); ok {
			return s, nil
		}
		if time.Now().After(deadline) {
			return LSStatus{}, errors.New("LEAKSHIELD status: no report of the expected kind")
		}
	}
}

// ReadLSStatus reads the LEAKSHIELD's next status report.
func ReadLSStatus() (LSStatus, error) {
	r, err := openLSStatus()
	if err != nil {
		return LSStatus{}, err
	}
	defer r.Close()
	return r.next()
}

// lsLast is the last status report WatchLSAlarms got.
var lsLast struct {
	sync.Mutex
	s  LSStatus
	at time.Time
}

// LastLSStatus is the LEAKSHIELD's status as WatchLSAlarms last got it, false if that's not
// from the last few seconds (it isn't connected, or isn't watched).
func LastLSStatus() (LSStatus, bool) {
	lsLast.Lock()
	defer lsLast.Unlock()
	return lsLast.s, !lsLast.at.IsZero() && time.Since(lsLast.at) < 2*lsStatusWait
}

// lsActiveText names the active alarms for the log.
func lsActiveText(s LSStatus) string {
	if a := s.Active(); len(a) > 0 {
		return "active: " + strings.Join(a, ", ")
	}
	return "none is active"
}

// WatchLSAlarms logs each alarm of the LEAKSHIELD when it starts and ends, until stop is closed.
func WatchLSAlarms(stop <-chan struct{}) {
	watchLSAlarms(stop, func() (lsStatusSource, error) { return openLSStatus() }, 5*time.Second)
}

type lsStatusSource interface {
	next() (LSStatus, error)
	Close() error
}

func watchLSAlarms(stop <-chan struct{}, open func() (lsStatusSource, error), retry time.Duration) {
	var active []string
	failed := false
	for {
		r, err := open()
		if err == nil {
			for err == nil {
				select {
				case <-stop:
					_ = r.Close()
					return
				default:
				}
				var s LSStatus
				if s, err = r.next(); err != nil {
					break
				}
				if failed {
					log.Printf("LEAKSHIELD: watching its alarms again (%s)", lsActiveText(s))
					failed = false
				}
				lsLast.Lock()
				lsLast.s, lsLast.at = s, time.Now()
				lsLast.Unlock()
				now := s.Active()
				for _, a := range now {
					if !slices.Contains(active, a) {
						log.Printf("LEAKSHIELD: ALARM: %s (fill level %.1f %%)", a, s.FillPct)
					}
				}
				for _, a := range active {
					if !slices.Contains(now, a) {
						log.Printf("LEAKSHIELD: alarm over: %s", a)
					}
				}
				active = now
			}
			_ = r.Close()
		}
		if !failed {
			log.Printf("LEAKSHIELD: can't watch its alarms, trying again (%v)", err)
			failed = true
		}
		select {
		case <-stop:
			return
		case <-time.After(retry):
		}
	}
}

// CheckLeakshieldConfig checks the length and CRC of a saved config report.
func CheckLeakshieldConfig(cfg []byte) error { return lsConfig.check(cfg, len(cfg), "") }

// Title is the setting's name in a sentence, with the alarm it belongs to: the labels with a
// space in front belong to the one before them without.
func (a LSAlarmSetting) Title() string {
	of := ""
	for _, s := range LSAlarmSettings {
		if !strings.HasPrefix(s.Label, " ") {
			of = s.Label
		}
		if s.Name == a.Name {
			break
		}
	}
	if of == a.Label {
		return a.Label
	}
	return of + ", " + strings.TrimSpace(a.Label)
}

// lsAlarmDiff describes how the alarm settings in b differ from those in a, a line per setting.
func lsAlarmDiff(a, b []byte) []string {
	var out []string
	for _, s := range LSAlarmSettings {
		if was, is := s.Get(a), s.Get(b); was != is {
			out = append(out, fmt.Sprintf("%s: %s → %s", s.Title(), was, is))
		}
	}
	if len(out) == 0 && !slices.Equal(ownedBytes(a, lsAlarmOwned), ownedBytes(b, lsAlarmOwned)) {
		out = []string{"details that aren't shown (such as the shortcut kept for an action that's off)"}
	}
	return out
}

// AlarmChanges describes what SetAlarms(changes) would change on the device now, or why it
// can't. Nothing is written.
func (l *Leakshield) AlarmChanges(changes []string) ([]string, error) {
	cfg, err := l.Config()
	if err != nil {
		return nil, err
	}
	return lsAlarmChanges(cfg, changes)
}

func lsAlarmChanges(cfg []byte, changes []string) ([]string, error) {
	to := slices.Clone(cfg)
	if err := lsSetAlarms(to, changes); err != nil {
		return nil, err
	}
	return lsAlarmDiff(cfg, to), nil
}

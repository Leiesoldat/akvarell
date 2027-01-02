package aqua

import (
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestAlarmChanges(t *testing.T) {
	cfg := make([]byte, lsLen)
	if err := lsSetAlarms(cfg, []string{"leak=on", "leak-rate=149", "alarm1-action=power-short"}); err != nil {
		t.Fatal(err)
	}
	was := slices.Clone(cfg)
	got, err := lsAlarmChanges(cfg, []string{"leak-rate=200", "leak=on", "alarm1-action=none"})
	want := []string{"Leak warning, leak rate above: 149 ml/h → 200 ml/h", "Leak Alarm 1 (minor leaks): action: power-short → none"}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("%q, %v", got, err)
	}
	if !slices.Equal(cfg, was) {
		t.Error("the description changed the config")
	}
	if _, err := lsAlarmChanges(cfg, []string{"leak-rate=9999"}); err == nil {
		t.Error("an impossible value described")
	}
}

func TestBackupAlarmChanges(t *testing.T) {
	now, saved := make([]byte, lsLen), make([]byte, lsLen)
	if err := lsSetAlarms(now, []string{"alarm2-action=power-long"}); err != nil {
		t.Fatal(err)
	}
	saved[lsOffMaster], saved[lsOffEffect] = 0x80, 0x03 // lighting only: nothing to approve for it
	read := func() ([]byte, error) { return now, nil }
	of := func(cfgs ...[]byte) *Backup {
		b := &Backup{Devices: []BackupDevice{{Type: "d5next", Config: "00"}}}
		for _, c := range cfgs {
			b.Devices = append(b.Devices, BackupDevice{Type: "leakshield", Config: hex.EncodeToString(c)})
		}
		return b
	}
	got, err := of(saved).alarmChanges(read)
	if err != nil || len(got) != 1 || !strings.Contains(got[0], "power-long → none") {
		t.Errorf("%q, %v", got, err)
	}
	light := slices.Clone(now)
	light[lsOffMaster] = 0x80
	if got, err := of(light).alarmChanges(read); err != nil || len(got) != 0 {
		t.Errorf("lighting only: %q, %v", got, err)
	}
	// A second LEAKSHIELD in a backup would be written too, so it counts.
	if got, _ := of(light, saved).alarmChanges(read); len(got) != 1 {
		t.Errorf("two: %q", got)
	}
	// What isn't shown still needs a yes.
	kept := slices.Clone(now)
	kept[lsOffAlarm1Act+1] = 0x08
	if got, _ := of(kept).alarmChanges(read); len(got) != 1 {
		t.Errorf("kept shortcut: %q", got)
	}
	if _, err := of(saved).alarmChanges(func() ([]byte, error) { return nil, errors.New("off the bus") }); err == nil {
		t.Error("an unreadable device")
	}
	// Restoring only the lighting leaves every alarm byte.
	cfg := slices.Clone(now)
	copyOwned(cfg, saved, lsLightOwned)
	if len(lsAlarmDiff(now, cfg)) != 0 || cfg[lsOffMaster] != 0x80 {
		t.Error("restoring the lighting touched the alarms")
	}
}

package service

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"akvarell/internal/aqua"
)

type fakeAlarms struct {
	cfg []byte
	set []string
	err error
}

func (f *fakeAlarms) Config() ([]byte, error) { return f.cfg, f.err }
func (f *fakeAlarms) SetAlarms(changes []string) ([]byte, error) {
	f.set = append(f.set, changes...)
	return f.cfg, f.err
}

func TestAlarmsReply(t *testing.T) {
	f := &fakeAlarms{cfg: make([]byte, 1000)}
	got := alarmsReply(f, uiRequest{Op: "alarms"})
	if !got.OK || len(got.Alarms) != len(aqua.LSAlarmSettings) || f.set != nil {
		t.Fatalf("alarms: %+v, set %v", got, f.set)
	}
	for _, a := range got.Alarms {
		ok := map[string]bool{aqua.LSSwitch: a.Value == "on" || a.Value == "off", aqua.LSAction: a.Value == "none",
			aqua.LSNumber: a.Max > a.Min && a.Unit != "" && strings.HasSuffix(a.Value, " "+a.Unit)}
		if !ok[a.Kind] {
			t.Errorf("%+v", a)
		}
	}
	if got = alarmsReply(f, uiRequest{Op: "alarms_set", Changes: []string{"leak=on"}}); !got.OK || len(f.set) != 1 {
		t.Errorf("set: %+v, %v", got, f.set)
	}
	if got = alarmsReply(f, uiRequest{Op: "alarms_set"}); got.OK {
		t.Error("alarms_set without changes")
	}
	f.err = errors.New("off the bus")
	if got = alarmsReply(f, uiRequest{Op: "alarms_set", Changes: []string{"leak=on"}}); got.OK || got.Error == "" {
		t.Errorf("error lost: %+v", got)
	}
}

// Any program of the desktop user's can use the settings socket, so the alarms aren't on it.
func TestAlarmsNotOnTheSettingsSocket(t *testing.T) {
	for _, op := range []string{"alarms", "alarms_set"} {
		got := New().handleUI(uiRequest{Op: op, Changes: []string{"leak=off"}}, filepath.Join(t.TempDir(), "config.json"))
		if got.OK || !strings.Contains(got.Error, "unknown op") {
			t.Errorf("%s: %+v", op, got)
		}
	}
}

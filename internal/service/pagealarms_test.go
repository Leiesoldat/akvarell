package service

import (
	"errors"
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
	got := alarmsReply(f, uiRequest{Op: "alarms"}, nil)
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
	if got = alarmsReply(f, uiRequest{Op: "alarms_set", Changes: []string{"leak=on"}}, nil); !got.OK || len(f.set) != 1 {
		t.Errorf("set: %+v, %v", got, f.set)
	}
	if got = alarmsReply(f, uiRequest{Op: "alarms_set"}, nil); got.OK {
		t.Error("alarms_set without changes")
	}
	f.err = errors.New("off the bus")
	if got = alarmsReply(f, uiRequest{Op: "alarms_set", Changes: []string{"leak=on"}}, nil); got.OK || got.Error == "" {
		t.Errorf("error lost: %+v", got)
	}
}

func (f *fakeAlarms) AlarmChanges(changes []string) ([]string, error) {
	if len(changes) == 1 && changes[0] == "leak=same" {
		return nil, f.err
	}
	return []string{"described: " + strings.Join(changes, ",")}, f.err
}

// Any program of the desktop user's can use the settings socket, so a change there is only made
// once it's approved, and the approval is asked for exactly that change.
func TestAlarmsNeedApprovalOnTheSettingsSocket(t *testing.T) {
	var asked []string
	var answer error
	approve := func(changes []string) error { asked = append(asked, changes...); return answer }
	f := &fakeAlarms{cfg: make([]byte, 1000)}
	set := uiRequest{Op: "alarms_set", Changes: []string{"leak=off"}}

	answer = errors.New("the password dialog was closed")
	if got := alarmsReply(f, set, approve); got.OK || f.set != nil || !strings.Contains(got.Error, "the password dialog was closed") {
		t.Errorf("not approved: %+v, set %v", got, f.set)
	}
	answer = nil
	if got := alarmsReply(f, set, approve); !got.OK || len(f.set) != 1 || f.set[0] != "leak=off" {
		t.Errorf("approved: %+v, set %v", got, f.set)
	}
	if len(asked) != 2 || asked[1] != "described: leak=off" {
		t.Errorf("asked for %q", asked)
	}
	// Reading them needs no password, and neither does a change that isn't one: nothing is written.
	alarmsReply(f, uiRequest{Op: "alarms"}, approve)
	if got := alarmsReply(f, uiRequest{Op: "alarms_set", Changes: []string{"leak=same"}}, approve); !got.OK {
		t.Errorf("no change: %+v", got)
	}
	if len(asked) != 2 || len(f.set) != 1 {
		t.Errorf("asked %q, set %q", asked, f.set)
	}
	// If the device can't be read, nobody could say what's being approved.
	f.err = errors.New("off the bus")
	if got := alarmsReply(f, set, approve); got.OK || len(asked) != 2 || len(f.set) != 1 {
		t.Errorf("unreadable: %+v", got)
	}
}

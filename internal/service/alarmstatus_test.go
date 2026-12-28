package service

import (
	"testing"

	"akvarell/internal/aqua"

	dsv1 "akvarell/gen/coolercontrol/device_service/v1"
)

// The LEAKSHIELD's alarm status: a sensor CoolerControl can't set, at "no data" (never "no
// alarm") while the LEAKSHIELD hasn't reported.
func TestAlarmStatusChannel(t *testing.T) {
	s := New()
	s.NoD5Next()
	s.ls = &aqua.Leakshield{Serial: "1"} // not SetLeakshield: nothing to watch here
	devs, err := s.ListDevices(nil, nil)
	if err != nil || len(devs.GetDevices()) != 1 {
		t.Fatalf("%v, %v", devs, err)
	}
	ch := devs.GetDevices()[0].GetInfo().GetChannels()[lsAlarmChannel]
	if ch.GetSpeedOptions() == nil || ch.GetSpeedOptions().GetFixedEnabled() {
		t.Errorf("channel %v", ch)
	}
	got, err := s.Status(nil, &dsv1.StatusRequest{DeviceId: lsID})
	if err != nil || len(got.GetStatus()) != 1 {
		t.Fatalf("%v, %v", got, err)
	}
	st := got.GetStatus()[0]
	if st.GetId() != lsAlarmChannel || st.GetSpeed().Rpm == nil || st.GetSpeed().GetRpm() != aqua.LevelNoData || st.GetSpeed().Duty != nil {
		t.Errorf("status %v", st)
	}
}

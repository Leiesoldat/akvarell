package service

import (
	"testing"

	"akvarell/internal/aqua"
)

// uidInfos lists the devices s reports, by device ID.
func uidInfos(t *testing.T, s *Server) map[string]string {
	t.Helper()
	s.NoD5Next() // don't wait for one
	resp, err := s.ListDevices(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, d := range resp.GetDevices() {
		if d.UidInfo == nil {
			t.Errorf("%s: no uid_info", d.GetId())
		}
		out[d.GetId()] = d.GetUidInfo()
	}
	return out
}

// Every device sends its USB serial, or its device ID if it reports none, in exactly this form:
// CoolerControl keys the user's saved settings by it, so a change here loses them.
func TestUIDInfo(t *testing.T) {
	s := New()
	s.dev = &aqua.D5Next{Serial: "00001-00001"}
	s.hfn = &aqua.HighFlowNext{}
	s.ls = &aqua.Leakshield{Serial: "00003-00003"}
	s.fw = &aqua.Farbwerk{}
	got := uidInfos(t, s)
	want := map[string]string{deviceID: "00001-00001", hfnID: hfnID, lsID: "00003-00003", fwID: fwID}
	if len(got) != len(want) {
		t.Fatalf("devices %v, want %v", got, want)
	}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s: uid_info %q, want %q", id, got[id], w)
		}
	}
}

// The migration works out the old UIDs from aqua.CCDevices' order and IDs, so ListDevices has
// to report the devices the same way.
func TestListDevicesMatchesCCDevices(t *testing.T) {
	s := New()
	s.dev, s.hfn, s.ls, s.fw = &aqua.D5Next{}, &aqua.HighFlowNext{}, &aqua.Leakshield{}, &aqua.Farbwerk{}
	s.NoD5Next()
	resp, err := s.ListDevices(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	devs := resp.GetDevices()
	if len(devs) != len(aqua.CCDevices) {
		t.Fatalf("%d devices, want %d", len(devs), len(aqua.CCDevices))
	}
	for i, d := range aqua.CCDevices {
		if devs[i].GetId() != d.ID {
			t.Errorf("place %d: %s, want %s", i, devs[i].GetId(), d.ID)
		}
	}
}

// A missing D5 Next moves the others up the list; their uid_info stays the same.
func TestUIDInfoWithoutD5Next(t *testing.T) {
	with, without := New(), New()
	with.dev = &aqua.D5Next{Serial: "1"}
	for _, s := range []*Server{with, without} {
		s.ls = &aqua.Leakshield{Serial: "2"}
		s.fw = &aqua.Farbwerk{Serial: "3"}
	}
	a, b := uidInfos(t, with), uidInfos(t, without)
	if len(a) != 3 || len(b) != 2 {
		t.Fatalf("listed %v and %v", a, b)
	}
	for id, v := range b {
		if a[id] != v {
			t.Errorf("%s: %q with a D5 Next, %q without", id, a[id], v)
		}
	}
}

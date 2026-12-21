package aqua

import (
	"errors"
	"testing"
)

// fakeHID answers with err (nil = success) and counts calls.
type fakeHID struct {
	err    error
	calls  int
	closed bool
}

func (f *fakeHID) GetFeatureReport(p []byte) (int, error)  { f.calls++; return len(p), f.err }
func (f *fakeHID) SendFeatureReport(p []byte) (int, error) { f.calls++; return len(p), f.err }
func (f *fakeHID) Write(p []byte) (int, error)             { f.calls++; return len(p), f.err }
func (f *fakeHID) Close() error                            { f.closed = true; return nil }

// A handle whose device left the bus is replaced by a fresh one and the request repeated.
func TestReopenAfterDeviceGone(t *testing.T) {
	old := &fakeHID{err: errors.New("ioctl (GFEATURE): No such device")}
	fresh := &fakeHID{}
	opens := 0
	r := newReopening("test", old, func() (hidDev, error) { opens++; return fresh, nil })
	if _, err := r.GetFeatureReport(make([]byte, 4)); err != nil {
		t.Fatalf("after reopening: %v", err)
	}
	if opens != 1 || !old.closed || fresh.calls != 1 {
		t.Errorf("opens %d, old closed %v, fresh calls %d; want 1, true, 1", opens, old.closed, fresh.calls)
	}
	if _, err := r.SendFeatureReport(make([]byte, 4)); err != nil || opens != 1 {
		t.Errorf("next request: err %v, opens %d; want the fresh handle without reopening", err, opens)
	}
}

// Other errors (a refused request, "broken pipe") don't reopen; a device that's still away
// isn't asked again within reopenEvery.
func TestReopenOnlyWhenGone(t *testing.T) {
	opens := 0
	open := func() (hidDev, error) { opens++; return nil, errors.New("not found") }
	r := newReopening("test", &fakeHID{err: errors.New("hid_error: Broken pipe")}, open)
	if _, err := r.Write(make([]byte, 4)); err == nil || opens != 0 {
		t.Errorf("broken pipe: err %v, opens %d; want the error, no reopen", err, opens)
	}
	r = newReopening("test", &fakeHID{err: errors.New("No such device")}, open)
	_, _ = r.Write(make([]byte, 4))
	_, _ = r.Write(make([]byte, 4))
	if opens != 1 {
		t.Errorf("opens %d after two requests within reopenEvery, want 1", opens)
	}
}

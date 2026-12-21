package aqua

import (
	"syscall"
	"testing"
	"time"
)

// fakeD5 is a D5 Next stand-in: config reads return cfg; the first `refuse` config writes
// are refused with a broken pipe, and before each refused one, `other` runs (another
// process changing the report meanwhile).
type fakeD5 struct {
	cfg    []byte
	refuse int
	other  func(cfg []byte)
	writes [][]byte
}

func (d *fakeD5) GetFeatureReport(p []byte) (int, error) { return copy(p, d.cfg), nil }

func (d *fakeD5) SendFeatureReport(p []byte) (int, error) {
	if p[0] != d5nReport {
		return len(p), nil // the save report
	}
	if d.refuse > 0 {
		d.refuse--
		if d.other != nil {
			d.other(d.cfg)
		}
		return 0, syscall.EPIPE
	}
	d.cfg = append([]byte(nil), p...)
	d.writes = append(d.writes, d.cfg)
	return len(p), nil
}

func (d *fakeD5) Close() error { return nil }

func fakeD5Config() []byte {
	cfg := make([]byte, d5nLen)
	cfg[0] = d5nReport
	for i := 1; i < offCRC; i++ {
		cfg[i] = byte(i * 7)
	}
	c := CRC16USB(cfg[1:offCRC])
	cfg[offCRC], cfg[offCRC+1] = byte(c>>8), byte(c)
	return cfg
}

// Issue #12: when the pump refuses a config write because another process (the kernel
// driver or liquidctl setting a duty) changed the report meanwhile, the retry must keep that
// change and redo only this process's lighting change.
func TestD5RetryKeepsOtherWrites(t *testing.T) {
	old := d5RetryDelay
	d5RetryDelay = time.Millisecond
	t.Cleanup(func() { d5RetryDelay = old })

	const pumpByte = 0x40 // stands for a pump or fan setting, outside the lighting bytes
	f := &fakeD5{cfg: fakeD5Config(), refuse: 1}
	f.other = func(cfg []byte) {
		cfg[pumpByte] = 0x99
		c := CRC16USB(cfg[1:offCRC])
		cfg[offCRC], cfg[offCRC+1] = byte(c>>8), byte(c)
	}
	d := &D5Next{dev: f}
	if err := d.SetColor(0x10, 0x20, 0x30); err != nil {
		t.Fatal(err)
	}
	if len(f.writes) != 1 {
		t.Fatalf("%d config writes, want 1", len(f.writes))
	}
	got := f.writes[0]
	if got[pumpByte] != 0x99 {
		t.Errorf("the other process's change was undone: byte %#x = %#x, want 0x99", pumpByte, got[pumpByte])
	}
	want := fakeD5Config()
	if err := d5ApplyEffect(want, "static", true, 0x10, 0x20, 0x30); err != nil {
		t.Fatal(err)
	}
	for i := 1; i < offCRC; i++ {
		if i != pumpByte && got[i] != want[i] {
			t.Errorf("byte %d = %#x, want %#x (the lighting change)", i, got[i], want[i])
		}
	}
	if c := CRC16USB(got[1:offCRC]); got[offCRC] != byte(c>>8) || got[offCRC+1] != byte(c) {
		t.Error("CRC not recomputed")
	}
}

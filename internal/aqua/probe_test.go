package aqua

import (
	"errors"
	"testing"
)

// fakeProbe refuses a buffer that's longer than its report, as some firmware does.
type fakeProbe struct {
	hidDev
	report []byte
	strict bool
}

func (f fakeProbe) GetFeatureReport(p []byte) (int, error) {
	if p[0] != f.report[0] || f.strict && len(p) > len(f.report) {
		return 0, errors.New("broken pipe")
	}
	return copy(p, f.report), nil
}

func TestHighFlowNextProbe(t *testing.T) {
	cfg := hfnConfig.newBuf()
	cfg[0], cfg[100] = hfnReport, 7
	hfnConfig.seal(cfg)
	for _, strict := range []bool{false, true} {
		f := &HighFlowNext{dev: fakeProbe{report: cfg, strict: strict}}
		p, err := f.Probe(hfnReport)
		if err != nil || p.N != hfnLen || !p.LenOK || !p.CRCOK || p.Data[100] != 7 {
			t.Errorf("strict %v: %+v, %v", strict, p, err)
		}
		if _, err := f.Probe(0x08); err == nil {
			t.Error("a report it doesn't have was read")
		}
	}
	// A longer report, as newer firmware might have, is shown whole and not taken for ours.
	long := append([]byte{hfnReport}, make([]byte, 800)...)
	f := &HighFlowNext{dev: fakeProbe{report: long}}
	if p, err := f.Probe(hfnReport); err != nil || p.N != 801 || p.LenOK {
		t.Errorf("%+v, %v", p, err)
	}
}

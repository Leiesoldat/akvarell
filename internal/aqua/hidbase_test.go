package aqua

import (
	"strings"
	"testing"
)

// Every device's config report seals, checks and refuses the same way.
func TestConfigReport(t *testing.T) {
	for _, r := range []configReport{d5Config, lsConfig, fwConfig, hfnConfig} {
		buf := r.newBuf()
		if len(buf) != r.length || buf[0] != r.id {
			t.Fatalf("%d-byte report: new buffer %d bytes, id %#x", r.length, len(buf), buf[0])
		}
		buf[5] = 0x42
		r.seal(buf)
		if !r.crcOK(buf) || r.check(buf, r.length, "") != nil {
			t.Errorf("%d-byte report: sealed buffer doesn't check", r.length)
		}
		if err := r.check(buf, r.length-1, " (hint)"); err == nil || !strings.Contains(err.Error(), "length") || !strings.HasSuffix(err.Error(), " (hint)") {
			t.Errorf("%d-byte report: short read: %v", r.length, err)
		}
		buf[5] = 0x43
		if err := r.check(buf, r.length, ""); err == nil || !strings.Contains(err.Error(), "CRC") {
			t.Errorf("%d-byte report: changed byte: %v", r.length, err)
		}
		if r.checkLength(buf[:r.length-1]) == nil || r.checkLength(buf) != nil {
			t.Errorf("%d-byte report: length check wrong", r.length)
		}
	}
	// The sealed CRC is the one the Farbwerk helpers (and the captures) use.
	b := fwConfig.newBuf()
	b[7] = 9
	fwFixCRC(b)
	if calc, stored := fwConfig.crc(b); calc != stored || CRC16USB(b[1:fwOffCRC]) != stored {
		t.Errorf("Farbwerk CRC %04x stored %04x", calc, stored)
	}
}

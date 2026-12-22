package aqua

// The parts every Aqua Computer device here shares: opening its HID interface, closing it, and
// reading, checking and sealing its config report (report 0x03, CRC-16/USB over bytes 1..n-3,
// stored big-endian in the last two bytes). Each device keeps its own retry and save policy,
// since those differ on the hardware (the D5 Next pauses after failures and redoes refused
// writes on a fresh read, the LEAKSHIELD retries reads after a save, the Farbwerk batches
// writes and falls back to the last config it knew).

import (
	"fmt"
	"io"
	"strings"

	ghid "github.com/sstallion/go-hid"
)

// openHID opens the HID interface of the device vid:pid called label, as one hidraw node
// wrapped so it reopens the device after it leaves the bus and comes back (reopen) and knows
// its path (for devLock) and USB serial. pick chooses the interface when the device has
// several (nil: the first; a device with no match falls back to the first too).
// Enumerate+OpenPath rather than Open(vid, pid, ""): go-hid treats an empty serial as a filter
// (not NULL), so Open fails to match. hint is added to an open error. It returns the raw handle with its path and
// interface number; the caller wraps it with newReopening.
func openHID(label string, vid, pid uint16, pick func(*ghid.DeviceInfo) bool, hint string) (pathDev, int, error) {
	if err := hidInit(); err != nil {
		return pathDev{}, -1, fmt.Errorf("hid init: %w", err)
	}
	var path, serial, first, firstSerial string
	iface, firstIface := -1, -1
	err := ghid.Enumerate(vid, pid, func(info *ghid.DeviceInfo) error {
		if first == "" {
			first, firstIface, firstSerial = info.Path, info.InterfaceNbr, strings.TrimSpace(info.SerialNbr)
		}
		if path == "" && pick != nil && pick(info) {
			path, iface, serial = info.Path, info.InterfaceNbr, strings.TrimSpace(info.SerialNbr)
		}
		return nil
	})
	if err != nil {
		_ = hidExit()
		return pathDev{}, -1, fmt.Errorf("enumerate %04x:%04x: %w", vid, pid, err)
	}
	if path == "" {
		path, iface, serial = first, firstIface, firstSerial
	}
	if path == "" {
		_ = hidExit()
		return pathDev{}, -1, fmt.Errorf("%s %04x:%04x not found", label, vid, pid)
	}
	dev, err := ghid.OpenPath(path)
	if err != nil {
		_ = hidExit()
		return pathDev{}, -1, fmt.Errorf("open %s: %w%s", label, err, hint)
	}
	return pathDev{dev, path, serial}, iface, nil
}

// closeHID closes a device opened with openHID (nil-safe) and releases hidapi.
func closeHID(dev io.Closer) error {
	if dev != nil {
		_ = dev.Close()
	}
	return hidExit()
}

// configReport is a device's config feature report: its ID, full length (with the ID byte)
// and the offset of its CRC.
type configReport struct {
	id     byte
	length int
	crcOff int
}

// newBuf is an empty report buffer with the ID in place, for GetFeatureReport.
func (r configReport) newBuf() []byte {
	buf := make([]byte, r.length)
	buf[0] = r.id
	return buf
}

// crc returns the CRC computed over buf and the one stored in it.
func (r configReport) crc(buf []byte) (calc, stored uint16) {
	return CRC16USB(buf[1:r.crcOff]), uint16(buf[r.crcOff])<<8 | uint16(buf[r.crcOff+1])
}

// crcOK reports whether buf's stored CRC matches its contents.
func (r configReport) crcOK(buf []byte) bool {
	calc, stored := r.crc(buf)
	return calc == stored
}

// seal stores the CRC of buf's contents (after a change, before writing).
func (r configReport) seal(buf []byte) {
	c := CRC16USB(buf[1:r.crcOff])
	buf[r.crcOff], buf[r.crcOff+1] = byte(c>>8), byte(c)
}

// check verifies a report read with n bytes: the length, then the CRC, which also confirms
// the field offsets line up with this unit's report before anything is written. hint is added
// to either error.
func (r configReport) check(buf []byte, n int, hint string) error {
	if n != r.length {
		return fmt.Errorf("unexpected config length %d (want %d)%s", n, r.length, hint)
	}
	if calc, stored := r.crc(buf); calc != stored {
		return fmt.Errorf("config CRC self-check failed (calc=%04x stored=%04x): framing/offsets not confirmed, refusing%s", calc, stored, hint)
	}
	return nil
}

// checkLength refuses a config to write that isn't the report's full length.
func (r configReport) checkLength(cfg []byte) error {
	if len(cfg) != r.length {
		return fmt.Errorf("bad config length %d", len(cfg))
	}
	return nil
}

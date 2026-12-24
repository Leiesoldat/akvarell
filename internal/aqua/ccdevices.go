package aqua

import (
	"crypto/sha256"
	"encoding/hex"
)

// How CoolerControl tells Akvarell's devices apart. It keeps the user's settings for a device
// under a UID it hashes itself (daemon/src/device/uid.rs, checked at 912bda6).

// The IDs the plugin gives its devices.
const (
	CCD5Next       = "akvarell-d5next"
	CCHighFlowNext = "akvarell-highflownext"
	CCLeakshield   = "akvarell-leakshield"
	CCFarbwerk     = "akvarell-farbwerk"
)

// CCDevice is one of the devices the plugin can list.
type CCDevice struct {
	Type string // as in DeviceSerials
	ID   string
	// OldName is the name listed up to 1.2, which the old UIDs were hashed from. It stays as
	// it is even if the device is listed under another name later.
	OldName string
}

// CCDevices are the devices in the order ListDevices reports them (up to 1.2 the UIDs
// depended on that order).
var CCDevices = []CCDevice{
	{"d5next", CCD5Next, "Aquacomputer D5 Next (RGB)"},
	{"highflownext", CCHighFlowNext, "Aquacomputer High Flow Next (RGB)"},
	{"leakshield", CCLeakshield, "Aquacomputer LEAKSHIELD (RGB)"},
	{"farbwerk", CCFarbwerk, "Aquacomputer Farbwerk (RGB)"},
}

// UIDInfo is what the plugin sends as a device's uid_info: its USB serial, or the plugin's own
// device ID if it reports none. CoolerControl hashes it into the UID in place of the name and
// the place in the list, so a missing device no longer changes the others' UIDs. Changing what
// this returns loses every user's saved CoolerControl settings for the devices.
func UIDInfo(serial, id string) string {
	if serial != "" {
		return serial
	}
	return id
}

// ccUID is the UID CoolerControl gives a plugin device that sends uidInfo.
func ccUID(uidInfo string) string { return ccHash([]byte(uidInfo)) }

// ccOldUID is the UID it gives one that sends none, from its name and place in the list.
func ccOldUID(name string, index byte) string { return ccHash(append([]byte(name), index)) }

func ccHash(b []byte) string {
	h := sha256.Sum256(append([]byte("ServicePlugin"), b...))
	return hex.EncodeToString(h[:])
}

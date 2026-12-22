package aqua

// Moving the user's CoolerControl settings from the UIDs Akvarell's devices had up to 1.2 to the
// ones they get from uid_info. CoolerControl does this for its own devices but not for
// plugins'. A UID is 64 hex characters, so replacing the text in the files is safe (its own
// migrate_uid_in_file does the same). coolercontrold must be stopped while the files change.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
)

// CCConfigDir is CoolerControl's configuration folder.
const CCConfigDir = "/etc/coolercontrol"

// ccFiles are the files there that refer to devices by UID.
var ccFiles = []string{"config.toml", "config-ui.json", "modes.json", "alerts.json", "calibrations.json", "overrides.toml"}

// CCConnected is a connected device and its USB serial ("" if it reports none).
type CCConnected struct {
	CCDevice
	Serial string
}

// CCMove is one device's part of a CCPlan.
type CCMove struct {
	Name     string
	From, To string // From is "" when there is nothing to move
	// Refs counts the places From is used, by file.
	Refs map[string]int
	// Left are other old UIDs of the device that also have settings (from times another device
	// was missing); they stay as they are.
	Left []string
	// Done: the settings are already under the new UID.
	Done bool
}

// CCPlan is what a migration would change.
type CCPlan struct {
	Dir   string
	Moves []CCMove
	// Missing names devices that aren't connected but have settings under an old UID. Those
	// can't be moved, since the new UID comes from the device's serial.
	Missing []string
	old     map[string][]byte // the files as read
	new     map[string][]byte // the changed ones
}

// Files are the names of the files the plan changes.
func (p *CCPlan) Files() []string {
	var out []string
	for _, f := range ccFiles {
		if p.new[f] != nil {
			out = append(out, f)
		}
	}
	return out
}

var (
	ccSectionRe = regexp.MustCompile(`^\s*\[`)
	ccDevicesRe = regexp.MustCompile(`^\s*\[\s*["']?devices["']?\s*\]`)
	ccEntryRe   = regexp.MustCompile(`^\s*["']?([0-9a-f]{64})["']?\s*=\s*["'](.*)["']\s*(#.*)?$`)
)

// splitDevices returns config.toml's [devices] entries (UID to name), which CoolerControl
// never prunes, and the file without that table.
func splitDevices(toml string) (map[string]string, string) {
	devices := map[string]string{}
	var rest strings.Builder
	in := false
	for _, line := range strings.SplitAfter(toml, "\n") {
		if ccSectionRe.MatchString(line) {
			in = ccDevicesRe.MatchString(line)
		}
		if !in {
			rest.WriteString(line)
		} else if m := ccEntryRe.FindStringSubmatch(strings.TrimRight(line, "\r\n")); m != nil {
			devices[m[1]] = m[2]
		}
	}
	return devices, rest.String()
}

// PlanCCMigration works out what to change in the CoolerControl folder dir for the connected
// devices, in CCDevices' order. It only reads. An error means something didn't match what is
// expected, and nothing should be changed; the plan then still holds what was found.
func PlanCCMigration(dir string, connected []CCConnected) (*CCPlan, error) {
	p := &CCPlan{Dir: dir, old: map[string][]byte{}, new: map[string][]byte{}}
	for _, f := range ccFiles {
		b, err := os.ReadFile(filepath.Join(dir, f))
		if errors.Is(err, os.ErrNotExist) && f != "config.toml" {
			continue // CoolerControl creates most of them when they're first needed
		}
		if err != nil {
			return p, err
		}
		p.old[f] = b
	}
	devices, rest := splitDevices(string(p.old["config.toml"]))
	// refs counts the settings under uid: every use but the list of known devices.
	refs := func(uid string) map[string]int {
		out := map[string]int{}
		for f, b := range p.old {
			s := string(b)
			if f == "config.toml" {
				s = rest
			}
			if n := strings.Count(s, uid); n > 0 {
				out[f] = n
			}
		}
		return out
	}

	// oldUIDs are all the UIDs a device can have had: its name with each place in the list, and
	// whatever CoolerControl lists under its name.
	oldUIDs := func(name string) []string {
		var out []string
		for i := range CCDevices {
			out = append(out, ccOldUID(name, byte(i)))
		}
		n := len(out)
		for uid, nm := range devices {
			if nm == name && !slices.Contains(out[:n], uid) {
				out = append(out, uid)
			}
		}
		slices.Sort(out[n:])
		return out
	}

	var errs []error
	owner := map[string]string{}
	for place, c := range connected {
		m := CCMove{Name: c.OldName, To: ccUID(UIDInfo(c.Serial, c.ID))}
		if o := owner[m.To]; o != "" {
			errs = append(errs, fmt.Errorf("%s and %s report the same serial %q, so CoolerControl couldn't tell them apart", o, c.OldName, c.Serial))
		}
		owner[m.To] = c.OldName

		normal := ccOldUID(c.OldName, byte(place))
		var used []string
		seen := map[string]bool{m.To: true}
		add := func(uid string) {
			if !seen[uid] && len(refs(uid)) > 0 {
				used = append(used, uid)
			}
			seen[uid] = true
		}
		add(normal)
		normalUsed := len(used) == 1
		for _, uid := range oldUIDs(c.OldName) {
			add(uid)
		}

		_, listed := devices[m.To]
		switch taken := listed || len(refs(m.To)) > 0; {
		case taken && normalUsed:
			errs = append(errs, fmt.Errorf("%s has settings under both its old and its new UID", c.OldName))
			m.Left = used
		case taken:
			m.Done, m.Left = true, used
		case normalUsed || len(used) == 1:
			m.From, m.Left = used[0], used[1:]
			m.Refs = refs(m.From)
		case len(used) > 1:
			errs = append(errs, fmt.Errorf("%s has settings under %d old UIDs, none of them for its place in the list now", c.OldName, len(used)))
			m.Left = used
		}
		p.Moves = append(p.Moves, m)
	}
	for _, d := range CCDevices {
		if slices.ContainsFunc(connected, func(c CCConnected) bool { return c.ID == d.ID }) {
			continue
		}
		if slices.ContainsFunc(oldUIDs(d.OldName), func(uid string) bool { return len(refs(uid)) > 0 }) {
			p.Missing = append(p.Missing, d.OldName)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return p, err
	}
	for f, b := range p.old {
		s := string(b)
		for _, m := range p.Moves {
			if m.From != "" {
				s = strings.ReplaceAll(s, m.From, m.To)
			}
		}
		if s != string(b) {
			p.new[f] = []byte(s)
		}
	}
	return p, nil
}

// Apply writes the plan's files, after copying the originals to backupDir. If a file changed
// since the plan was made, nothing is written; if a write fails, the files already written are
// put back.
func (p *CCPlan) Apply(backupDir string) error {
	files := p.Files()
	if len(files) == 0 {
		return nil
	}
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(p.Dir, f))
		if err != nil {
			return err
		}
		if string(b) != string(p.old[f]) {
			return fmt.Errorf("%s changed meanwhile (is coolercontrold still running?); nothing was changed", f)
		}
	}
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return err
	}
	for _, f := range files {
		dst := filepath.Join(backupDir, f)
		// Never over an earlier copy: that one may be the only original left.
		w, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return fmt.Errorf("copy before changing anything: %w", err)
		}
		_, err = w.Write(p.old[f])
		if err = errors.Join(err, w.Sync(), w.Close()); err != nil {
			return fmt.Errorf("copy before changing anything: %w", err)
		}
	}
	for i, f := range files {
		if err := replaceFile(filepath.Join(p.Dir, f), p.new[f]); err != nil {
			err = fmt.Errorf("write %s: %w", f, err)
			for _, g := range files[:i] {
				if rerr := replaceFile(filepath.Join(p.Dir, g), p.old[g]); rerr != nil {
					err = errors.Join(err, fmt.Errorf("put %s back (its original is in %s): %w", g, backupDir, rerr))
				}
			}
			return err
		}
	}
	return nil
}

// replaceFile swaps path's contents in one step, keeping its mode and owner.
func replaceFile(path string, b []byte) error {
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // fails once it's renamed
	_, err = tmp.Write(b)
	if s, ok := st.Sys().(*syscall.Stat_t); ok && err == nil {
		err = tmp.Chown(int(s.Uid), int(s.Gid))
	}
	if err == nil {
		err = tmp.Chmod(st.Mode().Perm())
	}
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// ConnectedCCDevices lists the connected devices with their serials, in CCDevices' order.
func ConnectedCCDevices() []CCConnected {
	serials := DeviceSerials()
	var out []CCConnected
	for _, d := range CCDevices {
		if u, ok := USBDeviceByKey(d.Type); ok && USBConnected(u) {
			out = append(out, CCConnected{d, serials[d.Type]})
		}
	}
	return out
}

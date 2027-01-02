package aqua

// Profile backup and restore (Release 1.2; design in the project's claude/backup-design.md).
// A backup is one JSON file holding Akvarell's own files (the settings, the Farbwerk's levels,
// the High Flow Next's spinner pattern) and the configs of the devices Akvarell touches. It
// holds nothing of CoolerControl's, which has its own backup. A restore puts everything back
// at once, but on the devices only the parts Akvarell owns (lighting, effects, ranges,
// brightness, Strips): the D5 Next's pump and fan settings belong to CoolerControl, and
// writing back an old copy of them would undo it (the problem of issue #12).

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	ghid "github.com/sstallion/go-hid"
)

// BackupFormat is the backup file's format version.
const BackupFormat = 1

// Backup reasons (the last part of the file name).
const (
	BackupManual       = "manual"
	BackupPreRestore   = "prerestore"
	BackupPreMigration = "premigration"
)

// Backup is one backup file.
type Backup struct {
	Format   int            `json:"format"`
	Akvarell string         `json:"akvarell_version,omitempty"`
	Taken    string         `json:"taken"`  // RFC 3339, local time
	Reason   string         `json:"reason"` // manual, prerestore, premigration, or a schedule level
	Devices  []BackupDevice `json:"devices,omitempty"`
	// Files are Akvarell's own files by name (config.json, farbwerk-levels.json,
	// highflownext-pattern.json), each as it was on disk (JSON).
	Files map[string]json.RawMessage `json:"files,omitempty"`
}

// BackupDevice is one device's config report, as read.
type BackupDevice struct {
	Type   string `json:"type"` // d5next, leakshield, farbwerk, highflownext
	Serial string `json:"serial,omitempty"`
	Config string `json:"config"` // the whole report, hex
	// Texts is the LEAKSHIELD's report with its display's texts, logo and icons, hex.
	Texts string `json:"texts,omitempty"`
}

// BackupFile is a backup on disk.
type BackupFile struct {
	Path   string    `json:"path"`
	Name   string    `json:"name"`
	Taken  time.Time `json:"taken"`
	Reason string    `json:"reason"`
	Size   int64     `json:"size"`
}

// backupDevice is a device that can be backed up and restored. Each takes its own lock (the
// in-process mutex and the lock shared with other programs) around the read or the
// read-modify-write.
type backupDevice interface {
	backupType() string
	backupConfig() ([]byte, error)
	// restoreConfig writes back the parts Akvarell owns from saved (a whole report from
	// backupConfig), on a fresh read of the device.
	restoreConfig(saved []byte) error
}

// span is a byte range [at, at+n) of a config report; mask, if not 0, limits it to those bits
// (n must be 1).
type span struct {
	at, n int
	mask  byte
}

// Owned parts of each device's config report: what Akvarell writes and a restore puts back.
var (
	d5Owned = slices.Concat([]span{
		{at: offBright, n: 1},               // master brightness
		{at: offOnOff, n: 1},                // Strips switch
		{at: offStripEffect, n: d5BlockLen}, // RGBpx LED effect block
		{at: offEffect, n: d5BlockLen},      // pump ring effect block
	}, d5DisplayOwned)
	lsLightOwned = []span{
		{at: lsOffMaster, n: 1},                           // brightness
		{at: lsOffStrips, n: 1, mask: lsStripsOffB},       // Strips switch (one bit)
		{at: lsOffEffect, n: lsOffBlockEnd - lsOffEffect}, // effect block
	}
	lsOwned = slices.Concat(lsLightOwned, lsDisplayOwned, lsAlarmOwned)
	fwOwned = []span{{at: 1, n: fwOffCRC - 1}} // all of it: the Farbwerk is all lighting
)

func hfnOwned() []span {
	var s []span
	for _, b := range hfnBlocks {
		s = append(s, span{at: b + hfnColorLo, n: hfnColorHi - hfnColorLo})
	}
	return s
}

// copyOwned copies the owned spans from src into dst (both whole reports of one length).
func copyOwned(dst, src []byte, owned []span) {
	for _, s := range owned {
		if s.at+s.n > len(dst) || s.at+s.n > len(src) {
			continue
		}
		if s.mask != 0 {
			dst[s.at] = dst[s.at]&^s.mask | src[s.at]&s.mask
			continue
		}
		copy(dst[s.at:s.at+s.n], src[s.at:s.at+s.n])
	}
}

// ownedBytes is the owned spans of cfg, concatenated (for comparing backups).
func ownedBytes(cfg []byte, owned []span) []byte {
	var out []byte
	for _, s := range owned {
		if s.at+s.n > len(cfg) {
			continue
		}
		if s.mask != 0 {
			out = append(out, cfg[s.at]&s.mask)
			continue
		}
		out = append(out, cfg[s.at:s.at+s.n]...)
	}
	return out
}

func ownedSpans(typ string) []span {
	switch typ {
	case "d5next":
		return d5Owned
	case "leakshield":
		return lsOwned
	case "farbwerk":
		return fwOwned
	case "highflownext":
		return hfnOwned()
	}
	return nil
}

func configLen(typ string) int {
	switch typ {
	case "d5next":
		return d5nLen
	case "leakshield":
		return lsLen
	case "farbwerk":
		return fwLen
	case "highflownext":
		return hfnLen
	}
	return 0
}

// The devices' backup methods.

func (d *D5Next) backupType() string { return "d5next" }
func (d *D5Next) backupConfig() ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.readConfig()
}
func (d *D5Next) restoreConfig(saved []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	cfg, err := d.readConfig()
	if err != nil {
		return err
	}
	copyOwned(cfg, saved, d5Owned)
	d.stripsOff = cfg[offOnOff] == 0x02
	return d.writeConfig(cfg) // the refused-write-safe path (issue #12)
}

func (l *Leakshield) backupType() string { return "leakshield" }
func (l *Leakshield) backupConfig() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.readConfig()
}
func (l *Leakshield) restoreConfig(saved []byte) error { return l.restoreOwned(saved, lsOwned) }

// restoreNoAlarms is restoreConfig without the alarm settings.
func (l *Leakshield) restoreNoAlarms(saved []byte) error {
	return l.restoreOwned(saved, slices.Concat(lsLightOwned, lsDisplayOwned))
}

func (l *Leakshield) restoreOwned(saved []byte, owned []span) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	cfg, err := l.readConfig()
	if err != nil {
		return err
	}
	copyOwned(cfg, saved, owned)
	return l.writeConfig(cfg)
}

func (f *Farbwerk) backupType() string { return "farbwerk" }
func (f *Farbwerk) backupConfig() ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.readConfig()
}
func (f *Farbwerk) restoreConfig(saved []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	cfg, err := f.readConfig()
	if err != nil {
		return err
	}
	copyOwned(cfg, saved, fwOwned)
	return f.writeConfig(cfg)
}

func (h *HighFlowNext) backupType() string { return "highflownext" }
func (h *HighFlowNext) backupConfig() ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.readConfig()
}
func (h *HighFlowNext) restoreConfig(saved []byte) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	cfg, err := h.readConfig()
	if err != nil {
		return err
	}
	copyOwned(cfg, saved, hfnOwned())
	return h.writeConfig(cfg)
}

// BackupDevices are the devices to back up or restore; nil ones are left out.
type BackupDevices struct {
	D5Next       *D5Next
	Leakshield   *Leakshield
	Farbwerk     *Farbwerk
	HighFlowNext *HighFlowNext
	// Serials by device type, where known (the backup records them).
	Serials map[string]string
}

func (b BackupDevices) list() []backupDevice {
	var out []backupDevice
	if b.D5Next != nil {
		out = append(out, b.D5Next)
	}
	if b.Leakshield != nil {
		out = append(out, b.Leakshield)
	}
	if b.Farbwerk != nil {
		out = append(out, b.Farbwerk)
	}
	if b.HighFlowNext != nil {
		out = append(out, b.HighFlowNext)
	}
	return out
}

// backupFiles are Akvarell's own files a backup holds, by name, with where they live.
func backupFiles() map[string]string {
	return map[string]string{
		"config.json":               SettingsPath(),
		"farbwerk-levels.json":      FarbwerkStatePath(),
		"highflownext-pattern.json": HFNPatternPath(),
	}
}

// settingsRuntimeKeys are config.json's keys the plugin, the window and the plugin page use to
// talk to each other (requests, results, the plugin log, who saved last): not part of a
// profile, so a backup leaves them out and a restore keeps them as they are.
var settingsRuntimeKeys = []string{"saved_by", "saved_at", "soft_sources_available", "open_window",
	"usb_reset", "usb_reset_result", "window_result", "log_request", "log_result",
	"backup_request", "backup_result"}

// settingsKeepOnRestore are config.json's keys a restore leaves as they are now: the backup
// options (schedule, location) belong to the backups, not to what they hold, and the
// runtime keys.
var settingsKeepOnRestore = append([]string{"backup"}, settingsRuntimeKeys...)

// TakeBackup reads the devices and Akvarell's files into a backup. A device that can't be read
// is left out and reported in the error (joined), but the backup is still returned.
func TakeBackup(devs BackupDevices, reason, version string) (*Backup, error) {
	b := &Backup{Format: BackupFormat, Akvarell: version, Taken: time.Now().Format(time.RFC3339), Reason: reason,
		Files: map[string]json.RawMessage{}}
	var errs []error
	for _, d := range collectDevices(devs) {
		cfg, err := d.dev.backupConfig()
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", d.dev.backupType(), err))
			continue
		}
		saved := BackupDevice{Type: d.dev.backupType(), Serial: d.serial, Config: hex.EncodeToString(cfg)}
		if ls, ok := d.dev.(*Leakshield); ok {
			if texts, err := ls.Texts(); err == nil {
				saved.Texts = hex.EncodeToString(texts)
			} else {
				log.Printf("backup: without the LEAKSHIELD's display texts and icons: %v", err)
			}
		}
		b.Devices = append(b.Devices, saved)
	}
	for name, path := range backupFiles() {
		raw, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
			continue
		}
		if !json.Valid(raw) {
			errs = append(errs, fmt.Errorf("%s: not valid JSON, left out", name))
			continue
		}
		if name == "config.json" {
			raw = withoutKeys(raw, settingsRuntimeKeys)
		}
		var buf bytes.Buffer
		if json.Compact(&buf, raw) == nil {
			b.Files[name] = buf.Bytes()
		}
	}
	return b, errors.Join(errs...)
}

type namedDevice struct {
	dev    backupDevice
	serial string
}

func collectDevices(devs BackupDevices) []namedDevice {
	var out []namedDevice
	for _, d := range devs.list() {
		out = append(out, namedDevice{dev: d, serial: devs.Serials[d.backupType()]})
	}
	return out
}

// ContentKey is a digest of what a restore would put back (the devices' owned parts and the
// files, without the backup options): two backups with the same key hold the same profile, so
// a scheduled backup can be skipped ("skip unchanged").
func (b *Backup) ContentKey() string {
	h := sha256.New()
	devs := append([]BackupDevice(nil), b.Devices...)
	sort.Slice(devs, func(i, j int) bool { return devs[i].Type < devs[j].Type })
	for _, d := range devs {
		cfg, err := hex.DecodeString(d.Config)
		if err != nil {
			continue
		}
		fmt.Fprintf(h, "dev %s %s\n", d.Type, d.Serial)
		h.Write(ownedBytes(cfg, ownedSpans(d.Type)))
		h.Write([]byte(d.Texts))
	}
	names := make([]string, 0, len(b.Files))
	for n := range b.Files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		raw := b.Files[n]
		if n == "config.json" {
			raw = withoutKeys(raw, settingsKeepOnRestore)
		}
		fmt.Fprintf(h, "file %s\n", n)
		h.Write(raw)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// withoutKeys is a JSON object without keys (as it is if it isn't an object).
func withoutKeys(raw json.RawMessage, keys []string) json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return raw
	}
	for _, k := range keys {
		delete(m, k)
	}
	out, _ := json.Marshal(m) // map keys are sorted
	return out
}

// BackupName is a backup's file name: akvarell-<YYYY-MM-DDTHHMMSS>-<reason>.json.
func BackupName(taken time.Time, reason string) string {
	return fmt.Sprintf("akvarell-%s-%s.json", taken.Format("2006-01-02T150405"), reason)
}

// WriteBackup writes b into dir (created if missing) and returns its path.
func WriteBackup(dir string, b *Backup) (string, error) {
	taken, err := time.Parse(time.RFC3339, b.Taken)
	if err != nil {
		taken = time.Now()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, BackupName(taken, b.Reason))
	out, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return "", err
	}
	if err := writeBackupFile(path, append(out, '\n')); err != nil {
		return "", err
	}
	return path, nil
}

// ReadBackup reads a backup file and checks its format.
func ReadBackup(path string) (*Backup, error) {
	raw, err := readBackupFile(path)
	if err != nil {
		return nil, err
	}
	var b Backup
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, fmt.Errorf("%s: not an Akvarell backup: %w", filepath.Base(path), err)
	}
	if b.Format < 1 || b.Format > BackupFormat {
		return nil, fmt.Errorf("%s: backup format %d, this Akvarell reads up to %d", filepath.Base(path), b.Format, BackupFormat)
	}
	return &b, nil
}

// ParseBackupName reads the time and reason from a backup's file name.
func ParseBackupName(name string) (time.Time, string, bool) {
	rest, ok := strings.CutPrefix(name, "akvarell-")
	if !ok {
		rest, ok = strings.CutPrefix(name, "aquapx-") // from 1.2, before the new name
	}
	rest, isJSON := strings.CutSuffix(rest, ".json")
	if !ok || !isJSON {
		return time.Time{}, "", false
	}
	if len(rest) < len("2006-01-02T150405")+2 || rest[len("2006-01-02T150405")] != '-' {
		return time.Time{}, "", false
	}
	t, err := time.ParseInLocation("2006-01-02T150405", rest[:len("2006-01-02T150405")], time.Local)
	if err != nil {
		return time.Time{}, "", false
	}
	return t, rest[len("2006-01-02T150405")+1:], true
}

// ListBackups lists the backups in dir, newest first. A missing dir is no backups.
func ListBackups(dir string) ([]BackupFile, error) {
	ents, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []BackupFile
	for _, e := range ents {
		if !e.Type().IsRegular() {
			continue // folders, and links: see backupdir.go
		}
		t, reason, ok := ParseBackupName(e.Name())
		if !ok {
			continue
		}
		bf := BackupFile{Path: filepath.Join(dir, e.Name()), Name: e.Name(), Taken: t, Reason: reason}
		if fi, err := e.Info(); err == nil {
			bf.Size = fi.Size()
		}
		out = append(out, bf)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Taken.After(out[j].Taken) })
	return out, nil
}

// RestoreResult says what a restore did.
type RestoreResult struct {
	Restored []string `json:"restored"` // devices and files put back
	Skipped  []string `json:"skipped"`  // in the backup but not restored, with why
	Warnings []string `json:"warnings"`
}

// Restore puts the backup back: Akvarell's files (config.json keeping its current backup
// options), then the owned parts of each connected device's config. A device in the backup
// that isn't connected is skipped and reported; one whose saved config doesn't fit its type is
// refused; a different serial (a replaced device) is a warning. The caller takes a
// pre-restore backup first, so the restore can be undone.
func (b *Backup) Restore(devs BackupDevices) (RestoreResult, error) { return b.restore(devs, false) }

// RestoreKeepingAlarms is Restore, but the LEAKSHIELD's alarm settings stay as they are.
func (b *Backup) RestoreKeepingAlarms(devs BackupDevices) (RestoreResult, error) {
	return b.restore(devs, true)
}

// AlarmChanges describes what Restore would change in the LEAKSHIELD's alarm settings (nothing if
// the backup has none, or it isn't connected).
func (b *Backup) AlarmChanges(devs BackupDevices) ([]string, error) {
	if devs.Leakshield == nil {
		return nil, nil
	}
	return b.alarmChanges(devs.Leakshield.Config)
}

func (b *Backup) alarmChanges(now func() ([]byte, error)) ([]string, error) {
	var out []string
	for _, saved := range b.Devices { // all of them: Restore writes each in turn
		if saved.Type != "leakshield" {
			continue
		}
		cfg, err := hex.DecodeString(saved.Config)
		if err != nil || len(cfg) != lsLen {
			continue // Restore refuses it
		}
		cur, err := now()
		if err != nil {
			return nil, err
		}
		out = append(out, lsAlarmDiff(cur, cfg)...)
	}
	return out, nil
}

func (b *Backup) restore(devs BackupDevices, keepAlarms bool) (RestoreResult, error) {
	var res RestoreResult
	var errs []error
	files := backupFiles()
	names := make([]string, 0, len(b.Files))
	for n := range b.Files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		path, ok := files[name]
		if !ok {
			res.Skipped = append(res.Skipped, name+" (not a file this Akvarell keeps)")
			continue
		}
		raw := b.Files[name]
		if name == "config.json" {
			var err error
			if raw, err = keepCurrentKeys(path, raw, settingsKeepOnRestore); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", name, err))
				continue
			}
		}
		var pretty bytes.Buffer
		if json.Indent(&pretty, raw, "", "  ") != nil {
			pretty.Reset()
			pretty.Write(raw)
		}
		settingsMu.Lock()
		err := saveFile(path, append(pretty.Bytes(), '\n'))
		settingsMu.Unlock()
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
			continue
		}
		res.Restored = append(res.Restored, name)
	}
	have := map[string]namedDevice{}
	for _, d := range collectDevices(devs) {
		have[d.dev.backupType()] = d
	}
	for _, saved := range b.Devices {
		d, ok := have[saved.Type]
		if !ok {
			res.Skipped = append(res.Skipped, saved.Type+" (not connected)")
			continue
		}
		cfg, err := hex.DecodeString(saved.Config)
		if err != nil || len(cfg) != configLen(saved.Type) {
			errs = append(errs, fmt.Errorf("%s: the saved config doesn't fit this device type, not restored", saved.Type))
			continue
		}
		if saved.Serial != "" && d.serial != "" && saved.Serial != d.serial {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: serial %s in the backup, %s connected (a replaced device?); restored anyway", saved.Type, saved.Serial, d.serial))
		}
		ls, isLS := d.dev.(*Leakshield)
		if isLS && keepAlarms {
			err = ls.restoreNoAlarms(cfg)
		} else {
			err = d.dev.restoreConfig(cfg)
		}
		if err == nil && isLS && saved.Texts != "" {
			var texts []byte
			if texts, err = hex.DecodeString(saved.Texts); err == nil {
				err = ls.restoreTexts(texts)
			}
			if err != nil {
				err = fmt.Errorf("the display's texts and icons: %w", err)
			}
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", saved.Type, err))
			continue
		}
		res.Restored = append(res.Restored, saved.Type)
	}
	return res, errors.Join(errs...)
}

// keepCurrentKeys is saved (a config.json object) with keys taken from the file at path as it
// is now (or dropped, if it doesn't have them).
func keepCurrentKeys(path string, saved json.RawMessage, keys []string) (json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(saved, &m); err != nil {
		return nil, fmt.Errorf("not a JSON object: %w", err)
	}
	var cur map[string]json.RawMessage
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &cur)
	}
	for _, k := range keys {
		if v, ok := cur[k]; ok {
			m[k] = v
		} else {
			delete(m, k)
		}
	}
	return json.Marshal(m)
}

// DeviceSerials reads the USB serial of each connected device by type, for the backup (a
// device without one, or not found, is left out).
func DeviceSerials() map[string]string {
	out := map[string]string{}
	if hidInit() != nil {
		return out
	}
	defer func() { _ = hidExit() }()
	for typ, id := range map[string][2]uint16{
		"d5next": {d5nVID, d5nPID}, "leakshield": {lsVID, lsPID}, "farbwerk": {fwVID, fwPID}, "highflownext": {hfnVID, hfnPID},
	} {
		_ = ghid.Enumerate(id[0], id[1], func(info *ghid.DeviceInfo) error {
			if out[typ] == "" && strings.TrimSpace(info.SerialNbr) != "" {
				out[typ] = strings.TrimSpace(info.SerialNbr)
			}
			return nil
		})
	}
	return out
}

// UsePluginDirForTest points Akvarell's files at dir and lets backup folders be the tests' own
// (in the temporary folder, not root's); it returns a function that puts it back. For tests only.
func UsePluginDirForTest(dir string) func() {
	old, owner, base := fwPluginDir, backupDirOwner, backupDirBase
	fwPluginDir, backupDirOwner, backupDirBase = dir, os.Getuid(), filepath.Clean(os.TempDir())
	return func() { fwPluginDir, backupDirOwner, backupDirBase = old, owner, base }
}

package aqua

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Upgrading an install from 1.x, when the plugin was named aquapx: its folder (settings,
// state, backups) moves to the new name, and the user's CoolerControl settings for the devices
// move to their new UIDs (ccmigrate.go). install.sh runs it, with coolercontrold stopped.

// OldPluginDir is the 1.x plugin folder.
const OldPluginDir = "/var/lib/coolercontrol/plugins/aquapx"

// PluginDir is the plugin folder install.sh uses.
func PluginDir() string { return fwPluginDir }

// WithPluginDir runs fn with Akvarell's files taken from dir.
func WithPluginDir(dir string, fn func()) {
	old := fwPluginDir
	fwPluginDir = dir
	defer func() { fwPluginDir = old }()
	fn()
}

// Migration is an upgrade from 1.x.
type Migration struct {
	OldDir, NewDir string // the plugin folders
	CCDir          string // CoolerControl's configuration folder
	// WithoutMissing goes on when a device with saved settings isn't connected, leaving that
	// device's CoolerControl settings behind (the user no longer has it).
	WithoutMissing bool
}

// Needed reports whether there is a 1.x install.
func (m Migration) Needed() bool {
	fi, err := os.Stat(m.OldDir)
	return err == nil && fi.IsDir()
}

// MissingError is a migration stopped because devices with saved settings aren't connected.
type MissingError struct{ Names []string }

func (e *MissingError) Error() string {
	return "not connected, but with saved CoolerControl settings: " + strings.Join(e.Names, ", ")
}

// Plan checks that the migration can go ahead and says what it changes. It only reads.
func (m Migration) Plan(connected []CCConnected) (*CCPlan, error) {
	p, err := PlanCCMigration(m.CCDir, connected)
	if err != nil {
		return p, err
	}
	if _, err := os.Stat(m.NewDir); err == nil {
		return p, fmt.Errorf("both %s and %s exist; move one of them away", m.OldDir, m.NewDir)
	} else if !errors.Is(err, os.ErrNotExist) {
		return p, err
	}
	if len(p.Missing) > 0 && !m.WithoutMissing {
		return p, &MissingError{p.Missing}
	}
	return p, nil
}

// Run does the migration. On an error everything is as it was before. It returns where the
// original CoolerControl files are kept ("" if none were changed).
func (m Migration) Run(connected []CCConnected, now time.Time) (string, error) {
	p, err := m.Plan(connected)
	if err != nil {
		return "", err
	}
	if err := os.Rename(m.OldDir, m.NewDir); err != nil {
		return "", err
	}
	undo := func(err error) error {
		if rerr := os.Rename(m.NewDir, m.OldDir); rerr != nil {
			return errors.Join(err, fmt.Errorf("the plugin folder is still at %s: %w", m.NewDir, rerr))
		}
		return err
	}
	// Files that can name the old folder (the backups' location, if it was set there).
	before := map[string][]byte{}
	putBack := func() {
		for f, b := range before {
			_ = replaceFile(f, b)
		}
	}
	for _, name := range []string{"config.json", "backup-state.json"} {
		f := filepath.Join(m.NewDir, name)
		b, err := os.ReadFile(f)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		s := strings.NewReplacer(m.OldDir+`/`, m.NewDir+`/`, m.OldDir+`"`, m.NewDir+`"`).Replace(string(b))
		if err == nil && s != string(b) {
			if err = replaceFile(f, []byte(s)); err == nil {
				before[f] = b
			}
		}
		if err != nil {
			putBack()
			return "", undo(err)
		}
	}
	originals := ""
	if len(p.Files()) > 0 {
		originals = filepath.Join(m.NewDir, "coolercontrol-originals-"+now.Format("2006-01-02T150405"))
		if err := p.Apply(originals); err != nil {
			putBack()
			return "", undo(err)
		}
	}
	_ = os.Remove(filepath.Join(m.NewDir, "aquapx-plugin")) // the old program; install.sh adds the new one
	return originals, nil
}

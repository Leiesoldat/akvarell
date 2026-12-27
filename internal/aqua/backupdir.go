package aqua

// Where the backups are, and reading and writing them there. The plugin runs as root, so a
// folder that someone else can change would let them point root at any file with a link: a
// backup folder is used only if it and every folder above it can be changed by root alone, and
// its files are opened without following links.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Vars for tests, which don't run as root and work in /tmp: the owner folders must have, and
// the folder up to which (included) they aren't checked.
var (
	backupDirOwner = 0
	backupDirBase  = ""
)

func defaultBackupDir() string { return filepath.Join(filepath.Dir(SettingsPath()), "backups") }

// backupLocation is the backup folder for the location set (""= the default, "backups" in the
// plugin's folder). A location that isn't safe to use as root is an error, with the default.
func backupLocation(set string) (string, error) {
	if set == "" {
		return defaultBackupDir(), nil
	}
	dir, err := CheckBackupDir(set)
	if err != nil {
		return defaultBackupDir(), err
	}
	return dir, nil
}

// BackupDir is the backup folder: the backup options' location if it's set and safe to use,
// else "backups" in the plugin's folder.
func BackupDir() string {
	var opt struct {
		Path string `json:"path"`
	}
	if o, err := LoadSettings(SettingsPath()); err == nil && len(o.Backup) > 0 {
		_ = json.Unmarshal(o.Backup, &opt)
	}
	dir, _ := backupLocation(opt.Path)
	return dir
}

// CheckBackupDir returns path with its links resolved if root can safely keep backups there:
// every folder in it that exists belongs to root and isn't writable by group or others, so
// nobody else can swap a part of it for a link. Folders still missing are fine: root makes them.
func CheckBackupDir(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("backup location %q: give the whole path, from /", path)
	}
	split := func(p string) []string {
		return strings.FieldsFunc(p, func(r rune) bool { return r == filepath.Separator })
	}
	cur, rest, links := "/", split(filepath.Clean(path)), 0
	for {
		fi, err := os.Lstat(cur)
		if errors.Is(err, os.ErrNotExist) {
			// cur's own folder passed, so only root can make cur and what's below it.
			dir := filepath.Join(append([]string{cur}, rest...)...)
			for _, part := range rest {
				if part == ".." {
					return "", fmt.Errorf("backup location %s: %s doesn't exist", path, cur)
				}
			}
			return dir, nil
		}
		if err != nil {
			return "", fmt.Errorf("backup location %s: %w", path, err)
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			// Its folder passed, so the link is root's (/home on Fedora Atomic is one).
			if links++; links > 40 {
				return "", fmt.Errorf("backup location %s: too many links", path)
			}
			to, err := os.Readlink(cur)
			if err != nil {
				return "", fmt.Errorf("backup location %s: %w", path, err)
			}
			if cur = filepath.Dir(cur); filepath.IsAbs(to) {
				cur = "/"
			}
			rest = append(split(to), rest...)
		} else if !fi.IsDir() {
			return "", fmt.Errorf("backup location %s: %s isn't a folder", path, cur)
		} else if err := onlyRootChanges(cur, fi); err != nil {
			return "", fmt.Errorf("backup location %s can't be used: %w. Akvarell writes there as root, so only root "+
				"may be able to change the folder and those above it, e.g. /var/backups/akvarell", path, err)
		}
		if len(rest) == 0 {
			return cur, nil
		}
		if rest[0] == ".." {
			cur = filepath.Dir(cur)
		} else if rest[0] != "." {
			cur = filepath.Join(cur, rest[0])
		}
		rest = rest[1:]
	}
}

func onlyRootChanges(dir string, fi os.FileInfo) error {
	if backupDirBase != "" && (dir == backupDirBase || strings.HasPrefix(backupDirBase+"/", strings.TrimSuffix(dir, "/")+"/")) {
		return nil // tests: at or above the base
	}
	sys, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || int(sys.Uid) != backupDirOwner {
		return fmt.Errorf("%s doesn't belong to root", dir)
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("%s can be changed by others than root", dir)
	}
	return nil
}

// readBackupFile reads a backup: a plain file, not a link (a link could lead root to a file
// only it can read).
func readBackupFile(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, syscall.ELOOP) {
		return nil, fmt.Errorf("%s is a link, not a backup", path)
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil {
		return nil, err
	} else if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s isn't a plain file", path)
	}
	return io.ReadAll(f)
}

// writeBackupFile writes b to path in one step, through a new file of its own (never an
// existing one, which could be a link). A link at path itself is replaced, not followed.
func writeBackupFile(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".akvarell-backup-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // fails once it's renamed
	_, err = tmp.Write(b)
	if err == nil {
		err = tmp.Chmod(0o644)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

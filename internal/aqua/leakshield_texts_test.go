package aqua

import (
	"bytes"
	"encoding/hex"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// fakeLSBoth has the config and the texts.
type fakeLSBoth struct {
	cfg, texts []byte
	textWrites int
}

func (f *fakeLSBoth) GetFeatureReport(p []byte) (int, error) {
	if p[0] == lsTextReport {
		if f.texts == nil {
			return 0, syscall.EPIPE
		}
		return copy(p, f.texts), nil
	}
	return copy(p, f.cfg), nil
}
func (f *fakeLSBoth) SendFeatureReport(p []byte) (int, error) {
	if p[0] == lsTextReport {
		f.texts = slices.Clone(p)
		f.textWrites++
	} else {
		f.cfg = slices.Clone(p)
	}
	return len(p), nil
}
func (f *fakeLSBoth) Write(p []byte) (int, error) { return len(p), nil }
func (f *fakeLSBoth) Close() error                { return nil }

func fakeLSTexts() (*fakeLSBoth, *Leakshield) {
	f := &fakeLSBoth{cfg: lsConfig.newBuf(), texts: lsTexts.newBuf()}
	f.cfg[0], f.texts[0] = lsReport, lsTextReport
	for i := range LSTexts {
		copy(lsTextField(f.texts, i), LSTexts[i])
	}
	for i := 961; i < (lsBigReport - 2); i++ {
		f.texts[i] = byte(i)
	}
	lsConfig.seal(f.cfg)
	lsTexts.seal(f.texts)
	return f, &Leakshield{dev: f}
}

func TestLeakshieldTexts(t *testing.T) {
	f, l := fakeLSTexts()
	was := slices.Clone(f.texts)
	if err := l.SetText("fill-level", "Level"); err != nil {
		t.Fatal(err)
	}
	if !lsTexts.crcOK(f.texts) || LSText(f.texts, 1) != "Level" || !bytes.Equal(f.texts[1:25], was[1:25]) || !bytes.Equal(f.texts[49:(lsBigReport-2)], was[49:(lsBigReport-2)]) {
		t.Error("not only the one text changed")
	}
	if err := l.SetText("fill-level", "Level"); err != nil || f.textWrites != 1 {
		t.Errorf("%v, %d writes for one change", err, f.textWrites)
	}
	for _, bad := range []string{"", strings.Repeat("x", 24), "Füllstand", "a\nb"} {
		if l.SetText("flow", bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if l.SetText("nope", "x") == nil || f.textWrites != 1 {
		t.Error("unknown text written")
	}
}

func TestLeakshieldTextsBackup(t *testing.T) {
	f, l := fakeLSTexts()
	was := slices.Clone(f.texts)
	b, err := TakeBackup(BackupDevices{Leakshield: l}, BackupManual, "test")
	if err != nil || len(b.Devices) != 1 || b.Devices[0].Texts != hex.EncodeToString(was) {
		t.Fatalf("%v, %d devices, or the texts aren't in it", err, len(b.Devices))
	}
	key := b.ContentKey()
	if err := l.SetText("flow", "Water flow"); err != nil {
		t.Fatal(err)
	}
	b2, _ := TakeBackup(BackupDevices{Leakshield: l}, BackupManual, "test")
	if b2.ContentKey() == key {
		t.Error("a changed text doesn't count as a change")
	}
	b.Files = nil // only the device
	if _, err := b.Restore(BackupDevices{Leakshield: l}); err != nil || !bytes.Equal(f.texts, was) {
		t.Errorf("not restored: %v", err)
	}
	// An older backup without them leaves them alone; so does a damaged one.
	n := f.textWrites
	b.Devices[0].Texts = ""
	if _, err := b.Restore(BackupDevices{Leakshield: l}); err != nil || f.textWrites != n {
		t.Errorf("%v, %d writes", err, f.textWrites-n)
	}
	b.Devices[0].Texts = "0800"
	if _, err := b.Restore(BackupDevices{Leakshield: l}); err == nil || f.textWrites != n {
		t.Error("damaged texts restored")
	}
	// A LEAKSHIELD that doesn't return them is backed up without.
	f.texts = nil
	if b, err := TakeBackup(BackupDevices{Leakshield: l}, BackupManual, "test"); err != nil || len(b.Devices) != 1 || b.Devices[0].Texts != "" {
		t.Errorf("without texts: %v", err)
	}
}

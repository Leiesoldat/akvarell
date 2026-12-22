package aqua

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	tD5 = "Aquacomputer D5 Next (RGB)"
	tLS = "Aquacomputer LEAKSHIELD (RGB)"
	tFW = "Aquacomputer Farbwerk (RGB)"
)

// The hashes, against values worked out separately from CoolerControl's rule.
func TestCCUIDs(t *testing.T) {
	if got := ccOldUID(tLS, 1); got != "79444b8e27b52166f0782d5a1a77e9aded0094ac86d2628f5a3d178d8113cce8" {
		t.Errorf("old UID %s", got)
	}
	if got := ccUID("00003-00003"); got != "f5f1a5b4e46304df3e6c46a45f5bee7d40174b6df4d729269a6dffe88e3e1ba8" {
		t.Errorf("new UID %s", got)
	}
}

// ccTestDevices are a D5 Next, LEAKSHIELD and Farbwerk (the LEAKSHIELD without a serial).
func ccTestDevices() []CCConnected {
	return []CCConnected{{CCDevices[0], "00001-00001"}, {CCDevices[2], ""}, {CCDevices[3], "00004-00004"}}
}

const otherUID = "8ef08515338cc1f7727415a1d6bc45e84d5a818e94bd2072ac34b9d8d87f4210"

// writeCC writes a CoolerControl folder with settings for the three devices at places 0-2, and
// a leftover [devices] entry from a time the D5 Next was missing.
func writeCC(t *testing.T, extra map[string]string) string {
	t.Helper()
	d5, ls, fw := ccOldUID(tD5, 0), ccOldUID(tLS, 1), ccOldUID(tFW, 2)
	files := map[string]string{
		"config.toml": "# comment kept\n[devices]\n" +
			d5 + " = \"" + tD5 + "\"\n" + ls + " = \"" + tLS + "\"\n" + fw + " = \"" + tFW + "\"\n" +
			ccOldUID(tLS, 0) + " = \"" + tLS + "\"\n" + otherUID + " = \"NCT6798\"\n\n" +
			"[device-settings." + d5 + "]\nPump = { lighting = { mode = \"static\", colors = [[255, 0, 0]] } }\n\n" +
			"[device-settings." + fw + "]\n\"RGB Output 4\" = { lighting = { mode = \"off\", colors = [] } }\n\n" +
			"[device-settings." + otherUID + "]\nfan1 = { speed_fixed = 40 }\n",
		"config-ui.json": `{"devices":["` + d5 + `","` + ls + `","` + otherUID + `"]}`,
		"modes.json":     `{"modes":[{"all_device_settings":{"` + fw + `":{}}}]}`,
		"alerts.json":    `{"alerts":[]}`,
	}
	for f, s := range extra {
		files[f] += s
	}
	dir := t.TempDir()
	for f, s := range files {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(s), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func readAll(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range es {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = string(b)
	}
	return out
}

func sameFiles(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// A migration changes the devices' UIDs and nothing else, keeps the originals, and a second
// one finds nothing to do.
func TestCCMigration(t *testing.T) {
	dir := writeCC(t, nil)
	before := readAll(t, dir)
	p, err := PlanCCMigration(dir, ccTestDevices())
	if err != nil {
		t.Fatal(err)
	}
	if !sameFiles(before, readAll(t, dir)) {
		t.Fatal("planning changed a file")
	}
	if got := strings.Join(p.Files(), " "); got != "config.toml config-ui.json modes.json" {
		t.Errorf("files %q", got)
	}
	want := map[string]string{}
	r := strings.NewReplacer(
		ccOldUID(tD5, 0), ccUID("00001-00001"),
		ccOldUID(tLS, 1), ccUID("akvarell-leakshield"),
		ccOldUID(tFW, 2), ccUID("00004-00004"))
	for f, s := range before {
		want[f] = r.Replace(s)
	}
	bak := filepath.Join(t.TempDir(), "originals")
	if err := p.Apply(bak); err != nil {
		t.Fatal(err)
	}
	if !sameFiles(want, readAll(t, dir)) {
		t.Errorf("after: %v\nwant %v", readAll(t, dir), want)
	}
	for f, s := range readAll(t, bak) {
		if s != before[f] {
			t.Errorf("%s: the copy isn't the original", f)
		}
	}
	if st, _ := os.Stat(filepath.Join(dir, "config.toml")); st.Mode().Perm() != 0o640 {
		t.Errorf("mode %v, want 0640", st.Mode().Perm())
	}
	again, err := PlanCCMigration(dir, ccTestDevices())
	if err != nil || len(again.Files()) != 0 {
		t.Errorf("second run: files %v, err %v", again.Files(), err)
	}
	for _, m := range again.Moves {
		if !m.Done {
			t.Errorf("%s not reported as done", m.Name)
		}
	}
}

// Settings left under a second old UID stay, and are reported; the one for the device's place
// now is moved.
func TestCCMigrationSeveralOldUIDs(t *testing.T) {
	stale := ccOldUID(tFW, 1)
	dir := writeCC(t, map[string]string{"modes.json": " " + stale})
	p, err := PlanCCMigration(dir, ccTestDevices())
	if err != nil {
		t.Fatal(err)
	}
	m := p.Moves[2]
	if m.From != ccOldUID(tFW, 2) || len(m.Left) != 1 || m.Left[0] != stale {
		t.Errorf("Farbwerk: from %s, left %v", m.From, m.Left)
	}
	if !strings.Contains(string(p.new["modes.json"]), stale) {
		t.Error("the other old UID was changed")
	}
}

// A device whose settings are only under a UID from another place still has them moved.
func TestCCMigrationShiftedOnly(t *testing.T) {
	dir := writeCC(t, nil)
	devs := []CCConnected{{CCDevices[2], "3"}, {CCDevices[3], "4"}} // no D5 Next now
	p, err := PlanCCMigration(dir, devs)
	if err != nil {
		t.Fatal(err)
	}
	if p.Moves[0].From != ccOldUID(tLS, 1) || p.Moves[1].From != ccOldUID(tFW, 2) {
		t.Errorf("moves %+v", p.Moves)
	}
	if len(p.Missing) != 1 || p.Missing[0] != tD5 {
		t.Errorf("missing %v, want the D5 Next", p.Missing)
	}
}

// Whatever doesn't match is an error with nothing to write.
func TestCCMigrationRefuses(t *testing.T) {
	same := ccTestDevices()
	same[2].Serial = same[0].Serial
	for name, c := range map[string]struct {
		extra map[string]string
		devs  []CCConnected
	}{
		"old and new UID both in use": {map[string]string{"modes.json": ccUID("00004-00004")}, ccTestDevices()},
		"same serial twice":           {nil, same},
		"two old UIDs, neither for the place now": {map[string]string{"modes.json": ccOldUID(tFW, 3)},
			[]CCConnected{{CCDevices[3], "4"}}},
	} {
		p, err := PlanCCMigration(writeCC(t, c.extra), c.devs)
		if err == nil || len(p.Files()) != 0 {
			t.Errorf("%s: err %v, files %v", name, err, p.Files())
		}
	}
	if _, err := PlanCCMigration(t.TempDir(), ccTestDevices()); err == nil {
		t.Error("no config.toml: no error")
	}
}

// Apply writes nothing if a file changed since the plan, or the originals can't be copied.
func TestCCApplyRefuses(t *testing.T) {
	dir := writeCC(t, nil)
	p, err := PlanCCMigration(dir, ccTestDevices())
	if err != nil {
		t.Fatal(err)
	}
	bak := t.TempDir()
	if err := os.WriteFile(filepath.Join(bak, "modes.json"), []byte("an earlier copy"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := readAll(t, dir)
	if p.Apply(bak) == nil || !sameFiles(before, readAll(t, dir)) {
		t.Error("went on over an earlier copy")
	}
	if readAll(t, bak)["modes.json"] != "an earlier copy" {
		t.Error("the earlier copy was replaced")
	}
	if err := os.WriteFile(filepath.Join(dir, "modes.json"), []byte("{}"), 0o640); err != nil {
		t.Fatal(err)
	}
	before = readAll(t, dir)
	if p.Apply(filepath.Join(t.TempDir(), "x")) == nil || !sameFiles(before, readAll(t, dir)) {
		t.Error("went on with a changed file")
	}
}

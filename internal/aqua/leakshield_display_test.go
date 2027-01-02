package aqua

import (
	"bytes"
	"encoding/hex"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func loadLSDisplayWrites(t *testing.T) (caps []string, cfgs [][]byte) {
	t.Helper()
	raw, err := os.ReadFile("testdata/leakshield_display.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		k, h, _ := strings.Cut(line, " ")
		b, err := hex.DecodeString(h)
		if err != nil || len(b) != 470 {
			t.Fatalf("bad line %q", line)
		}
		cfg := make([]byte, lsLen)
		copy(cfg[63:], b)
		caps, cfgs = append(caps, k), append(cfgs, cfg)
	}
	return
}

// lsDisplayChanges are the settings that differ between a and b, as changes to make to a.
func lsDisplayChanges(a, b []byte, list []DisplaySetting) []string {
	var out []string
	for _, s := range list {
		if v := s.Get(b); s.Get(a) != v {
			out = append(out, s.Name+"="+v)
		}
	}
	return out
}

// Every write aquasuite made, read as settings and made again on the write before it, gives the
// same bytes: nothing it changed is unknown.
func TestLeakshieldDisplayWrites(t *testing.T) {
	caps, cfgs := loadLSDisplayWrites(t)
	if len(cfgs) != 166 {
		t.Fatalf("%d writes", len(cfgs))
	}
	for i := 1; i < len(cfgs); i++ {
		if caps[i] != caps[i-1] {
			continue
		}
		got := slices.Clone(cfgs[i-1])
		if err := setDisplay(got, LSDisplaySettings, lsDisplayChanges(got, cfgs[i], LSDisplaySettings)); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
		for n := 1; n <= LSPages; n++ {
			p := LSPage(got, n)
			if err := setDisplay(p, LSPageSettings, lsDisplayChanges(p, LSPage(cfgs[i], n), LSPageSettings)); err != nil {
				t.Fatalf("write %d, page %d: %v", i, n, err)
			}
		}
		if !bytes.Equal(got, cfgs[i]) {
			t.Errorf("write %d (capture %s) differs", i, caps[i])
		}
		if strings.Contains(strings.Join(lsDisplayChanges(cfgs[i-1], cfgs[i], LSDisplaySettings), " "), "unknown") {
			t.Errorf("write %d has an unknown value", i)
		}
	}
}

// The steps as they were made in aquasuite.
func TestLeakshieldDisplaySteps(t *testing.T) {
	caps, cfgs := loadLSDisplayWrites(t)
	first := map[string]int{}
	for i, c := range caps {
		if _, ok := first[c]; !ok {
			first[c] = i
		}
	}
	for i, want := range []string{"brightness=maximum", "brightness=low", "idle-brightness=medium", "idle-brightness=maximum",
		"idle-brightness=low", "idle-brightness=off", "idle-brightness=low", "page-time=3 s", "page-time=17 s", "page-time=10 s",
		"page-time=off", "page-time=29 s"} {
		if got := lsDisplayChanges(cfgs[i], cfgs[i+1], LSDisplaySettings); len(got) != 1 || got[0] != want {
			t.Errorf("capture 1, step %d: %v, want %s", i+1, got, want)
		}
	}
	at := first["2"]
	for i, want := range []string{"page-time=29 s", "standby-off=on", "standby-off=off"} {
		if got := lsDisplayChanges(cfgs[first["5"]+i], cfgs[first["5"]+i+1], LSDisplaySettings); len(got) != 1 || got[0] != want {
			t.Errorf("capture 5, step %d: %v, want %s", i+1, got, want)
		}
	}
	for i, want := range []string{"max1=50", "source1=none", "source1=pressure", "min1=20", "max1=60", "source1=none",
		"source1=pump-speed", "min1=100", "max1=3000"} {
		if got := lsDisplayChanges(LSPage(cfgs[first["6"]+i], 7), LSPage(cfgs[first["6"]+i+1], 7), LSPageSettings); len(got) != 1 || got[0] != want {
			t.Errorf("capture 6, step %d: %v, want %s", i+1, got, want)
		}
	}
	for i, tpl := range LSTemplates {
		if got := LSPageSettings[0].Get(LSPage(cfgs[at+i], 1)); got != tpl.Name {
			t.Errorf("capture 2, template %d: %s, want %s", i, got, tpl.Name)
		}
	}
}

func TestLeakshieldPageSettings(t *testing.T) {
	p := make([]byte, lsPageLen)
	p[lsPageDecimals] = 1
	if err := setDisplay(p, LSPageSettings, []string{"template=value-bar", "normal=on", "text1=fill-level", "source1=pump-speed", "max1=3000", "icon2=none"}); err != nil {
		t.Fatal(err)
	}
	if p[0] != 11 || p[1] != 2 || p[3] != 0xff || p[6] != 1 || p[14] != 16 || p[22] != 0 || be16(p[32:]) != 3000 {
		t.Errorf("% x", p)
	}
	var names []string
	for _, s := range LSPageShown(p) {
		names = append(names, s.Name)
	}
	if got := strings.Join(names, " "); got != "template normal standby text1 source1 decimals1 min1 max1" {
		t.Errorf("shown: %s", got)
	}
	was := slices.Clone(p)
	for _, bad := range []string{"template=nope", "source1=fan", "decimals1=3", "min1=-1", "text5=strip", "icon1"} {
		if err := setDisplay(p, LSPageSettings, []string{"template=logo", bad}); err == nil || !bytes.Equal(was, p) {
			t.Errorf("%s: %v, changed %v", bad, err, !bytes.Equal(was, p))
		}
	}
	for _, bad := range []string{"page-time=2", "page-time=30", "brightness=off", "invert=auto"} {
		if setDisplay(make([]byte, lsLen), LSDisplaySettings, []string{bad}) == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestLeakshieldShowPage(t *testing.T) {
	// aquasuite's own commands for page 4 and 10
	for n, want := range map[int]string{4: "020000000400" + "03012c79be", 10: "020000000400" + "09012c7b9e"} {
		if got := hex.EncodeToString(lsShowPage(n, 30*time.Second)); got != want {
			t.Errorf("page %d: %s, want %s", n, got, want)
		}
	}
}

// fakeLSDisplay answers the config and the screen.
type fakeLSDisplay struct {
	cfg, screen []byte
	wrote       [][]byte
}

func (f *fakeLSDisplay) GetFeatureReport(p []byte) (int, error) {
	if p[0] == lsScreenReport {
		return copy(p, f.screen), nil
	}
	return copy(p, f.cfg), nil
}
func (f *fakeLSDisplay) SendFeatureReport(p []byte) (int, error) {
	f.cfg = slices.Clone(p)
	return len(p), nil
}
func (f *fakeLSDisplay) Write(p []byte) (int, error) {
	f.wrote = append(f.wrote, slices.Clone(p))
	return len(p), nil
}
func (f *fakeLSDisplay) Close() error { return nil }

func TestLeakshieldScreenAndRestore(t *testing.T) {
	raw := make([]byte, lsScreenLen)
	raw[0], raw[1], raw[2+5], raw[2+3*LSScreenW+127] = lsScreenReport, 3, 0x81, 0x02 // three pixels
	_, cfgs := loadLSDisplayWrites(t)
	cur, saved := slices.Clone(cfgs[0]), slices.Clone(cfgs[len(cfgs)-1])
	for i := range cur {
		if i < 63 || i >= 533 {
			cur[i], saved[i] = 0x11, 0x22 // not the display's: a restore has to leave these
		}
	}
	cur[0], saved[0] = lsReport, lsReport
	lsConfig.seal(cur)
	lsConfig.seal(saved)
	f := &fakeLSDisplay{cfg: cur, screen: raw}
	l := &Leakshield{dev: f}
	im, page, err := l.Screen(4)
	if err != nil || page != 4 || len(f.wrote) != 1 {
		t.Fatalf("page %d, %v, %d commands", page, err, len(f.wrote))
	}
	lit := 0
	for _, v := range im.Pix {
		if v > 0 {
			lit++
		}
	}
	if lit != 3 || im.GrayAt(5, 0).Y == 0 || im.GrayAt(5, 7).Y == 0 || im.GrayAt(127, 25).Y == 0 {
		t.Errorf("%d pixels lit, or in the wrong places", lit)
	}
	if _, err := l.RestoreDisplay(saved); err != nil {
		t.Fatal(err)
	}
	for i := 1; i < lsOffCRC; i++ {
		owned := i >= 63 && i <= 66 || i >= 73 && i < 533
		want := cur[i]
		if owned {
			want = saved[i]
		} else if i == lsOffDispFlags {
			want = cur[i]&^lsDispFlags | saved[i]&lsDispFlags
		}
		if f.cfg[i] != want {
			t.Fatalf("byte %d is %02x, want %02x", i, f.cfg[i], want)
		}
	}
}

func init() { lsSettle, lsQuiet = 0, 0 } // no waiting in tests

// pacedLS notes when each transfer went out.
type pacedLS struct {
	*fakeLSBoth
	at map[string]time.Time
}

func (p *pacedLS) GetFeatureReport(b []byte) (int, error) {
	if b[0] == lsScreenReport {
		p.at["picture"] = time.Now()
		b[1] = 0
		return lsScreenLen, nil
	}
	return p.fakeLSBoth.GetFeatureReport(b)
}
func (p *pacedLS) SendFeatureReport(b []byte) (int, error) {
	p.at["write"] = time.Now()
	return p.fakeLSBoth.SendFeatureReport(b)
}
func (p *pacedLS) Write(b []byte) (int, error) {
	p.at["save"] = time.Now()
	return p.fakeLSBoth.Write(b)
}

// A change is saved a moment after it's written, and the next request waits.
func TestLeakshieldPace(t *testing.T) {
	lsSettle, lsQuiet = 30*time.Millisecond, 80*time.Millisecond
	t.Cleanup(func() { lsSettle, lsQuiet = 0, 0 })
	f, _ := fakeLSTexts()
	p := &pacedLS{f, map[string]time.Time{}}
	l := &Leakshield{dev: p}
	if _, err := l.SetDisplay([]string{"page-time=5"}); err != nil {
		t.Fatal(err)
	}
	if d := p.at["save"].Sub(p.at["write"]); d < lsSettle {
		t.Errorf("saved after %v", d)
	}
	saved := p.at["save"]
	if _, _, err := l.Screen(0); err != nil {
		t.Fatal(err)
	}
	if d := p.at["picture"].Sub(saved); d < lsQuiet-5*time.Millisecond {
		t.Errorf("the picture was read %v after the save", d)
	}
	if err := l.SetText("flow", "Water"); err != nil {
		t.Fatal(err)
	}
	if d := p.at["save"].Sub(p.at["write"]); d < lsSettle {
		t.Errorf("text saved after %v", d)
	}
}

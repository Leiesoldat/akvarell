package aqua

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"slices"
	"strings"
	"testing"
)

// shape is a picture as text, one line per row.
func shape(im *image.Gray) string {
	var b strings.Builder
	for y := range im.Bounds().Dy() {
		for x := range im.Bounds().Dx() {
			b.WriteByte(" #"[min(im.GrayAt(x, y).Y, 1)])
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func TestLeakshieldSetPicture(t *testing.T) {
	old := fwPluginDir
	fwPluginDir = t.TempDir()
	t.Cleanup(func() { fwPluginDir = old })
	f, _ := fakeLSTexts()
	for i := lsOffIcons + 2; i < lsOffIcons+len(LSIcons)*lsIconLen; i += 3 {
		f.texts[i] &= 0x7f // an icon has no 24th row
	}
	lsTexts.seal(f.texts)
	l := &Leakshield{dev: f}
	before, err := l.Texts()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LSOriginal("fan"); err == nil {
		t.Error("an original before any change")
	}

	for _, name := range []string{"pump", LSLogo} { // the last icon, then the logo
		_, w, h, _ := lsPictureAt(name)
		im := image.NewGray(image.Rect(0, 0, w, h))
		for _, p := range [][2]int{{0, 0}, {w - 1, 0}, {3, 9}, {0, h - 1}, {w - 1, h - 1}} {
			im.SetGray(p[0], p[1], color.Gray{Y: 255})
		}
		if err := l.SetPicture(name, im); err != nil {
			t.Fatal(err)
		}
		rep, err := l.Texts()
		if err != nil {
			t.Fatal(err)
		}
		got, _ := LSPicture(rep, name)
		if shape(got) != shape(im) {
			t.Errorf("%s reads back as\n%s", name, shape(got))
		}
	}
	rep, _ := l.Texts()
	pump, _, _, _ := lsPictureAt("pump")
	for i := range rep[:lsBigReport-2] {
		logo := i >= lsOffLogo && i < lsOffLogo+LSScreenW*8
		if rep[i] != before[i] && !logo && i < pump {
			t.Fatalf("byte %d changed", i)
		}
	}

	// The originals are the ones from before the first change, not the second.
	kept, err := LSOriginals()
	if err != nil || !slices.Equal(kept, before) {
		t.Fatalf("kept other pictures (%v)", err)
	}
	for _, name := range []string{"pump", LSLogo} {
		im, err := LSOriginal(name)
		if err == nil {
			err = l.SetPicture(name, im)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if rep, _ := l.Texts(); !slices.Equal(rep, before) {
		t.Error("not as before with the originals back")
	}

	if err := l.SetPicture("fan", image.NewGray(image.Rect(0, 0, 24, 23))); err == nil {
		t.Error("a wrong size was accepted")
	}
	if err := l.SetPicture("nosuch", image.NewGray(image.Rect(0, 0, 23, 23))); err == nil {
		t.Error("an unknown name was accepted")
	}
}

// Without the originals kept, nothing is changed.
func TestLeakshieldPictureNeedsOriginals(t *testing.T) {
	old := fwPluginDir
	fwPluginDir = t.TempDir() + "/missing"
	t.Cleanup(func() { fwPluginDir = old })
	f, _ := fakeLSTexts()
	l := &Leakshield{dev: f}
	before, _ := l.Texts()
	im := image.NewGray(image.Rect(0, 0, 23, 23))
	for i := range im.Pix {
		im.Pix[i] = 255
	}
	if err := l.SetPicture("fan", im); err == nil {
		t.Error("changed without keeping the originals")
	}
	if rep, _ := l.Texts(); !slices.Equal(rep, before) {
		t.Error("the LEAKSHIELD was written")
	}
}

func TestReadPicture(t *testing.T) {
	read := func(im image.Image, w, h int) *image.Gray {
		t.Helper()
		var b bytes.Buffer
		if err := png.Encode(&b, im); err != nil {
			t.Fatal(err)
		}
		out, err := ReadPicture(bytes.NewReader(b.Bytes()), w, h)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	// A filled circle's bounding half, drawn dark or light on nothing: lit where it's drawn.
	for _, c := range []color.Color{color.Black, color.White, color.NRGBA{0, 0, 120, 255}} {
		im := image.NewNRGBA(image.Rect(0, 0, 230, 230))
		for x := range 100 {
			for y := range 230 {
				im.Set(x, y, c)
			}
		}
		got := Lit(read(im, 23, 23), 50, false)
		if got.GrayAt(9, 22).Y == 0 || got.GrayAt(10, 0).Y != 0 {
			t.Errorf("%v:\n%s", c, shape(got))
		}
	}
	// In its proportions, in the middle; white on black as it is, and inverted.
	wide := image.NewGray(image.Rect(0, 0, 400, 100))
	for i := range wide.Pix {
		wide.Pix[i] = 255
	}
	got := read(wide, 128, 64)
	lit := Lit(got, 50, false)
	if lit.GrayAt(0, 15).Y != 0 || lit.GrayAt(0, 16).Y == 0 || lit.GrayAt(127, 47).Y == 0 || lit.GrayAt(127, 48).Y != 0 {
		t.Errorf("\n%s", shape(lit))
	}
	if inv := Lit(got, 50, true); inv.GrayAt(0, 15).Y == 0 || inv.GrayAt(0, 16).Y != 0 {
		t.Error("not inverted")
	}
	// Exactly the right size: pixel for pixel. Smaller: whole pixels only.
	dot := image.NewGray(image.Rect(0, 0, 23, 23))
	dot.SetGray(22, 3, color.Gray{Y: 255})
	if s := shape(read(dot, 23, 23)); s != shape(dot) {
		t.Errorf("\n%s", s)
	}
	small := image.NewGray(image.Rect(0, 0, 10, 10))
	small.SetGray(0, 0, color.Gray{Y: 255})
	if s := shape(read(small, 23, 23)); strings.Count(s, "#") != 4 || !strings.Contains(s, "\n ##") {
		t.Errorf("\n%s", s)
	}
	if _, err := ReadPicture(strings.NewReader("no image"), 23, 23); err == nil {
		t.Error("text was read as an image")
	}
	// A header that says 60000x60000 mustn't be unpacked.
	var b bytes.Buffer
	_ = png.Encode(&b, dot)
	huge := b.Bytes()
	copy(huge[16:], []byte{0, 0, 0xea, 0x60, 0, 0, 0xea, 0x60})
	if _, err := ReadPicture(bytes.NewReader(huge), 23, 23); err == nil {
		t.Error("a huge image was read")
	}
}

func TestD5Electrical(t *testing.T) {
	old := hwmonRoot
	hwmonRoot = t.TempDir()
	t.Cleanup(func() { hwmonRoot = old })
	dir := hwmonRoot + "/hwmon3"
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]string{"name": "d5next",
		"power1_label": "Pump power", "power1_input": "3120000", "power2_label": "Fan power", "power2_input": "50000",
		"in0_label": "Pump voltage", "in0_input": "12080", "in1_label": "Fan voltage", "in1_input": "11900", "in2_label": "+5V voltage", "in2_input": "5010",
		"curr1_label": "Pump current", "curr1_input": "258", "curr2_label": "Fan current", "curr2_input": "4",
		"fan1_label": "Pump speed", "fan1_input": "2400"} {
		if err := os.WriteFile(dir+"/"+name, []byte(v+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]float64{"pumpwatts": 3.12, "fanwatts": 0.05, "fanvolts": 11.9, "pumpamps": 258, "fanamps": 4}
	for _, r := range D5Electrical {
		if got := r.Read(); got != want[r.Name] {
			t.Errorf("%s: %v, want %v", r.Name, got, want[r.Name])
		}
	}
}

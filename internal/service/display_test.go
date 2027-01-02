package service

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"slices"
	"strings"
	"testing"

	"akvarell/internal/aqua"
)

type fakeDisplay struct {
	calls []string
	texts []byte
}

func (f *fakeDisplay) did(s string) { f.calls = append(f.calls, s) }
func (f *fakeDisplay) Config() ([]byte, error) {
	f.did("config")
	return make([]byte, 809), nil // long enough for either device
}
func (f *fakeDisplay) Texts() ([]byte, error) {
	if f.texts == nil {
		return nil, errors.New("not here")
	}
	return f.texts, nil
}
func (f *fakeDisplay) SetDisplay(c []string) ([]byte, error) {
	f.did("display " + strings.Join(c, " "))
	return make([]byte, 809), nil
}
func (f *fakeDisplay) SetPage(n int, c []string) ([]byte, error) {
	f.did("page " + strings.Join(c, " "))
	cfg := make([]byte, 809)
	aqua.LSPage(cfg, n)[0] = 1
	return cfg, nil
}
func (f *fakeDisplay) SetText(name, text string) error { f.did(name + "=" + text); return nil }
func (f *fakeDisplay) SetPicture(name string, im *image.Gray) error {
	f.did(fmt.Sprintf("%s %dx%d %d", name, im.Bounds().Dx(), im.Bounds().Dy(), im.GrayAt(1, 1).Y))
	return nil
}
func (f *fakeDisplay) Screen(n int) (*image.Gray, int, error) {
	im := image.NewGray(image.Rect(0, 0, 128, 64))
	im.SetGray(0, 0, color.Gray{Y: 255})
	im.SetGray(9, 1, color.Gray{Y: 255})
	return im, 3, nil
}

func TestLeakshieldDisplayRequests(t *testing.T) {
	f := &fakeDisplay{texts: make([]byte, 3091)}
	copy(f.texts[1:], "Pressure")
	f.texts[1985+3] = 0x02 // the first icon's second column, second row

	r := lsDisplay(f, uiRequest{Op: "display"}, "")
	if !r.OK || len(r.Display.Pages) != 10 || len(r.Display.Templates) != 14 || r.Display.Texts[0] != (uiDisplayText{"pressure", "Pressure"}) {
		t.Fatalf("%+v", r)
	}
	if ic := r.Display.Icons[0]; ic.Name != "fan" || ic.W != 23 || !strings.HasPrefix(ic.Pixels, "000000400000") {
		t.Errorf("icon %+v", ic)
	}
	if b := r.Display.Settings[0]; b.Name != "brightness" || !slices.Equal(b.Choices, []string{"maximum", "medium", "low"}) {
		t.Errorf("%+v", b)
	}

	r = lsDisplay(f, uiRequest{Op: "display", Page: 4, Changes: []string{"template=chart"}}, "")
	if !r.OK || r.Display.Pages[3]["template"] != "chart" || r.Display.Texts != nil {
		t.Errorf("page change: %+v", r)
	}
	lsDisplay(f, uiRequest{Op: "display", Changes: []string{"rotate=on"}}, "")
	lsDisplay(f, uiRequest{Op: "display_text", Name: "flow", Text: "Water"}, "")
	if want := []string{"config", "page template=chart", "display rotate=on", "flow=Water", "config"}; !slices.Equal(f.calls, want) {
		t.Errorf("did %q", f.calls)
	}

	r = lsDisplay(f, uiRequest{Op: "display_screen"}, "")
	if r.Screen == nil || r.Screen.Page != 3 || len(r.Screen.Pixels) != 2048 || r.Screen.Pixels[:2] != "80" || r.Screen.Pixels[32:36] != "0040" {
		t.Errorf("screen %+v", r.Screen)
	}

	f.texts = nil // a LEAKSHIELD that doesn't return them
	if r := lsDisplay(f, uiRequest{Op: "display"}, ""); !r.OK || r.Display.Texts != nil {
		t.Errorf("without texts: %+v", r)
	}
}

func TestLeakshieldPictureRequests(t *testing.T) {
	f := &fakeDisplay{texts: make([]byte, 3091)}
	f.texts[961] = 0x01 // the logo's first pixel
	r := lsDisplay(f, uiRequest{Op: "display"}, "")
	if l := r.Display.Logo; l == nil || l.Name != "logo" || l.W != 128 || l.H != 64 || l.Pixels[:4] != "8000" || len(r.Display.Icons) != 16 {
		t.Fatalf("logo %+v", r.Display.Logo)
	}

	im := image.NewGray(image.Rect(0, 0, 23, 23))
	im.SetGray(1, 1, color.Gray{Y: 200})
	var file bytes.Buffer
	if err := png.Encode(&file, im); err != nil {
		t.Fatal(err)
	}
	r = lsDisplay(f, uiRequest{Op: "display_image", Name: "fan", Image: file.Bytes()}, "")
	if g := r.Gray; g == nil || len(g.Pixels) != 2*23*23 || g.Pixels[48:50] != "c8" {
		t.Errorf("%+v %+v", r, r.Gray)
	}
	f.calls = nil
	pixels := picture("", im).Pixels
	if r = lsDisplay(f, uiRequest{Op: "display_picture", Name: "fan", Pixels: pixels}, ""); !r.OK || r.Display.Icons == nil || f.calls[0] != "fan 23x23 255" {
		t.Errorf("%+v, did %q", r, f.calls)
	}
	f.calls = nil
	for _, bad := range []uiRequest{
		{Op: "display_image", Name: "fan", Image: []byte("text")}, {Op: "display_image", Name: "x", Image: file.Bytes()},
		{Op: "display_picture", Name: "logo", Pixels: pixels}, {Op: "display_picture", Name: "x", Pixels: pixels}, {Op: "display_picture", Name: "fan"},
	} {
		if lsDisplay(f, bad, "").OK || f.calls != nil {
			t.Errorf("%s %s accepted, did %q", bad.Op, bad.Name, f.calls)
		}
	}
}

func TestReadLine(t *testing.T) {
	r := bufio.NewReaderSize(strings.NewReader(strings.Repeat("a", 50)+"\nbb\n"+strings.Repeat("c", 100)), 16)
	for _, want := range []int{51, 3} {
		if l, err := readLine(r, 60); err != nil || len(l) != want {
			t.Errorf("%q, %v", l, err)
		}
	}
	if _, err := readLine(r, 60); !errors.Is(err, errTooLarge) {
		t.Errorf("%v", err)
	}
}

func TestD5DisplayRequests(t *testing.T) {
	f := &fakeDisplay{}
	r := d5Display(f, uiRequest{Op: "display", Changes: []string{"rotate=on"}}, "")
	if !r.OK || len(r.Display.Sources) != 16 || len(r.Display.Pages) != 0 || f.calls[0] != "display rotate=on" {
		t.Errorf("%+v, did %q", r, f.calls)
	}
	for _, op := range []uiRequest{{Op: "display_screen"}, {Op: "display_text"}, {Op: "display", Page: 1}} {
		if d5Display(f, op, "").OK {
			t.Errorf("%+v accepted", op)
		}
	}
	if s := (&Server{}); s.display(uiRequest{Op: "display", Device: "farbwerk"}).OK || s.display(uiRequest{Op: "display", Device: "d5next"}).OK {
		t.Error("a device without a display, or not connected")
	}
	var out bytes.Buffer
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	s := &Server{} // nothing connected: everything fails
	for range 3 {
		s.display(uiRequest{Op: "display_screen", Device: "leakshield"})
	}
	s.display(uiRequest{Op: "display", Device: "leakshield", Changes: []string{"page-time=5"}})
	if n := strings.Count(out.String(), "\n"); n != 2 || !strings.Contains(out.String(), "page-time=5 failed") {
		t.Errorf("logged:\n%s", out.String())
	}
}

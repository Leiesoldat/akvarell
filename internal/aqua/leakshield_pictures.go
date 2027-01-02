package aqua

// Own icons and an own logo on the LEAKSHIELD's display. They're in the same report as its texts
// (leakshield_texts.go). Before the first change the report is kept in the plugin's folder, so the
// pictures that were on the LEAKSHIELD can be put back: they're Aqua Computer's and not shipped
// with Akvarell.

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // the formats ReadPicture takes
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
)

const (
	lsOffLogo = 961
	// LSLogo is the logo's name, next to those in LSIcons. It's as large as the display.
	LSLogo = "logo"

	// pictureMaxPixels keeps a small file from taking up gigabytes once it's unpacked.
	pictureMaxPixels = 16 << 20
)

// LSPictures are the names of every picture that can be changed.
func LSPictures() []string { return append([]string{LSLogo}, LSIcons...) }

// lsPictureAt is where the picture is in the report, and its size. Both kinds are stored column by
// column, the lowest bit on top.
func lsPictureAt(name string) (off, w, h int, err error) {
	if name == LSLogo {
		return lsOffLogo, LSScreenW, LSScreenH, nil
	}
	i := slices.Index(LSIcons, name)
	if i < 0 {
		return 0, 0, 0, fmt.Errorf("no icon %q", name)
	}
	return lsOffIcons + i*lsIconLen, LSIconSize, LSIconSize, nil
}

// LSPictureSize is the picture's width and height.
func LSPictureSize(name string) (w, h int, err error) {
	_, w, h, err = lsPictureAt(name)
	return w, h, err
}

// LSPicture is the logo or an icon in the report from Texts.
func LSPicture(rep []byte, name string) (*image.Gray, error) {
	off, w, h, err := lsPictureAt(name)
	if err != nil {
		return nil, err
	}
	col := (h + 7) / 8
	im := image.NewGray(image.Rect(0, 0, w, h))
	for x := range w {
		for y := range h {
			if rep[off+x*col+y/8]>>(y%8)&1 != 0 {
				im.SetGray(x, y, color.Gray{Y: 255})
			}
		}
	}
	return im, nil
}

func lsPutPicture(rep []byte, name string, im *image.Gray) error {
	off, w, h, err := lsPictureAt(name)
	if err != nil {
		return err
	}
	if im.Bounds() != image.Rect(0, 0, w, h) {
		return fmt.Errorf("%s has %dx%d pixels, not %dx%d", name, w, h, im.Bounds().Dx(), im.Bounds().Dy())
	}
	col := (h + 7) / 8
	clear(rep[off : off+w*col])
	for x := range w {
		for y := range h {
			if im.GrayAt(x, y).Y > 0 {
				rep[off+x*col+y/8] |= 1 << (y % 8)
			}
		}
	}
	return nil
}

// SetPicture changes the logo or an icon, on every page that shows it. Every pixel that isn't
// black is lit.
func (l *Leakshield) SetPicture(name string, im *image.Gray) error {
	return l.editTexts(func(rep []byte) error {
		before := slices.Clone(rep)
		if err := lsPutPicture(rep, name, im); err != nil {
			return err
		}
		if bytes.Equal(before, rep) {
			return nil
		}
		return keepLSOriginals(before)
	})
}

func lsOriginalsPath() string { return filepath.Join(fwPluginDir, "leakshield-pictures.bin") }

// keepLSOriginals saves the report unless one was saved before.
func keepLSOriginals(rep []byte) error {
	if _, err := LSOriginals(); err == nil {
		return nil
	}
	path := lsOriginalsPath()
	err := os.WriteFile(path+".new", rep, 0o644)
	if err == nil {
		err = os.Rename(path+".new", path)
	}
	if err != nil {
		return fmt.Errorf("nothing was changed, since the original pictures couldn't be saved first: %w", err)
	}
	return nil
}

// LSOriginals is the report with the pictures from before Akvarell's first change of one. The
// error is fs.ErrNotExist if none was changed.
func LSOriginals() ([]byte, error) {
	rep, err := os.ReadFile(lsOriginalsPath())
	if err != nil {
		return nil, err
	}
	return rep, lsTexts.check(rep, len(rep), "")
}

// LSOriginal is a picture as it was before Akvarell changed any.
func LSOriginal(name string) (*image.Gray, error) {
	rep, err := LSOriginals()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errors.New("no icon or logo was changed with Akvarell yet, so they're all the original ones")
	}
	if err != nil {
		return nil, err
	}
	return LSPicture(rep, name)
}

// ReadPicture reads an image file and fits it into w x h pixels, in its own proportions and in the
// middle. The result's brightness says how far a pixel should be lit (see Lit). A drawing on a
// transparent background is lit where it's drawn, whether it's a dark or a light one.
func ReadPicture(r io.ReadSeeker, w, h int) (*image.Gray, error) {
	cfg, _, err := image.DecodeConfig(r)
	if errors.Is(err, image.ErrFormat) {
		return nil, errors.New("this isn't a PNG, JPEG or GIF image")
	}
	if err != nil {
		return nil, fmt.Errorf("the image can't be read: %w", err)
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > pictureMaxPixels/cfg.Height {
		return nil, fmt.Errorf("the image is too large: %dx%d pixels", cfg.Width, cfg.Height)
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	im, _, err := image.Decode(r)
	if err != nil {
		return nil, fmt.Errorf("the image can't be read: %w", err)
	}
	return fitPicture(im, w, h), nil
}

// fitPicture averages the pixels of im that end up in one of the result's. A small image is only
// enlarged by whole numbers, so its pixels stay even.
func fitPicture(im image.Image, w, h int) *image.Gray {
	b := im.Bounds()
	scale := math.Min(float64(w)/float64(b.Dx()), float64(h)/float64(b.Dy()))
	if scale > 1 {
		scale = math.Floor(scale)
	}
	size := func(n, most int) int { return min(max(int(math.Round(float64(n)*scale)), 1), most) }
	fw, fh := size(b.Dx(), w), size(b.Dy(), h)
	light := make([]float64, fw*fh) // brightness times opacity
	solid := make([]float64, fw*fh) // opacity
	xs, ys := shares(b.Dx(), fw), shares(b.Dy(), fh)
	for y, toY := range ys {
		for x, toX := range xs {
			r, g, bl, a := im.At(b.Min.X+x, b.Min.Y+y).RGBA() // already times the opacity
			if a == 0 {
				continue
			}
			l := (0.299*float64(r) + 0.587*float64(g) + 0.114*float64(bl)) / 0xffff
			for _, ty := range toY {
				for _, tx := range toX {
					i, part := ty.to*fw+tx.to, ty.part*tx.part
					light[i] += l * part
					solid[i] += float64(a) / 0xffff * part
				}
			}
		}
	}
	var sumLight, sumSolid float64
	for i := range light {
		sumLight += light[i]
		sumSolid += solid[i]
	}
	dark := sumSolid < float64(len(solid))*0.999 && sumLight < sumSolid/2
	out := image.NewGray(image.Rect(0, 0, w, h))
	for i, l := range light {
		if dark {
			l = solid[i] - l
		}
		out.SetGray((w-fw)/2+i%fw, (h-fh)/2+i/fw, color.Gray{Y: uint8(math.Round(255 * min(max(l, 0), 1)))})
	}
	return out
}

type share struct {
	to   int
	part float64
}

// shares says for each of from pixels which of the to pixels it ends up in, and how much of that
// pixel it fills.
func shares(from, to int) [][]share {
	out := make([][]share, from)
	scale := float64(to) / float64(from)
	for i := range out {
		left, right := float64(i)*scale, float64(i+1)*scale
		for t := int(left); t < to && float64(t) < right; t++ {
			if part := min(right, float64(t+1)) - max(left, float64(t)); part > 1e-9 {
				out[i] = append(out[i], share{t, part})
			}
		}
	}
	return out
}

// Lit makes a picture of ReadPicture's black and white: lit from this brightness on (1 to 100 %),
// or the other way round.
func Lit(im *image.Gray, from int, invert bool) *image.Gray {
	out := image.NewGray(im.Bounds())
	for i, v := range im.Pix {
		if (int(v)*100 >= from*255) != invert {
			out.Pix[i] = 255
		}
	}
	return out
}

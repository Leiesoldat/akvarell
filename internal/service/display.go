package service

// The devices' displays in the settings window and on the plugin page: "display" reads or changes
// one, "display_text" renames one of the LEAKSHIELD's texts, "display_screen" is what the
// LEAKSHIELD's display shows now. "display_image" fits an image file to an icon or the logo without
// changing anything, "display_picture" changes one. The settings are read from the device each time and written to it
// at once; none are in config.json.

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"image"
	"log"
	"strings"
	"sync"

	"akvarell/internal/aqua"
)

// uiDisplay answers "display" and "display_text".
type uiDisplay struct {
	Settings []uiDisplaySetting `json:"settings"`
	// Pages are the LEAKSHIELD's ten, each with every setting by name, also those its template
	// doesn't show.
	Pages     []map[string]string `json:"pages,omitempty"`
	Templates []uiTemplate        `json:"templates,omitempty"`
	Sources   []string            `json:"sources"`
	// Texts and Icons are left out of the answer to a change, which doesn't touch them, and
	// empty if the LEAKSHIELD doesn't return them.
	Texts []uiDisplayText `json:"texts,omitempty"`
	Icons []uiPicture     `json:"icons,omitempty"`
	Logo  *uiPicture      `json:"logo,omitempty"`
	// Originals are the icons and the logo from before the first change, empty until then.
	Originals []uiPicture `json:"originals,omitempty"`
}

type uiDisplaySetting struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	// Choices are what it can be set to; none: a number.
	Choices []string `json:"choices,omitempty"`
}

// uiTemplate says how many of a page's texts, icons and sources its template shows.
type uiTemplate struct {
	Name    string `json:"name"`
	Label   string `json:"label"`
	Texts   int    `json:"texts"`
	Icons   int    `json:"icons"`
	Sources int    `json:"sources"`
	Limits  bool   `json:"limits"`
}

type uiDisplayText struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// picturePixels is the other way round: uiPicture's pixels for a picture of this size.
func picturePixels(pixels string, w, h int) (*image.Gray, error) {
	row := (w + 7) / 8
	bits, err := hex.DecodeString(pixels)
	if err != nil || len(bits) != row*h {
		return nil, fmt.Errorf("these aren't the pixels of a picture of %dx%d", w, h)
	}
	im := image.NewGray(image.Rect(0, 0, w, h))
	for i := range im.Pix {
		if x, y := i%w, i/w; bits[y*row+x/8]&(0x80>>(x%8)) != 0 {
			im.Pix[i] = 255
		}
	}
	return im, nil
}

// uiPicture is black and white: rows from the top, each starting on a new byte, the leftmost
// pixel in the highest bit.
type uiPicture struct {
	Name   string `json:"name,omitempty"`
	W      int    `json:"w"`
	H      int    `json:"h"`
	Pixels string `json:"pixels"` // hex
}

type uiScreen struct {
	Page int `json:"page"`
	uiPicture
}

func picture(name string, im *image.Gray) uiPicture {
	b := im.Bounds()
	row := (b.Dx() + 7) / 8
	bits := make([]byte, row*b.Dy())
	for y := range b.Dy() {
		for x := range b.Dx() {
			if im.GrayAt(x, y).Y > 0 {
				bits[y*row+x/8] |= 0x80 >> (x % 8)
			}
		}
	}
	return uiPicture{Name: name, W: b.Dx(), H: b.Dy(), Pixels: hex.EncodeToString(bits)}
}

func displaySettings(list []aqua.DisplaySetting, cfg []byte) []uiDisplaySetting {
	var out []uiDisplaySetting
	for _, s := range list {
		u := uiDisplaySetting{Name: s.Name, Value: s.Get(cfg)}
		if strings.Contains(s.Values, "|") {
			u.Choices = strings.Split(s.Values, "|")
		}
		out = append(out, u)
	}
	return out
}

func d5DisplayReply(cfg []byte) *uiDisplay {
	return &uiDisplay{Settings: displaySettings(aqua.D5DisplaySettings, cfg), Sources: aqua.D5ChartSources}
}

func lsDisplayReply(cfg, texts []byte) *uiDisplay {
	d := &uiDisplay{Settings: displaySettings(aqua.LSDisplaySettings, cfg), Sources: aqua.LSSources}
	for n := 1; n <= aqua.LSPages; n++ {
		page := map[string]string{}
		for _, s := range aqua.LSPageSettings {
			page[s.Name] = s.Get(aqua.LSPage(cfg, n))
		}
		d.Pages = append(d.Pages, page)
	}
	for _, t := range aqua.LSTemplates {
		d.Templates = append(d.Templates, uiTemplate{t.Name, t.Label, t.Texts, t.Icons, t.Sources, t.Limits})
	}
	if texts != nil {
		for i, name := range aqua.LSTexts {
			d.Texts = append(d.Texts, uiDisplayText{name, aqua.LSText(texts, i)})
		}
		all := lsPictures(texts)
		d.Logo, d.Icons = &all[0], all[1:]
		if originals, err := aqua.LSOriginals(); err == nil {
			d.Originals = lsPictures(originals)
		}
	}
	return d
}

// lsPictures are the logo and then the icons in the report.
func lsPictures(rep []byte) []uiPicture {
	var out []uiPicture
	for _, name := range aqua.LSPictures() {
		if im, err := aqua.LSPicture(rep, name); err == nil {
			out = append(out, picture(name, im))
		}
	}
	return out
}

// oneImage: an image takes up to 128 MB while it's read.
var oneImage sync.Mutex

func fitImage(name string, file []byte) (*uiPicture, error) {
	w, h, err := aqua.LSPictureSize(name)
	if err != nil {
		return nil, err
	}
	oneImage.Lock()
	defer oneImage.Unlock()
	im, err := aqua.ReadPicture(bytes.NewReader(file), w, h)
	if err != nil {
		return nil, err
	}
	return &uiPicture{Name: name, W: w, H: h, Pixels: hex.EncodeToString(im.Pix)}, nil
}

// lsDisplayDevice is the LEAKSHIELD (a fake in tests).
type lsDisplayDevice interface {
	Config() ([]byte, error)
	Texts() ([]byte, error)
	SetDisplay(changes []string) ([]byte, error)
	SetPage(n int, changes []string) ([]byte, error)
	SetText(name, text string) error
	SetPicture(name string, im *image.Gray) error
	Screen(n int) (*image.Gray, int, error)
}

// display answers a display request and logs what failed; the picture, which is asked for all the
// time, only when it stops coming.
func (s *Server) display(req uiRequest) uiResponse {
	r := s.answerDisplay(req)
	failed := r.Error != ""
	if req.Op == "display_screen" {
		if s.screenFailing.Swap(failed) == failed {
			return r
		}
	}
	if failed {
		what := req.Op
		if len(req.Changes) > 0 {
			what += " " + strings.Join(req.Changes, ", ")
		}
		log.Printf("%s: %s failed: %s", req.Device, what, r.Error)
	} else if req.Op == "display_screen" {
		log.Printf("%s: its display's picture can be read again", req.Device)
	}
	return r
}

func (s *Server) answerDisplay(req uiRequest) uiResponse {
	where := "in the settings window"
	if req.by == "page" {
		where = "on the Akvarell page"
	}
	switch req.Device {
	case "leakshield":
		if ls := s.getLS(); ls != nil {
			return lsDisplay(ls, req, where)
		}
		return uiResponse{Error: "The LEAKSHIELD isn't connected, or wasn't when the plugin started."}
	case "d5next":
		if d := s.getDev(); d != nil {
			return d5Display(d, req, where)
		}
		return uiResponse{Error: "The D5 Next isn't connected, or wasn't when the plugin started."}
	}
	return uiResponse{Error: fmt.Sprintf("no display on %q", req.Device)}
}

func d5Display(d interface {
	Config() ([]byte, error)
	SetDisplay(changes []string) ([]byte, error)
}, req uiRequest, where string) uiResponse {
	if req.Op != "display" || req.Page != 0 {
		return uiResponse{Error: "the D5 Next's display doesn't have that"}
	}
	var cfg []byte
	var err error
	if len(req.Changes) > 0 {
		if cfg, err = d.SetDisplay(req.Changes); err == nil {
			log.Printf("D5 Next: display changed %s: %s", where, strings.Join(req.Changes, ", "))
		}
	} else {
		cfg, err = d.Config()
	}
	if err != nil {
		return uiResponse{Error: err.Error()}
	}
	return uiResponse{OK: true, Display: d5DisplayReply(cfg)}
}

func lsDisplay(ls lsDisplayDevice, req uiRequest, where string) uiResponse {
	fail := func(err error) uiResponse { return uiResponse{Error: err.Error()} }
	switch req.Op {
	case "display_screen":
		im, page, err := ls.Screen(req.Page)
		if err != nil {
			return fail(err)
		}
		return uiResponse{OK: true, Screen: &uiScreen{page, picture("", im)}}
	case "display_image": // Gray has a byte for each pixel, its brightness
		gray, err := fitImage(req.Name, req.Image)
		if err != nil {
			return fail(err)
		}
		return uiResponse{OK: true, Gray: gray}
	case "display_picture":
		w, h, err := aqua.LSPictureSize(req.Name)
		if err != nil {
			return fail(err)
		}
		im, err := picturePixels(req.Pixels, w, h)
		if err != nil {
			return fail(err)
		}
		if err := ls.SetPicture(req.Name, im); err != nil {
			return fail(err)
		}
		log.Printf("LEAKSHIELD: display picture %s changed %s", req.Name, where)
	case "display_text":
		if err := ls.SetText(req.Name, req.Text); err != nil {
			return fail(err)
		}
		log.Printf("LEAKSHIELD: display text %s renamed %s to %q", req.Name, where, req.Text)
	}
	if len(req.Changes) > 0 {
		var cfg []byte
		var err error
		what := "display"
		if req.Page == 0 {
			cfg, err = ls.SetDisplay(req.Changes)
		} else {
			cfg, err = ls.SetPage(req.Page, req.Changes)
			what = fmt.Sprintf("display page %d", req.Page)
		}
		if err != nil {
			return fail(err)
		}
		log.Printf("LEAKSHIELD: %s changed %s: %s", what, where, strings.Join(req.Changes, ", "))
		return uiResponse{OK: true, Display: lsDisplayReply(cfg, nil)}
	}
	cfg, err := ls.Config()
	if err != nil {
		return fail(err)
	}
	texts, err := ls.Texts()
	if err != nil {
		log.Printf("LEAKSHIELD: its display's texts and icons can't be read: %v", err)
		texts = nil
	}
	return uiResponse{OK: true, Display: lsDisplayReply(cfg, texts)}
}

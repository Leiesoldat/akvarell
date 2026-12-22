package aqua

// Reopening a device that left the USB bus and came back: a USB reset, a replugged cable, a
// device that lost power for a moment. Its old HID handle then answers every request with
// "No such device" for good, so the plugin used to need a restart. Each device's handle is
// wrapped in a reopening, which on that error opens the device again (it comes back under a
// new path) and repeats the request once.

import (
	"errors"
	"log"
	"strings"
	"sync"
	"syscall"
	"time"
)

// hidDev is a device's HID handle (a *ghid.Device; a fake in tests).
type hidDev interface {
	GetFeatureReport(p []byte) (int, error)
	SendFeatureReport(p []byte) (int, error)
	Write(p []byte) (int, error)
	Close() error
}

// reopenEvery is how often a gone device is tried again at most (a request every second,
// like the Farbwerk's software sensors, mustn't enumerate the bus every second while the
// device stays away).
var reopenEvery = 2 * time.Second

type reopening struct {
	label   string
	open    func() (hidDev, error) // opens the device afresh
	mu      sync.Mutex
	dev     hidDev
	lastTry time.Time
	failing bool // the last reopen failed (logged once until it works)
}

func newReopening(label string, dev hidDev, open func() (hidDev, error)) *reopening {
	return &reopening{label: label, dev: dev, open: open}
}

// deviceGone reports whether err means the device has left the bus.
func deviceGone(err error) bool {
	return err != nil && (errors.Is(err, syscall.ENODEV) || strings.Contains(strings.ToLower(err.Error()), "no such device"))
}

func (r *reopening) current() hidDev {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.dev
}

// do runs fn on the handle; if the device was gone, reopens it and runs fn once more.
func (r *reopening) do(fn func(hidDev) (int, error)) (int, error) {
	dev := r.current()
	n, err := fn(dev)
	if !deviceGone(err) {
		return n, err
	}
	fresh, rerr := r.reopen(dev)
	if rerr != nil {
		return n, err
	}
	return fn(fresh)
}

func (r *reopening) reopen(old hidDev) (hidDev, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.dev != old {
		return r.dev, nil // reopened meanwhile by another request
	}
	if time.Since(r.lastTry) < reopenEvery {
		return nil, errors.New("tried recently")
	}
	r.lastTry = time.Now()
	dev, err := r.open()
	if err != nil {
		if !r.failing {
			log.Printf("%s: left the USB bus; can't open it again yet (%v)", r.label, err)
			r.failing = true
		}
		return nil, err
	}
	_ = r.dev.Close()
	r.dev, r.failing = dev, false
	log.Printf("%s: was off the USB bus; opened it again", r.label)
	return dev, nil
}

// Path is the current handle's hidraw node ("" if it doesn't know it), for the device's lock.
func (r *reopening) Path() string {
	if p, ok := r.current().(interface{ Path() string }); ok {
		return p.Path()
	}
	return ""
}

// take hands the handle over (for a throwaway device struct whose handle is reused).
func (r *reopening) take() hidDev {
	r.mu.Lock()
	defer r.mu.Unlock()
	d := r.dev
	r.dev = nil
	return d
}

func (r *reopening) GetFeatureReport(p []byte) (int, error) {
	return r.do(func(d hidDev) (int, error) { return d.GetFeatureReport(p) })
}

func (r *reopening) SendFeatureReport(p []byte) (int, error) {
	return r.do(func(d hidDev) (int, error) { return d.SendFeatureReport(p) })
}

func (r *reopening) Write(p []byte) (int, error) {
	return r.do(func(d hidDev) (int, error) { return d.Write(p) })
}

func (r *reopening) Close() error {
	if d := r.take(); d != nil {
		return d.Close()
	}
	return nil
}

// reopener returns an open function for newReopening that opens the device with openFn
// (one of the OpenX functions) and takes its handle; dev returns that device's handle.
func reopener[T any](openFn func() (*T, error), dev func(*T) hidDev) func() (hidDev, error) {
	return func() (hidDev, error) {
		t, err := openFn()
		if err != nil {
			return nil, err
		}
		h := dev(t)
		if r, ok := h.(*reopening); ok {
			h = r.take()
		}
		_ = hidExit() // the throwaway device's hidInit; the handle lives on in the original
		return h, nil
	}
}

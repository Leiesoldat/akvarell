package aqua

// A lock on each device shared between programs: the plugin and the Akvarell CLI (and anything
// else that takes it, such as CoolerControl if it settles on the same lock for issue #12) each
// read a device's config, change it and write it back. Two of them doing that at once can undo
// each other's change. So each read-modify-write takes an exclusive flock on the device's
// hidraw node for its whole length, on top of the in-process mutex.

import (
	"errors"
	"log"
	"os"
	"sync"
	"syscall"
	"time"
)

// devLockWait is how long a program waits for another one's lock before going ahead without
// it (logged): a program stuck while holding it mustn't stop the other from working.
var devLockWait = 5 * time.Second

// devLock is a device's lock: the in-process mutex, then the flock on its hidraw node. It's
// used like a sync.Mutex (Lock / Unlock).
type devLock struct {
	mu     sync.Mutex
	label  string
	path   func() string // the device's hidraw node now (it changes when the device is reopened)
	f      *os.File      // the open node while locked
	warned bool          // a lock failure was logged (once until it works again)
}

// Lock takes the device: other goroutines first, then other programs.
func (l *devLock) Lock() {
	l.mu.Lock()
	if l.path == nil {
		return
	}
	p := l.path()
	if p == "" {
		return
	}
	f, err := os.Open(p)
	if err != nil {
		l.warn("can't open %s to lock it (%v); going on without the lock", p, err)
		return
	}
	deadline := time.Now().Add(devLockWait)
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			l.f, l.warned = f, false
			return
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) || time.Now().After(deadline) {
			_ = f.Close()
			if errors.Is(err, syscall.EWOULDBLOCK) {
				l.warn("another program has held its lock for over %v; going on without it", devLockWait)
			} else {
				l.warn("can't lock %s (%v); going on without the lock", p, err)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Unlock releases the flock (closing the node releases it too) and the mutex.
func (l *devLock) Unlock() {
	if l.f != nil {
		_ = syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN)
		_ = l.f.Close()
		l.f = nil
	}
	l.mu.Unlock()
}

func (l *devLock) warn(format string, args ...any) {
	if l.warned {
		return
	}
	l.warned = true
	label := l.label
	if label == "" {
		label = "device"
	}
	log.Printf(label+": "+format, args...)
}

// pathDev is a HID handle that knows its hidraw node (for the lock) and the USB serial it was
// listed with ("" if none).
type pathDev struct {
	hidDev
	path   string
	serial string
}

func (p pathDev) Path() string { return p.path }

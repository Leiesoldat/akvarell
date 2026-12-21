package aqua

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Two programs (two devLocks on the same node) take turns: the second waits while the first
// holds the lock and gets it once it's released.
func TestDevLockShared(t *testing.T) {
	node := filepath.Join(t.TempDir(), "hidraw0")
	if err := os.WriteFile(node, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	a := &devLock{label: "a", path: func() string { return node }}
	b := &devLock{label: "b", path: func() string { return node }}
	a.Lock()
	got := make(chan time.Time, 1)
	go func() {
		b.Lock()
		got <- time.Now()
		b.Unlock()
	}()
	time.Sleep(100 * time.Millisecond)
	select {
	case <-got:
		t.Fatal("b took the lock while a held it")
	default:
	}
	released := time.Now()
	a.Unlock()
	select {
	case at := <-got:
		if at.Before(released) {
			t.Fatal("b got the lock before a released it")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("b never got the lock")
	}
}

// A lock held too long is given up on, so a stuck program can't stop the other.
func TestDevLockGivesUp(t *testing.T) {
	old := devLockWait
	devLockWait = 100 * time.Millisecond
	defer func() { devLockWait = old }()
	node := filepath.Join(t.TempDir(), "hidraw0")
	if err := os.WriteFile(node, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	a := &devLock{label: "a", path: func() string { return node }}
	b := &devLock{label: "b", path: func() string { return node }}
	a.Lock()
	defer a.Unlock()
	start := time.Now()
	b.Lock() // goes ahead without the flock after devLockWait
	b.Unlock()
	if d := time.Since(start); d < devLockWait || d > 2*time.Second {
		t.Fatalf("waited %v, want about %v", d, devLockWait)
	}
	if !b.warned {
		t.Error("giving up wasn't logged")
	}
}

// Without a node (a fake handle, or the device not found) it's just the mutex.
func TestDevLockNoNode(t *testing.T) {
	var l devLock
	l.Lock()
	l.Unlock()
	m := &devLock{path: func() string { return filepath.Join(t.TempDir(), "gone") }}
	m.Lock()
	m.Unlock()
}

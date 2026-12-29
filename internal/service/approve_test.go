package service

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"akvarell/internal/aqua"
)

func TestStartTime(t *testing.T) {
	rest := " S 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 987654 20 21"
	for _, name := range []string{"(akvarell-settin)", "(a b) S 1 2 (c)"} {
		if got, ok := startTime("42 " + name + rest); !ok || got != "987654" {
			t.Errorf("%s: %q %v", name, got, ok)
		}
	}
	for _, bad := range []string{"", "42 (x) S 1 2", "42 no parentheses"} {
		if got, ok := startTime(bad); ok {
			t.Errorf("%q: %q", bad, got)
		}
	}
}

func TestPeerOf(t *testing.T) {
	ln, err := net.Listen("unix", filepath.Join(t.TempDir(), "s"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() { _, _ = net.Dial("unix", ln.Addr().String()) }()
	c, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	p := peerOf(c)
	if p == nil || p.pid != os.Getpid() || p.uid != os.Getuid() || p.start == "" {
		t.Errorf("%+v", p)
	}
	if a, b := net.Pipe(); peerOf(a) != nil {
		t.Error("a peer without a socket")
	} else {
		_, _ = a.Close(), b.Close()
	}
}

func TestApproveNeedsAPeer(t *testing.T) {
	if err := approveAlarms(nil, []string{"x"}); err == nil {
		t.Error("approved for an unknown program")
	}
	if (uiRequest{by: "page"}).approver() != nil || (uiRequest{}).approver() == nil {
		t.Error("only the page's requests are approved already")
	}
}

// Every way pkcheck can end except 0 is a no.
func TestApprovalError(t *testing.T) {
	if err := approvalError(nil, ""); err != nil {
		t.Error(err)
	}
	for code, want := range map[string]string{"1": "wasn't accepted", "2": "no password dialog", "3": "was closed", "127": "isn't set up"} {
		err := approvalError(exec.Command("sh", "-c", "exit "+code).Run(), "Error: Action x is not registered")
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", code, err)
		}
	}
	if err := approvalError(exec.ErrNotFound, ""); err == nil || !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("no pkcheck: %v", err)
	}
	if err := approvalError(exec.Command("sh", "-c", "exit 9").Run(), "x"); err == nil {
		t.Error("an unknown answer counted as yes")
	}
}

// The installed action is the one asked for, wants a password every time, and shows the changes.
func TestPolicyFile(t *testing.T) {
	b, err := os.ReadFile("../../polkit/io.github.leiesoldat.akvarell.policy")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, `<action id="`+alarmAction+`">`) || !strings.Contains(s, "$(changes)</message>") {
		t.Error("another action, or no changes in its message")
	}
	if strings.Count(s, ">auth_admin</allow_") != 3 || strings.Count(s, "<allow_") != 3 {
		t.Error("not a password every time")
	}
}

// The settings socket's "set" can't leave a request for the page's relay in config.json, where a
// restore would need no password.
func TestSetCannotRequestARestore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	st := aqua.Settings{BackupRequest: &aqua.BackupOp{Action: "restore", File: "x"}}
	if got := New().handleUI(uiRequest{Op: "set", Settings: &st}, path); !got.OK {
		t.Fatal(got.Error)
	}
	if saved, err := aqua.LoadSettings(path); err != nil || saved.BackupRequest != nil {
		t.Errorf("%+v, %v", saved.BackupRequest, err)
	}
}

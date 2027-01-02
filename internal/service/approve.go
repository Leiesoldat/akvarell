package service

// Approval of changes to the LEAKSHIELD's alarms that come over the settings socket. Any program
// of the desktop user's can use that socket, so the plugin asks polkit, whose dialog (the
// desktop's own) shows the changes and wants an administrator's password. The plugin page doesn't
// need this: it's behind CoolerControl's sign-in.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// alarmAction is the action in polkit/io.github.leiesoldat.akvarell.policy.
const alarmAction = "io.github.leiesoldat.akvarell.leakshield-alarms"

// approvalTime is how long the password dialog may stay open. The settings window waits a little
// longer for the answer (plugin.rs).
const approvalTime = 2 * time.Minute

// uiPeer is the program at the other end of a settings socket connection, as the kernel knows it.
type uiPeer struct {
	pid   int
	uid   int
	start string // when the process started (clock ticks since boot): a pid alone can be reused
}

// peerOf identifies the program that opened c. It's nil if that can't be told, and nothing is
// approved then.
func peerOf(c net.Conn) *uiPeer {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return nil
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return nil
	}
	var cred *syscall.Ucred
	if cerr := raw.Control(func(fd uintptr) {
		cred, err = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); cerr != nil || err != nil || cred.Pid <= 0 {
		return nil
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", cred.Pid))
	if err != nil {
		return nil
	}
	start, ok := startTime(string(b))
	if !ok {
		return nil
	}
	return &uiPeer{pid: int(cred.Pid), uid: int(cred.Uid), start: start}
}

// startTime is field 22 of /proc/<pid>/stat. The program's name, field 2, is in parentheses and
// can hold spaces and parentheses itself, so the fields are counted from the last one.
func startTime(stat string) (string, bool) {
	i := strings.LastIndexByte(stat, ')')
	if i < 0 {
		return "", false
	}
	f := strings.Fields(stat[i+1:]) // from field 3 on
	if len(f) < 20 {
		return "", false
	}
	_, err := strconv.ParseUint(f[19], 10, 64)
	return f[19], err == nil
}

// approver asks for a password for changes; nil means they're approved.
type approver func(changes []string) error

var approving sync.Mutex // one password dialog at a time

// approveAlarms asks polkit, which asks the user, whether the program p may make these changes.
func approveAlarms(p *uiPeer, changes []string) error {
	if p == nil {
		return errors.New("the plugin can't tell which program is asking, so it can't ask for a password")
	}
	if !approving.TryLock() {
		return errors.New("a password dialog for the LEAKSHIELD's alarms is already open")
	}
	defer approving.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), approvalTime)
	defer cancel()
	cmd := exec.CommandContext(ctx, "pkcheck", "--action-id", alarmAction,
		"--process", fmt.Sprintf("%d,%s,%d", p.pid, p.start, p.uid),
		"--detail", "changes", strings.Join(changes, "; "), "--allow-user-interaction")
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return errors.New("no password was given in time")
	}
	return approvalError(err, string(out))
}

// approvalError explains pkcheck's answer: 0 is yes, and only that.
func approvalError(err error, out string) error {
	if err == nil {
		return nil
	}
	const other = "Change the alarms on the plugin page in CoolerControl, or with sudo /usr/local/bin/akvarell ls alarms set"
	var exit *exec.ExitError
	switch {
	case !errors.As(err, &exit):
		return fmt.Errorf("polkit isn't installed here (%w), so there's no password dialog. %s", err, other)
	case exit.ExitCode() == 1:
		return errors.New("the password wasn't accepted, or this user may not change the alarms")
	case exit.ExitCode() == 2:
		return errors.New("this session has no password dialog. " + other)
	case exit.ExitCode() == 3:
		return errors.New("the password dialog was closed")
	case strings.Contains(out, "is not registered"):
		return errors.New("Akvarell's password dialog isn't set up: run install.sh again, or restart the computer if you just did. " + other)
	}
	return fmt.Errorf("polkit couldn't ask for the password (%s). %s", strings.TrimSpace(out), other)
}

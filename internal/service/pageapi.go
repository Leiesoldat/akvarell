package service

// The plugin page's direct line to the plugin. CoolerControl's plugin data proxy passes the
// page's pluginFetch('/api') on to the local port the manifest's [proxy] names, for users
// signed in to CoolerControl. So the page works the same in CoolerControl's app, in a browser
// on another computer and on a machine without a desktop.
//
// It takes the settings socket's requests (see uisock.go) as POST /api, one JSON object each
// way, plus "readings", "log", "host", "open_window", "alarms" and "alarms_set". Every answer is HTTP 200, since pluginFetch hides
// the body of any other: failures are {"ok":false,"error":"..."}.
//
// Any program on the machine can connect to a local port, so connections are accepted only
// from root (coolercontrold runs as root) and the plugin's own user: the kernel says whose
// each one is.

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const pageMaxRequest = 1 << 20 // CoolerControl's own limit for a request

// uiHost is what the page needs to know about the machine it can't see itself.
type uiHost struct {
	Name string `json:"name"`
	// Desktop: the settings window's user is signed in to a graphical session, so a window
	// can open (absent if that can't be told).
	Desktop *bool `json:"desktop,omitempty"`
}

var (
	manifestSectionRe = regexp.MustCompile(`^\s*\[\s*([\w.-]+)\s*\]`)
	manifestPortRe    = regexp.MustCompile(`^\s*port\s*=\s*(\d+)\s*(#.*)?$`)
)

// PagePort reads the port from the [proxy] table of the manifest at path, the one place it's
// set, since CoolerControl reads it there too.
func PagePort(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	section := ""
	for _, line := range strings.Split(string(b), "\n") {
		if m := manifestSectionRe.FindStringSubmatch(line); m != nil {
			section = m[1]
		} else if m := manifestPortRe.FindStringSubmatch(line); m != nil && section == "proxy" {
			n, err := strconv.Atoi(m[1])
			if err != nil || n < 1024 || n > 65535 {
				return 0, fmt.Errorf("%s: proxy port %s isn't between 1024 and 65535", path, m[1])
			}
			return n, nil
		}
	}
	return 0, fmt.Errorf("%s has no [proxy] port", path)
}

// ServePage answers the plugin page on 127.0.0.1:port until the listener fails.
func (s *Server) ServePage(port int, settingsPath string) error {
	ln, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return err
	}
	return s.servePage(ln, settingsPath, peerAllowed)
}

func (s *Server) servePage(ln net.Listener, settingsPath string, allowed func(net.Conn) error) error {
	srv := &http.Server{
		Handler:           s.pageHandler(settingsPath),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	return srv.Serve(&checkedListener{Listener: ln, allowed: allowed})
}

// checkedListener drops connections allowed turns down before anything is read from them.
type checkedListener struct {
	net.Listener
	allowed func(net.Conn) error
	logged  time.Time
}

func (l *checkedListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		err = l.allowed(c)
		if err == nil {
			return c, nil
		}
		_ = c.Close()
		if time.Since(l.logged) > time.Minute { // a program that keeps trying can't fill the log
			l.logged = time.Now()
			log.Printf("plugin page: refused a connection: %v", err)
		}
	}
}

// peerAllowed lets root and the plugin's own user connect.
func peerAllowed(c net.Conn) error {
	uid, err := peerUID(c, "/proc/net/tcp")
	if err != nil {
		return err
	}
	if uid != 0 && uid != os.Geteuid() {
		return fmt.Errorf("it's from user %d, not from CoolerControl", uid)
	}
	return nil
}

// peerUID is the user at the other end of c, a connection within this machine, from the
// kernel's list of TCP sockets (table).
func peerUID(c net.Conn, table string) (int, error) {
	peer, err := netip.ParseAddrPort(c.RemoteAddr().String())
	if err != nil {
		return -1, err
	}
	own, err := netip.ParseAddrPort(c.LocalAddr().String())
	if err != nil {
		return -1, err
	}
	f, err := os.Open(table)
	if err != nil {
		return -1, err
	}
	defer f.Close()
	// The other end's own socket: its local address is our remote one.
	local, remote := procAddr(peer), procAddr(own)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		// sl local_address rem_address st tx:rx tr:when retrnsmt uid ...
		fs := strings.Fields(sc.Text())
		if len(fs) > 7 && fs[1] == local && fs[2] == remote {
			return strconv.Atoi(fs[7])
		}
	}
	if err := sc.Err(); err != nil {
		return -1, err
	}
	return -1, fmt.Errorf("can't tell whose the connection from %v is", peer)
}

// procAddr is a as /proc/net/tcp writes it: the address as a number in the machine's byte
// order, and the port, both in hex.
func procAddr(a netip.AddrPort) string {
	ip := a.Addr().Unmap().As4()
	return fmt.Sprintf("%08X:%04X", binary.NativeEndian.Uint32(ip[:]), a.Port())
}

func (s *Server) pageHandler(settingsPath string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(s.handlePageBody(http.MaxBytesReader(w, r.Body, pageMaxRequest), settingsPath))
	})
	return mux
}

func (s *Server) handlePageBody(body io.Reader, settingsPath string) uiResponse {
	b, err := io.ReadAll(body)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return uiResponse{Error: "request too large"}
	}
	if err != nil {
		return uiResponse{Error: "reading the request: " + err.Error()}
	}
	var req uiRequest
	if err := json.Unmarshal(b, &req); err != nil {
		return uiResponse{Error: "bad request: " + err.Error()}
	}
	return s.handlePage(req, settingsPath)
}

// handlePage answers the page's own requests and leaves the ones it shares with the settings
// window to handleUI.
func (s *Server) handlePage(req uiRequest, settingsPath string) uiResponse {
	owner := UIOwner(filepath.Dir(settingsPath)) // whose desktop the window opens on
	switch req.Op {
	case "readings": // polled while the page is open: only what's read without the devices' configs
		return uiResponse{OK: true, Readings: uiReadings(), SoftFed: uiSoftFed(), LSStatus: leakshieldStatus()}
	case "alarms", "alarms_set":
		ls := s.getLS()
		if ls == nil {
			return uiResponse{Error: "The LEAKSHIELD isn't connected, or wasn't when the plugin started."}
		}
		return alarmsReply(ls, req)
	case "log":
		return uiResponse{OK: true, Log: PluginLog.Lines(1000)}
	case "host":
		h := uiHost{Desktop: desktopSession(owner, run)}
		h.Name, _ = os.Hostname()
		return uiResponse{OK: true, Host: &h}
	case "open_window":
		return uiResponse{OK: true, Window: openWindowResult(
			func() error { return launchWindow(owner) },
			func() (string, []string) { return windowCopiesFor(owner) })}
	}
	req.by = "page"
	return s.handleUI(req, settingsPath)
}

// desktopSession reports whether uid is signed in to a graphical session on this machine
// (nil: can't tell). logind names a user's main session, the graphical one if there is one.
func desktopSession(uid int, run func(string, ...string) (string, error)) *bool {
	no, yes := false, true
	if uid < 0 {
		return &no // no user to open a window for
	}
	if _, err := user.LookupId(strconv.Itoa(uid)); err != nil {
		return &no
	}
	session, err := run("loginctl", "show-user", strconv.Itoa(uid), "--property=Display", "--value")
	if err != nil {
		if strings.Contains(session, "not logged in") || strings.Contains(session, "No user") {
			return &no
		}
		return nil // no logind here
	}
	if session == "" {
		return &no
	}
	kind, err := run("loginctl", "show-session", session, "--property=Type", "--value")
	if err != nil {
		return nil
	}
	if slices.Contains([]string{"wayland", "x11", "mir"}, kind) {
		return &yes
	}
	return &no
}

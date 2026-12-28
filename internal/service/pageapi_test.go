package service

import (
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"encoding/json"

	"akvarell/internal/aqua"
)

func startPage(t *testing.T, config string, allowed func(net.Conn) error) (url, path string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() { _ = New().servePage(ln, path, allowed) }()
	return "http://" + ln.Addr().String(), path
}

func pageCall(t *testing.T, url, body string) uiResponse {
	t.Helper()
	res, err := http.Post(url+"/api", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	// pluginFetch hands the page nothing but null for any other status.
	if res.StatusCode != http.StatusOK {
		t.Fatalf("%s: status %d", body, res.StatusCode)
	}
	b, _ := io.ReadAll(res.Body)
	var out uiResponse
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("%s: %v in %s", body, err, b)
	}
	return out
}

func TestPageAPI(t *testing.T) {
	// The real check: this test's own connections come from the plugin's own user.
	url, path := startPage(t, `{"sensor":{"d5pump":[20,70]}}`, peerAllowed)

	got := pageCall(t, url, `{"op":"get"}`)
	if !got.OK || got.Settings == nil || got.Settings.Sensor["d5pump"] != [2]float64{20, 70} {
		t.Fatalf("get: %+v", got)
	}
	if r := pageCall(t, url, `{"op":"readings"}`); !r.OK || r.Settings != nil || r.Readings["cputemp"].Label == "" {
		t.Fatalf("readings: %+v", r)
	}
	if r := pageCall(t, url, `{"op":"set","settings":{"sensor":{"d5pump":[25,60]}}}`); !r.OK {
		t.Fatalf("set: %+v", r)
	}
	st, err := aqua.LoadSettings(path)
	if err != nil || st.Sensor["d5pump"] != [2]float64{25, 60} || st.SavedBy != "page" {
		t.Fatalf("saved: %+v %v", st, err)
	}
	// Failures are answers too, never another status.
	for _, bad := range []string{`{"op":"set","settings":{"sensor":{"d5pump":[60,25]}}}`, `{"op":"set"}`, `{"op":"nope"}`, `not json`,
		`{"op":"get","x":"` + strings.Repeat("a", pageMaxRequest) + `"}`} {
		if r := pageCall(t, url, bad); r.OK || r.Error == "" {
			t.Errorf("%.40s: %+v", bad, r)
		}
	}
	if st, _ := aqua.LoadSettings(path); st.Sensor["d5pump"] != [2]float64{25, 60} {
		t.Errorf("a refused save changed the settings: %+v", st.Sensor)
	}
	if h := pageCall(t, url, `{"op":"host"}`); h.Host == nil || h.Host.Name == "" || h.Host.Desktop == nil || *h.Host.Desktop {
		t.Errorf("host without a window user: %+v", h.Host)
	}
	if w := pageCall(t, url, `{"op":"open_window"}`); w.Window == nil || w.Window.Error == "" {
		t.Errorf("open_window without a window user: %+v", w.Window)
	}
}

func TestPageRefusesOthers(t *testing.T) {
	url, _ := startPage(t, `{}`, func(net.Conn) error { return errors.New("someone else") })
	if res, err := http.Post(url+"/api", "application/json", strings.NewReader(`{"op":"get"}`)); err == nil {
		res.Body.Close()
		t.Fatalf("answered with %d", res.StatusCode)
	}
}

type fakeConn struct {
	net.Conn
	local, remote string
}

func (c fakeConn) LocalAddr() net.Addr  { a, _ := net.ResolveTCPAddr("tcp4", c.local); return a }
func (c fakeConn) RemoteAddr() net.Addr { a, _ := net.ResolveTCPAddr("tcp4", c.remote); return a }

func TestPeerUID(t *testing.T) {
	// The plugin's port 11995 (2EDB); the plugin's own end of each connection is listed as well.
	table := filepath.Join(t.TempDir(), "tcp")
	err := os.WriteFile(table, []byte(`  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:2EDB 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 11 1
   1: 0100007F:2EDB 0100007F:C001 01 00000000:00000000 00:00000000 00000000     0        0 12 1
   2: 0100007F:C001 0100007F:2EDB 01 00000000:00000000 00:00000000 00000000  1000        0 13 1
   3: 0100007F:C002 0100007F:2EDB 01 00000000:00000000 00:00000000 00000000     0        0 14 1
   4: 0100007F:C003 0100007F:1F90 01 00000000:00000000 00:00000000 00000000     0        0 15 1
`), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	for port, want := range map[int]int{0xC001: 1000, 0xC002: 0, 0xC003: -1} {
		c := fakeConn{local: "127.0.0.1:11995", remote: "127.0.0.1:" + strconv.Itoa(port)}
		if got, err := peerUID(c, table); got != want || (err != nil) != (want < 0) {
			t.Errorf("port %x: uid %d, %v, want %d", port, got, err, want)
		}
	}
}

func TestPagePort(t *testing.T) {
	if n, err := PagePort("../../manifest.toml"); err != nil || n != 11995 {
		t.Errorf("the manifest's port: %d, %v", n, err)
	}
	for toml, want := range map[string]int{
		"port = 5000\n[proxy]\nenabled = true\nport = 6000 # here\n": 6000,
		"[other]\nport = 5000\n": 0,
		"[proxy]\nport = 80\n":   0,
		"port = 5000\n":          0,
	} {
		p := filepath.Join(t.TempDir(), "manifest.toml")
		if err := os.WriteFile(p, []byte(toml), 0o644); err != nil {
			t.Fatal(err)
		}
		if n, err := PagePort(p); n != want || (err != nil) != (want == 0) {
			t.Errorf("%q: %d, %v, want %d", toml, n, err, want)
		}
	}
}

func TestDesktopSession(t *testing.T) {
	uid := os.Geteuid()
	for name, c := range map[string]struct {
		uid                 int
		display, kind       string
		displayErr, kindErr error
		want                string
	}{
		"plasma on wayland": {uid, "3", "wayland", nil, nil, "yes"},
		"x11":               {uid, "3", "x11", nil, nil, "yes"},
		"ssh only":          {uid, "5", "tty", nil, nil, "no"},
		"no session":        {uid, "", "", nil, nil, "no"},
		"not logged in":     {uid, "Failed to get user: User ID 1000 is not logged in or lingering", "", errors.New("exit 1"), nil, "no"},
		"no window user":    {-1, "3", "wayland", nil, nil, "no"},
		"no logind":         {uid, "", "", errors.New("not found"), nil, "unknown"},
	} {
		got := desktopSession(c.uid, func(_ string, args ...string) (string, error) {
			if args[0] == "show-user" {
				return c.display, c.displayErr
			}
			return c.kind, c.kindErr
		})
		s := "unknown"
		if got != nil {
			s = map[bool]string{true: "yes", false: "no"}[*got]
		}
		if s != c.want {
			t.Errorf("%s: %s, want %s", name, s, c.want)
		}
	}
}

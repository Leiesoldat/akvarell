// Command akvarell-settings is a standalone settings window for Akvarell: the plugin's own
// CoolerControl page (ui/index.html) in a native WebKit window, talking to the plugin over its
// settings socket instead of through CoolerControl.
//
// Build with build.sh (it copies the page in and fetches the webview module); see README.md.
package main

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	webview "github.com/webview/webview_go"
)

//go:embed page.html
var page string

// socketPaths are tried in order: AKVARELL_UI_SOCKET, the host path, and the host path as a
// distrobox container sees it.
func socketPaths() []string {
	var ps []string
	if p := os.Getenv("AKVARELL_UI_SOCKET"); p != "" {
		ps = append(ps, p)
	}
	return append(ps, "/run/akvarell-ui.sock", "/run/host/run/akvarell-ui.sock")
}

// call sends one request to the plugin and returns its response.
func call(req map[string]any) (map[string]any, error) { return callWait(req, 5*time.Second) }

// callWait is call with a longer wait, for requests that take a while (a backup or restore).
func callWait(req map[string]any, wait time.Duration) (map[string]any, error) {
	var c net.Conn
	var err error
	for _, p := range socketPaths() {
		if c, err = net.DialTimeout("unix", p, 2*time.Second); err == nil {
			break
		}
	}
	if c == nil {
		return nil, fmt.Errorf("can't reach the Akvarell plugin (%v); is CoolerControl running with Akvarell installed?", err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(wait))
	b, _ := json.Marshal(req)
	if _, err := c.Write(append(b, '\n')); err != nil {
		return nil, err
	}
	line, err := bufio.NewReader(c).ReadBytes('\n')
	if err != nil {
		return nil, err
	}
	var resp map[string]any
	if err := json.Unmarshal(line, &resp); err != nil {
		return nil, err
	}
	if ok, _ := resp["ok"].(bool); !ok {
		msg, _ := resp["error"].(string)
		return nil, errors.New(msg)
	}
	return resp, nil
}

// The page asks for a backup action by saving "backup_request" and waiting for the plugin's
// "backup_result" in the settings (that's how it reaches the plugin inside CoolerControl).
// The settings socket's "set" leaves those alone, so here the request goes to the socket's
// "backup" op instead, and its answer is handed to the page's next read as "backup_result".
var (
	backupMu     sync.Mutex
	backupResult any
)

// relayBackup takes a backup request out of cfg and asks the plugin for it.
func relayBackup(cfg map[string]any) {
	req, ok := cfg["backup_request"]
	delete(cfg, "backup_request")
	delete(cfg, "backup_result")
	if !ok || req == nil {
		return
	}
	var res any
	resp, err := callWait(map[string]any{"op": "backup", "backup": req}, 60*time.Second)
	if err != nil {
		var at any
		if m, ok := req.(map[string]any); ok {
			at = m["at"]
		}
		res = map[string]any{"at": at, "ok": false, "error": err.Error()}
	} else {
		res = resp["backup"]
	}
	backupMu.Lock()
	backupResult = res
	backupMu.Unlock()
}

// shim stands in for CoolerControl's cc-plugin-lib.js, so the page runs unchanged.
const shim = `
window.getPluginConfig = async function () { return await akvarellGet(); };
window.savePluginConfig = async function (cfg) { await akvarellSave(cfg); return true; };
window.runPluginScript = function (fn) { fn(); };
`

func main() {
	w := webview.New(false)
	defer w.Destroy()
	w.SetTitle("Akvarell Settings")
	w.SetSize(900, 1050, webview.HintNone)
	if err := w.Bind("akvarellGet", func() (any, error) {
		resp, err := call(map[string]any{"op": "get"})
		if err != nil {
			return nil, err
		}
		st, _ := resp["settings"].(map[string]any)
		backupMu.Lock()
		if st != nil && backupResult != nil {
			st["backup_result"] = backupResult
		}
		backupMu.Unlock()
		return st, nil
	}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := w.Bind("akvarellSave", func(cfg map[string]any) error {
		relayBackup(cfg)
		_, err := call(map[string]any{"op": "set", "settings": cfg})
		return err
	}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	w.Init(shim)
	w.SetHtml(fillOutputs(page))
	w.Run()
}

// outputsMarker is where the page takes the outputs and their modes (install.sh fills it in
// with "akvarell ui-page" for CoolerControl; here they come from the plugin).
const outputsMarker = "/*AKVARELL_OUTPUTS*/null"

// fillOutputs puts the plugin's output list into the page, so its Lighting section shows.
// Without the plugin the marker stays and the page hides that section.
func fillOutputs(page string) string {
	resp, err := call(map[string]any{"op": "get"})
	if err != nil {
		fmt.Fprintln(os.Stderr, "akvarell-settings:", err)
		return page
	}
	b, err := json.Marshal(resp["outputs"])
	if err != nil || resp["outputs"] == nil {
		return page
	}
	// JSON inside a <script>: escape "<" so the data can't end the script element.
	return strings.Replace(page, outputsMarker, strings.ReplaceAll(string(b), "<", `\u003c`), 1)
}

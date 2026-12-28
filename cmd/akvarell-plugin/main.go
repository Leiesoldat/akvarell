// Command akvarell-plugin is a CoolerControl device-service plugin that exposes Aquacomputer
// RGB lighting (D5 Next, High Flow Next, LEAKSHIELD, Farbwerk) in the CoolerControl UI.
// coolercontrold launches it and connects over the Unix socket below.
package main

import (
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"syscall"
	"time"

	"google.golang.org/grpc"

	dsv1 "akvarell/gen/coolercontrol/device_service/v1"
	"akvarell/internal/aqua"
	"akvarell/internal/service"
)

func main() {
	// Keep the recent log for the plugin page's "Plugin log" section too (journald still gets it).
	log.SetOutput(io.MultiWriter(os.Stderr, service.PluginLog))
	log.Printf("plugin: starting, build %s", buildID())
	sock := os.Getenv("AKVARELL_SOCK")
	if sock == "" {
		sock = "/run/akvarell.sock"
	}
	_ = os.Remove(sock)

	// Listen + serve immediately; open the pump in the background so coolercontrold's launch
	// window can't kill us before the device is ready (matches coolerlink's listen-first).
	svc := service.New()
	// Outputs set in the settings window ignore CoolerControl from the first request on.
	svc.LoadPageOwned(aqua.SettingsPath())
	// The software sensors' sources, so the feeds start with them (the settings loop keeps
	// them up to date from then on).
	if st, err := aqua.LoadSettings(aqua.SettingsPath()); err == nil {
		aqua.SetSoftSensorConfig(st.SoftSensors)
	}
	go aqua.RunD5SoftSensors(nil)
	lis, err := net.Listen("unix", sock)
	if err != nil {
		log.Fatalf("listen on %s: %v", sock, err)
	}
	_ = os.Chmod(sock, 0o660)

	srv := grpc.NewServer()
	dsv1.RegisterDeviceServiceServer(srv, svc)

	go func() {
		c := make(chan os.Signal, 1)
		signal.Notify(c, syscall.SIGINT, syscall.SIGTERM)
		<-c
		log.Println("shutting down")
		svc.CloseDevice()
		srv.GracefulStop()
	}()

	// Open the flow meter first (best-effort, no retry loop): ListDevices only advertises it
	// once it's set, and the pump goroutine below is what unblocks ListDevices.
	if f, err := aqua.OpenHighFlowNext(); err == nil {
		svc.SetHFN(f)
		log.Println("High Flow Next: opened; lighting channel published")
	} else {
		log.Printf("High Flow Next: not connected (%v); continuing without it", err)
	}

	// LEAKSHIELD: best-effort like the High Flow Next.
	if l, err := aqua.OpenLeakshield(); err == nil {
		svc.SetLeakshield(l)
		log.Println("LEAKSHIELD: opened; lighting channel published")
	} else {
		log.Printf("LEAKSHIELD: not connected (%v); continuing without it", err)
	}

	// Farbwerk: best-effort like the High Flow Next. Opening it also starts the software
	// sensor feed (CPU/GPU temperature) its temperature modes follow.
	if f, err := aqua.OpenFarbwerk(); err == nil {
		svc.SetFarbwerk(f)
		log.Println("Farbwerk: opened; output channels published, software sensors fed")
	} else {
		log.Printf("Farbwerk: not connected (%v); continuing without it", err)
	}

	// D5 Next: retried, since it can be slow to open right after boot. Without one connected
	// it isn't waited for, so ListDevices answers at once (issue #10: CoolerControl removes a
	// plugin whose ListDevices takes too long). Retries every second for the first few
	// seconds (while ListDevices waits), then every 10 s for up to 2 minutes, logging only the
	// first failure and the outcome.
	go func() {
		if !aqua.D5NextConnected() {
			svc.NoD5Next()
			log.Println("D5 Next: not connected; continuing without it")
			return
		}
		const giveUp = 2 * time.Minute
		start := time.Now()
		for attempt := 1; ; attempt++ {
			d, err := aqua.OpenD5Next()
			if err == nil {
				listed := svc.D5NextListed()
				svc.SetDevice(d)
				if listed {
					log.Printf("D5 Next: opened after %d attempts, after CoolerControl listed the devices; "+
						"restart coolercontrold to see its lighting channels", attempt)
				} else {
					log.Println("D5 Next: opened; lighting channel published")
				}
				return
			}
			if attempt == 1 {
				log.Printf("D5 Next: open failed (%v); retrying", err)
			}
			if time.Since(start) >= giveUp {
				svc.NoD5Next()
				log.Printf("D5 Next: still can't open it after %d attempts (%v); giving up until the plugin restarts", attempt, err)
				return
			}
			wait := time.Second
			if attempt >= 5 {
				wait = 10 * time.Second
			}
			time.Sleep(wait)
		}
	}()

	// Keep the devices' ranges in step with the settings CoolerControl's plugin page saves.
	// Wait for the start-up burst (CoolerControl re-applying every setting, liquidctl setting
	// the pump speed) to pass first, so the first device reads don't collide with it.
	go func() {
		time.Sleep(15 * time.Second)
		svc.RunSettings(nil, aqua.SettingsPath())
	}()

	// Scheduled backups (see aqua.BackupRunner), after the devices have opened.
	go func() {
		time.Sleep(60 * time.Second)
		svc.RunBackups(nil)
	}()

	// The settings socket for Akvarell's own settings windows (see service.ServeUI).
	go func() {
		dir := filepath.Dir(aqua.SettingsPath())
		if err := svc.ServeUI(service.UISocketPath, aqua.SettingsPath(), service.UIOwner(dir)); err != nil {
			log.Printf("settings socket: %v (settings windows won't connect)", err)
		}
	}()

	// The plugin page, through CoolerControl's plugin data proxy (see service.ServePage).
	go func() {
		port, err := service.PagePort(filepath.Join(filepath.Dir(aqua.SettingsPath()), "manifest.toml"))
		if err == nil {
			err = svc.ServePage(port, aqua.SettingsPath())
		}
		log.Printf("plugin page: %v (the page goes through config.json instead: slower, without live readings)", err)
	}()

	log.Printf("plugin: device service listening on %s", sock)
	if err := srv.Serve(lis); err != nil {
		log.Fatalf("serve: %v", err)
	}
}

// buildID is the git commit the binary was built from (Go records it when building inside a
// git checkout), so the journal shows which build is running.
func buildID() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	rev, dirty := "unknown", false
	for _, kv := range info.Settings {
		switch kv.Key {
		case "vcs.revision":
			rev = kv.Value
			if len(rev) > 7 {
				rev = rev[:7]
			}
		case "vcs.modified":
			dirty = kv.Value == "true"
		}
	}
	if dirty {
		rev += "+local changes"
	}
	return rev
}

// Package service implements CoolerControl's gRPC DeviceService for Akvarell, exposing the
// Aquacomputer D5 Next, High Flow Next, LEAKSHIELD and Farbwerk as lighting devices.
// CoolerControl connects over a Unix socket, discovers the devices and their channels via
// ListDevices, and drives them via the Lighting and FixedDuty RPCs (each a read-modify-write of
// the device's config report), plus the Blend and System Load loops this package runs.
//
// Note: the devices also appear in CoolerControl as *sensor* devices via the kernel
// aquacomputer_d5next driver; this plugin adds the lighting it can't do. Listen-first
// (serve immediately, open the device in the background) so coolercontrold's launch window
// never kills us before the device is ready.
package service

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	dsv1 "akvarell/gen/coolercontrol/device_service/v1"
	mv1 "akvarell/gen/coolercontrol/models/v1"
	"akvarell/internal/aqua"
)

// Server implements dsv1.DeviceServiceServer for the Aquacomputer RGB devices (D5 Next,
// High Flow Next, LEAKSHIELD, Farbwerk).
type Server struct {
	screenFailing atomic.Bool // the last display_screen failed
	dsv1.UnimplementedDeviceServiceServer
	// settingsWake wakes the settings loop when a settings window saves (wakeSettings).
	settingsWake chan struct{}
	wakeOnce     sync.Once
	// backups is the backup scheduler (backupRunner).
	backups    *aqua.BackupRunner
	backupOnce sync.Once
	mu         sync.RWMutex
	dev        *aqua.D5Next
	hfn        *aqua.HighFlowNext
	ls         *aqua.Leakshield
	fw         *aqua.Farbwerk
	ready      chan struct{}
	start      time.Time

	// status holds the running load loops by mode ("sysload" System Load, "status" Gaming
	// Load); a mode has none while no output is in it. statusOuts holds the outputs in a load
	// mode ("d5pump", "d5rgbpx", "hfn", "leakshield") with their colors; a mode's loop is
	// restarted whenever its outputs change. Both guarded by loopMu.
	loopMu     sync.Mutex
	status     map[string]*loop
	statusOuts map[string]loadOut
	fwStatus   map[int]string // Farbwerk outputs in a load mode (noteFarbwerkLoad); guarded by loopMu

	// gaveUpD5 is closed once ListDevices has waited deviceWait for the D5 Next, so later
	// calls don't wait again.
	gaveUpD5     chan struct{}
	gaveUpD5Once sync.Once

	// pumpBright caches the D5 Next's brightness (0..100%) for Status. It's read from the
	// device once, when the D5 Next opens, and then only changed by FixedDuty: Status must not
	// touch the device, because CoolerControl polls it every second and liquidctl uses the same
	// config report for the pump speed (overlapping requests make the pump refuse one). So a
	// change made with the CLI or aquasuite shows up after the next plugin start. -1 = unknown.
	brightMu    sync.Mutex
	pumpBright  int
	brightOwned bool // the settings window sets it; CoolerControl's channel is ignored

	// pageOwned: the outputs (aqua.Outputs keys) whose lighting is set on Akvarell's settings
	// page; CoolerControl's lighting requests for them are ignored. Guarded by pageMu.
	pageMu    sync.Mutex
	pageOwned map[string]bool
	// resetting: devices a USB reset is under way for (resetUSB). Guarded by resetMu.
	resetMu   sync.Mutex
	resetting map[string]bool
	// ccLighting: CoolerControl's last lighting request per output, including ones ignored
	// because the page owned the output, so the output can go back to it when the page lets
	// go, and the settings window can show it. Guarded by pageMu.
	ccLighting map[string]*dsv1.LightingRequest
	// sensorSrc: the data source each output's sensor mode follows, from the last lighting
	// request in a sensor mode ("d5pump", "d5rgbpx", "leakshield"). Guarded by pageMu.
	sensorSrc map[string]string

	// blends is the running Blend loop per output ("leakshield", "d5pump", "d5rgbpx");
	// guarded by loopMu.
	blends map[string]*loop
}

// pluginVersion is reported to CoolerControl; keep it in step with manifest.toml. Release
// builds set it from the tag: -ldflags "-X akvarell/internal/service.pluginVersion=1.2.3".
var pluginVersion = "2.3.0-dev"

// deviceWait is how long the first ListDevices waits for a D5 Next that is connected but not
// open yet (the plugin starts listening before the device is ready). CoolerControl gives each
// plugin call 8 poll intervals (8 s at the default 1 s) and removes a plugin whose ListDevices
// runs past that, so this stays well under it (issue #10). Without a D5 Next it doesn't wait.
const deviceWait = 3 * time.Second

// loop is a running Blend or System Load goroutine.
type loop struct {
	stop, done chan struct{}
	src        string // a Blend loop's source name ("cputemp", ...)
}

func startLoop(run func(stop <-chan struct{})) *loop {
	l := &loop{stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(l.done)
		run(l.stop)
	}()
	return l
}

// halt stops the loop and waits until it has exited, so it can't write once more after the
// mode that replaced it. Safe on nil.
func (l *loop) halt() {
	if l == nil {
		return
	}
	close(l.stop)
	<-l.done
}

// New builds a Server with no devices yet; call SetDevice/SetHFN once they're open.
func New() *Server {
	return &Server{ready: make(chan struct{}), gaveUpD5: make(chan struct{}), start: time.Now(), pumpBright: -1}
}

// SetDevice publishes the opened pump and unblocks waiters.
func (s *Server) SetDevice(d *aqua.D5Next) {
	s.mu.Lock()
	s.dev = d
	s.mu.Unlock()
	go s.readBrightness(d)
	select {
	case <-s.ready:
	default:
		close(s.ready)
	}
}

// readBrightness fills the brightness cache from the device, retrying every 10 s for up to
// 5 minutes if the pump isn't answering (CoolerControl and liquidctl are both talking to it
// right after a start, and the D5 Next pauses requests after a failure).
func (s *Server) readBrightness(d *aqua.D5Next) {
	for try := 0; try < 30; try++ {
		if try > 0 {
			time.Sleep(10 * time.Second)
		}
		p, err := d.Brightness()
		if err == nil {
			s.brightMu.Lock()
			if s.pumpBright < 0 { // FixedDuty may have set it meanwhile
				s.pumpBright = p
			}
			s.brightMu.Unlock()
			return
		}
		if try == 0 || try == 29 {
			log.Printf("D5 Next brightness read failed (try %d): %v", try+1, err)
		}
	}
}

// SetHFN publishes the opened flow meter.
func (s *Server) SetHFN(f *aqua.HighFlowNext) {
	s.mu.Lock()
	s.hfn = f
	s.mu.Unlock()
}

// SetLeakshield publishes the opened LEAKSHIELD and starts logging its alarms.
func (s *Server) SetLeakshield(l *aqua.Leakshield) {
	s.mu.Lock()
	s.ls = l
	s.mu.Unlock()
	go aqua.WatchLSAlarms(make(chan struct{}))
}

// SetFarbwerk publishes the opened Farbwerk and starts feeding its software sensors (from the
// sources chosen for them) once a second.
func (s *Server) SetFarbwerk(f *aqua.Farbwerk) {
	s.mu.Lock()
	s.fw = f
	s.mu.Unlock()
	go aqua.RunFarbwerkSensors(f, make(chan struct{}))
}

func (s *Server) getFW() *aqua.Farbwerk {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.fw
}

func (s *Server) getLS() *aqua.Leakshield {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.ls
}

func (s *Server) getDev() *aqua.D5Next {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.dev
}

func (s *Server) getHFN() *aqua.HighFlowNext {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.hfn
}

// NoD5Next tells ListDevices not to wait for the D5 Next: it isn't connected, or opening it
// was given up.
func (s *Server) NoD5Next() {
	s.gaveUpD5Once.Do(func() { close(s.gaveUpD5) })
}

// D5NextListed reports whether ListDevices has already answered without the D5 Next, so a D5
// Next that opens later won't show in CoolerControl until coolercontrold restarts.
func (s *Server) D5NextListed() bool {
	select {
	case <-s.gaveUpD5:
		return true
	default:
		return false
	}
}

// waitDev waits (once, for at most d) for the D5 Next to open, and returns it or nil.
func (s *Server) waitDev(d time.Duration) *aqua.D5Next {
	select {
	case <-s.ready:
	case <-s.gaveUpD5:
	case <-time.After(d):
		s.gaveUpD5Once.Do(func() { close(s.gaveUpD5) })
	}
	return s.getDev()
}

// CloseDevice stops the Blend and status loops and releases every device handle (so a restart
// doesn't leave them held). The Farbwerk's Close writes any batched change first.
func (s *Server) CloseDevice() {
	s.loopMu.Lock()
	var ls []*loop
	for _, l := range s.status {
		ls = append(ls, l)
	}
	s.status, s.statusOuts = nil, nil
	for out, l := range s.blends {
		ls = append(ls, l)
		delete(s.blends, out)
	}
	s.loopMu.Unlock()
	for _, l := range ls {
		l.halt()
	}
	if d := s.getDev(); d != nil {
		_ = d.Close()
	}
	if f := s.getHFN(); f != nil {
		_ = f.Close()
	}
	if l := s.getLS(); l != nil {
		_ = l.Close()
	}
	if f := s.getFW(); f != nil {
		_ = f.Close()
	}
}

func strp(s string) *string { return &s }

// stopBlend stops output's Blend loop, if any, and waits for it to exit.
func (s *Server) stopBlend(output string) {
	s.loopMu.Lock()
	l := s.blends[output]
	delete(s.blends, output)
	s.loopMu.Unlock()
	l.halt()
}

// startBlend (re)starts output's Blend loop: src mixed across cs, written live (no EEPROM
// save) through set. The output leaves System Load.
func (s *Server) startBlend(output string, src aqua.BlendSource, cs [][3]byte, set func(r, g, b byte) error) {
	s.setStatus(output, "", nil)
	s.stopBlend(output)
	s.loopMu.Lock()
	if s.blends == nil {
		s.blends = map[string]*loop{}
	}
	s.blends[output] = startLoop(func(stop <-chan struct{}) {
		aqua.RunBlend(stop, output, src, cs, aqua.BlendStatePath(), time.Second, set)
	})
	s.blends[output].src = src.Name
	s.loopMu.Unlock()
	log.Printf("blend %s: following %s with %d colors", output, src.Name, len(cs))
}

// statusSetter returns the live (unsaved) color setter for a System Load output.
func (s *Server) statusSetter(output string) aqua.StatusSetter {
	switch output {
	case "d5pump":
		if d := s.getDev(); d != nil {
			return func(r, g, b byte) error { return d.SetColorLive(false, r, g, b) }
		}
	case "d5rgbpx":
		if d := s.getDev(); d != nil {
			return func(r, g, b byte) error { return d.SetColorLive(true, r, g, b) }
		}
	case "hfn":
		if f := s.getHFN(); f != nil {
			return f.SetColorLive
		}
	case "leakshield":
		if l := s.getLS(); l != nil {
			return l.SetColorLive
		}
	}
	return nil
}

// loadOut is an output in a load mode, with its idle and busy colors.
type loadOut struct {
	mode       string
	idle, busy [3]byte
}

// noteFarbwerkLoad records the load mode Farbwerk output n is in ("" for none); while any
// output is in a load mode, that mode's software sensor carries its load
// (aqua.SetFarbwerkLoad).
func (s *Server) noteFarbwerkLoad(n int, mode string) {
	if aqua.LoadSpecOf(mode) == nil {
		mode = ""
	}
	s.loopMu.Lock()
	if s.fwStatus == nil {
		s.fwStatus = map[int]string{}
	}
	if mode != "" {
		s.fwStatus[n] = mode
	} else {
		delete(s.fwStatus, n)
	}
	on := map[string]bool{}
	for _, m := range s.fwStatus {
		on[m] = true
	}
	s.loopMu.Unlock()
	for _, m := range aqua.LoadModeNames {
		aqua.SetFarbwerkLoad(m, on[m])
	}
}

// setStatus puts output in load mode mode ("sysload" or "status") with the request's colors
// (idle, busy; defaults where missing), or out of both ("") and restarts the loops of the
// modes it left or joined, so choosing another mode on one device leaves the others as they
// are. Putting an output in a load mode also stops its Blend loop.
func (s *Server) setStatus(output, mode string, cs [][3]byte) {
	spec := aqua.LoadSpecOf(mode)
	if spec != nil {
		s.stopBlend(output)
	}
	var want loadOut
	if spec != nil {
		idle, busy := spec.LoadColors(cs)
		want = loadOut{mode: mode, idle: idle, busy: busy}
	}
	s.loopMu.Lock()
	defer s.loopMu.Unlock()
	cur, in := s.statusOuts[output]
	if (spec == nil && !in) || (in && cur == want) {
		return
	}
	if s.statusOuts == nil {
		s.statusOuts = map[string]loadOut{}
	}
	if spec != nil {
		s.statusOuts[output] = want
	} else {
		delete(s.statusOuts, output)
	}
	if in && cur.mode != mode {
		s.restartLoad(cur.mode)
	}
	if spec != nil {
		s.restartLoad(mode)
	}
}

// restartLoad restarts load mode mode's loop for the outputs now in it. Called with loopMu
// held (the loops never take it, so halting one can't deadlock).
func (s *Server) restartLoad(mode string) {
	spec := aqua.LoadSpecOf(mode)
	old := s.status[mode]
	delete(s.status, mode)
	var outs []aqua.StatusOut
	var names []string
	for _, o := range []string{"d5pump", "d5rgbpx", "hfn", "leakshield"} {
		lo, ok := s.statusOuts[o]
		if !ok || lo.mode != mode {
			continue
		}
		if set := s.statusSetter(o); set != nil {
			outs = append(outs, aqua.StatusOut{Set: set, Idle: lo.idle, Busy: lo.busy})
			names = append(names, fmt.Sprintf("%s (#%02x%02x%02x idle, #%02x%02x%02x busy)", o,
				lo.idle[0], lo.idle[1], lo.idle[2], lo.busy[0], lo.busy[1], lo.busy[2]))
		}
	}
	old.halt()
	if len(outs) > 0 {
		if s.status == nil {
			s.status = map[string]*loop{}
		}
		s.status[mode] = startLoop(func(stop <-chan struct{}) {
			aqua.RunLoadUntil(stop, 3*time.Second, spec, outs...)
		})
		log.Printf("%s: driving %s from %s load (busy at %.0f%%)", spec.Label, strings.Join(names, ", "), spec.Source, spec.Threshold)
	} else if old != nil {
		log.Printf("%s: off", spec.Label)
	}
}

const (
	deviceID = aqua.CCD5Next
	hfnID    = aqua.CCHighFlowNext
	lsID     = aqua.CCLeakshield
	fwID     = aqua.CCFarbwerk
	// fwAllChannel turns every Farbwerk output off (brightness 0) or back on.
	fwAllChannel = "All"

	// D5 Next channel IDs. CoolerControl shows a lighting channel's ID rather than its label,
	// so the IDs use Aquacomputer's names: "Pump" for the pump's LED ring and "RGBpx LED" for
	// the RGBpx output header.
	pumpChannel  = "Pump"
	stripChannel = "RGBpx LED"
	// pumpBrightChannel is a 0..100% "fan-style" channel that sets the D5 Next's master
	// brightness (byte 237, verified on hardware to dim both the pump ring and the RGBpx LEDs):
	// CoolerControl's lighting protocol has no brightness setting of its own.
	pumpBrightChannel = "brightness"
)

// Health confirms the service is up.
func (s *Server) Health(_ context.Context, _ *dsv1.HealthRequest) (*dsv1.HealthResponse, error) {
	return &dsv1.HealthResponse{
		Name:          "akvarell",
		Version:       pluginVersion,
		Status:        dsv1.HealthResponse_STATUS_OK,
		UptimeSeconds: uint64(time.Since(s.start).Seconds()),
	}, nil
}

// protoModes converts Akvarell lighting modes to CoolerControl's.
func protoModes(ms []aqua.LightingMode) *mv1.LightingModes {
	out := &mv1.LightingModes{}
	for _, m := range ms {
		fn := m.Label
		out.LightingMode = append(out.LightingMode, &mv1.LightingModes_LightingMode{
			Name: m.Name, FrontendName: &fn, MinColors: m.MinColors, MaxColors: m.MaxColors,
		})
	}
	return out
}

// d5Device describes the D5 Next to CoolerControl.
func (s *Server) d5Device(d *aqua.D5Next) *mv1.Device {
	lm := protoModes(aqua.PumpLightingModes())
	slm := protoModes(aqua.StripLightingModes())
	channels := map[string]*mv1.ChannelInfo{
		pumpChannel: {
			Label:   strp(pumpChannel),
			Options: &mv1.ChannelInfo_LightingModes{LightingModes: lm},
		},
		stripChannel: {
			Label:   strp(stripChannel),
			Options: &mv1.ChannelInfo_LightingModes{LightingModes: slm},
		},
		pumpBrightChannel: {
			Label: strp("D5 Next Brightness"),
			Options: &mv1.ChannelInfo_SpeedOptions{SpeedOptions: &mv1.SpeedOptions{
				MinDuty: 0, MaxDuty: 100, FixedEnabled: true,
			}},
		},
	}
	return &mv1.Device{
		Id:      deviceID,
		Name:    "Aquacomputer D5 Next (RGB)",
		UidInfo: strp(aqua.UIDInfo(d.Serial, deviceID)),
		Info: &mv1.DeviceInfo{
			Channels: channels,
			Model:    strp("D5 Next"),
			DriverInfo: &mv1.DriverInfo{
				Name:    strp("akvarell"),
				Version: strp(pluginVersion),
			},
		},
	}
}

// ListDevices reports the Aquacomputer devices found: the D5 Next (Pump and RGBpx LED
// lighting channels plus a brightness channel), High Flow Next, LEAKSHIELD and Farbwerk.
func (s *Server) ListDevices(_ context.Context, _ *dsv1.ListDevicesRequest) (*dsv1.ListDevicesResponse, error) {
	var devs []*mv1.Device
	if d := s.waitDev(deviceWait); d != nil {
		devs = append(devs, s.d5Device(d))
	}
	// High Flow Next: its color records are decoded, not its effect, so it advertises a solid
	// color (the onboard flow-indicator effect keeps running in it) and System Load.
	if f := s.getHFN(); f != nil {
		hlm := &mv1.LightingModes{}
		fn := "Color"
		hlm.LightingMode = append(hlm.LightingMode,
			&mv1.LightingModes_LightingMode{Name: "static", FrontendName: &fn, MinColors: 1, MaxColors: 1})
		for _, m := range aqua.LoadModeNames {
			label := aqua.LoadModes[m].Label
			hlm.LightingMode = append(hlm.LightingMode,
				&mv1.LightingModes_LightingMode{Name: m, FrontendName: &label, MinColors: 0, MaxColors: 2})
		}
		devs = append(devs, &mv1.Device{
			Id:      hfnID,
			Name:    "Aquacomputer High Flow Next (RGB)",
			UidInfo: strp(aqua.UIDInfo(f.Serial, hfnID)),
			Info: &mv1.DeviceInfo{
				Channels: map[string]*mv1.ChannelInfo{"lighting": {
					Label:   strp("Flow Meter RGB"),
					Options: &mv1.ChannelInfo_LightingModes{LightingModes: hlm},
				}},
				Model: strp("High Flow Next"),
				DriverInfo: &mv1.DriverInfo{
					Name:    strp("akvarell"),
					Version: strp(pluginVersion),
				},
			},
		})
	}
	// LEAKSHIELD: its onboard effects (decoded from aquasuite captures), sensor and Blend
	// modes, and System Load.
	if l := s.getLS(); l != nil {
		llm := protoModes(aqua.LeakshieldLightingModes())
		devs = append(devs, &mv1.Device{
			Id:      lsID,
			Name:    "Aquacomputer LEAKSHIELD (RGB)",
			UidInfo: strp(aqua.UIDInfo(l.Serial, lsID)),
			Info: &mv1.DeviceInfo{
				Channels: map[string]*mv1.ChannelInfo{
					"lighting": {
						Label:   strp("LEAKSHIELD RGB"),
						Options: &mv1.ChannelInfo_LightingModes{LightingModes: llm},
					},
					// Read only. The unit in brackets makes it a sensor instead of a fan.
					lsAlarmChannel: {
						Label:   strp("Alarm Status [level]"),
						Options: &mv1.ChannelInfo_SpeedOptions{SpeedOptions: &mv1.SpeedOptions{MaxDuty: 100}},
					},
				},
				Model: strp("LEAKSHIELD"),
				DriverInfo: &mv1.DriverInfo{
					Name:    strp("akvarell"),
					Version: strp(pluginVersion),
				},
			},
		})
	}
	// Farbwerk: one lighting channel per RGB output ("RGB Output 1".."RGB Output 4", which
	// CoolerControl title-cases to "Rgb Output N"; rename in CoolerControl) plus "All", which
	// turns every output off or back on.
	if f := s.getFW(); f != nil {
		fwlm := protoModes(aqua.FarbwerkLightingModes())
		chs := map[string]*mv1.ChannelInfo{}
		for n := 1; n <= 4; n++ {
			id := fmt.Sprintf("RGB Output %d", n)
			chs[id] = &mv1.ChannelInfo{
				Label:   strp(id),
				Options: &mv1.ChannelInfo_LightingModes{LightingModes: fwlm},
			}
		}
		alm := protoModes(aqua.FarbwerkAllModes())
		chs[fwAllChannel] = &mv1.ChannelInfo{
			Label:   strp(fwAllChannel),
			Options: &mv1.ChannelInfo_LightingModes{LightingModes: alm},
		}
		devs = append(devs, &mv1.Device{
			Id:      fwID,
			Name:    "Aquacomputer Farbwerk (RGB)",
			UidInfo: strp(aqua.UIDInfo(f.Serial, fwID)),
			Info: &mv1.DeviceInfo{
				Channels: chs,
				Model:    strp("Farbwerk"),
				DriverInfo: &mv1.DriverInfo{
					Name:    strp("akvarell"),
					Version: strp(pluginVersion),
				},
			},
		})
	}
	return &dsv1.ListDevicesResponse{Devices: devs}, nil
}

// InitializeDevice is a no-op (the pump needs no handshake for lighting).
func (s *Server) InitializeDevice(_ context.Context, _ *dsv1.InitializeDeviceRequest) (*dsv1.InitializeDeviceResponse, error) {
	return &dsv1.InitializeDeviceResponse{}, nil
}

// lsAlarmChannel is the LEAKSHIELD's alarms as a number, for CoolerControl's alerts to watch: a
// plugin can't raise an alert itself.
const lsAlarmChannel = "alarm-status"

// Status reports the D5 Next brightness channel's current value as its duty, and the
// LEAKSHIELD's alarm level. The devices' other sensors come from the kernel driver.
func (s *Server) Status(_ context.Context, req *dsv1.StatusRequest) (*dsv1.StatusResponse, error) {
	if req.GetDeviceId() == lsID && s.getLS() != nil {
		level := uint32(aqua.LevelNoData)
		if st, ok := aqua.LastLSStatus(); ok {
			level = uint32(st.Level())
		}
		return &dsv1.StatusResponse{Status: []*mv1.Status{{
			Id:     lsAlarmChannel,
			Metric: &mv1.Status_Speed{Speed: &mv1.Status_FanSpeed{Rpm: &level}},
		}}}, nil
	}
	if req.GetDeviceId() != deviceID {
		return &dsv1.StatusResponse{}, nil
	}
	dev := s.getDev()
	if dev == nil {
		return &dsv1.StatusResponse{}, nil
	}
	s.brightMu.Lock()
	pct := s.pumpBright
	s.brightMu.Unlock()
	if pct < 0 {
		pct = 100 // not read yet (see SetDevice); a placeholder beats a missing channel
	}
	duty := float64(pct)
	return &dsv1.StatusResponse{Status: []*mv1.Status{{
		Id:     pumpBrightChannel,
		Metric: &mv1.Status_Speed{Speed: &mv1.Status_FanSpeed{Duty: &duty}},
	}}}, nil
}

// EnableManualFanControl is a no-op: the brightness channel needs no mode switch.
func (s *Server) EnableManualFanControl(_ context.Context, _ *dsv1.EnableManualFanControlRequest) (*dsv1.EnableManualFanControlResponse, error) {
	return &dsv1.EnableManualFanControlResponse{}, nil
}

// FixedDuty sets the D5 Next's brightness (pump ring and RGBpx LEDs) from the "D5 Next
// Brightness" channel (0..100%).
func (s *Server) FixedDuty(_ context.Context, req *dsv1.FixedDutyRequest) (*dsv1.FixedDutyResponse, error) {
	log.Printf("fixed duty: device=%s channel=%s duty=%d", req.GetDeviceId(), req.GetChannelId(), req.GetDuty())
	if req.GetDeviceId() != deviceID || req.GetChannelId() != pumpBrightChannel {
		return &dsv1.FixedDutyResponse{}, nil
	}
	dev := s.getDev()
	if dev == nil {
		return &dsv1.FixedDutyResponse{}, nil
	}
	s.brightMu.Lock()
	owned := s.brightOwned
	s.brightMu.Unlock()
	if owned {
		log.Printf("fixed duty: D5 Next brightness is set in the Akvarell Settings window; ignoring CoolerControl's %d%%", req.GetDuty())
		return &dsv1.FixedDutyResponse{}, nil
	}
	if err := s.setBrightness(int(req.GetDuty())); err != nil {
		log.Printf("fixed duty: brightness %d%% failed: %v", req.GetDuty(), err)
		return nil, err
	}
	return &dsv1.FixedDutyResponse{}, nil
}

// setBrightness writes the D5 Next's master brightness and updates the cache Status reports.
func (s *Server) setBrightness(pct int) error {
	dev := s.getDev()
	if dev == nil {
		return fmt.Errorf("D5 Next not connected")
	}
	if err := dev.SetBrightness(pct); err != nil {
		return err
	}
	s.brightMu.Lock()
	s.pumpBright = aqua.BrightnessByteToPercent(aqua.BrightnessPercentToByte(pct))
	s.brightMu.Unlock()
	return nil
}

// setStrips sets the D5 Next's Strips switch (aquasuite's LEDs on/off).
// setLeakshieldLeds sets the LEAKSHIELD's Strips switch (if strips is set) and brightness
// (if bright >= 0).
func (s *Server) setLeakshieldLeds(strips *bool, bright int) error {
	ls := s.getLS()
	if ls == nil {
		return fmt.Errorf("LEAKSHIELD not connected")
	}
	if strips != nil {
		if err := ls.SetStrips(*strips); err != nil {
			return err
		}
	}
	if bright >= 0 {
		return ls.SetMasterBrightness(bright)
	}
	return nil
}

func (s *Server) setStrips(on bool) error {
	dev := s.getDev()
	if dev == nil {
		return fmt.Errorf("D5 Next not connected")
	}
	return dev.SetStrips(on)
}

// cachedBrightness is the D5 Next brightness the plugin last read or set, -1 if unknown.
func (s *Server) cachedBrightness() int {
	s.brightMu.Lock()
	defer s.brightMu.Unlock()
	return s.pumpBright
}

func (s *Server) setBrightnessOwned(owned bool) {
	s.brightMu.Lock()
	s.brightOwned = owned
	s.brightMu.Unlock()
}

// Lighting applies a lighting mode and its colors from the CoolerControl UI to one output.
// Errors are logged here as well as returned: CoolerControl shows them only in its own log.
func (s *Server) Lighting(ctx context.Context, req *dsv1.LightingRequest) (*dsv1.LightingResponse, error) {
	if key := outputKey(req.GetDeviceId(), req.GetChannelId()); key != "" {
		s.noteCCLighting(key, req)
		if s.isPageOwned(key) {
			log.Printf("lighting: %s is set in the settings window; ignoring CoolerControl's %s",
				outputLabel(key), modeLabel(key, req.GetSetting().GetMode()))
			return &dsv1.LightingResponse{}, nil
		}
	}
	resp, err := s.lighting(ctx, req)
	if err != nil {
		log.Printf("lighting: %s: %s from CoolerControl failed: %v", channelLabel(req.GetDeviceId(), req.GetChannelId()),
			channelModeLabel(req.GetDeviceId(), req.GetChannelId(), req.GetSetting().GetMode()), err)
	}
	return resp, err
}

func (s *Server) lighting(_ context.Context, req *dsv1.LightingRequest) (*dsv1.LightingResponse, error) {
	st := req.GetSetting()
	if st == nil {
		return &dsv1.LightingResponse{}, nil
	}
	var r, g, b byte
	if cs := st.GetColors(); len(cs) > 0 {
		r, g, b = byte(cs[0].GetR()), byte(cs[0].GetG()), byte(cs[0].GetB())
	}
	log.Printf("lighting: %s: %s%s", channelLabel(req.GetDeviceId(), req.GetChannelId()),
		channelModeLabel(req.GetDeviceId(), req.GetChannelId(), st.GetMode()), colorsNote(st.GetColors()))
	// Farbwerk outputs are independent of the other devices and of the status loop.
	if req.GetDeviceId() == fwID {
		f := s.getFW()
		if f == nil {
			return &dsv1.LightingResponse{}, nil
		}
		ch := strings.ToLower(req.GetChannelId())
		if ch == strings.ToLower(fwAllChannel) {
			var err error
			switch st.GetMode() {
			case "off":
				err = f.AllOff(aqua.FarbwerkStatePath())
			case "on":
				err = f.AllOn(aqua.FarbwerkStatePath())
			default:
				err = fmt.Errorf("unknown Farbwerk All mode %q", st.GetMode())
			}
			if err != nil {
				return nil, err
			}
			return &dsv1.LightingResponse{}, nil
		}
		var n int
		if _, err := fmt.Sscanf(strings.TrimPrefix(ch, "rgb "), "output %d", &n); err != nil {
			return nil, fmt.Errorf("unknown Farbwerk channel %q", req.GetChannelId())
		}
		var c1, c2 *[3]byte
		if cs := reqColors(st); len(cs) > 1 {
			c1, c2 = &cs[0], &cs[1]
		} else if len(cs) == 1 {
			c1 = &cs[0]
		}
		if err := f.Apply(n, st.GetMode(), c1, c2); err != nil {
			return nil, err
		}
		s.noteFarbwerkLoad(n, st.GetMode())
		return &dsv1.LightingResponse{}, nil
	}
	// The D5 Next's RGBpx LED output is independent of the pump ring and the status loop.
	// Channel IDs are compared case-insensitively, like the Farbwerk's (CoolerControl shows
	// them title-cased).
	if req.GetDeviceId() == deviceID && strings.EqualFold(req.GetChannelId(), stripChannel) {
		dev := s.getDev()
		if dev == nil {
			return &dsv1.LightingResponse{}, nil
		}
		if aqua.LoadSpecOf(st.GetMode()) != nil {
			s.setStatus("d5rgbpx", st.GetMode(), reqColors(st))
			return &dsv1.LightingResponse{}, nil
		}
		s.setStatus("d5rgbpx", "", nil)
		if src, ok := aqua.BlendModeSource(st.GetMode()); ok {
			s.startBlend("d5rgbpx", src, reqColors(st), func(r, g, b byte) error { return dev.SetColorLive(true, r, g, b) })
			return &dsv1.LightingResponse{}, nil
		}
		s.stopBlend("d5rgbpx")
		if err := dev.StripApplyLighting(st.GetMode(), r, g, b); err != nil {
			return nil, err
		}
		s.noteSensorSource("d5rgbpx", aqua.DataSourceOfMode(st.GetMode(), aqua.D5NextSources))
		return &dsv1.LightingResponse{}, nil
	}
	// The remaining outputs: the pump ring (the D5 Next's "Pump" channel), the High Flow Next
	// and the LEAKSHIELD. Each can be in System Load or a Blend mode independently.
	out := map[string]string{deviceID: "d5pump", hfnID: "hfn", lsID: "leakshield"}[req.GetDeviceId()]
	if out == "" {
		return nil, fmt.Errorf("unknown device %q", req.GetDeviceId())
	}
	if aqua.LoadSpecOf(st.GetMode()) != nil {
		s.setStatus(out, st.GetMode(), reqColors(st))
		return &dsv1.LightingResponse{}, nil
	}
	if src, ok := aqua.BlendModeSource(st.GetMode()); ok && out != "hfn" {
		set := s.statusSetter(out) // the same live (unsaved) solid-color write
		if set != nil {
			s.startBlend(out, src, reqColors(st), set)
		}
		return &dsv1.LightingResponse{}, nil
	}
	// Any other mode takes this output out of the load modes and Blend.
	s.setStatus(out, "", nil)
	s.stopBlend(out)
	switch out {
	case "leakshield":
		if l := s.getLS(); l != nil {
			if err := l.ApplyLightingColors(st.GetMode(), reqColors(st)); err != nil {
				return nil, err
			}
			s.noteSensorSource(out, aqua.DataSourceOfMode(st.GetMode(), aqua.LeakshieldSources))
		}
	case "hfn":
		if f := s.getHFN(); f != nil {
			if err := f.SetColor(r, g, b); err != nil {
				return nil, err
			}
		}
	default:
		if d := s.getDev(); d != nil {
			if err := d.ApplyLighting(st.GetMode(), r, g, b); err != nil {
				return nil, err
			}
			s.noteSensorSource(out, aqua.DataSourceOfMode(st.GetMode(), aqua.D5NextSources))
		}
	}
	return &dsv1.LightingResponse{}, nil
}

// usbBackWait is how long resetUSB waits for a reset device to be back on the bus;
// usbBackSettle how long it waits before deciding the device didn't drop off at all.
var (
	usbBackWait   = 15 * time.Second
	usbBackSettle = 3 * time.Second
)

// resetUSB resets a device on the USB bus (the same as `usbreset`), for when it stops
// answering, and returns once the device is back on the bus: some (the Farbwerk) drop off
// for a few seconds after a reset and come back with a new device number, and a second reset
// meanwhile fails with "no such device". So the settings window's and the plugin page's
// buttons, which wait for the answer, stay disabled until then, and a reset asked for while
// one is still under way is refused. The plugin's open handles keep working afterwards.
func (s *Server) resetUSB(device string) error {
	d, ok := aqua.USBDeviceByKey(device)
	if !ok {
		return fmt.Errorf("unknown device %q", device)
	}
	s.resetMu.Lock()
	if s.resetting == nil {
		s.resetting = map[string]bool{}
	}
	if s.resetting[device] {
		s.resetMu.Unlock()
		return fmt.Errorf("the %s is still coming back from the last reset; try again in a few seconds", d.Label)
	}
	s.resetting[device] = true
	s.resetMu.Unlock()
	defer func() {
		s.resetMu.Lock()
		delete(s.resetting, device)
		s.resetMu.Unlock()
	}()

	before, _ := aqua.USBNodeOf(d)
	log.Printf("usb reset: %s", device)
	if err := aqua.USBReset(device); err != nil {
		log.Printf("usb reset: %v", err)
		return err
	}
	start := time.Now()
	for {
		time.Sleep(250 * time.Millisecond)
		node, err := aqua.USBNodeOf(d)
		back := err == nil && (node != before || time.Since(start) >= usbBackSettle)
		if back {
			log.Printf("usb reset: %s done, back on the bus after %v", device, time.Since(start).Round(100*time.Millisecond))
			return nil
		}
		if time.Since(start) >= usbBackWait {
			log.Printf("usb reset: %s hasn't come back on the bus after %v", device, usbBackWait)
			return fmt.Errorf("the %s was reset but hasn't come back on the USB bus after %v", d.Label, usbBackWait)
		}
	}
}

// noteSensorSource records the source output's sensor mode follows (src "": not a sensor
// mode, which leaves the last one: the range on the device still belongs to it).
func (s *Server) noteSensorSource(out, src string) {
	if src == "" {
		return
	}
	s.pageMu.Lock()
	defer s.pageMu.Unlock()
	if s.sensorSrc == nil {
		s.sensorSrc = map[string]string{}
	}
	s.sensorSrc[out] = src
}

// sensorSource is the source output's sensor mode last followed ("" if none since start).
func (s *Server) sensorSource(out string) string {
	s.pageMu.Lock()
	defer s.pageMu.Unlock()
	return s.sensorSrc[out]
}

// ResetChannel is a no-op success.
func (s *Server) ResetChannel(_ context.Context, _ *dsv1.ResetChannelRequest) (*dsv1.ResetChannelResponse, error) {
	return &dsv1.ResetChannelResponse{}, nil
}

// Shutdown lets CoolerControl stop the plugin cleanly: the same cleanup as SIGTERM (loops
// stopped, a batched Farbwerk change written, every device closed), then exit.
func (s *Server) Shutdown(_ context.Context, _ *dsv1.ShutdownRequest) (*dsv1.ShutdownResponse, error) {
	log.Println("shutdown requested by CoolerControl")
	go func() {
		time.Sleep(150 * time.Millisecond) // let the response go out first
		s.CloseDevice()
		os.Exit(0)
	}()
	return &dsv1.ShutdownResponse{}, nil
}

// reqColors returns a lighting request's colors as RGB.
func reqColors(st *dsv1.LightingSetting) [][3]byte {
	var cs [][3]byte
	for _, c := range st.GetColors() {
		cs = append(cs, [3]byte{byte(c.GetR()), byte(c.GetG()), byte(c.GetB())})
	}
	return cs
}

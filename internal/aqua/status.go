package aqua

import (
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Load modes, added by aquapx (not in aquasuite): an output shows one color while the
// machine is idle and another while it's busy. Decided 2026-12-21:
//   - System Load follows the CPU: white idle, orange #FF6600 busy.
//   - Gaming Load follows the GPU (what 1.0 called System Load, mode "status", so saved
//     settings carry over): white idle, purple #6600FF busy. Purple, because the other
//     colors of a loop's lighting are mostly temperatures (where purple would be very cold,
//     so unlikely) and red is kept for errors.
// Both colors can be changed per output (color 1 idle, color 2 busy).

// StatusIdle is both load modes' idle color.
var StatusIdle = [3]byte{255, 255, 255}

// LoadSpec is one load mode.
type LoadSpec struct {
	Mode, Label string
	Source      string  // what it follows, for the log ("cpu", "gpu")
	Threshold   float64 // smoothed load (%) at or above which it counts as busy
	Busy        [3]byte // default busy color
	FWSensor    int     // the Farbwerk software sensor (1-4) it takes while an output uses it
	sampler     func() func() int
}

// LoadModes are the load modes, by mode name.
var LoadModes = map[string]*LoadSpec{
	"sysload": {Mode: "sysload", Label: "System Load", Source: "cpu", Threshold: 50,
		Busy: [3]byte{0xff, 0x66, 0x00}, FWSensor: 3, sampler: newCPUSampler},
	"status": {Mode: "status", Label: "Gaming Load", Source: "gpu", Threshold: 20,
		Busy: [3]byte{0x66, 0x00, 0xff}, FWSensor: 4, sampler: func() func() int { return gpuUtil }},
}

// LoadModeNames are the load modes in the order they're listed.
var LoadModeNames = []string{"sysload", "status"}

// LoadSpecOf returns mode's load spec, or nil if it isn't a load mode.
func LoadSpecOf(mode string) *LoadSpec { return LoadModes[mode] }

// LoadColors returns the idle and busy colors for a load mode from a request's colors (idle
// first), with the defaults where it gives none.
func (l *LoadSpec) LoadColors(cs [][3]byte) (idle, busy [3]byte) {
	idle, busy = StatusIdle, l.Busy
	if len(cs) > 0 {
		idle = cs[0]
	}
	if len(cs) > 1 {
		busy = cs[1]
	}
	return idle, busy
}

// procStat is the kernel's CPU time counters (a var for tests).
var procStat = "/proc/stat"

// newCPUSampler returns a function giving the CPU's load (%) since its previous call, from
// /proc/stat's aggregate "cpu" line, or -1 on the first call or if it can't be read.
func newCPUSampler() func() int {
	var prevIdle, prevTotal uint64
	return func() int {
		b, err := os.ReadFile(procStat)
		if err != nil {
			return -1
		}
		line := strings.SplitN(string(b), "\n", 2)[0]
		f := strings.Fields(line)
		if len(f) < 5 || f[0] != "cpu" {
			return -1
		}
		var total, idle uint64
		for i, v := range f[1:] {
			n, err := strconv.ParseUint(v, 10, 64)
			if err != nil {
				return -1
			}
			if i >= 8 { // guest and guest_nice are already counted in user and nice
				break
			}
			total += n
			if i == 3 || i == 4 { // idle, iowait
				idle += n
			}
		}
		dIdle, dTotal := idle-prevIdle, total-prevTotal
		first := prevTotal == 0
		prevIdle, prevTotal = idle, total
		if first || dTotal == 0 {
			return -1
		}
		return int(math.Round(100 * float64(dTotal-dIdle) / float64(dTotal)))
	}
}

// gpuUtil returns the GPU's utilization (%), or -1 if unavailable: an AMD GPU's
// gpu_busy_percent (the card with the most VRAM, so a discrete card wins over an integrated
// one that the desktop keeps busy), else NVIDIA GPU 0 from nvidia-smi (if it answers within
// nvidiaSMITimeout). It's the same signal coolerlink's status rain keys off.
func gpuUtil() int {
	if u := amdGPUBusy(); u >= 0 {
		return u
	}
	out, err := nvidiaSMI("--query-gpu=utilization.gpu")
	if err != nil {
		return -1
	}
	n, err := strconv.Atoi(strings.TrimSpace(strings.SplitN(strings.TrimSpace(string(out)), "\n", 2)[0]))
	if err != nil {
		return -1
	}
	return n
}

// drmRoot is where the kernel lists GPUs (a var for tests).
var drmRoot = "/sys/class/drm"

// amdGPUBusy returns gpu_busy_percent of the amdgpu card with the most VRAM, or -1 if there's
// no amdgpu card that reports it.
func amdGPUBusy() int {
	cards, _ := filepath.Glob(filepath.Join(drmRoot, "card[0-9]*", "device", "gpu_busy_percent"))
	best, bestVRAM := -1, int64(-1)
	for _, f := range cards {
		dev := filepath.Dir(f)
		if drv, err := os.Readlink(filepath.Join(dev, "driver")); err != nil || filepath.Base(drv) != "amdgpu" {
			continue
		}
		busy, err := readPercent(f)
		if err != nil {
			continue
		}
		vram, err := readInt(filepath.Join(dev, "mem_info_vram_total"))
		if err != nil {
			vram = 0
		}
		if vram > bestVRAM {
			best, bestVRAM = busy, vram
		}
	}
	return best
}

// readPercent reads a 0..100 value; anything else is an error.
func readPercent(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return 0, err
	}
	if n < 0 || n > 100 {
		return 0, fmt.Errorf("%s: %d is not a percentage", path, n)
	}
	return n, nil
}

func readInt(path string) (int64, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
}

// smoothUtil folds one load sample into an EMA (~3-4 samples of memory), mirroring
// coolerlink's smoothing so both ends of the theme flip state together — and so a
// threshold-straddling load can't flap the pumps (each flip is a device write).
func smoothUtil(ema float64, u int) float64 {
	if u < 0 {
		return ema
	}
	return 0.7*ema + 0.3*float64(u)
}

// StatusSetter sets one device (or output) to a solid color without saving it to the device,
// e.g. Leakshield.SetColorLive.
type StatusSetter func(r, g, b byte) error

// StatusOut is one output in a load mode, with its idle and busy colors.
type StatusOut struct {
	Set        StatusSetter
	Idle, Busy [3]byte
}

// RunLoadUntil drives outs from spec's load until stop is closed: each output's idle color,
// or its busy color while the smoothed load is at or above spec.Threshold. It writes ONLY on
// an idle<->busy change (a handful of writes an hour), and the setters skip the save report,
// so it causes no EEPROM wear.
func RunLoadUntil(stop <-chan struct{}, interval time.Duration, spec *LoadSpec, outs ...StatusOut) {
	sample := spec.sampler()
	busy, first := false, true
	ema := 0.0
	for {
		u := sample()
		ema = smoothUtil(ema, u)
		nowBusy := ema >= spec.Threshold
		if first || nowBusy != busy {
			state := "idle"
			if nowBusy {
				state = "busy"
			}
			for _, o := range outs {
				if stopped(stop) {
					return
				}
				c := o.Idle
				if nowBusy {
					c = o.Busy
				}
				if err := o.Set(c[0], c[1], c[2]); err != nil {
					log.Printf("%s: set color failed: %v", spec.Label, err)
				}
			}
			log.Printf("%s: %s (%s %.0f%%)", spec.Label, state, spec.Source, ema)
			busy, first = nowBusy, false
		}
		select {
		case <-stop:
			return
		case <-time.After(interval):
		}
	}
}

// stopped reports whether stop has been closed, without blocking.
func stopped(stop <-chan struct{}) bool {
	select {
	case <-stop:
		return true
	default:
		return false
	}
}

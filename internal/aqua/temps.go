package aqua

import (
	"context"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// hwmonRoot is where the kernel exposes hardware monitoring sensors (a var for tests).
var hwmonRoot = "/sys/class/hwmon"

// cpuHwmon lists CPU temperature drivers and the label of their package/die reading, in order
// of preference ("" = temp1_input).
var cpuHwmon = []struct{ name, label string }{
	{"k10temp", "Tctl"},
	{"zenpower", "Tdie"},
	{"coretemp", "Package id 0"},
}

// hwmonTemp returns the temperature (°C) of the first hwmon device named name whose label
// matches label (or temp1_input when label is ""), or NaN.
func hwmonTemp(name, label string) float64 {
	dirs, _ := filepath.Glob(filepath.Join(hwmonRoot, "hwmon*"))
	for _, d := range dirs {
		n, err := os.ReadFile(filepath.Join(d, "name"))
		if err != nil || strings.TrimSpace(string(n)) != name {
			continue
		}
		input := filepath.Join(d, "temp1_input")
		if label != "" {
			labels, _ := filepath.Glob(filepath.Join(d, "temp*_label"))
			input = ""
			for _, l := range labels {
				b, err := os.ReadFile(l)
				if err == nil && strings.TrimSpace(string(b)) == label {
					input = strings.TrimSuffix(l, "_label") + "_input"
					break
				}
			}
			if input == "" {
				input = filepath.Join(d, "temp1_input")
			}
		}
		b, err := os.ReadFile(input)
		if err != nil {
			continue
		}
		milli, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil {
			continue
		}
		return float64(milli) / 1000
	}
	return math.NaN()
}

// CPUTemp returns the CPU package temperature (°C), or NaN if no known sensor is found.
func CPUTemp() float64 {
	for _, c := range cpuHwmon {
		if t := hwmonTemp(c.name, c.label); !math.IsNaN(t) {
			return t
		}
	}
	return math.NaN()
}

// GPUTemp returns GPU 0's temperature (°C) from nvidia-smi, else the first amdgpu's edge
// sensor, or NaN. Readings are cached for gpuTempTTL: nvidia-smi is a process spawn, and the
// Farbwerk feed and every Blend: GPU Temp output ask for it.
func GPUTemp() float64 {
	gpuTempMu.Lock()
	defer gpuTempMu.Unlock()
	if time.Since(gpuTempAt) < gpuTempTTL {
		return gpuTempVal
	}
	gpuTempVal, gpuTempAt = readGPUTemp(), time.Now()
	return gpuTempVal
}

var (
	gpuTempMu  sync.Mutex
	gpuTempAt  time.Time
	gpuTempVal float64
	gpuTempTTL = 2 * time.Second
)

// nvidiaSMITimeout bounds an nvidia-smi call: it can hang while the driver is wedged, and its
// callers (the Farbwerk feed, Blend and status loops) must keep running.
const nvidiaSMITimeout = 2 * time.Second

// nvidiaSMI runs nvidia-smi for GPU 0 with one --query-gpu option, as bare CSV.
func nvidiaSMI(query string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), nvidiaSMITimeout)
	defer cancel()
	return exec.CommandContext(ctx, "nvidia-smi", "-i", "0", query,
		"--format=csv,noheader,nounits").Output()
}

func readGPUTemp() float64 {
	out, err := nvidiaSMI("--query-gpu=temperature.gpu")
	if err == nil {
		if t, err := strconv.ParseFloat(strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0]), 64); err == nil {
			return t
		}
	}
	return hwmonTemp("amdgpu", "edge")
}

// FarbwerkSensors returns the software sensor values Akvarell feeds the Farbwerk: each from its
// source in the settings (SoftSensorConfig; none by default), except that a load mode's
// sensor (System Load 3, Gaming Load 4) carries that load (0 idle / 100 busy) while a
// Farbwerk output is in it (see SetFarbwerkLoad). NaN = unset.
func FarbwerkSensors() [4]float64 {
	var temps [4]float64
	for i, id := range SoftSensorConfig(SoftFarbwerk) {
		temps[i] = SoftSourceValue(id)
	}
	for _, mode := range LoadModeNames {
		if load := farbwerkLoad(mode); !math.IsNaN(load) {
			temps[LoadModes[mode].FWSensor-1] = load
		}
	}
	return temps
}

// FarbwerkLoadSensors returns the Farbwerk software sensors a load mode has taken over (an
// output is in it), with the mode's name: sensor number -> "System Load" / "Gaming Load".
func FarbwerkLoadSensors() map[int]string {
	fwLoadMu.Lock()
	defer fwLoadMu.Unlock()
	out := map[int]string{}
	for mode, st := range fwLoad {
		if st.on {
			out[LoadModes[mode].FWSensor] = LoadModes[mode].Label
		}
	}
	return out
}

type fwLoadState struct {
	on, busy bool
	ema      float64
	sample   func() int
}

var (
	fwLoadMu sync.Mutex
	fwLoad   = map[string]*fwLoadState{}
)

// SetFarbwerkLoad says whether a Farbwerk output is in load mode mode, so its software
// sensor carries that load (otherwise it carries its own source, and the load isn't polled).
func SetFarbwerkLoad(mode string, on bool) {
	spec := LoadSpecOf(mode)
	if spec == nil {
		return
	}
	fwLoadMu.Lock()
	defer fwLoadMu.Unlock()
	st := fwLoad[mode]
	if st == nil {
		st = &fwLoadState{}
		fwLoad[mode] = st
	}
	if on && !st.on {
		st.ema, st.busy, st.sample = 0, false, spec.sampler()
	}
	st.on = on
}

// farbwerkLoad is a load mode's software sensor value: 100 while its smoothed load is at or
// above the mode's threshold, else 0 (the same rule as RunLoadUntil), or unset (NaN) while
// no output is in it. Called once a second by the sensor feed.
func farbwerkLoad(mode string) float64 {
	fwLoadMu.Lock()
	defer fwLoadMu.Unlock()
	st, spec := fwLoad[mode], LoadSpecOf(mode)
	if st == nil || !st.on || spec == nil {
		return math.NaN()
	}
	threshold, alpha := spec.Tuned(time.Second) // called once a second
	st.ema = smoothUtil(st.ema, st.sample(), alpha)
	if busy := st.ema >= threshold; busy != st.busy {
		st.busy = busy
		log.Printf("farbwerk: %s %s (%s %.0f%%)", spec.Label, map[bool]string{true: "busy", false: "idle"}[busy], spec.Source, st.ema)
	}
	if st.busy {
		return 100
	}
	return 0
}

// RunFarbwerkSensors feeds the Farbwerk's software sensors (FarbwerkSensors) once a second
// until stop is closed (unset ones too: the Farbwerk takes all four in one report), like aquasuite does (GPUTemp is cached, so nvidia-smi runs at most
// every couple of seconds).
func RunFarbwerkSensors(f *Farbwerk, stop <-chan struct{}) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	failing := false
	for {
		temps := FarbwerkSensors()
		err := f.SetSoftwareSensors(temps)
		if err == nil {
			noteSoftFed(SoftFarbwerk, temps[:])
		}
		if err != nil {
			if !failing {
				hint := "the Farbwerk may need a USB reset"
				if deviceGone(err) {
					hint = "the Farbwerk is off the USB bus; they're sent again once it's back"
				}
				log.Printf("farbwerk: software sensors: %v (%s)", err, hint)
			}
			failing = true
		} else {
			if failing {
				log.Printf("farbwerk: software sensors accepted again")
			}
			failing = false
		}
		select {
		case <-stop:
			return
		case <-t.C:
		}
	}
}

package service

// The LEAKSHIELD's alarms on the plugin page: "alarms" reads their settings from the device,
// "alarms_set" changes some of them. Only the page has these, behind CoolerControl's sign-in,
// not the settings socket: any program of the desktop user's can use that one, and switching
// the leak alarms off or having them press the power switch shouldn't be up to it. (The CLI
// needs sudo for the same.)

import (
	"log"
	"strings"

	"akvarell/internal/aqua"
)

// pageAlarm is one alarm setting with its value, as "akvarell ls alarms" shows it.
type pageAlarm struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"` // aqua.LSSwitch, LSNumber or LSAction
	Value string `json:"value"`
	Min   int    `json:"min,omitempty"`
	Max   int    `json:"max,omitempty"`
	Unit  string `json:"unit,omitempty"`
}

// pageStatus is what the LEAKSHIELD reports now: the fill level and the active alarms.
type pageStatus struct {
	Fill   float64  `json:"fill"`
	Active []string `json:"active"`
}

func leakshieldStatus() *pageStatus {
	s, ok := aqua.LastLSStatus()
	if !ok {
		return nil
	}
	return &pageStatus{Fill: s.FillPct, Active: append([]string{}, s.Active()...)}
}

type alarmDevice interface {
	Config() ([]byte, error)
	SetAlarms(changes []string) ([]byte, error)
}

func alarmsReply(dev alarmDevice, req uiRequest) uiResponse {
	var cfg []byte
	var err error
	if req.Op == "alarms_set" {
		if len(req.Changes) == 0 {
			return uiResponse{Error: "alarms_set needs changes"}
		}
		if cfg, err = dev.SetAlarms(req.Changes); err == nil {
			log.Printf("LEAKSHIELD: alarm settings changed on the Akvarell page: %s", strings.Join(req.Changes, ", "))
			cfg, err = dev.Config() // as the device has them now
		}
	} else {
		cfg, err = dev.Config()
	}
	if err != nil {
		return uiResponse{Error: err.Error()}
	}
	out := uiResponse{OK: true, LSStatus: leakshieldStatus()}
	for _, a := range aqua.LSAlarmSettings {
		out.Alarms = append(out.Alarms, pageAlarm{a.Name, a.Kind, a.Get(cfg), a.Min, a.Max, a.Unit})
	}
	return out
}

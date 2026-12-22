package service

import (
	"time"

	"aquapx/internal/aqua"
)

// backupTick is how often the backup scheduler checks what's due.
var backupTick = time.Minute

// backupRunner is the plugin's backup scheduler (created by RunBackups).
func (s *Server) backupRunner() *aqua.BackupRunner {
	s.backupOnce.Do(func() {
		s.backups = &aqua.BackupRunner{Devices: s.backupDevices, Version: pluginVersion}
	})
	return s.backups
}

// backupDevices are the devices open now, with their USB serials.
func (s *Server) backupDevices() aqua.BackupDevices {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return aqua.BackupDevices{D5Next: s.dev, Leakshield: s.ls, Farbwerk: s.fw, HighFlowNext: s.hfn, Serials: aqua.DeviceSerials()}
}

// RunBackups takes the scheduled backups, prunes and monitors them (see aqua.BackupRunner)
// until stop is closed (nil: forever).
func (s *Server) RunBackups(stop <-chan struct{}) {
	r := s.backupRunner()
	for {
		r.Tick()
		select {
		case <-stop:
			return
		case <-time.After(backupTick):
		}
	}
}

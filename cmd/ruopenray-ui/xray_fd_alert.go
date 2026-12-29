package main

import (
	"context"
	"fmt"
	"log"
	"runtime"
	"time"

	rsystem "github.com/AceAsket/RuOpenRay/internal/system"
)

func xrayFDHigh(used, limit int) bool {
	return limit > 0 && int64(used)*4 >= int64(limit)*3
}

// Arm again below 70% so brief oscillations at 75% do not flood the audit log.
type fdAlert struct{ active bool }

func (a *fdAlert) crossing(used, limit int) bool {
	if limit <= 0 {
		return false
	}
	if int64(used)*10 < int64(limit)*7 {
		a.active = false
	}
	if !a.active && xrayFDHigh(used, limit) {
		a.active = true
		return true
	}
	return false
}

func (s *serverState) monitorXrayFD(ctx context.Context) {
	if runtime.GOOS != "linux" {
		return
	}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	var alert fdAlert
	var lastPID string
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, pid := rsystem.ProcessUptimeSeconds(s.cfg.ServiceName)
			used, limit, ok := readXrayFD(pid)
			if !ok {
				continue
			}
			if lastPID != pid {
				lastPID, alert = pid, fdAlert{}
			}
			if alert.crossing(used, limit) {
				msg := fmt.Sprintf("Xray использует %d из %d файловых дескрипторов (%.1f%%). Порог предупреждения 75%%.", used, limit, 100*float64(used)/float64(limit))
				log.Print(msg)
				s.recordAudit(nil, "xray-fd-warning", false, msg)
				_ = s.sendNotification("degraded", "RuOpenRay — нагрузка на Xray", msg)
			}
		}
	}
}

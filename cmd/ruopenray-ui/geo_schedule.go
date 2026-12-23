package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/AceAsket/RuOpenRay/internal/geodata"
)

func (s *serverState) geoSchedulePath() string {
	return filepath.Join(s.cfg.DataDir, "geo-schedule.json")
}

func (s *serverState) geoSchedule() map[string]any {
	defaults := map[string]any{
		"enabled": false, "interval": "weekly", "weekday": "0", "time": "04:20",
		"preset": "nidelon", "presets": []string{"nidelon"}, "customSourceIds": []string{}, "backup": false, "skipUnusedGeoip": false,
	}
	body, err := os.ReadFile(s.geoSchedulePath())
	if err != nil {
		return defaults
	}
	var saved map[string]any
	if json.Unmarshal(body, &saved) != nil {
		return defaults
	}
	for key, value := range defaults {
		if _, ok := saved[key]; !ok {
			saved[key] = value
		}
	}
	return saved
}

func (s *serverState) buildGeoSchedule(payload map[string]any) (map[string]any, string) {
	presets := stringList(payload["presets"])
	if len(presets) == 0 {
		if preset := strings.TrimSpace(fmt.Sprint(payload["preset"])); preset != "" && preset != "<nil>" {
			presets = append(presets, preset)
		}
	}
	if len(presets) == 0 {
		presets = []string{"loyalsoldier"}
	}
	hour, minute := geodata.CleanScheduleTime(fmt.Sprint(payload["time"]))
	weekday := geodata.CleanWeekday(fmt.Sprint(payload["weekday"]))
	skipUnusedGeoip := boolPayload(s.geoSchedule(), "skipUnusedGeoip", false)
	if _, has := payload["skipUnusedGeoip"]; has {
		skipUnusedGeoip = boolPayload(payload, "skipUnusedGeoip", false)
	}
	schedule := map[string]any{
		"enabled": boolPayload(payload, "enabled", false), "interval": firstNonEmpty(fmt.Sprint(payload["interval"]), "weekly"),
		"weekday": fmt.Sprint(weekday), "time": fmt.Sprintf("%02d:%02d", hour, minute), "presets": presets,
		"preset": presets[0], "customSourceIds": stringList(payload["customSourceIds"]), "backup": boolPayload(payload, "backup", false),
		"geoipUrl": trimmedPayloadString(payload, "geoipUrl"), "geositeUrl": trimmedPayloadString(payload, "geositeUrl"), "skipUnusedGeoip": skipUnusedGeoip,
	}
	const marker = "# RuOpenRay geo update"
	line := ""
	if schedule["enabled"] == true {
		hour, minute := geodata.CleanScheduleTime(fmt.Sprint(schedule["time"]))
		weekday := geodata.CleanWeekday(fmt.Sprint(schedule["weekday"]))
		dow := "*"
		if fmt.Sprint(schedule["interval"]) == "weekly" {
			dow = fmt.Sprint(weekday)
		}
		binary := os.Args[0]
		if !filepath.IsAbs(binary) {
			binary = "/usr/bin/ruopenray-ui"
		}
		env := s.maintenanceEnvironment()
		line = fmt.Sprintf("%d %d * * %s %s %s --geo-update-scheduled >/tmp/ruopenray-geo-update.log 2>&1 %s", minute, hour, dow, env, geodata.ShellQuote(binary), marker)
	}
	return schedule, line
}

func (s *serverState) saveGeoSchedule(payload map[string]any) map[string]any {
	const marker = "# RuOpenRay geo update"
	schedule, line := s.buildGeoSchedule(payload)
	cron := saveCronSchedule(s.geoSchedulePath(), schedule, marker, line)
	return map[string]any{"ok": cron["ok"], "schedule": s.geoSchedule(), "cron": cron, "status": s.geoStatus(), "stdout": cron["stdout"], "stderr": cron["stderr"]}
}

func (s *serverState) runScheduledGeoUpdate() map[string]any {
	schedule := s.geoSchedule()
	if schedule["enabled"] != true {
		return map[string]any{"ok": true, "stdout": "Расписание geo выключено"}
	}
	return s.updateGeo(schedule)
}

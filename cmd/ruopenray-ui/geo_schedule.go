package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/AceAsket/RuOpenRay/internal/geodata"
)

func (s *serverState) geoSchedulePath() string {
	return filepath.Join(s.cfg.DataDir, "geo-schedule.json")
}

func (s *serverState) geoSchedule() map[string]any {
	defaults := map[string]any{
		"enabled": false, "interval": "weekly", "weekday": "0", "time": "04:20",
		"preset": "nidelon", "presets": []string{"nidelon"}, "customSourceIds": []string{}, "backup": false,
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

func (s *serverState) saveGeoSchedule(payload map[string]any) map[string]any {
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
	schedule := map[string]any{
		"enabled": boolPayload(payload, "enabled", false), "interval": firstNonEmpty(fmt.Sprint(payload["interval"]), "weekly"),
		"weekday": fmt.Sprint(weekday), "time": fmt.Sprintf("%02d:%02d", hour, minute), "presets": presets,
		"preset": presets[0], "customSourceIds": stringList(payload["customSourceIds"]), "backup": boolPayload(payload, "backup", false),
		"geoipUrl": trimmedPayloadString(payload, "geoipUrl"), "geositeUrl": trimmedPayloadString(payload, "geositeUrl"),
	}
	body, _ := json.MarshalIndent(schedule, "", "  ")
	if err := writeFileAtomic(s.geoSchedulePath(), body, 0o600); err != nil {
		return map[string]any{"ok": false, "stderr": err.Error(), "schedule": s.geoSchedule()}
	}
	cron := s.installGeoCron(schedule)
	return map[string]any{"ok": cron["ok"], "schedule": schedule, "cron": cron, "status": s.geoStatus(), "stdout": cron["stdout"], "stderr": cron["stderr"]}
}

func (s *serverState) installGeoCron(schedule map[string]any) map[string]any {
	if runtime.GOOS == "windows" {
		return map[string]any{"ok": true, "stdout": "dev-mode: расписание сохранено без установки cron"}
	}
	const marker = "# RuOpenRay geo update"
	rootCrontab := "/etc/crontabs/root"
	body, err := os.ReadFile(rootCrontab)
	if err != nil && !os.IsNotExist(err) {
		return map[string]any{"ok": false, "stderr": "Не удалось прочитать crontab: " + err.Error()}
	}
	var lines []string
	for _, line := range strings.Split(string(body), "\n") {
		if strings.Contains(line, marker) || strings.TrimSpace(line) == "" {
			continue
		}
		lines = append(lines, line)
	}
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
		lines = append(lines, fmt.Sprintf("%d %d * * %s %s %s --geo-update-scheduled >/tmp/ruopenray-geo-update.log 2>&1 %s", minute, hour, dow, env, geodata.ShellQuote(binary), marker))
	}
	content := strings.Join(lines, "\n")
	if strings.TrimSpace(content) != "" {
		content += "\n"
	}
	if err := os.MkdirAll(filepath.Dir(rootCrontab), 0o755); err != nil {
		return map[string]any{"ok": false, "stderr": err.Error()}
	}
	if err := writeFileAtomic(rootCrontab, []byte(content), 0o600); err != nil {
		return map[string]any{"ok": false, "stderr": err.Error()}
	}
	restart := runTimeout(10*time.Second, "/etc/init.d/cron", "restart")
	if restart["ok"] != true {
		return map[string]any{"ok": false, "stderr": "Расписание записано. Не удалось перезапустить cron: " + fmt.Sprint(restart["stderr"])}
	}
	return map[string]any{"ok": true, "stdout": "Расписание geo обновлено"}
}

func (s *serverState) runScheduledGeoUpdate() map[string]any {
	schedule := s.geoSchedule()
	if schedule["enabled"] != true {
		return map[string]any{"ok": true, "stdout": "Расписание geo выключено"}
	}
	return s.updateGeo(schedule)
}

package team

import (
	"fmt"
	"path/filepath"
	"strings"
)

// TimerName is the systemd user unit name (aoc-team-poll.service/.timer).
const TimerName = "aoc-team-poll"

// Units returns the systemd user service and timer for the poller. During
// December it polls every 15 minutes (AoC's limit for leaderboard JSON;
// the gateway enforces it too); the rest of the year once a day, for late
// stars. exe must be an absolute path.
func Units(exe string, env map[string]string) (service, timer string) {
	return UnitsFor(Unit{
		Name: TimerName, Description: "aoc: snapshot the team's private leaderboard into the stats repo",
		TimerDescription: "aoc: poll the team leaderboard (every 15 minutes in December, daily otherwise)",
		Exe:              exe, Args: "team poll", Env: env,
		Calendars: []string{"*-12-* *:07/15:00", "*-01..11-* 06:07:00"},
	})
}

// Unit describes a systemd user service run by a timer.
type Unit struct {
	Name, Description, TimerDescription string
	Exe, Args                           string
	Env                                 map[string]string
	Calendars                           []string
}

// UnitsFor renders a oneshot service and its timer.
func UnitsFor(u Unit) (service, timer string) {
	var envLines strings.Builder
	for _, k := range []string{"AOC_CONFIG_DIR", "AOC_DATA_DIR", "AOC_CACHE_DIR"} {
		if v := u.Env[k]; v != "" {
			fmt.Fprintf(&envLines, "Environment=%s=%s\n", k, systemdQuote(v))
		}
	}
	service = fmt.Sprintf(`# Written by aoc; remove it with the same command and -remove.
[Unit]
Description=%s
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
%sExecStart=%s %s
`, u.Description, envLines.String(), systemdQuote(u.Exe), u.Args)
	var cal strings.Builder
	for _, c := range u.Calendars {
		fmt.Fprintf(&cal, "OnCalendar=%s\n", c)
	}
	timer = fmt.Sprintf(`# Written by aoc; remove it with the same command and -remove.
[Unit]
Description=%s

[Timer]
%sRandomizedDelaySec=60
Persistent=true

[Install]
WantedBy=timers.target
`, u.TimerDescription, cal.String())
	return service, timer
}

// UnitDir is the systemd user unit directory under configHome
// ($XDG_CONFIG_HOME or ~/.config).
func UnitDir(configHome string) string { return filepath.Join(configHome, "systemd", "user") }

func systemdQuote(s string) string {
	if !strings.ContainsAny(s, " \t\"'\\$%") {
		return s
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `$$`, `%`, `%%`)
	return `"` + r.Replace(s) + `"`
}

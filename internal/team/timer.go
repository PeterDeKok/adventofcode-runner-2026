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
	var envLines strings.Builder
	for _, k := range []string{"AOC_CONFIG_DIR", "AOC_DATA_DIR", "AOC_CACHE_DIR"} {
		if v := env[k]; v != "" {
			fmt.Fprintf(&envLines, "Environment=%s=%s\n", k, systemdQuote(v))
		}
	}
	service = fmt.Sprintf(`# Written by aoc team timer; aoc team timer -remove removes it.
[Unit]
Description=aoc: snapshot the team's private leaderboard into the stats repo
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
%sExecStart=%s team poll
`, envLines.String(), systemdQuote(exe))
	timer = `# Written by aoc team timer; aoc team timer -remove removes it.
[Unit]
Description=aoc: poll the team leaderboard (every 15 minutes in December, daily otherwise)

[Timer]
OnCalendar=*-12-* *:07/15:00
OnCalendar=*-01..11-* 06:07:00
RandomizedDelaySec=60
Persistent=true

[Install]
WantedBy=timers.target
`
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

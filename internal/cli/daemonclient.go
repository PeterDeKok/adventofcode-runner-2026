package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/paths"
)

// DaemonSocketFor is the control socket of the daemon for this environment's
// data dir.
func DaemonSocketFor(getenv func(string) string) (string, error) {
	dirs, err := paths.Resolve(getenv)
	if err != nil {
		return "", err
	}
	return paths.DaemonSocket(dirs.Data, getenv), nil
}

// DaemonClient talks HTTP to the daemon over its control socket.
func DaemonClient(sock string, timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		},
	}}
}

// DaemonCall makes one API request to the daemon; ok is false when no
// daemon answers.
func DaemonCall(getenv func(string) string, method, path string, body, out any, timeout time.Duration) (ok bool, err error) {
	sock, err := DaemonSocketFor(getenv)
	if err != nil {
		return false, err
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, "http://aoc"+path, rd)
	req.Header.Set("Content-Type", "application/json")
	resp, err := DaemonClient(sock, timeout).Do(req)
	if err != nil {
		return false, nil // no daemon
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		json.Unmarshal(b, &e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return true, fmt.Errorf("daemon: %s", e.Error)
	}
	if out != nil {
		return true, json.Unmarshal(b, out)
	}
	return true, nil
}

type forwardResponse struct {
	Code    int    `json:"code"`
	Busy    bool   `json:"busy"`
	Stdout  string `json:"stdout"`
	Stderr  string `json:"stderr"`
	Confirm *struct {
		Prompt string `json:"prompt"`
		Nonce  string `json:"nonce"`
	} `json:"confirm"`
}

// forward runs a command inside the daemon (if one runs for this data dir)
// and relays its output; confirmations are asked here.
func forward(ctx context.Context, env Env, args []string, timeout time.Duration) (int, bool) {
	req := map[string]any{"args": args}
	var resp forwardResponse
	ok, err := DaemonCall(env.Getenv, "POST", "/api/command", req, &resp, timeout)
	if !ok {
		return 0, false
	}
	if err != nil {
		fmt.Fprintf(env.Stderr, "aoc: %v\n", err)
		return 1, true
	}
	if resp.Confirm != nil {
		yes := false
		if env.Confirm != nil {
			yes, err = env.Confirm(resp.Confirm.Prompt)
			if err != nil {
				fmt.Fprintf(env.Stderr, "aoc: %v\n", err)
				return 1, true
			}
		}
		if !yes {
			fmt.Fprintln(env.Stderr, "not confirmed; nothing sent")
			return 1, true
		}
		req["confirm"] = resp.Confirm.Nonce
		resp = forwardResponse{}
		if _, err := DaemonCall(env.Getenv, "POST", "/api/command", req, &resp, timeout); err != nil {
			fmt.Fprintf(env.Stderr, "aoc: %v\n", err)
			return 1, true
		}
	}
	io.WriteString(env.Stdout, resp.Stdout)
	io.WriteString(env.Stderr, resp.Stderr)
	return resp.Code, true
}

// printDaemonLine says whether a daemon runs and holds the cookie, with a
// warning when it cannot fetch.
func printDaemonLine(c *Ctx) {
	var st struct {
		Cookie    string `json:"cookie"`
		CookieWhy string `json:"cookie_why"`
		Dashboard string `json:"dashboard"`
	}
	ok, err := DaemonCall(c.Getenv, "GET", "/api/daemon", nil, &st, 2*time.Second)
	switch {
	case !ok:
		c.Printf("daemon: not running: nothing is fetched automatically (aoc daemon start)\n\n")
	case err != nil:
		c.Printf("daemon: %v\n\n", err)
	case st.Cookie == "locked":
		c.Printf("daemon: running, but the cookie is locked (%s): aoc daemon unlock\n\n", st.CookieWhy)
	case st.Cookie == "missing":
		c.Printf("daemon: running, no cookie stored: aoc cookie set\n\n")
	default:
		c.Printf("daemon: running (%s), dashboard %s\n\n", st.Cookie, st.Dashboard)
	}
}

// DaemonServiceUnit is the systemd user unit that runs the daemon at login.
func DaemonServiceUnit(c *Ctx) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return "", err
	}
	var env strings.Builder
	// PATH too: a login service gets systemd's, which may lack the language
	// tools (e.g. /usr/local/go/bin), and runs from the dashboard execute in
	// the daemon. `aoc daemon enable` again picks up a changed PATH.
	for _, k := range []string{"AOC_CONFIG_DIR", "AOC_DATA_DIR", "AOC_CACHE_DIR", "PATH"} {
		if v := c.Getenv(k); v != "" {
			fmt.Fprintf(&env, "Environment=%s=%q\n", k, v)
		}
	}
	return fmt.Sprintf(`# Written by aoc (setup or daemon enable); aoc daemon disable removes it.
[Unit]
Description=aoc daemon: session cookie, automatic fetching, scheduled jobs, dashboard
After=network-online.target

[Service]
%sExecStart=%q daemon run
Restart=on-failure
RestartSec=30

[Install]
WantedBy=default.target
`, env.String(), exe), nil
}

// DaemonService is the systemd user service name.
const DaemonService = "aoc-daemon"

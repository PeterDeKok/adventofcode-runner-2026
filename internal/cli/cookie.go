package cli

import (
	"bufio"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/gateway"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/secrets"
)

// cookieHelp is shown before asking for the session cookie.
const cookieHelp = `
The session cookie is your login on adventofcode.com. aoc needs it to fetch
your personal puzzle input and to submit answers. It is stored only in
  %s
(%s), sent only to adventofcode.com, and never given to solutions, printed,
or written into a repo.

Where to find it, while logged in on adventofcode.com:
  1. Open https://adventofcode.com and press F12 (developer tools).
  2. Firefox: tab "Storage" > Cookies > https://adventofcode.com
     Chrome, Edge, Brave: tab "Application" > Storage > Cookies > https://adventofcode.com
  3. In the row named "session", copy the Value: a long string of 0-9 and a-f.
Pasting more is fine too: "session=...", or a whole "Cookie:" request header
(Network tab > any request to adventofcode.com > Request Headers); aoc picks
out the session value. The input stays hidden while you paste.

`

var (
	sessionInRe = regexp.MustCompile(`(?i)(?:^|[\s;'"])session=([0-9a-z]+)`)
	hexRe       = regexp.MustCompile(`^[0-9a-f]+$`)
)

// ExtractCookie finds the session value in what was pasted: the value
// itself, "session=...", or a Cookie header holding it.
func ExtractCookie(pasted string) (string, error) {
	s := strings.TrimSpace(pasted)
	s = strings.TrimPrefix(s, "Cookie:")
	s = strings.TrimPrefix(s, "cookie:")
	s = strings.TrimSpace(s)
	v := s
	if m := sessionInRe.FindStringSubmatch(s); m != nil {
		v = m[1]
	} else if strings.ContainsAny(s, "=; \t") {
		return "", errors.New("there is no session=... in that; copy the Value of the \"session\" cookie")
	}
	v = strings.ToLower(v)
	switch {
	case v == "":
		return "", errors.New("empty")
	case !hexRe.MatchString(v):
		return "", errors.New("a session cookie consists of 0-9 and a-f only; that is something else")
	case len(v) < 64 || len(v) > 256:
		return "", fmt.Errorf("a session cookie is a long hex string (usually 128 characters); that one has %d", len(v))
	}
	return v, nil
}

// askCookie explains the cookie and asks for it until a valid one is
// pasted, or Enter skips ("" returned).
func askCookie(c *Ctx, a *app.App, skipHint string) (string, error) {
	how := "readable by you alone"
	if a.Config.SecretStore() == secrets.KindAgent {
		how = "encrypted with a key from your SSH agent"
	}
	c.Printf(cookieHelp, a.Config.SecretsDir(), how)
	for {
		line, err := c.Ask("Session cookie ("+skipHint+"): ", true)
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(line) == "" {
			return "", nil
		}
		v, err := ExtractCookie(line)
		if err == nil {
			return v, nil
		}
		fmt.Fprintf(c.Stderr, "  not stored: %v; try again (Enter skips)\n", err)
	}
}

// storeCookie stores the cookie and says so (length and last characters
// only, so you can tell it is the one you meant).
func storeCookie(c *Ctx, a *app.App, v string) error {
	if err := a.Secrets.Set(secrets.SessionCookie, v); err != nil {
		return err
	}
	// A new cookie resumes auto-fetch paused on a rejected one.
	if err := a.Cache().ClearAuth(); err != nil {
		return err
	}
	where := "in plain text in " + a.Config.SecretsDir() + " (readable by you alone)"
	if a.Config.SecretStore() == secrets.KindAgent {
		where = "encrypted in " + a.Config.SecretsDir() + "/vault.json (key from your SSH agent)"
	}
	c.Printf("  -> stored %s; %d characters, ends ...%s\n", where, len(v), v[len(v)-4:])
	// A running daemon reads it again (one agent approval for the agent store).
	if ok, err := DaemonCall(c.Getenv, "POST", "/api/daemon/unlock", nil, nil, 3*time.Minute); ok {
		if err != nil {
			fmt.Fprintf(c.Stderr, "  -> the daemon could not read it: %v\n", err)
		} else {
			c.Printf("  -> the running daemon uses it now\n")
		}
	}
	return nil
}

// readCookieStdin reads a pasted cookie from stdin (non-interactive).
func readCookieStdin(c *Ctx) (string, error) {
	l, err := bufio.NewReader(c.Stdin).ReadString('\n')
	if err != nil && l == "" {
		return "", errors.New("no cookie on stdin")
	}
	return ExtractCookie(l)
}

// checkCookie makes one request to adventofcode.com that needs the cookie
// (your input for day 1 of the previous event) and prints the outcome.
func checkCookie(c *Ctx, a *app.App, year int) error {
	msg, err := cookieCheck(c, a, year)
	if err != nil {
		return err
	}
	c.Printf("  -> %s\n", msg)
	return nil
}

// cookieCheck is checkCookie's request; it returns the outcome as text,
// including whether the cookie belongs to the account of an input you have.
func cookieCheck(c *Ctx, a *app.App, year int) (string, error) {
	if a.BaseURL != "" {
		return "not checked: talking to a fake server", nil
	}
	gw, err := a.Gateway()
	if err != nil {
		return "", err
	}
	prev := year - 1
	body, _, err := gw.Input(c, prev, 1)
	if errors.Is(err, gateway.ErrAuth) {
		return "", errors.New("adventofcode.com did not accept the cookie (logged out, or a different value?): copy it again")
	}
	if err != nil {
		return "", fmt.Errorf("the check could not reach adventofcode.com: %w", err)
	}
	cur, ok, _ := a.Inputs.Personal(prev, 1)
	switch {
	case ok && cur.ID == inputs.ID(body):
		return fmt.Sprintf("the cookie works, and it is the account of the %d day 1 input you already have", prev), nil
	case ok:
		return fmt.Sprintf("the cookie works, but %d day 1 differs from the input you have: a different account?", prev), nil
	}
	if _, err := a.Inputs.Add(prev, 1, body, inputs.Answers{Kind: inputs.KindInput, Personal: true}); err != nil {
		return "", err
	}
	return fmt.Sprintf("the cookie works (your %d day 1 input was fetched and stored)", prev), nil
}

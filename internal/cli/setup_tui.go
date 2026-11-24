package cli

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/secrets"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/tui"
)

// setupScreens runs setup in the terminal UI: the wizard on the first run,
// the settings list afterwards.
func setupScreens(c *Ctx, d *Draft, t tui.Terminal, st tui.Style) error {
	if d.FirstRun {
		return wizard(c, d, t, st)
	}
	return settingsList(c, d, t, st)
}

// title names the year and the repo setup works on, on every screen.
func title(d *Draft) string {
	repo := tildeHome(d.repoAbs(), d.c.home())
	if d.RepoWhere() == "new" {
		repo = d.RepoSetting()
	}
	return fmt.Sprintf("aoc setup · %d · %s", d.Year, repo)
}

// doneLine shows an answered field: ✓ Title  value  (what it does).
func doneLine(st tui.Style, d *Draft, f Field) string {
	v := f.Value(d)
	if v == "" {
		v = "-"
	}
	line := st.Green("✓") + " " + fmt.Sprintf("%-16s", f.Title) + " " + v
	if f.Says != nil {
		line += "  " + st.Dim(f.Says(d))
	}
	return line
}

// edit asks for one field; it returns NavBack when the person went back.
func edit(t tui.Terminal, st tui.Style, page tui.Page, d *Draft, f Field) (tui.Nav, error) {
	page.Heading, page.Help = f.Title, f.Help
	for {
		var v string
		var nav tui.Nav
		var err error
		switch f.Kind {
		case KindChoice, KindBool:
			opts := f.Options(d)
			if len(opts) == 0 { // e.g. no key in the agent
				msg := []string{"   " + st.Red("Nothing to choose from.")}
				if f.Key == "agent_key" {
					_, kerr := d.AgentKeys()
					why := "your SSH agent offers no ssh-ed25519 key"
					if kerr != nil {
						why = kerr.Error()
					}
					msg = append(msg, "   "+why+".", "   Add a dedicated key to your agent, or go back and choose another store.")
				}
				if err := tui.Show(t, st, page, msg, "any key: back"); err != nil {
					return tui.NavBack, err
				}
				return tui.NavBack, nil
			}
			v, nav, err = tui.Select(t, st, page, opts, f.Get(d))
			if err == nil && nav == tui.NavNext {
				err = f.Set(d, v)
				if err != nil {
					page.Help = f.Help + "\n\n" + st.Red("✗ "+err.Error())
					continue
				}
			}
		default:
			v, nav, err = tui.Input(t, st, page, tui.InputOptions{
				Value: f.Get(d), Secret: f.Kind == KindSecret,
				Placeholder: map[bool]string{true: "paste it here (hidden)", false: ""}[f.Kind == KindSecret],
				Validate: func(v string) error {
					if f.Confirm != nil && f.Confirm(d, v) != "" {
						return nil // asked next
					}
					return f.Set(d, v)
				},
			})
			if err == nil && nav == tui.NavNext && f.Confirm != nil {
				if q := f.Confirm(d, v); q != "" {
					ans, n2, err := tui.Select(t, st, tui.Page{Title: page.Title, Right: page.Right, Heading: f.Title, Help: q, Done: page.Done},
						[]tui.Option{{Value: "no", Label: "no", Help: "choose another directory"}, {Value: "yes", Label: "yes", Help: "use it anyway"}}, "no")
					if err != nil {
						return tui.NavBack, err
					}
					if n2 == tui.NavBack || ans == "no" {
						continue
					}
					d.Force = true
					if err := f.Set(d, v); err != nil {
						page.Help = f.Help + "\n\n" + st.Red("✗ "+err.Error())
						continue
					}
				}
			}
		}
		if err != nil {
			return tui.NavBack, err
		}
		return nav, nil
	}
}

// wizard asks the first-run settings one per screen, then shows them for
// review; nothing is written before the person confirms.
func wizard(c *Ctx, d *Draft, t tui.Terminal, st tui.Style) error {
	all := Fields()
	i := 0
	for {
		var steps []Field
		for _, f := range all {
			if f.First && f.Shown(d) {
				steps = append(steps, f)
			}
		}
		if i >= len(steps) {
			break
		}
		var done []string
		for _, f := range steps[:i] {
			done = append(done, doneLine(st, d, f))
		}
		page := tui.Page{Title: title(d), Right: fmt.Sprintf("step %d of %d", i+1, len(steps)), Done: done}
		nav, err := edit(t, st, page, d, steps[i])
		if err != nil {
			return err
		}
		if nav == tui.NavBack {
			if i > 0 {
				i--
			}
			continue
		}
		i++
	}
	return review(c, d, t, st, "Review", "Nothing is written yet. Enter changes a setting; w writes them all.", true)
}

// rows renders the shown fields as list rows, grouped by section.
func rows(d *Draft, fields []Field, first bool) ([]tui.Row, []int) {
	var out []tui.Row
	var idx []int
	section := ""
	for i, f := range fields {
		if !f.Shown(d) || (first && !f.First) {
			continue
		}
		if f.Section != section {
			section = f.Section
			out = append(out, tui.Row{Label: section, Header: true})
			idx = append(idx, -1)
		}
		status := ""
		if f.Status != nil {
			status = f.Status(d)
		}
		v := f.Value(d)
		if v == "" {
			v = "-"
		}
		out = append(out, tui.Row{Label: f.Title, Value: v, Status: status})
		idx = append(idx, i)
	}
	return out, idx
}

// review lists the settings for a last look (first run) and writes them.
func review(c *Ctx, d *Draft, t tui.Terminal, st tui.Style, heading, help string, first bool) error {
	fields := Fields()
	sel := 0
	for {
		rs, idx := rows(d, fields, first)
		a, err := tui.List(t, st, tui.Page{Title: title(d), Right: "review", Heading: heading, Help: help}, rs, sel,
			"w", "↑/↓ move · enter change · w write settings · q quit without writing")
		if err != nil {
			return err
		}
		sel = a.Index
		switch a.Kind {
		case tui.ListQuit:
			return errors.New("setup cancelled; nothing was written")
		case tui.ListEdit:
			if i := idx[a.Index]; i >= 0 {
				if _, err := edit(t, st, tui.Page{Title: title(d), Right: "review"}, d, fields[i]); err != nil {
					return err
				}
			}
		case tui.ListKey:
			return applyScreen(c, d, t, st)
		}
	}
}

// settingsList is setup on later runs: every setting in one navigable list.
func settingsList(c *Ctx, d *Draft, t tui.Terminal, st tui.Style) error {
	fields := Fields()
	orig := d.P
	origAuto := d.Autostart
	dirty := func() bool {
		return !reflect.DeepEqual(orig, d.P) || d.Cookie != "" || d.Autostart != origAuto || d.AddTags
	}
	sel := 0
	note := ""
	for {
		rs, idx := rows(d, fields, false)
		hint := "↑/↓ move · enter change · c check cookie · s save · q quit"
		right := d.a.Config.ProfilePath()
		if dirty() {
			right = "unsaved changes"
		}
		help := "Your settings. Changes are written when you save."
		if note != "" {
			help = note
		}
		a, err := tui.List(t, st, tui.Page{Title: "aoc settings", Right: right, Help: help}, rs, sel, "sc", hint)
		if err != nil {
			return err
		}
		sel, note = a.Index, ""
		switch {
		case a.Kind == tui.ListQuit:
			if !dirty() {
				return nil
			}
			ans, _, err := tui.Select(t, st, tui.Page{Title: "aoc settings", Heading: "Unsaved changes", Help: "Quit without saving them?"},
				[]tui.Option{{Value: "back", Label: "back", Help: "keep editing"}, {Value: "save", Label: "save", Help: "save, then quit"}, {Value: "discard", Label: "discard", Help: "quit without saving"}}, "back")
			if err != nil {
				return err
			}
			switch ans {
			case "save":
				return applyScreen(c, d, t, st)
			case "discard":
				return nil
			}
		case a.Kind == tui.ListEdit:
			if i := idx[a.Index]; i >= 0 {
				if _, err := edit(t, st, tui.Page{Title: "aoc settings", Right: right}, d, fields[i]); err != nil {
					return err
				}
			}
		case a.Rune == 's':
			if err := applyScreen(c, d, t, st); err != nil {
				return err
			}
			orig, origAuto = d.P, d.Autostart
			d.Cookie = ""
			d.cookieStored, _ = secrets.Has(d.a.Secrets, secrets.SessionCookie)
			d.oldStore, d.oldSecrets, d.autostartWas = d.a.Config.SecretStore(), d.a.Secrets, d.Autostart
		case a.Rune == 'c':
			msg, err := runCookieCheck(c, d)
			if err != nil {
				note = st.Red("✗ cookie: " + err.Error())
			} else {
				note = st.Green("✓ " + msg)
			}
		}
	}
}

// applyScreen writes the draft and shows what happened.
func applyScreen(c *Ctx, d *Draft, t tui.Terminal, st tui.Style) error {
	page := tui.Page{Title: title(d), Right: "writing"}
	waiting := []string{"   Writing your settings..."}
	keyChanged := d.orig.Secret.AgentKey != "" && d.orig.Secret.AgentKey != d.P.Secret.AgentKey
	if (d.Cookie != "" || keyChanged) && storeOf(d) == secrets.KindAgent {
		waiting = append(waiting, "", "   "+st.Yellow("Approve the signature request in your SSH agent."))
	}
	t.Draw(strings.Join(append([]string{" " + st.Bold(page.Title), ""}, waiting...), "\n"), -1, 0)
	res, err := Apply(c, d)
	lines := resultLines(st, res)
	if err != nil {
		lines = append(lines, "   "+st.Red("✗ "+err.Error()))
	}
	if err == nil && d.Cookie != "" && d.a.BaseURL == "" {
		lines = append(lines, "")
		ans, _, serr := tui.Select(t, st, tui.Page{Title: title(d), Right: "done", Heading: "Check the cookie?",
			Help: fmt.Sprintf("One request to adventofcode.com, for your %d day 1 input. It also tells whether the cookie belongs to the account of an input you already have.", d.Year-1),
			Done: resultDone(st, res)},
			[]tui.Option{{Value: "yes", Label: "yes", Help: "check it now"}, {Value: "no", Label: "no", Help: "later: aoc cookie check"}}, "yes")
		if serr != nil {
			return serr
		}
		if ans == "yes" {
			if msg, cerr := runCookieCheck(c, d); cerr != nil {
				lines = append(lines, "   "+st.Red("✗ cookie: "+cerr.Error()))
			} else {
				lines = append(lines, "   "+st.Green("✓ "+msg))
			}
		}
	}
	if d.FirstRun && err == nil {
		lines = append(lines, "", "   "+st.Bold("Next"))
		for _, s := range NextSteps(d) {
			lines = append(lines, fmt.Sprintf("   %-20s %s", s.Cmd, st.Dim(s.Why)))
		}
	}
	if serr := tui.Show(t, st, tui.Page{Title: title(d), Right: "done", Heading: map[bool]string{true: "Done", false: "Not everything worked"}[err == nil]}, lines, "any key: continue"); serr != nil {
		return serr
	}
	if err == nil {
		d.FirstRun = false
	}
	return err
}

func resultLines(st tui.Style, res []Result) []string {
	var out []string
	for _, r := range res {
		switch r.Level {
		case "ok":
			out = append(out, "   "+st.Green("✓")+" "+r.Text)
		case "warn":
			out = append(out, "   "+st.Yellow("!")+" "+r.Text)
		default:
			out = append(out, "   "+st.Dim("· "+r.Text))
		}
	}
	return out
}

func resultDone(st tui.Style, res []Result) []string {
	var out []string
	for _, l := range resultLines(st, res) {
		out = append(out, strings.TrimPrefix(l, "  "))
	}
	return out
}

// runCookieCheck checks the stored cookie: inside the daemon when one runs
// (it holds the cookie), else here.
func runCookieCheck(c *Ctx, d *Draft) (string, error) {
	var resp forwardResponse
	if ok, err := DaemonCall(c.Getenv, "POST", "/api/command", map[string]any{"args": []string{"cookie", "check"}}, &resp, 3*time.Minute); ok {
		if err != nil {
			return "", err
		}
		if resp.Code != 0 {
			return "", errors.New(strings.TrimSpace(strings.TrimPrefix(resp.Stderr, "aoc cookie check: ")))
		}
		return strings.TrimSpace(strings.TrimPrefix(resp.Stdout, "  -> ")), nil
	}
	if has, _ := secrets.Has(d.a.Secrets, secrets.SessionCookie); !has {
		return "", errors.New("no cookie stored yet")
	}
	return cookieCheck(c, d.a, d.Year)
}

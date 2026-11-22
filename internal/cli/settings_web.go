package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/tui"
)

// FieldView is a setting as the dashboard shows it.
type FieldView struct {
	Key     string       `json:"key"`
	Section string       `json:"section"`
	Title   string       `json:"title"`
	Help    string       `json:"help"`
	Kind    string       `json:"kind"` // text, choice, bool, secret
	Options []tui.Option `json:"options,omitempty"`
	Value   string       `json:"value"`   // to edit ("" for the cookie)
	Display string       `json:"display"` // to show
	Status  string       `json:"status,omitempty"`
	CLIOnly bool         `json:"cliOnly,omitempty"`
}

// SettingsPage is every shown setting.
type SettingsPage struct {
	Fields  []FieldView `json:"fields"`
	Profile string      `json:"profile"`
}

// NewWebDraft starts a draft inside the daemon, on a's settings. a should be
// the daemon's app with a Secrets that can read the held cookie and write
// the configured store.
func NewWebDraft(ctx context.Context, a *app.App) *Draft {
	c := &Ctx{Context: ctx, Env: Env{Stdout: io.Discard, Stderr: io.Discard, Getenv: a.Getenv, App: a, Clock: a.Clock}}
	year, _ := c.Year()
	d := NewDraft(c, a, year)
	d.InDaemon = true
	d.FirstRun = false // the dashboard never scaffolds or fetches a first day
	return d
}

// View lists the shown settings.
func (d *Draft) View() SettingsPage {
	page := SettingsPage{Profile: d.a.Config.ProfilePath()}
	for _, f := range Fields() {
		if !f.Shown(d) {
			continue
		}
		v := FieldView{Key: f.Key, Section: f.Section, Title: f.Title, Help: f.Help, Kind: string(f.Kind),
			Value: f.Get(d), Display: f.Value(d), CLIOnly: f.CLIOnly}
		if f.Options != nil {
			v.Options = f.Options(d)
		}
		if f.Status != nil {
			v.Status = f.Status(d)
		}
		page.Fields = append(page.Fields, v)
	}
	return page
}

// SetWeb sets values from the dashboard, in field order. CLI-only settings
// are refused, whatever their value.
func (d *Draft) SetWeb(values map[string]string) error {
	known := map[string]bool{}
	for _, f := range Fields() {
		known[f.Key] = true
		v, ok := values[f.Key]
		if !ok {
			continue
		}
		if f.CLIOnly {
			if v == f.Get(d) {
				continue // unchanged: fine
			}
			return fmt.Errorf("%s can only be changed with aoc setup", f.Title)
		}
		if !f.Shown(d) {
			return fmt.Errorf("%s does not apply to these settings", f.Title)
		}
		if err := f.Set(d, v); err != nil {
			return fmt.Errorf("%s: %w", f.Title, err)
		}
	}
	for k := range values {
		if !known[k] {
			return fmt.Errorf("unknown setting %q", k)
		}
	}
	return nil
}

package cli

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/puzzle"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/unlock"
)

func init() {
	register(&Command{
		Name:    "import",
		Summary: "import a day you already have: a saved puzzle page, your input, answers AoC accepted (contacts nothing)",
		Usage:   "[-year Y] DAY [-page FILE] [-input FILE] [-p1 ANSWER] [-p2 ANSWER] [-replace]",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			page := fs.String("page", "", "the day's puzzle page as saved from adventofcode.com (raw HTML)")
			input := fs.String("input", "", "your personal input")
			var answers [3]*string
			answers[1] = fs.String("p1", "", "part 1 answer that AoC accepted")
			answers[2] = fs.String("p2", "", "part 2 answer that AoC accepted")
			replace := fs.Bool("replace", false, "correct an answer already recorded as accepted (asks first; the old one stays in the history)")
			return func(args []string) error {
				if len(args) != 1 {
					return usageErr("want one DAY")
				}
				day, err := parseDay(args[0])
				if err != nil {
					return err
				}
				if *page == "" && *input == "" && *answers[1] == "" && *answers[2] == "" {
					return usageErr("nothing to import: give -page, -input, -p1 or -p2")
				}
				return importDay(c, day, *page, *input, [2]string{*answers[1], *answers[2]}, *replace)
			}
		},
	})
}

func importDay(c *Ctx, day int, pagePath, inputPath string, given [2]string, replace bool) error {
	a, err := c.App()
	if err != nil {
		return err
	}
	year, err := c.Year()
	if err != nil {
		return err
	}
	if err := a.Calendar.Check(year, day); err != nil {
		return err
	}
	if !calendar.Unlocked(year, day, a.Clock.Now()) {
		return fmt.Errorf("%d day %d has not unlocked yet", year, day)
	}
	if err := a.WriteFormats(); err != nil {
		return err
	}
	var done []string

	if inputPath != "" {
		body, err := os.ReadFile(inputPath)
		if err != nil {
			return err
		}
		if len(bytes.TrimSpace(body)) == 0 {
			return fmt.Errorf("%s is empty", inputPath)
		}
		if cur, ok, err := a.Inputs.Personal(year, day); err != nil {
			return err
		} else if ok && cur.ID != inputs.ID(body) {
			return fmt.Errorf("day %d already has a different personal input (%s); not importing %s", day, cur.ID[:12], inputPath)
		}
		e, err := a.Inputs.Add(year, day, body, inputs.Answers{Kind: inputs.KindInput, Personal: true})
		if err != nil {
			return err
		}
		done = append(done, "input "+e.ID[:12])
	}

	if pagePath != "" {
		body, err := os.ReadFile(pagePath)
		if err != nil {
			return err
		}
		if err := checkPage(body, year, day); err != nil {
			return fmt.Errorf("%s: %w", pagePath, err)
		}
		cache := a.Cache()
		hist, err := cache.History("puzzle", year, day)
		if err != nil {
			return err
		}
		dup := false
		for _, m := range hist {
			if r, err := cache.Load(m); err == nil && bytes.Equal(r.BodyBytes, body) {
				dup = true
			}
		}
		p := puzzle.Parse(body)
		if dup {
			done = append(done, "page already imported")
		} else {
			st, err := os.Stat(pagePath)
			if err != nil {
				return err
			}
			resp, err := cache.Import("puzzle", year, day, st.ModTime(), filepath.Base(pagePath), body)
			if err != nil {
				return err
			}
			sug, err := a.Inputs.Suggest(year, day, p.Samples(), resp.Body, a.Clock.Now())
			if err != nil {
				return err
			}
			done = append(done, fmt.Sprintf("page (%d part%s, %d sample suggestion%s)", p.Parts(), plural(p.Parts()), len(sug), plural(len(sug))))
		}
		if resp, ok, err := cache.Cached("puzzle", year, day); err == nil && ok {
			n, err := unlock.RecordShown(a.Inputs, year, day, resp, a.Clock.Now())
			if err != nil {
				return err
			}
			if n > 0 {
				done = append(done, fmt.Sprintf("%d answer%s shown on the page", n, plural(n)))
			}
		}
	}

	for i, v := range given {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		part := i + 1
		e, ok, err := a.Inputs.Personal(year, day)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("part %d answer: day %d has no personal input; import it with -input", part, day)
		}
		source := "import"
		if cur := e.Answers.Part(part); cur != nil && cur.Proven() {
			if cur.Value == v {
				continue
			}
			if !replace {
				return fmt.Errorf("part %d: %q is already recorded as accepted, not %q (if that record is wrong: -replace)", part, cur.Value, v)
			}
			if c.Confirm == nil {
				return errors.New("replacing an accepted answer needs confirmation from a terminal")
			}
			ok, err := c.Confirm(fmt.Sprintf("Replace the accepted answer for %d day %d part %d, %q, with %q?", year, day, part, cur.Value, v))
			if err != nil {
				return err
			}
			if !ok {
				c.Printf("part %d: not replaced\n", part)
				continue
			}
			source = fmt.Sprintf("import, replacing %q", cur.Value)
		}
		if err := a.Inputs.Accept(e, part, v, source, a.Clock.Now()); err != nil {
			return err
		}
		done = append(done, fmt.Sprintf("part %d answer", part))
	}
	if len(done) == 0 {
		done = []string{"nothing new"}
	}
	c.Printf("%d day %d: %s\n", year, day, strings.Join(done, ", "))
	return nil
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

var pageTitleRe = regexp.MustCompile(`<title>Day (\d+) - Advent of Code (\d+)</title>`)

// checkPage accepts only an adventofcode.com puzzle page of that year and
// day, going by its title ("Day 5 - Advent of Code 2024").
func checkPage(body []byte, year, day int) error {
	m := pageTitleRe.FindSubmatch(body)
	if m == nil || puzzle.Parse(body).Parts() == 0 {
		return errors.New("not an adventofcode.com puzzle page")
	}
	d, _ := strconv.Atoi(string(m[1]))
	y, _ := strconv.Atoi(string(m[2]))
	if d != day || y != year {
		return fmt.Errorf("this is the page of %d day %d, not %d day %d", y, d, year, day)
	}
	return nil
}

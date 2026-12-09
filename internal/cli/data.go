package cli

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/gateway"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/puzzle"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/secrets"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/solvetime"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
)

func init() {
	register(&Command{
		Name: "status", Summary: "show every day of the year: locked/unlocked, story, input, samples, stars",
		Usage: "[-year Y]",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			return func(args []string) error { return status(c) }
		},
	})
	register(&Command{
		Name: "fetch", Summary: "fetch a day's story and input now (only once unlocked; cached forever)",
		Daemon: true,
		Usage:  "[-year Y] DAY",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			day := fs.Int("day", 0, "puzzle day")
			return func(args []string) error {
				year, d, _, err := c.dayArg(*day, args)
				if err != nil {
					return err
				}
				a, _ := c.App()
				w, err := a.Watcher(year)
				if err != nil {
					return err
				}
				res, err := w.Sync(c, d)
				if err != nil {
					return err
				}
				c.Printf("day %d: story %s, input %s, %d sample suggestion(s)\n", d,
					fresh(res.FetchedStory || res.RefreshedStory), fresh(res.FetchedInput), res.Samples)
				return nil
			}
		},
	})
	register(&Command{
		Name: "story", Summary: "print a day's story (part 2 once unlocked) from the local cache",
		Usage: "[-year Y] DAY",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			day := fs.Int("day", 0, "puzzle day")
			return func(args []string) error {
				year, d, _, err := c.dayArg(*day, args)
				if err != nil {
					return err
				}
				a, _ := c.App()
				page, ok, err := a.Cache().Cached("puzzle", year, d)
				if err != nil {
					return err
				}
				if !ok {
					return fmt.Errorf("day %d not fetched yet (run `aoc fetch %d`, or keep the daemon running: aoc daemon start)", d, d)
				}
				c.Printf("%s", puzzle.Parse(page.BodyBytes).StoryText())
				return nil
			}
		},
	})
	register(&Command{
		Name: "samples", Summary: "list, add, confirm, edit, decline or delete a day's samples",
		Usage: "[-year Y] [-all] DAY | samples add|confirm|decline|edit|params|delete|restore|show ...",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			day := fs.Int("day", 0, "puzzle day")
			all := fs.Bool("all", false, "also list the samples that are out (declined, deleted, edited)")
			return func(args []string) error { return listSamples(c, *day, *all, args) }
		},
		Sub: []*Command{
			{
				Name: "add", Summary: "add your own sample (confirmed: it gates personal runs); as many per part as you like",
				Usage: "[-year Y] -day D -part P -answer X [-param NAME=VALUE]... FILE",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					day := fs.Int("day", 0, "puzzle day")
					part := fs.Int("part", 0, "part 1 or 2")
					answer := fs.String("answer", "", "the expected answer")
					var params multiFlag
					fs.Var(&params, "param", "a constant the example uses in place of the real puzzle's, as NAME=VALUE (steps=6): the run gets AOC_PARAM_STEPS=6; repeatable; p1: or p2: in front must name -part")
					return func(args []string) error {
						if len(args) != 1 {
							return usageErr("want one FILE with the sample input")
						}
						if *part != 1 && *part != 2 {
							return usageErr("-part must be 1 or 2")
						}
						if strings.TrimSpace(*answer) == "" {
							return usageErr("-answer is required")
						}
						pm, err := addParams(params, *part)
						if err != nil {
							return err
						}
						year, d, _, err := c.dayArg(*day, nil)
						if err != nil {
							return err
						}
						body, err := os.ReadFile(args[0])
						if err != nil {
							return err
						}
						if len(bytes.TrimSpace(body)) == 0 {
							return fmt.Errorf("%s is empty", args[0])
						}
						if !bytes.HasSuffix(body, []byte("\n")) {
							body = append(body, '\n')
						}
						a, err := c.App()
						if err != nil {
							return err
						}
						if !calendar.Unlocked(year, d, a.Clock.Now()) {
							return fmt.Errorf("%d day %d has not unlocked yet", year, d)
						}
						e, err := a.Inputs.Add(year, d, body, inputs.Answers{Kind: inputs.KindSample})
						if err != nil {
							return err
						}
						if e.Answers.Kind != inputs.KindSample {
							return errors.New("this content is stored as an input, not a sample")
						}
						if err := a.Inputs.Confirm(e, *part, *answer, a.Clock.Now()); err != nil {
							return err
						}
						if len(pm) > 0 {
							if err := a.Inputs.SetParams(e, *part, pm); err != nil {
								return err
							}
						}
						c.Printf("added sample %s for day %d part %d (confirmed: it gates personal runs)", e.Short(), d, *part)
						if len(pm) > 0 {
							c.Printf(" · %s", inputs.ParamsText(pm))
						}
						c.Printf("\n")
						return nil
					}
				},
			},
			{
				Name: "confirm", Summary: "confirm a sample's expected answer (optionally correcting it); confirmed samples gate personal runs",
				Usage: "[-year Y] -day D -part P [-answer X] ID",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					day := fs.Int("day", 0, "puzzle day")
					part := fs.Int("part", 0, "part 1 or 2 (default: every part with a suggestion)")
					answer := fs.String("answer", "", "expected answer, overriding the suggestion")
					return func(args []string) error {
						return sampleAction(c, *day, args, func(a sampleCtx) error {
							parts := []int{*part}
							if *part == 0 {
								if *answer != "" {
									return usageErr("-answer needs -part")
								}
								parts = nil
								for p := 1; p <= 2; p++ {
									if x := a.e.Answers.Part(p); x != nil && x.Provenance == inputs.Suggested {
										parts = append(parts, p)
									}
								}
								if len(parts) == 0 {
									return errors.New("nothing to confirm; pass -part and -answer")
								}
							}
							for _, p := range parts {
								if err := a.store.Confirm(a.e, p, *answer, a.now); err != nil {
									return err
								}
								c.Printf("confirmed sample %s part %d\n", a.e.Short(), p)
							}
							return nil
						})
					}
				},
			},
			{
				Name: "decline", Summary: "decline a suggestion: not a sample; remembered, so it is never suggested again",
				Usage: "[-year Y] -day D [-part P] ID",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					day := fs.Int("day", 0, "puzzle day")
					part := fs.Int("part", 0, "only this part, when the other part is a confirmed sample (default: the whole sample)")
					return func(args []string) error {
						return sampleAction(c, *day, args, func(a sampleCtx) error {
							whole, err := a.store.Decline(a.e, *part, a.now)
							if err != nil {
								return err
							}
							if whole {
								c.Printf("declined sample %s: not run, never suggested again (aoc samples restore -day %d %s undoes it)\n", a.e.Short(), a.e.Day, a.e.Short())
							} else {
								c.Printf("declined sample %s part %d (the other part is confirmed and stays); never suggested again for part %d\n", a.e.Short(), *part, *part)
							}
							return nil
						})
					}
				},
			},
			{
				Name: "delete", Summary: "delete a sample, or one part's answer; remembered, so a suggestion never brings it back",
				Usage: "[-year Y] -day D [-part P] ID",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					day := fs.Int("day", 0, "puzzle day")
					part := fs.Int("part", 0, "only this part's answer (default: the whole sample)")
					return func(args []string) error {
						return sampleAction(c, *day, args, func(a sampleCtx) error {
							return deleteSample(c, a, *part)
						})
					}
				},
			},
			{
				Name: "reject", Summary: "drop a sample's answer for a part (as delete -part P; remembered)",
				Usage: "[-year Y] -day D -part P ID",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					day := fs.Int("day", 0, "puzzle day")
					part := fs.Int("part", 0, "part 1 or 2")
					return func(args []string) error {
						return sampleAction(c, *day, args, func(a sampleCtx) error {
							if *part != 1 && *part != 2 {
								return usageErr("-part must be 1 or 2")
							}
							return deleteSample(c, a, *part)
						})
					}
				},
			},
			{
				Name: "restore", Summary: "bring back a sample that is out (declined, deleted, edited), or one part of it",
				Usage: "[-year Y] -day D [-part P] ID",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					day := fs.Int("day", 0, "puzzle day")
					part := fs.Int("part", 0, "only this part (default: every part that went)")
					return func(args []string) error {
						return sampleAction(c, *day, args, func(a sampleCtx) error {
							if err := a.store.Restore(a.e, *part); err != nil {
								return err
							}
							if *part != 0 {
								c.Printf("restored sample %s part %d\n", a.e.Short(), *part)
							} else {
								c.Printf("restored sample %s\n", a.e.Short())
							}
							return nil
						})
					}
				},
			},
			{
				Name: "edit", Summary: "edit a sample's text and/or expected answer; new text makes a new sample (confirmed) and retires the old one",
				Usage: "[-year Y] -day D [-input FILE|-] [-part P -answer X] ID",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					day := fs.Int("day", 0, "puzzle day")
					input := fs.String("input", "", "the new text: a file, or - for stdin (default: the text stays)")
					part := fs.Int("part", 0, "the part whose expected answer -answer sets")
					answer := fs.String("answer", "", "the part's expected answer (default: as it is)")
					return func(args []string) error {
						if (*part != 0) != (*answer != "") {
							return usageErr("-part and -answer go together")
						}
						if *part != 0 && *part != 1 && *part != 2 {
							return usageErr("-part must be 1 or 2")
						}
						if *input == "" && *part == 0 {
							return usageErr("nothing to change: pass -input and/or -part P -answer X")
						}
						return sampleAction(c, *day, args, func(a sampleCtx) error {
							return editSample(c, a, *input, *part, *answer)
						})
					}
				},
			},
			samplesParamsCommand(),
			{
				Name: "suggest", Summary: "suggest samples again from cached stories (only adds new ones; -refresh also redoes unconfirmed suggestions)",
				Usage: "[-year Y] [-day D] [-refresh] [-dry-run]",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					day := fs.Int("day", 0, "puzzle day (default: every day with a cached story)")
					dry := fs.Bool("dry-run", false, "list what would change; change nothing")
					refresh := fs.Bool("refresh", false, "also treat suggestions not yet confirmed as fresh: update their answers, withdraw the ones the parser no longer makes")
					return func(args []string) error {
						if len(args) != 0 {
							return usageErr("no arguments; pick a day with -day")
						}
						if *refresh {
							return refreshSuggestions(c, *day, *dry)
						}
						return suggestAgain(c, *day, *dry)
					}
				},
			},
			{
				Name: "show", Summary: "print a sample's input",
				Usage: "[-year Y] -day D ID",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					day := fs.Int("day", 0, "puzzle day")
					return func(args []string) error {
						return sampleAction(c, *day, args, func(a sampleCtx) error {
							b, err := readFile(a.e.InputPath())
							c.Printf("%s", b)
							return err
						})
					}
				},
			},
		},
	})
	register(&Command{
		Name: "cookie", Summary: "manage the adventofcode.com session cookie",
		Usage: "set|status|delete",
		Sub: []*Command{
			{
				Name: "set", Summary: "store the session cookie (asks, with instructions; or reads stdin)",
				Usage: "[-check] [< cookie.txt]",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					check := fs.Bool("check", false, "then check it with one request to adventofcode.com")
					return func(args []string) error {
						a, err := c.App()
						if err != nil {
							return err
						}
						if a.Config.SecretStore() == secrets.KindNone {
							return secrets.ErrDisabled
						}
						var v string
						if c.Ask != nil {
							if v, err = askCookie(c, a, "hidden; Enter cancels"); err != nil {
								return err
							}
							if v == "" {
								c.Printf("nothing changed\n")
								return nil
							}
						} else if v, err = readCookieStdin(c); err != nil {
							return err
						}
						if err := storeCookie(c, a, v); err != nil {
							return err
						}
						if !*check && c.Ask != nil && a.BaseURL == "" {
							year, err := c.Year()
							if err != nil {
								return err
							}
							ans, err := c.Ask(fmt.Sprintf("Check it now? One request to adventofcode.com, for your %d day 1 input [Y/n]: ", year-1), false)
							if err != nil {
								return err
							}
							a := strings.ToLower(strings.TrimSpace(ans))
							*check = a == "" || a == "y" || a == "yes"
							if !*check {
								c.Printf("  -> not checked; `aoc cookie check` does it later\n")
							}
						}
						if *check {
							year, err := c.Year()
							if err != nil {
								return err
							}
							return checkCookie(c, a, year)
						}
						return nil
					}
				},
			},
			{
				Name: "check", Summary: "check the stored cookie with one request to adventofcode.com (your previous event's day 1 input)",
				Daemon: true,
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					return func(args []string) error {
						a, err := c.App()
						if err != nil {
							return err
						}
						if has, _ := secrets.Has(a.Secrets, secrets.SessionCookie); !has {
							if a.Config.SecretStore() == secrets.KindNone {
								return secrets.ErrDisabled
							}
							return errors.New("no session cookie stored; run `aoc cookie set`")
						}
						year, err := c.Year()
						if err != nil {
							return err
						}
						return checkCookie(c, a, year)
					}
				},
			},
			{
				Name: "status", Summary: "say whether a session cookie is stored (never prints it)",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					return func(args []string) error {
						a, err := c.App()
						if err != nil {
							return err
						}
						has, err := secrets.Has(a.Secrets, secrets.SessionCookie)
						store := a.Config.SecretStore()
						switch {
						case err != nil:
							return err
						case store == secrets.KindNone:
							c.Printf("no session cookie, by choice ([secrets] store = none): aoc makes no requests; aoc setup changes it\n")
						case !has:
							c.Printf("no session cookie stored (store: %s); run `aoc cookie set`\n", store)
						default:
							c.Printf("session cookie stored (store: %s)\n", store)
							if st, ok, _ := a.Cache().AuthRejection(); ok {
								c.Printf("but adventofcode.com rejected it at %s (expired?); auto-fetch is paused until `aoc cookie set`\n",
									st.RejectedAt.Local().Format(time.DateTime))
							}
						}
						if a.Config.Profile.Contact == "" {
							c.Printf("warning: no `contact` in %s; the gateway will not contact adventofcode.com\n", a.Config.ProfilePath())
						}
						return nil
					}
				},
			},
			{
				Name: "delete", Summary: "remove the stored session cookie",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					return func(args []string) error {
						a, err := c.App()
						if err != nil {
							return err
						}
						return a.Secrets.Delete(secrets.SessionCookie)
					}
				},
			},
		},
	})
	register(&Command{
		Name: "formats", Summary: "print FORMATS.md: every file format the tool writes",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			return func(args []string) error {
				c.Printf("%s", formats.Markdown())
				return nil
			}
		},
	})
}

func fresh(b bool) string {
	if b {
		return "fetched"
	}
	return "cached"
}

type sampleCtx struct {
	store inputs.Store
	e     inputs.Entry
	now   time.Time
}

// deleteSample is samples delete (and reject): a part's answer, or the
// whole sample when that was its last part or part is 0.
func deleteSample(c *Ctx, a sampleCtx, part int) error {
	whole, err := a.store.Delete(a.e, part, a.now)
	if err != nil {
		return err
	}
	undo := fmt.Sprintf("aoc samples restore -day %d %s undoes it", a.e.Day, a.e.Short())
	if whole {
		c.Printf("deleted sample %s: not run, never suggested again (%s)\n", a.e.Short(), undo)
	} else {
		c.Printf("deleted sample %s part %d's answer: not run for it, never suggested again for it (%s)\n", a.e.Short(), part, undo)
	}
	return nil
}

// editSample is samples edit: new text and/or one part's answer.
func editSample(c *Ctx, a sampleCtx, input string, part int, answer string) error {
	var body []byte
	var err error
	switch input {
	case "":
		body, err = readFile(a.e.InputPath())
	case "-":
		body, err = io.ReadAll(io.LimitReader(c.Stdin, 1<<20+1))
		if err == nil && len(body) > 1<<20 {
			err = errors.New("the sample on stdin is larger than 1 MiB")
		}
	default:
		body, err = readFile(input)
	}
	if err != nil {
		return err
	}
	var answers [3]string
	for p := 1; p <= 2; p++ {
		if x := a.e.Answers.Part(p); x != nil {
			answers[p] = x.Value
		}
	}
	if part != 0 {
		answers[part] = answer
	}
	ne, err := a.store.Edit(a.e, body, answers, a.now)
	if err != nil {
		return err
	}
	if ne.ID == a.e.ID {
		c.Printf("edited sample %s (answers confirmed)\n", ne.Short())
	} else {
		c.Printf("edited sample %s: its new text is sample %s (answers confirmed); %s is out, past runs stay as they were\n", a.e.Short(), ne.Short(), a.e.Short())
	}
	return nil
}

func sampleAction(c *Ctx, flagDay int, args []string, fn func(sampleCtx) error) error {
	year, d, rest, err := c.dayArg(flagDay, args)
	if err != nil {
		return err
	}
	if flagDay == 0 && len(rest) == 0 {
		return usageErr("which sample? pass -day D and the sample ID")
	}
	if len(rest) != 1 {
		return usageErr("pass exactly one sample ID")
	}
	a, _ := c.App()
	e, err := a.Inputs.Find(year, d, rest[0])
	if err != nil {
		return err
	}
	if e.Answers.Kind != inputs.KindSample {
		return fmt.Errorf("%s is not a sample", e.Short())
	}
	return fn(sampleCtx{store: a.Inputs, e: e, now: a.Clock.Now()})
}

// suggestAgain reads cached stories again for samples the parser has learnt
// to see since they were fetched (older puzzles' inline examples, say). It
// requests nothing and only adds: Store.SuggestNew leaves every sample the
// day has as it is, confirmed, suggested, rejected or added by hand.
func suggestAgain(c *Ctx, day int, dry bool) error {
	year, err := c.Year()
	if err != nil {
		return err
	}
	if day < 0 || day > 25 {
		return usageErr("-day must be 1-25")
	}
	a, err := c.App()
	if err != nil {
		return err
	}
	total := 0
	err = cachedDays(a, year, day, func(d int, page gateway.Response) error {
		samples := puzzle.Parse(page.BodyBytes).Samples()
		n := 0
		if dry {
			fresh, err := a.Inputs.NewSamples(year, d, samples)
			if err != nil {
				return err
			}
			for _, sm := range fresh {
				c.Printf("day %d part %d: %s → %s\n", d, sm.Part, oneLine(sm.Input), sm.Answer)
			}
			n = len(fresh)
		} else {
			got, err := a.Inputs.SuggestNew(year, d, samples, page.Body, a.Clock.Now())
			if err != nil {
				return err
			}
			if n = len(got); n > 0 {
				c.Printf("day %d: %d new sample suggestion%s\n", d, n, plural(n))
			}
		}
		total += n
		return nil
	})
	if err != nil {
		return err
	}
	if dry {
		c.Printf("%d sample suggestion%s for %d would be added (nothing changed)\n", total, plural(total), year)
		return nil
	}
	c.Printf("%d new sample suggestion%s for %d (confirm them with: aoc samples DAY)\n", total, plural(total), year)
	return nil
}

// oneLine shows text (a sample, or an answer an older parser took for
// one) on one line: newlines as ⏎, at most 40 characters.
func oneLine(s string) string {
	r := []rune(strings.ReplaceAll(strings.TrimSpace(s), "\n", "⏎"))
	if len(r) > 40 {
		r = append(r[:40], '…')
	}
	return string(r)
}

// cachedDays are the days suggest reads: day, or every day (0) with a
// cached story, each with its newest page; fn's errors name the day.
func cachedDays(a *app.App, year, day int, fn func(d int, page gateway.Response) error) error {
	days := []int{day}
	if day == 0 {
		days = nil
		for d := 1; d <= 25; d++ {
			days = append(days, d)
		}
	}
	for _, d := range days {
		page, ok, err := a.Cache().Cached("puzzle", year, d)
		if err != nil {
			return err
		}
		if !ok {
			if day != 0 {
				return fmt.Errorf("day %d not fetched yet", d)
			}
			continue
		}
		if err := fn(d, page); err != nil {
			return fmt.Errorf("day %d: %w", d, err)
		}
	}
	return nil
}

// refreshSuggestions is suggest -refresh: Store.Refresh brings every part
// still only suggested in line with what the current parser reads from the
// newest cached page (a new answer, or withdrawn when it no longer suggests
// that text for that part), then new samples are added as without -refresh.
// A withdrawn part the parser suggests again is suggested again. Confirmed,
// hand-added, edited, declined and deleted samples are left alone.
func refreshSuggestions(c *Ctx, day int, dry bool) error {
	year, err := c.Year()
	if err != nil {
		return err
	}
	if day < 0 || day > 25 {
		return usageErr("-day must be 1-25")
	}
	a, err := c.App()
	if err != nil {
		return err
	}
	var updated, withdrawn, added, back int
	err = cachedDays(a, year, day, func(d int, page gateway.Response) error {
		samples := puzzle.Parse(page.BodyBytes).Samples()
		res, err := a.Inputs.Refresh(year, d, samples, page.Body, a.Clock.Now(), dry)
		if err != nil {
			return err
		}
		for _, ch := range res.Changes {
			switch ch.What {
			case inputs.RefreshUpdated:
				updated++
				c.Printf("day %d part %d: sample %s answer %s → %s\n", d, ch.Part, ch.Entry.Short(), oneLine(ch.Old), oneLine(ch.New))
			case inputs.RefreshWithdrawn:
				withdrawn++
				whole := ""
				if ch.Whole {
					whole = " (nothing of it left: the sample is out)"
				}
				c.Printf("day %d part %d: sample %s withdrawn (was %s)%s\n", d, ch.Part, ch.Entry.Short(), oneLine(ch.Old), whole)
			case inputs.RefreshResuggested:
				back++
				c.Printf("day %d part %d: sample %s suggested again → %s (was withdrawn)\n", d, ch.Part, ch.Entry.Short(), oneLine(ch.New))
			case inputs.RefreshAdded:
				added++
				c.Printf("day %d part %d: sample %s added part %d → %s\n", d, ch.Part, ch.Entry.Short(), ch.Part, oneLine(ch.New))
			}
		}
		for _, sm := range res.NewSamples {
			added++
			c.Printf("day %d part %d: new sample %s → %s\n", d, sm.Part, inputs.ID([]byte(sm.Input))[:10], oneLine(sm.Answer))
		}
		return nil
	})
	if err != nil {
		return err
	}
	again := ""
	if back > 0 {
		again = fmt.Sprintf(", %d suggested again", back)
	}
	if dry {
		c.Printf("%d: %d would be updated, %d withdrawn, %d added%s (dry run: nothing changed)\n", year, updated, withdrawn, added, again)
		return nil
	}
	c.Printf("%d: %d updated, %d withdrawn, %d added%s", year, updated, withdrawn, added, again)
	if withdrawn > 0 {
		c.Printf("; withdrawn ones are out (aoc samples -all lists them, aoc samples restore brings one back)")
	}
	c.Printf("\n")
	return nil
}

func listSamples(c *Ctx, flagDay int, all bool, args []string) error {
	year, d, _, err := c.dayArg(flagDay, args)
	if err != nil {
		return err
	}
	a, _ := c.App()
	list, err := a.Inputs.Samples(year, d)
	if err != nil {
		return err
	}
	out, err := a.Inputs.Retired(year, d)
	if err != nil {
		return err
	}
	if len(list) == 0 && (!all || len(out) == 0) {
		c.Printf("no samples for day %d yet\n", d)
		if len(out) > 0 {
			c.Printf("%d out (declined, deleted or edited); aoc samples -all %d lists them\n", len(out), d)
		}
		return nil
	}
	preview := func(e inputs.Entry) string {
		b, _ := readFile(e.InputPath())
		p := []rune(strings.ReplaceAll(strings.TrimSpace(string(b)), "\n", "⏎"))
		if len(p) > 40 {
			p = append(p[:40], '…')
		}
		return string(p)
	}
	tw := tabwriter.NewWriter(c.Stdout, 0, 0, 2, ' ', 0)
	params := func(x *inputs.Answer) string {
		if x == nil || len(x.Params) == 0 {
			return "-"
		}
		return inputs.ParamsText(x.Params)
	}
	fmt.Fprintln(tw, "ID\tPART\tEXPECTED\tSTATE\tPARAMS\tINPUT")
	for _, e := range list {
		for p := 1; p <= 2; p++ {
			if x := e.Answers.Part(p); x != nil {
				fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\t%s\n", e.Short(), p, x.Value, x.Provenance, params(x), preview(e))
			}
		}
	}
	if all {
		for _, r := range out {
			state := r.How
			if r.ReplacedBy != "" {
				state += " → " + r.ReplacedBy[:min(10, len(r.ReplacedBy))]
			}
			for p := 1; p <= 2; p++ {
				var x *inputs.Answer
				if r.Part == 0 {
					x = r.Entry.Answers.Part(p)
				} else if d := r.Entry.Answers.DeclinedPart(p); p == r.Part && d != nil {
					x = d.Answer
				}
				if x != nil {
					fmt.Fprintf(tw, "%s\t%d\t%s\tout: %s\t%s\t%s\n", r.Entry.Short(), p, x.Value, state, params(x), preview(r.Entry))
				} else if r.Part == 0 && p == 1 && r.Entry.Answers.P2 == nil {
					fmt.Fprintf(tw, "%s\t-\t-\tout: %s\t-\t%s\n", r.Entry.Short(), state, preview(r.Entry))
				}
			}
		}
	}
	tw.Flush()
	if !all && len(out) > 0 {
		c.Printf("\n%d out (declined, deleted or edited) not listed; aoc samples -all %d lists them\n", len(out), d)
	}
	c.Printf("\nconfirm with: aoc samples confirm -day %d ID   (add -part P -answer X to correct one)\n", d)
	c.Printf("not a sample: aoc samples decline -day %d ID   (undo: aoc samples restore -day %d ID)\n", d, d)
	return nil
}

func status(c *Ctx) error {
	year, err := c.Year()
	if err != nil {
		return err
	}
	a, _ := c.App()
	n := a.Calendar.DaysIn(year)
	if n == 0 {
		return fmt.Errorf("no puzzle days configured for %d", year)
	}
	printDaemonLine(c)
	printUpcoming(c, a)
	now := a.Clock.Now()
	subs, issues, err := a.Submissions.Read(year)
	if err != nil {
		return err
	}
	for _, i := range issues {
		fmt.Fprintf(c.Stderr, "warning: %s\n", i)
	}
	cache := a.Cache()
	// Commits per part, from git; no repo, or not a git one: no column.
	commits, _, err := a.CommitStatus(c, year)
	head := "DAY\tSTATE\tSTORY\tINPUT\tSAMPLES\tSTARS\tTIME\tYOURS"
	if err == nil {
		head += "\tCOMMIT"
	}
	tw := tabwriter.NewWriter(c.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, head)
	for d := 1; d <= n; d++ {
		state := "unlocked"
		if !calendar.Unlocked(year, d, now) {
			state = "locked, " + countdown(calendar.Unlock(year, d).Sub(now))
		}
		story := "-"
		if p, ok, _ := cache.Cached("puzzle", year, d); ok {
			story = fmt.Sprintf("part %d", puzzle.Parse(p.BodyBytes).Parts())
		}
		input := "-"
		if _, ok, _ := a.Inputs.Personal(year, d); ok {
			input = "cached"
		}
		samples := "-"
		if list, _ := a.Inputs.Samples(year, d); len(list) > 0 {
			conf, sugg := 0, 0
			for _, e := range list {
				for p := 1; p <= 2; p++ {
					if x := e.Answers.Part(p); x != nil {
						if x.Provenance == inputs.Confirmed {
							conf++
						} else {
							sugg++
						}
					}
				}
			}
			samples = fmt.Sprintf("%d confirmed, %d suggested", conf, sugg)
		}
		stars := ""
		var marks []string
		for p := 1; p <= 2; p++ {
			_, solved := a.Inputs.Solved(year, d, p)
			_, ok := submissions.AcceptedAt(subs, d, p)
			if ok || solved {
				stars += "*"
			}
			// ✓ committed, ~ changed since, – solved but not committed.
			if d <= len(commits) && (ok || solved || commits[d-1].Committed(p) != "") {
				marks = append(marks, commits[d-1].Mark(p))
			}
		}
		committed := ""
		if err == nil {
			committed = "\t" + strings.Join(marks, " ")
		}
		// Solve times per accepted star: official (from unlock) and
		// yours (from the day's recorded start), as on adventofcode.com.
		var official, yours []string
		var start *solvetime.Record
		if r, ok, _ := solvetime.Read(a.DataDir(), year, d); ok {
			start = &r
		}
		for _, st := range solvetime.Stars(subs, year, d, start) {
			official = append(official, solvetime.Format(st.Official))
			yours = append(yours, solvetime.FormatPtr(st.Yours))
		}
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s%s\n", d, state, story, input, samples, stars,
			strings.Join(official, " "), strings.Join(yours, " "), committed)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if st, ok, _ := cache.AuthRejection(); ok {
		c.Printf("\nauto-fetch paused: adventofcode.com rejected the session cookie at %s (expired?); run `aoc cookie set`\n",
			st.RejectedAt.Local().Format(time.DateTime))
	}
	return nil
}

func countdown(d time.Duration) string {
	d = d.Round(time.Second)
	days := int(d / (24 * time.Hour))
	d -= time.Duration(days) * 24 * time.Hour
	if days > 0 {
		return fmt.Sprintf("%dd %s", days, d)
	}
	return d.String()
}

// readCookie reads the session cookie: a hidden prompt when interactive,
// else the first line of stdin. A "session=" prefix is accepted.

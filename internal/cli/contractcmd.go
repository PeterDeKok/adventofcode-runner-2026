package cli

import (
	"flag"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
)

func init() {
	register(&Command{
		Name:    "contract",
		Summary: "show a day's solutions and the resolved build/run/test commands, with the file each comes from",
		Usage:   "[-year Y] [-repo DIR] [-s NAME|all] [-p PART] DAY",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			repo := fs.String("repo", "", "solution repo (default: profile `repo`, else the current directory)")
			part := fs.Int("part", 1, "part to resolve (1 or 2)")
			fs.IntVar(part, "p", 1, "short for -part")
			sol := fs.String("solution", "all", "which solution (default: all)")
			fs.StringVar(sol, "s", "all", "short for -solution")
			return func(args []string) error {
				year, day, _, err := c.dayArg(0, args)
				if err != nil {
					return err
				}
				if *part != 1 && *part != 2 {
					return usageErr("-part must be 1 or 2")
				}
				a, err := c.App()
				if err != nil {
					return err
				}
				ct, err := contract.Find(a.Config.RepoFor(year, *repo, c.home()))
				if err != nil {
					return err
				}
				all, err := ct.Solutions(day)
				if err != nil {
					return err
				}
				sols, err := c.solutions(year, day, *repo, *sol)
				if err != nil {
					return err
				}
				bench, berr := ct.BenchSolution(day)
				c.Printf("%s (%s)\n", ct.Dir, ct.Form)
				c.Printf("day %d solutions: %s\n", day, strings.Join(all, ", "))
				c.Printf("timing: %s\n", ct.Timing())
				if berr != nil {
					c.Printf("team bench: %v\n", berr)
				} else {
					c.Printf("team bench: %s\n", bench)
				}
				for _, s := range sols {
					c.Printf("\n%s · part %d · %s\n", s, *part, ct.SolutionDir(day, s))
					if ct.Form != contract.FormTOML {
						p, err := ct.Resolve(day, *part, s, "INPUT", "")
						if err != nil {
							c.Printf("  %v\n", err)
							continue
						}
						c.Printf("  executor  %s\n  build     %s\n  run       %s\n", orDash(p.Executor), orDash(p.Build), p.Run)
						continue
					}
					r, err := ct.Settings(day, *part, s)
					if err != nil {
						return err
					}
					tw := tabwriter.NewWriter(c.Stdout, 0, 0, 2, ' ', 0)
					for _, kv := range [][2]string{{"executor", r.Executor}, {"build", r.Build}, {"run", r.Run}, {"test", r.Test}} {
						from := r.From[kv[0]]
						if from == "" {
							from = "-"
						}
						fmt.Fprintf(tw, "  %s\t%s\t(%s)\n", kv[0], orDash(kv[1]), from)
					}
					tw.Flush()
					if _, err := ct.Resolve(day, *part, s, "INPUT", ""); err != nil {
						c.Printf("  ! %v\n", err)
					}
				}
				return nil
			}
		},
	})
}

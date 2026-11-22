package cli

import (
	"flag"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team"
)

func init() {
	register(&Command{
		Name:    "leaderboard",
		Daemon:  true,
		Summary: "show a private leaderboard (fetched through the gateway at most every 15 minutes; the raw JSON is kept)",
		Usage:   "[-year Y] [-id N] [-cached] [-all]",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			id := fs.String("id", "", "private leaderboard id (default: the profile's leaderboard, else team.toml's)")
			cached := fs.Bool("cached", false, "show the last fetched copy; contact nothing")
			all := fs.Bool("all", false, "also show people who are not in team.toml")
			return func(args []string) error {
				a, err := c.App()
				if err != nil {
					return err
				}
				year, err := c.Year()
				if err != nil {
					return err
				}
				var f *team.File
				if a.Config.Profile.Team.Repo != "" {
					if tf, err := team.ReadFile(a.Team().Dir()); err == nil {
						f = &tf
					}
				}
				board := *id
				if board == "" {
					board = a.Config.Profile.Leaderboard
				}
				if board == "" && f != nil {
					board = f.Leaderboard
				}
				if board == "" {
					return usageErr("no leaderboard id: pass -id, or set leaderboard in the profile")
				}
				var body []byte
				var at = a.Clock.Now()
				if *cached {
					r, ok, err := a.Cache().Cached("leaderboard-"+board, year, 0)
					if err != nil {
						return err
					}
					if !ok {
						return fmt.Errorf("leaderboard %s for %d was never fetched", board, year)
					}
					body, at = r.BodyBytes, r.FetchedAt
				} else {
					gw, err := a.Gateway()
					if err != nil {
						return err
					}
					r, err := gw.Leaderboard(c, year, board)
					if err != nil {
						return err
					}
					body, at = r.BodyBytes, r.FetchedAt
					c.Printf("raw JSON: %s\n", r.Body)
				}
				snap, err := team.Normalise(body, year, board, at)
				if err != nil {
					return err
				}
				printBoard(c, snap, f, *all, a.Calendar.DaysIn(year))
				return nil
			}
		},
	})
}

func printBoard(c *Ctx, s team.Snapshot, f *team.File, all bool, days int) {
	handles := map[int]string{}
	if f != nil {
		for _, m := range f.Members {
			if m.AocID != 0 {
				handles[m.AocID] = m.Display()
			}
		}
	}
	ms := append([]team.BoardMember(nil), s.Members...)
	sort.SliceStable(ms, func(i, j int) bool {
		if ms[i].LocalScore != ms[j].LocalScore {
			return ms[i].LocalScore > ms[j].LocalScore
		}
		return ms[i].Stars > ms[j].Stars
	})
	c.Printf("leaderboard %s, %d, as of %s: %d members\n", s.Leaderboard, s.Year, s.FetchedAt.Local().Format("2006-01-02 15:04"), len(ms))
	tw := tabwriter.NewWriter(c.Stdout, 0, 0, 2, ' ', 0)
	var head strings.Builder
	for d := 1; d <= days; d++ {
		head.WriteString(strconv.Itoa(d % 10))
	}
	fmt.Fprintf(tw, "NAME\tAOC ID\tSTARS\tSCORE\t%s\n", head.String())
	hidden := 0
	for _, m := range ms {
		name, inTeam := handles[m.AocID]
		if f != nil && !inTeam && !all {
			hidden++
			continue
		}
		if name == "" {
			name = m.Name
		}
		if name == "" {
			name = "(anonymous #" + strconv.Itoa(m.AocID) + ")"
		}
		var row strings.Builder
		for d := 1; d <= days; d++ {
			switch len(m.Days[strconv.Itoa(d)]) {
			case 2:
				row.WriteString("*")
			case 1:
				row.WriteString("+")
			default:
				row.WriteString(".")
			}
		}
		fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%s\n", name, m.AocID, m.Stars, m.LocalScore, row.String())
	}
	tw.Flush()
	c.Printf("* both parts  + part 1  . not yet\n")
	switch {
	case hidden > 0:
		c.Printf("%d not in team.toml, hidden (-all shows them)\n", hidden)
	case f == nil:
		c.Printf("no team.toml to filter by: everyone is shown\n")
	}
}

package cli

import (
	"flag"
	"path/filepath"
)

func init() {
	register(&Command{
		Name: "readme", Summary: "update the stars and benchmark table in the year's README.md (readme_stats keeps it updated by itself)",
		Usage: "[-year Y] [-print]",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			show := fs.Bool("print", false, "print the table instead of writing it")
			return func(args []string) error {
				if len(args) > 0 {
					return usageErr("unexpected %q", args[0])
				}
				a, err := c.App()
				if err != nil {
					return err
				}
				year, err := c.Year()
				if err != nil {
					return err
				}
				if *show {
					c.Printf("%s\n", a.ReadmeTable(year))
					return nil
				}
				path := filepath.Join(a.Config.RepoFor(year, "", c.home()), "README.md")
				changed, err := a.UpdateReadme(year)
				switch {
				case err != nil:
					return err
				case changed:
					c.Printf("updated %s (not committed)\n", path)
				default:
					c.Printf("%s: up to date (or no README.md)\n", path)
				}
				return nil
			}
		},
	})
}

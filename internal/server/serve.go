package server

import (
	"context"
	"errors"
	"flag"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"io/fs"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/cli"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/secrets"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/update"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/version"
	"github.com/PeterDeKok/adventofcode-runner-2026/web"
)

func init() {
	version.Dashboard = func() bool {
		_, err := fs.Stat(web.Dist(), "index.html")
		return err == nil
	}
	cli.Register(&cli.Command{
		Name:    "serve",
		Summary: "serve the dashboard on localhost and fetch puzzle data automatically while it runs",
		Usage:   "[-year Y] [-addr 127.0.0.1:8026] [-no-fetch]",
		Flags: func(fs *flag.FlagSet, c *cli.Ctx) func([]string) error {
			addr := fs.String("addr", "127.0.0.1:8026", "listen address (loopback only)")
			noFetch := fs.Bool("no-fetch", false, "do not fetch puzzle data automatically")
			return func(args []string) error {
				host, _, err := net.SplitHostPort(*addr)
				if err != nil {
					return cli.UsageErr("-addr: %v", err)
				}
				if !LoopbackHost(host) {
					return errors.New("aoc serve only listens on loopback addresses")
				}
				a, err := c.App()
				if err != nil {
					return err
				}
				year, err := c.Year()
				if err != nil {
					return err
				}
				s := New(a, year, web.Dist())
				// After an in-place restart the dashboard keeps its token.
				if t := os.Getenv("AOC_SERVE_TOKEN"); len(t) == len(s.Token) {
					s.Token = t
				}
				os.Unsetenv("AOC_SERVE_TOKEN")
				s.ReExec = ReExec
				if a.UpdateURL != "" {
					s.UpdateExe = c.Getenv("AOC_UPDATE_EXE")
				}
				ctx, stop := signal.NotifyContext(c, syscall.SIGINT, syscall.SIGTERM)
				defer stop()
				s.ctx = ctx
				// With the agent store, ask the agent now, while someone is
				// starting the server, not at the next unlock.
				if st, ok := a.Secrets.(*secrets.AgentStore); ok && a.BaseURL == "" {
					if has, _ := st.Has(secrets.SessionCookie); has {
						c.Printf("unlocking the session cookie: approve the request in your SSH agent\n")
						if err := st.Unlock(); err != nil {
							a.Log.Warn("session cookie locked; fetching will ask again", "err", err)
						}
					}
				}
				go cli.AutoUpdate(ctx, c, a, func() bool {
					gw, err := a.Gateway()
					return s.Running() != nil || (err == nil && gw.Busy())
				}, func(update.State) { s.events.publish(`{"kind":"update","day":0}`) })
				s.OnTeamNeedsUpdate = func() {
					go func() {
						u, err := a.Updater()
						if err != nil || !u.Release || u.Policy.Mode == update.ModeOff {
							return
						}
						cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
						defer cancel()
						if _, err := u.Check(cctx, true); err == nil {
							s.events.publish(`{"kind":"update","day":0}`)
						}
					}()
				}
				if a.Config.Profile.Team.Repo != "" {
					if every, _ := a.Config.TeamSync(); every > 0 {
						go s.RunTeamSync(ctx, every)
					}
				}
				if !*noFetch {
					w, err := a.Watcher(year)
					if err != nil {
						a.Log.Warn("auto-fetch disabled", "err", err)
					} else {
						s.AutoFetch = true
						w.OnChange = s.Notify
						go func() {
							if err := w.Run(ctx); err != nil && ctx.Err() == nil {
								a.Log.Error("auto-fetch stopped", "err", err)
							}
						}()
					}
				}
				ln, err := net.Listen("tcp", *addr)
				if err != nil {
					return err
				}
				c.Printf("aoc dashboard: http://%s/\n", ln.Addr())
				hs := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
				go func() {
					<-ctx.Done()
					sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
					defer cancel()
					hs.Shutdown(sctx)
				}()
				if err := hs.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
					return err
				}
				return nil
			}
		},
	})
}

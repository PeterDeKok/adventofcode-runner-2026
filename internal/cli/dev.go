package cli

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

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/fakeaoc"
)

func readFile(p string) ([]byte, error) { return os.ReadFile(p) }

func init() {
	register(&Command{
		Name: "dev", Summary: "developer tools", Hidden: true,
		Sub: []*Command{{
			Name:    "fake-server",
			Summary: "serve a fake adventofcode.com with invented puzzles on a loopback address",
			Usage:   "[-addr 127.0.0.1:8099] [-year Y] [-days N] [-now RFC3339]",
			Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
				addr := fs.String("addr", "127.0.0.1:8099", "listen address (loopback only)")
				days := fs.Int("days", 12, "number of puzzle days")
				now := fs.String("now", "", "pretend the time is this (RFC 3339), e.g. a minute before an unlock")
				return func(args []string) error {
					host, _, err := net.SplitHostPort(*addr)
					if err != nil {
						return err
					}
					if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
						return errors.New("the fake server only listens on loopback addresses")
					}
					year := c.year
					if year == 0 {
						year = calendar.Unlock(time.Now().Year(), 1).Year()
					}
					var clk clock.Clock = clock.Real{}
					fakeNow := ""
					if *now != "" {
						off, anchored, err := clock.ParseFakeNow(*now)
						if err != nil {
							return usageErr("-now: %v", err)
						}
						clk = off
						fakeNow = " AOC_FAKE_NOW=" + anchored
					}
					srv := fakeaoc.New(year, *days, clk)
					ln, err := net.Listen("tcp", *addr)
					if err != nil {
						return err
					}
					c.Printf("fake adventofcode.com for %d (%d days) on http://%s\n", year, *days, ln.Addr())
					c.Printf("point aoc at it with:  AOC_BASE_URL=http://%s%s aoc ...\n", ln.Addr(), fakeNow)
					c.Printf("use a scratch data dir too, e.g. AOC_DATA_DIR=/tmp/aoc-dev\n")
					hs := &http.Server{Handler: srv, ReadHeaderTimeout: 5 * time.Second}
					ctx, stop := signal.NotifyContext(c, syscall.SIGINT, syscall.SIGTERM)
					defer stop()
					go func() {
						<-ctx.Done()
						sctx, cancel := context.WithTimeout(context.Background(), time.Second)
						defer cancel()
						hs.Shutdown(sctx)
					}()
					if err := hs.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
						return err
					}
					return nil
				}
			},
		}},
	})
}

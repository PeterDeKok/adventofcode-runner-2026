# aoc runner

One Go binary, `aoc`, that fetches Advent of Code puzzle data, runs your
solutions and (later) benchmarks a team.

**Puzzle text, inputs and answers never enter this repository.** They live in
`~/.local/share/aoc/`, described by the generated `FORMATS.md` there
(`aoc formats` prints it). Test fixtures are invented data, and the tests run
against a fake AoC server; the gateway refuses the real host under `go test`.

## Set up

```sh
make build                      # bin/aoc
mkdir -p ~/.config/aoc
cat > ~/.config/aoc/profile.toml <<'EOF'
schema  = 1
contact = "you@example.com"     # sent in the User-Agent; required
year    = 2026
EOF
bin/aoc cookie set              # paste the `session` cookie value
```

## Use

```sh
aoc watch                # fetch each day's story + input a few seconds after unlock
aoc status               # every day: locked/countdown, story, input, samples, stars
aoc fetch 3              # fetch day 3 now (refuses before unlock; cached forever)
aoc story 3              # print the story from the local cache
aoc samples 3            # list scraped sample suggestions
aoc samples confirm -day 3 ID [-part P -answer X]
aoc run 3                # build, samples (confirmed ones gate), then your input
aoc run 3 -samples       # samples only
aoc runs 3               # run history with verdicts and metrics
aoc submit 3 [ANSWER]    # default: your latest run's answer; always asks first
```

## Dashboard

```sh
make release             # builds the dashboard into the binary (Node needed only here)
aoc serve                # http://127.0.0.1:8026/ — Mine view, auto-fetch while open
```

Keyboard first: `h`/`l` days, `g`+number jump, `p` part, `r` run, `t` samples,
`s` submit, `c` confirm sample, `j`/`k` runs, `?` help, `:` command bar (the
same grammar as the CLI, no shell). `aoc serve` listens on loopback only,
refuses foreign Host headers and origins, and requires the per-session token
embedded in the page it serves.

A solution repo needs only `aoc.toml` (or a `Makefile`); see `examples/` and
`aoc formats`. Set `repo = "~/path"` in the profile, pass `-repo`, or run from
inside the repo.

Requests to adventofcode.com go only through the gateway: at most one every
5 seconds across all `aoc` processes, cached permanently, nothing before
unlock, leaderboards at most every 15 minutes.

## Develop

```sh
make build   # bin/aoc
make test    # go test -race; never contacts adventofcode.com
make check   # gofmt + vet + test
```

Requires Go 1.27; Node 24 only to build the dashboard (`make web`, `make web-test`). Rehearse an unlock against the fake server with scratch dirs:

```sh
bin/aoc dev fake-server -now 2026-12-01T04:59:50Z      # prints the env to use
AOC_BASE_URL=http://127.0.0.1:8099 AOC_FAKE_NOW=... \
AOC_DATA_DIR=/tmp/aoc-dev AOC_CONFIG_DIR=/tmp/aoc-dev-cfg bin/aoc watch
```

`AOC_BASE_URL` puts the gateway in test mode: it then talks only to loopback
hosts, never to adventofcode.com, and never reads the real session cookie.

| Package | Role |
| --- | --- |
| `internal/gateway` | the only path to adventofcode.com; raw response cache, throttle, unlock check |
| `internal/unlock` | fetches story and input after unlock, part 2 story after part 1 is accepted |
| `internal/inputs` | content-addressed inputs and samples with `answers.toml` |
| `internal/puzzle` | story, samples and shown answers derived from raw pages |
| `internal/store` | atomic writes, append-only JSON Lines, flock |
| `internal/formats` | registry that generates `FORMATS.md` |
| `internal/fakeaoc` | fake AoC server (invented puzzles) for tests and `aoc dev fake-server` |
| `internal/contract` | `aoc.toml` / Makefile contract, layering |
| `internal/executor` | native executor (VM executor later) |
| `internal/runner` | `aoc run`: build, sample gate, verdicts, repo lint |
| `internal/submit` | `aoc submit`: preview, cooldown, known-wrong refusal |
| `internal/server` | `aoc serve`: API, security checks, command bar, SSE |
| `web/` | React + TypeScript + Vite dashboard, embedded with `go:embed` |
| `internal/cli` | the command grammar, shared with the dashboard's command bar |

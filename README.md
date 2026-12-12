# aoc runner

One Go binary, `aoc`, that fetches Advent of Code puzzle data, runs your
solutions and (later) benchmarks a team.

This is the runner only (`github.com/PeterDeKok/adventofcode-runner-2026`).
Solutions live in their own repo, such as
[adventofcode-2026](https://github.com/PeterDeKok/adventofcode-2026), which
holds just an `aoc.toml` and code; point the profile's `repo` at it. The
`examples/` here are test fixtures for the runner, not solutions.

**Puzzle text, inputs and answers never enter this repository.** They live in
`~/.local/share/aoc/`, described by the generated `FORMATS.md` there
(`aoc formats` prints it). Test fixtures are invented data, and the tests run
against a fake AoC server; the gateway refuses the real host under `go test`.

## Install and set up

One command, from a GitHub release (linux and macOS, amd64 and arm64):

```sh
curl -fsSL https://github.com/PeterDeKok/adventofcode-runner-2026/releases/latest/download/install.sh | sh
```

or from a clone (needs Go and Node): `make install`. Both install `aoc` into
`~/.local/bin` and run `aoc setup`. The first run is a short wizard, one
question per screen, and each answer says what it will do:

- your contact address, which is sent to adventofcode.com in the User-Agent (required);
- how much handholding you want;
- where your solution repo lives (default `~/adventofcode-YEAR`; created and git-initialised if missing);
- the template language (go or node);
- where shared code lives (`lib`, another path, or `none`; written to
  `aoc.toml` as `[shared]`), and, for a new year's repo whose previous year
  declared shared code, whether to start with a copy of it;
- where the session cookie is kept (`agent`, `file` or `none`), and the cookie itself (hidden);
- whether the daemon starts at login.

`esc` goes back a step and `ctrl-c` quits. Nothing is written until you confirm
the review screen. Then setup writes `~/.config/aoc/profile.toml` and scaffolds
the latest unlocked day (or day 1); if that day is unlocked, it also fetches the
story and input, so `aoc run` works straight away.

Later runs of `aoc setup` show every setting in one list instead: `j`/`k` to
move, `enter` to change, `s` to save, `c` to check the cookie, `q` to quit (it
asks first if you have unsaved changes). The dashboard has the same list under
`[Settings]`, except for settings that change which code runs or where your
credentials go, or write to your repo: the repo, handholding, the language, the build/run/test commands, the stats
repo, scheduled benchmarks, code before unlock and start-at-login. Those stay `aoc setup` only.
"Notify before unlock" is the dashboard's own: a desktop notification 10
minutes before each day's unlock (off by default).

Every question is also a flag: `aoc setup -h`. Use `-yes` for no questions.

Setup works on one year's repo, and says which (the year, the repo and where
that repo comes from) before it asks or changes anything: the default year's,
or with `-year YEAR` that year's, found the way runs find it (see "One repo per
year" below). The repo questions and edits (`-build-tags`, `-shared`, the
templates, `git init`, the copy of last year's shared code) apply to that repo
only. `-year` never changes the default year; `-default-year YEAR` does, and
`-default-year current` puts it back to the current or upcoming event (the
"Default year" setting, also in the dashboard). `-repo DIR` with `-year` is
saved as that year's `[years.YEAR] repo`, unless the year is the profile
repo's own, which sets the profile `repo`:

```sh
aoc setup -year 2015 -build-tags yes     # 2015's repo; the default year stays
aoc setup -year 2015 -repo ~/old/aoc15   # writes [years.2015] repo
aoc setup -default-year current          # the default year follows the event again
```
Without a terminal (a pipe), or with `AOC_PLAIN=1`, setup asks the same
questions line by line. `NO_COLOR` turns colours off.

Handholding levels:

| `-level` | The tool… |
| --- | --- |
| `managed` (default) | creates the repo (`aoc.toml`, `go.mod` or `package.json`, an allow-list `.gitignore`, README) and each day from templates: `aoc new N` makes `dNN/main.go` + `main_test.go` (or `main.ts` + `main.test.ts`) |
| `assisted` | writes your build/run/test command templates to `aoc.toml` (also kept in the profile) |
| `byo` | uses your existing `aoc.toml` or `Makefile` as is |

Release builds: see [RELEASING.md](RELEASING.md).

### Updates

Binaries installed from a GitHub release keep themselves up to date. The
daemon checks GitHub at most once a day. They install a new release
only when all of these hold:

- its `SHA256SUMS` is signed by a key built into your binary;
- the new binary passes a smoke test;
- nothing is running;
- the time is outside every quiet window.

The daemon then offers a restart in the dashboard (or `aoc daemon restart`).

Major versions, and a version you rolled back from, wait for `aoc update`.
Other commands never contact GitHub; they mention a newer release when one is
known. `aoc update` checks and installs now, and `aoc update -rollback` goes
back to the previous binary. In the dashboard, press `?` for version, update
status and buttons.

```toml
[update]
mode = "auto"            # auto | notify | off
unlock_quiet = true      # no updates 04:30-07:00 UTC in December (puzzle unlock)

[[update.quiet]]         # as many as you like
from = "19:00"
to = "23:30"             # earlier than from: crosses midnight
tz = "Europe/Amsterdam"  # default: local time
weekdays = ["mon", "wed"]
months = [12]            # optional
note = "solving with the team"
```

Binaries built from source never replace themselves: `git pull && make install`.

## The daemon

One background process does everything that runs by itself or needs the session
cookie: it fetches each day's story and input a moment after unlock (how far your
clock runs ahead of adventofcode.com, measured from its responses, plus 1 s; the
day shows the progress), syncs
the team's stats repo, runs the jobs your profile asks for (leaderboard poller,
benchmarks, the day's code before unlock), checks for updates, and serves the dashboard on
http://127.0.0.1:8026/. It is the only process that holds the cookie.
Dashboard tabs share one live-updates stream (one tab holds it and relays to
the others, another takes over when it closes or freezes), so any number of
tabs stays within the browser's 6 connections per host.

```sh
aoc daemon start         # in the background; the agent store asks for approval now
aoc daemon status        # cookie state (unlocked / locked / none), dashboard, jobs
aoc daemon unlock        # read the cookie again (after aoc cookie set, or a refused approval)
aoc daemon restart       # after make install: same address, cookie handed over
aoc daemon stop          # forgets the cookie
aoc daemon enable        # start at login (systemd user service, with this shell's PATH); aoc setup offers it
aoc serve                # the daemon in the foreground
```

While it runs, commands that need the cookie (`fetch`, `submit`, `leaderboard`,
`cookie check`, `team poll`, `bench run`) run inside it: no approval per
command. Without it they run on their own (the agent store then asks each
time).

Where the cookie lives is your choice in `aoc setup`: `agent` (encrypted; the
key comes from your SSH agent, which approves once per daemon start), `file`
(plain text readable by you alone) or `none` (no cookie, no requests). The
daemon keeps it in memory only, never hands it out over its API, cannot be
core-dumped or attached to by your other processes, and on `restart` passes it
to its own new executable through an inherited descriptor.

A benchmark in progress does not survive a restart or stop: the daemon
interrupts it first (`restart` says so: `a benchmark is running (2015 day 1);
it goes back in the queue`), puts the job back in the queue as if it never
started, and switches benchmark mode off, also when the worker does not stop
within 10 s. The new daemon runs it again right away. A job a killed daemon
left running is put back in the queue when the next one starts (`interrupted
(daemon restart)`).

### Code before unlock

With `early_code` on (`aoc setup -early-code yes`, managed repos; a change
applies after `aoc daemon restart`), the daemon does what `aoc new DAY`
does 5 minutes before each day's unlock: the day's files from the
templates, only those that are missing (it never overwrites), and the
year's repo first if it has none (with `git init`). The templates hold
nothing from the puzzle, so this reveals nothing. Nothing is opened, and
the dashboard stays on the day you are on.

- **Only on the day itself:** from 5 minutes before a day's unlock to the
  end of that calendar day (US Eastern: until the next unlock). A daemon
  that starts inside that window acts then. A day it missed, another
  year, or a day you open weeks later is left to you (`n`, `aoc new`).
- **30 s to skip:** each creation is announced 30 s ahead; the dashboard
  shows `creating d02/ in 30 s · [skip] X`. Skip (a click, or `X` while
  it is announced) cancels it for that day only. If nobody is looking, it goes ahead.
- **Recorded:** what happened (created, already there, skipped, failed)
  and when, in `daycode/<year>/dDD.json` in the data dir, so a restarted
  daemon leaves the day alone. `aoc new` (and `n`) record there too when
  they write files (`"by": "new"`), so a day you start by hand before its
  window is left alone as well. A record is written once and never
  replaced.

### Getting ready for an unlock

From 10 minutes before each day's unlock (the event's own days, never
another year's), aoc checks what would get in the way of starting the day
the moment it is out, and says how to fix it:

| In the way | Fix |
| --- | --- |
| the session cookie is locked (or missing, or rejected) | `aoc daemon unlock` (`aoc cookie set`) |
| the dev VM is not warm by 2 minutes before unlock, or its images are missing | `aoc vm warm` (`aoc vm build`); not with `run_mode = "native"` |
| no daemon runs | `aoc daemon start` |
| the day has no code, and code before unlock will not create it | `aoc new -year Y DAY` |
| the clock's lead over adventofcode.com is not measured (the fetch waits 3 s) | nothing: a note |
| a watcher (re-run on save) runs for another day | `aoc run -watch DAY` |

`aoc status` shows it as one line until the day's story is in:

```
day 2 unlocks in 9:41 · ready: session cookie locked (aoc daemon unlock)
```

and `aoc run` for another day meanwhile starts with `note: day 2 unlocks in
7:30`. The dashboard shows the same check at the top of every view (below).

## Use

```sh
aoc status               # every day: locked/countdown, story, input, samples, stars, solve times; near an unlock, what is in the way
aoc fetch 3              # fetch day 3 now (refuses before unlock; cached forever)
aoc story 3              # print the story from the local cache
aoc samples 3            # list the samples (-all: also the ones that are out: declined, deleted, edited)
aoc samples confirm -day 3 ID [-part P -answer X]   # -answer also corrects a confirmed or added sample
aoc samples decline -day 3 [-part P] ID             # not a sample: no longer run, never suggested again
aoc samples edit -day 3 [-input FILE|-] [-part P -answer X] ID   # new text is a new (confirmed) sample; the old one goes out
aoc samples add -day 3 -part 1 -answer 16 -param steps=6 FILE   # your own sample; -param (repeatable) is the example's own constant
aoc samples params 3 ID [-part P] steps=6 size=11,7   # set params (steps= removes one, -clear all; no NAME=VALUE: list them)
aoc samples delete -day 3 [-part P] ID              # a sample, or one part's answer; remembered (reject -part P is the same)
aoc samples restore -day 3 [-part P] ID             # undo a decline, delete or edit
aoc samples suggest [-day 3] [-dry-run]   # after an upgrade: read cached stories again; only adds suggestions for content the day lacks
aoc samples suggest -refresh [-day 3] [-dry-run]   # also redo unconfirmed suggestions: new answers, withdraw what the parser no longer suggests
aoc run 3                # build, samples (confirmed ones gate), then your input
aoc run 3 -samples       # samples only
aoc run 3 -watch         # re-run on every save until ctrl-c (see below)
aoc new 3                # scaffold day 3 from the templates (managed; never overwrites; the daemon can do it before unlock)
aoc new 3 fast           # add a solution to day 3 (see below)
aoc test 3               # the language's own tests, with the confirmed samples in $PUZZLE_SAMPLES
aoc test shared          # the [shared] test command (below)
aoc runs 3               # run history with verdicts and metrics
aoc runs prune           # trim old recordings now (the daemon does it hourly)
aoc profile 3            # where the time goes: solve in a loop with pprof, facts, flame graphs, diff vs HEAD (below)
aoc submit 3 [ANSWER]    # default: your latest run's answer; always asks first (warnings: once more)
aoc commit 3             # commit the part in your repo: solution(d03:p1): <title>, with trailers (below)
aoc commit -all          # catch up: a commit per day for every solved part not committed yet
aoc update               # install the latest release now (release binaries)
aoc version
```

A unique prefix of a command or subcommand runs it: `aoc ver` is `aoc
version`, `aoc sam conf -day 3 ID` is `aoc samples confirm …`. A full name
wins over a longer one (`aoc run` is run, not runs); an ambiguous prefix
lists the matches (`aoc ru`: run, runs) and runs nothing. Flags are never
prefix-matched. Commands that act outside this machine or delete need
their full name, and a prefix of one says "type the full name": `submit`,
`team poll`, `samples delete`, `samples reject`, `runs prune`,
`cookie delete`.

`aoc samples suggest -refresh` treats every sample part that is still only
*suggested* as if the current parser had just made it, from the newest
cached page: a different answer for the same text and part replaces the
suggested one (still suggested, with the new time and source), and a text
the parser no longer suggests for that part is withdrawn: out like a
decline (`how = "withdrawn"`), listed by `aoc samples -all` and the
dashboard's declined list as "withdrawn by a newer parser", and
`aoc samples restore` brings it back. When a later parser run (another
refresh, a fetch, `aoc samples suggest`) suggests it again, it goes back
to *suggested* by itself, never to confirmed, with the parser's answer and
a history note ("suggested again by parser <version>" in answers.jsonl);
what you declined or deleted never comes back that way. A sample left
with nothing in play goes out as a whole. A sample made only of
suggestions also gets a part the parser now gives it, unless a sample of
the day has that part confirmed; then new samples are added as without
`-refresh`. Confirmed parts, samples added by hand (they are confirmed),
edited copies and everything declined, deleted or edited are never
touched. Each change is printed per day (old → new answer, withdrawn,
suggested again, added), then the counts; `-dry-run` prints the same and writes nothing.

### Solve times

Every star gets two times, both `h:mm:ss`, or `>24h` from a full day on
(as adventofcode.com's personal stats show them, for every year):

- **official:** from the day's unlock to the accepted answer (when its
  response came in);
- **yours:** from when you started the day to the accepted answer.

You start a day with the first sign of you working on it once it is
unlocked:

- a run of it (`aoc run`, `r`, `t`, watch);
- `aoc new` or `n`, a submit (`aoc submit`, the submit box), a sample added
  or confirmed (`aoc samples add|confirm`, the dashboard), or any other
  `aoc` command that names the day;
- a key press, click or scroll in the dashboard while it shows the day
  (moving the mouse, or leaving the tab open, is not working on it; a key
  or click that takes you to another day does not count for either);
- the day's code changing from the untouched template: the daemon watches
  the solutions repo of each year it serves (its own, and any the dashboard
  shows) for days still waiting for a start, and records the moment it
  notices the change, within a second or so of the save. Writing the
  template (`aoc new`, `n`, the daemon's code before unlock), a save that
  leaves the template as it was, and files outside the day's directories
  (shared code, other days) are not edits. Without the daemon this one is
  not noticed; runs and commands still count.

Nothing before the unlock counts, not even as the unlock: making or running
the code early is preparing, and the clock starts with your first action
after it. The first start is kept, in `starts/<year>/dDD.json` (`aoc
formats`). A day you had solved before starts were recorded has none, and
shows `—`: file times are never taken as a guess, not even for an edit.
`aoc status` lists both per star (`TIME`, `YOURS`).

A solved part's row on the day's card reads `★ 0:12:34 · yours 0:08:10`
(the star's date and time on hover), and the year overview's table has
both per star, with your place on the private leaderboard (`#2`) where the
team's synced snapshot has it: nothing extra is fetched for it, and you are
the `team.toml` member whose `repo` is your year's repo's `origin`. Without
that, the overview says why there is no rank.


One repo per year. The profile's `repo` is its own year's (the year in its
name, e.g. `adventofcode-2026`); another year's repo sits next to it, named
after that year (`adventofcode-2015`), unless `[years.2015] repo = "…"` says
otherwise. Every command with `-year` uses that year's repo, `aoc setup -year`
included (`aoc setup -year 2015 -repo DIR` writes `[years.2015] repo`), and
so does the dashboard for the year shown. Which year is the default is a
setting of its own (`year` in the profile, `aoc setup -default-year`), never
changed by `-year`.

```sh
aoc new -year 2015 1     # the first day of a year also creates its repo (git init)
aoc run -year 2015 1
```

In the dashboard, `[` / `]` change the year; a day without code shows
`[start]` (or `n`), which does the same as `aoc new`.

The command bar (`:`) also takes dashboard commands, which never reach the
CLI: `goto y2015d1p2` (or `goto 2015 1 2`, `goto 5`, `go to year 2015 day 1
part 2`, `year 2015`, `day 5`, `part 2`), `view mine|team|settings`,
`solution NAME`, `overview`, `keys`, `unlock`, `public on|off`. Completion suggests what comes
next (the verbose `go to …` step by step). An empty bar lists every command, and `?` lists them all
with what they do (click one to type it). `aoc …` and `dashboard …` narrow a line (and its
suggestions) to the CLI's or the dashboard's commands. Prefixes work as in
the CLI, over both kinds: `ov` is overview, `prof 2` in the day view is its
`profile 2`, and `st` is ambiguous (stale, status, story).

Keys in the bar:

- Nothing is picked until you move into the suggestions with `↑`/`↓`;
  `enter` runs the picked suggestion when it is a whole command (`profile`,
  not `cookie`, a group), else what is typed. Typing again drops the pick.
  `tab` completes from the suggestions for what is typed now (the picked
  one, else the first), never from the previous line's list.
- History: `↑` on an empty line, then `↑`/`↓`; `ctrl-p`/`ctrl-n` at any
  time. Stepping past the newest comes back to the half-typed line.
- `esc` hides the suggestions first, then closes the bar. While a command
  runs, `esc` hides the bar and the run goes on: its toast shows when it
  ends (`:` shows its output). `enter` is blocked meanwhile; `ctrl-c`
  cancels (a typed `x` is text).
- In the input no printable key is a hotkey, plain or with shift: letters
  are always text (`goto` types right after a command's output). Hotkeys
  there have ctrl/alt or are keys like enter, esc, tab, the arrows,
  Home/End, PgUp/PgDn.
- A confirm dialog (a running `submit` asking, say) takes the focus when
  it appears, so nothing typed in the bar ever answers it: what you typed
  stays in the line, and keys in the first half second after it appears
  are ignored (an `enter` already on its way does not say yes); until
  then its buttons are dimmed and not clickable. On the
  dialog `y`/`enter` say yes, `n`/`esc` no; then the focus goes back where
  it was (the bar's input). The stale re-bench dialog takes the focus too
  (`y` re-bench, `a` bench these too, `n`/`esc` cancel).
- The output: `PgUp`/`PgDn` scroll it and `ctrl-f` opens its search,
  whatever the line holds; `Home`/`End` go to its start/end on an empty
  line (on a typed line they move the caret). In the search box
  `enter`/`shift-enter` go to the next/previous match and `esc` comes back
  to the input. With the output itself focused (click it), `g`/`G`, `/`
  and `n`/`N` work too, and `esc` or `:` come back to the input. `tab`
  stays in the input.
- The input keeps the focus after every command. With the bar open but not
  focused (a click on the page), `:` goes back to it.

Above the calendar, a line sums the year up: stars, total and median
runtime, the slowest part, how many parts are benchmarked. `o` opens the
overview: box plots of the runtimes per part (log scale; every part a dot,
click to open its day) and a table per day. A part's runtime is that of
the day's code as it is now (its code hash): the newest benchmark median of
that code (marked b; b≈ when the benchmark gate failed), else that code's
fastest correct run in `speed` (r, "dev" on the day view: a dev run, not a
benchmark; a debug or draw run times its logging and drawing too); main
solution, your input. Runs and benchmarks of other code never count, and a
benchmark whose runs gave different answers (nondeterministic, so its times
are unreliable) is skipped for an older benchmark of the same code. The day
view's "best", the header's total, the calendar blocks, the README table
and a commit's Runtime all follow this one rule. The same table lists each star's solve
times (see [Solve times](#solve-times)).

### A stars and times table in your README

With `readme_stats` on (`aoc setup`), each year's `README.md` gets a table
of stars and part times per day, between `<!-- aoc:stats … -->`
markers: benchmark medians of the code now (≈ when the benchmark gate
failed, ° when measured by an older benchmark protocol), else its fastest correct dev run, marked ‡ (the rule above);
solve times with `timing = "harness"`, and the note under the
table says so; in a table with both, process times are marked †. aoc
rewrites only that section, after an accepted submit and after
your benchmarks (`aoc bench`, `b`); `aoc readme` does it by hand
(`-print` shows it). Days link to their puzzles, so no puzzle text lands in
the repo. aoc commits the table only along with a commit of yours, and
every such commit's table is that of **its own code** ([Committing a
part](#committing-a-part)): no time of code the commit does not hold.
With `github` set in the profile, new repos
get the Go module path `github.com/<account>/<repo name>`.

### Several solutions per day

A day always has the solution `main`, in the day directory (`d03/main.go`). Add
more to try other approaches without losing the first:

```sh
aoc new 3 fast           # d03/fast/: a copy of main (-from NAME copies another, -blank the template)
aoc run 3 -s fast        # run, test and submit take -s NAME; -s all runs each in turn
aoc runs 3               # the SOLUTION column says which one ran
aoc contract 3           # the day's solutions and resolved commands, with where each value comes from
```

Solutions are declared, never guessed from directories: `aoc new` adds
`[solution.fast]` to the day file `d03/aoc.toml`. That file layers over the
repo's `aoc.toml`: root settings, then root `[day.03]`, then the day file, then
part and solution overrides, with the most specific winning. In commands,
`{dir}` is a solution's directory and `{bin}` the same with `/` as `-`. For
repos whose `aoc.toml` predates `{dir}`, `aoc new` gives the new solution its
own commands, and lets git commit day files if the allow-list did not. On the
dashboard, `S` picks the solution that `r` and `t` run. The team board
benchmarks `main` unless the day file says `bench = "fast"`. Submitting warns
when your solutions disagree on an answer.

### Shared code: `[shared]`

aoc knows that a repo has shared code, and where, never a fixed layout.
Every file outside the days' directories already counts as each day's code
(the hash runs record, and what watch looks at), wherever it lives. The
optional `[shared]` table in `aoc.toml` tells aoc where it is:

```toml
[shared]
paths = ["lib"]                       # directories (or files), relative to the repo
test  = 'go test -tags "{tags}" ./lib/...'   # what aoc test shared runs; {tags} {mode}
```

- `aoc test shared` runs `test` the way `aoc test` runs a day's tests (dev
  VM or native, in `debug`, the output in full).
- A new year's repo can start with a copy: `aoc setup` (and `aoc new` when
  it creates the year's repo) offers to copy the previous year's `paths`
  (`-carry-shared yes|no`). Only files git keeps there are copied, and
  never over a file that exists.
- Managed setup asks for it (`-shared lib|<path>|none`; `none` writes
  nothing) and lets the allow-list `.gitignore` keep its source files and Markdown (a `lib/README.md`).
  Assisted and byo repos add the table by hand.
- Without the table nothing layout-specific happens.

### Structuring your year repo

aoc requires none of this: it is one suggested pattern for code that has
to be fast, chatty and drawn, depending on the run mode. `[shared]` is how
to tell aoc about whatever layout you choose.

```
lib/aoc      the only package that knows aoc's environment: AOC_MODE, $AOC_OUT
lib/dbg      logging to stderr, assertions; no-ops in speed
lib/draw     frames files in $AOC_OUT; no-ops unless draw
lib/grid, lib/graph, lib/parse, …   puzzle helpers
d01/ … d25/  the days
```

- **Promote a helper on its second use**, with a test (`aoc test shared`).
- **Dependencies point one way:** days → helpers → `aoc`, `dbg`, `draw`.
  A helper never imports a day; nothing but `lib/aoc` reads the
  environment.
- **Go: build tags as constants.** Two files per flag, e.g. in `lib/aoc`:

  ```go
  //go:build DEBUG

  package aoc
  const DEBUG = true
  ```

  ```go
  //go:build !DEBUG

  package aoc
  const DEBUG = false
  ```

  (the same for `DRAW`). With `build = 'go build -tags "{tags}" …'`, a
  speed build sees `const DEBUG = false`, so `if aoc.DEBUG { … }` is dead
  code the compiler removes: no branch, no formatting of arguments, no
  allocation in the hot loop. A variable read from `AOC_MODE` at run time
  would still be checked on every iteration, and its arguments built.
- **Node:** check `process.env.AOC_MODE` once at start; nothing is
  compiled away, so keep debug work behind that check.
- **Budgets:** the recording keeps 16 MiB per run by default (`output_cap`,
  up to 256 MiB; what is past it is only counted), `$AOC_OUT` keeps 1000
  files and 64 MiB, and a drawing of every step of a long loop is mostly
  waiting: draw every Nth step, and say so in the frame's label. One
  frames line looks like `{"frame": ["#..", ".#."], "label": "step 300"}`.

### What is timed: `timing` (Go)

By default a run's time is its process, start to exit (`wall_ns`). For Go
that is mostly the process and the Go runtime starting: every day reports
about the same couple of milliseconds, while the solve itself takes
microseconds. With

```toml
timing = "harness"   # aoc.toml, top level; default "process"
```

aoc times the solve call alone. For a speed run or a benchmark it builds
the solution's package a second time, next to your own build, with a `main`
of its own:

- **Contract:** a package-level `func solve(part int, input string) (R, error)`,
  as the scaffolded `dNN/main.go` has; `R` is anything `fmt.Println`
  prints. Without one (or with another signature) the run is timed as a
  process, and the run says why (`timing_note`); it never fails for it.
- **What is timed:** the harness reads the input file (not timed), reads a
  monotonic clock, calls `solve(part, input)` exactly once, reads the clock
  again, and prints the answer as the template's `main` does (`fmt.Println`;
  an error goes to stderr as `part N: <err>`, exit status 3). One call per
  process: a second call could find global state the first one left, and
  give another answer, not only another time. `init()` functions and
  package variables run before the clock starts; that is accepted.
- **Your `main` does not run.** Keep `solve` self-contained: setup that
  `main` does before calling it (flags, globals) is skipped. Editing what
  `main` times changes nothing aoc records, so the template's `main` has the
  harness's timing points (read and convert the input, then start the clock
  around `solve` alone) for when it does run (`timing = "process"`, debug
  and draw runs, a fallback), and says so in the comment above it.
- **A changed `main` is flagged:** when a Go day's `func main` is not the
  template's (compared after gofmt, without comments, the day name ignored),
  `aoc run` prints `warning: dNN/main.go: main differs from the template:
  with timing = harness it is not used for timing` and the day view's facts
  show it on a `main` line. A `main` from an older template version is
  named as one (`main is from an older template (update suggested)`).
  Never a block, and nothing in a repo with process timing, where `main`
  is what runs.
- **Repeatable for profiling:** [`aoc profile`](#profiling-where-the-time-goes)
  calls `solve` many times in one process and compares every answer with the
  first, so a profiled `solve` must not carry package-level state between
  calls nor change its input in place.
- **Nothing in your repo changes.** The build uses `go build -overlay`: a
  copy of the file with `func main` (renamed with `go/ast`, same lines, so
  positions in panics hold) and a generated `zz_aocharness_<hash>.go`, both
  outside the repo (natively a temporary directory; in a VM a hidden
  directory of the VM's own copy). Every generated name carries the prefix
  `aocHarness_<hash>_`, imports included, and is checked against the
  package, so your own `start`, `os` or `harness` never clash.
- **Reported privately:** the time goes to aoc on a file descriptor the
  executor opens for the run, named with a per-run token, never on stdout
  (the answer) or stderr. The `{"aoc_timing_ns": N}` line stays your own
  (indicative), and is not printed: your `main` does not run.
- **Recorded next to the process times:** runs get `solve_ns` (comparable)
  beside `wall_ns`, `timing = "harness"` and measurement version 2;
  benchmarks keep `solve_ns` per measured run. Wherever aoc shows one
  runtime (the runs list `⏱`, best times, benchmark medians, the year
  overview, commit trailers, the README table) it is the solve time when the
  run has one, else the process time, and it says which.
- **Best times prefer the solve time.** A part's best (the day's part line,
  per solution, the year overview and its totals) is a benchmark median of
  the code now (labelled `bench`), a solve time where there is one; without
  a benchmark, the code's fastest dev run, a solve time beating any process
  time; a process time is shown without `⏱`. A total or median over solve
  and process times together is marked `~` (mixed).
- **Fallbacks say so:** a speed run or benchmark that asked for the harness
  and got process timing is marked `~` with the reason (`aoc run` prints it
  under the run, `aoc bench` under the row, the dashboard on hover).
- **Speed only:** debug and draw runs (samples by default) are about output
  and are timed as a process, as before; they are only marked quietly
  (`[debug, process-timed]`, a muted `p`). Benchmarks are always speed.
- **VMs:** the report needs the guest agent of this aoc version, which says
  so in its hello (capability `report`). aoc refreshes the VM assets' copy
  from the `aoc-agent` that `make install` puts next to it by itself: before
  a command boots a VM, when the daemon starts (and every minute after),
  before a watch run and before the benchmark worker starts; images are not
  rebuilt. It never waits for or races an image build (the assets' build
  lock), and never changes a running guest (the boot disk is replaced by
  rename; the warm dev VM is restarted between runs). An agent without the
  capability runs the harness all the same; when no solve time comes back,
  the run says plainly that its agent does not report solve times.

## Where runs happen

`aoc run` and `aoc test` (and `r`/`t` on the dashboard) run in the **dev VM**:
one warm QEMU/KVM VM per solution repo and executor, kept by the daemon (or,
without one, booted for the command and shut down after it). It has the
image's toolchain, the team board's CPU and memory limits, no access to your
home directory, and no network while your code runs (builds reach the package
registry through a proxy that the host closes for runs). Each build gets the
repo as it is now; the toolchain's cache persists, so once warm a day's
edit, build and run takes about 0.1 s (day 1 measured: incremental build
76–122 ms, run 1–2 ms; booting the VM 0.9 s). The daemon boots it two minutes
before each unlock and shuts it down after 30 minutes unused. Dev runs are
recorded as `vm-dev` and never count as benchmarks.

- `-native` runs one command on this machine's toolchain instead;
  `run_mode = "native"` in the profile (`aoc setup`) makes that the default.
  The dev VM needs Linux on x86-64; elsewhere (macOS) runs need that explicit
  opt-in, and native is not well tested there.
- `-vm` runs isolated, as benchmarks do (below).

How you build, test and debug in your own repo is up to you; aoc only needs
the contract's commands.

### What runs print

Stdout is the answer (its last line). Everything else a solution prints is
yours, and aoc keeps it:

- **Live:** `aoc run` shows the solution's stderr as it is written, raw, so
  colours and redrawn screens work, under a header per run; the build's
  output too, so compile errors show at once. `-o` adds stdout, `-q` shows
  nothing. `aoc test` streams the test output in full. In the dashboard's
  command bar the output is drawn a screen at a time and follows the end
  while you are at it (scroll up to read, `[end]` to follow again), with
  search; it keeps the last 64 MiB of a command's output (the run's
  recording has its own budget).
- **Recorded:** each run's stdout, stderr and build output, with the time of
  every write, go to `runs/<year>/dDD/<run id>.out.jsonl` (up to 16 MiB per
  run by default; "Run output kept" in Settings, `aoc setup -output-cap MiB`
  or `output_cap` in the profile set it from 1 to 256 MiB, and
  `aoc run -output-cap MiB` for one run). In the dashboard, a run's details
  show all of it, a screen at a time, with colours rendered, per stream:
  `[start]`, `[end]`, and search (enter for the next match, shift-enter for
  the previous; ignoring case unless you type capitals; the daemon searches
  the whole recording, a few seconds for 256 MiB). JSON lines on stderr
  (e.g. Go's `slog` JSON handler) show as a log table with level filters,
  from the output's last 2 MiB. The replay loads the whole recording when
  you open it (seconds for a big one). A run may print up to 256 MiB on
  each of stdout and stderr, natively and in VMs (an older VM guest agent
  stops at 16 MiB and says so); more on stdout stops the run.
- **Older recordings:** per year, the newest 50 recordings stay whole,
  and so do the recordings of each part's latest run (whatever its
  verdict, input or solution; profile and cancelled runs too) and of its
  latest correct run; the others keep their first and last 1 MiB with a line saying how much
  was left out between them. The daemon trims them in the background
  (hourly; never one a dashboard has open, or one still being written);
  `aoc runs prune [-year Y] [-keep N]` does it now.
- **What printing cost:** every byte a run prints is counted per stream,
  also past the cap (counted, not stored), with the moment the cap was
  reached. A cut run says so in `aoc run`, in its details and with a small
  `cut` mark in the run list: `output cut at 16 MiB after 49 ms · 2.1 GiB
  printed` (in a VM, past 256 MiB of a stream: "more than …"). Printing in
  a hot loop is the usual way a solution gets slow unnoticed.
- **Replay:** a run that redraws its state can be replayed in its details:
  a small terminal emulator shows the screen at any point, plays it frame
  by frame at 2 to 30 frames a second (the default when it has frames: a
  redrawn grid's writes are often nanoseconds apart) or at its own pace
  (long pauses shortened, 0.25× to 8×), and steps write by write or frame
  by frame. All three ways of drawing work: cursor home or clear
  screen; saving the cursor and moving up the grid's height to redraw it
  (any height: unlike a terminal, the replay can move up into what scrolled
  away, so grids taller than your terminal replay whole); and printing
  frames of a fixed size one after another.
- **Files:** each run gets an empty folder named in `$AOC_OUT`. What the run
  writes there (images, GIFs, CSV, standalone HTML, data) is kept with the
  run in `runs/<year>/dDD/<run id>.files/` (up to 1000 files and 64 MiB;
  regular files only), and `aoc run` says where. What did not fit is
  counted the same way: `3 files dropped (64 MiB limit) · 12 MiB`. A run's details in the
  dashboard show images inline, HTML pages in a sandboxed frame or a new
  tab, and JSON-lines data drawn:
  - `{"x": 3, "y": 17, "series": "queue"}` per line: a line chart, one line
    per series (lib/draw's `Chart`); hovering shows the values at an x.
    Big charts are thinned to the chart's width, keeping every peak and dip;
  - `{"frame": ["#..", ".#."], "label": "step 3"}` per line: frames to play.
    Rows may hold ANSI colour codes (SGR: the 16 colours, 256 colours, RGB,
    bold, dim), which the player renders; widths ignore them. A palette
    line, `{"palette": {"#": "green", "O": "#e06c75", ".": "dim"}}`, colours
    by character every frame after it, until the next palette line (`{}`
    ends it): values are the 16 ANSI names (`red`, `bright_red`), CSS colour
    names or hex, or `dim`/`bold`. A row's own ANSI codes win over the
    palette for their cells. Frames without either look as they always did.
  - **Marks and timing** (text frames; lib/draw's frame options, whose
    format comment in frames.go is the source of truth): a frame or delta
    line may carry `"marks": [{"cells": [[y, x], …], "style": "red"},
    {"poly": [[y, x], …], "style": "cyan"}]`, `"hold": 3` or
    `"hold_ms": 300`, and `"fade": 5` or `"fade_ms": 500`. They belong to
    that frame only (the next delta does not inherit them; a frame whose
    marks changed but rows did not is a delta with an empty list). A
    `{"defaults": {"hold": 3, "fade_ms": 500}}` line gives hold and fade
    to the frames after it that name none, until the next one (`{}`
    resets). The player's tick is 1000/fps ms; a frame lasts its hold
    (else one tick). A highlight tints its cells (40%) and outlines them,
    a poly is a closed line through cell centres, in a palette colour (an
    unknown one: the accent); both are drawn over the text and pixel views
    (not the heat view), clipped to the grid. When a frame ends its marks
    fade out over its fade (else they go with it), under the later
    frames' marks; marks fading from more than 512 frames back are not
    drawn. Playing animates the fades smoothly; paused or scrubbed, the
    player shows the moment the frame starts. Exports follow the same
    timeline, with a still every tick while marks fade. Unknown fields
    are ignored; files without these play one frame per tick as before.
  - **Heat frames:** numbers instead of text, one per cell (lib/draw's heat
    writer). The file's first line is a header,
    `{"heat": {"scale": "gyr", "min": 0, "max": 50, "zero": "clear"}}`:
    `scale` is `gyr` (green → yellow → red, the default) or `gray` (black →
    white), not flipped in the light theme; `min` and `max` (both or
    neither) fix the range, values outside it clamped to the ends; `zero`
    is `clear` (the default: a 0 cell is not drawn) or `scale`. A later
    header applies to the frames after it; palette lines are ignored. Every
    whole frame names its encoding, `{"frame": [...], "n": 7, "enc": "u2"}`:
    a cell is k digits of base 64 (`A`–`Z`, `a`–`z`, `0`–`9`, `-`, `_`;
    `A` = 0, big-endian), so a row of c cells is c·k characters (rows may
    differ in length; an empty row is `""`). `u<k>` is an unsigned integer
    (k 1 to 11), `z<k>` a signed one, zigzagged (0, -1, 1, -2 … as 0, 1,
    2, 3 …), `f6` a float32's bits. Delta lines count characters, may start
    mid-cell, and use the last whole frame's `enc`. Integers past ±2^53
    are rounded; NaN and ±Inf are not drawn.

    A heat file always opens in the pixel view (there is no text view):
    every cell is a colour, and its value is written on it when it is big
    enough. Without `min`/`max` the range is the whole run's (clear zeros,
    NaN and Inf left out); `[per frame]` scales each frame on its own,
    `[log]` maps log(1 + v - min), and `[zero: …]` overrides the header's
    zero. The legend shows the gradient with its ends; hovering shows the
    cell's row and column (from 0) and its exact value.

  A run that wrote frames files or charts opens its details on a **draw**
  tab, first among the tabs: one player per frames file, then one chart per
  points file, each under its file name (the output, logs and replay are
  where they were). `[draw]` next to a data file in the files list draws
  that one file on its own, as before.
- **Export:** the replay and the frames players have `[save frame]`, which
  saves the frame shown as a PNG at once, and `[export…]`, a dialog with a
  preview: this frame or a video (where something moves), fit to content
  (cropped to what is drawn, a margin round it, scaled by a whole number to
  at least ~1200 px wide, at most 4096) or 1920×1080 (centred), a caption
  line (`2026 · day 1 · p1 · replay · frame 12/40`), `[copy]` to the
  clipboard where the browser can. A video plays the replay or drawing at
  its own pace, or in about 10 s (never slowed down): 1.5 s at its own
  pace, a smooth (exponential) speed-up over 1.5 s, the middle at whatever
  speed makes it fit, a 1 s slow-down and 1 s at its own pace again, then
  a second on the last frame; with the caption on, it shows the speed of
  the moment (`×1` … `×240`). It records it live: MP4 where the browser records it, else WebM (Firefox), with its
  duration written in so players can seek. Keep the tab visible while it
  records. The image uses the dashboard's colours on its page background,
  and the choices are kept in this browser. In public mode the text views
  export their fakes; the covered pixel and heat views do not export.
- **Never for benchmarks:** benchmark runs are neither streamed nor
  recorded, and get no `$AOC_OUT`.

Generated pages are served from a second local address, never the
dashboard's: in a sandbox (no cookies, no storage, no access to the
dashboard), with no network beyond the run's own folder, behind a random
path only the dashboard learns. A page can load files it wrote next to
itself, but nothing from the internet, and it cannot send anything
anywhere.

### Run modes: speed, debug, draw

Every run has a mode, and aoc passes it to both the build and the run, so
debug and drawing code costs nothing when it is not wanted:

| Mode | `AOC_MODE` | `{tags}` | What the solution adds |
| --- | --- | --- | --- |
| `speed` | `speed` | (empty) | nothing: only the answer |
| `debug` | `debug` | `DEBUG` | debug output on stderr |
| `draw` | `draw` | `DEBUG,DRAW` | drawings in `$AOC_OUT`, plus debug's output |

- **Three channels, never shared:** stdout is the answer (its last line);
  stderr is debug output (text, or JSON log lines); drawings go to
  `.jsonl` frames files in `$AOC_OUT`, one file per visualisation.
- **Build:** `{tags}` and `{mode}` in an `aoc.toml` command expand per
  run, e.g. `build = 'go build -tags "{tags}" -o bin/{bin} ./{dir}'`. Each
  mode is built separately. A build command without them keeps working;
  the mode then reaches it only as `AOC_MODE` (in the build's environment
  too, natively and in the VMs). Node has no build step: check
  `process.env.AOC_MODE`. New managed Go repos build and test with
  `-tags "{tags}"`; for an older managed repo, `aoc setup` offers to add
  it ("Mode in builds", `-build-tags yes`) and never changes it unasked.
- **Defaults:** samples run in `debug`, your input in `speed`.
  `aoc run -mode speed|debug|draw` runs everything in one mode, and
  `-mode auto` is the defaults. `aoc test` runs in `debug`.
- **Dashboard:** `[mode: auto]` in the runs header cycles auto → speed →
  debug → draw. `r`, `t` and the watcher follow it (a running watcher
  switches at once and checks the code again in the new mode). The choice
  is kept per browser.
- **Benchmarks** always build and run in `speed`, whatever is chosen.
- **Recorded:** each run records its mode (`variant` in the run log; runs
  from before modes count as `speed`), `aoc runs` has a `MODE` column, and
  `aoc run` marks timings taken with debug code in them (`[debug]`). The
  dashboard's run list tags debug and draw runs (speed has no tag), and
  their details say the mode.

### Sample params: `AOC_INPUT_KIND`, `AOC_PARAM_<NAME>`

Some examples use other constants than the real puzzle ("after 6 steps",
"the example grid is 11 wide", "expand by 10 instead of 1000000"). A
sample's part can carry **params** for that, so you never edit the
constant by hand between runs:

- **Every run** gets `AOC_INPUT_KIND=sample` or `AOC_INPUT_KIND=input`.
  A run on a sample also gets one `AOC_PARAM_<NAME>` per param of the part
  being run, the name upper-cased: `steps = "6"` is `AOC_PARAM_STEPS=6`.
  Builds and `aoc test` get neither; a run on a real input never gets
  params, so your solution's default is the real puzzle's value. Like
  `AOC_MODE` they are aoc's: the contract cannot set any `AOC_` variable.
  Natively and in the VMs alike; benchmarks run real inputs only.
- **Reading them:** any language can read its environment, with the real
  puzzle's value as the default:

  ```go
  steps, err := strconv.Atoi(cmp.Or(os.Getenv("AOC_PARAM_STEPS"), "64"))
  if err != nil { panic("AOC_PARAM_STEPS: " + err.Error()) }
  ```

  ```python
  steps = int(os.environ.get("AOC_PARAM_STEPS", "64"))
  is_sample = os.environ.get("AOC_INPUT_KIND") == "sample"
  ```

  A managed Go repo's `lib/aoc` has `aoc.Param("steps", 64)`,
  `aoc.ParamString` and `aoc.Sample()` for the same.
- **Per part:** params belong to the statement that gives the expected
  answer, so part 2 can differ (`steps = 6` for 16, `steps = 10` for 50).
  Names are `[a-z][a-z0-9_]*`, at most 32 characters and 16 per part;
  values are one line of at most 256 bytes (numbers, or `11,7`: parsing is
  the solution's business). They live in the sample's `answers.toml` as
  `[p1.params]` / `[p2.params]` (FORMATS.md); real inputs refuse them.
- **Setting them:** `aoc samples add … -param steps=6` (repeatable;
  `p1:`/`p2:` in front must name the part added), `aoc samples params DAY
  ID [-part P] steps=6` (`steps=` removes one, `-clear` all, no assignment
  lists them; without `-part`, every part with an answer), or the
  dashboard's sample form: a params field per part (one `name = value` per
  line) with "same params for both parts", ticked when both parts are there
  with the same params. Suggestions from the story never guess params.
- **Runs:** each run records the params it got (`params` in the run log).
  `aoc run`, the watcher and the dashboard show them next to the input:
  `sample 3 · steps=6`; the story badge and the inputs list after the
  answer: `sample 2 · p1 → 16 · steps=6`. Changing a part's params makes
  its earlier runs **stale** (◷, "not run with these params"), as a code
  change does; a stale run keeps the verdict it got, and the determinism
  check never compares runs with different params. Params are puzzle
  constants, not answers or input: safe to print.

### Re-run on save

`aoc run 3 -watch [-p P] [-s NAME] [-samples] [-mode M]` (or `w` on the dashboard, or
its runs section's `[watch: off]` toggle) runs the part's samples, then your input
when they pass, every time you save the day's code. The day's code is what
its hash covers (below): every file of the repo except other days'
directories and Markdown files (any `*.md`, at any depth), so shared code (helpers, the
module files, `aoc.toml`) counts wherever it lives. Ignored build output
and hidden directories are not watched.

- **Only code that changed since it was last checked:** turning watch on,
  and every save, compares the day's code (its hash, as runs record it)
  with the part's latest run, whatever started it (`aoc run`, `r`, `t`, a
  watch run). The same code runs nothing. With no runs yet, it compares
  with the untouched template that `aoc new` writes, so a freshly scaffolded
  day, a save of the unchanged template, or edits undone back to it run
  nothing either. New settings (part, solution, samples only, mode) are
  compared the same way, with that part's and solution's latest run in the
  mode the watcher would run it in (switching to `draw` runs once to draw). Without
  samples only, a run that only ran the samples doesn't count (unless a
  failing sample blocked your input), so turning `[samples only]` off runs
  your input for code that has only run its samples.
- **What counts as a save:** saves within 300 ms are one; a save that
  changes no code file's content (the same bytes again, a touched file,
  editor swap files, ignored build output) runs nothing.
- **A newer save wins:** it cancels a run still in progress, which is
  recorded as `cancelled · watcher` and never counts. `-samples` (the dashboard's `[samples only]`) skips your input,
  for slow solutions.
- **Recorded like any run** (dev VM, or native with `run_mode = "native"`),
  with their output, and marked as watch runs. Nothing is ever submitted
  or benchmarked automatically.
- **One watcher per repo and day, in the daemon:** it survives a closed
  tab, and `aoc run -watch` and the dashboard see the same one. Without a
  daemon (or with `-native`), `aoc run -watch` watches in its own process.
  A command that runs code (`r`, `t`, `aoc run`) takes precedence: it
  cancels a watch run in progress, and the watcher waits for it.
- **When it stops:** when the dashboard turns it off, after 30 minutes
  without saves, or when nothing holds it any more: ctrl-c in the last
  `aoc run -watch` attached to it stops it, unless the dashboard turned it
  on (then it keeps running).

The CLI prints one line per run (`14:02:03  ✓ samples 2/2 · ✓ 42 · 1.3ms`),
and says why when it ran nothing (`watching · no change since run #12`,
`watching · template unchanged`; the dashboard's status says the same);
on a terminal, a repeat of the same outcome rewrites that line with a
count instead (`✓ 42 ×7 · 3 versions · 1.2ms–1.5ms`). The dashboard shows
the watcher's status by the runs header, a toast only when the result
changes, and its runs (marked `w`) in the run list with all the others:
newest first, 20 a page (`[older: … ▸]`, or `j` past the last one, shows
the next 20), with the three newest runs on your input pinned above it so
their result never scrolls away.

Every run records a hash of the day's code it saw (`code` in the run log).
The submit box takes the latest answer from the code as it is now ("from
watch run #14 · current code"); when the current code has none (it fails
or has not run yet) it keeps the older answer, marked "code changed since"
in amber, and the confirmation says so. An answer you typed is never
replaced. Runs whose answer AoC already ruled out are marked in the run
list: "known wrong" (submitted before) or "out of bounds" (outside its too
high / too low hints).

### Before submitting: refusals, warnings, hints

`aoc submit` and the submit box check an answer against what is known
locally before anything is sent. **Refusals** stop it: the part is already
solved, the answer is empty or spans lines, it was submitted before and was
wrong, it is outside AoC's too high / too low bounds, or the wrong-answer
cooldown is running. **Warnings** do not stop it, but ask for one more press
first:

- `same_as_part1`: a part 2 answer equals your accepted part 1 answer;
- `sample_answer`: it equals one of the day's sample answers for the part
  (the expected one, or what a run printed for a sample);
- `code_changed`: the run it came from ran code that changed since;
- `unclean_run`: that run failed or timed out, or the samples of its code
  (same code hash, same solution) were wrong, failing or not run;
- `typed_differs`: you typed it, and the latest run of the current code
  printed something else;
- `nondeterministic`: the code it came from (a typed answer: the current
  code) gave different answers on your input, in runs or in a
  benchmark's runs (see below).

**Hints** are only shown: the answer is 0 or negative, or it is text where
this year's other accepted answers are numbers (or the reverse).

Where the answer came from matters: `aoc submit 3` takes your latest run's
answer and knows that run; `aoc submit 3 -run ID` names a run (and takes its
answer if none is given); an answer on the command line without `-run` is
typed. With warnings, `aoc submit` prints them and asks `⚠ N warnings above:
submit anyway?` before its usual `Submit "…"?` question, which is unchanged.

On the dashboard the submit box lists the warnings and hints for whatever it
holds (the default answer's come with the day, a typed one's are asked for as
you stop typing). With warnings the button reads **⚠ submit anyway**: the
first press (`s`, enter or a click) acknowledges them, the next one is
today's submit with its usual confirmation. Changing the answer drops the
acknowledgement. The dashboard passes the acknowledged warnings on
(`aoc submit -ack CODES`); one that appears in between, say because you
saved the code, is asked about again, and one that appears after the last
question stops the submission without sending anything.

### Same code, different answers

Code that does not always print the same answer (map iteration order, a
data race, uninitialised memory) makes AoC's verdict a matter of luck. aoc
checks for it passively: it compares the answers that runs and benchmarks
printed anyway, per code hash, input, part and solution, and says so when
they differ. It never runs anything by itself to find out.

- **The run list** says it once, above the runs, per code and input
  (samples too): `⚠ same code, different answers on your input: #4 #6 8305
  · #8 8306` (`bench×10`: that many of a benchmark's runs). Each affected
  run gets a small `≠` with the details on hover.
- **The submit box and `aoc submit`** give the `nondeterministic` warning:
  `this code gave different answers on your input (#4 7291, #6 7290)`. It
  is a warning, not a refusal: one more press, `-ack` as usual.
- **`[run again]`** in the submit box, while it holds a run's answer of
  the current code, runs that code once more the normal way (`aoc run DAY
  -p P`, samples first). Its answer joins the comparison like any run's.
  Nothing is ever re-run without you asking.
- **Across modes:** a debug or draw run is compared with speed runs of the
  same code, since debug code must not change the answer. Where the runs'
  modes differ, each says its mode: `#4 speed 8305 · #6 debug 8306`.
- Only differences are reported. The same answer twice proves nothing, so
  there is no "deterministic" mark anywhere.
- Runs from before code hashes, and failed or timed-out runs (no answer),
  are never compared.


`aoc run 3 -vm` runs the same contract the way team benchmarks do: a fresh
VM per input instead of the warm dev VM:

- **Build:** the build happens in a build VM. Its only route out is a host
  proxy that allows HTTPS to the executor's package registries
  (`proxy.golang.org`, `sum.golang.org`, `registry.npmjs.org`). A per-executor
  dependency cache persists between builds.
- **Run:** each input runs in a fresh run VM with no network device.
- **Isolation:** the code and the input are copied in through the guest agent.
  Nothing else from your machine is visible, including the session cookie.
- **Metrics:** wall time is the process's own, measured next to it by the
  guest agent (as benchmarks record it; runs before this recorded the host's
  round trip, transport included, and keep it). User and system CPU time and
  peak memory (cgroup `memory.peak`) come from the guest, plus instruction
  counts where the host virtualises its performance counters. With
  `timing = "harness"`, the solve time comes from inside the process
  ([What is timed](#what-is-timed-timing-go)).
- **Benchmark gate:** a run on a machine that fails the gate (AC power,
  governor `performance`, turbo off, vCPUs pinned to physical cores) is
  recorded as non-canonical.

```sh
aoc vm status            # assets, KVM/QEMU, benchmark gate
aoc vm recipes           # executor recipes in use: built-in, release or local
aoc vm warm [DAY]        # the daemon boots the dev VM now (it does so 2 minutes before each unlock)
aoc vm fetch             # release binaries: download this release's kernel (signed)
aoc vm build             # build the executor images from their recipes
make vm                  # from source: build them (Docker for the kernel only)
make test-vm             # the VM tests against those assets
```

Needs Linux on x86-64 with `/dev/kvm` and `qemu-system-x86_64`. Release
binaries fetch the kernel (it ships with its source) and the small guest
agent `aoc-agent` from their release and build the images on this machine;
no images are downloaded from the release. A source build's `make vm`
builds `bin/vm/aoc-agent`, and `make install` puts it next to `aoc`, where
aoc finds it. The agent is not inside the images: a VM boots it from its own
tiny read-only disk, and it then mounts the executor image read-only and
makes it its root, so a new aoc never rebuilds an image. The first VM run
(`aoc run`, `aoc test`, `aoc bench`) builds any image that is missing or out
of date (another recipe, another host CA bundle, another image builder)
before it starts,
with its progress on stderr; the first build downloads a few hundred MB
from upstream and takes a minute or two, later ones reuse the downloads.
The daemon builds stale images itself, in the background as soon as
nothing runs (no command, puzzle request or benchmark), and in any case
from 15 minutes before an unlock, so the 2-minute warm-up finds them
ready; benchmarks wait while it builds, and a watch run in the meantime
says the images are being built. `aoc vm status` and the dashboard's "runs"
line say what is pending.
A source build makes the
guest kernel (pinned Linux LTS, everything built in) with Docker. aoc builds
the executor images itself, without Docker or root, from the recipes in
`internal/vmimage/executors.toml`: it downloads the pinned parts from
upstream (Debian's slim userland from its registry, Debian's `make` package
from snapshot.debian.org, the official Go and Node tarballs; each checked
against its sha256 and kept in the assets' `downloads/`), merges them in
memory, adds the guest agent and your host's CA bundle (`SSL_CERT_FILE`,
else the system bundle) and writes a read-only ext2 image. Unpacking the
Debian package needs the host's `xz` (xz-utils). The images have `make` but
no C toolchain (Go builds with `CGO_ENABLED=0`). Both formats are described
in `aoc formats`. Release binaries take newer recipes from the latest
release's signed `executors.toml`. Your own executors go in the same format
in `executors.toml` in the config dir: unsigned, listed as `local` by
`aoc vm recipes`, and only under names of their own (a local `go` does not
replace the built-in one). `aoc vm recipes` shows which recipe each executor
uses and where it comes from.

### Benchmarking your own code

```sh
aoc bench 3                # both parts of main, your working tree as it is now
aoc bench 3 -p 2 -s fast   # one part, another solution (-s all: every one)
aoc bench stats 3          # your history: median and spread per code version
aoc bench -stale -dry-run  # what went stale only through shared code, and what is left out
aoc bench -stale [-older]  # re-bench all of it in one job (asks once)
aoc bench -stale -all      # and every left-out part that is solved: bench it anyway
```

The same protocol as team benchmarks: the working tree is copied once (later
edits change nothing), built in a build VM, then each part and input gets
1 qualifying run and 10 measured runs. Each measured run boots its own fresh
run VM, makes 2 warmup calls in it and then the measured call, each in a
fresh copy of the build, so the warmups warm the VM that measures. `b`
on a day in the dashboard does the same for the selected part and solution,
and the day shows the history under its runs. While a benchmark of the day
is queued or runs, its header says where it is, live: `queued · 2nd in
line`, `building`, `qualifying run`, `measuring 3/10 · 1.32 ms so far` (the
median of the runs so far, when one part on one input is measured), or
`deferred: <why> · retried 14:45`; a benchmark that failed says why, with
`[retry]`, for a day or until the next one.

Asking for a benchmark while one runs queues it (say part 1 while part 2
runs); the Benchmarks section lists the queue with each job's place, and the
request answers `queued (#2)`. A request equal to a job already queued or
running (same day, parts, code and `-force`) is not queued again: it answers
`already queued (#1)` or `already running`, and `aoc bench` follows that job.
A part a queued both-parts job covers counts as equal. Each job holds the
daemon's command slot while it runs and gives it back between jobs: a run
(`aoc run`, `r`, `t`, a watch run) asked for meanwhile waits for the job
instead of being refused, then goes before the next job, with turbo back on.
A run made while benchmark mode is on anyway (outside the daemon) is labelled
`turbo off (bench mode)` (`t` next to its time in the dashboard).

- **Stale benchmarks:** a day's code hash covers shared code too (`lib/`,
  `go.mod`, `aoc.toml`), so a shared-code change makes every day's benchmark
  "not current" and its time disappears from every view. Each benchmark
  also records `own_code`, the hash of the day's own directories only.
  `aoc bench -stale [-year Y] [-older] [-dry-run]` finds, per day, part and
  solution with a benchmark: **shared code changed** (the newest benchmark
  on your input has the day's own code as it is now; an older result
  without `own_code` counts when it was measured from a clean commit and
  the day's directories equal that commit's), **an input without a
  benchmark of this code**, and with `-older` **an older method** (°,
  measured again). Left out, each with its reason: parts not solved,
  benchmarks not verified (wrong, failed, timed out, or unverified on an
  input whose answer is known), the day's own code changed (or unknown),
  nondeterministic benchmarks. A dry run lists all of it; otherwise it asks
  once (`Re-bench 4 parts over 3 days, 9 measurements, ~3 min?`, the
  estimate from your recent jobs) and queues one job over every day, which
  skips inputs measured already; failures caused by the shared change are
  listed apart (`d04 p2: build failed (exit 1) after a shared-code
  change`). It says `lib` instead of shared code only when every changed
  shared file is under `lib/`.
- **Not current, benchmark anyway:** every solved part of the main solution
  without a benchmark of the code now on your input is **not current**:
  the stale ones, the ones left out above, and the ones never benchmarked
  on your input (`never benchmarked`, a day you have not run `b` on yet).
  Parts not solved never count. `aoc bench -stale -all` (`[a]` in the
  dashboard) takes the stale parts plus every left-out part that is solved,
  whatever its reason: the qualifying run checks the answer, and a current
  benchmark that was wrong or nondeterministic is measured again, so
  nondeterminism is detected again. Its dry run lists both groups (`+`:
  `-all` benchmarks it) and the parts not solved last; its confirm says
  which is which (`Benchmark 6 parts over 4 days (2 stale, 4 benched
  anyway), 14 measurements, ~4 min?`), and so does the queue (`· 2 stale
  parts · 4 benched anyway`); only the stale ones can be listed as broken
  by the shared change.
- **On the dashboard:** `· N not current` next to the header's total
  (Mine) whenever something is, and the command bar's `stale` (or `bench
  stale`) open the dialog: the stale parts to re-bench (`[y]`), then
  "not current, left out" with each part's reason, and `[a] bench these
  too`, each with its count and estimate; `[a]` works when nothing is
  stale. `stale all` opens it with `[a]` as the default (`enter`), `stale
  older` with the tick for the older method. The commit dialog's offer
  re-benches only the stale parts; at commit time a day with uncommitted
  own code stays out of `[a]` too.
- **Kept locally:** every result goes to `bench/mine/<year>/dDD.jsonl` in the
  data dir, tagged with the commit and whether the tree had edits, so you
  can compare versions. The same code is not measured twice (`-force` does):
  a benchmark of code that was measured already finishes at once, and the
  day says so, `already benchmarked: same code as the 22:45 result ·
  [measure again] B` (a toast too, after `b`), for a day or until the next
  one. `B` on the dashboard is `b` with `-force`. A forced result is kept
  beside the earlier one; the history, the year overview and commit
  trailers use the newest.
  Each result also keeps what every run printed and the day's code hash
  (the one runs record), and never sends either to the team.
- **Nondeterministic:** when a benchmark's runs printed different answers,
  its times are unreliable: the code did different work between runs.
  `aoc bench` and `bench stats` mark them `!` and print the answers under
  the row (`⚠ nondeterministic: … (8305 ×10 · 8306 ×3)`); the dashboard's
  history and the year overview (`b!`) mark them too. The answers also
  count in [the check above](#same-code-different-answers): a run list mark,
  and the submit warning for that code. With a proven answer the first
  different answer is wrong and ends the benchmark, as before.
- **Shared with the team** when one is set up, the repo's `origin` is a
  member's `repo` in `team.toml`, the tree is clean and HEAD is pushed: the
  result also goes to the stats repo under that member, labelled with this
  machine. `-no-team` keeps it local.
- **Time limit:** the team's `time_limit`, else one minute per run.
- Runs on your input without an accepted answer are measured and marked
  unverified. Only the benchmark machine with the gate passing gives
  canonical numbers; elsewhere they are marked ≈.

### Profiling: where the time goes

```sh
aoc profile 3                 # the last unsolved part (else 2) of main, your input
aoc profile 3 -p 1 -s fast    # another part or solution
aoc profile 3 -input 3f9a1c   # a stored input or sample (ID prefix)
aoc profile 3 -samples 3000   # a longer loop (default 1000 CPU samples, ~10 s of CPU)
```

A profile run calls your Go `solve` in a loop with `runtime/pprof` on and
explains where the time goes: the heaviest call paths through your code, the
hot functions with their facts, named patterns, flame graphs, and the change
since the last committed code. It is not a benchmark: it runs in the warm dev
VM (or natively with `-native`, or when `run_mode = "native"`), as a speed
build, with profiling overhead, and it never counts as a part's runtime, in
the determinism check, the README table, a commit's `Runtime` or benchmarks.
The dashboard's command bar takes `profile [flags] DAY` too, and in the day
view `profile` alone profiles the part and solution shown (`profile 1`,
`profile 2`: that part). There is no hotkey (`p` switches the part).

- **Needs** an executor whose recipe declares a profiler (`profilers =
  ["pprof"]` in `executors.toml`: `go` does) and the timing harness's
  contract, `func solve(part int, input string) (R, error)`, whatever
  `timing` says. Otherwise it refuses: `profiling is not supported for
  executor node`.
- **The loop:** solve is called until about `-samples` CPU samples are
  collected (100 per second of CPU), or until the next call would pass 30%
  of the time limit (`-timeout`). Then a window with every allocation
  recorded (`runtime.MemProfileRate = 1`, up to 1 s or 100 calls) and a
  short trace (up to 1 s, 5 calls or 32 MiB).
- **Repeatable solve:** every call's answer is compared with the first
  call's; a difference stops the run, `solve is not repeatable: iteration N
  gave a different answer (package-level state, or the input changed in
  place?)`. So a profiled `solve` must not carry package-level state from
  one call to the next. With only one call in the time limit it says
  `repeatability not checked (1 call)`. The answer itself is never printed
  by `aoc profile`; the run's record keeps it, as every run's does.
- **What it prints:** where it ran, the calls and samples, repeatability,
  the median call of the loop (labelled profiled, not a benchmark), the
  verdict, the heaviest paths (`solve → part2 → neighbours   41.2%`), the
  hot functions' facts, the patterns, the diff headline and the absolute
  path of `report.html`.
- **Facts** (deterministic, from the profiles and the compiler): per hot
  function (your module, from 2% cumulative CPU, at most 15) flat and
  cumulative share, CPU per call, allocations and bytes per call, not
  inlined (with the inline cost), values escaping to the heap, bounds
  checks kept; and the GC's share of CPU. **Patterns** are neutral labels
  for known causes recognised from runtime functions under a hot function
  (map access, allocation, slice growth, string building or conversion,
  hashing, interface conversion or assertion, fmt/slog in a hot path,
  defer, channel operations, sorting through an interface) and GC
  pressure (GC from 10% of CPU). They describe; they never say what to do.
- **Baseline, per part** (same solution and input): the last committed code
  (HEAD), from a stored profile of exactly that code, else HEAD is profiled
  first in the same invocation, as a record of its own (from a snapshot of
  the committed files, `git archive`); without committed code of the part,
  the previous profile run of the part. When the working tree equals HEAD
  there is no diff, and it says so. The diff is per solve call (the loops
  make different numbers of calls): `neighbours −62% (12.1ms → 4.6ms per
  call)`, by function and by path, plus `go tool pprof -diff_base`'s own
  output in `baseline.txt`.
- **Files** (the run's details, `runs/<year>/dDD/<id>.files/`):
  `cpu.pprof`, `allocs.pprof`, `trace.out`, `diag.txt` (the `-gcflags=-m=2`
  and bounds-check diagnostics of the hot functions), `flame-cpu.svg`,
  `flame-allocs.svg`, `summary.txt`, `report.html` (all of it on one page,
  no script, no network), `baseline.txt` and `profile.json` (the same as
  data). `go tool pprof cpu.pprof` reads them on any machine with Go.
- **Never in your repo:** no profile is ever written there, in particular
  never a `default.pgo` (Go's default `-pgo=auto` would quietly change your
  speed and benchmark builds). The harness build uses `-overlay` from
  outside the repo, as timing does.
- **Where the post-processing runs:** `go tool pprof` (built from the
  toolchain where the run is) turns the profiles into text there; aoc reads
  that text on the host. No pprof library, no new dependency.
- **In the dashboard:** the run list tags it `profile`, and its time is the
  loop's median call with a quiet `prof` mark (profiled, not a benchmark;
  never a best). Its details open on the **profile** tab, before output:
  the summary (calls, samples and why the loop stopped, repeatability,
  solve per call, GC share, allocations per call), the heaviest paths, the
  hot functions table (flat, cum, per call, allocations, inlining, escapes,
  bounds checks; hover a name for its full name and file), the patterns, the
  baseline and the diff (headline, then per function and path, cheaper in
  green), notes, and both flame graphs (`[fit]` or `[1:1]` to scroll;
  `[open ↗]` one for its hover names). `[?]` explains the tab. Along the
  top:
  - `[open ↗] report`: `report.html` in a new tab, from the sandboxed files
    origin like other run files.
  - **copy path** `[report.html] [cpu.pprof] [allocs.pprof] [trace.out]`:
    the file's absolute path on this machine, for `go tool pprof` in a
    terminal (the Clipboard API, else the old copy command; if both fail
    it shows the path).
  - **web UI** `[pprof cpu ↗] [pprof allocs ↗] [trace ↗]`: the daemon runs
    `go tool pprof -http=127.0.0.1: -no_browser` or `go tool trace
    -http=127.0.0.1:0` on the run's file, on this machine, and the
    dashboard opens it in a new tab. Loopback only, behind a small proxy of
    the daemon's that refuses other host names (DNS rebinding) and notices
    use. One process per run and file, reused while it runs; stopped after
    10 minutes without a request, and with the daemon (click again to
    start a new one). It needs Go where the daemon runs (`go` in its
    `PATH`): without it the buttons are dimmed and say so; copy the path
    instead.

  In public mode the tab's function names and paths show as fakes and its
  times are scaled, the flame graphs are covered like other images a run
  drew; `[open ↗]` and the web UIs show the real files, as other run files'
  `[open ↗]` does.

### Committing a part

```sh
aoc commit 3                    # the newest accepted part; the type is suggested
aoc commit 3 -p 2 -type perf -m "a map instead of a slice"
aoc commit 3 -lib "grid: neighbours with diagonals"   # when shared code changed too
aoc commit 3 -p 1 -type measure # record part 1's numbers after the fact, no files
aoc commit -type repo -m "go 1.25"   # repo-level files (aoc.toml, go.mod, the README); no day
aoc commit -all                 # catch up: every solved part not committed yet, a commit per day
```

`aoc commit DAY [-p 1|2] [-type T] [-s NAME] [-m SUMMARY] [-lib SUMMARY]`
makes one commit per part (or one for both, below) in the year's repo, with a plain `git commit`
on your machine: your git config applies (signing, hooks), and nothing is
ever pushed. It shows the plan first and asks (warnings: once more, as
for submit). On the dashboard, `C` opens the same plan as a dialog for the
selected day, part and solution: pick the type (`1`-`8`, each explained in
a line; none is picked when nothing is suggested), write the summary, untick files, read the messages and trailers
as they will be written, then `enter` (warnings: once more). It commits
with `aoc commit … -plan FP -yes`, so a plan that changed in between is
refused rather than made.

| Type | For | Subject | Trailers |
| --- | --- | --- | --- |
| `solution(d03:p1)` | a newly solved part | the puzzle's title: `solution(d03:p1): <title>` | all |
| `solution(d03)` | both parts at once, neither committed before | the puzzle's title | all, each part's under `P1-`/`P2-` |
| `fix(d03:p1)` | a bug fix | your summary (`-m`) | the runtime set |
| `perf(d03:p1)` | a runtime improvement | your summary | the runtime set, `Runtime-Before`, `Speedup` |
| `draw(d03:p1)` | a visualisation | your summary | none |
| `refactor(d03,d05)` | solutions adapted after a shared-code change | your summary; every changed day | none |
| `lib` | shared code (`[shared] paths`) | your summary (`-lib`, or `-m` with `-type lib`) | none |
| `measure(d03:p1)` | a part's numbers recorded after the fact; an empty commit, no files (but the stats README) | the puzzle's title | the part's own (runtime set, solve times, wrong answers, `Solution`) |
| `repo` | repo-level files: everything outside the days' directories and the `[shared] paths` (`aoc.toml`, `go.mod`, `.gitignore`, the README, a Makefile) | your summary (`-m`); `initial skeleton` in a repo without commits | none |

The title is the only puzzle text that goes into a commit. `-m` is a
solution or measure commit's body, and the summary of every other type.
`measure` is for numbers you did not commit when you could (part 1, say,
when you started part 2 before committing it): it records the part as it
measures now without rewriting history, takes no files (every change is
listed as not included; the stats README aside, below) and is never
suggested.

- **Suggested type** (pick another with `-type`), the first rule that
  holds: `solution` while the part has no solution commit in git history
  (`solution(dDD:pN)` or `solution(dDD)`; a part that has one is never
  suggested `solution`); `perf` when its Runtime is below the part's last
  committed one and both are benchmark medians (with a dev run on either
  side, the plan says to bench first instead); `refactor` when shared code changed together with other
  days; `lib` when only shared code changed (and whatever the type, changed
  shared code goes first in a `lib` commit); `repo` when only repo-level
  files changed. Otherwise nothing is
  suggested: the dialog picks no type, and the CLI needs `-type`, listing
  the types with what each is for.
- **Which files:** the day's directory and its solutions' directories.
  Changes under `[shared] paths` go into a `lib` commit made first. Other
  days' changes and repo-level files (`go.mod`, the README) are listed as
  not included (`refactor` takes every changed day; `repo` takes the
  repo-level files, and only them). `-exclude PATH,…` (the dialog's ticks)
  leaves files out.
- **A stats README per commit:** with `readme_stats` on, every commit of
  the plan that changes code (lib, refactor, draw, solution, fix, perf, a
  repo commit with config files, the skeleton) carries the README whose
  table is computed from **that commit's tree** (the day hashes of the
  files as they will be committed), when it differs from the README
  before it. The README committed is the one the commit would otherwise
  have (HEAD's, or the working copy's when a `repo` commit takes your own
  edits) with only the stats section replaced; your own uncommitted edits
  stay in the working copy, which after the last commit has that commit's
  table. So in a lib commit, a day committed later in the same plan (and
  any day with uncommitted edits) shows `–`: that pairing was never
  benchmarked; it fills in with the day's own commit. `measure` still
  takes the working copy's README when only its table changed. It is a
  ticked file in the dialog (`· stats table`), `-exclude README.md` leaves
  it out of every commit. A README HEAD does not have is never created. A
  token in it that equals an answer is not warned about (the table is
  times, stars and puzzle links); your input found verbatim still
  refuses.
- **Re-bench stale parts first:** when the plan commits shared code and
  other days' benchmarks went stale only through it (`aoc bench -stale`,
  leaving out days with uncommitted code of their own), the plan says so
  and the dialog offers `[re-bench N stale parts first]`, so the lib
  commit's table has their times.
- **A repo without commits:** whatever the type, `repo: initial skeleton`
  goes first, by itself, with the repo-level files and the shared code
  (`lib` keeps its shared code); the day's commit follows.
- **Order:** `lib` first, then the part. Committing part 2 of a day whose
  parts were never committed makes one commit for the day,
  `solution(d03): <title>`, with all the day's files (they cannot be split
  by part) and each part's trailers under its prefix ([below](#trailers)):
  only an accepted part's, so part 2 not accepted yet means no `P2-`
  trailers (and the `not_accepted` warning). Part 1 asked is part 1 alone.
- **Warnings** (one more confirmation, `-ack CODES`): `not_accepted`,
  `code_changed` (no run of this code printed the accepted answer),
  `no_benchmark` (Runtime falls back to the fastest run), `nondeterministic`
  (this code gave different answers), `already_committed` (a second
  `solution` commit for a part: `part 1 already has a solution commit
  (abc1234): this is probably a fix, perf, refactor, draw or measure`),
  `contains_answer` (below).
- **No benchmark of this code:** `no benchmark of part 1's code: run `aoc
  bench 3 -p 1` first for a real Runtime, or commit with the fastest run`.
  It names every part the commit carries a Runtime of without a benchmark
  (a day commit where neither has one: `parts 1 and 2's code`, `aoc bench
  3`). aoc never benchmarks by itself; the dialog's `[benchmark first] b`
  runs the normal benchmark of exactly those parts (both in one job),
  waits (nothing can be committed meanwhile) and refreshes the trailers.
- **Inputs and answers in a file:** every file to be committed is searched
  for your input and accepted answers (the day's, and each day a refactor
  touches); what is found names the file, the line and the kind, never the
  value. Your input found verbatim (32 characters and up; line endings and
  surrounding whitespace aside) is **refused, with no override**: `d03/input.txt:1
  contains your input for day 3`; that cannot be chance. An accepted
  answer, or a short input (under 32 characters), found as a whole token
  (not inside `51234` or `x1234`, and only from 4 characters on, so a `42`
  is never looked for) is the `contains_answer` **warning**: `d03/main_test.go:12
  contains your accepted answer to day 3 part 1`, acknowledged like the
  others, because a constant can equal an answer by chance.
- **Also refused:** a merge, rebase, cherry-pick or revert in progress,
  unresolved conflicts, and changes you staged that are not part of the
  commit (say which). aoc stages only its files and commits them with
  `git commit --only`; if git fails (a hook, a signature you declined),
  git's error is shown and the index is put back exactly as it was. Commits
  made before the one that failed stay.

**Catching up:** `aoc commit -all [-lib SUMMARY] [-exclude PATH,…]` commits
every accepted part that has no solution commit in git history, in day
order, one commit per day planned as `aoc commit DAY` would: both parts in
one `solution(d03)` when neither was committed, else the waiting part
alone. The trailers are the same (solve times, wrong answers, the Runtime
of a benchmark or run of the code being committed). In a repo without
commits the initial skeleton goes first; otherwise changed shared code
goes first in a `lib` commit (`-lib`, or leave it out). Each day's commit
takes only that day's files; repo-level files stay out (`-type repo`).
The stats README follows the per-commit rule: each commit carries the
table of its own tree.
Every commit is shown together, warnings name their day and part, and it
is confirmed once (warnings: once more). On the dashboard, the line above
the calendar has a `[commit N solved parts]` button while some wait (`+
skeleton` in a repo without commits): the same plan as a dialog, with the
files to untick and the lib summary when shared code changed, committed
with `aoc commit -all … -plan FP -yes`.

**Commit status**, read from git each time (nothing is stored): a part is
committed when the branch has its `solution(dDD:pN)` or `solution(dDD)`
commit, and *changed since* when `git status` lists a file of the day's
code: the files the runs' code hash covers (the day's and its solutions'
directories, the shared code, `aoc.toml`, `go.mod` and the other
repo-level files, without Markdown at any depth; other days' directories
never). That is HEAD's version, so a later `fix` or `perf` commit counts as
committed. `aoc status` has a `COMMIT` column (when the repo is a git
repository), a mark per solved or committed part: `✓` committed, `~`
committed and changed since, `–` not committed. The dashboard's day card
has a `commit` row (`not committed`, `✓ 3b9a1c2` when one commit has
both parts, else `p1 ✓ 3b9a1c2 · p2 –`; then `· changed since`), and the
year overview's table a column per part with the same marks.

#### Trailers

Git-standard `Key: value` lines in the message's last paragraph, so `git
interpret-trailers --parse` and `git log --format='%(trailers:key=Runtime,valueonly)'`
read them. Values are machine-readable, never prose, and a trailer is
there only when its data exists. Inputs, answers and puzzle text never are.

A commit about one part (`solution(d03:p1)`, fix, perf, measure) uses the
keys below as they are. A commit about the whole day (`solution(d03)`)
prefixes each part's own keys with the part, `P1-` then `P2-`:
`P1-Runtime`, `P1-Runtime-Method`, `P1-Runtime-Samples`, `P1-Runtime-Gate`,
`P1-Runtime-Executor`, `P1-Peak-Memory`, `P1-Solve-Time`,
`P1-Solve-Time-Mine`, `P1-Wrong-Answers`, the same with `P2-`, then
`Language`, `Solution` and `Runner` once, unprefixed:

```
solution(d03): <title>

P1-Runtime: 1.1ms
P1-Runtime-Method: benchmark-median
…
P2-Runtime: 5ms
…
Language: go
Runner: aoc 61984d0
```

| Trailer | Value | Types |
| --- | --- | --- |
| `Runtime` | Go duration, exact (`1.320412ms`): the newest benchmark median of exactly this code (bench code hash = the day's code hash; a nondeterministic one is skipped), else its fastest correct `speed` run on your input | solution, fix, perf, measure |
| `Runtime-Method` | `benchmark-median` \| `fastest-run`; `benchmark-median-solve` \| `fastest-run-solve` when Runtime is the solve call alone (`timing = "harness"`; a solve time wins over process times for the fastest run, and Runtime-Before only ever compares like with like) | with Runtime |
| `Runtime-Samples` | integer: the benchmark's measured runs | benchmark only |
| `Runtime-Gate` | `canonical` \| `non-canonical` | benchmark only |
| `Runtime-Executor` | `vm-dev` \| `native` \| `vm` (the run's executor) | fastest-run only |
| `Peak-Memory` | integer, bytes | with Runtime |
| `Runtime-Before` | Go duration: the part's newest Runtime in git history (same solution), from whichever commit comes first: `Runtime` on one scoped to the part (solution, fix, perf, measure), or `P1-`/`P2-Runtime` on a `solution(d03)` | perf |
| `Speedup` | decimal, Runtime-Before / Runtime, at most two decimals (`3.2`); only when both are benchmark medians (`Runtime-Method: benchmark-median*` on both sides): a dev run is one call in a warm VM, a benchmark a median under the gate, and their ratio says nothing. With a dev run on either side there is no Speedup and perf is not suggested; the plan says why ("bench first") | perf |
| `Solve-Time` | Go duration to the second, unlock to star (the real value, never `>24h`) | solution, measure |
| `Solve-Time-Mine` | Go duration to the second, your start to star | solution, measure |
| `Wrong-Answers` | integer, only when above 0 | solution, measure |
| `Language` | the solution's executor (`go`, `node`) | solution |
| `Solution` | the solution's name, only when not `main` | with Runtime, measure |
| `Runner` | `aoc <version>` (`aoc 61984d0`) | solution |

Read back with Go: `time.ParseDuration` for durations, `strconv.Atoi` for
integers.

## Dashboard

```sh
make release             # builds the dashboard into the binary (Node needed only here)
aoc daemon start         # http://127.0.0.1:8026/ (aoc daemon status prints it)
```

Keyboard first: `h`/`l` days, `g`+number jump, `G` the day that unlocks next, `p` part, `r` run, `t` samples,
`w` watch (re-run on save), `s` submit, `c` confirm sample, `C` commit the part, `b` benchmark (`B` measures the same code again), `j`/`k` runs, `i` input drawer, `v` next view (Mine, Team,
Settings), `X` skip an announced code creation, `?` help, `:` command bar (the same grammar as the CLI, no shell; its keys are under [Use](#use)).
The day view's inputs card has one row for your input (its answers) and
one per sample (each part's expected answer and last result).
`[confirm]` (or `c`) confirms a suggestion as scraped; `[+ add a sample]`
adds a confirmed one. A row (or `i`, for your input) opens the input
drawer on the right: a picker over every stored entry (your input,
hand-placed ones, samples), label and owner (`label` and `owner` in
`answers.toml`, edited inline), the file's path (click copies it),
`[copy]` for the whole input, its shape (lines × line length, bytes,
final newline), the characters used with counts, and the first 50 lines
(long lines cut with `…`, the column under the pointer shown; `[more]`
loads the next 50). "more" has facts about the text only: the grid size
and where rare characters are, blank-line sections, numbers, and parsing
traps (tabs, CRLF, trailing spaces, non-ASCII, no final newline, uneven
lines). Esc closes it. Inputs only go to this dashboard. For a sample the
drawer also has `[edit]`, an editor for the sample's text (exact newlines;
stored with one final newline, as a story block is) and each part's
expected answer (empty: none for that part). Enter in an answer box, or
ctrl+enter in the text, saves (the answers are then confirmed: they gate
your runs), esc cancels, and the dashboard's keys stay quiet while you
type. The ID is the text's hash, so new text is saved as a new sample (its
label and owner carried over, `edited_from` the old ID) and the old one
goes out as edited (`replaced_by`); text equal to another sample is
refused, text equal to one that is out (the text before an edit) brings
that one back. An edited sample keeps its story badge where the original
was. A suggested part has `[decline]` (row, drawer and story badge): not a
sample, so it is no longer run and never suggested again, whichever part a
later fetch suggests it for; when the other part is a confirmed sample,
only this part goes. `[drop]` removes one part's answer and `[delete]` the
whole sample; both ask first, and both are remembered the same way. Under
the samples, `N declined [show]` lists everything that is out (declined,
deleted, edited, withdrawn by a newer parser, or emptied by an older
version's drop) with `[restore]` each. Nothing is removed from disk (`aoc samples decline|delete|restore`;
`answers.toml` in `aoc formats`). Past runs of a sample follow its
corrected answer: their verdict is judged again against it (the run log
itself is not edited); the runs of a sample that went out stay, labelled
`sample <id> (declined)` and the like.

Saving settings restarts the daemon in place; the cookie is handed over, so
the agent does not ask again. Commands run one at a time: the status
line shows what is running, another command is refused at once, and `x` or
`ctrl-c` cancels it (killing the solution). A run that was cancelled is
recorded with verdict `cancelled` and why: `cancel button` (`x`),
`client gone` (the terminal or tab that asked for it went away, as ctrl-c
of a forwarded `aoc run` does), `watcher` (a newer save, a command that runs
the code, or the watcher stopping), `shutdown` (the daemon stopping). The run
list and `aoc runs` show it quietly, its output stays viewable, and it never
counts: no best time, determinism check, README, commit Runtime, benchmark,
watch baseline or sample result takes it. A benchmark job is the
exception: a command that runs code waits for it, and goes before the next. The dashboard listens on loopback only,
refuses foreign Host headers and origins, and requires the per-session token
embedded in the page it serves.

If the dashboard crashes it says so ("The dashboard crashed", or "The day view crashed" for one section, with `[copy]`) instead of going blank, and every dashboard error lands in the daemon's log as `dashboard error` (`journalctl --user -u aoc-daemon`; at most 5 a minute).

From 10 minutes before each day's unlock, a strip at the top of every view
(any tab, any year) counts down: `Day 2 unlocks in 9:41 · [go to day 2]`.
Only a click or `G` goes there; the dashboard never moves by itself. On
that locked day the strip hides its line (the big countdown is there);
after unlock it reads `Day 2 is out` until you have been on the day. When
something would get in the way ([Getting ready for an unlock](#getting-ready-for-an-unlock)),
the strip turns amber and lists it with its fix: `[unlock]`, `[warm VM]`,
`[create d02/]` (as `n`, which then works on that locked day too),
`[watch day 2 instead]` (the watcher moves to the day's part 1, same
solution), the command for the rest; each line goes as soon as it is
fixed, and all of them once the story is in. If the dashboard loses the
daemon, it says so (`start: aoc daemon start`). On the locked day, the
ready check keeps the cookie, runs and notification lines itself.

With "Notify before unlock" on (Settings, or `aoc setup -notify-unlock yes`;
off by default), the dashboard sends one desktop notification 10 minutes
before each unlock (`Day 2 unlocks in 10 min`), once per day however many
tabs are open; while the browser does not allow notifications, the strip
says so.

A locked day's `-- at unlock --` list is a checklist of what happens and
when: the day's code (with code before unlock), the story and input
fetches, the sample suggestions and the notification. Each line turns
`[done]` (or `[failed]`, with the reason) as it happens, and the list stays
up after unlock until the story is in. After that, the day's card says
where the code is and when the data came in: `code d02/ · created 05:55`
(`created 06:03 by hand` when `aoc new` or `n` made it; the full path on
hover) and `fetched story 06:00:01 · input 06:00:06`.

A solution repo needs only `aoc.toml` (or a `Makefile`); see `examples/` and
`aoc formats`. Set `repo = "~/path"` in the profile, pass `-repo`, or run from
inside the repo.

Requests to adventofcode.com go only through the gateway: at most one every
5 seconds across all `aoc` processes, cached permanently, nothing before
unlock, leaderboards at most every 15 minutes. A failed automatic fetch is
retried with backoff (1 minute, doubling, up to 30). If adventofcode.com
rejects the session cookie (it expired), automatic fetching stops for every
day until `aoc cookie set`; `aoc status` and the dashboard say so.

### Public mode: screenshots

Public mode (Settings, or `public on` / `public off` in the command bar)
shows the dashboard with fakes in place of private data, so it can be shown:
your answers (also in the story's "Your puzzle answer was"), your input and
everything drawn from it, what runs printed and wrote, run and benchmark
times, solve times, people's names, and paths (a year's repo is
`~/aoc/2026`). A fake keeps the shape (digits stay digits, letters keep
their case, the length and punctuation stay), and the same value always
gets the same fake, so equal answers stay equal; times are scaled by one
factor per kind, picked per page load, so totals and medians agree. Drawings
that cannot be faked (pixels, heat maps, charts, images and pages a run
wrote) are covered, with the reason; text frames show faked, in colour.

The puzzle's story is copyrighted, so it is faked too, in its own layout:
headings, paragraphs, lists, emphasis, links and example blocks stay where
they are, and every word becomes a filler word of about its length
(punctuation and sentence breaks stay; the title keeps its day number, and
`--- Part Two ---` stays). Example blocks and inline code get the same
shape-keeping fakes as your input, and numbers get the same fake as
everywhere else, so each sample is still found in the story: its input is
its block's fake, its expected answer the underlined answer's fake, its
badge, runs, output and `samples n/m` agree, and a passing sample still
passes.

It is this browser's view only: the server, the recorded data and the CLI do
not change, and the footer says `public` while it is on. Whatever would send
a shown value back is off meanwhile, and says so: submitting, committing,
adding, confirming, declining, editing, dropping, deleting or restoring a sample (the buttons, `c`, and
`samples …` in the command bar), naming an input, saving settings, a
benchmark for chosen members. `story` and `samples` in the command bar,
which would print the story or a sample as written, are refused as well.

## Team

A team shares one git **stats repo**: `team.toml` (members, AoC ids, code
repos, leaderboard id, year settings), `leaderboard/<year>.json` snapshots and,
later, `bench/` results. Members only read it, with their own git credentials:

```toml
# ~/.config/aoc/profile.toml
[team]
repo = "git@github.com:<org>/<stats-repo>.git"
# branch = "main"   # default: the remote's default branch
# sync = "10m"      # how often the daemon syncs; "off" for on demand
# poll = true       # maintainers: the daemon snapshots the leaderboard
```

```sh
aoc team sync            # fetch the stats repo (git, no prompts)
aoc team status          # what is held locally, no network
```

The daemon syncs in the background; the dashboard shows it under `[Team]` (`v`
switches views, `r` syncs). Missing data is shown as missing: no snapshot yet,
a member without an AoC id, a member not on the leaderboard. Without access the
view says so and keeps the last synced data; the Mine view never depends on it.

Maintainers run the leaderboard poller: with `poll = true`, their daemon
fetches the private leaderboard through the gateway (every 15 minutes in
December, daily otherwise) and commits and pushes the snapshot only when it
changed. Its commits are deliberately unsigned and touch only the snapshot
file. `aoc team poll` does one poll now.

### Team benchmarks (maintainers, on the benchmark machine)

```sh
aoc bench run [-member a,b] [-day 1,2] [-force]   # queue a job (the daemon works it)
aoc bench jobs                                    # queued, running, done
```

With `[bench] schedule = true` the daemon also queues jobs by itself: for
members' new commits (polled every 30 minutes) and a full job daily; the
dashboard's Team view queues and follows jobs too.

Every member's code (`repo` in `team.toml`) runs in VMs only, against every
input on this machine with a proven answer: a qualifying run, then 10
measured runs in randomized order, each in its own fresh run VM after 2
warmup calls in that VM; every call gets a fresh copy of the build (nothing a
run writes survives into the next). Entries whose cache key (commit, VM
image, input, part, VM profile, measurement version, benchmark protocol)
already has a result are skipped. Results from before protocol 2 (when every
warmup booted its own VM) are measured again by the next job and shown as an
older method (°) until then. Results, with the raw samples, go to
`bench/<machine>/<year>/<member>/dDD.json` in the stats repo; they never
contain inputs, answers or solution output. Scheduled jobs wait while the
benchmark gate (`aoc vm status`) fails; manual ones run and are marked
non-canonical.

Old years you solved elsewhere come in with `aoc import DAY -page PROBLEM.html
-input input.txt -p1 A -p2 B` (nothing is fetched). An answer already
recorded as accepted is never overwritten silently: if the record is wrong,
`aoc import DAY -p2 B -replace` corrects it after asking (the old value stays
in `answers.jsonl` and in the new record's source). Runs keep the verdict
they got when they ran.

## Develop

```sh
make build   # bin/aoc
make test    # go test -race; never contacts adventofcode.com
make check   # gofmt + vet + test + dashboard tsc/vitest + fresh-clone (+ the VM tests when images are built)
make dist    # release archives + SHA256SUMS + install.sh (RELEASING.md)
make fresh-clone  # build, vet and test (and tsc the dashboard) from only the tracked files, as a clone would
```

Requires Go 1.27; Node 24 for the dashboard (`make web`, `make web-test`, and `make check`, which fails without it; it installs `web/node_modules` from the lockfile when missing or stale). Rehearse an unlock against the fake server with scratch dirs:

```sh
bin/aoc dev fake-server -now 2026-12-01T04:59:50Z      # prints the env to use
AOC_BASE_URL=http://127.0.0.1:8099 AOC_FAKE_NOW=... \
AOC_DATA_DIR=/tmp/aoc-dev AOC_CONFIG_DIR=/tmp/aoc-dev-cfg bin/aoc serve
```

`AOC_BASE_URL` puts the gateway in test mode: it then talks only to loopback
hosts, never to adventofcode.com, and never reads the real session cookie.

Tests use invented puzzles only. To check the page parser and the answer
classifier against real pages, copy your own response cache into the
gitignored `testdata/real/` (or set `AOC_REAL_PAGES` to a data dir's `http/`)
and run `go test ./internal/puzzle ./internal/submit -run Real -v`. The tests
skip without it; never commit real pages.

| Package | Role |
| --- | --- |
| `internal/gateway` | the only path to adventofcode.com; raw response cache, throttle, unlock check |
| `internal/unlock` | fetches story and input after unlock, part 2 story after part 1 is accepted |
| `internal/inputs` | content-addressed inputs and samples with `answers.toml` (history in `answers.jsonl`) |
| `internal/puzzle` | story, samples and shown answers derived from raw pages |
| `internal/store` | atomic writes, append-only JSON Lines, flock |
| `internal/formats` | registry that generates `FORMATS.md` |
| `internal/tui` | the terminal UI `aoc setup` uses: raw mode, keys, styles, select/input/list widgets (standard library + x/sys) |
| `internal/scaffold` | `aoc setup` / `aoc new`: Go and Node templates, allow-list `.gitignore` |
| `internal/solvetime` | solve times: the day's recorded start (first action after unlock wins; the daemon's watch for a day's first edit), official and own times per star, `h:mm:ss` / `>24h` |
| `internal/daycode` | the day's code before unlock: the game-day window, the 30 s announcement and skip, the per-day record |
| `internal/readiness` | the pre-unlock check: its 10-minute window, what is in the way and each fix, `aoc status`'s line |
| `internal/update` | self-update: daily check, signed SHA256SUMS, quiet windows, atomic swap and rollback |
| `internal/vm`, `internal/agent`, `cmd/aoc-agent` | VM executor: image pipeline, QEMU sessions, allowlisting proxy, benchmark gate; the guest agent (PID 1) and its protocol |
| `internal/version` | version stamped by `make build`/`make dist`; `aoc version` |
| `scripts/install.sh` | release installer: checksum-verified download, then `aoc setup` |
| `internal/realpages` | opt-in real-page regression tests (reads your own cache; never committed) |
| `internal/fakeaoc` | fake AoC server (invented puzzles) for tests and `aoc dev fake-server` |
| `internal/contract` | `aoc.toml` / Makefile contract, layering |
| `internal/executor` | native executor (VM executor later) |
| `internal/runner` | `aoc run`: build, sample gate, verdicts, repo lint |
| `internal/watch` | re-run on save: inotify or polling, debounce, cancelling stale runs, idle stop |
| `internal/repofiles` | which files are code (what a VM gets) and the per-day code hash runs record |
| `internal/runs` | the run log, verdicts, and the determinism check (the same code's different answers, from runs and benchmarks) |
| `internal/commit` | `aoc commit`: the plan (types, order, files), messages and trailers, the refusal scan, git status/log/commit |
| `internal/submit` | `aoc submit`: preview, cooldown, known-wrong refusal, warnings and hints |
| `internal/server` | the daemon (`aoc daemon`, `aoc serve`): cookie keeper, scheduler, control socket, dashboard API, security checks, command bar, SSE |
| `web/` | React + TypeScript + Vite dashboard, embedded with `go:embed` |
| `internal/cli` | the command grammar, shared with the dashboard's command bar |

## License

MIT, see [LICENSE](LICENSE). A built binary embeds a few third-party components (two Go modules, React, and the Source Code Pro font under the SIL Open Font License); their notices are in [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md), which release archives include.

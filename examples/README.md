# Example solution repos

Four minimal repos showing both contract forms for both first executors. They
solve the fake server's *invented* puzzle (part 1: sum the numbers; part 2:
sum times the day number), so they double as the milestone 2 acceptance
fixtures. Real solutions never live in this repo.

| Repo | Form | Executor |
| --- | --- | --- |
| `go-toml` | `aoc.toml` | go |
| `go-make` | `Makefile` | go |
| `node-toml` | `aoc.toml` | node (TypeScript, run with Node's built-in type stripping) |
| `node-make` | `Makefile` | node |

Each prints the answer on stdout and its own timing on stderr as
`{"aoc_timing_ns": N}`.

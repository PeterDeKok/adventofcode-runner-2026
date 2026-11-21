# aoc runner

One Go binary, `aoc`, that fetches Advent of Code puzzle data, runs your
solutions and benchmarks a team. The design lives outside this repo (see the
hand-off doc); this README covers using and developing the tool.

**Puzzle text, inputs and answers never enter this repository.** They live in
`~/.local/share/aoc/` (see the generated `FORMATS.md` there). Test fixtures are
invented data.

## Develop

```sh
make build   # bin/aoc
make test    # go test -race; never contacts adventofcode.com
make vet
```

Requires Go 1.27.

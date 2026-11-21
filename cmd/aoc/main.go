// Command aoc runs Advent of Code solutions and keeps puzzle data local.
package main

import (
	"context"
	"os"

	"github.com/PeterDeKok/adventofcode-2026/internal/cli"
)

func main() {
	st, _ := os.Stdin.Stat()
	interactive := st != nil && st.Mode()&os.ModeCharDevice != 0
	os.Exit(cli.Run(context.Background(), cli.Env{
		Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr,
		Getenv: os.Getenv, Interactive: interactive,
	}, os.Args[1:]))
}

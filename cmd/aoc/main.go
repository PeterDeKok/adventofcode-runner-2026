// Command aoc runs Advent of Code solutions and keeps puzzle data local.
package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/cli"
	_ "github.com/PeterDeKok/adventofcode-runner-2026/internal/server" // registers `aoc serve`
)

func main() {
	st, _ := os.Stdin.Stat()
	interactive := st != nil && st.Mode()&os.ModeCharDevice != 0
	env := cli.Env{
		Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr,
		Getenv: os.Getenv, Interactive: interactive,
	}
	if interactive {
		in := bufio.NewReader(os.Stdin)
		env.Confirm = func(prompt string) (bool, error) {
			fmt.Fprintf(os.Stderr, "%s [y/N] ", prompt)
			line, err := in.ReadString('\n')
			if err != nil && line == "" {
				return false, err
			}
			a := strings.ToLower(strings.TrimSpace(line))
			return a == "y" || a == "yes", nil
		}
	}
	os.Exit(cli.Run(context.Background(), env, os.Args[1:]))
}

// Command aoc runs Advent of Code solutions and keeps puzzle data local.
package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/cli"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/guest"
	_ "github.com/PeterDeKok/adventofcode-runner-2026/internal/server" // registers `aoc serve`
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/tui"
)

func main() {
	if guest.IsInit() { // this binary is an image's /aoc/agent
		guest.Main()
	}
	st, _ := os.Stdin.Stat()
	interactive := st != nil && st.Mode()&os.ModeCharDevice != 0
	env := cli.Env{
		Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr,
		Getenv: os.Getenv, Interactive: interactive,
	}
	if tui.Usable(os.Stdin, os.Stdout, os.Getenv) {
		env.TUI = func() (tui.Terminal, func(), error) {
			t, err := tui.Open(os.Stdin, os.Stdout)
			if err != nil {
				return nil, nil, err
			}
			return t, t.Close, nil
		}
	}
	if interactive {
		// One reader for every prompt, so no typed-ahead input is lost.
		in := bufio.NewReader(os.Stdin)
		env.Stdin = in
		env.Ask = func(prompt string, secret bool) (string, error) {
			fmt.Fprint(os.Stderr, prompt)
			if secret {
				if restore, err := noEcho(int(os.Stdin.Fd())); err == nil {
					defer func() { restore(); fmt.Fprintln(os.Stderr) }()
				}
			}
			line, err := in.ReadString('\n')
			if err != nil && line == "" {
				return "", err
			}
			return strings.TrimSpace(line), nil
		}
		env.Confirm = func(prompt string) (bool, error) {
			a, err := env.Ask(prompt+" [y/N] ", false)
			if err != nil {
				return false, err
			}
			a = strings.ToLower(a)
			return a == "y" || a == "yes", nil
		}
	}
	os.Exit(cli.Run(context.Background(), env, os.Args[1:]))
}

// noEcho turns off terminal echo (for the session cookie) and returns a
// function that restores it.
func noEcho(fd int) (func(), error) {
	old, err := unix.IoctlGetTermios(fd, ioctlGetTermios)
	if err != nil {
		return nil, err
	}
	t := *old
	t.Lflag &^= unix.ECHO
	t.Lflag |= unix.ICANON | unix.ISIG
	if err := unix.IoctlSetTermios(fd, ioctlSetTermios, &t); err != nil {
		return nil, err
	}
	return func() { unix.IoctlSetTermios(fd, ioctlSetTermios, old) }, nil
}

package cli

import (
	"errors"
	"flag"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"io"
	"sort"
	"strconv"
	"strings"
)

// Split breaks a command line into arguments: whitespace separated, with
// single and double quotes and backslash escapes. There is no shell: no
// variables, globbing, pipes or command substitution.
func Split(line string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inArg, quote, escape := false, rune(0), false
	for _, r := range line {
		switch {
		case escape:
			cur.WriteRune(r)
			escape = false
		case r == '\\' && quote != '\'':
			escape, inArg = true, true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, inArg = r, true
		case r == ' ' || r == '\t' || r == '\n':
			if inArg {
				args = append(args, cur.String())
				cur.Reset()
				inArg = false
			}
		default:
			cur.WriteRune(r)
			inArg = true
		}
	}
	if quote != 0 || escape {
		return nil, errors.New("unterminated quote or escape")
	}
	if inArg {
		args = append(args, cur.String())
	}
	return args, nil
}

// Completion is one suggestion for the command bar.
type Completion struct {
	Text string `json:"text"` // the full line after accepting it
	Help string `json:"help"`
	// Complete: the line runs as it is (a command that takes flags, a bool
	// flag, a flag's value), so the bar's enter may run it; not a command
	// group or a flag that still wants its value.
	Complete bool `json:"complete,omitempty"`
}

// CompleteCtx is what the asker knows beyond the line: the dashboard's
// day in view (0: none).
type CompleteCtx struct{ Day int }

// Complete suggests continuations of a partial command line from the
// command tree and each command's flags. After a word and a space it
// suggests what comes next (a subcommand, the day in view for commands
// that take a DAY, the values of the flag just typed); flags only once a
// "-" is typed, never all of them at once.
func Complete(line string, cc CompleteCtx) []Completion {
	args, err := Split(line)
	if err != nil {
		return nil
	}
	trailingSpace := strings.HasSuffix(line, " ") || line == ""
	word := ""
	if !trailingSpace && len(args) > 0 {
		word, args = args[len(args)-1], args[:len(args)-1]
	}
	prefix := strings.Join(args, " ")
	if prefix != "" {
		prefix += " "
	}

	// The command path, then what follows it.
	cmds := commands
	var cur *Command
	n := 0
	for _, a := range args {
		var next *Command
		for _, c := range cmds {
			if c.Name == a {
				next = c
			}
		}
		if next == nil {
			break
		}
		cur, cmds, n = next, next.Sub, n+1
	}
	rest := args[n:]
	var out []Completion
	add := func(text, help string, complete bool) {
		out = append(out, Completion{Text: prefix + text, Help: help, Complete: complete})
	}

	// Commands for the first word; subcommands right after a command that
	// has them. After a word that is no command: nothing.
	if (cur == nil && len(args) == 0) || (cur != nil && len(cur.Sub) > 0 && len(rest) == 0) {
		for _, c := range cmds {
			if !c.Hidden && strings.HasPrefix(c.Name, word) {
				add(c.Name+" ", c.Summary, c.Flags != nil)
			}
		}
	}
	if cur == nil || cur.Flags == nil {
		return sorted(out)
	}
	fs := flag.NewFlagSet(cur.Name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Int("year", 0, "event year")
	cur.Flags(fs, &Ctx{})
	isBool := func(name string) bool {
		f := fs.Lookup(name)
		if f == nil {
			return false
		}
		b, ok := f.Value.(interface{ IsBoolFlag() bool })
		return ok && b.IsBoolFlag()
	}
	// Flags given so far (an alias counts: -p and -part are one flag), the
	// value-taking flag just typed, and the positional arguments.
	used := map[string]bool{}
	pending, positional := "", 0
	for _, a := range rest {
		if pending != "" {
			pending = ""
			continue
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			name := strings.TrimLeft(a, "-")
			name, _, hasValue := strings.Cut(name, "=")
			used[name] = true
			if f := fs.Lookup(name); f != nil {
				used[strings.TrimPrefix(f.Usage, "short for -")] = true
			}
			if !hasValue && fs.Lookup(name) != nil && !isBool(name) {
				pending = name
			}
			continue
		}
		positional++
	}

	switch {
	case pending != "":
		// The value of the flag just typed, where its values are known.
		var vals []string
		switch pending {
		case "p", "part":
			vals = []string{"1", "2"}
		case "mode":
			vals = contract.Modes
		case "day":
			if cc.Day > 0 {
				vals = []string{strconv.Itoa(cc.Day)}
			}
		}
		for _, v := range vals {
			if strings.HasPrefix(v, word) {
				add(v+" ", "", true)
			}
		}
	case strings.HasPrefix(word, "-"):
		fs.VisitAll(func(f *flag.Flag) {
			name := "-" + f.Name
			if !strings.HasPrefix(name, word) || used[f.Name] || used[strings.TrimPrefix(f.Usage, "short for -")] {
				return
			}
			if (f.Name == "day" || f.Name == "d") && positional > 0 {
				return // the day is given already
			}
			add(name+" ", f.Usage, isBool(f.Name))
		})
	case positional == 0 && takesDay(cur) && cc.Day > 0 && strings.HasPrefix(strconv.Itoa(cc.Day), word) && !used["day"]:
		add(strconv.Itoa(cc.Day)+" ", "the day in view", true)
	}
	return sorted(out)
}

// takesDay reports whether a command takes a DAY argument (its usage
// names one).
func takesDay(c *Command) bool {
	for _, f := range strings.Fields(c.Usage) {
		if strings.Trim(f, "[]|") == "DAY" {
			return true
		}
	}
	return false
}

func sorted(out []Completion) []Completion {
	sort.SliceStable(out, func(i, j int) bool { return out[i].Text < out[j].Text })
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

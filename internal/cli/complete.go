package cli

import (
	"errors"
	"flag"
	"io"
	"sort"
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
}

// Complete suggests continuations of a partial command line from the
// command tree and each command's flags.
func Complete(line string) []Completion {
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

	cmds := commands
	var cur *Command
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
		cur, cmds = next, next.Sub
	}
	var out []Completion
	if cur == nil || (len(cur.Sub) > 0 && len(args) > 0 && args[len(args)-1] == cur.Name) {
		for _, c := range cmds {
			if !c.Hidden && strings.HasPrefix(c.Name, word) {
				out = append(out, Completion{Text: prefix + c.Name + " ", Help: c.Summary})
			}
		}
	}
	if cur != nil && cur.Flags != nil && (strings.HasPrefix(word, "-") || trailingSpace) {
		fs := flag.NewFlagSet(cur.Name, flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		fs.Int("year", 0, "event year")
		cur.Flags(fs, &Ctx{})
		fs.VisitAll(func(f *flag.Flag) {
			name := "-" + f.Name
			if strings.HasPrefix(name, word) && !contains(args, name) {
				out = append(out, Completion{Text: prefix + name + " ", Help: f.Usage})
			}
		})
	}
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

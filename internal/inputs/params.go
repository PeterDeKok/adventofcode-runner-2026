package inputs

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// Sample params are the constants a puzzle's example uses in place of the
// real puzzle's ("after 6 steps", "the example grid is 11 wide"): named
// string values per sample part (Answer.Params), passed to that part's run
// as AOC_PARAM_<NAME> (executor.InputEnv). Real inputs never have any: the
// solution's default is the real puzzle's value.

// Limits on a part's params.
const (
	MaxParams        = 16  // per part
	MaxParamName     = 32  // characters
	MaxParamValueLen = 256 // bytes
)

var paramNameRe = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// CheckParamName says why name cannot be a param name, or nil.
func CheckParamName(name string) error {
	if len(name) > MaxParamName {
		return fmt.Errorf("param name %q is longer than %d characters", name, MaxParamName)
	}
	if !paramNameRe.MatchString(name) {
		return fmt.Errorf("param name %q: use a lowercase letter, then lowercase letters, digits or _", name)
	}
	return nil
}

// CheckParamValue says why v cannot be a param value, or nil.
func CheckParamValue(name, v string) error {
	if len(v) > MaxParamValueLen {
		return fmt.Errorf("param %s: the value is longer than %d bytes", name, MaxParamValueLen)
	}
	if strings.ContainsAny(v, "\r\n\x00") {
		return fmt.Errorf("param %s: the value must be one line", name)
	}
	return nil
}

// ValidateParams checks one part's params against the rules above.
func ValidateParams(p map[string]string) error {
	if len(p) > MaxParams {
		return fmt.Errorf("%d params; at most %d per part", len(p), MaxParams)
	}
	for _, k := range slices.Sorted(maps.Keys(p)) {
		if err := CheckParamName(k); err != nil {
			return err
		}
		if err := CheckParamValue(k, p[k]); err != nil {
			return err
		}
	}
	return nil
}

// cloneParams copies params; empty is nil (omitted from the file).
func cloneParams(p map[string]string) map[string]string {
	if len(p) == 0 {
		return nil
	}
	return maps.Clone(p)
}

// SameParams reports whether two parts' params are the same (nil and empty
// are).
func SameParams(a, b map[string]string) bool {
	return maps.Equal(a, b)
}

// ParamsText is params as shown next to a sample: "size=11,7 steps=6",
// sorted by name ("" for none). Params are puzzle constants, not answers
// or input, so they are safe to print.
func ParamsText(p map[string]string) string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(p)) {
		out = append(out, k+"="+p[k])
	}
	return strings.Join(out, " ")
}

// checkParams is the rule every write keeps: params only on samples, and
// within the limits, wherever they are (a part, a part that is out).
func (a *Answers) checkParams() error {
	for p := 1; p <= 2; p++ {
		for _, x := range []*Answer{a.Part(p), declinedAnswer(a.DeclinedPart(p))} {
			if x == nil || len(x.Params) == 0 {
				continue
			}
			if a.Kind != KindSample {
				return errors.New("params are for samples only: a real input runs with the solution's own values")
			}
			if err := ValidateParams(x.Params); err != nil {
				return fmt.Errorf("part %d: %w", p, err)
			}
		}
	}
	return nil
}

// paramsKey is every part's params (in play or out) and the kind as one
// string, to see whether a change touched them.
func (a *Answers) paramsKey() string {
	var b strings.Builder
	b.WriteString(a.Kind)
	for p := 1; p <= 2; p++ {
		for _, x := range []*Answer{a.Part(p), declinedAnswer(a.DeclinedPart(p))} {
			if x != nil && len(x.Params) > 0 {
				fmt.Fprintf(&b, ";%d:%q", p, x.Params) // fmt sorts map keys
			}
		}
	}
	return b.String()
}

func declinedAnswer(d *DeclinedPart) *Answer {
	if d == nil {
		return nil
	}
	return d.Answer
}

// SetParams replaces a sample part's params (nil or empty clears them).
// The part must have an answer: params belong to the statement that gives
// it. The sample's ID does not change; the history gets a snapshot.
func (s Store) SetParams(e Entry, part int, params map[string]string) error {
	if part != 1 && part != 2 {
		return errors.New("part must be 1 or 2")
	}
	if err := ValidateParams(params); err != nil {
		return err
	}
	return s.Update(e, func(a *Answers, _ bool) error {
		if a.Kind != KindSample {
			return errors.New("params are for samples only: a real input runs with the solution's own values")
		}
		cur := a.Part(part)
		if cur == nil {
			return fmt.Errorf("sample %s has no part %d answer to give params to", e.Short(), part)
		}
		x := *cur
		x.Params = cloneParams(params)
		a.SetPart(part, &x)
		return nil
	})
}

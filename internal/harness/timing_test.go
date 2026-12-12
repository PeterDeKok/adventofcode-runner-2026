package harness

import (
	"strings"
	"testing"
)

// The harness times the solve call alone: the input is read and converted
// to a string before t0, the answer printed after t1. The day template's
// main has the same timing points (scaffold: TestTemplateMainTimesSolveOnly).
func TestHarnessTimingPoints(t *testing.T) {
	src := string(harnessSource("0123456789ab"))
	p := IdentPrefix + "0123456789ab_"
	order := []string{
		p + "os.ReadFile(",
		p + "input := string(" + p + "raw)",
		p + "t0 := " + p + "time.Now()",
		"solve(" + p + "part, " + p + "input)",
		p + "time.Since(" + p + "t0)",
		p + "fmt.Println(" + p + "answer)",
	}
	at := 0
	for _, s := range order {
		i := strings.Index(src[at:], s)
		if i < 0 {
			t.Fatalf("harness: %q missing or out of order:\n%s", s, src)
		}
		at += i + len(s)
	}
}

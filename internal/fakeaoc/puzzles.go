package fakeaoc

import (
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
)

// Invented returns an invented puzzle for day d. Part 1 sums the numbers in the
// input; part 2 sums them multiplied by the day number. The page structure
// (articles, sample in <pre><code>, answer in <code><em>) mirrors what the
// sample extractor expects; the words are invented.
func Invented(d int) Puzzle {
	sample := "3\n1\n4\n1\n5\n"
	return Puzzle{
		Title: fmt.Sprintf("Invented Puzzle %d", d),
		Part1HTML: fmt.Sprintf(`<p>The elves of test day %d keep a list of numbers.</p>
<p>For example, suppose the list is:</p>
<pre><code>%s</code></pre>
<p>Adding these together gives <code><em>%d</em></code>.</p>
<p>What is the sum of all numbers in your list?</p>`, d, sample, 14),
		Part2HTML: fmt.Sprintf(`<p>Now multiply each number by %d before adding.</p>
<p>In the example above, that gives <code><em>%d</em></code>.</p>
<p>What is the new sum?</p>`, d, 14*d),
		Input: func(session string) string {
			h := fnv.New64a()
			fmt.Fprintf(h, "%s/%d", session, d)
			x := h.Sum64()
			var b strings.Builder
			for i := 0; i < 20; i++ {
				x = x*6364136223846793005 + 1442695040888963407
				fmt.Fprintf(&b, "%d\n", (x>>33)%1000)
			}
			return b.String()
		},
		Answer: func(input string, part int) string {
			sum := 0
			for _, f := range strings.Fields(input) {
				n, _ := strconv.Atoi(f)
				sum += n
			}
			if part == 2 {
				sum *= d
			}
			return strconv.Itoa(sum)
		},
	}
}

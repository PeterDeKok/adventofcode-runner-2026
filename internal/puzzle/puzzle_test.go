package puzzle

import (
	"strings"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/fakeaoc"
)

// Fixtures are invented pages in AoC's structure.
const page1 = `<main><article class="day-desc"><h2>--- Day 2: Rope &amp; Knots ---</h2>
<p>Some text with a <code>12</code> inline.</p>
<pre><code>not the sample</code></pre>
<p>For example:</p>
<pre><code>a &lt;b&gt;
<em>c</em>
</code></pre>
<p>Here <code><em>7</em></code> is not the answer, but <code><em>42</em></code> is.</p>
</article></main>`

const page2 = page1 + `<p>Your puzzle answer was <code>1234</code>.</p>
<article class="day-desc"><h2 id="part2">--- Part Two ---</h2>
<p>Now the result is <em><code>99</code></em>.</p></article>
<p>Your puzzle answer was <code>5678</code>.</p>`

func TestParseAndSamples(t *testing.T) {
	p := Parse([]byte(page1))
	if p.Title != "Rope & Knots" || p.Parts() != 1 || len(p.Answers) != 0 {
		t.Fatalf("%+v", p)
	}
	s := p.Samples()
	if len(s) != 1 || s[0].Input != "a <b>\nc\n" || s[0].Answer != "42" {
		t.Fatalf("%+v", s)
	}
	p = Parse([]byte(page2))
	if p.Parts() != 2 || strings.Join(p.Answers, ",") != "1234,5678" {
		t.Fatalf("%+v", p)
	}
	s = p.Samples()
	if len(s) != 2 || s[1].Input != s[0].Input || s[1].Answer != "99" {
		t.Fatalf("%+v", s)
	}
	if !strings.Contains(p.StoryText(), "--- Part Two ---") {
		t.Fatal(p.StoryText())
	}
}

func TestFakePuzzleParses(t *testing.T) {
	fp := fakeaoc.Invented(5)
	raw := `<article class="day-desc"><h2>--- Day 5: ` + fp.Title + ` ---</h2>` + fp.Part1HTML + `</article>`
	s := Parse([]byte(raw)).Samples()
	if len(s) != 1 || s[0].Answer != fp.Answer(s[0].Input, 1) {
		t.Fatalf("%+v", s)
	}
}

func TestSanitizeHTML(t *testing.T) {
	in := `<h2 id="x">T</h2><p onclick="evil()">a <a href="/2026/day/1/input" target="_top">input</a> <a href="javascript:alert(1)">x</a>
<span title="hover &amp; text" style="x">s</span><script>alert(1)</script><img src=x onerror=alert(1)><!-- c --><iframe></iframe></p>`
	got := SanitizeHTML(in, "https://adventofcode.com")
	want := `<h2>T</h2><p>a <a href="https://adventofcode.com/2026/day/1/input" target="_blank" rel="noopener noreferrer">input</a> <a>x</a>
<span title="hover &amp; text">s</span></p>`
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// Part 2's own blocks are usually diagrams of part 1's example: its sample
// reuses part 1's input, with part 2's answer. (Invented page.)
func TestPart2ReusesPart1Input(t *testing.T) {
	raw := `<article class="day-desc"><h2>--- Day 9: Invented ---</h2>
<p>For example:</p><pre><code>1 2
3 4
</code></pre><p>The answer is <code><em>10</em></code>.</p></article>
<article class="day-desc"><h2 id="part2">--- Part Two ---</h2>
<p>For example, the same grid now looks like this:</p><pre><code>1 2 *
3 4 *
</code></pre><p>Now the answer is <code><em>24</em></code>.</p></article>`
	s := Parse([]byte(raw)).Samples()
	if len(s) != 2 || s[1].Input != "1 2\n3 4\n" || s[1].Answer != "24" || s[0].Answer != "10" {
		t.Fatalf("%+v", s)
	}
}

// Links to other puzzles stay in the dashboard; everything else opens
// adventofcode.com or the web in a new tab.
func TestSanitizePuzzleLinks(t *testing.T) {
	in := `<p><a href="/2024/day/5">an old puzzle</a>, <a href="https://adventofcode.com/2016/day/11#part2">part 2</a>,
<a href="/2025/about">about</a>, <a href="https://en.wikipedia.org/wiki/Elf">elves</a>,
<a href="https://evil.example/2024/day/5">look-alike</a>, <a href="/2024/day/5/input">input</a></p>`
	got := SanitizeHTML(in, "https://adventofcode.com")
	for _, want := range []string{
		`<a href="/2024/day/5" data-aoc-day="2024/5">an old puzzle</a>`,
		`<a href="/2016/day/11" data-aoc-day="2016/11">part 2</a>`,
		`<a href="https://adventofcode.com/2025/about" target="_blank" rel="noopener noreferrer">about</a>`,
		`<a href="https://en.wikipedia.org/wiki/Elf" target="_blank" rel="noopener noreferrer">elves</a>`,
		`<a href="https://evil.example/2024/day/5" target="_blank" rel="noopener noreferrer">look-alike</a>`,
		`<a href="https://adventofcode.com/2024/day/5/input" target="_blank" rel="noopener noreferrer">input</a>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in\n%s", want, got)
		}
	}
}

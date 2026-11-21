package puzzle

import (
	"strings"
	"testing"

	"github.com/PeterDeKok/adventofcode-2026/internal/fakeaoc"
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

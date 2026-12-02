package puzzle

import (
	"reflect"
	"testing"
)

// An invented page shaped like puzzles that introduce an inline input, walk
// through it with a diagram (or a list), answer in a later paragraph and then
// list more examples with emphasized answers.
const walkthroughPage = `<article class="day-desc"><h2>--- Day 9: Bead Necklace ---</h2><p>The beads come in three colors: <em>amber</em> (<code>a</code>), <em>blue</em> (<code>b</code>) and <em>cyan</em> (<code>c</code>). So, the necklace looks like this:</p>
<pre><code>abcabcabcabcabcabcabcabc...</code></pre>
<p>A <em>pattern</em> tells the bead which color to slide to next.</p>
<p>For example, using <code>^</code> to mark the bead, suppose the bead had a pattern of <code>cab</code>:</p>
<pre><code>abcabcabcabc
^ the bead starts here

abcabcabcabc
  ^ the bead slides 2 to the next cyan bead

abcabcabcabc
   ^ the bead slides 1 to the next amber bead

abcabcabcabc
       ^ the bead slides 4 to the next blue bead
</code></pre>
<p>After this pattern, the bead has slid a total of <code><em>7</em></code>.</p>
<p>Here are a few more examples:</p>
<ul>
<li>A bead with pattern <code>abc</code> would slide a total of <code><em>4</em></code>.</li>
<li>A bead with pattern <span title="a sleepy bead"><code>bbb</code></span> would slide a total of <code><em>6</em></code>.</li>
</ul>
<p><em>How far does your pattern make the bead slide?</em></p>
</article>
<article class="day-desc"><h2 id="part2">--- Part Two ---</h2><p>Now the bead may <em>reorder its pattern</em>.</p>
<p>For example, suppose the bead had an initial pattern of <code>bca</code>:</p>
<ul>
<li>The bead starts at an <em>amber</em> bead.</li>
<li>The first step could be <code>b</code> (slide 1) or <code>c</code> (slide 2), so it is <code>c</code>.</li>
<li>Finally, only <code>b</code> is left.</li>
</ul>
<p>So, the pattern <code>bca</code> could be reordered into <code>cab</code>, giving a total of <code><em>9</em></code>.</p>
<p>Here are a few more examples:</p>
<ul>
<li>The pattern <code>ccab</code> could be reordered into <code>cabc</code>, a total of <code><em>12</em></code>.</li>
<li>The pattern <code>aab</code> could be reordered for a total of <code><em>5</em></code>.</li>
</ul>
<p><em>How far does the reordered pattern make the bead slide?</em></p>
</article>`

func TestWalkthroughSamples(t *testing.T) {
	got := Parse([]byte(walkthroughPage)).Samples()
	want := []Sample{
		// not: the necklace (not introduced), the diagram (an illustration)
		{1, "cab\n", "7"}, // its answer is the paragraph after the diagram, not a later item's
		{1, "abc\n", "4"},
		{1, "bbb\n", "6"},
		// not: "cab" with 7 for part 2 (no part 2 answer is left for it)
		{2, "bca\n", "9"},
		{2, "ccab\n", "12"}, // the first code, not what it is reordered into
		{2, "aab\n", "5"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

// A block example keeps its own answer when a list of more examples with
// emphasized answers follows: those belong to the list's items.
func TestBlockAnswerNotAnItemsAnswer(t *testing.T) {
	raw := `<article class="day-desc"><p>For example:</p>
<pre><code>abba
</code></pre>
<p>This necklace slides <code><em>3</em></code>.</p>
<p>Here are a few more examples:</p>
<ul><li>A bead with pattern <code>cc</code> would slide a total of <code><em>8</em></code>.</li></ul>
</article>`
	got := Parse([]byte(raw)).Samples()
	want := []Sample{{1, "abba\n", "3"}, {1, "cc\n", "8"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

// Lists that walk through an example already shown are not read by their
// emphasized answers, nor is an inline input that a paragraph refers back
// to; and an inline input before an ordinary block leaves the block the
// example.
func TestWalkthroughNotOverMatched(t *testing.T) {
	for name, raw := range map[string]string{
		"above example": `<article class="day-desc"><p>In the above example:</p>
<ul><li>The bead with pattern <code>ab</code> slides <code><em>2</em></code>.</li>
<li>The dial is turned <code>c</code> to point at <code><em>0</em></code>.</li></ul></article>`,
		"these example lists": `<article class="day-desc"><p>For these example lists, here is how:</p>
<ul><li>The smallest bead is <code>a</code>, the distance is <code><em>2</em></code>.</li></ul></article>`,
		"this example, input:": `<article class="day-desc"><p>In this example, these are the slides of <code>ab</code>:</p>
<ul><li>Slide to <code>b</code>.</li></ul>
<p>In total, there are <code><em>5</em></code> slides.</p></article>`,
	} {
		if got := Parse([]byte(raw)).Samples(); len(got) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}

	raw := `<article class="day-desc"><p>For example, suppose the necklace <code>abc</code>:</p>
<pre><code>abc
abc
</code></pre>
<p>It slides <code><em>4</em></code>.</p></article>`
	want := []Sample{{1, "abc\nabc\n", "4"}}
	if got := Parse([]byte(raw)).Samples(); !reflect.DeepEqual(got, want) {
		t.Errorf("ordinary block after an inline input: got %+v", got)
	}
}

func TestIsDiagram(t *testing.T) {
	for in, want := range map[string]bool{
		"abcabc\n^ starts here\n\nabcabc\n  ^ slides 2 to cyan\n": true,
		"abcabc\n| starts here\nabcabc\n  | slides 2 to cyan\n":   true,
		"abcabc\nabcabc\nabcabc\n":                                false, // no markers
		"abcabc\n^ starts here\n":                                 false, // nothing repeated
		"|.|.|\n|.|.|\n|.^.|\n| . |\n":                            false, // a grid, no prose
		"a\nb\n^ one note\nc\n^ another note\nd\ne\n":             false, // no line repeated
	} {
		if got := isDiagram(in); got != want {
			t.Errorf("isDiagram(%q) = %v, want %v", in, got, want)
		}
	}
}

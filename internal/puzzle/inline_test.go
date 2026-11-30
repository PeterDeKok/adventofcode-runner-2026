package puzzle

import (
	"reflect"
	"testing"
)

// Invented pages in the style of puzzles that write their examples inline.
const inlinePage = `<article class="day-desc"><h2>--- Day 3: Lamp Posts ---</h2>
<p>Each <code>+</code> lights a lamp and each <code>-</code> puts one out.</p>
<p>For example:</p>
<ul>
<li><code>++</code> and <code>+-+</code> both result in <code>2</code> lamps.</li>
<li><code>+--</code> also results in <code>-1</code> lamps (one owed).</li>
<li>A street with lamps <code>3x4</code> requires <code>3*4 = 12</code> posts plus <code>2</code> spares, for a total of <code>14</code> posts.</li>
<li>If your street name is <code>elm</code>, the answer is <code>77</code>, because <code>elm77</code> hashes to <code>00ab...</code>.</li>
<li>If your street name is <code>oak</code>, the shortest number that works is <code>5</code>; that is, <code>oak5</code> hashes to <code>00cd...</code>.</li>
<li><code>+ -> a</code> means that a lamp <code>1</code> is wired to <code>a</code>.</li>
<li><code>-+</code> is <code>2</code> characters, but lights <code>0</code> lamps.</li>
<li><code>++-</code> gives <code>3</code> or <code>1</code>, depending on the wind.</li>
</ul>
<p>Some rules, like <code>++</code> (<code>2</code>):</p>
<ul><li><code>+++</code> results in <code>3</code>, but this list is no example.</li></ul>
<p>How many lamps are lit?</p>
</article>
<article class="day-desc"><h2 id="part2">--- Part Two ---</h2>
<p>How many streets are bright?</p>
<p>For example:</p>
<ul>
<li><code>abba</code> is bright because it has a pair.</li>
<li><code>abc</code> is dim because it has none.</li>
</ul>
<p>Another list:</p>
<p>For example:</p>
<ul>
<li><code>xyz</code> is bright because it has a pair.</li>
<li><code>xx</code> is long but has nothing.</li>
</ul>
</article>`

func TestInlineSamples(t *testing.T) {
	got := Parse([]byte(inlinePage)).Samples()
	want := []Sample{
		{1, "++\n", "2"},
		{1, "+-+\n", "2"},
		{1, "+--\n", "-1"},
		{1, "3x4\n", "14"},
		{1, "elm\n", "77"},
		{1, "oak\n", "5"},
		// not: "+ -> a" (means: no result verb), "-+" (is: not a result
		// verb), "++-" (two answers), "+++" (not an example list)
		{2, "abba\n", "1"},
		{2, "abc\n", "0"},
		// not: "xyz" (its list has an item that is no verdict)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestInlineVerdictsNeedTheAskedWord(t *testing.T) {
	a := `<p>How many streets are long?</p><p>For example:</p><ul>
<li><code>ab</code> is bright because.</li><li><code>c</code> is dim because.</li></ul>`
	if s := Inline(1, a); len(s) != 0 {
		t.Fatalf("%+v", s)
	}
	a = `<p>How many streets are bright?</p><p>For example:</p><ul>
<li><code>ab</code> is bright because.</li><li><code>c</code> is dim because.</li><li><code>d</code> is grey because.</li></ul>`
	if s := Inline(1, a); len(s) != 0 {
		t.Fatalf("three words: %+v", s)
	}
}

// Inline examples come after the block examples, and a block's sample wins
// over an inline one with the same input.
func TestInlineAfterBlocks(t *testing.T) {
	raw := `<article class="day-desc"><p>For example:</p>
<pre><code>ab</code></pre>
<p>This gives <code><em>9</em></code>.</p>
<p>For example:</p>
<ul><li><code>ab</code> results in <code>8</code>.</li><li><code>cd</code> results in <code>4</code>.</li></ul>
</article>`
	got := Parse([]byte(raw)).Samples()
	want := []Sample{{1, "ab\n", "9"}, {1, "cd\n", "4"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

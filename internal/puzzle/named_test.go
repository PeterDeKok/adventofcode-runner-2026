package puzzle

import (
	"reflect"
	"testing"
)

// An invented page shaped like puzzles that show several examples, walk
// through one, show a final state and only then give every answer, naming
// the example each is for ("in the larger example", "in the smaller").
// Part 2 redraws the larger example, shows a new one without an answer and
// answers for the larger one after its final state.
const namedPage = `<article class="day-desc"><h2>--- Day 7: Crate Yard ---</h2><p>The crane follows a list of moves (your puzzle input). For example:</p>
<pre><code>#######
#..O..#
#.O@O.#
#..O..#
#######

&lt;&lt;^^&gt;&gt;vv&lt;&gt;
^v&lt;&gt;^^vv&lt;&lt;
</code></pre>
<p>Here is a smaller example to get started:</p>
<pre><code>#####
#@O.#
#####

&gt;&gt;
</code></pre>
<p>Were the crane to follow these moves, for example, the crates would shift as follows:</p>
<pre><code>Initial state:
#####
#@O.#
#####

Move &gt;:
#####
#.@O#
#####

Move &gt;:
#####
#.@O#
#####
</code></pre>
<p>The larger example has more moves; after the crane is done, the yard would look like this:</p>
<pre><code>#######
#.....#
#OO@OO#
#.....#
#######
</code></pre>
<p>The yard keeper scores crates by where they stand. In the larger example, the total score is <code><em>321</em></code>. In the smaller example, the total is <code><em>45</em></code>.</p>
<p><em>What is the total score?</em></p>
</article>
<article class="day-desc"><h2 id="part2">--- Part Two ---</h2><p>The second yard is twice as wide. The larger example from before would now look like this:</p>
<pre><code>##############
##....[]....##
##..[]@.[]..##
##....[]....##
##############
</code></pre>
<p>Wide crates can push two at once. For example, consider this situation:</p>
<pre><code>######
#.O@.#
######

&lt;
</code></pre>
<p>After widening, the crane would push the crates as follows:</p>
<pre><code>Initial state:
############
##..[]@...##
############
</code></pre>
<p>In the wide version of the larger example from above, after all its moves, the yard would look like this:</p>
<pre><code>##############
##..........##
##[][]@.[][]##
##..........##
##############
</code></pre>
<p>The total of these scores is <code><em>654</em></code>.</p>
<p><em>What is the total score in the wide yard?</em></p>
</article>`

func TestNamedExampleAnswers(t *testing.T) {
	large := "#######\n#..O..#\n#.O@O.#\n#..O..#\n#######\n\n<<^^>>vv<>\n^v<>^^vv<<\n"
	small := "#####\n#@O.#\n#####\n\n>>\n"
	got := Parse([]byte(namedPage)).Samples()
	want := []Sample{
		// not: the walkthrough ("Initial state:"), even when introduced
		// as an example; not: the final state of the larger example
		{1, large, "321"}, // named "the larger example", though after the smaller one
		{1, small, "45"},
		// the larger example scaled up, answered after its final state;
		// not: part 2's small example, which has no answer
		{2, large, "654"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// An invented page shaped like puzzles whose part 2 answers each of part
// 1's examples before showing it again, marked.
const answerFirstPage = `<article class="day-desc"><h2>--- Day 8: Hedge Maze ---</h2><p>The gardener walks from S to E. For example:</p>
<pre><code>#####
#S..#
#.#.#
#..E#
#####
</code></pre>
<p>The shortest walk costs <code><em>12</em></code>. It goes like this:</p>
<pre><code>
#####
#S&gt;v#
#.#v#
#..E#
#####
</code></pre>
<p>Here's a second example:</p>
<pre><code>#######
#S....#
#.###.#
#....E#
#######
</code></pre>
<p>In this maze, the shortest walk costs <code><em>20</em></code>; one such walk looks like this:</p>
<pre><code>#######
#S&gt;&gt;&gt;v#
#.###v#
#....E#
#######
</code></pre>
<p><em>What is the cost of the shortest walk?</em></p>
</article>
<article class="day-desc"><h2 id="part2">--- Part Two ---</h2><p>Now count the tiles on any shortest walk.</p>
<p>In the first example, there are <code><em>7</em></code> tiles (marked <code>O</code>) on a shortest walk:</p>
<pre><code>#####
#OOO#
#.#O#
#..O#
#####
</code></pre>
<p>In the second example, there are <code><em>9</em></code> such tiles:</p>
<pre><code>#######
#OOOOO#
#.###O#
#....O#
#######
</code></pre>
<p><em>How many tiles are on a shortest walk?</em></p>
</article>`

func TestAnswerBeforeExampleShownAgain(t *testing.T) {
	a := "#####\n#S..#\n#.#.#\n#..E#\n#####\n"
	b := "#######\n#S....#\n#.###.#\n#....E#\n#######\n"
	got := Parse([]byte(answerFirstPage)).Samples()
	want := []Sample{
		{1, a, "12"},
		{1, b, "20"},
		{2, a, "7"}, // stated before the marked copy, in the sentence naming it
		{2, b, "9"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// An invented page shaped like puzzles whose part 2 goes back over part 1's
// examples: one shown again, one named ("the second example above"), one
// named before a list of steps, with other maps answered in between.
const goBackPage = `<article class="day-desc"><h2>--- Day 9: Flower Beds ---</h2><p>Each letter is a flower. For example:</p>
<pre><code>AAB
ACC
</code></pre>
<p>Beds can sit inside other beds. For example:</p>
<pre><code>XXXX
XOOX
XXXX
</code></pre>
<p>In the first example, bed A costs 3 and the others less. So, the total for the first example is <code><em>40</em></code>.</p>
<p>In the second example, the X bed costs 80 and the O bed 10, a total of <code><em>90</em></code>.</p>
<p>Here's a larger example:</p>
<pre><code>RRRRII
RRRRII
VVCCCF
VVCCFF
VVVJJF
</code></pre>
<p>So, it has a total of <code><em>500</em></code>.</p>
<p><em>What is the total?</em></p>
</article>
<article class="day-desc"><h2 id="part2">--- Part Two ---</h2><p>Consider this example again:</p>
<pre><code>AAB
ACC
</code></pre>
<p>Counting sides instead, it has a total of <code><em>16</em></code>.</p>
<p>The second example above would have a total of <code><em>36</em></code>.</p>
<p>Here's a map with a ring-shaped bed:</p>
<pre><code>EEE
E.E
EEE
</code></pre>
<p>This map has a total of <code><em>72</em></code>.</p>
<p>The larger example from before now has these prices:</p>
<ul>
<li>A bed of R plants with price 12.</li>
<li>A bed of I plants with price 8.</li>
</ul>
<p>Adding these together gives a total of <code><em>200</em></code>.</p>
<p><em>What is the new total?</em></p>
</article>`

func TestGoingBackOverExamples(t *testing.T) {
	a, x := "AAB\nACC\n", "XXXX\nXOOX\nXXXX\n"
	l := "RRRRII\nRRRRII\nVVCCCF\nVVCCFF\nVVVJJF\n"
	got := Parse([]byte(goBackPage)).Samples()
	want := []Sample{
		{1, a, "40"}, // named, though no answer follows it before the next example
		{1, x, "90"},
		{1, l, "500"},
		{2, a, "16"}, // where it is shown again, not the ring map's later 72
		{2, x, "36"},
		{2, l, "200"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

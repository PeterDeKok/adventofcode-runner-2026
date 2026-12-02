// Package puzzle derives story, samples and shown answers from a raw puzzle
// page. Everything here is re-derivable from the raw response, so parsers can
// improve without refetching. Standard library only: AoC pages are regular
// enough for a small purpose-built scanner.
package puzzle

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Page is what we understand of a puzzle page.
type Page struct {
	Title    string   // e.g. "Invented Puzzle 3" (without the "--- Day N: … ---" frame)
	Articles []string // inner HTML of each <article class="day-desc">, part 1 first
	Answers  []string // "Your puzzle answer was …" values, in part order
}

// Parts reports how many parts of the story are visible.
func (p Page) Parts() int { return len(p.Articles) }

var (
	articleRe = regexp.MustCompile(`(?s)<article class="day-desc">(.*?)</article>`)
	titleRe   = regexp.MustCompile(`(?s)<h2>--- Day \d+: (.*?) ---</h2>`)
	answerRe  = regexp.MustCompile(`(?s)Your puzzle answer was <code>(.*?)</code>`)
	preRe     = regexp.MustCompile(`(?s)<pre><code>(.*?)</code></pre>`)
	emCodeRe  = regexp.MustCompile(`(?s)<code><em>(.*?)</em></code>|<em><code>(.*?)</code></em>`)
	tagRe     = regexp.MustCompile(`(?s)<[^>]*>`)
	exampleRe = regexp.MustCompile(`(?i)example`)
	blockEnd  = regexp.MustCompile(`(?s)</(p|pre|h2|li)>`)
)

// Parse reads a raw puzzle page.
func Parse(raw []byte) Page {
	s := string(raw)
	var p Page
	for _, m := range articleRe.FindAllStringSubmatch(s, -1) {
		p.Articles = append(p.Articles, m[1])
	}
	if m := titleRe.FindStringSubmatch(s); m != nil {
		p.Title = Text(m[1])
	}
	for _, m := range answerRe.FindAllStringSubmatch(s, -1) {
		p.Answers = append(p.Answers, Text(m[1]))
	}
	return p
}

// Text strips tags and unescapes entities.
func Text(fragment string) string {
	return html.UnescapeString(tagRe.ReplaceAllString(fragment, ""))
}

// Sample is a suggested sample input and expected answer for one part. It is
// only a suggestion: the user confirms it before it gates runs.
type Sample struct {
	Part   int
	Input  string
	Answer string // empty if none was found
}

// Samples suggests samples from the visible articles, as many per part as
// the page has examples with an answer.
//
// An example is a block introduced as one: the mention of "example" right
// before it reads "for example", "a larger example", "another example" and
// the like, while "this example" or "the above example" refer back to one
// already shown. A block that repeats, redraws (same shape) or excerpts
// (only lines of) an earlier block is not a new example; a redraw has the
// same line lengths, or each line of the earlier block with something added.
// Nor is a diagram (isDiagram) or a walkthrough captioned "Initial state:"
// and the like (isTrace), whatever introduces it. Each example's answer is
// the last <code><em> before the next example that no inline example
// (below) owns; taking the first instead would change 38 of the samples
// measured on real pages, as answers often follow worked steps.
// Part 2 starts on part 1's first example, so its answers pair with that
// until part 2 introduces an example of its own. When nothing in part 1 is introduced as
// an example, the first block after a mention of "example" (else the first
// block) is the example and the article's last <code><em> its answer.
//
// Answers go to another example where the text says so. "The larger
// example", "the smaller", "the first", "the second" (with "the", among at
// least two examples: the part's own, else part 1's and then part 2's)
// name one: an answer in that sentence is that example's, and so is a
// block it introduces and every answer up to the next block (the larger
// example's final state, then its answer). A block that shows an earlier
// example again (shownAgain: the same, annotated, or mostly unchanged)
// takes the answers after it, and the unnamed ones in the paragraph right
// before it, for that example. An answer given where its example was named
// or shown again outranks one it only got as the example under discussion.
//
// Measured on 2024-2025 real pages against 56 hand-curated samples
// (TestRealSampleSuggestions in internal/inputs): 44 found, 8 suggestions
// matching none; the single-example rule before it found 36 with 14.
//
// Each part's examples written inline follow its block examples, unless a
// block already gave a sample with the same input: first those a paragraph
// introduces before a walkthrough (introSamples), then lists (Inline); an
// emphasized answer either takes is not a block's. On 2015 pages
// against 39 hand-confirmed samples (days 1-6) that finds 32, and 2 more
// that are right but were not added by hand; the 7 missed are lists
// combined by hand or answers the text only describes.
func (p Page) Samples() []Sample {
	var out []Sample
	var earlier []string // every block so far, both parts
	var owners []string  // the example each of earlier shows ("" for none)
	var p1ex []string    // part 1's examples
	first := ""          // part 1's first example with an answer
	for i, a := range p.Articles {
		if i > 1 {
			break
		}
		part := i + 1
		// cur is the example being discussed, owner the one the last block
		// showed (cur, or an earlier one shown again).
		cur, owner, mention, introduced := "", "", "", false
		var own []string   // the examples this part introduces
		var order []string // examples in the order they appear
		see := func(in string) {
			for _, o := range order {
				if o == in {
					return
				}
			}
			order = append(order, in)
		}
		if part == 2 && first != "" {
			cur = first
			see(cur)
		}
		// Answers an inline example owns are not a block's too.
		inline, claimed := inlineSamples(part, a)
		intro, introClaimed := introSamples(part, a, claimed)
		claimed = append(claimed, introClaimed...)
		var given []answerAt
		named, namedAt := "", 0 // the example a back-reference names, and where it ends
		lastBlock := 0
		strong := false // owner was named or shown again, not just discussed
		for _, ix := range cueRe.FindAllStringSubmatchIndex(a, -1) {
			m := submatches(a, ix)
			if named != "" && !sameSentence(a[namedAt:ix[0]]) {
				named = ""
			}
			switch {
			case m[4] != "":
				mention, named = strings.ToLower(m[4]), ""
				if theBeforeRe.MatchString(Text(a[max(0, ix[0]-80):ix[0]])) {
					if in := pickNamed(mention, candidates(part, p1ex, own)); in != "" {
						// "The larger example from before …": what follows,
						// up to the next block, is about that one.
						mention, named, namedAt = "", in, ix[1]
						owner, strong = in, true
					}
				}
			case m[1] == "" && !strings.HasPrefix(m[0], "<pre"):
				if overlaps(claimed, ix[0], ix[1]) {
					continue
				}
				g := answerAt{to: cur, answer: strings.TrimSpace(Text(m[2] + m[3])), at: ix[0]}
				if owner != "" {
					g.to, g.strong = owner, strong
				}
				if named != "" {
					g.to, g.strong, g.named = named, true, true
				}
				if g.to != "" {
					see(g.to)
					given = append(given, g)
				}
			default:
				in := blockText(m[1])
				if isDiagram(in) {
					mention = "" // an illustration, never an example itself
					continue
				}
				again := shownAgain(in, earlier)
				of, sure := cur, false
				switch {
				case named != "":
					of, sure = named, true // "in the second example, …:" shows that one again
				case introducing[mention] && !derived(in, earlier) && !isTrace(in):
					introduced = true
					cur, of = in, in
					own = append(own, in)
					see(in)
				case again >= 0 && owners[again] != "":
					of, sure = owners[again], true
				}
				if sure && of != cur {
					// What the paragraph right before an earlier example shown
					// again answers without naming one is about that example.
					for k := range given {
						g := &given[k]
						if g.at > lastBlock && !g.named && !strings.Contains(a[g.at:ix[0]], "<p>") {
							g.to, g.strong = of, true
							see(of)
						}
					}
				}
				mention, named = "", ""
				earlier = append(earlier, in)
				owners = append(owners, of)
				owner, strong, lastBlock = of, sure, ix[1]
			}
		}
		// An example's answer is the last one given to it, preferring those
		// given where it was named or shown again.
		answers, sure := map[string]string{}, map[string]bool{}
		for _, g := range given {
			if g.strong || !sure[g.to] {
				answers[g.to] = g.answer
				sure[g.to] = sure[g.to] || g.strong
			}
		}
		var segs []Sample
		for _, in := range order {
			if answers[in] != "" {
				segs = append(segs, Sample{Part: part, Input: in, Answer: answers[in]})
			}
		}
		if part == 1 && !introduced && len(intro) == 0 {
			segs, own = nil, nil
			if in := sampleInput(a); in != "" {
				segs = []Sample{{Part: 1, Input: in, Answer: lastEm(a)}}
				own = []string{in}
			}
		}
		if part == 1 {
			p1ex = own
			if len(segs) > 0 {
				first = segs[0].Input
			}
		}
		out = append(out, segs...)
		for _, s := range append(intro, inline...) {
			if !hasSample(out, s) {
				out = append(out, s)
			}
		}
	}
	return out
}

// answerAt is an emphasized answer at offset at of an article, given to
// example to; named when its sentence names that example, strong when it
// was named or shown again (not merely the one under discussion).
type answerAt struct {
	to, answer    string
	at            int
	named, strong bool
}

// shownAgain reports which earlier block a block shows again (-1 for none):
// the same text, its lines with something added, or the same shape with at
// least two thirds of it unchanged (marks drawn on it).
func shownAgain(in string, earlier []string) int {
	lines := strings.Split(strings.TrimRight(in, "\n"), "\n")
	for i, e := range earlier {
		if e == in {
			return i
		}
		el := strings.Split(strings.TrimRight(e, "\n"), "\n")
		if len(lines) < 2 {
			continue
		}
		if extends(lines, el) {
			return i
		}
		if sameShape(lines, el) {
			same, all := 0, 0
			for k := range lines {
				for j := range lines[k] {
					all++
					if lines[k][j] == el[k][j] {
						same++
					}
				}
			}
			if all > 0 && same*3 >= all*2 {
				return i
			}
		}
	}
	return -1
}

var (
	theBeforeRe   = regexp.MustCompile(`(?i)\bthe\s+$`)
	sentenceEndRe = regexp.MustCompile(`[.!?](\s|$)`)
	// A walkthrough's caption line: "Initial state:", "After the first move:".
	traceRe = regexp.MustCompile(`^[A-Z][a-z]+( [a-z]+)+:$`)
)

// candidates are the examples a back-reference in part can name: the
// part's own when it has two or more, else part 1's followed by its own.
func candidates(part int, p1ex, own []string) []string {
	if part == 1 || len(own) >= 2 {
		return own
	}
	return append(append([]string{}, p1ex...), own...)
}

// pickNamed resolves "the <word> example" among at least two examples:
// first, second and third by order; larger, bigger and longer the longest,
// smaller and shorter the shortest (when only one is). "" when word names
// none of them.
func pickNamed(word string, examples []string) string {
	if len(examples) < 2 {
		return ""
	}
	switch word {
	case "first", "second", "third":
		if n := map[string]int{"first": 0, "second": 1, "third": 2}[word]; n < len(examples) {
			return examples[n]
		}
	case "larger", "bigger", "longer", "smaller", "shorter":
		most := word == "larger" || word == "bigger" || word == "longer"
		pick, tie := examples[0], false
		for _, e := range examples[1:] {
			switch {
			case len(e) == len(pick):
				tie = true
			case (len(e) > len(pick)) == most:
				pick, tie = e, false
			}
		}
		if !tie {
			return pick
		}
	}
	return ""
}

// sameSentence reports whether between, the HTML from a mention to a cue,
// stays within one sentence (a block may follow the paragraph's end).
func sameSentence(between string) bool {
	between = strings.TrimSpace(strings.TrimSuffix(between, "<pre><code>"))
	between = strings.TrimSuffix(between, "</p>")
	return !strings.Contains(between, "</p>") && !sentenceEndRe.MatchString(Text(between))
}

// isTrace reports whether a block is a walkthrough rather than an input: its
// first line is a caption such as "Initial state:".
func isTrace(in string) bool {
	line, _, _ := strings.Cut(in, "\n")
	return traceRe.MatchString(strings.TrimSpace(line))
}

// hasSample reports whether out already has a sample of s's part and input.
func hasSample(out []Sample, s Sample) bool {
	for _, o := range out {
		if o.Part == s.Part && o.Input == s.Input {
			return true
		}
	}
	return false
}

var (
	ulRe   = regexp.MustCompile(`(?s)<ul>(.*?)</ul>`)
	liRe   = regexp.MustCompile(`(?s)<li>(.*?)</li>`)
	codeRe = regexp.MustCompile(`(?s)<code[^>]*>(.*?)</code>`)
	// A lead before an item's first code: none, a short noun phrase ("A
	// lamp with size"), or a condition ("If your street is").
	nounLeadRe = regexp.MustCompile(`^(?i)(a|an|the)\b[^.,;:()]{0,40}$`)
	ifLeadRe   = regexp.MustCompile(`^(?i)if\b[^.,;:()]{0,40}\bis$`)
	connectRe  = regexp.MustCompile(`^(?i),?\s*(and|or)?$`)
	// A verb saying what an input results in, after its code(s).
	cueVerbRe = regexp.MustCompile(`^(?i)((both|all|also|now|then|each|still)\s+)*` +
		`(results?|gives?|becomes?|produces?|delivers?|requires?|causes?|yields?|would|returns?)\b`)
	totalRe   = regexp.MustCompile(`(?i)\b(a|the) total of$|\bthe answer is$`)
	intRe     = regexp.MustCompile(`^-?\d+$`)
	verdictRe = regexp.MustCompile(`^is ([a-zA-Z]+)\b`)
	howManyRe = regexp.MustCompile(`(?i)\bhow many \w+ (?:are|is) ([a-z]+)\b`)
)

// Inline suggests samples a part's text writes inline rather than in a
// block: the items of a list introduced as examples (the paragraph right
// before it mentions "example"), each naming one or more inputs in code and
// what they result in, as older puzzles do (invented: "`++` and `+-+` both
// result in `2` lamps"). It is conservative, since a wrong suggestion costs more than
// a missing one; an item counts only when it reads
//
//   - [lead] `in` [and `in`…] [both|also|now…] <verb> … `N`: the verb is one of
//     results in, gives, becomes, produces, delivers, requires, causes,
//     yields, would, returns; the answer is the integer after "a total of" or
//     "the answer is", else the only integer code after the inputs;
//   - If … is `in`, … `N`: a condition, then the only integer code after it
//     (or the one after "the answer is");
//   - `in` is <word> because…, in a list of only such items, when the part
//     asks "How many … are <word>": 1 for <word>, 0 for the list's one other
//     word (say bright and dim);
//   - [lead] `in` … <code><em>N</em></code>, when no rule above reads it and
//     the list is one of new examples (the paragraph's last mention reads
//     "for example", "a few more examples" and the like, and it does not end
//     in an input of its own before a colon): the first code is the input,
//     even when another follows ("`in` could be rearranged into `out`"), and
//     the item's only emphasized code the answer.
//
// The lead is nothing, a short phrase starting a/an/the, or the condition.
// Inputs get a final newline, like a block's.
func Inline(part int, article string) []Sample {
	out, _ := inlineSamples(part, article)
	return out
}

// inlineSamples is Inline, with where in article each answer taken from a
// code element is (its claimed ranges).
func inlineSamples(part int, article string) ([]Sample, [][2]int) {
	var out []Sample
	var claimed [][2]int
	asked := ""
	if m := howManyRe.FindStringSubmatch(Text(article)); m != nil {
		asked = strings.ToLower(m[1])
	}
	for _, ul := range ulRe.FindAllStringSubmatchIndex(article, -1) {
		before := strings.TrimRight(article[:ul[0]], " \t\n")
		p := strings.LastIndex(before, "<p>")
		if p < 0 || !strings.HasSuffix(before, "</p>") || !exampleRe.MatchString(Text(before[p:])) {
			continue
		}
		// Items read by their emphasized answer only in a list of new
		// examples ("a few more examples:"), not in a walkthrough of one
		// ("in the above example:", "suppose a program of `abc`:").
		intro := strings.TrimSpace(strings.TrimSuffix(before[p+len("<p>"):], "</p>"))
		byEm := introduces(Text(intro)) && !introEndRe.MatchString(intro)
		var verdicts []Sample
		allVerdicts := true
		list := article[ul[2]:ul[3]]
		for _, lix := range liRe.FindAllStringSubmatchIndex(list, -1) {
			li := list[lix[2]:lix[3]]
			s, ans := itemSamples(part, li, byEm)
			if len(s) > 0 {
				out = append(out, s...)
				at := ul[2] + lix[2]
				claimed = append(claimed, [2]int{at + ans[0], at + ans[1]})
			}
			if v, ok := verdict(li); ok {
				verdicts = append(verdicts, Sample{Part: part, Input: v[0], Answer: v[1]})
			} else {
				allVerdicts = false
			}
		}
		if allVerdicts && asked != "" {
			out = append(out, verdictSamples(verdicts, asked)...)
		}
	}
	return out, claimed
}

// itemSamples reads one list item as "inputs, verb, answer", else as an
// input and an emphasized answer (see Inline), with where its answer is.
func itemSamples(part int, li string, byEm bool) ([]Sample, [2]int) {
	if out, at := verbItem(part, li); len(out) > 0 || !byEm {
		return out, at
	}
	return emItem(part, li)
}

// emItem reads "[lead] `in` … <code><em>N</em></code>…": the item's first
// code is the input (what follows it, such as what it is rearranged into,
// is not) and its only emphasized code the answer.
func emItem(part int, li string) ([]Sample, [2]int) {
	c := codeRe.FindStringSubmatchIndex(li)
	ems := emCodeRe.FindAllStringSubmatchIndex(li, -1)
	if c == nil || len(ems) != 1 || ems[0][0] < c[1] {
		return nil, [2]int{}
	}
	if lead := strings.TrimSpace(Text(li[:c[0]])); lead != "" && !nounLeadRe.MatchString(lead) {
		return nil, [2]int{}
	}
	in := Text(li[c[2]:c[3]])
	m := submatches(li, ems[0])
	answer := strings.TrimSpace(Text(m[1] + m[2]))
	if strings.TrimSpace(in) == "" || strings.Contains(in, "\n") || answer == "" {
		return nil, [2]int{}
	}
	return []Sample{{Part: part, Input: in + "\n", Answer: answer}}, [2]int{ems[0][0], ems[0][1]}
}

// verbItem reads one list item as "inputs, verb, answer" (see Inline).
func verbItem(part int, li string) ([]Sample, [2]int) {
	codes := codeRe.FindAllStringSubmatchIndex(li, -1)
	if len(codes) < 2 {
		return nil, [2]int{}
	}
	// texts[i] is the text before codes[i]; texts[len] the text after the last.
	texts := make([]string, len(codes)+1)
	prev := 0
	for i, c := range codes {
		texts[i] = strings.TrimSpace(Text(li[prev:c[0]]))
		prev = c[1]
	}
	texts[len(codes)] = strings.TrimSpace(Text(li[prev:]))
	lead := texts[0]
	cond := ifLeadRe.MatchString(lead)
	if lead != "" && !cond && !nounLeadRe.MatchString(lead) {
		return nil, [2]int{}
	}
	n := 1 // inputs: the first code and those joined to it by "and", "or", ","
	for !cond && n < len(codes) && connectRe.MatchString(texts[n]) {
		n++
	}
	if n == len(codes) {
		return nil, [2]int{}
	}
	after := texts[n]
	if cond {
		if !strings.HasPrefix(after, ",") {
			return nil, [2]int{}
		}
	} else if !cueVerbRe.MatchString(after) {
		return nil, [2]int{}
	}
	answer, ints, at := "", 0, [2]int{}
	for i := n; i < len(codes); i++ {
		v := strings.TrimSpace(Text(li[codes[i][2]:codes[i][3]]))
		if !intRe.MatchString(v) {
			continue
		}
		if totalRe.MatchString(texts[i]) {
			answer, ints, at = v, 1, [2]int{codes[i][0], codes[i][1]}
			break
		}
		if ints++; ints == 1 {
			answer, at = v, [2]int{codes[i][0], codes[i][1]}
		}
	}
	if ints != 1 {
		return nil, [2]int{}
	}
	var out []Sample
	for i := 0; i < n; i++ {
		in := Text(li[codes[i][2]:codes[i][3]])
		if strings.TrimSpace(in) == "" || strings.Contains(in, "\n") {
			return nil, [2]int{}
		}
		out = append(out, Sample{Part: part, Input: in + "\n", Answer: answer})
	}
	return out, at
}

// verdict reads "`in` is <word> because…" as (input, word).
func verdict(li string) ([2]string, bool) {
	c := codeRe.FindStringSubmatchIndex(li)
	if c == nil || strings.TrimSpace(li[:c[0]]) != "" {
		return [2]string{}, false
	}
	rest := strings.TrimSpace(Text(li[c[1]:]))
	m := verdictRe.FindStringSubmatch(rest)
	if m == nil || !strings.HasPrefix(rest[len(m[0]):], " because") {
		return [2]string{}, false
	}
	in := Text(li[c[2]:c[3]])
	if strings.TrimSpace(in) == "" || strings.Contains(in, "\n") {
		return [2]string{}, false
	}
	return [2]string{in + "\n", strings.ToLower(m[1])}, true
}

// verdictSamples turns "is bright"/"is dim" items into counts for a part
// that asks how many are bright: the list's words must be the asked one and at
// most one other.
func verdictSamples(vs []Sample, asked string) []Sample {
	words := map[string]bool{}
	for _, v := range vs {
		words[v.Answer] = true
	}
	if !words[asked] || len(words) > 2 {
		return nil
	}
	out := make([]Sample, 0, len(vs))
	for _, v := range vs {
		a := "0"
		if v.Answer == asked {
			a = "1"
		}
		out = append(out, Sample{Part: v.Part, Input: v.Input, Answer: a})
	}
	return out
}

var (
	paraRe     = regexp.MustCompile(`(?s)<p>(.*?)</p>`)
	introEndRe = regexp.MustCompile(`<code>([^<]*)</code>:$`)
	mentionRe  = regexp.MustCompile(`(?i)(\w+)\W+example`)
	// A marker line in a diagram: a pointer (^, |, an arrow) and prose.
	markerRe = regexp.MustCompile(`^\s*(\^|\||↑|←|→|<-+|-+>)+\s+.*[A-Za-z]{2,}`)
)

// introSamples finds examples a paragraph introduces with their input
// written inline at its end, before a colon, followed by a walkthrough
// rather than the input itself: a list, or a block that is a diagram
// (invented: "For example, suppose the lamp had a program of `+-+`:"). The
// answer is the first emphasized answer after that paragraph, before the
// next mention of "example", that no other example owns (claimed); it
// returns where the answers it took are.
func introSamples(part int, article string, claimed [][2]int) ([]Sample, [][2]int) {
	var out []Sample
	var took [][2]int
	for _, p := range paraRe.FindAllStringSubmatchIndex(article, -1) {
		inner := strings.TrimSpace(article[p[2]:p[3]])
		m := introEndRe.FindStringSubmatch(inner)
		if m == nil || !introduces(Text(inner)) {
			continue // "in this example, … `abc`:" walks through one shown before
		}
		in := Text(m[1])
		if strings.TrimSpace(in) == "" || strings.Contains(in, "\n") {
			continue
		}
		rest := article[p[1]:]
		next := strings.TrimLeft(rest, " \t\r\n")
		switch {
		case strings.HasPrefix(next, "<ul>"):
		case strings.HasPrefix(next, "<pre><code>"):
			if b := preRe.FindStringSubmatch(next); b == nil || !isDiagram(blockText(b[1])) {
				continue // the block is the example, as usual
			}
		default:
			continue
		}
		if loc := mentionRe.FindStringIndex(rest); loc != nil {
			rest = rest[:loc[0]]
		}
		for _, e := range emCodeRe.FindAllStringSubmatchIndex(rest, -1) {
			from, to := p[1]+e[0], p[1]+e[1]
			if overlaps(claimed, from, to) || overlaps(took, from, to) {
				continue
			}
			em := submatches(rest, e)
			if answer := strings.TrimSpace(Text(em[1] + em[2])); answer != "" {
				out = append(out, Sample{Part: part, Input: in + "\n", Answer: answer})
				took = append(took, [2]int{from, to})
				break
			}
		}
	}
	return out, took
}

// introduces reports whether text's last mention of "example" introduces
// new ones: "for example", "a few more examples", not "the above example".
func introduces(text string) bool {
	ms := mentionRe.FindAllStringSubmatch(text, -1)
	if len(ms) == 0 {
		return false
	}
	w := strings.ToLower(ms[len(ms)-1][1])
	return introducing[w] || w == "more"
}

// isDiagram reports whether a block is an illustration rather than an
// input: mostly one line repeated, with marker lines (a ^, | or arrow
// pointing somewhere, and prose) between the copies.
func isDiagram(in string) bool {
	count := map[string]int{}
	lines, markers, top := 0, 0, 0
	for _, l := range strings.Split(in, "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		lines++
		if markerRe.MatchString(l) {
			markers++
			continue
		}
		if count[l]++; count[l] > top {
			top = count[l]
		}
	}
	return markers >= 2 && top >= 2 && (top+markers)*5 >= lines*4
}

// submatches turns a FindAllStringSubmatchIndex match into its strings
// ("" for a group that did not take part).
func submatches(s string, ix []int) []string {
	out := make([]string, len(ix)/2)
	for i := range out {
		if ix[2*i] >= 0 {
			out[i] = s[ix[2*i]:ix[2*i+1]]
		}
	}
	return out
}

// overlaps reports whether [from, to) overlaps any of ranges.
func overlaps(ranges [][2]int, from, to int) bool {
	for _, r := range ranges {
		if from < r[1] && r[0] < to {
			return true
		}
	}
	return false
}

// cueRe finds, in page order: a block, an emphasized answer, or a mention of
// "example" with the word before it.
var cueRe = regexp.MustCompile(`(?is)<pre><code>(.*?)</code></pre>|<code><em>(.*?)</em></code>|<em><code>(.*?)</code></em>|(\w+)\W+example`)

// introducing are the words before "example" that introduce a new one.
var introducing = map[string]bool{
	"for": true, "another": true, "smaller": true, "larger": true, "bigger": true,
	"longer": true, "shorter": true, "some": true, "of": true, "second": true,
	"third": true, "new": true, "different": true, "an": true, "following": true,
}

// derived reports whether a block repeats, redraws or excerpts an earlier one.
func derived(in string, earlier []string) bool {
	lines := strings.Split(strings.TrimRight(in, "\n"), "\n")
	for _, e := range earlier {
		if e == in {
			return true
		}
		el := strings.Split(strings.TrimRight(e, "\n"), "\n")
		if len(lines) > 1 && (sameShape(lines, el) || extends(lines, el)) {
			return true // a drawing of it: same line lengths, or its lines annotated
		}
		have := map[string]bool{}
		for _, l := range el {
			have[l] = true
		}
		excerpt, some := true, false
		for _, l := range lines {
			if strings.TrimSpace(l) == "" {
				continue
			}
			some = true
			if !have[l] {
				excerpt = false
				break
			}
		}
		if some && excerpt {
			return true
		}
	}
	return false
}

func sameShape(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if len(a[i]) != len(b[i]) {
			return false
		}
	}
	return true
}

// extends reports whether each line of a starts with the same line of b.
func extends(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !strings.HasPrefix(a[i], b[i]) {
			return false
		}
	}
	return true
}

// lastEm is an article's last <code><em> ("" without one).
func lastEm(article string) string {
	ms := emCodeRe.FindAllStringSubmatch(article, -1)
	if len(ms) == 0 {
		return ""
	}
	last := ms[len(ms)-1]
	return strings.TrimSpace(Text(last[1] + last[2]))
}

func blockText(inner string) string {
	in := Text(inner)
	if !strings.HasSuffix(in, "\n") {
		in += "\n"
	}
	return in
}

func sampleInput(article string) string {
	blocks := preRe.FindAllStringSubmatchIndex(article, -1)
	if len(blocks) == 0 {
		return ""
	}
	var kept [][]int
	for _, b := range blocks {
		if !isDiagram(blockText(article[b[2]:b[3]])) {
			kept = append(kept, b)
		}
	}
	if len(kept) == 0 {
		return ""
	}
	pick := kept[0]
	if loc := exampleRe.FindStringIndex(article); loc != nil {
		for _, b := range kept {
			if b[0] > loc[0] {
				pick = b
				break
			}
		}
	}
	return blockText(article[pick[2]:pick[3]])
}

// StoryText renders the visible story as plain text for the terminal.
func (p Page) StoryText() string {
	var b strings.Builder
	for i, a := range p.Articles {
		if i > 0 {
			b.WriteString("\n")
		}
		t := blockEnd.ReplaceAllString(a, "$0\n")
		t = strings.ReplaceAll(t, "<li>", "  - ")
		b.WriteString(strings.TrimSpace(Text(t)))
		b.WriteString("\n")
	}
	return b.String()
}

var (
	tagTokRe  = regexp.MustCompile(`(?s)<(/?)([a-zA-Z][a-zA-Z0-9]*)([^>]*)>`)
	hrefRe    = regexp.MustCompile(`href="([^"]*)"`)
	titleAtRe = regexp.MustCompile(`title="([^"]*)"`)
	allowed   = map[string]bool{"p": true, "em": true, "code": true, "pre": true, "a": true, "ul": true, "ol": true,
		"li": true, "h2": true, "span": true, "br": true, "b": true, "i": true, "strong": true, "sup": true, "sub": true}
)

var puzzlePathRe = regexp.MustCompile(`^/(\d{4})/day/(\d{1,2})/?$`)

// puzzleLink recognises a link to an AoC puzzle page (on base's host):
// /YYYY/day/N, with or without a fragment such as #part2.
func puzzleLink(href, base string) (year, day int, ok bool) {
	u, err := url.Parse(href)
	b, berr := url.Parse(base)
	if err != nil || berr != nil || !strings.EqualFold(u.Host, b.Host) {
		return 0, 0, false
	}
	m := puzzlePathRe.FindStringSubmatch(u.Path)
	if m == nil || u.RawQuery != "" {
		return 0, 0, false
	}
	year, _ = strconv.Atoi(m[1])
	day, _ = strconv.Atoi(m[2])
	return year, day, day >= 1 && day <= 25 && year >= 2015
}

// SanitizeHTML keeps a small allowlist of tags from a story fragment and drops
// every attribute except a link's href (made absolute to base, http(s) only;
// links to other puzzles become the dashboard's /YYYY/day/N with
// data-aoc-day, the rest open in a new tab)
// and a span's title (AoC's hover texts). Comments and other markup vanish;
// text stays entity-encoded as it was.
func SanitizeHTML(fragment, base string) string {
	fragment = regexp.MustCompile(`(?s)<!--.*?-->`).ReplaceAllString(fragment, "")
	fragment = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`).ReplaceAllString(fragment, "")
	return tagTokRe.ReplaceAllStringFunc(fragment, func(tag string) string {
		m := tagTokRe.FindStringSubmatch(tag)
		closing, name, attrs := m[1], strings.ToLower(m[2]), m[3]
		if !allowed[name] {
			return ""
		}
		if closing != "" {
			return "</" + name + ">"
		}
		switch name {
		case "a":
			if h := hrefRe.FindStringSubmatch(attrs); h != nil {
				href := html.UnescapeString(h[1])
				if strings.HasPrefix(href, "/") {
					href = strings.TrimRight(base, "/") + href
				}
				if y, d, ok := puzzleLink(href, base); ok {
					// Another puzzle: the dashboard's own day page.
					return fmt.Sprintf(`<a href="/%d/day/%d" data-aoc-day="%d/%d">`, y, d, y, d)
				}
				if strings.HasPrefix(href, "https://") || strings.HasPrefix(href, "http://") {
					return `<a href="` + html.EscapeString(href) + `" target="_blank" rel="noopener noreferrer">`
				}
			}
			return "<a>"
		case "span":
			if t := titleAtRe.FindStringSubmatch(attrs); t != nil {
				return `<span title="` + t[1] + `">`
			}
		}
		return "<" + name + ">"
	})
}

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

// Samples suggests samples from the visible articles. Heuristic: the sample
// input is the first <pre><code> block after a mention of "example" (else the
// first block); the expected answer is the last <code><em> in the article.
//
// Part 2 reuses part 1's input: its own blocks are mostly diagrams of part
// 1's example. Measured on 2024-2025 real pages against hand-curated samples,
// reusing part 1's input matched 19 of 24 part 2 samples, part 2's own first
// block 12 (no structural feature told the two apart reliably).
func (p Page) Samples() []Sample {
	var out []Sample
	prevInput := ""
	for i, a := range p.Articles {
		if i > 1 {
			break
		}
		in := prevInput
		if in == "" {
			in = sampleInput(a)
		}
		ans := ""
		if ms := emCodeRe.FindAllStringSubmatch(a, -1); len(ms) > 0 {
			last := ms[len(ms)-1]
			ans = strings.TrimSpace(Text(last[1] + last[2]))
		}
		if in != "" {
			out = append(out, Sample{Part: i + 1, Input: in, Answer: ans})
			prevInput = in
		}
	}
	return out
}

func sampleInput(article string) string {
	blocks := preRe.FindAllStringSubmatchIndex(article, -1)
	if len(blocks) == 0 {
		return ""
	}
	pick := blocks[0]
	if loc := exampleRe.FindStringIndex(article); loc != nil {
		for _, b := range blocks {
			if b[0] > loc[0] {
				pick = b
				break
			}
		}
	}
	in := Text(article[pick[2]:pick[3]])
	if !strings.HasSuffix(in, "\n") {
		in += "\n"
	}
	return in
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

package profile

import (
	"fmt"
	"html"
	"sort"
	"strings"
)

// Flame graph layout.
const (
	flameWidth  = 1200.0 // px, the whole graph
	flamePad    = 10.0
	flameRow    = 18.0 // px per stack level
	flameGap    = 2.0  // surface gap between neighbours and rows
	flameChar   = 6.6  // px per character of the 11px monospace labels
	flameMinPx  = 0.6  // narrower frames (and what they call) are left out
	flameHeader = 46.0 // title and legend
)

// Colours by frame kind (the validated default categorical order: blue,
// orange, aqua), labels in white; the root is neutral.
var flameFill = map[string]string{KindOwn: "#257de0", KindRuntime: "#f47230", KindOther: "#00a888", KindHarness: "#666666", "root": "#666666"}

type node struct {
	name     string
	value    int64
	children map[string]*node
}

func (n *node) child(name string) *node {
	if n.children == nil {
		n.children = map[string]*node{}
	}
	c := n.children[name]
	if c == nil {
		c = &node{name: name}
		n.children[name] = c
	}
	return c
}

func (n *node) sorted() []*node {
	out := make([]*node, 0, len(n.children))
	for _, c := range n.children {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name }) // flame graphs order by name, not weight
	return out
}

func (n *node) depth() int {
	d := 0
	for _, c := range n.children {
		d = max(d, c.depth())
	}
	return d + 1
}

// Flame renders traces as a self-contained SVG flame graph: the root at
// the bottom, callers below callees, width by value; each frame has a
// tooltip (<title>), no script. unit formats values ("" for counts).
func Flame(tr *Traces, code Code, title string, format func(int64) string) []byte {
	root := &node{name: "all"}
	if tr != nil {
		for _, t := range tr.Traces {
			if t.Value <= 0 {
				continue
			}
			root.value += t.Value
			n := root
			for _, f := range t.Frames {
				n = n.child(f)
				n.value += t.Value
			}
		}
	}
	depth := root.depth()
	height := flameHeader + float64(depth)*flameRow + flamePad
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.0f %.0f" font-family="ui-monospace, SFMono-Regular, Menlo, Consolas, monospace" font-size="11">`+"\n",
		flameWidth, height, flameWidth, height)
	fmt.Fprintf(&b, `<rect width="100%%" height="100%%" fill="#ffffff"/>`+"\n")
	fmt.Fprintf(&b, `<text x="%.0f" y="20" font-size="14" fill="#191919">%s</text>`+"\n", flamePad, html.EscapeString(title))
	// Legend: identity is never colour alone (the tooltip names the kind too).
	x := flamePad
	for _, k := range []struct{ kind, label string }{{KindOwn, "your code"}, {KindOther, "standard library and other modules"}, {KindRuntime, "Go runtime"}, {KindHarness, "aoc harness"}} {
		fmt.Fprintf(&b, `<rect x="%.0f" y="30" width="10" height="10" rx="2" fill="%s"/><text x="%.0f" y="39" fill="#666666">%s</text>`+"\n", x, flameFill[k.kind], x+14, k.label)
		x += 14 + float64(len(k.label))*flameChar + 18
	}
	if root.value == 0 {
		fmt.Fprintf(&b, `<text x="%.0f" y="%.0f" fill="#666666">no samples</text>`+"\n", flamePad, flameHeader+14)
		b.WriteString("</svg>\n")
		return []byte(b.String())
	}
	scale := (flameWidth - 2*flamePad) / float64(root.value)
	var draw func(n *node, x float64, level int)
	draw = func(n *node, x float64, level int) {
		w := float64(n.value) * scale
		if w < flameMinPx {
			return
		}
		y := height - flamePad - float64(level+1)*flameRow
		kind := "root"
		if level > 0 {
			kind = code.Kind(n.name)
		}
		label := n.name
		if level > 0 {
			label = code.Display(n.name)
			if kind == KindHarness && n.name != "main.main" {
				label = "aoc harness"
			}
		}
		tip := fmt.Sprintf("%s\n%s (%s)", n.name, format(n.value), pct(float64(n.value)/float64(root.value)))
		if level > 0 {
			tip += "\n" + map[string]string{KindOwn: "your code", KindRuntime: "Go runtime", KindOther: "standard library or another module", KindHarness: "aoc harness (the loop around solve)"}[kind]
		}
		fmt.Fprintf(&b, `<g><title>%s</title><rect x="%.2f" y="%.1f" width="%.2f" height="%.1f" rx="2" fill="%s"/>`,
			html.EscapeString(tip), x, y, max(w-flameGap, 0.5), flameRow-flameGap, flameFill[kind])
		if chars := int((w - 6) / flameChar); chars >= 3 {
			if len([]rune(label)) > chars {
				label = string([]rune(label)[:chars-1]) + "…"
			}
			fmt.Fprintf(&b, `<text x="%.2f" y="%.1f" fill="#ffffff">%s</text>`, x+3, y+flameRow-flameGap-4, html.EscapeString(label))
		}
		b.WriteString("</g>\n")
		cx := x
		for _, c := range n.sorted() {
			draw(c, cx, level+1)
			cx += float64(c.value) * scale
		}
	}
	draw(root, flamePad, 0)
	b.WriteString("</svg>\n")
	return []byte(b.String())
}

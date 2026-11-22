package tui

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Page is the frame every widget draws in.
type Page struct {
	Title   string   // top left, bold
	Right   string   // top right, dim (e.g. "step 2 of 7")
	Heading string   // what is asked
	Help    string   // explanation, dim, wrapped
	Done    []string // earlier answers, shown under a rule
}

// Nav says how a widget ended.
type Nav int

// Navigation results.
const (
	NavNext Nav = iota // confirmed (enter)
	NavBack            // esc: back to the previous step / the list
)

// Option is one choice.
type Option struct {
	Value, Label, Help string
}

type frame struct {
	b        strings.Builder
	lines    int
	w        int
	cur      [2]int
	hasCur   bool
	errLine  string
	keysLine string
}

func (f *frame) line(s string) {
	f.b.WriteString(s)
	f.b.WriteByte('\n')
	f.lines++
}

// render lays out the page around body lines; cursorAt marks the body line
// (and column) for the cursor, or -1.
func render(t Terminal, st Style, p Page, body []string, errText, keys string, cursorLine, cursorCol int) {
	w, h := t.Size()
	inner := w - 2
	if inner < 20 {
		inner = 20
	}
	var f frame
	title := " " + st.Bold(Truncate(p.Title, inner))
	// Body lines never wrap: a wrapped line would push the frame off the
	// screen and the next redraw would land on top of it.
	for i, l := range body {
		body[i] = Truncate(l, w-1)
	}
	if p.Right != "" {
		pad := w - 1 - Width(title) - utf8.RuneCountInString(p.Right)
		if pad < 2 {
			pad = 2
		}
		title += strings.Repeat(" ", pad) + st.Dim(p.Right)
	}
	f.line(title)
	f.line("")
	if p.Heading != "" {
		f.line(" " + st.Bold(st.Cyan(p.Heading)))
	}
	for _, l := range Wrap(p.Help, inner-1) {
		if l != "" || p.Help != "" {
			f.line(" " + st.Dim(l))
		}
	}
	if p.Heading != "" || p.Help != "" {
		f.line("")
	}
	bodyStart := f.lines
	for _, l := range body {
		f.line(l)
	}
	f.line("")
	if errText != "" {
		f.line(" " + st.Red("✗ "+Truncate(errText, inner-3)))
	}
	f.line(" " + st.Dim(Truncate(keys, inner)))
	if len(p.Done) > 0 && f.lines+2 < h {
		f.line(" " + st.Dim(strings.Repeat("─", min(inner, 60))))
		for _, d := range p.Done {
			if f.lines >= h-1 {
				break
			}
			f.line(" " + Truncate(d, inner))
		}
	}
	row := -1
	if cursorLine >= 0 {
		row = bodyStart + cursorLine
	}
	t.Draw(strings.TrimSuffix(f.b.String(), "\n"), row, cursorCol)
}

// Select asks for one of the options (cur is the preselected value).
func Select(t Terminal, st Style, p Page, opts []Option, cur string) (string, Nav, error) {
	i := 0
	for j, o := range opts {
		if o.Value == cur {
			i = j
		}
	}
	labelW := 0
	for _, o := range opts {
		labelW = max(labelW, utf8.RuneCountInString(o.Label))
	}
	for {
		w, _ := t.Size()
		var body []string
		for j, o := range opts {
			label := o.Label + strings.Repeat(" ", labelW-utf8.RuneCountInString(o.Label))
			help := Truncate(o.Help, w-labelW-9)
			if j == i {
				body = append(body, "   "+st.Green("›")+" "+st.Bold(label)+"  "+help)
			} else {
				body = append(body, "     "+label+"  "+st.Dim(help))
			}
		}
		render(t, st, p, body, "", "↑/↓ choose · enter confirm · esc back · ctrl-c quit", -1, 0)
		k, err := t.Next()
		if err != nil {
			return "", NavBack, err
		}
		switch {
		case k.Kind == KeyUp || (k.Kind == KeyRune && k.Rune == 'k'):
			i = (i + len(opts) - 1) % len(opts)
		case k.Kind == KeyDown || k.Kind == KeyTab || (k.Kind == KeyRune && k.Rune == 'j'):
			i = (i + 1) % len(opts)
		case k.Kind == KeyEnter:
			return opts[i].Value, NavNext, nil
		case k.Kind == KeyEsc:
			return cur, NavBack, nil
		}
	}
}

// InputOptions configure Input.
type InputOptions struct {
	Value       string
	Secret      bool // never shown; the length is
	Placeholder string
	Validate    func(string) error
}

// Input asks for a line of text (or a secret).
func Input(t Terminal, st Style, p Page, o InputOptions) (string, Nav, error) {
	val := []rune(o.Value)
	pos := len(val)
	errText := ""
	for {
		w, _ := t.Size()
		field := w - 7
		var shown string
		col := 5
		switch {
		case o.Secret && len(val) == 0:
			shown = st.Dim(o.Placeholder)
		case o.Secret:
			shown = st.Dim(fmt.Sprintf("(hidden: %d characters)", len(val)))
		case len(val) == 0 && o.Placeholder != "":
			shown = st.Dim(o.Placeholder)
		default:
			start := 0
			if pos > field {
				start = pos - field
			}
			end := min(len(val), start+field)
			shown = string(val[start:end])
			col = 5 + pos - start
		}
		body := []string{"   " + st.Green("›") + " " + shown}
		cursor := 0
		if o.Secret {
			cursor = -1
		}
		render(t, st, p, body, errText, "enter confirm · esc back · ctrl-u clear · ctrl-c quit", cursor, col)
		k, err := t.Next()
		if err != nil {
			return "", NavBack, err
		}
		switch k.Kind {
		case KeyRune:
			val = append(val[:pos], append([]rune{k.Rune}, val[pos:]...)...)
			pos++
			errText = ""
		case KeyPaste:
			r := []rune(strings.TrimRight(k.Text, "\r\n"))
			val = append(val[:pos], append(r, val[pos:]...)...)
			pos += len(r)
			errText = ""
		case KeyBackspace:
			if pos > 0 {
				val = append(val[:pos-1], val[pos:]...)
				pos--
			}
		case KeyDelete:
			if pos < len(val) {
				val = append(val[:pos], val[pos+1:]...)
			}
		case KeyLeft:
			pos = max(0, pos-1)
		case KeyRight:
			pos = min(len(val), pos+1)
		case KeyHome:
			pos = 0
		case KeyEnd:
			pos = len(val)
		case KeyCtrlU:
			val, pos = nil, 0
		case KeyEsc:
			return o.Value, NavBack, nil
		case KeyEnter:
			v := strings.TrimSpace(string(val))
			if o.Validate != nil {
				if err := o.Validate(v); err != nil {
					errText = err.Error()
					continue
				}
			}
			return v, NavNext, nil
		}
	}
}

// Row is one line of a List.
type Row struct {
	Label  string
	Value  string
	Status string // dim, after the value
	Header bool   // a section heading (not selectable)
}

// ListAction is what the person did in a List.
type ListAction struct {
	Kind  ListKind
	Index int  // the selected row
	Rune  rune // ListKey: which key
}

// ListKind is the kind of ListAction.
type ListKind int

// List actions.
const (
	ListEdit ListKind = iota
	ListKey           // one of the extra keys
	ListQuit
)

// List shows rows and returns when the person picks one (enter), presses
// one of keys, or quits (q, esc).
func List(t Terminal, st Style, p Page, rows []Row, sel int, keys string, hint string) (ListAction, error) {
	labelW := 0
	for _, r := range rows {
		if !r.Header {
			labelW = max(labelW, utf8.RuneCountInString(r.Label))
		}
	}
	move := func(d int) {
		for n := 0; n < len(rows); n++ {
			sel = (sel + d + len(rows)) % len(rows)
			if !rows[sel].Header {
				return
			}
		}
	}
	if sel < 0 || sel >= len(rows) || rows[sel].Header {
		sel = 0
		if len(rows) > 0 && rows[0].Header {
			move(1)
		}
	}
	for {
		w, _ := t.Size()
		var body []string
		for i, r := range rows {
			if r.Header {
				if i > 0 {
					body = append(body, "")
				}
				body = append(body, "   "+st.Dim(strings.ToUpper(r.Label)))
				continue
			}
			label := r.Label + strings.Repeat(" ", labelW-utf8.RuneCountInString(r.Label))
			room := w - labelW - 10
			val := Truncate(r.Value, room)
			status := ""
			if r.Status != "" && room-utf8.RuneCountInString(val) > 6 {
				status = "  " + st.Dim(Truncate(r.Status, room-utf8.RuneCountInString(val)-2))
			}
			if i == sel {
				body = append(body, "   "+st.Green("›")+" "+st.Bold(label)+"  "+val+status)
			} else {
				body = append(body, "     "+label+"  "+val+status)
			}
		}
		render(t, st, p, body, "", hint, -1, 0)
		k, err := t.Next()
		if err != nil {
			return ListAction{Kind: ListQuit}, err
		}
		switch {
		case k.Kind == KeyUp || (k.Kind == KeyRune && k.Rune == 'k'):
			move(-1)
		case k.Kind == KeyDown || k.Kind == KeyTab || (k.Kind == KeyRune && k.Rune == 'j'):
			move(1)
		case k.Kind == KeyEnter:
			return ListAction{Kind: ListEdit, Index: sel}, nil
		case k.Kind == KeyEsc || (k.Kind == KeyRune && k.Rune == 'q'):
			return ListAction{Kind: ListQuit, Index: sel}, nil
		case k.Kind == KeyRune && strings.ContainsRune(keys, k.Rune):
			return ListAction{Kind: ListKey, Index: sel, Rune: k.Rune}, nil
		}
	}
}

// Show displays lines until a key is pressed (results, errors).
func Show(t Terminal, st Style, p Page, lines []string, hint string) error {
	for {
		render(t, st, p, lines, "", hint, -1, 0)
		k, err := t.Next()
		if err != nil {
			return err
		}
		if k.Kind != KeyResize {
			return nil
		}
	}
}

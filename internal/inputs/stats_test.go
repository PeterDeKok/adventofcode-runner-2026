package inputs

import (
	"reflect"
	"strings"
	"testing"
)

func hasTrap(st Stats, sub string) bool {
	for _, t := range st.Traps {
		if strings.Contains(t, sub) {
			return true
		}
	}
	return false
}

func TestAnalyzeGrid(t *testing.T) {
	st := Analyze("..#..\n.S...\n....E\n")
	if st.Lines != 3 || st.MinLen != 5 || st.MaxLen != 5 || st.Bytes != 18 || !st.FinalNewline {
		t.Fatalf("shape %+v", st)
	}
	if st.Grid == nil || st.Grid.W != 5 || st.Grid.H != 3 {
		t.Fatalf("grid %+v", st.Grid)
	}
	want := []RareChar{{"#", [][2]int{{2, 0}}}, {"E", [][2]int{{4, 2}}}, {"S", [][2]int{{1, 1}}}}
	if !reflect.DeepEqual(st.Grid.Rare, want) {
		t.Fatalf("rare %+v", st.Grid.Rare)
	}
	if st.Chars[0] != (CharCount{".", 12}) || len(st.Chars) != 4 {
		t.Fatalf("chars %+v", st.Chars)
	}
	if len(st.Traps) != 0 || st.Sections != nil || st.Numbers != nil {
		t.Fatalf("%+v", st)
	}
}

func TestAnalyzeSectionsAndNumbers(t *testing.T) {
	text := "seeds: 79 14 -3\n\na-b map:\n50 98 2\n52 50 48\n\nx=-17, y=3-5\n12345678901234567890123\n"
	st := Analyze(text)
	if st.Sections == nil || st.Sections.Count != 3 {
		t.Fatalf("sections %+v", st.Sections)
	}
	if got := st.Sections.List[1]; got != (Section{Start: 2, Lines: 3, MinLen: 7, MaxLen: 8}) {
		t.Fatalf("section 2 %+v", got)
	}
	n := st.Numbers
	// 79 14 -3 | 50 98 2 52 50 48 | -17 3 5 12345678901234567890123
	if n == nil || n.Count != 13 || n.Min != "-17" || n.Max != "12345678901234567890123" || !n.Negatives || n.MaxDigits != 23 {
		t.Fatalf("numbers %+v", n)
	}
	if st.Grid != nil {
		t.Fatal("not a grid")
	}
	// A range is not a negative number.
	if n := Analyze("1-3 a\n5-9 b\n").Numbers; n.Negatives || n.Min != "1" || n.Count != 4 {
		t.Fatalf("ranges %+v", n)
	}
}

func TestAnalyzeTraps(t *testing.T) {
	st := Analyze("ab\tc\r\nxy \r\nééé")
	for _, want := range []string{"tabs", "CRLF line endings (2 lines)", "1 line ends in spaces", "3 non-ASCII", "no final newline"} {
		if !hasTrap(st, want) {
			t.Errorf("trap %q missing: %q", want, st.Traps)
		}
	}
	if st.Lines != 3 || st.MaxLen != 4 || st.MinLen != 3 || st.FinalNewline {
		t.Fatalf("shape %+v", st)
	}
	uneven := Analyze("#####\n#...#\n#..#\n#...#\n#####\n")
	if !hasTrap(uneven, "grid-like but uneven: 1 line is not 5 long") || uneven.Grid != nil {
		t.Fatalf("uneven %q %+v", uneven.Traps, uneven.Grid)
	}
	// A grid then a list (blank-separated) is not uneven.
	if st := Analyze("#####\n#...#\n#####\n\n<<>>\n"); hasTrap(st, "uneven") {
		t.Fatalf("%q", st.Traps)
	}
	if st := Analyze("\na\nb\n\n\n"); !hasTrap(st, "ends with 2 blank lines") || !hasTrap(st, "starts with a blank line") {
		t.Fatalf("%q", st.Traps)
	}
	if st := Analyze("a\rb\n"); !hasTrap(st, "lone \\r") {
		t.Fatalf("%q", st.Traps)
	}
	if st := Analyze(""); st.Lines != 0 || len(st.Traps) != 0 {
		t.Fatalf("empty %+v", st)
	}
}

func TestSlice(t *testing.T) {
	long := strings.Repeat("é", MaxLineView+7)
	text := "one\r\n" + long + "\nthree\nfour\n"
	got, total := Slice(text, 0, 2)
	if total != 4 || len(got) != 2 {
		t.Fatalf("%d %+v", total, got)
	}
	if got[0] != (Line{N: 1, Text: "one", Len: 3}) {
		t.Fatalf("%+v", got[0])
	}
	if !got[1].Cut || got[1].Len != MaxLineView+7 || got[1].Text != strings.Repeat("é", MaxLineView) {
		t.Fatalf("cut line %+v", got[1].Len)
	}
	got, _ = Slice(text, 2, 50)
	if len(got) != 2 || got[0].N != 3 || got[1].Text != "four" {
		t.Fatalf("%+v", got)
	}
	if got, _ = Slice(text, 9, 50); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

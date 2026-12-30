package excalidraw

import "testing"

func TestMetrics(t *testing.T) {
	if w := TextWidth("ab", 20); w != 24 { // wide glyphs: 0.6 em
		t.Errorf("TextWidth(ab) = %v", w)
	}
	if w := TextWidth("a b", 20); w != 30 { // space: 0.3 em
		t.Errorf("TextWidth(a b) = %v", w)
	}
	if w := TextWidth("i.", 20); w != 12 { // narrow glyphs: 0.3 em
		t.Errorf("TextWidth(i.) = %v", w)
	}
	if w := TextWidth("中", 20); w != 20 { // wide scripts: 1 em
		t.Errorf("TextWidth(中) = %v", w)
	}
	if got := Wrap("aaa bbb ccc", 60, 20); got != "aaa\nbbb\nccc" {
		t.Errorf("Wrap = %q", got)
	}
	if got := Wrap("aaaaaaaa b", 60, 20); got != "aaaaa\naaa\nb" { // a word longer than the line is broken
		t.Errorf("Wrap long word = %q", got)
	}
	if got := Wrap("a\nbb cc", 60, 20); got != "a\nbb cc" { // a break already there stays
		t.Errorf("Wrap keeps breaks = %q", got)
	}
	if got := Wrap("a\nbbb ccc", 60, 20); got != "a\nbbb\nccc" { // and each of its lines wraps on its own
		t.Errorf("Wrap after a break = %q", got)
	}
	if got := Wrap("ab", 1, 20); got != "a\nb" { // a glyph wider than the line stands alone
		t.Errorf("Wrap narrow line = %q", got)
	}
	if w, h := TextSize("a\nbb", 20, 5); w != 24 || h != 50 { // 2 lines × 20 × 1.25
		t.Errorf("TextSize = %v %v", w, h)
	}
	for _, c := range []struct {
		family int
		want   float64
	}{{1, 1.25}, {2, 1.15}, {3, 1.2}, {5, 1.25}, {9, 1.25}} { // Virgil, Helvetica, Cascadia, Excalifont, unknown
		if lh := LineHeight(c.family); lh != c.want {
			t.Errorf("LineHeight(%d) = %v, want %v", c.family, lh, c.want)
		}
	}
}

func TestWrapEdges(t *testing.T) {
	cases := []struct {
		text string
		max  float64
		want string
	}{
		{"aaaaaaaa", 60, "aaaaa\naaa"}, // a broken word ends its last piece; no empty line after it
		{"aaaaaaaa ", 60, "aaaaa\naaa"},
		{"x aaaaaaaa", 60, "x\naaaaa\naaa"},
		{"", 60, ""},
		{"\n", 60, "\n"},
		{"a\n\nb", 60, "a\n\nb"},
		{"ab", 0, "ab"}, // nothing to wrap to
		{"中", 1, "中"},   // one glyph, wider than the line
		{"aaaaaaaa", 1, "a\na\na\na\na\na\na\na"},
	}
	for _, c := range cases {
		if got := Wrap(c.text, c.max, 20); got != c.want {
			t.Errorf("Wrap(%q, %v) = %q, want %q", c.text, c.max, got, c.want)
		}
	}
}

func TestTextBox(t *testing.T) {
	cases := []struct {
		e    Element
		w, h float64
	}{
		{Element{Type: "rectangle", Text: "ab"}, 44, 45}, // text 24 × 25, plus 20
		{Element{Type: "ellipse", Text: "ab"}, 52, 53},   // text area 0.75 of the box
		{Element{Type: "diamond", Text: "ab"}, 68, 70},   // text area 0.5 of the box
		{Element{Type: "rectangle"}, 200, 100},
		{Element{Type: "text", Text: "ab"}, 24, 25},
		{Element{Type: "ellipse"}, 200, 100},                           // any shape without text
		{Element{Type: "text", Text: "a\nbb"}, 24, 50},                 // a line per break
		{Element{Type: "text", Text: "ab", FontSize: ptr(40)}, 48, 50}, // the font size sent
	}
	for _, c := range cases {
		if w, h := TextBox(c.e); w != c.w || h != c.h {
			t.Errorf("%s %q = %v %v, want %v %v", c.e.Type, c.e.Text, w, h, c.w, c.h)
		}
	}
}

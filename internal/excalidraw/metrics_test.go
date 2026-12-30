package excalidraw

import (
	"math"
	"testing"
)

func TestMetrics(t *testing.T) {
	// Excalifont's real advances, from the font's hmtx: the research's computed values, and the owner's reference drawing, which measured "testing" at 70.22 px at 20 px.
	for _, c := range []struct {
		text string
		em   float64
	}{
		{"The quick brown fox jumps over the lazy dog", 22.016},
		{"Architecture Diagram", 10.253},
		{"testing", 3.511},
		{" ", 0.400}, {"W", 0.786}, {"i", 0.244}, {"é", 0.551},
		{"中", 1},   // a wide script: the fallback is a full em
		{"§", 0.6}, // not in the font's Latin-1: the fallback is 0.6 em
	} {
		if w := TextWidth(c.text, 1); w != c.em {
			t.Errorf("TextWidth(%q, 1) = %v, want %v", c.text, w, c.em)
		}
	}
	if w := TextWidth("testing", 20); w != 70.22 {
		t.Errorf("TextWidth(testing, 20) = %v, want 70.22", w)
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
	if w, h := TextSize("a\nbb", 20, 5); w != 22.2 || h != 50 { // the wider line, bb; 2 lines × 20 × 1.25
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
		{Element{Type: "rectangle", Text: "ab"}, 120, 60},          // 42.62 × 45, to the least a label needs
		{Element{Type: "ellipse", Text: "ab"}, 120, 64},            // the text plus 20, times √2: 60 × 64
		{Element{Type: "diamond", Text: "ab"}, 120, 90},            // the text plus 20, twice: 85 × 90
		{Element{Type: "rectangle", Text: "Do the work"}, 142, 60}, // 121.5 + 20 wide, 25 + 20 high
		{Element{Type: "rectangle"}, 200, 100},
		{Element{Type: "ellipse"}, 200, 100},                           // any shape without text
		{Element{Type: "text", Text: "ab"}, 60, 25},                    // 22.62 × 25, to the least a text needs
		{Element{Type: "text", Text: "a\nbb"}, 60, 50},                 // a line per break
		{Element{Type: "text", Text: "ab", FontSize: ptr(40)}, 60, 50}, // the font size sent
	}
	for _, c := range cases {
		if w, h := TextBox(c.e); w != c.w || h != c.h {
			t.Errorf("%s %q = %v %v, want %v %v", c.e.Type, c.e.Text, w, h, c.w, c.h)
		}
	}
}

// A box sized for its text holds it: the width the plugin lets a bound text
// use, getBoundTextMaxWidth, is at least the text's width.
func TestTextBoxHoldsItsText(t *testing.T) {
	for _, c := range []struct {
		e    Element
		want float64
	}{
		{Element{Type: "rectangle", Text: "Start"}, 120},
		{Element{Type: "ellipse", Text: "Start"}, 120},
		{Element{Type: "diamond", Text: "Valid?"}, 148},
		{Element{Type: "rectangle", Text: "Database", FontSize: ptr(16.0)}, 120}, // 75.14 wide at 16 px
		{Element{Type: "ellipse", Text: "Database", FontSize: ptr(16.0)}, 135},
		{Element{Type: "diamond", Text: "Database", FontSize: ptr(16.0)}, 190},
	} {
		w, h := TextBox(c.e)
		if w != c.want || w < 120 || h < 60 {
			t.Errorf("%s %q = %v %v, want width %v and no less than 120 × 60", c.e.Type, c.e.Text, w, h, c.want)
		}
		usable := w - 10
		switch c.e.Type {
		case "ellipse":
			usable = math.Round(w/2*math.Sqrt2) - 10
		case "diamond":
			usable = math.Round(w/2) - 10
		}
		if text := TextWidth(c.e.Text, fontSize(c.e)); usable < text {
			t.Errorf("%s %q: %.0f wide leaves %.0f for %.2f of text", c.e.Type, c.e.Text, w, usable, text)
		}
	}
}

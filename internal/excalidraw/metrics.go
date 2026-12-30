package excalidraw

import (
	"math"
	"strings"
)

// The font a new element is sized for when the agent sends no fontSize: the
// plugin's default, Excalifont at 20 pixels. The vocabulary has no font of
// its own.
const (
	defaultFontFamily = 5
	defaultFontSize   = 20
)

// LineHeight is the height of one line of Excalidraw's font family, in
// multiples of its font size: what Excalidraw gives Virgil (1), Helvetica
// (2), Cascadia (3) and Excalifont (5). A family it does not know takes
// Excalifont's.
func LineHeight(family int) float64 {
	switch family {
	case 2:
		return 1.15
	case 3:
		return 1.2
	}
	return 1.25
}

// runeTenths is a rune's width in tenths of an em. The server has no font to
// measure with, so this is an estimate: the space and the narrow glyphs
// `iljtfr.,:;'|!()` count at 0.3 em, the wide scripts, from the CJK radicals
// at U+2E80 up, at a full em, everything else at 0.6 em. Whether a box fits
// its text is checked in the plugin, not here.
func runeTenths(r rune) int {
	switch {
	case r == ' ' || strings.ContainsRune("iljtfr.,:;'|!()", r):
		return 3
	case r > 0x2E80:
		return 10
	}
	return 6
}

// emWidth is tenths of an em at fontSize, in pixels. Counting in tenths and
// multiplying once keeps a width exact, so that a line fits the box it sized
// without a rounding error to tip it over.
func emWidth(tenths int, fontSize float64) float64 {
	return float64(tenths) * fontSize / 10
}

// TextWidth estimates the width of s at fontSize: the widths of its runes in
// em, times fontSize.
func TextWidth(s string, fontSize float64) float64 {
	tenths := 0
	for _, r := range s {
		tenths += runeTenths(r)
	}
	return emWidth(tenths, fontSize)
}

// Wrap breaks text into lines no wider than maxWidth at fontSize. The line
// breaks text already has stay; each of its lines takes as many words as fit,
// and a word wider than a line is cut into pieces that fit, each on a line of
// its own. Excalidraw draws the breaks stored in a file, so the text is
// wrapped to its box before it is stored. A maxWidth of nothing leaves text
// as it is.
func Wrap(text string, maxWidth, fontSize float64) string {
	if maxWidth <= 0 {
		return text
	}
	space := TextWidth(" ", fontSize)
	var lines []string
	for _, para := range strings.Split(text, "\n") {
		start := len(lines)
		line, width := "", 0.0
		for _, word := range strings.Split(para, " ") {
			w := TextWidth(word, fontSize)
			if w > maxWidth {
				if line != "" {
					lines = append(lines, line)
				}
				lines = append(lines, breakWord(word, maxWidth, fontSize)...)
				line, width = "", 0
				continue
			}
			if line != "" && width+space+w > maxWidth {
				lines = append(lines, line)
				line, width = "", 0
			}
			if line != "" {
				line += " "
				width += space
			}
			line, width = line+word, width+w
		}
		// A line left empty by a broken word is no line; an empty paragraph is one.
		if line != "" || len(lines) == start {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// breakWord cuts word, wider than a line, into pieces no wider than maxWidth.
// A rune wider than that stands alone, so that it always ends.
func breakWord(word string, maxWidth, fontSize float64) []string {
	var pieces []string
	runes := []rune(word)
	for len(runes) > 0 {
		tenths, n := runeTenths(runes[0]), 1
		for n < len(runes) {
			wider := tenths + runeTenths(runes[n])
			if emWidth(wider, fontSize) > maxWidth {
				break
			}
			tenths, n = wider, n+1
		}
		pieces = append(pieces, string(runes[:n]))
		runes = runes[n:]
	}
	return pieces
}

// TextSize is the width of the widest line of text and the height of all its
// lines at fontSize in the font family; a line is fontSize × LineHeight
// high.
func TextSize(text string, fontSize float64, family int) (width, height float64) {
	lines := strings.Split(text, "\n")
	for _, line := range lines {
		width = max(width, TextWidth(line, fontSize))
	}
	return width, float64(len(lines)) * fontSize * LineHeight(family)
}

// textArea is the share of a shape's width and height that its text may
// fill: all of a rectangle, three quarters of an ellipse and half of a
// diamond, an estimate of what stays inside the curved and slanted edges.
// Any other type is sized as a rectangle is.
func textArea(shape string) float64 {
	switch shape {
	case "ellipse":
		return 0.75
	case "diamond":
		return 0.5
	}
	return 1
}

// TextBox is the size of the box a new shape or text element needs, in whole
// pixels. A shape without text is 200 × 100. One with text takes the size of
// its text divided by the share of the box textArea lets it fill, and 20
// pixels of padding on each axis. A text element is the size of its text.
func TextBox(e Element) (width, height float64) {
	if e.Type != "text" && e.Text == "" {
		return 200, 100
	}
	size := float64(defaultFontSize)
	if e.FontSize != nil {
		size = *e.FontSize
	}
	w, h := TextSize(e.Text, size, defaultFontFamily)
	if e.Type != "text" {
		area := textArea(e.Type)
		w, h = w/area+20, h/area+20
	}
	return math.Round(w), math.Round(h)
}

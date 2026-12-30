package excalidraw

import (
	"math"
	"strings"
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

// emThousandths is r's advance in Excalidraw's default font, in thousandths
// of an em: Excalifont's where the font has the code point, else a full em
// for the wide scripts from U+1100, which print square, and 0.6 em for
// anything else, the rule of the headless renderer yctimlin's MCP measures
// with, where the canvas Excalidraw measures with is not at hand.
func emThousandths(r rune) int {
	if em, ok := excalifont[r]; ok {
		return em
	}
	if r >= 0x1100 {
		return 1000
	}
	return 600
}

// TextWidth is the width of s at fontSize: the advances of its runes in
// Excalifont, in em, times fontSize. Summed in thousandths of an em and
// multiplied once, a width stays exact, so that a line fits the box it sized
// without a rounding error to tip it over.
func TextWidth(s string, fontSize float64) float64 {
	thousandths := 0
	for _, r := range s {
		thousandths += emThousandths(r)
	}
	return float64(thousandths) * fontSize / 1000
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
		width, n := emThousandths(runes[0]), 1
		for n < len(runes) {
			wider := width + emThousandths(runes[n])
			if float64(wider)*fontSize/1000 > maxWidth {
				break
			}
			width, n = wider, n+1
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

// TextBox is the size of the box a new shape or text element needs, in whole
// pixels. A shape without text is 200 × 100. One with text takes its text's
// size by Excalidraw's own growth of a container to its label,
// computeContainerDimensionForBoundText, with 10 pixels of padding on a side
// where the editor gives 5: a rectangle the text plus the padding, an ellipse
// that times √2, the largest rectangle inscribed in an ellipse, and a diamond
// twice that; and never less than 120 × 60, which a label needs to breathe. A
// text element is the size of its text, 60 × 25 at the least.
func TextBox(e Element) (width, height float64) {
	if e.Type != "text" && e.Text == "" {
		return 200, 100
	}
	size := float64(DefaultFontSize)
	if e.FontSize != nil {
		size = *e.FontSize
	}
	w, h := TextSize(e.Text, size, DefaultFontFamily)
	if e.Type == "text" {
		return math.Round(max(w, 60)), math.Round(max(h, 25))
	}
	w, h = w+20, h+20
	switch e.Type {
	case "ellipse":
		w, h = math.Round(w*math.Sqrt2), math.Round(h*math.Sqrt2)
	case "diamond":
		w, h = 2*w, 2*h
	}
	return math.Round(max(w, 120)), math.Round(max(h, 60))
}

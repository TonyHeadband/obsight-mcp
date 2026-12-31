package excalidraw

import (
	"slices"
	"strings"
	"unicode"
)

// brokenWord is the word of originalText that the wrapping stored in text
// broke mid-way, and the part of it before the break, as the official
// checker's findBrokenWord finds it. Excalidraw wraps into text and keeps the
// input in originalText, breaking a word only when it is wider than the box;
// a break at whitespace, after a hyphen or a dash, or around a CJK character
// is regular wrapping. ok is false when the two agree, or disagree about more
// than whitespace, an edit that left originalText stale.
func brokenWord(text Raw) (word, head string, ok bool) {
	original, wrapped := text.str("originalText"), text.str("text")
	if original == "" || original == wrapped || stripSpace(original) != stripSpace(wrapped) {
		return "", "", false
	}
	o, w := []rune(original), []rune(wrapped)
	i := 0
	for p := 0; p < len(w); p++ {
		if !isSpaceRune(w[p]) {
			for i < len(o) && isSpaceRune(o[i]) {
				i++
			}
			i++
			continue
		}
		runEnd := p
		for runEnd+1 < len(w) && isSpaceRune(w[runEnd+1]) {
			runEnd++
		}
		run := w[p : runEnd+1]
		p = runEnd
		if i >= len(o) || isSpaceRune(o[i]) {
			for i < len(o) && isSpaceRune(o[i]) {
				i++
			}
			continue
		}
		before := rune(0)
		if i > 0 {
			before = o[i-1]
		}
		if slices.Contains(run, '\n') && !isBreakAfter(before) && !isCJK(before) && !isCJK(o[i]) {
			start := i
			for start > 0 && !isSpaceRune(o[start-1]) {
				start--
			}
			end := i
			for end < len(o) && !isSpaceRune(o[end]) {
				end++
			}
			return string(o[start:end]), string(o[start:i]), true
		}
	}
	return "", "", false
}

// isSpaceRune is r in the whitespace the wrapping may break at.
func isSpaceRune(r rune) bool { return unicode.IsSpace(r) }

// stripSpace is s with every whitespace rune taken out.
func stripSpace(s string) string {
	return strings.Map(func(r rune) rune {
		if isSpaceRune(r) {
			return -1
		}
		return r
	}, s)
}

// isBreakAfter is r a hyphen or a dash the wrapping may break after, the
// official checker's BREAK_AFTER.
func isBreakAfter(r rune) bool {
	return r == '-' || r >= 0x2010 && r <= 0x2014 || r == 0x2212
}

// isCJK is r a Hangul, CJK or full-width character the wrapping may break
// around, the official checker's CJK.
func isCJK(r rune) bool {
	return r >= 0x1100 && r <= 0x11ff ||
		r >= 0x2e80 && r <= 0x9fff ||
		r >= 0xac00 && r <= 0xd7af ||
		r >= 0xf900 && r <= 0xfaff ||
		r >= 0xff00 && r <= 0xffef
}

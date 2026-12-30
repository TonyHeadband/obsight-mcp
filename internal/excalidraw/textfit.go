package excalidraw

import "math"

// setFontSize sets a text's font size with the line height of its family.
func setFontSize(text Raw, size float64) {
	family, _ := text.number("fontFamily")
	text["fontSize"] = size
	text["lineHeight"] = LineHeight(int(family))
}

// fitText lays a text element out again: its originalText wrapped to
// maxWidth, the element sized to its lines, and placed in its container by
// its alignment, or on the middle of a connector. A text that stands alone
// has no container and wraps only to the maxWidth given it.
func fitText(container, text Raw, maxWidth float64) {
	size, _ := text.number("fontSize")
	family, _ := text.number("fontFamily")
	if container != nil {
		w, _ := container.number("width")
		maxWidth = textWidth(container.str("type"), w, size)
	}
	wrapped := Wrap(text.str("originalText"), maxWidth, size)
	text["text"] = wrapped
	text["width"], text["height"] = TextSize(wrapped, size, int(family))
	if container != nil {
		text["x"], text["y"] = textPosition(container, text)
	}
}

// textPosition is where a container's text sits, by Excalidraw's rule: a
// shape's within the shape's text area, by the text's own alignment; a
// connector's label on the middle of its first and last points.
func textPosition(container, text Raw) (x, y float64) {
	cx, _ := container.number("x")
	cy, _ := container.number("y")
	tw, _ := text.number("width")
	th, _ := text.number("height")
	typ := container.str("type")
	if isConnector(typ) {
		from, to := container.point(false), container.point(true)
		return (from.X+to.X)/2 - tw/2, (from.Y+to.Y)/2 - th/2
	}
	w, _ := container.number("width")
	h, _ := container.number("height")
	size, _ := text.number("fontSize")
	ox, oy := cx+5, cy+5
	switch typ {
	case "ellipse":
		ox += w / 2 * (1 - math.Sqrt2/2)
		oy += h / 2 * (1 - math.Sqrt2/2)
	case "diamond":
		ox += w / 4
		oy += h / 4
	}
	maxW, maxH := textWidth(typ, w, size), textHeight(typ, h)
	switch text.str("verticalAlign") {
	case "top":
		y = oy
	case "bottom":
		y = oy + maxH - th
	default:
		y = oy + maxH/2 - th/2
	}
	switch text.str("textAlign") {
	case "left":
		x = ox
	case "right":
		x = ox + maxW - tw
	default:
		x = ox + maxW/2 - tw/2
	}
	return x, y
}

// textWidth is how wide the text of a container may be, as Excalidraw's
// getBoundTextMaxWidth has it: the width the plugin re-wraps a bound text to
// when it loads a file, so the breaks stored here are the ones it draws. A
// shape's text keeps 5 pixels off each side, less inside an ellipse or a
// diamond; an arrow's label takes a share of the arrow's length, and never
// less than what a few words need.
func textWidth(typ string, w, fontSize float64) float64 {
	switch typ {
	case "arrow", "line":
		return max(0.7*w, 11*fontSize)
	case "ellipse":
		return math.Round(w/2*math.Sqrt2) - 10
	case "diamond":
		return math.Round(w/2) - 10
	}
	return w - 10
}

// textHeight is textWidth's for the height, of a shape.
func textHeight(typ string, h float64) float64 {
	switch typ {
	case "ellipse":
		return math.Round(h/2*math.Sqrt2) - 10
	case "diamond":
		return math.Round(h/2) - 10
	}
	return h - 10
}

// wrapWidth is the width the text of e wraps to: nothing unless a width was
// given, then the width of a text element, or the text area of a shape.
func wrapWidth(e Element) float64 {
	if e.Width == nil {
		return 0
	}
	if e.Type == "text" {
		return *e.Width
	}
	return textWidth(e.Type, *e.Width, fontSize(e))
}

// fontSize is e's font size, the default when none was given.
func fontSize(e Element) float64 {
	if e.FontSize != nil {
		return *e.FontSize
	}
	return DefaultFontSize
}

// colourHex is a colour of the vocabulary as the plugin stores it, black
// when none was given; fillHex the same for a fill, transparent for none.
func colourHex(name string) string {
	if name == "" {
		return Palette["black"]
	}
	hex, _ := HexColor(name)
	return hex
}

func fillHex(name string) string {
	if name == "" || name == "none" {
		return "transparent"
	}
	hex, _ := HexColor(name)
	return hex
}

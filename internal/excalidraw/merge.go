package excalidraw

// merge writes the fields sent for a stored element onto its copy, and
// nothing else: what the vocabulary does not cover is the person's. full is
// the element the sent fields and the stored ones make.
func (b *builder) merge(sent, full Element) {
	id := sent.ID
	raw := b.raw[id]
	b.edited[id] = true
	ox, _ := raw.number("x")
	oy, _ := raw.number("y")
	ow, _ := raw.number("width")
	oh, _ := raw.number("height")

	if sent.Color != "" {
		stroke := raw.str("strokeColor")
		raw["strokeColor"], _ = HexColor(sent.Color)
		// A bound text that shared the container's colour, as one built with
		// it does, takes the new colour with it; one the person coloured
		// their own keeps it.
		for _, text := range b.texts[id] {
			if text.str("strokeColor") == stroke {
				text["strokeColor"] = raw["strokeColor"]
			}
		}
	}
	if sent.Fill != "" {
		raw["backgroundColor"] = fillHex(sent.Fill)
	}
	if sent.Stroke != "" {
		raw["strokeStyle"] = sent.Stroke
	}
	if sent.Group != "" && setGroup(raw, b.groupID(sent.Group)) {
		for _, text := range b.texts[id] {
			text["groupIds"] = clone(raw["groupIds"])
		}
	}
	if sent.IsConnector() {
		b.mergeConnector(sent, full, raw)
		return
	}
	if sent.X != nil {
		raw["x"], raw["y"] = *full.X, *full.Y
	}
	if sent.Width != nil {
		raw["width"] = *full.Width
	}
	if sent.Height != nil {
		raw["height"] = *full.Height
	}
	x, _ := raw.number("x")
	y, _ := raw.number("y")
	w, _ := raw.number("width")
	h, _ := raw.number("height")
	if ox != x || oy != y || ow != w || oh != h {
		b.moved[id] = true
	}
	if sent.Type == "text" {
		b.mergeText(sent, full, raw)
		return
	}
	// A shape's text is laid out again when its text, font size or size is
	// sent; when only the shape moved, it moves by the same distance.
	texts := b.texts[id]
	if sent.Text != "" || sent.FontSize != nil || sent.Width != nil || sent.Height != nil {
		if len(texts) == 0 && sent.Text != "" {
			b.add(b.newText(b.newID(textIDLen), id, full.Text, fontSize(full), raw.str("strokeColor"), raw["groupIds"]), id)
			texts = b.texts[id]
		}
		for _, text := range texts {
			if sent.FontSize != nil {
				setFontSize(text, *full.FontSize)
			}
			if sent.Text != "" {
				// The plugin re-seeds a text from rawText when it loads a file: it follows originalText.
				text["originalText"], text["rawText"] = full.Text, full.Text
			}
		}
		b.refit[id] = true
	} else if b.moved[id] {
		for _, text := range texts {
			tx, _ := text.number("x")
			ty, _ := text.number("y")
			text["x"], text["y"] = tx+x-ox, ty+y-oy
		}
	}
}

// mergeConnector takes the arrowheads, route, ends, text and font size sent
// for a stored connector. An end is re-derived from the fields sent: from
// binds it to that element, from_point frees it at that point, and neither
// keeps it; a new end or a new route routes the connector again.
func (b *builder) mergeConnector(sent, full Element, raw Raw) {
	id := sent.ID
	if sent.Arrows != "" {
		setArrowheads(raw, sent.Arrows)
	}
	if sent.Route != "" && sent.Route != b.simple[id].Route {
		setRoute(raw, sent.Route)
		b.reroute[id] = true
	}
	if sent.From != "" || sent.FromPoint != nil || sent.To != "" || sent.ToPoint != nil {
		b.reroute[id] = true
	}
	if sent.Text == "" && sent.FontSize == nil {
		return
	}
	if len(b.texts[id]) == 0 && sent.Text != "" {
		b.add(b.newText(b.newID(textIDLen), id, full.Text, fontSize(full), raw.str("strokeColor"), raw["groupIds"]), id)
	}
	for _, text := range b.texts[id] {
		if sent.FontSize != nil {
			setFontSize(text, *full.FontSize)
		}
		if sent.Text != "" {
			text["originalText"], text["rawText"] = full.Text, full.Text
		}
	}
	b.refit[id] = true
}

// mergeText takes the text, font size and size sent for a stored text that
// stands alone: its text is not wrapped, the box follows it, unless a width
// is sent, which the text wraps to.
func (b *builder) mergeText(sent, full Element, raw Raw) {
	if raw.str("originalText") == "" {
		// A file the plugin wrote before originalText; rawText follows it, as it does below.
		raw["originalText"], raw["rawText"] = raw.str("text"), raw.str("text")
	}
	if sent.FontSize != nil {
		setFontSize(raw, *full.FontSize)
	}
	if sent.Text != "" {
		raw["originalText"], raw["rawText"] = full.Text, full.Text
	}
	if sent.Text == "" && sent.FontSize == nil && sent.Width == nil {
		return
	}
	w := 0.0
	if sent.Width != nil {
		w = *full.Width
	}
	fitText(nil, raw, w)
	if sent.Width != nil {
		raw["width"] = *full.Width
	}
	if sent.Height != nil {
		raw["height"] = *full.Height
	}
}

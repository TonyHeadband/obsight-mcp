package excalidraw

import "fmt"

// checkShapeOverlaps is shape_overlap: two shapes whose boxes partially
// overlap, one inside the other being intended (a lane, a card on a board).
// The official checker's further exemptions, a drawing of grouped shapes and
// a card's drop shadow, need scenes our vocabulary does not write.
func (c *checker) checkShapeOverlaps() {
	for i, a := range c.shapeList {
		aBox := c.boxes[a.str("id")]
		for _, b := range c.shapeList[i+1:] {
			bBox := c.boxes[b.str("id")]
			overlap, meet := intersectBoxes(aBox.shrink(2), bBox.shrink(2))
			if !meet || containsBox(aBox, bBox, 4) || containsBox(bBox, aBox, 4) {
				continue
			}
			c.report(a.str("id"), "warning", "shape_overlap",
				fmt.Sprintf("%s and %s partially overlap (%dx%dpx).",
					c.describe(a), c.describe(b),
					whole(overlap.x2-overlap.x1), whole(overlap.y2-overlap.y1)),
				"Move one apart, or nest one fully inside the other if that is intended.")
		}
	}
}

// checkTextOverlaps is text_overlap: two texts whose boxes meet by more than
// a speck, a text's box standing in for the ink of its lines, which the
// official checker measures out of the drawn glyphs and we do not.
func (c *checker) checkTextOverlaps() {
	var texts []Raw
	for _, raw := range c.els {
		if raw.str("type") != "text" {
			continue
		}
		if container := c.byID[raw.str("containerId")]; container != nil && isConnector(container.str("type")) {
			continue // an arrow's label is the label checks' own
		}
		texts = append(texts, raw)
	}
	for i, a := range texts {
		aBox := c.boxes[a.str("id")]
		for _, b := range texts[i+1:] {
			shared, meet := intersectBoxes(aBox, c.boxes[b.str("id")])
			if !meet || boxArea(shared) <= 4 {
				continue
			}
			aOwner, bOwner := c.ownerOf(a), c.ownerOf(b)
			c.report(aOwner.str("id"), "warning", "text_overlap",
				fmt.Sprintf("%s overlaps %s.", c.describeText(aOwner), c.describeText(bOwner)),
				"Move one apart, shorten it, or give it a wider box.")
		}
	}
}

// checkLinesThroughText is line_through_text: a connector running through a
// text. An arrow through a shape's label is that shape's arrow_through_shape,
// so of bound text only a line's way through is reported here.
func (c *checker) checkLinesThroughText() {
	var texts []Raw
	for _, raw := range c.els {
		if raw.str("type") != "text" {
			continue
		}
		if container := c.byID[raw.str("containerId")]; container != nil && isConnector(container.str("type")) {
			continue
		}
		texts = append(texts, raw)
	}
	for _, raw := range c.els {
		typ := raw.str("type")
		if !isConnector(typ) {
			continue
		}
		path := pathPoints(raw)
		if len(path) < 2 {
			continue
		}
		lineBox := c.boxes[raw.str("id")].grow(1)
		samples, _ := walkPath(path, 10, 10)
		for _, text := range texts {
			textBox := c.boxes[text.str("id")]
			if _, meet := intersectBoxes(lineBox, textBox); !meet {
				continue
			}
			id := text.str("id")
			if boundTo(raw, "startBinding") == id || boundTo(raw, "endBinding") == id {
				continue // the text is an end the connector is bound to
			}
			owner := c.byID[text.str("containerId")]
			if typ == "arrow" && owner != nil {
				continue // an arrow through a shape's label is that shape's arrow_through_shape
			}
			ink := textBox.shrink(1)
			for _, s := range samples {
				if p := s.p; p.X > ink.x1 && p.X < ink.x2 && p.Y > ink.y1 && p.Y < ink.y2 {
					fix := ", or reroute the arrow"
					if typ != "arrow" {
						fix = ", or shorten the line (skip gridlines that would cross a label)"
					}
					c.report(raw.str("id"), "warning", "line_through_text",
						fmt.Sprintf("%s runs through %s.", c.describe(raw), c.describeText(c.ownerOf(text))),
						"Move the text clear of the line"+fix+".")
					break
				}
			}
		}
	}
}

// checkAspect is diagram_aspect: a scene far wider or taller than a screen,
// everything in it drawn too small to read when it is fitted to one. The
// official checker exempts a scene that still reads at the scale its screen
// gives it; the plan drops that exemption, the scale being a property of no
// stored scene.
func (c *checker) checkAspect() {
	if len(c.els) == 0 {
		return
	}
	b := c.boxes[c.els[0].str("id")]
	for _, raw := range c.els[1:] {
		b = unionBox(b, c.boxes[raw.str("id")])
	}
	width, height := whole(b.x2-b.x1), whole(b.y2-b.y1)
	wide := width >= minDiagramAspectSize && float64(width) >= float64(height)*maxDiagramRatio
	tall := height >= minDiagramAspectSize && float64(height) >= float64(width)*maxDiagramRatio
	if !wide && !tall {
		return
	}
	too, way := "tall", "left to right"
	if wide {
		too, way = "wide", "top to bottom"
	}
	c.report("", "warning", "diagram_aspect",
		fmt.Sprintf("The drawing is %dx%dpx, too %s to read on one screen. Regenerate it %s.", width, height, too, way), "")
}

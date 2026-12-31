package excalidraw

import "fmt"

// checkTexts walks the text elements: the word their wrapping broke, the
// label that no longer fits the shape it is bound to, a label cramped against
// a box's edge, and free text lying over a shape it does not belong to.
func (c *checker) checkTexts() {
	for _, raw := range c.els {
		if raw.str("type") != "text" {
			continue
		}
		if container := c.byID[raw.str("containerId")]; container != nil {
			c.checkBoundText(raw, container)
			continue
		}
		c.checkFreeText(raw)
	}
}

// checkBoundText is the text section for a label bound to a container.
func (c *checker) checkBoundText(text, container Raw) {
	if word, head, broken := brokenWord(text); broken {
		c.report(container.str("id"), "error", "word_break",
			fmt.Sprintf("%s breaks the word %q mid-word, after %q: its box is narrower than the word. Use shorter words, a smaller fontSize, or a wider box.",
				c.describe(container), word, head), "")
	}
	if !isShape(container) {
		return // a connector's label sits on its path; the label checks take it
	}
	containerBox := c.boxes[container.str("id")]
	textBox := c.boxes[text.str("id")]
	if !containsBox(containerBox, textBox, textOverflowTolerance) {
		c.report(container.str("id"), "error", "text_overflow",
			fmt.Sprintf("The label of %s does not fit inside it. Enlarge the shape or shorten the label.",
				c.describe(container)), "")
		return
	}
	// Centred labels are exempt: the editor places them in the middle of the
	// box, never against an edge. The editor keeps aligned labels at its
	// fixed 5 px padding, so a non-centred one sits closer than the 8 px
	// that keeps text from looking cramped.
	if container.str("type") == "rectangle" &&
		(text.str("textAlign") != "center" || text.str("verticalAlign") != "middle") {
		if inset := boxInset(textBox, containerBox); inset < minTextInset {
			axis := text.str("textAlign")
			if axis == "center" {
				axis = text.str("verticalAlign")
			}
			c.report(container.str("id"), "warning", "tight_text",
				fmt.Sprintf("The %s-aligned label of %s sits %d px from the box's edge, which looks cramped.",
					axis, c.describe(container), max(0, whole(inset))),
				fmt.Sprintf("Give the label %d px or more from the edges (widen the box first if its longest word does not fit with %d px on each side), or center it.",
					textInset, minTextInset))
		}
	}
}

// checkFreeText is the text section for a text that stands alone: cramped
// against the edge of the shape it sits in, or lying over a shape it does not
// belong to. Where the official checker reports the one that starts inside
// and sticks out as text_overflow, the plan keeps text_overflow for bound
// text and reports this as text_overlap.
func (c *checker) checkFreeText(text Raw) {
	textBox := c.boxes[text.str("id")]
	if textBox.x2 <= textBox.x1 || textBox.y2 <= textBox.y1 {
		return
	}
	anchor := Point{X: textBox.x1 + 2, Y: textBox.y1 + 2}
	host, hostBox := c.smallestShapeAround(anchor)
	if host != nil && containsBox(hostBox, textBox, textOverflowTolerance) {
		if host.str("type") == "rectangle" {
			if inset := boxInset(textBox, hostBox); inset < minTextInset {
				c.report(text.str("id"), "warning", "tight_text",
					fmt.Sprintf("%s sits %d px from the edge of %s, which looks cramped.",
						c.describe(text), max(0, whole(inset)), c.describe(host)),
					fmt.Sprintf("Keep text at least %d px inside the box: move it inward, give it a narrower width, or enlarge the box.", textInset))
			}
		}
		return
	}
	for _, shape := range c.shapeList {
		shapeBox := c.boxes[shape.str("id")]
		if boxHitsShape(textBox, shape, shapeBox) && !containsBox(textBox, shapeBox, 2) {
			c.report(text.str("id"), "warning", "text_overlap",
				fmt.Sprintf("%s overlaps %s.", c.describe(text), c.describe(shape)),
				"Move the text off the shape or make it the shape's label.")
			break
		}
	}
}

// smallestShapeAround is the smallest shape the point lies inside, the host a
// free text starts in.
func (c *checker) smallestShapeAround(p Point) (Raw, box) {
	var best Raw
	var bestBox box
	for _, shape := range c.shapeList {
		b := c.boxes[shape.str("id")]
		if !insideShape(shape, p, 0, b) {
			continue
		}
		if best == nil || boxArea(b) < boxArea(bestBox) {
			best, bestBox = shape, b
		}
	}
	return best, bestBox
}

package excalidraw

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"
)

// Issue is one problem of a scene, what a person would see wrong in it, as
// the server's tools report it. Severity is error or warning; element is the
// Excalidraw id the issue is about, left out when the issue is the whole
// diagram's; fix says how to mend the problem, left out when the message
// already says it.
type Issue struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Element  string `json:"element,omitempty"`
	Message  string `json:"message"`
	Fix      string `json:"fix,omitempty"`
}

// The thresholds of Excalidraw's official layout checker, excalidraw/cli's
// src/layout/scene-check.ts, kept as it has them; its wording is kept where
// the plan quotes it. Its checks that need glyph measurement (missing_glyphs,
// the readable-screen scale of diagram_aspect) and those that need what our
// scenes do not carry (frames, generated-diagram tags, grouped drawings) are
// not ported.
const (
	// edgeTolerance is EDGE_TOLERANCE: the pixels a path may graze a shape's
	// edge before it counts as entering it.
	edgeTolerance = 6
	// nearShapeDistance is NEAR_SHAPE_DISTANCE: a connector end this close to
	// a shape looks attached to it.
	nearShapeDistance = 16
	// minTargetSize is MIN_TARGET_SIZE: a shape under it is a badge or an
	// icon, not what a free end could mean to point at.
	minTargetSize = 32
	// detourFactor and detourSlack are DETOUR_FACTOR and DETOUR_SLACK: a
	// path longer than the distance it bridges times the factor, plus the
	// slack, takes a detour.
	detourFactor = 1.6
	detourSlack  = 120
	// arrowOverlapDistance is ARROW_OVERLAP_DISTANCE: arrows nearer than this
	// run on top of each other.
	arrowOverlapDistance = 6
	// arrowOverlapLength is ARROW_OVERLAP_LENGTH: the shared stretch an
	// overlap is reported at.
	arrowOverlapLength = 40
	// sharedEndDistance is SHARED_END_DISTANCE: ends of two arrows this close
	// together are one shared endpoint, a merge drawn on purpose.
	sharedEndDistance = 16
	// labelGap is LABEL_GAP: arrow labels nearer than this read as one.
	labelGap = 6
	// minTextInset is MIN_TEXT_INSET: text nearer than this to the edge of
	// the box it sits in looks cramped.
	minTextInset = 8
	// textInset is TEXT_INSET: the inset suggested instead.
	textInset = 12
	// maxDiagramRatio and minDiagramAspectSize are MAX_DIAGRAM_RATIO and
	// MIN_DIAGRAM_ASPECT_SIZE: a scene wider or taller than the ratio and at
	// least the size does not fit one screen.
	maxDiagramRatio      = 3
	minDiagramAspectSize = 1600
	// sampleStep is SAMPLE_STEP: the pixels between the samples a path is
	// judged along.
	sampleStep = 4
	// textOverflowTolerance is the slack of the official checker's
	// containsBox when a label is judged against its container.
	textOverflowTolerance = 4
)

// Check reports the issues of a scene: what a person would see wrong in it,
// with the thresholds and wording of Excalidraw's official layout checker
// (excalidraw/cli src/layout/scene-check.ts), for the checks that need no
// glyph measurement. Errors come first, then warnings, each group in scene
// order; a clean scene has none. Elements marked deleted are skipped, and a
// malformed element is judged by what it has, so a scene the plugin wrote can
// always be checked.
func Check(env Envelope) []Issue {
	c := newChecker(env)
	c.checkTexts()
	c.checkConnectors()
	c.checkArrowLabels()
	c.checkShapeOverlaps()
	c.checkTextOverlaps()
	c.checkLinesThroughText()
	c.checkArrowPairs()
	c.checkAspect()
	slices.SortStableFunc(c.issues, func(a, b rankedIssue) int {
		if a.issue.Severity != b.issue.Severity {
			if a.issue.Severity == "error" {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.order, b.order)
	})
	out := make([]Issue, len(c.issues))
	for i, r := range c.issues {
		out[i] = r.issue
	}
	return out
}

// rankedIssue is an issue with the scene position of the element it is
// about, the scene's length when it is the whole diagram's, so that errors
// come before warnings and each group keeps scene order.
type rankedIssue struct {
	issue Issue
	order int
}

// checker is one run of Check: the scene's live elements in scene order, them
// by id with their boxes, and the issues found.
type checker struct {
	els       []Raw
	byID      map[string]Raw
	boxes     map[string]box
	order     map[string]int
	shapeList []Raw
	issues    []rankedIssue
}

func newChecker(env Envelope) *checker {
	c := &checker{byID: map[string]Raw{}, boxes: map[string]box{}, order: map[string]int{}}
	for _, raw := range env.Elements {
		if raw.flag("isDeleted") {
			continue
		}
		c.els = append(c.els, raw)
		if id := raw.str("id"); id != "" {
			if _, seen := c.order[id]; !seen {
				c.order[id] = len(c.els) - 1
				c.byID[id] = raw
				c.boxes[id] = boxOf(raw)
			}
		}
		if isShape(raw) {
			c.shapeList = append(c.shapeList, raw)
		}
	}
	return c
}

// report files an issue about the element el, "" when it is the diagram's.
func (c *checker) report(el, severity, code, message, fix string) {
	order := len(c.els)
	if i, ok := c.order[el]; ok && el != "" {
		order = i
	}
	c.issues = append(c.issues, rankedIssue{
		issue: Issue{Severity: severity, Code: code, Element: el, Message: message, Fix: fix},
		order: order,
	})
}

// isShape reports whether raw is a shape the checks judge by their geometry:
// the official checker's SHAPE_TYPES, of which our vocabulary writes the
// first three but a stored scene can carry any.
func isShape(raw Raw) bool {
	switch raw.str("type") {
	case "rectangle", "diamond", "ellipse", "stickynote", "image", "embeddable", "iframe":
		return true
	}
	return false
}

// shapeFor is the shape an id names, nil when it names no live shape.
func (c *checker) shapeFor(id string) Raw {
	if raw := c.byID[id]; raw != nil && isShape(raw) {
		return raw
	}
	return nil
}

// isBackground reports whether a shape is a lane, a zone or a card behind the
// rest of the drawing: some other element lies wholly inside it, its own
// bound text excepted. Arrows and labels may cross such a shape freely.
func (c *checker) isBackground(shape Raw) bool {
	id := shape.str("id")
	shapeBox := c.boxes[id]
	for _, other := range c.els {
		otherID := other.str("id")
		if otherID == id || other.str("containerId") == id {
			continue
		}
		content := isShape(other) || (other.str("type") == "text" && other.str("containerId") == "")
		otherBox := c.boxes[otherID]
		if content && boxArea(otherBox) < boxArea(shapeBox) && containsBox(shapeBox, otherBox, 0) {
			return true
		}
	}
	return false
}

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

// connector is a connector as the arrow checks judge it: its path, its ends
// and the shapes they are bound to, and its box grown by a pixel, since a
// straight connector has no area of its own.
type connector struct {
	raw                  Raw
	path                 []Point
	start, end           Point
	startID, endID       string
	startShape, endShape Raw
	connBox              box
}

// checkConnectors walks the arrows and lines: through a shape they are not
// bound to, inside the shape an end is bound to, longer than the distance
// they bridge, and free ends that look attached to a shape they are not
// bound to.
func (c *checker) checkConnectors() {
	for _, raw := range c.els {
		if !isConnector(raw.str("type")) {
			continue
		}
		path := pathPoints(raw)
		if len(path) < 2 {
			continue
		}
		conn := connector{
			raw:     raw,
			path:    path,
			start:   path[0],
			end:     path[len(path)-1],
			startID: boundTo(raw, "startBinding"),
			endID:   boundTo(raw, "endBinding"),
			connBox: c.boxes[raw.str("id")].grow(1),
		}
		conn.startShape = c.shapeFor(conn.startID)
		conn.endShape = c.shapeFor(conn.endID)
		c.checkThroughShapes(conn)
		c.checkDetour(conn)
		c.checkInsideBoundShape(conn)
		c.checkUnboundEnds(conn)
	}
}

// checkThroughShapes is arrow_through_shape: a path that runs more than
// edgeTolerance inside a shape the connector is not bound to.
func (c *checker) checkThroughShapes(conn connector) {
	samples, _ := walkPath(conn.path, 0, 0)
	for _, shape := range c.shapeList {
		id := shape.str("id")
		if id == conn.startID || id == conn.endID {
			continue // the shape an end is bound to is arrow_inside_bound_shape's
		}
		shapeBox := c.boxes[id]
		if _, meet := intersectBoxes(conn.connBox, shapeBox); !meet {
			continue
		}
		if insideShape(shape, conn.start, 0, shapeBox) || insideShape(shape, conn.end, 0, shapeBox) {
			continue // an end inside: the shape holds what the connector joins
		}
		if c.isBackground(shape) {
			continue // a lane or a zone: connectors cross it freely
		}
		for _, s := range samples {
			if insideShape(shape, s.p, edgeTolerance, shapeBox) {
				c.report(conn.raw.str("id"), "error", "arrow_through_shape",
					fmt.Sprintf("%s passes through %s.", c.describe(conn.raw), c.describe(shape)),
					"Reroute it around the shape (an elbow with a detour, or move the shape), or connect from another side.")
				break
			}
		}
	}
}

// checkDetour is arrow_detour: a path much longer than the distance between
// its ends. The official checker applies this to its elbow arrows; the plan's
// table states it for a connector of any route, so it is.
func (c *checker) checkDetour(conn connector) {
	if conn.startShape != nil && conn.endShape != nil && conn.startShape.str("id") == conn.endShape.str("id") {
		return // a self-loop
	}
	direct := math.Abs(conn.end.X-conn.start.X) + math.Abs(conn.end.Y-conn.start.Y)
	pathLength := 0.0
	for i := 1; i < len(conn.path); i++ {
		pathLength += math.Abs(conn.path[i].X-conn.path[i-1].X) + math.Abs(conn.path[i].Y-conn.path[i-1].Y)
	}
	if pathLength > direct*detourFactor+detourSlack {
		c.report(conn.raw.str("id"), "warning", "arrow_detour",
			fmt.Sprintf("%s takes a detour (%dpx of line for %dpx between its ends).",
				c.describe(conn.raw), whole(pathLength), whole(direct)),
			"Leave at least 60px between the shapes' facing sides, or bind the sides that face each other.")
	}
}

// checkInsideBoundShape is arrow_inside_bound_shape: a connector that runs
// inside the shape one of its ends is bound to instead of stopping at its
// edge. A connector from a container to a shape inside it can only run
// inside, and one bound mode "inside" points there on purpose.
func (c *checker) checkInsideBoundShape(conn connector) {
	samples, total := walkPath(conn.path, 0, 0)
	for _, e := range []struct {
		shape Raw
		id    string
		own   Point
		other Point
		side  string
	}{
		{conn.startShape, conn.startID, conn.start, conn.end, "start"},
		{conn.endShape, conn.endID, conn.end, conn.start, "end"},
	} {
		if e.shape == nil || e.id == "" {
			continue
		}
		shapeBox := c.boxes[e.id]
		connectsShapes := conn.startShape != nil && conn.endShape != nil
		if bindingMode(conn.raw, e.side) == "inside" && !connectsShapes {
			continue // a leader line pointing at a spot inside its target
		}
		if insideShape(e.shape, e.other, 0, shapeBox) {
			continue
		}
		if penetratesOwnShape(samples, total, e.shape, shapeBox, e.side) ||
			insideShape(e.shape, e.own, edgeTolerance*2, shapeBox) {
			c.report(conn.raw.str("id"), "error", "arrow_inside_bound_shape",
				fmt.Sprintf("%s runs inside %s instead of stopping at its edge.",
					c.describe(conn.raw), c.describe(e.shape)),
				`Bind with mode "orbit" and a fixedPoint on the edge facing the other end (diamonds: a vertex).`)
		}
	}
}

// penetratesOwnShape reports whether the path comes back more than twice the
// edge tolerance inside the shape, away from the bound end itself: samples
// within 12 px of the other end are left out, the stopping every bound
// connector does there. A port of the official checker's penetratesOwnShape.
func penetratesOwnShape(samples []pathSample, total float64, shape Raw, shapeBox box, side string) bool {
	count := 0
	for _, s := range samples {
		if side == "start" && s.along > total-12 {
			continue
		}
		if side == "end" && s.along < 12 {
			continue
		}
		if insideShape(shape, s.p, edgeTolerance*2, shapeBox) {
			count++
			if count > 2 {
				return true
			}
		}
	}
	return false
}

// checkUnboundEnds is unbound_arrow_end: a free end within nearShapeDistance
// of a shape at least minTargetSize wide, which reads as attached but
// detaches when the shape moves. The official checker asks for an arrowhead
// on the end; the plan's table applies the check to every free end, of a line
// as of an arrow.
func (c *checker) checkUnboundEnds(conn connector) {
	for _, e := range []struct {
		bound string
		point Point
		other Point
		side  string
	}{
		{conn.startID, conn.start, conn.end, "start"},
		{conn.endID, conn.end, conn.start, "end"},
	} {
		if e.bound != "" {
			continue
		}
		for _, shape := range c.shapeList {
			w, _ := shape.number("width")
			h, _ := shape.number("height")
			if w < minTargetSize || h < minTargetSize {
				continue
			}
			shapeBox := c.boxes[shape.str("id")]
			if distanceToBox(e.point, shapeBox) > nearShapeDistance {
				continue
			}
			if insideShape(shape, e.other, 0, shapeBox) {
				continue
			}
			if containsBox(shapeBox, conn.connBox, 2) {
				continue // a connector the shape holds entirely belongs to it
			}
			c.report(conn.raw.str("id"), "warning", "unbound_arrow_end",
				fmt.Sprintf("The %s of %s touches %s but is not bound to it, so it detaches when the shape moves.",
					e.side, c.describe(conn.raw), c.describe(shape)),
				fmt.Sprintf("Add %sBinding { elementId, fixedPoint, mode: %q }.", e.side, "orbit"))
			break
		}
	}
}

// checkArrowLabels is label_overlap: a label lying over a shape it does not
// belong to, an arrow running across a label, and two labels so close they
// read as one. All warnings: the plan makes the official checker's error for
// a label over a shape a warning, like its other two.
func (c *checker) checkArrowLabels() {
	var labels []Raw
	for _, raw := range c.els {
		if raw.str("type") != "text" {
			continue
		}
		if container := c.byID[raw.str("containerId")]; container != nil && isConnector(container.str("type")) {
			labels = append(labels, raw)
		}
	}
	for i, label := range labels {
		labelBox := c.boxes[label.str("id")].shrink(2)
		conn := c.byID[label.str("containerId")]
		for _, shape := range c.shapeList {
			if c.isBackground(shape) {
				continue // a zone behind the label is where the label belongs
			}
			shapeBox := c.boxes[shape.str("id")]
			if overlap, meet := intersectBoxes(labelBox, shapeBox); meet && boxArea(overlap) > 16 && boxHitsShape(labelBox, shape, shapeBox) {
				c.report(conn.str("id"), "warning", "label_overlap",
					fmt.Sprintf("The label of %s covers %s.", c.describe(conn), c.describe(shape)),
					"Shorten the label, make the arrow longer (more space between the shapes), or move the label with label.position (0 = start, 1 = end).")
			}
		}
		for _, other := range c.els {
			if other.str("type") != "arrow" || other.str("id") == conn.str("id") {
				continue
			}
			otherPath := pathPoints(other)
			if len(otherPath) < 2 {
				continue
			}
			if _, meet := intersectBoxes(labelBox, c.boxes[other.str("id")].grow(1)); !meet {
				continue
			}
			samples, _ := walkPath(otherPath, 0, 0)
			for _, s := range samples {
				if p := s.p; p.X > labelBox.x1 && p.X < labelBox.x2 && p.Y > labelBox.y1 && p.Y < labelBox.y2 {
					c.report(conn.str("id"), "warning", "label_overlap",
						fmt.Sprintf("%s runs across the label of %s.", c.describe(other), c.describe(conn)),
						"Move the label with label.position or reroute one of the arrows.")
					break
				}
			}
		}
		// Each box grown by half the gap, the labels meet when they lie
		// closer than the gap, or on each other.
		a := c.boxes[label.str("id")].grow(labelGap / 2)
		for _, other := range labels[i+1:] {
			b := c.boxes[other.str("id")].grow(labelGap / 2)
			if _, meet := intersectBoxes(a, b); meet {
				otherConn := c.byID[other.str("containerId")]
				c.report(conn.str("id"), "warning", "label_overlap",
					fmt.Sprintf("The labels of %s and %s overlap or run together.",
						c.describe(conn), c.describe(otherConn)),
					"Move one with label.position, space the arrows apart, or shorten or drop one label.")
			}
		}
	}
}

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

// checkArrowPairs is arrow_overlap and arrow_crossing: arrows drawn on top of
// each other for arrowOverlapLength or more, and a diagram whose arrows cross
// twice or more, which one warning covers, a tangle being one problem. Lines
// take no part: a line does not claim a route the way an arrow does.
func (c *checker) checkArrowPairs() {
	var arrows []Raw
	var paths [][]Point
	var sampled [][]pathSample
	for _, raw := range c.els {
		if raw.str("type") != "arrow" {
			continue
		}
		path := pathPoints(raw)
		if len(path) < 2 {
			continue
		}
		samples, _ := walkPath(path, 0, 0)
		arrows = append(arrows, raw)
		paths = append(paths, path)
		sampled = append(sampled, samples)
	}
	type pair struct{ a, b, crossings int }
	var pairs []pair
	total := 0
	for i := range arrows {
		near := c.boxes[arrows[i].str("id")].grow(arrowOverlapDistance)
		for j := i + 1; j < len(arrows); j++ {
			if _, meet := intersectBoxes(near, c.boxes[arrows[j].str("id")].grow(arrowOverlapDistance)); !meet {
				continue
			}
			crossings := countCrossings(paths[i], paths[j])
			if crossings > 0 {
				pairs = append(pairs, pair{i, j, crossings})
				total += crossings
			}
			length := max(
				overlapLength(paths[i], paths[j], sampled[i]),
				overlapLength(paths[j], paths[i], sampled[j]),
			)
			if length >= arrowOverlapLength {
				c.report(arrows[i].str("id"), "warning", "arrow_overlap",
					fmt.Sprintf("%s and %s run on top of each other for %dpx, so readers can't tell them apart.",
						c.describe(arrows[i]), c.describe(arrows[j]), whole(length)),
					"Bind one to another side or fixedPoint, or move the shapes apart.")
			}
		}
	}
	if total < 2 {
		return
	}
	shown := pairs
	if len(shown) > 3 {
		shown = shown[:3]
	}
	parts := make([]string, len(shown))
	for i, p := range shown {
		parts[i] = fmt.Sprintf("%s × %s", c.describe(arrows[p.a]), c.describe(arrows[p.b]))
	}
	listed := strings.Join(parts, "; ")
	if len(pairs) > 3 {
		listed += fmt.Sprintf("; and %d more pairs", len(pairs)-3)
	}
	c.report("", "warning", "arrow_crossing",
		fmt.Sprintf("Arrows cross %d times (%s).", total, listed),
		"Reroute one of each pair (bind it to another side, or move a shape) so they don't cross.")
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

// bindingMode is the mode of a connector's binding at one end, "" when the
// binding is none or names no mode.
func bindingMode(raw Raw, side string) string {
	key := "startBinding"
	if side == "end" {
		key = "endBinding"
	}
	binding, _ := raw[key].(map[string]any)
	return Raw(binding).str("mode")
}

// describe is an element as a message names it: its type, its text in quotes
// when it has one, and its id in brackets, as the official checker's
// describe does.
func (c *checker) describe(raw Raw) string {
	label := ""
	if raw.str("type") == "text" {
		label = raw.str("text")
	} else if text := c.boundTextOf(raw.str("id")); text != nil {
		label = text.str("text")
	}
	label = strings.Join(strings.Fields(label), " ")
	if r := []rune(label); len(r) > 40 {
		label = string(r[:37]) + "..."
	}
	if label != "" {
		return fmt.Sprintf("%s %q (%s)", raw.str("type"), label, raw.str("id"))
	}
	return fmt.Sprintf("%s (%s)", raw.str("type"), raw.str("id"))
}

// boundTextOf is the text bound to an element, nil when it has none.
func (c *checker) boundTextOf(id string) Raw {
	for _, raw := range c.els {
		if raw.str("type") == "text" && raw.str("containerId") == id {
			return raw
		}
	}
	return nil
}

// describeText is a text element, or the label of the shape it belongs to.
func (c *checker) describeText(owner Raw) string {
	if owner.str("type") == "text" {
		return c.describe(owner)
	}
	return "the label of " + c.describe(owner)
}

// ownerOf is the element a text is bound to, the text itself when it stands
// alone.
func (c *checker) ownerOf(text Raw) Raw {
	if container := c.byID[text.str("containerId")]; container != nil {
		return container
	}
	return text
}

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

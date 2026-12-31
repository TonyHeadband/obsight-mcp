package excalidraw

import (
	"fmt"
	"math"
	"strings"
)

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

// checkConnectors walks the arrows and lines. An arrow is judged through a
// shape it is not bound to, inside the shape an end is bound to, and longer
// than the distance it bridges; a line takes no part in those, being the
// decoration pattern (gridlines, dividers). Both have their free ends judged
// where they look attached to a shape they are not bound to.
func (c *checker) checkConnectors() {
	for _, raw := range c.els {
		typ := raw.str("type")
		if !isConnector(typ) {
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
		if typ == "arrow" {
			c.checkThroughShapes(conn)
			c.checkDetour(conn)
			c.checkInsideBoundShape(conn)
		}
		c.checkUnboundEnds(conn)
	}
}

// checkThroughShapes is arrow_through_shape: an arrow's path that runs more
// than edgeTolerance inside a shape it is not bound to.
func (c *checker) checkThroughShapes(conn connector) {
	samples, _ := walkPath(conn.path, 0, 0)
	for _, shape := range c.shapeList {
		id := shape.str("id")
		if id == conn.startID || id == conn.endID {
			continue // the shape an end is bound to is arrow_inside_bound_shape's
		}
		shapeBox := c.boxes[id]
		// The pre-filter meets the turned cover: the exact turns insideShape
		// judges come after the box passes.
		angle, _ := shape.number("angle")
		if _, meet := intersectBoxes(conn.connBox, coverBox(shapeBox, angle)); !meet {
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
// its ends. The official checker applies this to its elbow arrows, and the
// check is the arrow's alone: a line is the decoration pattern.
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

// checkInsideBoundShape is arrow_inside_bound_shape: an arrow that runs
// inside the shape one of its ends is bound to instead of stopping at its
// edge. An arrow from a container to a shape inside it can only run inside,
// and one bound mode "inside" points there on purpose.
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

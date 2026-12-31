package excalidraw

import "math"

// The geometry the layout check judges a scene by: a point inside a shape, a
// path sampled along its length, and where two segments cross — exact for
// rectangles, diamonds and ellipses, as the official checker's geometry is
// (excalidraw/cli src/layout/scene-check.ts).

// box is a rectangle in scene pixels, its edges named.
type box struct {
	x1, y1, x2, y2 float64
}

// boxOf is the rectangle an element covers: a connector's from its points
// plus its x and y, any other element's from x, y, width and height. Keys
// that are missing or not numbers count 0, so a malformed element is judged
// by the box it can be given.
func boxOf(raw Raw) box {
	if pts := pathPoints(raw); len(pts) > 0 {
		b := box{pts[0].X, pts[0].Y, pts[0].X, pts[0].Y}
		for _, p := range pts[1:] {
			b.x1, b.y1 = min(b.x1, p.X), min(b.y1, p.Y)
			b.x2, b.y2 = max(b.x2, p.X), max(b.y2, p.Y)
		}
		return b
	}
	x, _ := raw.number("x")
	y, _ := raw.number("y")
	w, _ := raw.number("width")
	h, _ := raw.number("height")
	return box{min(x, x+w), min(y, y+h), max(x, x+w), max(y, y+h)}
}

// shrink is b with by pixels taken off each side; grow is b with by pixels
// added, the official checker's shrink with a negative by.
func (b box) shrink(by float64) box {
	return box{b.x1 + by, b.y1 + by, b.x2 - by, b.y2 - by}
}

func (b box) grow(by float64) box { return b.shrink(-by) }

// intersectBoxes is where two boxes meet, ok false when they do not.
func intersectBoxes(a, b box) (box, bool) {
	c := box{max(a.x1, b.x1), max(a.y1, b.y1), min(a.x2, b.x2), min(a.y2, b.y2)}
	return c, c.x2 > c.x1 && c.y2 > c.y1
}

// containsBox reports whether inner fits inside outer, each edge given
// tolerance pixels of slack.
func containsBox(outer, inner box, tolerance float64) bool {
	return inner.x1 >= outer.x1-tolerance &&
		inner.y1 >= outer.y1-tolerance &&
		inner.x2 <= outer.x2+tolerance &&
		inner.y2 <= outer.y2+tolerance
}

// boxArea is the box's coverage, nothing for an empty one.
func boxArea(b box) float64 {
	return max(0, b.x2-b.x1) * max(0, b.y2-b.y1)
}

// boxInset is how far inner sits inside outer, the least of the four edges'
// distances, negative when inner crosses an edge.
func boxInset(inner, outer box) float64 {
	return min(inner.x1-outer.x1, inner.y1-outer.y1, outer.x2-inner.x2, outer.y2-inner.y2)
}

// distanceToBox is how far p lies from b, 0 inside it.
func distanceToBox(p Point, b box) float64 {
	dx := max(b.x1-p.X, 0, p.X-b.x2)
	dy := max(b.y1-p.Y, 0, p.Y-b.y2)
	return math.Hypot(dx, dy)
}

// unionBox is the box that covers both.
func unionBox(a, b box) box {
	return box{min(a.x1, b.x1), min(a.y1, b.y1), max(a.x2, b.x2), max(a.y2, b.y2)}
}

// pathPoints is a connector's points in scene pixels: each entry of points,
// a step from the element's x and y. An entry that is not a pair of numbers
// is skipped, so a malformed path is the path the scene can read.
func pathPoints(raw Raw) []Point {
	x, _ := raw.number("x")
	y, _ := raw.number("y")
	list, _ := raw["points"].([]any)
	var out []Point
	for _, v := range list {
		xy, ok := v.([]any)
		if !ok || len(xy) != 2 {
			continue
		}
		dx, dxOK := xy[0].(float64)
		dy, dyOK := xy[1].(float64)
		if !dxOK || !dyOK {
			continue
		}
		out = append(out, Point{X: x + dx, Y: y + dy})
	}
	return out
}

// pathSample is a point along a path, at the length walked to reach it.
type pathSample struct {
	p     Point
	along float64
}

// walkPath samples a path in steps of sampleStep pixels, the way the official
// checker samples the paths it judges (its SAMPLE_STEP), leaving out the
// first skipStart and last skipEnd pixels.
func walkPath(pts []Point, skipStart, skipEnd float64) ([]pathSample, float64) {
	lengths := make([]float64, len(pts)-1)
	total := 0.0
	for i := range lengths {
		lengths[i] = math.Hypot(pts[i+1].X-pts[i].X, pts[i+1].Y-pts[i].Y)
		total += lengths[i]
	}
	var out []pathSample
	walked := 0.0
	for i, length := range lengths {
		a, b := pts[i], pts[i+1]
		steps := max(1, int(math.Ceil(length/sampleStep)))
		for s := 0; s <= steps; s++ {
			along := walked + length*float64(s)/float64(steps)
			if along < skipStart || along > total-skipEnd {
				continue
			}
			f := float64(s) / float64(steps)
			out = append(out, pathSample{
				p:     Point{X: a.X + (b.X-a.X)*f, Y: a.Y + (b.Y-a.Y)*f},
				along: along,
			})
		}
		walked += length
	}
	return out, total
}

// unrotate is p in the unrotated frame of a shape whose box is shapeBox: the
// point turned back about the shape's centre by its angle, as the official
// checker's unrotate does.
func unrotate(shape Raw, p Point, shapeBox box) Point {
	angle, _ := shape.number("angle")
	cx := (shapeBox.x1 + shapeBox.x2) / 2
	cy := (shapeBox.y1 + shapeBox.y2) / 2
	cos, sin := math.Cos(-angle), math.Sin(-angle)
	dx, dy := p.X-cx, p.Y-cy
	return Point{X: cx + dx*cos - dy*sin, Y: cy + dx*sin + dy*cos}
}

// coverBox is the box that covers b turned about its centre by angle: a long
// shape rotated reaches past its stored box, and a cheap test of meeting is
// by the cover, the exact turns coming after. An angle of none leaves b.
func coverBox(b box, angle float64) box {
	if angle == 0 {
		return b
	}
	cx, cy := (b.x1+b.x2)/2, (b.y1+b.y2)/2
	hw, hh := (b.x2-b.x1)/2, (b.y2-b.y1)/2
	cos, sin := math.Abs(math.Cos(angle)), math.Abs(math.Sin(angle))
	w, h := hw*cos+hh*sin, hw*sin+hh*cos
	return box{cx - w, cy - h, cx + w, cy + h}
}

// insideShape reports whether p lies inside the shape, at least inset pixels
// from its outline: a diamond by |dx|+|dy| < 1, the largest rhombus the box
// holds; an ellipse by dx²+dy² < 1, the largest ellipse the box holds;
// anything else by its box. The shape's angle turns the point back into its
// unrotated frame first.
func insideShape(shape Raw, p Point, inset float64, shapeBox box) bool {
	if angle, _ := shape.number("angle"); angle != 0 {
		p = unrotate(shape, p, shapeBox)
	}
	hw := (shapeBox.x2-shapeBox.x1)/2 - inset
	hh := (shapeBox.y2-shapeBox.y1)/2 - inset
	if hw <= 0 || hh <= 0 {
		return false
	}
	dx := math.Abs(p.X-(shapeBox.x1+shapeBox.x2)/2) / hw
	dy := math.Abs(p.Y-(shapeBox.y1+shapeBox.y2)/2) / hh
	switch shape.str("type") {
	case "diamond":
		return dx+dy < 1
	case "ellipse":
		return dx*dx+dy*dy < 1
	}
	return dx < 1 && dy < 1
}

// boxHitsShape reports whether a box covers part of a shape's real outline:
// an ellipse or a diamond is not its box, so the overlap is sampled at a grid
// of at least eight points across, the official checker's boxHitsShape. A
// rectangle that does not turn covers its box, so its overlap is one.
func boxHitsShape(b box, shape Raw, shapeBox box) bool {
	overlap, ok := intersectBoxes(b, shapeBox)
	if !ok {
		return false
	}
	angle, _ := shape.number("angle")
	if shape.str("type") != "ellipse" && shape.str("type") != "diamond" && angle == 0 {
		return true
	}
	step := max(2, math.Min(overlap.x2-overlap.x1, overlap.y2-overlap.y1)/8)
	for x := overlap.x1; x <= overlap.x2; x += step {
		for y := overlap.y1; y <= overlap.y2; y += step {
			if insideShape(shape, Point{X: x, Y: y}, 2, shapeBox) {
				return true
			}
		}
	}
	return false
}

// squaredDistanceToSegment is how far p lies from the segment a→b, squared.
func squaredDistanceToSegment(p Point, a, b Point) float64 {
	dx, dy := b.X-a.X, b.Y-a.Y
	length2 := dx*dx + dy*dy
	t := 0.0
	if length2 > 0 {
		t = max(0, min(1, ((p.X-a.X)*dx+(p.Y-a.Y)*dy)/length2))
	}
	x, y := p.X-(a.X+t*dx), p.Y-(a.Y+t*dy)
	return x*x + y*y
}

// crossing is where two segments cross inside both, ok false when they
// touch, run parallel or lie on one line, as the official checker's
// segmentCrossing tells them apart.
func crossing(p1, p2, q1, q2 Point) (Point, bool) {
	rx, ry := p2.X-p1.X, p2.Y-p1.Y
	sx, sy := q2.X-q1.X, q2.Y-q1.Y
	denominator := rx*sy - ry*sx
	if math.Abs(denominator) < 1e-9 {
		return Point{}, false
	}
	t := ((q1.X-p1.X)*sy - (q1.Y-p1.Y)*sx) / denominator
	u := ((q1.X-p1.X)*ry - (q1.Y-p1.Y)*rx) / denominator
	if t > 0 && t < 1 && u > 0 && u < 1 {
		return Point{X: p1.X + t*rx, Y: p1.Y + t*ry}, true
	}
	return Point{}, false
}

// countCrossings is how many times path a crosses path b, away from both
// paths' ends: connectors meeting at a shape touch there by design.
func countCrossings(a, b []Point) int {
	ends := []Point{a[0], a[len(a)-1], b[0], b[len(b)-1]}
	count := 0
	for i := 1; i < len(a); i++ {
		for j := 1; j < len(b); j++ {
			p, ok := crossing(a[i-1], a[i], b[j-1], b[j])
			if !ok {
				continue
			}
			far := true
			for _, e := range ends {
				if math.Hypot(p.X-e.X, p.Y-e.Y) <= sharedEndDistance {
					far = false
					break
				}
			}
			if far {
				count++
			}
		}
	}
	return count
}

// overlapLength is the longest stretch, in pixels, along which path a runs
// within arrowOverlapDistance of path b, leaving out a stretch that starts or
// ends at an endpoint the two share: connectors merging into (or splitting
// from) the same point are drawn that way on purpose. A port of the official
// checker's overlapLength with its spatial windowing left out, the scenes a
// drawing tool writes being small enough to test every sample.
func overlapLength(a, b []Point, aSamples []pathSample) float64 {
	var shared []Point
	for _, e := range []Point{a[0], a[len(a)-1]} {
		for _, o := range []Point{b[0], b[len(b)-1]} {
			if math.Hypot(e.X-o.X, e.Y-o.Y) <= sharedEndDistance {
				shared = append(shared, e)
				break
			}
		}
	}
	nearShared := func(p Point) bool {
		for _, e := range shared {
			if math.Hypot(p.X-e.X, p.Y-e.Y) <= sharedEndDistance {
				return true
			}
		}
		return false
	}
	near := pointsBox(b).grow(arrowOverlapDistance)
	best := 0.0
	runStart := -1
	flush := func(last int) {
		if runStart < 0 {
			return
		}
		if !nearShared(aSamples[runStart].p) && !nearShared(aSamples[last].p) {
			best = max(best, float64(last-runStart)*sampleStep)
		}
		runStart = -1
	}
	for i, s := range aSamples {
		p := s.p
		nearEnough := p.X >= near.x1 && p.X <= near.x2 && p.Y >= near.y1 && p.Y <= near.y2
		if nearEnough {
			nearEnough = minDistance2(p, b) <= arrowOverlapDistance*arrowOverlapDistance
		}
		if nearEnough && runStart < 0 {
			runStart = i
		} else if !nearEnough {
			flush(i - 1)
		}
	}
	flush(len(aSamples) - 1)
	return best
}

// minDistance2 is the least squared distance from p to a path's segments.
func minDistance2(p Point, path []Point) float64 {
	best := math.MaxFloat64
	for i := 1; i < len(path); i++ {
		best = min(best, squaredDistanceToSegment(p, path[i-1], path[i]))
	}
	return best
}

// pointsBox is the box a path covers.
func pointsBox(pts []Point) box {
	b := box{pts[0].X, pts[0].Y, pts[0].X, pts[0].Y}
	for _, p := range pts[1:] {
		b.x1, b.y1 = min(b.x1, p.X), min(b.y1, p.Y)
		b.x2, b.y2 = max(b.x2, p.X), max(b.y2, p.Y)
	}
	return b
}

// whole is f as the whole number a message names it by, the official
// checker's Math.round.
func whole(f float64) int { return int(math.Round(f)) }

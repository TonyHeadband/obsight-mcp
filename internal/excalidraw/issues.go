package excalidraw

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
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

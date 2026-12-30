package excalidraw

import (
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// The layout directions of a drawing: layers run left to right for right,
// top to bottom for down. An empty direction means right.
const (
	DirRight = "right"
	DirDown  = "down"
)

// boundText is the type known gives text that belongs to a shape, an arrow or
// a line: not an element of its own to an agent, which sets text on the
// element it belongs to.
const boundText = "bound-text"

// Point is a position in pixels. A connector's free end is one.
type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// ptr is f as the optional number an Element field holds.
func ptr(f float64) *float64 { return &f }

// Element is one element of a drawing as an agent sends and reads it. Every
// field but Type is optional: a number is a pointer so that 0 is not mistaken
// for omitted, and on a stored element a field left out is not changed. The
// server derives its tool input schema from the tags, so each field carries a
// description.
type Element struct {
	ID        string   `json:"id,omitempty" jsonschema:"a name for this element, so from and to can name it; on update, the id of a stored element changes that element, any other is new"`
	Type      string   `json:"type" jsonschema:"rectangle, ellipse, diamond, text, arrow or line"`
	Text      string   `json:"text,omitempty" jsonschema:"the text inside a shape, a text element's content, or an arrow's or line's label"`
	X         *float64 `json:"x,omitempty" jsonschema:"top-left x in pixels; a new element without x and y is laid out"`
	Y         *float64 `json:"y,omitempty" jsonschema:"top-left y in pixels; a new element without x and y is laid out"`
	Width     *float64 `json:"width,omitempty" jsonschema:"width in pixels, shapes and text; a new element without width and height is sized from its text"`
	Height    *float64 `json:"height,omitempty" jsonschema:"height in pixels, shapes and text; a new element without width and height is sized from its text"`
	Color     string   `json:"color,omitempty" jsonschema:"stroke colour: black, white, gray, brown, red, pink, orange, yellow, green, cyan, blue, purple or #rrggbb"`
	Fill      string   `json:"fill,omitempty" jsonschema:"background colour, a name or #rrggbb as for color, or none"`
	Stroke    string   `json:"stroke,omitempty" jsonschema:"solid, dashed or dotted (default solid)"`
	FontSize  *float64 `json:"fontSize,omitempty" jsonschema:"font size in pixels (default 20)"`
	From      string   `json:"from,omitempty" jsonschema:"id of the element the arrow or line starts at; a free end uses from_point instead"`
	To        string   `json:"to,omitempty" jsonschema:"id of the element the arrow or line ends at; a free end uses to_point instead"`
	FromPoint *Point   `json:"from_point,omitempty" jsonschema:"where a free arrow or line starts, as x and y in pixels"`
	ToPoint   *Point   `json:"to_point,omitempty" jsonschema:"where a free arrow or line ends, as x and y in pixels"`
	Arrows    string   `json:"arrows,omitempty" jsonschema:"arrowheads on an arrow or line: end, start, both or none (default end for an arrow, none for a line)"`
	Route     string   `json:"route,omitempty" jsonschema:"how an arrow or line is drawn: straight, elbow or curved (default straight)"`
	Group     string   `json:"group,omitempty" jsonschema:"elements sharing a group name form one group"`
}

// IsConnector reports whether e is an arrow or a line.
func (e Element) IsConnector() bool {
	return e.Type == "arrow" || e.Type == "line"
}

// Palette maps each colour name of the vocabulary to the hex value Excalidraw
// gives the same preset.
var Palette = map[string]string{
	"black":  "#1e1e1e",
	"white":  "#ffffff",
	"gray":   "#868e96",
	"brown":  "#846358",
	"red":    "#e03131",
	"pink":   "#e64980",
	"orange": "#f76707",
	"yellow": "#f59f00",
	"green":  "#2f9e44",
	"cyan":   "#0c8599",
	"blue":   "#1971c2",
	"purple": "#6741d9",
}

// HexColor is the #rrggbb behind a colour of the vocabulary: a name of the
// Palette or a hex value, each in any case, returned in lower case. The bool
// is false for anything else.
func HexColor(name string) (string, bool) {
	name = strings.ToLower(name)
	if v, ok := Palette[name]; ok {
		return v, true
	}
	if len(name) == 7 && name[0] == '#' {
		if _, err := hex.DecodeString(name[1:]); err == nil {
			return name, true
		}
	}
	return "", false
}

// ValidationError refuses what an agent sent, in a sentence meant to reach
// the agent as it is.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// Validate refuses what an agent cannot draw, and returns nil when everything
// is within the vocabulary: every connector's ends each name an element or a
// point, never both, and an element named is a shape or a text, in the request
// or among the stored ones. known maps each stored element's id to its
// Excalidraw type, or to boundText when it is the text of another element; it
// is nil on create. A stored element keeps its type, and a stored connector
// sent without an end keeps the stored one. The first refusal ends the check.
func Validate(els []Element, dir string, known map[string]string) error {
	if dir != "" && dir != DirRight && dir != DirDown {
		return &ValidationError{Msg: fmt.Sprintf("unknown direction %q; use right or down", dir)}
	}
	seen := map[string]bool{}
	for _, e := range els {
		if err := e.check(known, seen); err != nil {
			return err
		}
	}
	return checkEnds(els, known)
}

// check is Validate's part for one element; seen is the ids met before it.
func (e Element) check(known map[string]string, seen map[string]bool) error {
	if !inVocabulary(e.Type) {
		return &ValidationError{Msg: fmt.Sprintf("unknown type %q; use rectangle, ellipse, diamond, text, arrow or line", e.Type)}
	}
	// A new text element with no text would be marked deleted on load; a stored one sent without it keeps its text.
	if e.Type == "text" && e.Text == "" && !e.stored(known) {
		return &ValidationError{Msg: "a text element needs text"}
	}
	if e.ID != "" {
		if seen[e.ID] {
			return &ValidationError{Msg: fmt.Sprintf("duplicate id %q", e.ID)}
		}
		seen[e.ID] = true
		if t, ok := known[e.ID]; ok {
			if t == boundText {
				return &ValidationError{Msg: fmt.Sprintf("id %q is the text of another element; set text on that element instead", e.ID)}
			}
			if t != e.Type {
				return &ValidationError{Msg: fmt.Sprintf("id %q is a stored %s; a stored element keeps its type", e.ID, t)}
			}
		}
	}
	if !isColour(e.Color) {
		return &ValidationError{Msg: fmt.Sprintf("unknown colour %q; use a name or #rrggbb", e.Color)}
	}
	if !isFill(e.Fill) {
		return &ValidationError{Msg: fmt.Sprintf("unknown fill %q; use a name, #rrggbb or none", e.Fill)}
	}
	if e.Stroke != "" && !slices.Contains([]string{"solid", "dashed", "dotted"}, e.Stroke) {
		return &ValidationError{Msg: fmt.Sprintf("unknown stroke %q; use solid, dashed or dotted", e.Stroke)}
	}
	if e.Arrows != "" && !slices.Contains([]string{"end", "start", "both", "none"}, e.Arrows) {
		return &ValidationError{Msg: fmt.Sprintf("unknown arrows %q; use end, start, both or none", e.Arrows)}
	}
	if e.Route != "" && !slices.Contains([]string{"straight", "elbow", "curved"}, e.Route) {
		return &ValidationError{Msg: fmt.Sprintf("unknown route %q; use straight, elbow or curved", e.Route)}
	}
	// Excalidraw gives the elbow to arrows alone: a line would be drawn bent but read back straight.
	if e.Type == "line" && e.Route == "elbow" {
		return &ValidationError{Msg: "only an arrow can be elbow"}
	}
	if (e.X == nil) != (e.Y == nil) {
		return &ValidationError{Msg: "x and y go together"}
	}
	if e.Width != nil && e.Height != nil && (*e.Width < 1 || *e.Height < 1) {
		return &ValidationError{Msg: "width and height must be at least 1"}
	}
	return nil
}

// checkEnds is Validate's part for connectors: one that is not stored needs
// both ends; no end may name an element and a point at once; and every end
// naming an element must find a shape or a text, among the request's elements
// first and then the stored ones.
func checkEnds(els []Element, known map[string]string) error {
	request := map[string]string{}
	for _, e := range els {
		if e.ID != "" {
			request[e.ID] = e.Type
		}
	}
	for _, e := range els {
		if !e.IsConnector() {
			continue
		}
		if !e.stored(known) && ((e.From == "" && e.FromPoint == nil) || (e.To == "" && e.ToPoint == nil)) {
			return &ValidationError{Msg: "an arrow or line needs from and to, or from_point and to_point"}
		}
		if (e.From != "" && e.FromPoint != nil) || (e.To != "" && e.ToPoint != nil) {
			return &ValidationError{Msg: "an end is an element or a point, not both"}
		}
	}
	for _, e := range els {
		if !e.IsConnector() {
			continue
		}
		for _, end := range []struct{ name, id string }{{"from", e.From}, {"to", e.To}} {
			if end.id == "" {
				continue
			}
			t, ok := request[end.id]
			if !ok {
				t, ok = known[end.id]
			}
			if !ok {
				return &ValidationError{Msg: fmt.Sprintf("no element %q for the %s of %s", end.id, end.name, e.ref())}
			}
			if !isShapeOrText(t) {
				return &ValidationError{Msg: fmt.Sprintf("an arrow or line can only start or end at a shape or text, not %q", t)}
			}
		}
	}
	return nil
}

// stored reports whether e is a stored element: known holds its id.
func (e Element) stored(known map[string]string) bool {
	return e.ID != "" && known[e.ID] != ""
}

// ref is how a refusal names e: its type, and its id when it has one.
func (e Element) ref() string {
	if e.ID == "" {
		return strconv.Quote(e.Type)
	}
	return e.Type + " " + strconv.Quote(e.ID)
}

// isColour reports whether c is within the vocabulary or left out.
func isColour(c string) bool {
	if c == "" {
		return true
	}
	_, ok := HexColor(c)
	return ok
}

// isFill reports whether c is within the vocabulary for a fill: a colour, or
// none for no fill.
func isFill(c string) bool {
	return c == "none" || isColour(c)
}

// inVocabulary reports whether t is a type an agent can send.
func inVocabulary(t string) bool {
	switch t {
	case "rectangle", "ellipse", "diamond", "text", "arrow", "line":
		return true
	}
	return false
}

// isShapeOrText reports whether t is what a connector may start or end at.
func isShapeOrText(t string) bool {
	switch t {
	case "rectangle", "ellipse", "diamond", "text":
		return true
	}
	return false
}

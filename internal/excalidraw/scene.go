package excalidraw

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Source is the `source` the plugin writes into a scene: the release it saved
// with. The plugin opens a scene whose source carries no version with its
// legacy text wrap, so the server writes the one the live plugin writes.
const Source = "https://github.com/zsviczian/obsidian-excalidraw-plugin/releases/tag/2.30.1"

// The plugin's defaults, as the reference drawing carries them: text in
// Excalifont (family 5) at 20 pixels, a stroke of 2 on shapes and text alike.
const (
	DefaultFontFamily = 5
	DefaultFontSize   = 20
	ShapeStrokeWidth  = 2
	TextStrokeWidth   = 2
)

// DefaultAppState is the appState the plugin saved with the reference
// drawing, without what belongs to one viewing of it: scroll, zoom, the tool
// in hand, the input device, hints, the stroke options and the colour and
// font picks, which the plugin sets itself when it opens a file. The numbers
// are float64 as a decoded scene has them.
var DefaultAppState = map[string]any{
	"theme":                            "light",
	"viewBackgroundColor":              "#ffffff",
	"currentItemStrokeColor":           "#1e1e1e",
	"currentItemBackgroundColor":       "transparent",
	"currentItemFillStyle":             "solid",
	"currentItemStickynoteStrokeColor": "#1e1e1e",
	"currentItemStrokeWidthKey":        "medium",
	"currentItemStrokeVariability":     "constant",
	"currentItemStrokeStyle":           "solid",
	"currentItemRoughness":             float64(1),
	"currentItemOpacity":               float64(100),
	"currentItemFontFamily":            float64(DefaultFontFamily),
	"currentItemFontSize":              float64(DefaultFontSize),
	"currentItemTextAlign":             "left",
	"currentItemStartArrowhead":        nil,
	"currentItemEndArrowhead":          "arrow",
	"currentItemArrowType":             "sharp",
	"currentItemFrameRole":             nil,
	"currentItemRoundness":             "round",
	"gridSize":                         float64(20),
	"gridStep":                         float64(5),
	"gridModeEnabled":                  false,
	"gridColor": map[string]any{
		"Bold":    "rgba(179, 179, 179, 0.5)",
		"Regular": "rgba(204, 204, 204, 0.5)",
	},
	"frameRendering": map[string]any{
		"enabled":       true,
		"clip":          true,
		"name":          true,
		"outline":       true,
		"markerName":    true,
		"markerEnabled": true,
	},
	"objectsSnapModeEnabled":    false,
	"disableContextMenu":        false,
	"bindingPreference":         "enabled",
	"isMidpointSnappingEnabled": true,
	"boxSelectionMode":          "contain",
}

// Raw is one Excalidraw element as the plugin stores it, with every key it
// has, a shape, a connector, a text or a type outside the vocabulary. Numbers
// are float64, whether decoded or written.
type Raw map[string]any

// Envelope is a scene, what the plugin's compressed-json block holds.
type Envelope struct {
	Type     string         `json:"type"`
	Version  int            `json:"version"`
	Source   string         `json:"source"`
	Elements []Raw          `json:"elements"`
	AppState map[string]any `json:"appState"`
	Files    map[string]any `json:"files"`
}

// NewEnvelope is an empty scene as the plugin writes one: type excalidraw,
// version 2, Source, DefaultAppState copied all the way down so that no
// scene changes the default, and no files. A nil elements list is an empty
// one, so the scene has [] rather than null.
func NewEnvelope(elements []Raw) Envelope {
	if elements == nil {
		elements = []Raw{}
	}
	return Envelope{
		Type:     "excalidraw",
		Version:  2,
		Source:   Source,
		Elements: elements,
		AppState: clone(DefaultAppState).(map[string]any),
		Files:    map[string]any{},
	}
}

// ParseScene reads a scene as JSON, the plugin's own form, into its envelope.
// The type must be excalidraw, as the plugin's loader insists before it
// opens a file; every other key is optional: a scene of only a type and its
// elements parses.
func ParseScene(s string) (Envelope, error) {
	var env Envelope
	if err := json.Unmarshal([]byte(s), &env); err != nil {
		return Envelope{}, fmt.Errorf("parse scene: %w", err)
	}
	if env.Type != "excalidraw" {
		return Envelope{}, fmt.Errorf("scene type %q is not excalidraw", env.Type)
	}
	return env, nil
}

// Scene is the envelope as compact JSON with no HTML escaped, the form
// LZString.compressToBase64 takes.
func (e Envelope) Scene() (string, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(e); err != nil {
		return "", err
	}
	return strings.TrimSuffix(b.String(), "\n"), nil
}

// Compressed is the scene as the plugin keeps it in a compressed-json block.
func (e Envelope) Compressed() (string, error) {
	scene, err := e.Scene()
	if err != nil {
		return "", err
	}
	return Compress(scene), nil
}

// referenceJSON is the plugin's element structures: the owner's reference
// drawing (plugin 2.30.1) as the plugin saved it, kept to its envelope's
// source and appState and a few of its elements, every text bound to one of
// them with it. TestWriteReference builds it.
//
//go:embed testdata/reference.json
var referenceJSON string

// Role tells the plugin's element structures apart: an element's type, with
// -bound for text bound to a container and -elbow for a connector whose
// elbowed is true.
func Role(raw Raw) string {
	role := raw.str("type")
	switch {
	case isBoundText(raw):
		return role + "-bound"
	case isConnector(role) && raw.flag("elbowed"):
		return role + "-elbow"
	}
	return role
}

// ReferenceKeySets gives the keys of the plugin's element structures: for
// each role, the sorted keys of the first element of that role in the
// reference drawing, the roles being rectangle, ellipse, diamond, text,
// text-bound, arrow, arrow-elbow, line and stickynote. New elements are
// written with them.
func ReferenceKeySets() map[string][]string {
	env, err := ParseScene(referenceJSON)
	if err != nil {
		panic("excalidraw: the embedded reference does not parse: " + err.Error())
	}
	sets := map[string][]string{}
	for _, raw := range env.Elements {
		if role := Role(raw); sets[role] == nil {
			sets[role] = raw.sortedKeys()
		}
	}
	return sets
}

// Simplify is a stored scene as the vocabulary: one Element per element in
// scene order. A shape or connector with the text bound to it is one
// element, whose text and fontSize are the bound text's originalText and
// fontSize; a standalone text is its own. A colour outside Palette is
// reported as a lower-case #rrggbb, a transparent fill is left out, and
// group is the first of groupIds. A connector's end bound to an element is
// from or to; a free one is a point, the first or the last of its points
// plus its x and y. Arrows are from the arrowheads, and route is elbow when
// elbowed is true, else curved when roundness is set, else straight. An
// element of another type is its id, type and box alone, its text not at
// all. Elements marked deleted are skipped.
func Simplify(env Envelope) []Element {
	bound := map[string]Raw{} // bound text by the id of its container
	for _, raw := range env.Elements {
		if isBoundText(raw) && !raw.flag("isDeleted") {
			bound[raw.str("containerId")] = raw
		}
	}
	var out []Element
	for _, raw := range env.Elements {
		if raw.flag("isDeleted") || isBoundText(raw) {
			continue // bound text is reported through its container
		}
		out = append(out, simplify(raw, bound[raw.str("id")]))
	}
	return out
}

// simplify is one element; text is the text bound to it, nil when none.
func simplify(raw, text Raw) Element {
	e := Element{
		ID: raw.str("id"), Type: raw.str("type"),
		X: raw.numberPtr("x"), Y: raw.numberPtr("y"), Width: raw.numberPtr("width"), Height: raw.numberPtr("height"),
	}
	if !inVocabulary(e.Type) {
		return e
	}
	if text == nil && e.Type == "text" {
		text = raw
	}
	if text != nil {
		e.Text = originalText(text)
		e.FontSize = text.numberPtr("fontSize")
	}
	e.Color = colourName(raw.str("strokeColor"))
	e.Fill = colourName(raw.str("backgroundColor")) // transparent is no colour, so left out
	switch stroke := raw.str("strokeStyle"); stroke {
	case "solid", "dashed", "dotted":
		e.Stroke = stroke
	}
	if ids := raw.strs("groupIds"); len(ids) > 0 {
		e.Group = ids[0]
	}
	if e.IsConnector() {
		simplifyEnds(raw, &e)
	}
	return e
}

// simplifyEnds fills a connector's ends, arrows and route from its bindings,
// points and arrowheads.
func simplifyEnds(raw Raw, e *Element) {
	if id := boundTo(raw, "startBinding"); id != "" {
		e.From = id
	} else {
		from := raw.point(false)
		e.FromPoint = &from
	}
	if id := boundTo(raw, "endBinding"); id != "" {
		e.To = id
	} else {
		to := raw.point(true)
		e.ToPoint = &to
	}
	start, end := raw.str("startArrowhead") != "", raw.str("endArrowhead") != ""
	switch {
	case start && end:
		e.Arrows = "both"
	case start:
		e.Arrows = "start"
	case end:
		e.Arrows = "end"
	default:
		e.Arrows = "none"
	}
	switch {
	case raw.flag("elbowed"):
		e.Route = "elbow"
	case raw["roundness"] != nil:
		e.Route = "curved"
	default:
		e.Route = "straight"
	}
}

// originalText is a text element's text as the agent sent it, before the
// plugin wrapped it to its box; a file without originalText has text only.
func originalText(text Raw) string {
	if s := text.str("originalText"); s != "" {
		return s
	}
	return text.str("text")
}

// colourName is c, a stored colour, as the vocabulary has it: the Palette
// name of its hex, else the hex in lower case when it is one. Anything else,
// nothing included, is left out: an element's colour is then not changed.
func colourName(c string) string {
	for name, hex := range Palette {
		if hex == c {
			return name
		}
	}
	if v, ok := HexColor(c); ok {
		return v
	}
	return ""
}

// boundTo is the id of the element a connector's binding names, "" when the
// binding is none or names nothing.
func boundTo(raw Raw, key string) string {
	binding, _ := raw[key].(map[string]any)
	return Raw(binding).str("elementId")
}

// isBoundText reports whether raw is a text bound to a container.
func isBoundText(raw Raw) bool {
	return raw.str("type") == "text" && raw.str("containerId") != ""
}

// isConnector reports whether t is an arrow or a line.
func isConnector(t string) bool {
	return t == "arrow" || t == "line"
}

// str is the key's value as a string, "" when it is none or not a string.
func (raw Raw) str(key string) string {
	s, _ := raw[key].(string)
	return s
}

// strs is the key's value as a list of strings, the ones that are strings.
func (raw Raw) strs(key string) []string {
	list, _ := raw[key].([]any)
	var out []string
	for _, v := range list {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// flag is the key's value as a bool, false when it is none or not true.
func (raw Raw) flag(key string) bool {
	b, _ := raw[key].(bool)
	return b
}

// number is the key's value when it is a number, 0 and false otherwise.
func (raw Raw) number(key string) (float64, bool) {
	f, ok := raw[key].(float64)
	return f, ok
}

// numberPtr is the key's value as the optional number an Element field
// holds, nil when the key is missing or not a number.
func (raw Raw) numberPtr(key string) *float64 {
	if f, ok := raw.number(key); ok {
		return ptr(f)
	}
	return nil
}

// point is where a connector starts (its first point) or ends (its last),
// plus its x and y; with no points, its x and y.
func (raw Raw) point(end bool) Point {
	x, _ := raw.number("x")
	y, _ := raw.number("y")
	p := Point{X: x, Y: y}
	pts, _ := raw["points"].([]any)
	if len(pts) == 0 {
		return p
	}
	i := 0
	if end {
		i = len(pts) - 1
	}
	if xy, ok := pts[i].([]any); ok && len(xy) == 2 {
		dx, xok := xy[0].(float64)
		dy, yok := xy[1].(float64)
		if xok && yok {
			p.X += dx
			p.Y += dy
		}
	}
	return p
}

// sortedKeys is the element's keys, sorted.
func (raw Raw) sortedKeys() []string {
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

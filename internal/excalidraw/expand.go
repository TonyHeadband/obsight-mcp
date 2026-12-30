package excalidraw

import (
	"math/rand/v2"
	"slices"
)

// nameTexts gives a new text element that stands alone its id, in place of
// the name the agent gave it or of nothing. The plugin reads only
// 8-character text ids from the Text Elements section and renames any other,
// marking the file dirty; so a text takes an id of its own, and its name
// stands for it within the request only: a connector naming it follows. A
// name that is a stored element's id is that element's and is left alone.
func (b *builder) nameTexts(in []Element) []Element {
	out := slices.Clone(in)
	renamed := map[string]string{}
	for i := range out {
		if out[i].Type != "text" || b.isStored(out[i].ID) {
			continue
		}
		id := b.newID(textIDLen)
		if name := out[i].ID; name != "" {
			renamed[name] = id
		}
		out[i].ID = id
	}
	for i := range out {
		if out[i].IsConnector() {
			if to, ok := renamed[out[i].From]; ok {
				out[i].From = to
			}
			if to, ok := renamed[out[i].To]; ok {
				out[i].To = to
			}
		}
	}
	return out
}

// expand writes e, a new element in its final box, as the plugin's
// structures: its raw element by role, and a text element bound to it when
// it has text. given tells whether the width was the agent's. It returns the
// element's id, the one it names or a random one; a deleted stored element
// under that id makes way for it. A connector's geometry waits for routing.
func (b *builder) expand(e Element, given bool) string {
	id := e.ID
	if id == "" {
		id = b.newID(idLen)
	}
	b.supersede(id)
	switch {
	case e.IsConnector():
		b.add(b.newConnector(id, e), "")
		b.reroute[id] = true
	case e.Type == "text":
		b.add(b.newStandaloneText(id, e, given), "")
	default:
		b.add(b.newShape(id, e), "")
	}
	if e.Text != "" && e.Type != "text" {
		b.add(b.newText(b.newID(textIDLen), id, e.Text, fontSize(e), b.raw[id].str("strokeColor"), b.raw[id]["groupIds"]), id)
		b.refit[id] = true
	}
	return id
}

// newShape is a rectangle, an ellipse or a diamond as the plugin writes one.
func (b *builder) newShape(id string, e Element) Raw {
	raw := b.base(id, e.Type, e)
	raw["x"], raw["y"], raw["width"], raw["height"] = *e.X, *e.Y, *e.Width, *e.Height
	raw["roundness"] = map[string]any{"type": 2.0}
	if e.Type == "rectangle" {
		raw["roundness"] = map[string]any{"type": 3.0}
	}
	if e.Type == "ellipse" {
		raw["arc"] = nil
	}
	return raw
}

// newConnector is an arrow or a line as the plugin writes one, before routing.
func (b *builder) newConnector(id string, e Element) Raw {
	raw := b.base(id, e.Type, e)
	raw["points"] = []any{}
	raw["startBinding"], raw["endBinding"] = nil, nil
	setArrowheads(raw, e.Arrows)
	setRoute(raw, e.Route)
	if e.Type == "line" {
		raw["polygon"] = false
	}
	return raw
}

// newStandaloneText is a text element as the plugin writes one, in its box.
func (b *builder) newStandaloneText(id string, e Element, given bool) Raw {
	raw := b.newText(id, "", e.Text, fontSize(e), colourHex(e.Color), b.groupIDs(e.Group))
	raw["textAlign"], raw["verticalAlign"] = "left", "top"
	w := 0.0
	if given {
		w = *e.Width
	}
	fitText(nil, raw, w)
	raw["x"], raw["y"], raw["width"], raw["height"] = *e.X, *e.Y, *e.Width, *e.Height
	return raw
}

// newText is a text element: the one bound to a container, when container is
// named, else one that stands alone. Its text is as the agent sent it, before
// it is laid out.
func (b *builder) newText(id, container, text string, size float64, stroke string, groups any) Raw {
	var containerID any
	if container != "" {
		containerID = container
	}
	raw := Raw{
		"id": id, "type": "text",
		"x": 0.0, "y": 0.0, "width": 0.0, "height": 0.0, "angle": 0.0,
		"strokeColor": stroke, "backgroundColor": "transparent", "fillStyle": "solid", "strokeWidth": float64(TextStrokeWidth), "strokeStyle": "solid",
		"roughness": 1.0, "opacity": 100.0, "groupIds": clone(groups), "frameId": nil, "locked": false,
		"boundElements": nil, "roundness": nil,
		"seed": nonce(), "version": 1.0, "versionNonce": nonce(), "isDeleted": false,
		"created": b.ms, "updated": b.ms,
		"fontFamily": float64(DefaultFontFamily), "fontSize": size, "lineHeight": LineHeight(DefaultFontFamily),
		"textAlign": "center", "verticalAlign": "middle",
		"containerId": containerID, "originalText": text, "rawText": text, "text": text,
		"autoResize": true, "baseFontSize": nil, "hasTextLink": false, "labelPosition": nil,
	}
	return raw
}

// base is what a shape and a connector share, with the colours, stroke and
// group sent for e; the keys are the reference's.
func (b *builder) base(id, typ string, e Element) Raw {
	stroke := "solid"
	if e.Stroke != "" {
		stroke = e.Stroke
	}
	return Raw{
		"id": id, "type": typ,
		"x": 0.0, "y": 0.0, "width": 0.0, "height": 0.0, "angle": 0.0,
		"strokeColor": colourHex(e.Color), "backgroundColor": fillHex(e.Fill), "strokeStyle": stroke, "strokeWidth": float64(ShapeStrokeWidth),
		"fillStyle": "solid", "roughness": 1.0, "opacity": 100.0, "groupIds": b.groupIDs(e.Group), "frameId": nil, "link": nil, "locked": false,
		"boundElements": []any{}, "roundness": nil,
		"seed": nonce(), "version": 1.0, "versionNonce": nonce(), "isDeleted": false,
		"created": b.ms, "updated": b.ms,
	}
}

// groupIDs is the groupIds of an element sent with a group name, none for "".
func (b *builder) groupIDs(name string) []any {
	if name == "" {
		return []any{}
	}
	return []any{b.groupID(name)}
}

// groupID is the id a group name has in this build: a stored element's own
// group keeps its id, so that new elements join it; any other name gets one
// random id, shared by everything in the build that names it.
func (b *builder) groupID(name string) string {
	if id, ok := b.groups[name]; ok {
		return id
	}
	id := b.newID(idLen)
	if b.own[name] {
		id = name
	}
	b.groups[name] = id
	return id
}

// setGroup puts raw in the group id, keeping the stored list when the first
// of its groups is already that one, so that a person's nested groups stay.
// It reports whether the list changed.
func setGroup(raw Raw, id string) bool {
	if ids, _ := raw["groupIds"].([]any); len(ids) > 0 && ids[0] == id {
		return false
	}
	raw["groupIds"] = []any{id}
	return true
}

// setArrowheads writes a connector's arrowheads as arrows names them. Left
// out, an arrow ends in a head and a line has none; none is a value of the
// vocabulary, and leaves an arrow without a head too.
func setArrowheads(raw Raw, arrows string) {
	var start, end any
	switch {
	case arrows == "both":
		start, end = "arrow", "arrow"
	case arrows == "start":
		start = "arrow"
	case arrows == "end":
		end = "arrow"
	case arrows == "" && raw.str("type") == "arrow":
		end = "arrow"
	}
	raw["startArrowhead"], raw["endArrowhead"] = start, end
}

// setRoute writes how a connector is drawn. An elbow arrow is elbowed, with
// the keys Excalidraw keeps for its fixed segments; a curved one has
// roundness; a straight one neither. A line is never elbowed, Excalidraw
// giving the elbow to arrows alone, and Validate refusing it on a line.
func setRoute(raw Raw, route string) {
	if raw.str("type") == "arrow" {
		raw["elbowed"] = route == "elbow"
		for _, k := range []string{"fixedSegments", "startIsSpecial", "endIsSpecial"} {
			if route == "elbow" {
				raw[k] = nil
			} else {
				delete(raw, k)
			}
		}
	}
	if route == "curved" {
		raw["roundness"] = map[string]any{"type": 2.0}
	} else {
		raw["roundness"] = nil
	}
}

const (
	idAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	idLen      = 20 // Excalidraw's own id
	textIDLen  = 8  // a text element's id, as the plugin's reader of Text Elements expects
)

// newID is an id no element of the scene or of the request has, n characters
// of the alphabet: idLen for a shape or a connector, as Excalidraw makes one,
// textIDLen for a text, which the plugin would otherwise rename on load.
func (b *builder) newID(n int) string {
	for {
		if id := randomID(n); !b.taken[id] {
			b.taken[id] = true
			return id
		}
	}
}

// randomID is n characters of the alphabet, chosen at random.
func randomID(n int) string {
	id := make([]byte, n)
	for i := range id {
		id[i] = idAlphabet[rand.Int32N(int32(len(idAlphabet)))]
	}
	return string(id)
}

// nonce is a seed or a version nonce as Excalidraw draws them, below 2^31.
func nonce() float64 {
	return float64(rand.Int32())
}

// clone is v copied all the way down, maps and lists included; cloneRaw an
// element. A build writes on the copies, never on the scene it was given.
func clone(v any) any {
	switch v := v.(type) {
	case Raw:
		return cloneRaw(v)
	case map[string]any:
		c := make(map[string]any, len(v))
		for k, x := range v {
			c[k] = clone(x)
		}
		return c
	case []any:
		c := make([]any, len(v))
		for i, x := range v {
			c[i] = clone(x)
		}
		return c
	}
	return v
}

func cloneRaw(raw Raw) Raw {
	c := make(Raw, len(raw))
	for k, v := range raw {
		c[k] = clone(v)
	}
	return c
}

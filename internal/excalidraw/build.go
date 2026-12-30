package excalidraw

import (
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"time"
)

// Options is how a scene is built. Direction lays out the new elements that
// come without a position, right when empty. Append keeps every stored
// element that was not sent; without it, the stored elements of the
// vocabulary's types that were not sent are removed.
type Options struct {
	Direction string
	Append    bool
}

// Build turns the elements an agent sent into the scene they make with the
// stored one. A new element, whose id names nothing stored, is expanded into
// the plugin's structures, sized from its text and laid out when it has no
// position. A stored one is copied and takes only the fields sent, so that
// nothing done to it outside the vocabulary is undone; a shape that moves or
// resizes takes its bound text with it, and the connectors bound to it are
// routed again. Without opt.Append, a stored element of the vocabulary's
// types that was not sent is removed with its text, and a connector bound to
// it loses that binding; elements of other types stay in both modes. The
// result keeps the stored order, then the new elements each followed by its
// text, in a new envelope with the stored files. A refusal from Validate is
// returned before anything is built. now is the created and updated of what
// is written.
func Build(in []Element, opt Options, stored Envelope, now time.Time) (Envelope, error) {
	b := newBuilder(opt, stored, now)
	if err := Validate(in, opt.Direction, b.known); err != nil {
		return Envelope{}, err
	}
	b.run(in)
	env := NewEnvelope(b.scene)
	if stored.Files != nil {
		env.Files = stored.Files
	}
	return env, nil
}

// KnownTypes maps every element's id of a stored scene to its Excalidraw
// type, and the text of another element to boundText: what Validate needs to
// tell a stored element from a new one.
func KnownTypes(env Envelope) map[string]string {
	types := make(map[string]string, len(env.Elements))
	for _, raw := range env.Elements {
		if id := raw.str("id"); id != "" {
			if isBoundText(raw) {
				types[id] = boundText
			} else {
				types[id] = raw.str("type")
			}
		}
	}
	return types
}

// builder is one run of Build: the scene as it is being written, and what
// the steps need of the request and of the stored elements.
type builder struct {
	ms     float64 // now in milliseconds, the created and updated of what is written
	append bool
	dir    string
	known  map[string]string  // the stored ids, as KnownTypes gives them
	stored []Element          // the stored scene as the vocabulary has it, in scene order
	orig   map[string]Raw     // the stored elements by id, as they were
	simple map[string]Element // them as the vocabulary has them, by id
	scene  []Raw              // the elements as written, in scene order
	raw    map[string]Raw     // them by id
	texts  map[string][]Raw   // the text bound to each container, by its id

	edited  map[string]bool   // the stored elements the request named
	moved   map[string]bool   // the shapes and texts whose box changed
	reroute map[string]bool   // the connectors to route again
	refit   map[string]bool   // the containers whose text is laid out again
	groups  map[string]string // the group id a group name has in this build
	own     map[string]bool   // the group names the stored elements carry
}

func newBuilder(opt Options, stored Envelope, now time.Time) *builder {
	b := &builder{
		ms: float64(now.UnixMilli()), append: opt.Append, dir: opt.Direction, known: KnownTypes(stored),
		orig: map[string]Raw{}, simple: map[string]Element{}, raw: map[string]Raw{}, texts: map[string][]Raw{},
		edited: map[string]bool{}, moved: map[string]bool{}, reroute: map[string]bool{}, refit: map[string]bool{},
		groups: map[string]string{}, own: map[string]bool{},
	}
	for _, raw := range stored.Elements {
		id := raw.str("id")
		if id == "" {
			b.scene = append(b.scene, cloneRaw(raw))
			continue
		}
		// Copied, so that no build changes the scene it was given; the
		// original stays to tell what the build changed.
		b.orig[id] = raw
		container := ""
		if isBoundText(raw) {
			container = raw.str("containerId")
		}
		b.add(cloneRaw(raw), container)
	}
	b.stored = Simplify(stored)
	for _, e := range b.stored {
		b.simple[e.ID] = e
		if e.Group != "" {
			b.own[e.Group] = true
		}
	}
	return b
}

// run is Build's steps, in order: size and place the request, expand or merge
// each element, route the connectors, remove what replace mode drops, list
// the bindings again, lay the bound text out again, and version the changes.
func (b *builder) run(in []Element) {
	sized := b.size(in)
	laid := Layout(sized, b.dir, b.stored)
	full := make([]Element, len(in))
	for i, e := range in {
		if b.isStored(e.ID) {
			full[i] = complete(e, b.simple[e.ID], laid[i])
			b.merge(e, full[i])
		} else {
			full[i] = laid[i]
			full[i].ID = b.expand(laid[i], in[i].Width != nil)
		}
	}
	b.route(full)
	b.remove()
	b.rebind()
	for id := range b.refit {
		if container := b.raw[id]; container != nil {
			for _, text := range b.texts[id] {
				fitText(container, text, 0)
			}
		}
	}
	b.touch()
}

// isStored reports whether id names a stored element.
func (b *builder) isStored(id string) bool {
	_, ok := b.known[id]
	return id != "" && ok
}

// add puts raw in the scene; a bound text is filed under its container.
func (b *builder) add(raw Raw, container string) {
	id := raw.str("id")
	b.raw[id] = raw
	b.scene = append(b.scene, raw)
	if container != "" {
		b.texts[container] = append(b.texts[container], raw)
	}
}

// size gives a new shape or text without a width or a height its box, from
// its text: as it is, unless a width was given, which the text is wrapped to
// first so that the box is as tall as the lines.
func (b *builder) size(in []Element) []Element {
	out := slices.Clone(in)
	for i := range out {
		e := &out[i]
		if e.IsConnector() || b.isStored(e.ID) || (e.Width != nil && e.Height != nil) {
			continue
		}
		t := *e
		t.Text = Wrap(e.Text, wrapWidth(*e), fontSize(*e))
		w, h := TextBox(t)
		if e.Width == nil {
			e.Width = ptr(w)
		}
		if e.Height == nil {
			e.Height = ptr(h)
		}
	}
	return out
}

// complete is a request element that names a stored one with every field it
// left out taken from the stored one: what the element comes to, which its
// text and its connectors are laid out by. Its position is the layout's; a
// size left out is the stored one, since Layout sizes only connectors.
func complete(e, s Element, laid Element) Element {
	if e.Text == "" {
		e.Text = s.Text
	}
	if e.Color == "" {
		e.Color = s.Color
	}
	if e.Fill == "" {
		e.Fill = s.Fill
	}
	if e.Stroke == "" {
		e.Stroke = s.Stroke
	}
	if e.FontSize == nil {
		e.FontSize = s.FontSize
	}
	if e.Arrows == "" {
		e.Arrows = s.Arrows
	}
	if e.Route == "" {
		e.Route = s.Route
	}
	if e.Group == "" {
		e.Group = s.Group
	}
	if e.From == "" && e.FromPoint == nil {
		e.From, e.FromPoint = s.From, s.FromPoint
	}
	if e.To == "" && e.ToPoint == nil {
		e.To, e.ToPoint = s.To, s.ToPoint
	}
	e.X, e.Y = laid.X, laid.Y
	if e.Width == nil {
		e.Width = s.Width
	}
	if e.Height == nil {
		e.Height = s.Height
	}
	return e
}

// expand writes e, a new element in its final box, as the plugin's
// structures: its raw element by role, and a text element bound to it when
// it has text. given tells whether the width was the agent's. It returns the
// element's id, the one it names or a random one. A connector's geometry
// waits for routing.
func (b *builder) expand(e Element, given bool) string {
	id := e.ID
	if id == "" {
		id = randomID()
	}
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
		b.add(b.newText(randomID(), id, e.Text, fontSize(e), b.raw[id].str("strokeColor"), b.raw[id]["groupIds"]), id)
		b.refit[id] = true
	}
	return id
}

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
		raw["strokeColor"], _ = HexColor(sent.Color)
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
			b.add(b.newText(randomID(), id, full.Text, fontSize(full), raw.str("strokeColor"), raw["groupIds"]), id)
			texts = b.texts[id]
		}
		for _, text := range texts {
			if sent.FontSize != nil {
				setFontSize(text, *full.FontSize)
			}
			if sent.Text != "" {
				text["originalText"] = full.Text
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
		b.add(b.newText(randomID(), id, full.Text, fontSize(full), raw.str("strokeColor"), raw["groupIds"]), id)
	}
	for _, text := range b.texts[id] {
		if sent.FontSize != nil {
			setFontSize(text, *full.FontSize)
		}
		if sent.Text != "" {
			text["originalText"] = full.Text
		}
	}
	b.refit[id] = true
}

// mergeText takes the text, font size and size sent for a stored text that
// stands alone: its text is not wrapped, the box follows it, unless a width
// is sent, which the text wraps to.
func (b *builder) mergeText(sent, full Element, raw Raw) {
	if raw.str("originalText") == "" {
		raw["originalText"] = raw.str("text") // a file the plugin wrote before originalText
	}
	if sent.FontSize != nil {
		setFontSize(raw, *full.FontSize)
	}
	if sent.Text != "" {
		raw["originalText"] = full.Text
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

// route writes the geometry of the connectors that need it: the new ones,
// those sent with an end or a route, and those bound to a shape that moved
// or resized. It runs before the removal, so that a connector losing its
// target keeps its end where the target's edge was. full is the request as
// applied; with the stored elements it was not sent, it is the scene the
// connectors are routed in.
func (b *builder) route(full []Element) {
	request := make(map[string]Element, len(full))
	for _, e := range full {
		if e.ID != "" {
			request[e.ID] = e
		}
	}
	var current []Element
	for _, s := range b.stored {
		if e, ok := request[s.ID]; ok {
			current = append(current, e)
			continue
		}
		current = append(current, s)
	}
	for _, e := range full {
		if !b.isStored(e.ID) {
			current = append(current, e)
		}
	}
	index := make(map[string]Element, len(current))
	for _, e := range current {
		index[e.ID] = e
	}
	for id := range b.moved {
		for _, c := range current {
			if c.IsConnector() && (c.From == id || c.To == id) {
				b.reroute[c.ID] = true
			}
		}
	}
	var toRoute []Element
	for _, c := range current {
		if c.IsConnector() && b.reroute[c.ID] {
			toRoute = append(toRoute, c)
		}
	}
	for i, c := range Layout(toRoute, b.dir, current) {
		b.writeRoute(b.raw[toRoute[i].ID], toRoute[i], *c.FromPoint, *c.ToPoint, index)
		b.refit[toRoute[i].ID] = true
	}
}

// writeRoute is a connector's geometry from its ends: x, y is the start and
// points run to the end, an elbow through the middle in three segments. A
// bound end carries its binding, on the side of the shape it meets.
func (b *builder) writeRoute(raw Raw, c Element, from, to Point, index map[string]Element) {
	dx, dy := to.X-from.X, to.Y-from.Y
	raw["x"], raw["y"] = from.X, from.Y
	raw["width"], raw["height"] = math.Abs(dx), math.Abs(dy)
	raw["points"] = connectorPoints(c, from, to, index)
	for _, end := range []struct {
		key, id string
		p       Point
	}{{"startBinding", c.From, from}, {"endBinding", c.To, to}} {
		box, bound := index[end.id]
		if end.id == "" || !bound {
			raw[end.key] = nil
			continue
		}
		fixed, _ := side(box, end.p)
		raw[end.key] = map[string]any{"elementId": end.id, "mode": "orbit", "fixedPoint": fixed}
	}
}

// connectorPoints is a connector's points from its ends: the two ends, or an
// elbow's three segments, vertical first when it leaves or enters a shape
// through its top or bottom, else horizontal first. A point the bend does
// not move is left out, so that an elbow with nowhere to bend is straight,
// but never the end: Excalidraw needs two points.
func connectorPoints(c Element, from, to Point, index map[string]Element) []any {
	dx, dy := to.X-from.X, to.Y-from.Y
	var pts [][2]float64
	if c.Route == "elbow" {
		vertical := math.Abs(dy) > math.Abs(dx)
		for _, end := range []struct {
			id string
			p  Point
		}{{c.From, from}, {c.To, to}} {
			if box, bound := index[end.id]; bound {
				_, vertical = side(box, end.p)
			}
		}
		if vertical {
			pts = [][2]float64{{0, 0}, {0, dy / 2}, {dx, dy / 2}, {dx, dy}}
		} else {
			pts = [][2]float64{{0, 0}, {dx / 2, 0}, {dx / 2, dy}, {dx, dy}}
		}
	} else {
		pts = [][2]float64{{0, 0}, {dx, dy}}
	}
	var out []any
	var prev [2]float64
	for i, p := range pts {
		if i > 0 && p == prev {
			continue
		}
		out = append(out, []any{p[0], p[1]})
		prev = p
	}
	if len(out) == 1 {
		out = append(out, []any{dx, dy})
	}
	return out
}

// side is where p lies on the box of e, an end Layout put on one of its
// edges: the facing side's middle as the fractions a binding's fixedPoint
// takes, and whether that side is the top or the bottom, which an elbow
// leaves and enters vertically.
func side(e Element, p Point) (fixed []any, vertical bool) {
	x, y, w, h := val(e.X), val(e.Y), val(e.Width), val(e.Height)
	left, right, top, bottom := math.Abs(p.X-x), math.Abs(x+w-p.X), math.Abs(p.Y-y), math.Abs(y+h-p.Y)
	switch min(left, right, top, bottom) {
	case left:
		return []any{0.0, 0.5}, false
	case right:
		return []any{1.0, 0.5}, false
	case top:
		return []any{0.5, 0.0}, true
	default:
		return []any{0.5, 1.0}, true
	}
}

// remove drops, in replace mode, the stored elements of the vocabulary's
// types that were not sent, and the text bound to them. A connector bound to
// a removed element loses that binding and keeps its end where it is.
func (b *builder) remove() {
	if b.append {
		return
	}
	removed := map[string]bool{}
	for _, raw := range b.scene {
		id := raw.str("id")
		if _, sent := b.edited[id]; !sent && b.orig[id] != nil && !isBoundText(raw) && inVocabulary(raw.str("type")) {
			removed[id] = true
		}
	}
	kept := b.scene[:0]
	for _, raw := range b.scene {
		id := raw.str("id")
		if removed[id] || removed[raw.str("containerId")] {
			delete(b.raw, id)
			delete(b.texts, id)
			continue
		}
		if isConnector(raw.str("type")) {
			for _, key := range []string{"startBinding", "endBinding"} {
				if removed[boundTo(raw, key)] {
					raw[key] = nil
				}
			}
		}
		kept = append(kept, raw)
	}
	b.scene = kept
}

// rebind lists, in each element's boundElements, the texts and connectors
// bound to it, the list Excalidraw follows when an element moves: the entries
// still bound in their stored order, then the new ones. An entry of another
// type is the plugin's own and stays.
func (b *builder) rebind() {
	bound := map[string][]any{}
	for _, raw := range b.scene {
		if raw.flag("isDeleted") {
			continue
		}
		if isConnector(raw.str("type")) {
			for _, key := range []string{"startBinding", "endBinding"} {
				if id := boundTo(raw, key); id != "" {
					bound[id] = append(bound[id], map[string]any{"id": raw.str("id"), "type": raw.str("type")})
				}
			}
		}
	}
	for _, raw := range b.scene {
		if id := raw.str("containerId"); isBoundText(raw) && !raw.flag("isDeleted") {
			bound[id] = append(bound[id], map[string]any{"id": raw.str("id"), "type": "text"})
		}
	}
	for _, raw := range b.scene {
		id := raw.str("id")
		v, ok := raw["boundElements"]
		if !ok || raw.flag("isDeleted") {
			continue
		}
		list, _ := v.([]any)
		var kept []any
		for _, e := range list {
			m, _ := e.(map[string]any)
			typ := Raw(m).str("type")
			if (!isConnector(typ) && typ != "text") || hasID(bound[id], Raw(m).str("id")) {
				kept = append(kept, e)
			}
		}
		for _, e := range bound[id] {
			if !hasID(kept, e.(map[string]any)["id"].(string)) {
				kept = append(kept, e)
			}
		}
		if len(kept) == 0 {
			if v == nil {
				continue
			}
			kept = []any{}
		}
		raw["boundElements"] = kept
	}
}

// hasID reports whether the entries of a boundElements list name id.
func hasID(list []any, id string) bool {
	for _, e := range list {
		if m, ok := e.(map[string]any); ok && m["id"] == id {
			return true
		}
	}
	return false
}

// touch versions what the build changed. A stored element the request named
// is an edit, so its version counts one more with a new nonce and updated
// now, as is any other element the build changed: a bound text moved or laid
// out again, a connector routed again or unbound, a shape whose boundElements
// changed. An element left as it was keeps its version.
func (b *builder) touch() {
	for _, raw := range b.scene {
		id := raw.str("id")
		orig := b.orig[id]
		if orig == nil {
			continue
		}
		if _, edited := b.edited[id]; !edited && reflect.DeepEqual(raw, orig) {
			continue
		}
		v, _ := orig.number("version")
		raw["version"] = max(v, 1) + 1
		raw["versionNonce"] = nonce()
		raw["updated"] = b.ms
	}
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
	id := randomID()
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

// setArrowheads writes the arrowheads of arrows: end for an arrow, none for a
// line, when it is left out.
func setArrowheads(raw Raw, arrows string) {
	var start, end any
	switch arrows {
	case "both":
		start, end = "arrow", "arrow"
	case "start":
		start = "arrow"
	case "end":
		end = "arrow"
	default:
		if raw.str("type") == "arrow" {
			end = "arrow"
		}
	}
	raw["startArrowhead"], raw["endArrowhead"] = start, end
}

// setRoute writes how a connector is drawn. An elbow arrow is elbowed, with
// the keys Excalidraw keeps for its fixed segments; a curved one has
// roundness; a straight one neither. A line is never elbowed, Excalidraw
// giving the elbow to arrows alone: it is drawn through the points routed
// for it.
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

// setFontSize sets a text's font size with the line height of its family.
func setFontSize(text Raw, size float64) {
	family, _ := text.number("fontFamily")
	text["fontSize"] = size
	text["lineHeight"] = LineHeight(int(family))
}

// fitText lays a text element out again: its originalText wrapped to
// maxWidth, the element sized to its lines, and placed in its container by
// its alignment, or on the middle of a connector. A text that stands alone
// has no container and wraps only to the maxWidth given it.
func fitText(container, text Raw, maxWidth float64) {
	size, _ := text.number("fontSize")
	family, _ := text.number("fontFamily")
	if container != nil {
		w, _ := container.number("width")
		maxWidth = textWidth(container.str("type"), w, size)
	}
	wrapped := Wrap(text.str("originalText"), maxWidth, size)
	text["text"] = wrapped
	text["width"], text["height"] = TextSize(wrapped, size, int(family))
	if container != nil {
		text["x"], text["y"] = textPosition(container, text)
	}
}

// textPosition is where a container's text sits, by Excalidraw's rule: a
// shape's within the shape's text area, by the text's own alignment; a
// connector's label on the middle of its first and last points.
func textPosition(container, text Raw) (x, y float64) {
	cx, _ := container.number("x")
	cy, _ := container.number("y")
	tw, _ := text.number("width")
	th, _ := text.number("height")
	typ := container.str("type")
	if isConnector(typ) {
		from, to := container.point(false), container.point(true)
		return (from.X+to.X)/2 - tw/2, (from.Y+to.Y)/2 - th/2
	}
	w, _ := container.number("width")
	h, _ := container.number("height")
	size, _ := text.number("fontSize")
	ox, oy := cx+5, cy+5
	switch typ {
	case "ellipse":
		ox += w / 2 * (1 - math.Sqrt2/2)
		oy += h / 2 * (1 - math.Sqrt2/2)
	case "diamond":
		ox += w / 4
		oy += h / 4
	}
	maxW, maxH := textWidth(typ, w, size), textHeight(typ, h)
	switch text.str("verticalAlign") {
	case "top":
		y = oy
	case "bottom":
		y = oy + maxH - th
	default:
		y = oy + maxH/2 - th/2
	}
	switch text.str("textAlign") {
	case "left":
		x = ox
	case "right":
		x = ox + maxW - tw
	default:
		x = ox + maxW/2 - tw/2
	}
	return x, y
}

// textWidth is how wide the text of a container may be, as Excalidraw's
// getBoundTextMaxWidth has it: the width the plugin re-wraps a bound text to
// when it loads a file, so the breaks stored here are the ones it draws. A
// shape's text keeps 5 pixels off each side, less inside an ellipse or a
// diamond; an arrow's label takes a share of the arrow's length, and never
// less than what a few words need.
func textWidth(typ string, w, fontSize float64) float64 {
	switch typ {
	case "arrow", "line":
		return max(0.7*w, 11*fontSize)
	case "ellipse":
		return math.Round(w/2*math.Sqrt2) - 10
	case "diamond":
		return math.Round(w/2) - 10
	}
	return w - 10
}

// textHeight is textWidth's for the height, of a shape.
func textHeight(typ string, h float64) float64 {
	switch typ {
	case "ellipse":
		return math.Round(h/2*math.Sqrt2) - 10
	case "diamond":
		return math.Round(h/2) - 10
	}
	return h - 10
}

// wrapWidth is the width the text of e wraps to: nothing unless a width was
// given, then the width of a text element, or the text area of a shape.
func wrapWidth(e Element) float64 {
	if e.Width == nil {
		return 0
	}
	if e.Type == "text" {
		return *e.Width
	}
	return textWidth(e.Type, *e.Width, fontSize(e))
}

// fontSize is e's font size, the default when none was given.
func fontSize(e Element) float64 {
	if e.FontSize != nil {
		return *e.FontSize
	}
	return DefaultFontSize
}

// colourHex is a colour of the vocabulary as the plugin stores it, black
// when none was given; fillHex the same for a fill, transparent for none.
func colourHex(name string) string {
	if name == "" {
		return Palette["black"]
	}
	hex, _ := HexColor(name)
	return hex
}

func fillHex(name string) string {
	if name == "" || name == "none" {
		return "transparent"
	}
	hex, _ := HexColor(name)
	return hex
}

// val is the number a pointer holds, 0 when nil.
func val(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

const idAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

// randomID is an id as Excalidraw makes one: 20 characters, letters and
// digits.
func randomID() string {
	id := make([]byte, 20)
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

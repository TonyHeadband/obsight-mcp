package excalidraw

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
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
// position; a text element's id is the plugin's own, 8 characters, so the
// name an agent gives a text stands for it within the request only. A stored
// one is copied and takes only the fields sent, so that nothing done to it
// outside the vocabulary is undone; a shape that moves or resizes takes its
// bound text with it, and the connectors bound to it are routed again.
// Without opt.Append, a stored element of the vocabulary's types that was not
// sent is removed with its text, and a connector bound to it loses that
// binding; elements of other types stay in both modes. The result keeps the
// stored order, then the new elements each followed by its text, in a new
// envelope with the stored files. A refusal from Validate, or of a text that
// its width would cut mid-word, is returned before anything is built; a
// connector's label is not checked, its wrap width being floored at 0.7 of
// the arrow's length and at 11 times the font size, and the arrow growing
// with it. now is the created and updated of what is written.
func Build(in []Element, opt Options, stored Envelope, now time.Time) (Envelope, error) {
	b := newBuilder(opt, in, stored, now)
	if err := Validate(in, opt.Direction, b.known); err != nil {
		return Envelope{}, err
	}
	if err := b.checkWords(in); err != nil {
		return Envelope{}, err
	}
	b.run(in)
	env := NewEnvelope(b.scene)
	if stored.Files != nil {
		env.Files = stored.Files
	}
	return env, nil
}

// KnownTypes maps the id of every live element of a stored scene to its
// Excalidraw type, and the text of another element to boundText: what
// Validate needs to tell a stored element from a new one. An element marked
// deleted is not stored to an agent, which Simplify does not report: an end
// naming it is refused, and an element sent with its id is a new one.
func KnownTypes(env Envelope) map[string]string {
	types := make(map[string]string, len(env.Elements))
	for _, raw := range env.Elements {
		if id := raw.str("id"); id != "" && !raw.flag("isDeleted") {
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
	taken   map[string]bool   // the ids spoken for, so that one the build makes is new
}

func newBuilder(opt Options, in []Element, stored Envelope, now time.Time) *builder {
	b := &builder{
		ms: float64(now.UnixMilli()), append: opt.Append, dir: opt.Direction, known: KnownTypes(stored),
		orig: map[string]Raw{}, simple: map[string]Element{}, raw: map[string]Raw{}, texts: map[string][]Raw{},
		edited: map[string]bool{}, moved: map[string]bool{}, reroute: map[string]bool{}, refit: map[string]bool{},
		groups: map[string]string{}, own: map[string]bool{}, taken: map[string]bool{},
	}
	// The ids the request brings are spoken for before the run starts, so
	// that an id generated for an early element cannot collide with a name
	// the run adds later.
	for _, e := range in {
		if e.ID != "" {
			b.taken[e.ID] = true
		}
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

// run is Build's steps, in order: give new texts their ids, size and place
// the request, expand or merge each element, route the connectors, remove
// what replace mode drops, list the bindings again, lay the bound text out
// again, and version the changes.
func (b *builder) run(in []Element) {
	in = b.nameTexts(in)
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

// checkWords refuses a text that the width it is wrapped to would cut
// mid-word. That width is the one the agent gives a new element, or, for a
// stored element whose text, width or font size is sent, the box it will
// have: Excalidraw wraps to the same width when it loads the file and breaks
// a word rather than clipping it, which its layout checker counts an error,
// so the agent is told to widen the shape or shorten the text instead.
// Nothing is checked when there is no width to wrap to: a new element
// without a width is sized to its text, and a stored text that stands alone
// follows its text unless a width is sent, its box growing with it. A
// connector's label is not checked either, for the reason Build's comment
// gives.
func (b *builder) checkWords(in []Element) error {
	for _, e := range in {
		if e.IsConnector() {
			continue
		}
		text, width, size := e.Text, e.Width, fontSize(e)
		if s, stored := b.simple[e.ID]; stored {
			if e.Text == "" && e.Width == nil && e.FontSize == nil {
				continue
			}
			if e.Type == "text" && e.Width == nil {
				continue
			}
			if e.Text == "" {
				text = s.Text
			}
			width = orElse(e.Width, s.Width)
			if e.FontSize == nil {
				size = fontSize(Element{FontSize: s.FontSize})
			}
		} else if e.Width == nil {
			continue
		}
		if width == nil || text == "" {
			continue
		}
		maxWidth := wrapWidth(Element{Type: e.Type, Width: width, FontSize: ptr(size)})
		for _, para := range strings.Split(text, "\n") {
			for _, word := range strings.Split(para, " ") {
				if word != "" && TextWidth(word, size) > maxWidth {
					// The width named is the one measured, the text area a
					// shape keeps off its edges, not the box itself.
					return &ValidationError{Msg: fmt.Sprintf("text %q does not fit width %.0f without breaking a word; widen the shape or shorten the text", text, maxWidth)}
				}
			}
		}
	}
	return nil
}

// orElse is a's pointer when it has one, else b's: a field sent, or the stored one.
func orElse(a, b *float64) *float64 {
	if a != nil {
		return a
	}
	return b
}

// add puts raw in the scene; a bound text is filed under its container.
func (b *builder) add(raw Raw, container string) {
	id := raw.str("id")
	b.raw[id] = raw
	b.taken[id] = true
	b.scene = append(b.scene, raw)
	if container != "" {
		b.texts[container] = append(b.texts[container], raw)
	}
}

// supersede takes a deleted stored element out of the scene, with the text
// bound to it, so that a new element sent under its id takes its place
// instead of doubling it, and is versioned as new. Nothing is done for an
// id no deleted element carries.
func (b *builder) supersede(id string) {
	if stale, ok := b.orig[id]; !ok || !stale.flag("isDeleted") {
		return
	}
	kept := b.scene[:0]
	for _, raw := range b.scene {
		if raw.str("id") == id || (isBoundText(raw) && raw.str("containerId") == id) {
			delete(b.orig, raw.str("id"))
			delete(b.raw, raw.str("id"))
			continue
		}
		kept = append(kept, raw)
	}
	b.scene = kept
	delete(b.raw, id)
	delete(b.texts, id)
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

// val is the number a pointer holds, 0 when nil.
func val(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

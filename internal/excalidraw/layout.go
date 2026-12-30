package excalidraw

import "math"

// The gaps of the layout, in pixels: from one rank to the next, 120 instead
// when a connector of the request carries a label, which needs the room;
// between the elements stacked in a rank; and between the loose elements.
const (
	rankGap         = 80
	labelledRankGap = 120
	stackGap        = 60
	looseGap        = 80
)

// noRank is the rank of an element no connector names: it takes no part in
// the layers and goes with the loose elements.
const noRank = -1

// Layout returns copies of els with x and y filled, placing along the
// connectors the elements that come without them. In dir, right (the default
// for "") or down, every element a connector names has a rank, the longest
// chain of connectors to it from a source, an element nothing points at: a
// rank is a column for right and a row for down, 80 past the previous one,
// 120 when a connector of the request carries a label, and its elements
// stack 60 apart, past the positioned elements of the rank, from the lowest
// of the previous rank's elements that point into it. A rank with a
// positioned element starts there, and an element no connector names takes a
// row 80 below everything else (a column to the right for down). The stored
// elements take part in the ranking and never move; a request element that
// matches one by id, sent without x and y, is that element and sits where it
// does, and in a cycle it is what the others are placed from. A connector
// takes its ends from what it names, never from x and y: a free end keeps its
// point, a bound end is the middle of the facing side of the shape, and x, y,
// width and height are the box of the two ends.
func Layout(els []Element, dir string, stored []Element) []Element {
	l := newLayout(els, stored)
	l.place(dir == DirDown)
	out := make([]Element, len(els))
	for i, e := range els {
		if e.IsConnector() {
			from, to := l.ends(l.nodes[i].e)
			e.FromPoint, e.ToPoint = &from, &to
			e.X, e.Y = ptr(min(from.X, to.X)), ptr(min(from.Y, to.Y))
			e.Width, e.Height = ptr(math.Abs(to.X-from.X)), ptr(math.Abs(to.Y-from.Y))
		} else {
			e.X, e.Y = ptr(l.nodes[i].x), ptr(l.nodes[i].y)
		}
		out[i] = e
	}
	return out
}

// layoutNode is an element as the layout sees it: e, laid when the layout
// gives it its place (an element of the request without x and y), and its box.
type layoutNode struct {
	e          Element
	laid       bool
	x, y, w, h float64
}

// layout is one run of Layout: its elements in input order, the request's
// first; the node each id names; the gap from one rank to the next; and the
// edges of the connectors, from → to as nodes, in input order.
type layout struct {
	nodes []*layoutNode
	index map[string]int
	gap   float64
	edges [][2]int
}

// newLayout gathers the elements of a run. A request element that matches a
// stored one by id takes the stored geometry and ends for what it leaves out,
// since a field not sent is not changed, and stands for it; the stored ones
// nothing in the request matches follow. An edge is a connector's from → to
// where both name an element.
func newLayout(els, stored []Element) *layout {
	byID := map[string]Element{}
	for _, s := range stored {
		if s.ID != "" {
			byID[s.ID] = s
		}
	}
	l := &layout{index: map[string]int{}, gap: rankGap}
	for _, e := range els {
		if e.IsConnector() && e.Text != "" {
			l.gap = labelledRankGap
		}
		if s, ok := byID[e.ID]; ok {
			e = anchored(e, s)
		}
		l.add(e, e.X == nil && !e.IsConnector())
	}
	for _, s := range stored {
		if _, ok := l.index[s.ID]; !ok {
			l.add(s, false)
		}
	}
	for _, n := range l.nodes {
		e := n.e
		if !e.IsConnector() || e.From == "" || e.To == "" {
			continue
		}
		from, hasFrom := l.index[e.From]
		to, hasTo := l.index[e.To]
		if hasFrom && hasTo {
			l.edges = append(l.edges, [2]int{from, to})
		}
	}
	return l
}

// add appends e as a node. An id names the first node that carries it.
func (l *layout) add(e Element, laid bool) {
	n := &layoutNode{e: e, laid: laid}
	if e.X != nil {
		n.x, n.y = *e.X, *e.Y
	}
	if e.Width != nil {
		n.w = *e.Width
	}
	if e.Height != nil {
		n.h = *e.Height
	}
	l.nodes = append(l.nodes, n)
	if _, ok := l.index[e.ID]; e.ID != "" && !ok {
		l.index[e.ID] = len(l.nodes) - 1
	}
}

// anchored is e once it matches the stored element s by id: what e leaves
// out is s's, since a field not sent is not changed.
func anchored(e, s Element) Element {
	if e.X == nil {
		e.X, e.Y = s.X, s.Y
	}
	if e.Width == nil {
		e.Width = s.Width
	}
	if e.Height == nil {
		e.Height = s.Height
	}
	if e.From == "" && e.FromPoint == nil {
		e.From, e.FromPoint = s.From, s.FromPoint
	}
	if e.To == "" && e.ToPoint == nil {
		e.To, e.ToPoint = s.To, s.ToPoint
	}
	return e
}

// ranks gives each node its rank, the longest chain of connectors to it from
// a source, or noRank when no connector names it. Sources are peeled off one
// rank at a time and each element is peeled once, so a chain longer than the
// elements cannot grow. A cycle has no source, and a graph that is all cycle
// has nothing to peel from the start: whenever nothing is left to peel, seed
// starts the peeling again. It keeps the rank it has (0 when it has none) and
// the elements after it follow one rank at a time, so a cycle ends with its
// elements one after the other from there.
func (l *layout) ranks() []int {
	n := len(l.nodes)
	rank := make([]int, n)
	indeg := make([]int, n)
	out := make([][]int, n)
	inEdge := make([]bool, n)
	for i := range rank {
		rank[i] = noRank
	}
	for _, e := range l.edges {
		out[e[0]] = append(out[e[0]], e[1])
		indeg[e[1]]++
		inEdge[e[0]], inEdge[e[1]] = true, true
	}
	var queue []int
	for i := range indeg {
		if inEdge[i] && indeg[i] == 0 {
			rank[i] = 0
			queue = append(queue, i)
		}
	}
	done := make([]bool, n)
	for {
		if len(queue) == 0 {
			i := l.seed(done, inEdge)
			if i < 0 {
				break
			}
			rank[i] = max(rank[i], 0)
			queue = append(queue, i)
		}
		u := queue[0]
		queue = queue[1:]
		done[u] = true
		for _, v := range out[u] {
			indeg[v]--
			if done[v] {
				continue
			}
			rank[v] = max(rank[v], rank[u]+1)
			if indeg[v] == 0 {
				queue = append(queue, v)
			}
		}
	}
	return rank
}

// seed is the element that starts the peeling again when nothing is left to
// peel: one still in an edge and not peeled, a positioned one first since it
// stays where it is and anchors the rest, as a stored element anchors a new
// one; else the first in input order. It is −1 when every element in an edge
// is peeled.
func (l *layout) seed(done, inEdge []bool) int {
	first := -1
	for i := range done {
		if !inEdge[i] || done[i] {
			continue
		}
		if !l.nodes[i].laid {
			return i
		}
		if first < 0 {
			first = i
		}
	}
	return first
}

// place gives every node its box: rank by rank, then the loose elements. The
// ranks run along x for right and along y for down.
func (l *layout) place(down bool) {
	rank := l.ranks()
	last := noRank
	for _, r := range rank {
		last = max(last, r)
	}
	byRank := make([][]*layoutNode, last+1)
	for i, n := range l.nodes {
		if r := rank[i]; r >= 0 {
			byRank[r] = append(byRank[r], n)
		}
	}
	var prev []*layoutNode
	for r, ns := range byRank {
		// A rank with a positioned element starts at the smallest of their
		// positions along the way; else the gap, 80 or 120 behind a labelled
		// arrow, past the previous rank's farthest edge, and at 0 with no rank
		// before it.
		start, positioned := 0.0, false
		for _, n := range ns {
			if p, _ := n.along(down); !n.laid && (!positioned || p < start) {
				start, positioned = p, true
			}
		}
		if !positioned && len(prev) > 0 {
			start = farEdge(prev, down) + l.gap
		}
		// The stack starts level with the lowest of the previous rank's
		// elements that point into this rank, and past the positioned elements
		// of the rank, so that nothing is laid out on top of one.
		cursor, pointed := 0.0, false
		for _, e := range l.edges {
			if rank[e[0]] == r-1 && rank[e[1]] == r {
				if p, _ := l.nodes[e[0]].across(down); !pointed || p < cursor {
					cursor, pointed = p, true
				}
			}
		}
		for _, n := range ns {
			if p, span := n.across(down); !n.laid && p+span+stackGap > cursor {
				cursor = p + span + stackGap
			}
		}
		for _, n := range ns {
			if n.laid {
				n.put(down, start, cursor)
				_, span := n.across(down)
				cursor += span + stackGap
			}
		}
		prev = ns
	}
	// The loose elements take a row 80 below the bottom of everything else,
	// from 0 along the way, each 80 after the previous one; with nothing
	// else, the row starts at 0.
	far, any := 0.0, false
	for i, n := range l.nodes {
		if n.e.IsConnector() || (n.laid && rank[i] == noRank) {
			continue
		}
		if p, span := n.across(down); !any || p+span > far {
			far, any = p+span, true
		}
	}
	cursor, row := 0.0, 0.0
	if any {
		row = far + looseGap
	}
	for i, n := range l.nodes {
		if n.laid && rank[i] == noRank {
			n.put(down, cursor, row)
			_, span := n.along(down)
			cursor += span + looseGap
		}
	}
}

// farEdge is the greatest far edge of the nodes ns along the way the ranks
// run.
func farEdge(ns []*layoutNode, down bool) float64 {
	p, span := ns[0].along(down)
	far := p + span
	for _, n := range ns[1:] {
		if p, span := n.along(down); p+span > far {
			far = p + span
		}
	}
	return far
}

// along is where the node is and how wide it is along the way the ranks run:
// x for right, y for down.
func (n *layoutNode) along(down bool) (pos, span float64) {
	if down {
		return n.y, n.h
	}
	return n.x, n.w
}

// across is the same across the ranks: y for right, x for down.
func (n *layoutNode) across(down bool) (pos, span float64) {
	if down {
		return n.x, n.w
	}
	return n.y, n.h
}

// put places the node at along and across.
func (n *layoutNode) put(down bool, along, across float64) {
	if down {
		n.y, n.x = along, across
		return
	}
	n.x, n.y = along, across
}

// ends is where the connector c starts and ends. A free end is its point (the
// origin when there is nothing). A bound end is the middle of the side of the
// element it names that faces the other end: a vertical side (left or right)
// when the two lie more beside each other than above each other, else a
// horizontal one (top or bottom).
func (l *layout) ends(c Element) (from, to Point) {
	from = l.end(c.From, c.FromPoint, c.To, c.ToPoint, 1)
	to = l.end(c.To, c.ToPoint, c.From, c.FromPoint, -1)
	return from, to
}

// end is one end of ends. tie is the side that faces an other end at the very
// same place: the bottom for a start, the top for an end.
func (l *layout) end(id string, p *Point, otherID string, otherP *Point, tie float64) Point {
	if id == "" {
		if p == nil {
			return Point{}
		}
		return *p
	}
	n := l.node(id)
	cx, cy := n.x+n.w/2, n.y+n.h/2
	other := Point{cx, cy}
	switch {
	case otherID != "":
		m := l.node(otherID)
		other = Point{m.x + m.w/2, m.y + m.h/2}
	case otherP != nil:
		other = *otherP
	}
	dx, dy := other.X-cx, other.Y-cy
	if math.Abs(dx) > math.Abs(dy) {
		return Point{cx + math.Copysign(n.w/2, dx), cy}
	}
	if dy == 0 {
		dy = tie
	}
	return Point{cx, cy + math.Copysign(n.h/2, dy)}
}

// node is the element an id names, or an empty box at the origin for an id
// nothing has (Validate refuses one before the layout).
func (l *layout) node(id string) *layoutNode {
	if i, ok := l.index[id]; ok {
		return l.nodes[i]
	}
	return &layoutNode{}
}

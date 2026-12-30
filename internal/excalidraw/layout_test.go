package excalidraw

import (
	"testing"
	"time"
)

func shape(id string, x, y float64) Element {
	e := Element{ID: id, Type: "rectangle"}
	e.X, e.Y, e.Width, e.Height = ptr(x), ptr(y), ptr(200.0), ptr(100.0)
	return e
}
func sized(id string) Element { // 200 × 100, no position
	e := Element{ID: id, Type: "rectangle"}
	e.Width, e.Height = ptr(200.0), ptr(100.0)
	return e
}
func arrow(from, to string) Element { return Element{Type: "arrow", From: from, To: to} }
func at(t *testing.T, els []Element, id string) (x, y float64) {
	t.Helper()
	for _, e := range els {
		if e.ID == id {
			return *e.X, *e.Y
		}
	}
	t.Fatalf("no element %q", id)
	return 0, 0
}

func TestLayoutRight(t *testing.T) {
	got := Layout([]Element{sized("a"), sized("b"), sized("c"), arrow("a", "b"), arrow("b", "c")}, DirRight, nil)
	for id, want := range map[string][2]float64{"a": {0, 0}, "b": {280, 0}, "c": {560, 0}} {
		if x, y := at(t, got, id); x != want[0] || y != want[1] {
			t.Errorf("%s at %v %v, want %v", id, x, y, want)
		}
	}
}

func TestLayoutDown(t *testing.T) {
	got := Layout([]Element{sized("a"), sized("b"), arrow("a", "b")}, DirDown, nil)
	if x, y := at(t, got, "b"); x != 0 || y != 180 {
		t.Errorf("b at %v %v, want 0 180", x, y)
	}
}

func TestLayoutWithinRank(t *testing.T) {
	// a → b, a → c: b and c share a column and stack with 60 between.
	got := Layout([]Element{sized("a"), sized("b"), sized("c"), arrow("a", "b"), arrow("a", "c")}, DirRight, nil)
	if x, y := at(t, got, "c"); x != 280 || y != 160 {
		t.Errorf("c at %v %v, want 280 160", x, y)
	}
}

func TestLayoutLabelledArrowGap(t *testing.T) {
	// An arrow with a label needs room for it: a rank starts 120 past the previous one, not 80.
	got := Layout([]Element{sized("a"), sized("b"), {Type: "arrow", From: "a", To: "b", Text: "yes"}}, DirRight, nil)
	if x, y := at(t, got, "b"); x != 320 || y != 0 {
		t.Errorf("b at %v %v, want 320 0", x, y)
	}
	got = Layout([]Element{sized("a"), sized("b"), {Type: "arrow", From: "a", To: "b", Text: "yes"}}, DirDown, nil)
	if x, y := at(t, got, "b"); x != 0 || y != 220 { // a is 100 tall
		t.Errorf("down: b at %v %v, want 0 220", x, y)
	}
}

func TestLayoutLooseAndPositioned(t *testing.T) {
	// A positioned element stays. Two unconnected ones form a row below everything else.
	got := Layout([]Element{shape("p", 1000, 100), sized("l1"), sized("l2")}, DirRight, nil)
	for id, want := range map[string][2]float64{"p": {1000, 100}, "l1": {0, 280}, "l2": {280, 280}} {
		if x, y := at(t, got, id); x != want[0] || y != want[1] {
			t.Errorf("%s at %v %v, want %v", id, x, y, want)
		}
	}
}

func TestLayoutAnchorsOnStored(t *testing.T) {
	got := Layout([]Element{sized("b"), arrow("a", "b")}, DirRight, []Element{shape("a", 1000, 100)})
	if x, y := at(t, got, "b"); x != 1280 || y != 100 {
		t.Errorf("b at %v %v, want 1280 100", x, y)
	}
}

func TestLayoutCycle(t *testing.T) {
	// p marks the scene: dropped to the loose row, a and b would sit below it at y 280. As ranks they sit beside each other at the top.
	done := make(chan []Element, 1)
	go func() {
		done <- Layout([]Element{sized("a"), sized("b"), arrow("a", "b"), arrow("b", "a"), shape("p", 1000, 100)}, DirRight, nil)
	}()
	select {
	case got := <-done:
		for id, want := range map[string][2]float64{"a": {0, 0}, "b": {280, 0}, "p": {1000, 100}} {
			if x, y := at(t, got, id); x != want[0] || y != want[1] {
				t.Errorf("%s at %v %v, want %v", id, x, y, want)
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("layout does not end on a cycle")
	}
}

func TestLayoutCycleAnchorsOnStored(t *testing.T) {
	// A new element in a cycle with a stored one goes after it: the stored element starts the cycle, as it anchors what it points at.
	got := Layout([]Element{sized("b"), arrow("a", "b"), arrow("b", "a")}, DirRight, []Element{shape("a", 1000, 100)})
	if x, y := at(t, got, "b"); x != 1280 || y != 100 {
		t.Errorf("b at %v %v, want 1280 100", x, y)
	}
}

func TestLayoutStacksPastPositioned(t *testing.T) {
	// c shares the rank of the stored b: it starts in b's column, 60 below b, not on it. down is the mirror: 60 to the right of b's width.
	stored := []Element{shape("a", 0, 0), shape("b", 500, 0), {ID: "k", Type: "arrow", From: "a", To: "b"}}
	if x, y := at(t, Layout([]Element{sized("c"), arrow("a", "c")}, DirRight, stored), "c"); x != 500 || y != 160 {
		t.Errorf("right: c at %v %v, want 500 160", x, y)
	}
	stored = []Element{shape("a", 0, 0), shape("b", 0, 500), {ID: "k", Type: "arrow", From: "a", To: "b"}}
	if x, y := at(t, Layout([]Element{sized("c"), arrow("a", "c")}, DirDown, stored), "c"); x != 260 || y != 500 {
		t.Errorf("down: c at %v %v, want 260 500", x, y)
	}
}

func TestLayoutConnectorEnds(t *testing.T) {
	// a above b: the arrow leaves a's bottom edge (100, 100) and enters b's top edge (100, 300).
	// b sits at y 300, so its top edge is at 300 and its centre at 350: the end is the edge, as an arrow starts and ends at edges.
	a := Layout([]Element{arrow("a", "b")}, DirRight, []Element{shape("a", 0, 0), shape("b", 0, 300)})[0]
	if a.FromPoint.X != 100 || a.FromPoint.Y != 100 || a.ToPoint.X != 100 || a.ToPoint.Y != 300 || *a.Width != 0 || *a.Height != 200 {
		t.Errorf("bound arrow %v → %v, size %v %v", *a.FromPoint, *a.ToPoint, *a.Width, *a.Height)
	}
	free := Layout([]Element{{Type: "line", FromPoint: &Point{5, 7}, ToPoint: &Point{25, 2}}}, DirRight, nil)[0]
	if *free.X != 5 || *free.Y != 2 || *free.Width != 20 || *free.Height != 5 {
		t.Errorf("free line at %v %v, size %v %v", *free.X, *free.Y, *free.Width, *free.Height)
	}
}

func TestLayoutDownStackAndLoose(t *testing.T) {
	// The mirror of right: b and c share a row, 60 to the right of each other from a's x; l is a column right of everything.
	got := Layout([]Element{sized("a"), sized("b"), sized("c"), arrow("a", "b"), arrow("a", "c"), sized("l")}, DirDown, nil)
	for id, want := range map[string][2]float64{"a": {0, 0}, "b": {0, 180}, "c": {260, 180}, "l": {540, 0}} {
		if x, y := at(t, got, id); x != want[0] || y != want[1] {
			t.Errorf("%s at %v %v, want %v", id, x, y, want)
		}
	}
}

func TestLayoutAllLoose(t *testing.T) {
	// Nothing to be below: the row starts at 0.
	got := Layout([]Element{sized("l1"), sized("l2")}, DirRight, nil)
	for id, want := range map[string][2]float64{"l1": {0, 0}, "l2": {280, 0}} {
		if x, y := at(t, got, id); x != want[0] || y != want[1] {
			t.Errorf("%s at %v %v, want %v", id, x, y, want)
		}
	}
}

func TestLayoutStoredElementStays(t *testing.T) {
	// A stored element sent back without x and y is that element: it keeps its place and anchors the new one after it. No direction is right.
	got := Layout([]Element{{ID: "a", Type: "rectangle"}, sized("b"), arrow("a", "b")}, "", []Element{shape("a", 1000, 100)})
	for id, want := range map[string][2]float64{"a": {1000, 100}, "b": {1280, 100}} {
		if x, y := at(t, got, id); x != want[0] || y != want[1] {
			t.Errorf("%s at %v %v, want %v", id, x, y, want)
		}
	}
}

func TestLayoutStoredConnectorEnds(t *testing.T) {
	// A stored arrow sent back without ends keeps them, and its ends are taken afresh: beside each other, a shape is met at its left or right side.
	k := Layout([]Element{{ID: "k", Type: "arrow"}}, DirRight, []Element{shape("a", 0, 0), shape("b", 400, 0), {ID: "k", Type: "arrow", From: "a", To: "b"}})[0]
	if k.FromPoint.X != 200 || k.FromPoint.Y != 50 || k.ToPoint.X != 400 || k.ToPoint.Y != 50 || *k.X != 200 || *k.Width != 200 || *k.Height != 0 {
		t.Errorf("stored arrow %v → %v, at %v %v, size %v %v", *k.FromPoint, *k.ToPoint, *k.X, *k.Y, *k.Width, *k.Height)
	}
}

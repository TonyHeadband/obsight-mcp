package excalidraw

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func TestCheckClean(t *testing.T) {
	env := mustBuild(t, sample(), Options{Direction: DirRight})
	if issues := Check(env); len(issues) != 0 {
		t.Fatalf("the sample should be clean: %+v", issues)
	}
}

func TestCheckText(t *testing.T) {
	// A label wider than its box: error text_overflow.
	env := mustBuild(t, []Element{{Type: "rectangle", Text: "a fairly long label", X: ptr(0.0), Y: ptr(0.0), Width: ptr(60.0), Height: ptr(25.0)}}, Options{})
	// Build refuses a label that would break a word, so widen the box past one word and let the
	// plugin's own re-wrap stand in: shrink the stored container after the build.
	byID(env, rectID(env))["width"] = 30.0
	issues := Check(env)
	if len(issues) == 0 || issues[0].Code != "text_overflow" || issues[0].Severity != "error" || !strings.Contains(issues[0].Message, "does not fit inside") {
		t.Fatalf("%+v", issues)
	}
	// A word broken mid-way: error word_break.
	env = mustBuild(t, []Element{{Type: "rectangle", Text: "Database", X: ptr(0.0), Y: ptr(0.0)}}, Options{})
	text := textOf(env, rectID(env))
	text["originalText"], text["text"] = "Database", "Databas\ne"
	issues = Check(env)
	if len(issues) == 0 || issues[0].Code != "word_break" {
		t.Fatalf("%+v", issues)
	}
}

func TestCheckArrows(t *testing.T) {
	// An arrow through a third shape: error arrow_through_shape. A detached end near a shape:
	// warning unbound_arrow_end. A detour: warning arrow_detour.
	third := Element{ID: "c", Type: "rectangle", X: ptr(200.0), Y: ptr(40.0), Width: ptr(60.0), Height: ptr(20.0)}
	env := mustBuild(t, []Element{
		{ID: "a", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)},
		{ID: "b", Type: "rectangle", X: ptr(400.0), Y: ptr(0.0)},
		third,
		{Type: "arrow", From: "a", To: "b"},
	}, Options{})
	codes := issueCodes(Check(env))
	if !slices.Contains(codes, "arrow_through_shape") {
		t.Errorf("an arrow from a to b runs through c: %v", codes)
	}
	// The brief's line ran inside the default rectangle, and a connector a shape holds entirely
	// is exempt; 10 px off the edge, from outside, is the detached end the check is for.
	env = mustBuild(t, []Element{
		{ID: "a", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)},
		{Type: "line", FromPoint: &Point{210, 50}, ToPoint: &Point{290, 50}},
	}, Options{})
	if codes := issueCodes(Check(env)); !slices.Contains(codes, "unbound_arrow_end") {
		t.Errorf("a free end 10 px off a's edge: %v", codes)
	}
	env = mustBuild(t, []Element{
		{ID: "a", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)},
		{Type: "line", FromPoint: &Point{100, 50}, ToPoint: &Point{180, 50}},
	}, Options{})
	if codes := issueCodes(Check(env)); slices.Contains(codes, "unbound_arrow_end") {
		t.Errorf("a line a holds entirely is no detached end: %v", codes)
	}
	// Diagram too wide: warning diagram_aspect.
	wide := mustBuild(t, []Element{{ID: "a", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)}, {ID: "b", Type: "rectangle", X: ptr(2000.0), Y: ptr(0.0)}}, Options{})
	if codes := issueCodes(Check(wide)); !slices.Contains(codes, "diagram_aspect") {
		t.Errorf("2000 px wide, 100 tall: %v", codes)
	}
}

func TestCheckRotatedShape(t *testing.T) {
	// A long rectangle turned 90° about its centre reaches past its stored
	// box: an arrow through the turned part is still arrow_through_shape. The
	// arrow runs above the stored box, through where the slab now stands.
	env := mustBuild(t, []Element{
		{ID: "slab", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0), Width: ptr(200.0), Height: ptr(40.0)},
		{Type: "arrow", FromPoint: &Point{-50, -40}, ToPoint: &Point{250, -40}},
	}, Options{})
	byID(env, "slab")["angle"] = math.Pi / 2
	if codes := issueCodes(Check(env)); !slices.Contains(codes, "arrow_through_shape") {
		t.Errorf("an arrow through the turned slab: %v", codes)
	}
}

func TestCheckLineDecoration(t *testing.T) {
	// A line through a shape is decoration (a gridline, a divider), not an
	// arrow through it: the through-shape, detour and inside-bound checks are
	// the arrow's alone.
	env := mustBuild(t, []Element{
		{ID: "c", Type: "rectangle", X: ptr(200.0), Y: ptr(40.0), Width: ptr(60.0), Height: ptr(20.0)},
		{Type: "line", FromPoint: &Point{100, 50}, ToPoint: &Point{300, 50}},
	}, Options{})
	if codes := issueCodes(Check(env)); len(codes) != 0 {
		t.Errorf("a line through c is decoration, not arrow_through_shape: %v", codes)
	}
}

func TestCheckSeverityOrder(t *testing.T) {
	// Errors come before warnings, whatever their scene order: the line is first in the scene,
	// its free end 6 px off the rectangle's edge after the shrink, and the rectangle's label,
	// which the shrink left sticking out, is the error.
	env := mustBuild(t, []Element{
		{Type: "line", FromPoint: &Point{66, 50}, ToPoint: &Point{146, 50}},
		{ID: "a", Type: "rectangle", Text: "a fairly long label", X: ptr(0.0), Y: ptr(0.0), Width: ptr(400.0)},
	}, Options{})
	byID(env, rectID(env))["width"] = 60.0
	issues := Check(env)
	if len(issues) < 2 || issues[0].Severity != "error" || issues[len(issues)-1].Severity != "warning" {
		t.Fatalf("%+v", issues)
	}
}

// The checks the four tests above do not reach, one fixture each.

func TestCheckShapeOverlap(t *testing.T) {
	env := mustBuild(t, []Element{
		{ID: "a", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)},
		{ID: "b", Type: "rectangle", X: ptr(100.0), Y: ptr(50.0)},
	}, Options{})
	if codes := issueCodes(Check(env)); !slices.Contains(codes, "shape_overlap") {
		t.Errorf("two rectangles half on top of each other: %v", codes)
	}
}

func TestCheckTextOverlap(t *testing.T) {
	// Free text that starts on a shape and hangs off it is text_overlap.
	env := mustBuild(t, []Element{
		{ID: "a", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)},
		{Type: "text", Text: "a note on the shape", X: ptr(150.0), Y: ptr(40.0)},
	}, Options{})
	if codes := issueCodes(Check(env)); !slices.Contains(codes, "text_overlap") {
		t.Errorf("a free text over a shape it is not bound to: %v", codes)
	}
}

func TestCheckTightText(t *testing.T) {
	// Free text 5 px from a rectangle's edge, under the 8 px inset.
	env := mustBuild(t, []Element{
		{ID: "a", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)},
		{Type: "text", Text: "note", X: ptr(5.0), Y: ptr(10.0)},
	}, Options{})
	if codes := issueCodes(Check(env)); !slices.Contains(codes, "tight_text") {
		t.Errorf("text 5 px from the box's edge: %v", codes)
	}
}

func TestCheckTightLabel(t *testing.T) {
	// A bound label aligned to a side sits at the editor's fixed 5 px
	// padding: warning tight_text, where the build's centred labels are
	// exempt.
	env := mustBuild(t, []Element{{ID: "a", Type: "rectangle", Text: "label", X: ptr(0.0), Y: ptr(0.0), Width: ptr(300.0)}}, Options{})
	label := textOf(env, rectID(env))
	label["textAlign"] = "left"
	label["x"] = 5.0
	issues := Check(env)
	if len(issues) == 0 || issues[0].Code != "tight_text" || issues[0].Severity != "warning" {
		t.Fatalf("%+v", issues)
	}
}

func TestCheckLineThroughText(t *testing.T) {
	env := mustBuild(t, []Element{
		{Type: "text", Text: "crossing", X: ptr(150.0), Y: ptr(40.0)},
		{Type: "line", FromPoint: &Point{0, 50}, ToPoint: &Point{400, 50}},
	}, Options{})
	if codes := issueCodes(Check(env)); !slices.Contains(codes, "line_through_text") {
		t.Errorf("a line through a free text: %v", codes)
	}
}

func TestCheckArrowDetour(t *testing.T) {
	// A path that runs out, around and back is far longer than the 50 px its ends are apart.
	env := mustBuild(t, []Element{{Type: "arrow", FromPoint: &Point{0, 0}, ToPoint: &Point{100, 0}}}, Options{})
	arrow := boundArrow(env)
	arrow["x"], arrow["y"] = 0.0, 0.0
	arrow["points"] = []any{[]any{0.0, 0.0}, []any{500.0, 0.0}, []any{500.0, 50.0}, []any{0.0, 50.0}}
	if codes := issueCodes(Check(env)); !slices.Contains(codes, "arrow_detour") {
		t.Errorf("1050px of line for 50px between the ends: %v", codes)
	}
}

func TestCheckArrowOverlap(t *testing.T) {
	env := mustBuild(t, []Element{
		{Type: "arrow", FromPoint: &Point{0, 0}, ToPoint: &Point{300, 0}},
		{Type: "arrow", FromPoint: &Point{50, 3}, ToPoint: &Point{350, 3}},
	}, Options{})
	if codes := issueCodes(Check(env)); !slices.Contains(codes, "arrow_overlap") {
		t.Errorf("two arrows 3 px apart for 250 px: %v", codes)
	}
}

func TestCheckArrowCrossing(t *testing.T) {
	env := mustBuild(t, []Element{
		{Type: "arrow", FromPoint: &Point{0, 0}, ToPoint: &Point{400, 400}},
		{Type: "arrow", FromPoint: &Point{400, 0}, ToPoint: &Point{0, 400}},
		{Type: "arrow", FromPoint: &Point{0, 200}, ToPoint: &Point{400, 200}},
	}, Options{})
	if codes := issueCodes(Check(env)); !slices.Contains(codes, "arrow_crossing") {
		t.Errorf("three arrows crossing at one point: %v", codes)
	}
}

func TestCheckArrowInsideBoundShape(t *testing.T) {
	// The same bound arrow, its end pushed inside b instead of stopping at its edge.
	env := mustBuild(t, []Element{
		{ID: "a", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)},
		{ID: "b", Type: "rectangle", X: ptr(400.0), Y: ptr(0.0)},
		{Type: "arrow", From: "a", To: "b"},
	}, Options{})
	arrow := boundArrow(env)
	arrow["x"], arrow["y"] = 200.0, 50.0
	arrow["points"] = []any{[]any{0.0, 0.0}, []any{300.0, 0.0}}
	if codes := issueCodes(Check(env)); !slices.Contains(codes, "arrow_inside_bound_shape") {
		t.Errorf("the end sits 50 px inside b: %v", codes)
	}
}

func TestCheckLabelOverlap(t *testing.T) {
	// Two arrows between the same shapes carry their labels at the same midpoint.
	env := mustBuild(t, []Element{
		{ID: "a", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)},
		{ID: "b", Type: "rectangle", X: ptr(600.0), Y: ptr(0.0)},
		{Type: "arrow", From: "a", To: "b", Text: "go"},
		{Type: "arrow", From: "a", To: "b", Text: "go"},
	}, Options{})
	if codes := issueCodes(Check(env)); !slices.Contains(codes, "label_overlap") {
		t.Errorf("two labels at one midpoint: %v", codes)
	}
}

func TestCheckMalformed(t *testing.T) {
	// A raw the plugin could never have written is judged by what it has,
	// never a panic.
	env := Envelope{Elements: []Raw{
		{},
		{"type": "rectangle"},
		{"type": "arrow", "points": "no", "startBinding": "no", "x": "north"},
		{"type": "text", "containerId": "gone", "originalText": 3.0, "text": nil},
		{"id": "a", "type": "diamond", "x": 0.0, "y": 0.0},
		{"id": "a", "type": "ellipse", "x": 0.0, "y": 0.0, "width": 100.0, "height": 100.0, "angle": 0.6},
		{"id": "b", "type": "arrow", "points": []any{[]any{0.0, 0.0}, []any{10.0, 0.0}}},
		{"id": "c", "type": "text", "containerId": "b", "text": "x", "originalText": "x"},
	}}
	Check(env)
}

func TestCheckLabelOverShape(t *testing.T) {
	// An arrow's label lying over a shape it is not bound to: warning
	// label_overlap.
	env := mustBuild(t, []Element{
		{ID: "a", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)},
		{ID: "b", Type: "rectangle", X: ptr(300.0), Y: ptr(0.0)},
		{Type: "arrow", From: "a", To: "b", Text: "midway"},
		{ID: "m", Type: "rectangle", X: ptr(225.0), Y: ptr(20.0), Width: ptr(70.0), Height: ptr(40.0)},
	}, Options{})
	if codes := issueCodes(Check(env)); !slices.Contains(codes, "label_overlap") {
		t.Errorf("the label covers m: %v", codes)
	}
}

// rectID is the id of the scene's first rectangle, as the tests above reach a
// container the build gave a random id.
func rectID(env Envelope) string {
	for _, r := range env.Elements {
		if r["type"] == "rectangle" {
			return r.str("id")
		}
	}
	return ""
}

// issueCodes is the code of each issue, in the order Check returned them.
func issueCodes(issues []Issue) []string {
	codes := make([]string, len(issues))
	for i, issue := range issues {
		codes[i] = issue.Code
	}
	return codes
}

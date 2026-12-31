package excalidraw

import (
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// boundIDs is what a raw element's boundElements names, as ids.
func boundIDs(raw Raw) []string {
	list, _ := raw["boundElements"].([]any)
	var ids []string
	for _, b := range list {
		if m, ok := b.(map[string]any); ok {
			ids = append(ids, Raw(m).str("id"))
		}
	}
	return ids
}

func TestBuildExpandsStructures(t *testing.T) {
	env := mustBuild(t, sample(), Options{Direction: DirRight})
	keys := ReferenceKeySets()
	for role, ks := range keys {
		keys[role] = slices.DeleteFunc(ks, func(k string) bool { return k == "index" }) // left out: Excalidraw assigns it on load
	}
	counts := map[string]int{}
	groups := map[string]bool{}
	ids := map[string]bool{}
	named := map[string]bool{"start": true, "check": true, "work": true} // the ids the sample chose for its shapes; the rest are the plugin's
	for _, raw := range env.Elements {
		role := Role(raw)
		counts[role]++
		if got := strings.Join(sortedKeys(raw), ","); got != strings.Join(keys[role], ",") {
			t.Errorf("%s keys differ from the reference:\n got %s\nwant %s", role, got, strings.Join(keys[role], ","))
		}
		if raw["isDeleted"] != false || num(raw, "version") != 1 || num(raw, "updated") != 1_800_000_000_000 || num(raw, "created") != 1_800_000_000_000 {
			t.Errorf("defaults wrong in %v", raw)
		}
		// A text element's id is 8 characters, as the plugin's reader of Text Elements expects; any other element's is 20, Excalidraw's own.
		id := raw.str("id")
		isText, want := raw.str("type") == "text", 20
		if isText {
			want = 8
		}
		if ids[id] || (len(id) != want && !named[id]) || strings.IndexFunc(id, func(r rune) bool { return !strings.ContainsRune(idAlphabet, r) }) >= 0 {
			t.Errorf("id %q is not a fresh %d-character id of the alphabet", id, want)
		}
		ids[id] = true
		switch role {
		case "arrow", "arrow-elbow":
			if raw["startBinding"] == nil || raw["endBinding"] == nil {
				t.Errorf("connector not bound: %v", raw)
			}
		case "text-bound":
			if raw["containerId"] == nil || num(raw, "fontFamily") != float64(DefaultFontFamily) || num(raw, "fontSize") != DefaultFontSize {
				t.Errorf("bound text: %v", raw)
			}
		case "text":
			if raw["containerId"] != nil || raw["originalText"] != "A note" {
				t.Errorf("standalone text: %v", raw)
			}
		}
		if ids, _ := raw["groupIds"].([]any); len(ids) == 1 {
			groups[ids[0].(string)] = true
		}
	}
	if counts["ellipse"] != 1 || counts["diamond"] != 1 || counts["rectangle"] != 1 || counts["arrow"] != 1 || counts["arrow-elbow"] != 1 || counts["text-bound"] != 4 || counts["text"] != 1 {
		t.Errorf("counts %v", counts)
	}
	if len(groups) != 1 {
		t.Errorf("the two grouped shapes and their texts should share one group id, got %d", len(groups))
	}
	if label := labelOf(env); label == nil || label["originalText"] != "go" {
		t.Errorf("arrow label: %v", label)
	}
	// Every binding is two-sided: what boundElements names is in the scene, and a bound text or arrow is listed by its container.
	for _, raw := range env.Elements {
		for _, id := range boundIDs(raw) {
			if byID(env, id) == nil {
				t.Errorf("%v lists %s, which is not in the scene", raw.str("id"), id)
			}
		}
		if c := raw.str("containerId"); c != "" {
			if container := byID(env, c); container == nil || !slices.Contains(boundIDs(container), raw.str("id")) {
				t.Errorf("the container of %v does not list it: %v", raw.str("id"), container)
			}
		}
		if isBoundText(raw) && !isConnector(byID(env, raw.str("containerId")).str("type")) {
			container := byID(env, raw.str("containerId"))
			if num(raw, "x") < num(container, "x") || num(raw, "x")+num(raw, "width") > num(container, "x")+num(container, "width") ||
				num(raw, "y") < num(container, "y") || num(raw, "y")+num(raw, "height") > num(container, "y")+num(container, "height") {
				t.Errorf("text %v does not fit its container %v", raw, container)
			}
		}
	}
}

func TestBuildConnectorGeometry(t *testing.T) {
	env := mustBuild(t, []Element{
		{ID: "r1", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)},
		{ID: "r2", Type: "rectangle", X: ptr(400.0), Y: ptr(0.0)},
		{Type: "arrow", From: "r1", To: "r2"},
		{Type: "line", FromPoint: &Point{5, 7}, ToPoint: &Point{25, 2}, Route: "curved"},
	}, Options{})
	a := boundArrow(env)
	// Beside each other: the arrow leaves r1's right side (200, 50) and enters r2's left side (400, 50); x, y is the start.
	if num(a, "x") != 200 || num(a, "y") != 50 || num(a, "width") != 200 || num(a, "height") != 0 {
		t.Errorf("arrow at %v %v, size %v %v", a["x"], a["y"], a["width"], a["height"])
	}
	if points, _ := a["points"].([]any); !reflect.DeepEqual(points, []any{[]any{0.0, 0.0}, []any{200.0, 0.0}}) {
		t.Errorf("arrow points %v", a["points"])
	}
	if b, _ := a["startBinding"].(map[string]any); !reflect.DeepEqual(b, map[string]any{"elementId": "r1", "mode": "orbit", "fixedPoint": []any{1.0, 0.5}}) {
		t.Errorf("start binding %v", a["startBinding"])
	}
	if b, _ := a["endBinding"].(map[string]any); !reflect.DeepEqual(b, map[string]any{"elementId": "r2", "mode": "orbit", "fixedPoint": []any{0.0, 0.5}}) {
		t.Errorf("end binding %v", a["endBinding"])
	}
	if a["startArrowhead"] != nil || a["endArrowhead"] != "arrow" || a["roundness"] != nil || a["elbowed"] != false {
		t.Errorf("a straight arrow with the default arrowheads: %v", a)
	}
	for _, id := range []string{"r1", "r2"} {
		if bound := boundIDs(byID(env, id)); !reflect.DeepEqual(bound, []string{a.str("id")}) {
			t.Errorf("%s should list the arrow in boundElements: %v", id, bound)
		}
	}
	var line Raw
	for _, raw := range env.Elements {
		if raw["type"] == "line" {
			line = raw
		}
	}
	if num(line, "x") != 5 || num(line, "y") != 7 || num(line, "width") != 20 || num(line, "height") != 5 || line["polygon"] != false {
		t.Errorf("free line: %v", line)
	}
	if line["startBinding"] != nil || line["endBinding"] != nil || line["startArrowhead"] != nil || line["endArrowhead"] != nil {
		t.Errorf("a line has free ends and no arrowheads: %v", line)
	}
	if r, _ := line["roundness"].(map[string]any); !reflect.DeepEqual(r, map[string]any{"type": 2.0}) {
		t.Errorf("a curved connector has roundness {type: 2}: %v", line["roundness"])
	}
}

func TestBuildElbowArrow(t *testing.T) {
	// r2 sits below r1 and a little to the right: the elbow leaves r1's bottom and enters r2's top, running vertical, horizontal, vertical.
	env := mustBuild(t, []Element{
		{ID: "r1", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)},
		{ID: "r2", Type: "rectangle", X: ptr(100.0), Y: ptr(300.0)},
		{Type: "arrow", From: "r1", To: "r2", Route: "elbow", Arrows: "start"},
	}, Options{})
	a := boundArrow(env)
	if a["elbowed"] != true || a["fixedSegments"] != nil || a["startIsSpecial"] != nil || a["endIsSpecial"] != nil || a["roundness"] != nil {
		t.Errorf("elbow arrow fields: %v", a)
	}
	if a["startArrowhead"] != "arrow" || a["endArrowhead"] != nil {
		t.Errorf("arrowheads from arrows start: %v", a)
	}
	// (100, 100) → (100, 200) → (200, 200) → (200, 300)
	want := []any{[]any{0.0, 0.0}, []any{0.0, 100.0}, []any{100.0, 100.0}, []any{100.0, 200.0}}
	if !reflect.DeepEqual(a["points"], want) || num(a, "x") != 100 || num(a, "y") != 100 || num(a, "width") != 100 || num(a, "height") != 200 {
		t.Errorf("elbow points %v at %v %v", a["points"], a["x"], a["y"])
	}
	if b, _ := a["startBinding"].(map[string]any); !reflect.DeepEqual(b["fixedPoint"], []any{0.5, 1.0}) {
		t.Errorf("leaves the bottom side: %v", b)
	}
	if b, _ := a["endBinding"].(map[string]any); !reflect.DeepEqual(b["fixedPoint"], []any{0.5, 0.0}) {
		t.Errorf("enters the top side: %v", b)
	}
}

func TestBuildTextFitsItsBox(t *testing.T) {
	env := mustBuild(t, []Element{
		{ID: "w", Type: "rectangle", Text: "one two three four", Width: ptr(150.0)},
		{ID: "e", Type: "ellipse", Text: "round", Fill: "green"},
	}, Options{})
	w, text := byID(env, "w"), textOf(env, "w")
	// Wrapped to the text area of a 150-wide rectangle (140), and as tall as the lines: "one two three" is 138.3 px wide. Sized where no width was given.
	if text["text"] != "one two three\nfour" || num(text, "height") != 2*DefaultFontSize*LineHeight(DefaultFontFamily) || num(w, "height") != 70 {
		t.Errorf("wrapped text %q, text height %v, box %v", text["text"], text["height"], w)
	}
	if dx := math.Abs(num(text, "x") - (150.0/2 - 138.3/2)); dx > 1e-9 || num(text, "y") != num(w, "height")/2-num(text, "height")/2 {
		t.Errorf("text not centred: %v in %v", text, w)
	}
	// A box that fits its text by Excalidraw's growth: "round" is 53.82 px, plus 20 and times √2, under the 120 × 64 a label needs at the least.
	e := byID(env, "e")
	if num(e, "width") != 120 || num(e, "height") != 64 || e["backgroundColor"] != Palette["green"] || e["roundness"].(map[string]any)["type"] != 2.0 {
		t.Errorf("ellipse sized and filled: %v", e)
	}
}

func TestBuildMergeKeepsProperties(t *testing.T) {
	stored := mustBuild(t, []Element{{ID: "r1", Type: "rectangle", Text: "old", X: ptr(0.0), Y: ptr(0.0)}}, Options{})
	r := byID(stored, "r1")
	r["angle"], r["opacity"], r["fontFamily"], r["version"], r["strokeColor"] = 0.5, 60.0, float64(2), float64(7), "#1971c2"
	r["strokeWidth"], r["fillStyle"], r["link"], r["groupIds"] = 4.0, "hachure", "https://example.com", []any{"g1"}
	boxW, boxH := num(r, "width"), num(r, "height")
	later := buildNow.Add(time.Second)
	env, err := Build([]Element{{ID: "r1", Type: "rectangle", Text: "new"}}, Options{}, stored, later)
	if err != nil {
		t.Fatal(err)
	}
	r = byID(env, "r1")
	if num(r, "angle") != 0.5 || num(r, "opacity") != 60 || num(r, "fontFamily") != 2 || r["strokeColor"] != "#1971c2" ||
		num(r, "strokeWidth") != 4 || r["fillStyle"] != "hachure" || r["link"] != "https://example.com" || !reflect.DeepEqual(r["groupIds"], []any{"g1"}) {
		t.Errorf("a property outside the vocabulary changed: %v", r)
	}
	if num(r, "width") != boxW || num(r, "height") != boxH {
		t.Errorf("box resized on a text change: %v", r)
	}
	if num(r, "version") != 8 || num(r, "updated") != 1_800_000_001_000 {
		t.Errorf("version or updated not bumped: %v", r)
	}
	if text := textOf(env, "r1"); text == nil || text["text"] != "new" || text["containerId"] != "r1" {
		t.Errorf("bound text: %v", text)
	}
	// The stored scene is not changed by a build.
	if num(byID(stored, "r1"), "version") != 7 || textOf(stored, "r1")["text"] != "old" {
		t.Errorf("Build changed the stored scene: %v", byID(stored, "r1"))
	}
}

func TestBuildMergeEnds(t *testing.T) {
	stored := mustBuild(t, []Element{
		{ID: "r1", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)},
		{ID: "r2", Type: "rectangle", X: ptr(400.0), Y: ptr(0.0)},
		{ID: "k", Type: "arrow", From: "r1", To: "r2"},
	}, Options{})
	// A free start at a point leaves the end bound; the arrow starts there. The shapes are not sent, so append keeps them.
	env, err := Build([]Element{{ID: "k", Type: "arrow", FromPoint: &Point{50, 300}}}, Options{Append: true}, stored, buildNow)
	if err != nil {
		t.Fatal(err)
	}
	k := byID(env, "k")
	if k["startBinding"] != nil || num(k, "x") != 50 || num(k, "y") != 300 || k["endBinding"] == nil {
		t.Errorf("from_point frees the start: %v", k)
	}
	if bound := boundIDs(byID(env, "r1")); len(bound) != 0 {
		t.Errorf("r1 should no longer list the arrow: %v", bound)
	}
	// Then sending neither end keeps what is now stored: free at that point.
	env, err = Build([]Element{{ID: "k", Type: "arrow", Color: "red"}}, Options{Append: true}, env, buildNow)
	if err != nil {
		t.Fatal(err)
	}
	k = byID(env, "k")
	if k["startBinding"] != nil || num(k, "x") != 50 || k["strokeColor"] != Palette["red"] {
		t.Errorf("an end not sent is kept: %v", k)
	}
	// A named end re-binds it, and the shape it leaves is bound to it again.
	env, err = Build([]Element{{ID: "k", Type: "arrow", From: "r1"}}, Options{Append: true}, env, buildNow)
	if err != nil {
		t.Fatal(err)
	}
	k = byID(env, "k")
	if k["startBinding"] == nil || num(k, "x") != 200 || num(k, "y") != 50 {
		t.Errorf("from re-binds the start: %v", k)
	}
	if bound := boundIDs(byID(env, "r1")); !slices.Contains(bound, "k") {
		t.Errorf("r1 should list the arrow again: %v", bound)
	}
}

func TestBuildReplaceAndAppend(t *testing.T) {
	stored := mustBuild(t, []Element{
		{ID: "r1", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)},
		{ID: "r2", Type: "rectangle", X: ptr(400.0), Y: ptr(0.0)},
		{Type: "arrow", From: "r1", To: "r2"},
	}, Options{})
	stored.Elements = append(stored.Elements, image("i1"), stroke("s1"))
	// replace with r1 and the arrow: r2 goes, the arrow loses its end, the image and the stroke stay
	env, err := Build([]Element{{ID: "r1", Type: "rectangle"}, {ID: boundArrow(stored)["id"].(string), Type: "arrow"}}, Options{}, stored, buildNow)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"r1", "i1", "s1"} {
		if byID(env, id) == nil {
			t.Errorf("%s should still be there", id)
		}
	}
	if byID(env, "r2") != nil {
		t.Error("r2 should be removed")
	}
	if a := boundArrow(env); a == nil || a["endBinding"] != nil {
		t.Errorf("the arrow should stay, unbound from the removed shape: %v", a)
	}
	// replace with r1 only: the arrow goes too
	env, _ = Build([]Element{{ID: "r1", Type: "rectangle"}}, Options{}, stored, buildNow)
	if boundArrow(env) != nil {
		t.Error("an unsent connector should be removed")
	}
	// nothing sent: every vocabulary element goes, the others stay
	env, _ = Build(nil, Options{}, stored, buildNow)
	if len(env.Elements) != 2 || byID(env, "i1") == nil || byID(env, "s1") == nil {
		t.Errorf("replace with nothing should keep the image and the stroke: %d elements", len(env.Elements))
	}
	// append: nothing goes, a new arrow may start at a stored shape
	env, err = Build([]Element{{Type: "arrow", From: "r1", To: "r2"}, {Type: "text", Text: "more", X: ptr(0.0), Y: ptr(300.0)}},
		Options{Append: true}, stored, buildNow)
	if err != nil || len(env.Elements) != len(stored.Elements)+2 {
		t.Errorf("append: %v, %d elements", err, len(env.Elements))
	}
	// The stored order, then the new elements; the stored files.
	if env.Elements[0]["id"] != "r1" || env.Elements[4]["id"] != "s1" || env.Elements[5]["type"] != "arrow" || env.Elements[6]["text"] != "more" {
		t.Errorf("order %v", env.Elements)
	}
	stored.Files = map[string]any{"x": 1}
	env, _ = Build(nil, Options{Append: true}, stored, buildNow)
	if !reflect.DeepEqual(env.Files, stored.Files) || env.Source != Source || env.Type != "excalidraw" {
		t.Errorf("envelope: %v %v %v", env.Files, env.Source, env.Type)
	}
}

func TestBuildMovesBoundTextAndArrows(t *testing.T) {
	stored := mustBuild(t, []Element{
		{ID: "r1", Type: "rectangle", Text: "Box", X: ptr(0.0), Y: ptr(0.0)},
		{ID: "r2", Type: "rectangle", X: ptr(400.0), Y: ptr(0.0)},
		{Type: "arrow", From: "r1", To: "r2"},
	}, Options{})
	// In append mode r2 and the arrow, not sent, stay; the arrow is bound to r1 and must follow it.
	env, err := Build([]Element{{ID: "r1", Type: "rectangle", X: ptr(500.0), Y: ptr(500.0)}}, Options{Append: true}, stored, buildNow)
	if err != nil {
		t.Fatal(err)
	}
	r1 := byID(env, "r1")
	if num(r1, "x") != 500 || num(r1, "y") != 500 {
		t.Errorf("shape not moved: %v", r1)
	}
	// The text moved with the shape and stays centred in it, where it was.
	if text := textOf(env, "r1"); num(text, "x") != 500+num(r1, "width")/2-num(text, "width")/2 || num(text, "y") != 500+num(r1, "height")/2-num(text, "height")/2 {
		t.Errorf("bound text not centred in the moved box: %v in %v", text, r1)
	}
	// r1 now sits below r2, so the arrow leaves r1's top edge: (500 + w/2, 500).
	if a := boundArrow(env); num(a, "x") != 500+num(r1, "width")/2 || num(a, "y") != 500 {
		t.Errorf("arrow start did not follow: %v", a)
	}
	if b, _ := boundArrow(env)["startBinding"].(map[string]any); !reflect.DeepEqual(b["fixedPoint"], []any{0.5, 0.0}) {
		t.Errorf("the binding now names the top side: %v", b)
	}
}

func TestBuildMergeStandaloneText(t *testing.T) {
	stored := mustBuild(t, []Element{{ID: "t", Type: "text", Text: "Hi", X: ptr(0.0), Y: ptr(0.0)}}, Options{})
	// The name stood for the text in the request; what reads back is the id the build gave it.
	var id string
	for _, e := range Simplify(stored) {
		if e.Type == "text" {
			id = e.ID
		}
	}
	// A text that stands alone is not wrapped to its old box: the box follows the text.
	env, err := Build([]Element{{ID: id, Type: "text", Text: "Hello world"}}, Options{}, stored, buildNow)
	if err != nil {
		t.Fatal(err)
	}
	text := byID(env, id)
	if text["text"] != "Hello world" || text["originalText"] != "Hello world" || num(text, "width") != 101.9 || num(text, "height") != 25 || num(text, "x") != 0 {
		t.Errorf("standalone text after a text change: %v", text)
	}
	// A width sent wraps it to that width.
	env, err = Build([]Element{{ID: id, Type: "text", Width: ptr(80.0)}}, Options{}, env, buildNow)
	if err != nil {
		t.Fatal(err)
	}
	if text := byID(env, id); text["text"] != "Hello\nworld" || num(text, "width") != 80 || num(text, "height") != 50 {
		t.Errorf("standalone text after a width: %v", text)
	}
}

func TestBuildReadsBack(t *testing.T) {
	// What the plugin reads, the vocabulary reports again: a round trip through the scene JSON and Simplify.
	env := mustBuild(t, sample(), Options{Direction: DirRight})
	scene, err := env.Scene()
	if err != nil {
		t.Fatal(err)
	}
	back := Simplify(mustParse(t, scene))
	byType := map[string][]Element{}
	for _, e := range back {
		byType[e.Type] = append(byType[e.Type], e)
	}
	if len(back) != 6 || len(byType["arrow"]) != 2 || len(byType["text"]) != 1 || len(byType["ellipse"]) != 1 {
		t.Fatalf("read back %+v", back)
	}
	start, check := byID(env, "start"), byID(env, "check")
	ellipse, diamond, rect := byType["ellipse"][0], byType["diamond"][0], byType["rectangle"][0]
	if ellipse.Text != "Start" || ellipse.Fill != "green" || *ellipse.X != num(start, "x") || ellipse.ID != "start" {
		t.Errorf("ellipse reads back as %+v", ellipse)
	}
	if diamond.Text != "Valid?" || diamond.Group == "" || diamond.Group != rect.Group || rect.Text != "Do the work" || *diamond.Y != num(check, "y") {
		t.Errorf("grouped shapes read back as %+v, %+v", diamond, rect)
	}
	first, second := byType["arrow"][0], byType["arrow"][1]
	if first.ID != boundArrow(env)["id"] || first.From != "start" || first.To != "check" || first.Text != "go" || first.Arrows != "end" || first.Route != "straight" {
		t.Errorf("straight arrow reads back as %+v", first)
	}
	if second.From != "check" || second.To != "work" || second.Arrows != "both" || second.Route != "elbow" || second.Text != "" {
		t.Errorf("elbow arrow reads back as %+v", second)
	}
	// The sample's elbow bends: a right angle of four points with a run of its own on each axis, between shapes on different rows.
	if a := byID(env, second.ID); num(a, "width") < 60 || num(a, "height") < 60 {
		t.Errorf("the sample's elbow is not a real right angle: %v", a)
	}
	if pts, _ := byID(env, second.ID)["points"].([]any); len(pts) != 4 {
		t.Errorf("the sample's elbow should have four points: %v", pts)
	}
	if note := byType["text"][0]; note.Text != "A note" || note.Color != "black" || note.FontSize == nil || *note.FontSize != 20 {
		t.Errorf("standalone text reads back as %+v", note)
	}
}

func TestBuildArrowheadsNone(t *testing.T) {
	// arrows none is a value of the vocabulary, not the default: an arrow sent with it has no head, and reads back so.
	env := mustBuild(t, []Element{
		{ID: "r1", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)},
		{Type: "arrow", From: "r1", ToPoint: &Point{400, 50}, Arrows: "none"},
	}, Options{})
	if a := boundArrow(env); a["startArrowhead"] != nil || a["endArrowhead"] != nil {
		t.Errorf("arrows none: %v", a)
	}
	for _, e := range Simplify(env) {
		if e.Type == "arrow" && e.Arrows != "none" {
			t.Errorf("reads back as arrows %q", e.Arrows)
		}
	}
	// Arrowheads sent on a stored arrow replace its own: both go on none, and come back as start alone.
	stored := mustBuild(t, []Element{
		{ID: "r1", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)},
		{Type: "arrow", From: "r1", ToPoint: &Point{400, 50}, Arrows: "both"},
	}, Options{})
	id := boundArrow(stored)["id"].(string)
	if a := boundArrow(stored); a["startArrowhead"] != "arrow" || a["endArrowhead"] != "arrow" {
		t.Fatalf("fixture: %v", a)
	}
	env, err := Build([]Element{{ID: id, Type: "arrow", Arrows: "none"}}, Options{Append: true}, stored, buildNow)
	if err != nil {
		t.Fatal(err)
	}
	if a := boundArrow(env); a["startArrowhead"] != nil || a["endArrowhead"] != nil {
		t.Errorf("arrows none on a stored arrow: %v", a)
	}
	env, err = Build([]Element{{ID: id, Type: "arrow", Arrows: "start"}}, Options{Append: true}, env, buildNow)
	if err != nil {
		t.Fatal(err)
	}
	if a := boundArrow(env); a["startArrowhead"] != "arrow" || a["endArrowhead"] != nil {
		t.Errorf("arrows start on a stored arrow: %v", a)
	}
}

func TestBuildDeletedElementsAreNotStored(t *testing.T) {
	stored := mustBuild(t, []Element{
		{ID: "r1", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)},
		{ID: "r2", Type: "rectangle", X: ptr(400.0), Y: ptr(0.0)},
	}, Options{})
	byID(stored, "r2")["isDeleted"] = true // a person deleted it in the plugin, which keeps the element
	// Nothing the agent can point at: an end naming it is refused, as naming anything absent.
	if _, ok := KnownTypes(stored)["r2"]; ok {
		t.Error("a deleted element counts as stored")
	}
	if _, err := Build([]Element{{Type: "arrow", From: "r1", To: "r2"}}, Options{Append: true}, stored, buildNow); err == nil || !strings.Contains(err.Error(), `no element "r2"`) {
		t.Errorf("an end naming a deleted element: %v", err)
	}
	// An element sent with that id is new, and the deleted one makes way for it.
	env, err := Build([]Element{{ID: "r2", Type: "rectangle", Text: "again"}}, Options{Append: true}, stored, buildNow)
	if err != nil {
		t.Fatal(err)
	}
	var withID []Raw
	for _, raw := range env.Elements {
		if raw["id"] == "r2" {
			withID = append(withID, raw)
		}
	}
	if len(withID) != 1 || withID[0]["isDeleted"] != false || num(withID[0], "version") != 1 || textOf(env, "r2")["text"] != "again" {
		t.Errorf("one new element under the id, with its text: %v", withID)
	}
}

func TestBuildMergeColourFollowsText(t *testing.T) {
	stored := mustBuild(t, []Element{
		{ID: "shared", Type: "rectangle", Text: "mine", X: ptr(0.0), Y: ptr(0.0)},
		{ID: "own", Type: "rectangle", Text: "theirs", X: ptr(400.0), Y: ptr(0.0)},
		{ID: "a1", Type: "arrow", From: "shared", To: "own", Text: "go"},
		{ID: "a2", Type: "arrow", From: "own", To: "shared", Text: "back"},
	}, Options{})
	// A person set the second shape's text and the second label's colour of their own, in the plugin.
	textOf(stored, "own")["strokeColor"] = "#ffffff"
	textOf(stored, "a2")["strokeColor"] = Palette["blue"]
	env, err := Build([]Element{
		{ID: "shared", Type: "rectangle", Color: "red"},
		{ID: "own", Type: "rectangle", Color: "red"},
		{ID: "a1", Type: "arrow", Color: "red"},
		{ID: "a2", Type: "arrow", Color: "red"},
	}, Options{Append: true}, stored, buildNow)
	if err != nil {
		t.Fatal(err)
	}
	// Text that shares its container's colour takes the new one with it: a shape's text, and an arrow's label.
	if byID(env, "shared")["strokeColor"] != Palette["red"] || textOf(env, "shared")["strokeColor"] != Palette["red"] {
		t.Errorf("the shape's text should follow its colour: %v %v", byID(env, "shared")["strokeColor"], textOf(env, "shared")["strokeColor"])
	}
	if byID(env, "a1")["strokeColor"] != Palette["red"] || textOf(env, "a1")["strokeColor"] != Palette["red"] {
		t.Errorf("the label should follow its arrow's colour: %v %v", byID(env, "a1")["strokeColor"], textOf(env, "a1")["strokeColor"])
	}
	// Text the person coloured their own keeps it.
	if byID(env, "own")["strokeColor"] != Palette["red"] || textOf(env, "own")["strokeColor"] != "#ffffff" {
		t.Errorf("a text of its own colour should keep it: %v %v", byID(env, "own")["strokeColor"], textOf(env, "own")["strokeColor"])
	}
	if byID(env, "a2")["strokeColor"] != Palette["red"] || textOf(env, "a2")["strokeColor"] != Palette["blue"] {
		t.Errorf("a label of its own colour should keep it: %v %v", byID(env, "a2")["strokeColor"], textOf(env, "a2")["strokeColor"])
	}
	// What followed once follows again.
	env, err = Build([]Element{{ID: "shared", Type: "rectangle", Color: "green"}}, Options{Append: true}, env, buildNow)
	if err != nil {
		t.Fatal(err)
	}
	if textOf(env, "shared")["strokeColor"] != Palette["green"] {
		t.Errorf("the text should follow the second change too: %v", textOf(env, "shared"))
	}
}

func TestBuildTextIDs(t *testing.T) {
	// A name the agent gives a text stands for it within the request: the plugin renames a text whose id is not its own 8 characters, so the text takes one, and a connector naming it follows.
	env := mustBuild(t, []Element{
		{ID: "title", Type: "text", Text: "Hello", X: ptr(0.0), Y: ptr(0.0)},
		{Type: "arrow", From: "title", ToPoint: &Point{300, 50}},
	}, Options{})
	var text Raw
	for _, raw := range env.Elements {
		if raw["type"] == "text" {
			text = raw
		}
	}
	if text == nil || text["text"] != "Hello" || len(text.str("id")) != 8 || byID(env, "title") != nil {
		t.Fatalf("the text should be written under an 8-character id, not the name: %v", text)
	}
	if b, _ := boundArrow(env)["startBinding"].(map[string]any); b["elementId"] != text["id"] {
		t.Errorf("the arrow should be bound to the text under its new id: %v", b)
	}
	if text["rawText"] != "Hello" || text["originalText"] != "Hello" {
		t.Errorf("rawText equals originalText on create: %v", text)
	}
}

func TestBuildRawTextFollowsText(t *testing.T) {
	// The plugin re-seeds a text from rawText when it loads a file, so a stale one would revert an agent's change: rawText follows originalText.
	stored := mustBuild(t, sample(), Options{})
	for _, raw := range stored.Elements {
		if raw["type"] == "text" && raw["rawText"] != raw["originalText"] {
			t.Errorf("on create, rawText %q is not originalText %q", raw["rawText"], raw["originalText"])
		}
	}
	var note, label string
	for _, raw := range stored.Elements {
		if raw["type"] == "text" && raw["containerId"] == nil {
			note = raw.str("id")
		}
	}
	label = labelOf(stored).str("containerId")
	env, err := Build([]Element{
		{ID: "work", Type: "rectangle", Text: "changed"},
		{ID: label, Type: "arrow", Text: "went"},
		{ID: note, Type: "text", Text: "new note"},
	}, Options{Append: true}, stored, buildNow)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		what string
		text Raw
	}{
		{"a shape's text", textOf(env, "work")},
		{"an arrow's label", textOf(env, label)},
		{"a text that stands alone", byID(env, note)},
	} {
		want := map[string]string{"a shape's text": "changed", "an arrow's label": "went", "a text that stands alone": "new note"}[c.what]
		if c.text == nil || c.text["rawText"] != want || c.text["originalText"] != want {
			t.Errorf("%s after a text change: %v, want rawText and originalText %q", c.what, c.text, want)
		}
	}
}

func TestBuildRefusesWordBreak(t *testing.T) {
	// Excalidraw cuts a word rather than clipping it when a box is too narrow, and the official checker counts that an error: the agent is told to widen or shorten instead, before anything is written. The width named is the text area, not the box: a 60 rectangle holds 50 of text, a text its 60.
	for _, c := range []struct {
		e       Element
		refusal string
	}{
		{Element{Type: "rectangle", Text: "Incomprehensible", Width: ptr(60.0)}, `text "Incomprehensible" does not fit width 50 without breaking a word; widen the shape or shorten the text`},
		{Element{Type: "text", Text: "Incomprehensible", Width: ptr(60.0)}, `text "Incomprehensible" does not fit width 60 without breaking a word; widen the shape or shorten the text`},
	} {
		if _, err := Build([]Element{c.e}, Options{}, NewEnvelope(nil), buildNow); err == nil || err.Error() != c.refusal {
			t.Errorf("a new %s too narrow for its text: %v", c.e.Type, err)
		} else if _, ok := err.(*ValidationError); !ok {
			t.Errorf("the refusal is a %T, want *ValidationError", err)
		}
	}
	// Without a width the box is sized to its text, and nothing is broken.
	if _, err := Build([]Element{{Type: "rectangle", Text: "Incomprehensible"}}, Options{}, NewEnvelope(nil), buildNow); err != nil {
		t.Errorf("no width given: %v", err)
	}
	// A merge: the stored box is 120 wide and holds 110 of text, so a word wider than that is refused, and shorter words are not.
	stored := mustBuild(t, []Element{{ID: "r1", Type: "rectangle", Text: "Box"}}, Options{})
	if num(byID(stored, "r1"), "width") != 120 {
		t.Fatalf("fixture: %v", byID(stored, "r1"))
	}
	if _, err := Build([]Element{{ID: "r1", Type: "rectangle", Text: "Extraordinarily"}}, Options{}, stored, buildNow); err == nil || err.Error() != `text "Extraordinarily" does not fit width 110 without breaking a word; widen the shape or shorten the text` {
		t.Errorf("a text too wide for the stored box: %v", err)
	}
	if _, err := Build([]Element{{ID: "r1", Type: "rectangle", Text: "Bigger box"}}, Options{}, stored, buildNow); err != nil {
		t.Errorf("words that fit the stored box: %v", err)
	}
	// A width sent makes room; a width sent alone is checked against the stored text.
	if _, err := Build([]Element{{ID: "r1", Type: "rectangle", Text: "Extraordinarily", Width: ptr(200.0)}}, Options{}, stored, buildNow); err != nil {
		t.Errorf("a width sent that fits: %v", err)
	}
	if _, err := Build([]Element{{ID: "r1", Type: "rectangle", Width: ptr(40.0)}}, Options{}, stored, buildNow); err == nil || !strings.Contains(err.Error(), `text "Box" does not fit width 30 without breaking a word`) {
		t.Errorf("a width alone, too narrow for the stored text: %v", err)
	}
	// A free text follows its text when no width is sent: its box grows, no word is broken, and there is no width to check against. A width sent is checked.
	notes := mustBuild(t, []Element{{Type: "text", Text: "Notes", X: ptr(0.0), Y: ptr(0.0)}}, Options{})
	id := Simplify(notes)[0].ID // the id the build gave the text, which is what reads back
	if num(byID(notes, id), "width") != 60 {
		t.Fatalf("fixture: %v", byID(notes, id))
	}
	if _, err := Build([]Element{{ID: id, Type: "text", Text: "Bibliography"}}, Options{}, notes, buildNow); err != nil {
		t.Errorf("a free text updated with text only: %v", err)
	}
	if _, err := Build([]Element{{ID: id, Type: "text", Text: "Bibliography", Width: ptr(200.0)}}, Options{}, notes, buildNow); err != nil {
		t.Errorf("a free text updated with a width that fits: %v", err)
	}
	if _, err := Build([]Element{{ID: id, Type: "text", Text: "Bibliography", Width: ptr(60.0)}}, Options{}, notes, buildNow); err == nil || !strings.Contains(err.Error(), `text "Bibliography" does not fit width 60 without breaking a word`) {
		t.Errorf("a free text updated with a width too narrow: %v", err)
	}
}

func TestBuildRefusals(t *testing.T) {
	stored := mustBuild(t, []Element{{ID: "r1", Type: "rectangle"}}, Options{})
	if _, err := Build([]Element{{Type: "image"}}, Options{}, stored, buildNow); err == nil || !strings.Contains(err.Error(), `unknown type "image"`) {
		t.Errorf("type outside the vocabulary: %v", err)
	}
	if _, err := Build([]Element{{Type: "arrow", From: "r1", To: "nope"}}, Options{}, stored, buildNow); err == nil || !strings.Contains(err.Error(), `no element "nope"`) {
		t.Errorf("dangling end: %v", err)
	}
	if _, err := Build(nil, Options{Direction: "sideways"}, NewEnvelope(nil), buildNow); err == nil {
		t.Error("an unknown direction should be refused")
	}
}

func TestKnownTypes(t *testing.T) {
	types := KnownTypes(mustParse(t, readFile(t, "testdata/reference.json")))
	if types["j3qyTwTt"] != boundText || types["7lXoK5dk"] != "ellipse" || types["Zb9OdtdH"] != "arrow" || types["miD369C7"] != "stickynote" || len(types) != 14 {
		t.Errorf("known types: %v", types)
	}
}

// The ids the request brings are spoken for from the start: a generated id
// must not land on a name the run has yet to reach, a text's rename early in
// the run above all.
func TestBuilderTakesRequestNames(t *testing.T) {
	b := newBuilder(Options{}, []Element{
		{Type: "text", Text: "note"},
		{ID: "reqName", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)},
	}, NewEnvelope(nil), buildNow)
	if !b.taken["reqName"] {
		t.Error("newBuilder leaves the request's names free, so newID can collide with one added later in the run")
	}
}

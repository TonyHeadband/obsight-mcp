package excalidraw

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func mustParse(t *testing.T, s string) Envelope {
	t.Helper()
	env, err := ParseScene(s)
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func TestReference(t *testing.T) {
	env := mustParse(t, readFile(t, "testdata/reference.json"))
	if env.Source != Source || env.Version != 2 || env.Type != "excalidraw" {
		t.Fatalf("reference envelope: %+v", env)
	}
	// Pinned from the reference (plugin 2.30.1): every key of each role, so Task 6 writes what the plugin writes.
	const (
		kShape = "angle,backgroundColor,boundElements,created,fillStyle,frameId,groupIds,height,id,index,isDeleted,link,locked,opacity,roughness,roundness,seed,strokeColor,strokeStyle,strokeWidth,type,updated,version,versionNonce,width,x,y"
		kText  = "angle,autoResize,backgroundColor,baseFontSize,boundElements,containerId,created,fillStyle,fontFamily,fontSize,frameId,groupIds,hasTextLink,height,id,index,isDeleted,labelPosition,lineHeight,locked,opacity,originalText,rawText,roughness,roundness,seed,strokeColor,strokeStyle,strokeWidth,text,textAlign,type,updated,version,versionNonce,verticalAlign,width,x,y"
		kArrow = "angle,backgroundColor,boundElements,created,elbowed,endArrowhead,endBinding,fillStyle,frameId,groupIds,height,id,index,isDeleted,link,locked,opacity,points,roughness,roundness,seed,startArrowhead,startBinding,strokeColor,strokeStyle,strokeWidth,type,updated,version,versionNonce,width,x,y"
		kElbow = "angle,backgroundColor,boundElements,created,elbowed,endArrowhead,endBinding,endIsSpecial,fillStyle,fixedSegments,frameId,groupIds,height,id,index,isDeleted,link,locked,opacity,points,roughness,roundness,seed,startArrowhead,startBinding,startIsSpecial,strokeColor,strokeStyle,strokeWidth,type,updated,version,versionNonce,width,x,y"
		kLine  = "angle,backgroundColor,boundElements,created,endArrowhead,endBinding,fillStyle,frameId,groupIds,height,id,index,isDeleted,link,locked,opacity,points,polygon,roughness,roundness,seed,startArrowhead,startBinding,strokeColor,strokeStyle,strokeWidth,type,updated,version,versionNonce,width,x,y"
	)
	want := map[string]string{
		"rectangle":   kShape,
		"ellipse":     "angle,arc,backgroundColor,boundElements,created,fillStyle,frameId,groupIds,height,id,index,isDeleted,link,locked,opacity,roughness,roundness,seed,strokeColor,strokeStyle,strokeWidth,type,updated,version,versionNonce,width,x,y",
		"diamond":     kShape,
		"text":        kText,
		"text-bound":  kText,
		"arrow":       kArrow,
		"arrow-elbow": kElbow,
		"line":        kLine,
		"stickynote":  "angle,backgroundColor,baseHeight,boundElements,created,fillStyle,frameId,groupIds,height,id,index,isDeleted,link,locked,opacity,roughness,roundness,seed,strokeColor,strokeStyle,strokeWidth,type,updated,version,versionNonce,width,x,y",
	}
	keys := ReferenceKeySets()
	for role, w := range want {
		if got := strings.Join(keys[role], ","); got != w {
			t.Errorf("%s keys:\n got %s\nwant %s", role, got, w)
		}
	}
	if DefaultFontFamily != 5 || DefaultFontSize != 20 || ShapeStrokeWidth != 2 || TextStrokeWidth != 2 ||
		DefaultAppState["currentItemFontFamily"] != float64(5) || DefaultAppState["scrollX"] != nil {
		t.Errorf("constants disagree with the reference: %d %d %d %d %v", DefaultFontFamily, DefaultFontSize, ShapeStrokeWidth, TextStrokeWidth, DefaultAppState)
	}
}

func TestSimplifyReference(t *testing.T) {
	byID := map[string]Element{}
	for _, e := range Simplify(mustParse(t, readFile(t, "testdata/reference.json"))) {
		byID[e.ID] = e
	}
	rect, grouped := byID["CkYToOGB"], byID["8FpfPe6L"]
	if rect.Type != "rectangle" || rect.Text != "" || rect.Color != "black" || rect.Fill != "" || rect.Group == "" || rect.Group != grouped.Group || grouped.Text != "testing" {
		t.Errorf("grouped rectangle and text: %+v %+v", rect, grouped)
	}
	if ell := byID["7lXoK5dk"]; ell.Type != "ellipse" || ell.Text != "testing" || ell.FontSize == nil || *ell.FontSize != 20 {
		t.Errorf("ellipse with its text: %+v", ell)
	}
	if s := byID["0wQYRrRX"]; s.Type != "text" || s.Text != "asdasd" || s.From != "" {
		t.Errorf("standalone text: %+v", s)
	}
	if a := byID["Zb9OdtdH"]; a.Type != "arrow" || a.From != "CkYToOGB" || a.To != "7lXoK5dk" || a.Text != "connect" || a.Arrows != "end" || a.Route != "curved" {
		t.Errorf("labelled arrow: %+v", a)
	}
	if a := byID["qPSS8BFQ"]; a.Route != "elbow" || a.From != "fQIxEBJr" || a.To != "chzD3uEm" || a.Text != "" {
		t.Errorf("elbow arrow: %+v", a)
	}
	if l := byID["si1PkHn3DuwequTekAWQG"]; l.Type != "line" || l.FromPoint.X != -61.94140625 || l.ToPoint.Y != -443.8671875 || l.Arrows != "none" || l.Route != "straight" {
		t.Errorf("free line: %+v", l)
	}
	if s := byID["miD369C7"]; s.Type != "stickynote" || s.Text != "" || *s.Width != 296.359375 || byID["obnjyUTH"] != (Element{}) {
		t.Errorf("a sticky note is reported as id, type and box only, its text not at all: %+v", s)
	}
}

func TestSimplifyHexColour(t *testing.T) {
	env := Envelope{Elements: []Raw{{"id": "x", "type": "rectangle", "x": 0.0, "y": 0.0, "width": 1.0, "height": 1.0, "strokeColor": "#123456", "backgroundColor": "transparent", "isDeleted": false}}}
	if els := Simplify(env); len(els) != 1 || els[0].Color != "#123456" || els[0].Fill != "" {
		t.Errorf("%+v", els)
	}
}

// The constants are the reference's, all of them: DefaultAppState is its
// appState whole, and its texts and shapes carry the font and stroke widths.
func TestReferenceConstants(t *testing.T) {
	env := mustParse(t, readFile(t, "testdata/reference.json"))
	if !reflect.DeepEqual(DefaultAppState, env.AppState) {
		t.Errorf("DefaultAppState is not the reference's appState:\n got %v\nwant %v", DefaultAppState, env.AppState)
	}
	if keys := ReferenceKeySets(); len(keys) != 9 {
		t.Errorf("roles %v, want the nine of the reference", keys)
	} else {
		for role, keys := range keys {
			if !slices.IsSorted(keys) {
				t.Errorf("%s keys not sorted: %v", role, keys)
			}
		}
	}
	texts, shapes := 0, 0
	for _, raw := range env.Elements {
		switch raw["type"] {
		case "text":
			texts++
			if family, _ := raw["fontFamily"].(float64); family != DefaultFontFamily {
				t.Errorf("text %v has fontFamily %v, want %d", raw["id"], raw["fontFamily"], DefaultFontFamily)
			}
			if size, _ := raw["fontSize"].(float64); size != DefaultFontSize {
				t.Errorf("text %v has fontSize %v, want %d", raw["id"], raw["fontSize"], DefaultFontSize)
			}
			if w, _ := raw["strokeWidth"].(float64); w != TextStrokeWidth {
				t.Errorf("text %v has strokeWidth %v, want %d", raw["id"], raw["strokeWidth"], TextStrokeWidth)
			}
		case "rectangle", "ellipse", "diamond":
			shapes++
			if w, _ := raw["strokeWidth"].(float64); w != ShapeStrokeWidth {
				t.Errorf("shape %v has strokeWidth %v, want %d", raw["id"], raw["strokeWidth"], ShapeStrokeWidth)
			}
		}
	}
	if texts == 0 || shapes == 0 {
		t.Fatal("the reference has no text or no shapes to confirm the constants against")
	}
}

func TestRole(t *testing.T) {
	for _, c := range []struct {
		raw  Raw
		want string
	}{
		{Raw{"type": "text", "containerId": "s"}, "text-bound"},
		{Raw{"type": "text", "containerId": nil}, "text"},
		{Raw{"type": "text"}, "text"},
		{Raw{"type": "arrow", "elbowed": true}, "arrow-elbow"},
		{Raw{"type": "line", "elbowed": true}, "line-elbow"},
		{Raw{"type": "arrow", "elbowed": false}, "arrow"},
		{Raw{"type": "stickynote"}, "stickynote"},
		{Raw{"type": "rectangle", "elbowed": true}, "rectangle"}, // only a connector elbows
	} {
		if got := Role(c.raw); got != c.want {
			t.Errorf("Role(%v) = %q, want %q", c.raw, got, c.want)
		}
	}
}

func TestSceneRoundTrip(t *testing.T) {
	env := NewEnvelope([]Raw{{"id": "a", "type": "text", "text": "<b>&\"x\"</b>", "x": 1.5, "deleted": nil}})
	s, err := env.Scene()
	if err != nil {
		t.Fatal(err)
	}
	// compact, in the plugin's envelope, with no HTML escaped and no newline
	head := `{"type":"excalidraw","version":2,"source":"` + Source + `","elements":[{"deleted":null,"id":"a","text":"<b>&\"x\"</b>","type":"text","x":1.5}],"appState":`
	if !strings.HasPrefix(s, head) || !strings.HasSuffix(s, `,"files":{}}`) || strings.Contains(s, "\n") {
		t.Fatalf("scene:\n%s", s)
	}
	if back := mustParse(t, s); !reflect.DeepEqual(back, env) || env.Files == nil || len(env.Files) != 0 {
		t.Errorf("round trip:\n got %+v\nwant %+v", back, env)
	}
	comp, err := env.Compressed()
	if err != nil {
		t.Fatal(err)
	}
	if plain, ok := Decompress(comp); !ok || plain != s {
		t.Errorf("Compressed does not hold the scene: %q, %v", plain, ok)
	}
	if empty := NewEnvelope(nil); empty.Elements == nil || len(empty.Elements) != 0 {
		t.Errorf("NewEnvelope(nil) has elements %v, want an empty list", empty.Elements)
	}
}

func TestCompressedReference(t *testing.T) {
	env := mustParse(t, readFile(t, "testdata/reference.json"))
	comp, err := env.Compressed()
	if err != nil {
		t.Fatal(err)
	}
	plain, ok := Decompress(comp)
	if !ok {
		t.Fatal("the compressed reference does not decompress")
	}
	if back := mustParse(t, plain); !reflect.DeepEqual(back, env) {
		t.Errorf("the reference does not survive Compress and Decompress")
	}
}

func TestParseScene(t *testing.T) {
	// The plugin's bare minimum has no version, source, appState or files.
	env, err := ParseScene(`{"type":"excalidraw","elements":[]}`)
	if err != nil || env.Type != "excalidraw" || env.Version != 0 || len(env.Elements) != 0 {
		t.Errorf("bare scene: %v, %+v", err, env)
	}
	// Numbers are float64, as they stay in everything built on a raw element.
	env = mustParse(t, `{"type":"excalidraw","elements":[{"seed":1775707283,"width":1.5}]}`)
	if seed, ok := env.Elements[0]["seed"].(float64); !ok || seed != 1775707283 {
		t.Errorf("seed decoded as %T %v, want float64", env.Elements[0]["seed"], env.Elements[0]["seed"])
	}
	// A scene the plugin would refuse to open — no type, or a foreign one —
	// is no scene to read either.
	for _, s := range []string{"", "{", "{} trailing", "[]", `{"elements":{}}`, `{}`, `{"elements":[]}`, `{"type":"canvas","elements":[]}`} {
		if _, err := ParseScene(s); err == nil {
			t.Errorf("ParseScene(%q) parsed", s)
		}
	}
}

// NewEnvelope copies the default appState all the way down: its nested maps
// belong to no scene, or the first to write one would change the default.
func TestNewEnvelopeClonesAppState(t *testing.T) {
	env := NewEnvelope(nil)
	env.AppState["gridColor"].(map[string]any)["Bold"] = "red"
	env.AppState["frameRendering"].(map[string]any)["enabled"] = false
	if DefaultAppState["gridColor"].(map[string]any)["Bold"] != "rgba(179, 179, 179, 0.5)" ||
		DefaultAppState["frameRendering"].(map[string]any)["enabled"] != true {
		t.Errorf("NewEnvelope shares DefaultAppState's nested maps: %v", DefaultAppState)
	}
}

func TestSimplifyMore(t *testing.T) {
	env := Envelope{Elements: []Raw{
		{"id": "gone", "type": "rectangle", "isDeleted": true},
		{"id": "r", "type": "rectangle", "strokeColor": "#E03131", "backgroundColor": "#1971C2", "strokeStyle": "dashed",
			"groupIds": []any{"g2", "g1"}, "x": 1.0, "y": 2.0, "width": 3.0, "height": 4.0},
		{"id": "rt", "type": "text", "containerId": "r", "text": "wrap\nped", "originalText": "wrapped", "fontSize": 30.0},
		{"id": "a", "type": "arrow", "startBinding": map[string]any{"elementId": "r"}, "startArrowhead": "arrow", "endArrowhead": "triangle",
			"x": 10.0, "y": 20.0, "points": []any{[]any{0.0, 0.0}, []any{5.0, -7.0}}, "roundness": nil, "elbowed": false},
		{"id": "l", "type": "line", "endBinding": map[string]any{"elementId": "r"}, "elbowed": true,
			"x": 1.0, "y": 1.0, "points": []any{[]any{1.0, 2.0}, []any{3.0, 4.0}, []any{-1.0, 0.0}}},
		{"id": "orphan", "type": "text", "containerId": "missing", "text": "lost"},
		{"id": "old", "type": "text", "text": "wrapped\nold", "x": 0.0},
		{"id": "img", "type": "image", "x": 5.0, "width": 6.0, "strokeColor": "#1e1e1e", "text": "not reported"},
	}}
	got := Simplify(env)
	want := []Element{
		{ID: "r", Type: "rectangle", Text: "wrapped", X: ptr(1), Y: ptr(2), Width: ptr(3), Height: ptr(4),
			Color: "#e03131", Fill: "#1971c2", Stroke: "dashed", FontSize: ptr(30), Group: "g2"},
		{ID: "a", Type: "arrow", X: ptr(10), Y: ptr(20), From: "r", ToPoint: &Point{15, 13}, Arrows: "both", Route: "straight"},
		{ID: "l", Type: "line", X: ptr(1), Y: ptr(1), FromPoint: &Point{2, 3}, To: "r", Arrows: "none", Route: "elbow"},
		{ID: "old", Type: "text", Text: "wrapped\nold", X: ptr(0), Color: "", Stroke: "", FontSize: nil},
		{ID: "img", Type: "image", X: ptr(5), Width: ptr(6)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("simplified:\n got %+v\nwant %+v", got, want)
	}
}

// referenceIDs are the elements of the owner's reference drawing that
// testdata/reference.json keeps: two grouped shapes, a rectangle, two arrows,
// an ellipse with its text, a diamond, a labelled arrow with its label, an
// elbow arrow, a line, and a sticky note with its text. TestWriteReference
// selects them.
var referenceIDs = []string{
	"CkYToOGB",             // rectangle, grouped
	"8FpfPe6L",             // standalone text, in that group
	"0wQYRrRX",             // standalone text
	"fQIxEBJr",             // rectangle
	"wgnd4TcQ",             // curved arrow
	"7lXoK5dk", "j3qyTwTt", // ellipse and its text
	"chzD3uEm",             // diamond
	"Zb9OdtdH", "6nlmZgug", // arrow from the rectangle to the ellipse, and its label
	"qPSS8BFQ",              // elbow arrow
	"si1PkHn3DuwequTekAWQG", // line
	"miD369C7", "obnjyUTH",  // sticky note and its text
}

// viewState is what the plugin's appState holds of one viewing, which the
// plugin sets itself when it opens a file: left out of the reference.
var viewState = []string{
	"scrollX", "scrollY", "zoom", "activeTool", "inputDevice", "showHints",
	"currentStrokeOptions", "colorTopPicks", "fontTopPicks",
}

// TestWriteReference rebuilds testdata/reference.json from a drawing the
// plugin saved. Run with OBSIGHT_REFERENCE set to the .excalidraw.md:
//
//	OBSIGHT_REFERENCE=/path/to/Drawing.excalidraw.md go test ./internal/excalidraw/ -run TestWriteReference
func TestWriteReference(t *testing.T) {
	path := os.Getenv("OBSIGHT_REFERENCE")
	if path == "" {
		t.Skip("set OBSIGHT_REFERENCE to a drawing the plugin saved, to rebuild testdata/reference.json")
	}
	file := readFile(t, path)
	_, block, found := strings.Cut(file, "```compressed-json\n")
	if !found {
		t.Fatal("no compressed-json block in the drawing")
	}
	if block, _, _ = strings.Cut(block, "\n```"); block == "" {
		t.Fatal("empty compressed-json block")
	}
	scene, ok := Decompress(block)
	if !ok {
		t.Fatal("the compressed-json block does not decompress")
	}
	env := mustParse(t, scene)
	keep := map[string]bool{}
	for _, id := range referenceIDs {
		keep[id] = true
	}
	var elements []Raw
	for _, raw := range env.Elements {
		if keep[raw.str("id")] {
			elements = append(elements, raw)
		}
	}
	if len(elements) != len(referenceIDs) {
		ids := map[string]bool{}
		for _, raw := range elements {
			ids[raw.str("id")] = true
		}
		for _, id := range referenceIDs {
			if !ids[id] {
				t.Errorf("element %s is not in %s", id, path)
			}
		}
		t.FailNow()
	}
	// Every text bound to a kept element is kept with it.
	for _, raw := range elements {
		if bound, _ := raw["boundElements"].([]any); bound != nil {
			for _, b := range bound {
				if text, _ := b.(map[string]any); text["type"] == "text" && !keep[Raw(text).str("id")] {
					t.Errorf("the text %v of %v is not in referenceIDs", text["id"], raw.str("id"))
				}
			}
		}
	}
	for _, key := range viewState {
		delete(env.AppState, key)
	}
	scene, err := Envelope{Type: env.Type, Version: env.Version, Source: env.Source, Elements: elements, AppState: env.AppState, Files: env.Files}.Scene()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("testdata/reference.json", []byte(scene+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

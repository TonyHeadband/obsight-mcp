package excalidraw

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestPalette(t *testing.T) {
	want := map[string]string{
		"black": "#1e1e1e", "white": "#ffffff", "gray": "#868e96", "brown": "#846358",
		"red": "#e03131", "pink": "#e64980", "orange": "#f76707", "yellow": "#f59f00",
		"green": "#2f9e44", "cyan": "#0c8599", "blue": "#1971c2", "purple": "#6741d9",
	}
	if !reflect.DeepEqual(Palette, want) {
		t.Errorf("palette %v, want %v", Palette, want)
	}
	for name, hex := range want {
		if got, ok := HexColor(name); !ok || got != hex {
			t.Errorf("%s: %q %v, want %s", name, got, ok, hex)
		}
	}
	for _, name := range []string{"red", "Red", "RED", "#E03131", "#e03131"} {
		if hex, ok := HexColor(name); !ok || hex != "#e03131" {
			t.Errorf("%s in any case: %q %v, want #e03131", name, hex, ok)
		}
	}
	for _, name := range []string{"teal", "", "#e0313", "#GGGGGG", "#e03131z"} {
		if hex, ok := HexColor(name); ok {
			t.Errorf("%q is not a colour: %q", name, hex)
		}
	}
}

func TestValidate(t *testing.T) {
	shape := Element{ID: "a", Type: "rectangle", Text: "Box"}
	cases := []struct {
		name string
		els  []Element
		dir  string
		want string
	}{
		{"ok", []Element{shape, {Type: "arrow", From: "a", To: "b"}, {ID: "b", Type: "ellipse"}}, DirRight, ""},
		{"ok points", []Element{{Type: "line", FromPoint: &Point{1, 2}, ToPoint: &Point{3, 4}}}, "", ""},
		{"ok mixed ends", []Element{shape, {Type: "arrow", From: "a", ToPoint: &Point{3, 4}}}, "", ""},
		{"both kinds of end", []Element{shape, {Type: "arrow", From: "a", FromPoint: &Point{1, 1}, ToPoint: &Point{3, 4}}}, "", "an end is an element or a point, not both"},
		{"both kinds of to end", []Element{shape, {Type: "arrow", FromPoint: &Point{1, 1}, To: "a", ToPoint: &Point{3, 4}}}, "", "an end is an element or a point, not both"},
		{"both kinds of end on a stored connector", []Element{{ID: "a9", Type: "arrow", From: "r1", FromPoint: &Point{1, 1}}}, "", "an end is an element or a point, not both"},
		{"ok down", []Element{shape}, DirDown, ""},
		{"ok half size", []Element{{Type: "ellipse", Width: ptr(0.5)}}, "", ""},
		{"unknown type", []Element{{Type: "blob"}}, "", `unknown type "blob"; use rectangle, ellipse, diamond, text, arrow or line`},
		{"no ends", []Element{{Type: "arrow"}}, "", "an arrow or line needs from and to, or from_point and to_point"},
		{"empty text", []Element{{Type: "text"}}, "", "a text element needs text"},
		{"stored text sent without text", []Element{{ID: "t2", Type: "text", X: ptr(1), Y: ptr(2)}}, "", ""},
		{"one end", []Element{{Type: "arrow", From: "a"}}, "", "an arrow or line needs from and to, or from_point and to_point"},
		{"dangling", []Element{shape, {Type: "arrow", From: "a", To: "zz"}}, "", `no element "zz" for the to of "arrow"`},
		{"dangling from", []Element{shape, {Type: "arrow", From: "zz", ToPoint: &Point{1, 1}}}, "", `no element "zz" for the from of "arrow"`},
		{"dangling named", []Element{shape, {ID: "c", Type: "arrow", From: "a", To: "zz"}}, "", `no element "zz" for the to of arrow "c"`},
		{"to a connector", []Element{shape, {Type: "arrow", From: "a", To: "c"}, {ID: "c", Type: "line", FromPoint: &Point{0, 0}, ToPoint: &Point{1, 1}}}, "", `an arrow or line can only start or end at a shape or text, not "line"`},
		{"to stored bound text", []Element{{Type: "arrow", FromPoint: &Point{0, 0}, To: "t1"}}, "", `an arrow or line can only start or end at a shape or text, not "bound-text"`},
		{"to stored type outside the vocabulary", []Element{{Type: "arrow", FromPoint: &Point{0, 0}, To: "i1"}}, "", `an arrow or line can only start or end at a shape or text, not "image"`},
		{"to stored shape", []Element{{Type: "arrow", FromPoint: &Point{0, 0}, To: "r1"}}, "", ""},
		{"duplicate id", []Element{shape, shape}, "", `duplicate id "a"`},
		{"colour", []Element{{Type: "text", Text: "x", Color: "teal"}}, "", `unknown colour "teal"; use a name or #rrggbb`},
		{"fill", []Element{{Type: "rectangle", Fill: "transparent"}}, "", `unknown fill "transparent"; use a name, #rrggbb or none`},
		{"fill none", []Element{{Type: "rectangle", Fill: "none"}}, "", ""},
		{"stroke", []Element{{Type: "text", Text: "x", Stroke: "wavy"}}, "", `unknown stroke "wavy"; use solid, dashed or dotted`},
		{"arrows", []Element{{Type: "arrow", FromPoint: &Point{0, 0}, ToPoint: &Point{1, 1}, Arrows: "both!"}}, "", `unknown arrows "both!"; use end, start, both or none`},
		{"route", []Element{{Type: "line", FromPoint: &Point{0, 0}, ToPoint: &Point{1, 1}, Route: "wavy"}}, "", `unknown route "wavy"; use straight, elbow or curved`},
		{"elbow line", []Element{{Type: "line", FromPoint: &Point{0, 0}, ToPoint: &Point{1, 1}, Route: "elbow"}}, "", "only an arrow can be elbow"},
		{"ok elbow arrow", []Element{{ID: "a", Type: "rectangle"}, {ID: "b", Type: "ellipse"}, {Type: "arrow", From: "a", To: "b", Route: "elbow"}}, "", ""},
		{"direction", []Element{shape}, "sideways", `unknown direction "sideways"; use right or down`},
		{"half position", []Element{{Type: "text", Text: "x", X: ptr(1)}}, "", "x and y go together"},
		{"small size", []Element{{Type: "ellipse", Width: ptr(0.5), Height: ptr(10)}}, "", "width and height must be at least 1"},
		{"stored bound text", []Element{{ID: "t1", Type: "text", Text: "x"}}, "", `id "t1" is the text of another element; set text on that element instead`},
		{"stored other type", []Element{{ID: "r1", Type: "ellipse"}}, "", `id "r1" is a stored rectangle; a stored element keeps its type`},
		{"stored type outside the vocabulary", []Element{{ID: "i1", Type: "rectangle"}}, "", `id "i1" is a stored image; a stored element keeps its type`},
		{"stored connector without ends", []Element{{ID: "a9", Type: "arrow"}}, "", ""},
	}
	for _, c := range cases {
		err := Validate(c.els, c.dir, map[string]string{"t1": "bound-text", "t2": "text", "r1": "rectangle", "a9": "arrow", "i1": "image"})
		got := ""
		if err != nil {
			if _, ok := err.(*ValidationError); !ok {
				t.Errorf("%s: error is %T, want *ValidationError", c.name, err)
			}
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestValidateCreate(t *testing.T) {
	// A nil known map is a create: nothing is stored, so an end must be in the request.
	if err := Validate(nil, DirDown, nil); err != nil {
		t.Errorf("no elements: %v", err)
	}
	err := Validate([]Element{{Type: "line", FromPoint: &Point{0, 0}, To: "zz"}}, "", nil)
	if err == nil || err.Error() != `no element "zz" for the to of "line"` {
		t.Errorf("dangling end on create: %v", err)
	}
}

func TestElementJSON(t *testing.T) {
	// Every field set: the names an agent sends and read_note reports.
	full := Element{ID: "a", Type: "arrow", Text: "go", X: ptr(0), Y: ptr(0), Width: ptr(10), Height: ptr(5), Color: "red", Fill: "none", Stroke: "dashed", FontSize: ptr(20), From: "a", FromPoint: &Point{1, 2}, To: "b", ToPoint: &Point{3, 4}, Arrows: "both", Route: "elbow", Group: "g"}
	const want = `{"id":"a","type":"arrow","text":"go","x":0,"y":0,"width":10,"height":5,"color":"red","fill":"none","stroke":"dashed","fontSize":20,"from":"a","to":"b","from_point":{"x":1,"y":2},"to_point":{"x":3,"y":4},"arrows":"both","route":"elbow","group":"g"}`
	if b, err := json.Marshal(full); err != nil || string(b) != want {
		t.Errorf("marshal: %v %s", err, b)
	}
	var back Element
	if err := json.Unmarshal([]byte(want), &back); err != nil || !reflect.DeepEqual(back, full) {
		t.Errorf("round trip: %v %+v", err, back)
	}
	// A pointer to 0 is a position; only a nil pointer is omitted.
	if b, err := json.Marshal(Element{Type: "text", X: ptr(0)}); err != nil || string(b) != `{"type":"text","x":0}` {
		t.Errorf("omitted fields: %v %s", err, b)
	}
}

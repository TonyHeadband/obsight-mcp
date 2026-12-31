---
title: Excalidraw drawings implementation plan
status: done
date: 2026-12-30
spec: ../specs/2026-12-30-excalidraw-drawings-design.md
---

# Excalidraw drawings Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or
> superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Agents create, read and change Excalidraw drawings in the vault under the notes' ownership
rules, through a small vocabulary the server expands into the Obsidian Excalidraw plugin's own
`.excalidraw.md` form.

**Architecture:** A new package `internal/excalidraw` owns everything about the format: lz-string,
the agent-facing `Element` vocabulary, text metrics, layout, the expansion of new elements and the
merge into stored ones (`Build`), and the Markdown file (`Parse`, `Render`). The `vault` package
keeps the file operations it already has for notes (resolve, ownership, hash, atomic writes, no
overwrite) and gains three drawing methods; the `server` package gains `create_drawing` and
`update_drawing` and extends `read_note` and `list_notes`.

**Tech Stack:** Go 1.27, `github.com/modelcontextprotocol/go-sdk/mcp` v1.9.1, `go.yaml.in/yaml/v3`,
`encoding/json`. No new dependency: lz-string is ported.

**Spec:** [docs/specs/2026-12-30-excalidraw-drawings-design.md](../specs/2026-12-30-excalidraw-drawings-design.md)

## Global Constraints

- Branch `TonyHeadband/excalidraw-drawings` off `main`, in an Orca worktree. Merge when the owner
  asks; the repo's history is linear. Nothing is pushed without the owner's word.
- The author always comes from the Bearer token. No tool takes an author.
- `create_drawing` never overwrites. `update_drawing` needs the hash from `read_note`. There is no
  delete. Ownership: `owned()` in `internal/vault/write.go`, unchanged.
- The server writes only the compressed form: `## Drawing` then a `compressed-json` block holding
  `LZString.compressToBase64` of the scene, 256 characters per line with a blank line between. It
  reads both that and a `json` block.
- The scene's `source` is `https://github.com/zsviczian/obsidian-excalidraw-plugin/releases/tag/2.30.1`
  (what the plugin in the live vault writes; a `source` without a version gets legacy text wrap).
  Task 5 confirms it against the reference drawing.
- The front matter of a drawing is the notes' keys in their order, then `excalidraw-plugin: parsed`.
  `tags` starts with `excalidraw`.
- The vocabulary: types `rectangle`, `ellipse`, `diamond`, `text`, `arrow`, `line`; colours by name
  (`black`, `white`, `gray`, `brown`, `red`, `pink`, `orange`, `yellow`, `green`, `cyan`, `blue`,
  `purple`) or `#rrggbb`; `fill` also `none`; `stroke` `solid` | `dashed` | `dotted`; `arrows`
  `end` | `start` | `both` | `none`; `route` `straight` | `elbow` | `curved`; `direction` `right` |
  `down`. A free connector end is `from_point` / `to_point`.
- A field the agent omits is not changed on a stored element. Elements of a type outside the
  vocabulary are kept through every update and cannot be sent.
- Numbers in a raw element are `float64` everywhere, whether decoded or written.
- Refusal copy, fixed by the spec:
  - notes tools on a drawing: `this is a drawing; use create_drawing or update_drawing`
  - a path that must be a drawing, or must not be one: `a drawing's path ends in .excalidraw.md and a note's does not`
  - no folder or path: `choose the folder this drawing belongs to, or an exact path; ask the user
    when you cannot tell`
- No homelab-specific names, hosts or IPs in the repo. The reference drawing's content is the
  owner's: commit only the elements Task 5 lists, as test data.

## Review Focus

1. An agent moves a stored shape (`x`, `y` on `update_drawing`): its bound text must move with it
   and arrows bound to it must follow, or the drawing opens with the text left behind. Pinned in
   Task 6 (`TestBuildMovesBoundTextAndArrows`).
2. `update_drawing` on a person's drawing, even with the right hash: refused as belonging to a
   person, and the file untouched. Pinned in Task 8 (`TestUpdateDrawingOwnershipAndHash`).
3. A `.excalidraw.md` file with no drawing section (an empty file a person made): `read_note` and
   `update_drawing` say so in a sentence, not "internal error". Pinned in Task 10
   (`TestDrawingRefusals`, case `no section`).
4. Two arrows forming a cycle (`a` → `b` → `a`) in a layout: it must end, with `b` placed after
   `a`. Pinned in Task 4 (`TestLayoutCycle`).
5. An arrow label containing a newline: the `## Text Elements` line escapes it and the scene keeps
   the real newline, or the first text element of the file breaks. Pinned in Task 7
   (`TestTextElementsEscapeNewlines`).

## Test helpers

Defined where first used, in the package's `_test.go` files, and reused by the tasks after:
`ptr(f float64) *float64` (Task 2); `readFile(t, path) string`, `mustParse(t, s) Envelope`
(Task 5); `num(raw Raw, key string) float64` (0 when missing), `sortedKeys(raw Raw) []string`,
`mustBuild(t, els, opt) Envelope`, `byID(env, id) Raw` (nil when absent), `textOf(env, id) Raw`,
`labelOf(env) Raw`, `boundArrow(env) Raw` (the first element of type `arrow`), `image(id) Raw`,
`stroke(id) Raw` (minimal raw elements of other types, Task 6); `textID(env) string` (Task 7).

---

### Task 1: lz-string

**Files:**
- Create: `internal/excalidraw/lzstring.go`
- Test: `internal/excalidraw/lzstring_test.go`

**Interfaces:**
- Produces: `func Compress(s string) string` (`LZString.compressToBase64`); `func Decompress(s string) (string, bool)` (`decompressFromBase64`, with all whitespace removed first; `false` when the result would be null); `func SplitCompressed(s string) []string` (lines of at most 256 characters).

- [ ] **Step 1: Write the failing test**

```go
func TestLZStringVectors(t *testing.T) {
	// plain, compressed: produced by lz-string 1.5.0 (npm), not by this code.
	vectors := [][2]string{
		{"", "Q==="},
		{"a", "IZA="},
		{"hello hello hello", "BYUwNmD2AEoTcpA="},
		{`{"type":"excalidraw","version":2,"elements":[],"appState":{},"files":{}}`,
			"N4IgLgngDgpiBcIYA8DGBDANgSwCYCd0B3EAGhADcZ8BnbAewDsEAmcmTGAWxkbBoQBtALrl0UKAGUw6MHHjAAvuQBm2TgIWLFQA"},
		{`{"type":"excalidraw","version":2,"source":"https://github.com/zsviczian/obsidian-excalidraw-plugin/releases/tag2.23.2","elements":[{"id":"QH1j21mbQR2k3oNUu3nzm","type":"rectangle","x":0,"y":0,"width":200,"height":100,"text":"Irrigation ⚠ planée — naïve","fontSize":20}],"appState":{"theme":"light"},"files":{}}`,
			"N4IgLgngDgpiBcIYA8DGBDANgSwCYCd0B3EAGhADcZ8BnbAewDsEAmcm+gV31TkQAswYKDXgB6MQHNsYfpwBGAOlT0AtmIBeNCtlQbs6RmPry6uA4wC0KDDgLFLUTJ2lH8MTDHQ0YNMWHRJFkUWAGYQsiRPVRhGMBoEAG1QPAQQAEUACQBGACsWbNV5dIAlFgBrUPoAOQBVTlDGDVVIyFg091QAxklPSOQEAAZyCCHyIjxZVkHhkH4YbElBBGyZ8jAUMDSASXx8RfQwBkYAAkACshOnQwBLmBPAFAITxnQAe6pIgDMmMABlbA0+CxBgBfAC65HQUCgPwCGwQoFkMBiaRwSy2wPIH2wngS8GAwOBQA==="},
	}
	for _, v := range vectors {
		if got, ok := Decompress(v[1]); !ok || got != v[0] {
			t.Errorf("Decompress of %q = %q, %v", v[1][:min(20, len(v[1]))], got, ok)
		}
		if got := Compress(v[0]); got != v[1] {
			t.Errorf("Compress(%q) = %q, want %q", v[0], got, v[1])
		}
	}
}

func TestDecompressWhitespaceAndGarbage(t *testing.T) {
	v := "N4IgLgngDgpiBcIYA8DGBDANgSwCYCd0B3EAGhADcZ8BnbAewDsEAmcmTGAWxkbBoQBtALrl0UKAGUw6MHHjAAvuQBm2TgIWLFQA"
	if _, ok := Decompress(strings.Join(SplitCompressed(v), "\n\n")); !ok {
		t.Fatal("a block split into lines with blank lines between must decompress")
	}
	if _, ok := Decompress("not lz-string!!"); ok {
		t.Fatal("garbage must not decompress")
	}
}

func TestSplitCompressed(t *testing.T) {
	got := SplitCompressed(strings.Repeat("x", 600))
	if len(got) != 3 || len(got[0]) != 256 || len(got[1]) != 256 || len(got[2]) != 88 {
		t.Fatalf("lines = %d with lengths %v", len(got), got)
	}
	if l := SplitCompressed(""); len(l) != 0 {
		t.Fatalf("empty input gives %v", l)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/excalidraw/ -run 'TestLZString|TestDecompress|TestSplit' -v`
Expected: FAIL — package has no such functions.

- [ ] **Step 3: Implement `Compress`, `Decompress` and `SplitCompressed` in `lzstring.go`**

Port `compressToBase64` and `decompressFromBase64` from pieroxy/lz-string 1.5.0 (MIT): the
context-tree dictionary, the 2-bit control values, 16-bit values for compression and 32-bit for
decompression, the key string `ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/=`,
and the `=` padding to a multiple of four. Work on UTF-16 code units, as JavaScript strings do:
`utf16.Encode([]rune(s))`. State the origin and licence in a comment on the file.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/excalidraw/ -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/excalidraw/lzstring.go internal/excalidraw/lzstring_test.go
git commit -m "excalidraw: lz-string, so the server can read drawings the plugin saved"
```

---

### Task 2: The vocabulary

**Files:**
- Create: `internal/excalidraw/element.go`
- Test: `internal/excalidraw/element_test.go`

**Interfaces:**
- Produces:
  - `type Point struct{ X, Y float64 }` with JSON `x`, `y`.
  - `type Element struct` — the agent-facing element, JSON names exactly: `id`, `type`, `text`, `x`,
    `y`, `width`, `height`, `color`, `fill`, `stroke`, `fontSize`, `from`, `to`, `from_point`,
    `to_point`, `arrows`, `route`, `group`. Numbers are `*float64` so that omitted is not 0. Every
    field but `type` is optional (`omitempty`) and carries a `jsonschema` description, since the
    server uses this type as a tool input.
  - `const DirRight = "right"`, `const DirDown = "down"`. An empty direction means `right`.
  - `type ValidationError struct{ Msg string }`, `Error()` returns `Msg`.
  - `func Validate(els []Element, dir string, known map[string]string) error` — `known` maps a
    stored element's id to its Excalidraw type, with the value `"bound-text"` for text bound to a
    shape, arrow or line; `nil` on create.
  - `func (e Element) IsConnector() bool` — arrow or line.
  - `func HexColor(name string) (string, bool)` and `var Palette map[string]string`.

- [ ] **Step 1: Write the failing tests**

```go
func ptr(f float64) *float64 { return &f }

func TestPalette(t *testing.T) {
	for _, name := range []string{"black", "white", "gray", "brown", "red", "pink", "orange", "yellow", "green", "cyan", "blue", "purple"} {
		if hex, ok := HexColor(name); !ok || len(hex) != 7 || hex[0] != '#' {
			t.Errorf("%s: %q %v", name, hex, ok)
		}
	}
	if hex, ok := HexColor("#E03131"); !ok || hex != "#e03131" {
		t.Errorf("hex passthrough: %q %v", hex, ok)
	}
	if _, ok := HexColor("teal"); ok {
		t.Error("teal is not a name")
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
		{"unknown type", []Element{{Type: "blob"}}, "", `unknown type "blob"; use rectangle, ellipse, diamond, text, arrow or line`},
		{"no ends", []Element{{Type: "arrow"}}, "", "an arrow or line needs from and to, or from_point and to_point"},
		{"one end", []Element{{Type: "arrow", From: "a"}}, "", "an arrow or line needs from and to, or from_point and to_point"},
		{"dangling", []Element{shape, {Type: "arrow", From: "a", To: "zz"}}, "", `no element "zz" for the to of "arrow"`},
		{"dangling named", []Element{shape, {ID: "c", Type: "arrow", From: "a", To: "zz"}}, "", `no element "zz" for the to of arrow "c"`},
		{"to a connector", []Element{shape, {Type: "arrow", From: "a", To: "c"}, {ID: "c", Type: "line", FromPoint: &Point{0, 0}, ToPoint: &Point{1, 1}}}, "", `an arrow or line can only start or end at a shape or text, not "line"`},
		{"duplicate id", []Element{shape, shape}, "", `duplicate id "a"`},
		{"colour", []Element{{Type: "text", Text: "x", Color: "teal"}}, "", `unknown colour "teal"; use a name or #rrggbb`},
		{"fill", []Element{{Type: "rectangle", Fill: "transparent"}}, "", `unknown fill "transparent"; use a name, #rrggbb or none`},
		{"fill none", []Element{{Type: "rectangle", Fill: "none"}}, "", ""},
		{"stroke", []Element{{Type: "text", Text: "x", Stroke: "wavy"}}, "", `unknown stroke "wavy"; use solid, dashed or dotted`},
		{"arrows", []Element{{Type: "arrow", FromPoint: &Point{0, 0}, ToPoint: &Point{1, 1}, Arrows: "both!"}}, "", `unknown arrows "both!"; use end, start, both or none`},
		{"route", []Element{{Type: "line", FromPoint: &Point{0, 0}, ToPoint: &Point{1, 1}, Route: "wavy"}}, "", `unknown route "wavy"; use straight, elbow or curved`},
		{"direction", []Element{shape}, "sideways", `unknown direction "sideways"; use right or down`},
		{"half position", []Element{{Type: "text", Text: "x", X: ptr(1)}}, "", "x and y go together"},
		{"small size", []Element{{Type: "ellipse", Width: ptr(0.5), Height: ptr(10)}}, "", "width and height must be at least 1"},
		{"stored bound text", []Element{{ID: "t1", Type: "text", Text: "x"}}, "", `id "t1" is the text of another element; set text on that element instead`},
		{"stored other type", []Element{{ID: "r1", Type: "ellipse"}}, "", `id "r1" is a stored rectangle; a stored element keeps its type`},
		{"stored connector without ends", []Element{{ID: "a9", Type: "arrow"}}, "", ""},
		{"both kinds of end", []Element{shape, {Type: "arrow", From: "a", FromPoint: &Point{1, 1}, ToPoint: &Point{3, 4}}}, "", "an end is an element or a point, not both"},
	}
	for _, c := range cases {
		err := Validate(c.els, c.dir, map[string]string{"t1": "bound-text", "r1": "rectangle", "a9": "arrow"})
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
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/excalidraw/ -run 'TestPalette|TestValidate' -v`
Expected: FAIL — undefined: `Point`, `Validate`, `HexColor`.

- [ ] **Step 3: Implement `element.go`**

- `Palette` maps the twelve names to Excalidraw's presets: `black #1e1e1e`, `white #ffffff`,
  `gray #868e96`, `brown #846358`, `red #e03131`, `pink #e64980`, `orange #f76707`,
  `yellow #f59f00`, `green #2f9e44`, `cyan #0c8599`, `blue #1971c2`, `purple #6741d9`. `HexColor`
  accepts a name or `#rrggbb` in any case and returns lower case.
- `Validate` checks, in this order: direction; for each element: type; duplicate ids; `id` against
  `known` (bound text, then other type); colours (`fill` also `none`); `stroke`, `arrows`,
  `route`; `x`/`y` together; `width`/`height` at least 1 when both are given; then, for
  connectors that are not stored: both ends present; for every connector: each given end
  resolving to an element in the request or in `known`, and that element being a shape or text
  (not a connector, not bound text, not a type outside the vocabulary); an end that names both an
  element and a point (`from` with `from_point`, `to` with `to_point`) refused as `an end is an
  element or a point, not both`. A stored connector sent without an end keeps it. An element is
  named in a message by its id, or by its quoted type when it has none. Messages exactly as the
  tests.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/excalidraw/ -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/excalidraw/element.go internal/excalidraw/element_test.go
git commit -m "excalidraw: the drawing vocabulary and its refusals"
```

---

### Task 3: Text metrics

**Files:**
- Create: `internal/excalidraw/metrics.go`, `internal/excalidraw/excalifont.go`
- Test: `internal/excalidraw/metrics_test.go`

**Interfaces:**
- Consumes: `Element` (Task 2).
- Produces: `func LineHeight(family int) float64`; `func TextWidth(s string, fontSize float64) float64`; `func Wrap(text string, maxWidth, fontSize float64) string`; `func TextSize(text string, fontSize float64, family int) (width, height float64)`; `func TextBox(e Element) (width, height float64)`.

- [ ] **Step 1: Write the failing test**

```go
func TestMetrics(t *testing.T) {
	// Excalifont's real advances, from the font's hmtx: the research's computed values, and the owner's reference drawing, which measured "testing" at 70.22 px at 20 px.
	for _, c := range []struct {
		text string
		em   float64
	}{
		{"The quick brown fox jumps over the lazy dog", 22.016},
		{"Architecture Diagram", 10.253},
		{"testing", 3.511},
		{" ", 0.400}, {"W", 0.786}, {"i", 0.244}, {"é", 0.551},
		{"中", 1},   // a wide script: the fallback is a full em
		{"§", 0.6}, // not in the font's Latin-1: the fallback is 0.6 em
	} {
		if w := TextWidth(c.text, 1); w != c.em {
			t.Errorf("TextWidth(%q, 1) = %v, want %v", c.text, w, c.em)
		}
	}
	if w := TextWidth("testing", 20); w != 70.22 {
		t.Errorf("TextWidth(testing, 20) = %v, want 70.22", w)
	}
	if got := Wrap("aaa bbb ccc", 60, 20); got != "aaa\nbbb\nccc" {
		t.Errorf("Wrap = %q", got)
	}
	if got := Wrap("aaaaaaaa b", 60, 20); got != "aaaaa\naaa\nb" { // a word longer than the line is broken
		t.Errorf("Wrap long word = %q", got)
	}
	if got := Wrap("a\nbb cc", 60, 20); got != "a\nbb cc" { // a break already there stays
		t.Errorf("Wrap keeps breaks = %q", got)
	}
	if got := Wrap("a\nbbb ccc", 60, 20); got != "a\nbbb\nccc" { // and each of its lines wraps on its own
		t.Errorf("Wrap after a break = %q", got)
	}
	if got := Wrap("ab", 1, 20); got != "a\nb" { // a glyph wider than the line stands alone
		t.Errorf("Wrap narrow line = %q", got)
	}
	if w, h := TextSize("a\nbb", 20, 5); w != 22.2 || h != 50 { // the wider line, bb; 2 lines × 20 × 1.25
		t.Errorf("TextSize = %v %v", w, h)
	}
	for _, c := range []struct {
		family int
		want   float64
	}{{1, 1.25}, {2, 1.15}, {3, 1.2}, {5, 1.25}, {9, 1.25}} { // Virgil, Helvetica, Cascadia, Excalifont, unknown
		if lh := LineHeight(c.family); lh != c.want {
			t.Errorf("LineHeight(%d) = %v, want %v", c.family, lh, c.want)
		}
	}
}

func TestTextBox(t *testing.T) {
	cases := []struct {
		e    Element
		w, h float64
	}{
		{Element{Type: "rectangle", Text: "ab"}, 120, 60},          // 42.62 × 45, to the least a label needs
		{Element{Type: "ellipse", Text: "ab"}, 120, 64},            // the text plus 20, times √2: 60 × 64
		{Element{Type: "diamond", Text: "ab"}, 120, 90},            // the text plus 20, twice: 85 × 90
		{Element{Type: "rectangle", Text: "Do the work"}, 142, 60}, // 121.5 + 20 wide, 25 + 20 high
		{Element{Type: "rectangle"}, 200, 100},
		{Element{Type: "ellipse"}, 200, 100},                           // any shape without text
		{Element{Type: "text", Text: "ab"}, 60, 25},                    // 22.62 × 25, to the least a text needs
		{Element{Type: "text", Text: "a\nbb"}, 60, 50},                 // a line per break
		{Element{Type: "text", Text: "ab", FontSize: ptr(40)}, 60, 50}, // the font size sent
	}
	for _, c := range cases {
		if w, h := TextBox(c.e); w != c.w || h != c.h {
			t.Errorf("%s %q = %v %v, want %v %v", c.e.Type, c.e.Text, w, h, c.w, c.h)
		}
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/excalidraw/ -run 'TestMetrics|TestTextBox' -v`
Expected: FAIL — undefined: `TextWidth`.

- [ ] **Step 3: Implement `metrics.go`**

- `LineHeight`: 1 → 1.25 (Virgil), 2 → 1.15 (Helvetica), 3 → 1.2 (Cascadia), 5 → 1.25
  (Excalifont), anything else 1.25.
- `TextWidth`: per rune, the advance of Excalifont at that code point, taken from the font's
  hmtx into the generated table `excalifont.go` (OFL, stated in the file header); a rune the
  font lacks takes a full em from U+1100 on, the wide scripts that print square, and 0.6 em
  otherwise. Summed in thousandths of an em and multiplied once, so a width stays exact.
- `Wrap`: split on `\n`, then greedy on spaces to `maxWidth`; a word wider than the line is broken.
- `TextSize`: width of the widest line, height lines × `fontSize` × `LineHeight(family)`.
- `TextBox`: for a shape with text, Excalidraw's own growth of a container to its label
  (computeContainerDimensionForBoundText), with 10 pixels of padding on a side where the editor
  gives 5: a rectangle the text plus the padding, an ellipse that times √2, a diamond twice
  that; never less than 120 × 60, which a label needs to breathe. A shape without text is
  200 × 100; a text element is its text size, never less than 60 × 25. Rounded to integers.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/excalidraw/ -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/excalidraw/metrics.go internal/excalidraw/metrics_test.go internal/excalidraw/excalifont.go
git commit -m "excalidraw: size a box to its text, since Excalidraw draws the breaks stored in the file"
```

---

### Task 4: Layout

**Files:**
- Create: `internal/excalidraw/layout.go`
- Test: `internal/excalidraw/layout_test.go`

**Interfaces:**
- Consumes: `Element`, `DirRight`, `DirDown`, `IsConnector` (Task 2).
- Produces: `func Layout(els []Element, dir string, stored []Element) []Element` — copies of `els`
  with `x`, `y` filled and, on a connector, `from_point` and `to_point` set to its computed ends
  plus `width`, `height` from them. Input elements already carry their size (Task 3 or the agent).
  An empty direction is `right`.

- [ ] **Step 1: Write the failing test**

```go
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

func TestLayoutLooseAndPositioned(t *testing.T) {
	// A positioned element stays. Two unconnected ones form a row below everything.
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
	done := make(chan []Element, 1)
	go func() {
		done <- Layout([]Element{sized("a"), sized("b"), arrow("a", "b"), arrow("b", "a")}, DirRight, nil)
	}()
	select {
	case got := <-done:
		if x, _ := at(t, got, "b"); x != 280 {
			t.Errorf("b at x %v, want 280", x)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("layout does not end on a cycle")
	}
}

func TestLayoutConnectorEnds(t *testing.T) {
	// a above b: the arrow leaves a's bottom edge (100, 100) and enters b's top edge (100, 300).
	a := Layout([]Element{arrow("a", "b")}, DirRight, []Element{shape("a", 0, 0), shape("b", 0, 300)})[0]
	if a.FromPoint.X != 100 || a.FromPoint.Y != 100 || a.ToPoint.X != 100 || a.ToPoint.Y != 300 || *a.Width != 0 || *a.Height != 200 {
		t.Errorf("bound arrow %v → %v, size %v %v", *a.FromPoint, *a.ToPoint, *a.Width, *a.Height)
	}
	free := Layout([]Element{{Type: "line", FromPoint: &Point{5, 7}, ToPoint: &Point{25, 2}}}, DirRight, nil)[0]
	if *free.X != 5 || *free.Y != 2 || *free.Width != 20 || *free.Height != 5 {
		t.Errorf("free line at %v %v, size %v %v", *free.X, *free.Y, *free.Width, *free.Height)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/excalidraw/ -run 'TestLayout' -v`
Expected: FAIL — undefined: `Layout`.

- [ ] **Step 3: Implement `layout.go`**

1. Rank: over the graph of connectors' `from` → `to` where both are element ids, across the
   request's elements and the stored ones. Rank is the longest path from a source (no incoming
   edge), peeled in order; a cycle with no source of its own is seeded at its first pending
   positioned element (stored or placed by the agent), else the first in input order, keeping
   that element's rank (0 when it has none) — so a feedback loop still lays out as layers and a
   new element in a cycle with an anchor lands after it. An element in no edge has rank −1.
2. A rank's column (`right`) or row (`down`) starts a gap past the far edge of the previous rank's
   widest extent — 80, or 120 when a connector of the request carries a label, which needs the
   room; rank 0 starts at 0.
   A rank with a positioned element starts at that element's `x` instead.
3. Within a rank, positioned elements advance a cursor past their across-extent (height + 60 for
   `right`, width + 60 for `down`); elements without a position stack in input order from the
   lowest `y` of the elements of the previous rank that point into this rank (0 when none), each
   60 below the previous bottom or the cursor. `down` is the mirror.
4. Rank −1 without a position: a row (`right`) 80 below the bottom of everything else, from `x`
   0, each 80 after the previous right edge; `down` is the mirror.
5. Connectors always take their ends from what they name: a bound end is the middle of the facing
   side of the shape it names (horizontal sides when the centres differ more in `x` than in `y`,
   else vertical), a free end is its point. Both ends are written to `from_point` and `to_point`;
   `x`, `y` is the top-left of the two ends; `width`, `height` the absolute difference between them.
6. Stored elements take part in the ranking and never move.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/excalidraw/ -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/excalidraw/layout.go internal/excalidraw/layout_test.go
git commit -m "excalidraw: lay unpositioned elements out along the arrows"
```

---

### Task 5: The plugin's structures, from the reference drawing

**Files:**
- Create: `internal/excalidraw/scene.go`, `internal/excalidraw/testdata/reference.json`
- Test: `internal/excalidraw/scene_test.go`

**Interfaces:**
- Consumes: `Compress`, `Decompress` (Task 1); `Element`, `Point`, `HexColor`, `Palette` (Task 2).
- Produces:
  - `type Raw map[string]any` — one Excalidraw element with every key it has.
  - `type Envelope struct{ Type string; Version int; Source string; Elements []Raw; AppState, Files map[string]any }` with JSON names `type`, `version`, `source`, `elements`, `appState`, `files`.
  - `func Role(raw Raw) string` — the element's type, with `-bound` for text that has a
    `containerId` and `-elbow` for a connector with `elbowed` true.
  - `const Source`, `var DefaultAppState map[string]any`, `const DefaultFontFamily = 5`,
    `DefaultFontSize = 20`, `ShapeStrokeWidth = 2`, `TextStrokeWidth = 2` (Task 5 confirms each
    against the reference).
  - `func NewEnvelope(elements []Raw) Envelope` — type `excalidraw`, version 2, `Source`,
    `DefaultAppState`, empty `Files`.
  - `func ParseScene(s string) (Envelope, error)`.
  - `func (e Envelope) Scene() (string, error)` — compact JSON, HTML not escaped.
  - `func (e Envelope) Compressed() (string, error)`.
  - `func Simplify(env Envelope) []Element` — the stored scene as the vocabulary: a shape or
    connector with its bound text is one element (`text` is the text's `originalText`); `id` is the
    Excalidraw id; a colour outside `Palette` is reported as lower-case `#rrggbb`; `fill` omitted
    when transparent; `group` is the first of `groupIds`; a bound end is `from`/`to`, a free end
    `from_point`/`to_point` (the last point plus `x`, `y`); `arrows` from the arrowheads; `route`
    `elbow` when `elbowed` is true, else `curved` when `roundness` is set, else `straight`; an
    element of another type is `id`, `type` and its box; `isDeleted` elements are skipped.
  - `func ReferenceKeySets() map[string][]string` — the sorted keys of the first element of each
    role in `testdata/reference.json`, by `Role`. Roles: `rectangle`, `ellipse`, `diamond`, `text`,
    `text-bound`, `arrow`, `arrow-elbow`, `line`, `stickynote`.

- [ ] **Step 1: Get the reference drawing**

The owner saved it: `/mnt/storage/Obsidian/Atlas-vault/Test/Drawing 2026-12-30 12.55.36.excalidraw.md`
(plugin 2.30.1, compressed). Decompress its block with `Decompress` (a throwaway `go run` under
`/tmp/opencode`) and write `testdata/reference.json` with: the envelope's `source`; its `appState`
without `scrollX`, `scrollY`, `zoom`, `activeTool`, `inputDevice`, `showHints`,
`currentStrokeOptions`, `colorTopPicks` and `fontTopPicks`; and these elements, nothing else of
the owner's: `CkYToOGB` (rectangle, grouped), `8FpfPe6L` (standalone text, in that group),
`fQIxEBJr` (rectangle), `7lXoK5dk` (ellipse) with `j3qyTwTt` (its text), `chzD3uEm` (diamond),
`0wQYRrRX` (standalone text), `Zb9OdtdH` (arrow from the rectangle to the ellipse) with `6nlmZgug`
(its label), `wgnd4TcQ` (curved arrow), `qPSS8BFQ` (elbow arrow), `si1PkHn3DuwequTekAWQG` (line),
`miD369C7` (sticky note, a type outside the vocabulary) with `obnjyUTH` (its text). The file's
`## Text Elements` lines are `text ^id`, a blank line after each; Task 7 writes the same.

- [ ] **Step 2: Write the failing test**

```go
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
		"rectangle": kShape,
		"ellipse":   "angle,arc,backgroundColor,boundElements,created,fillStyle,frameId,groupIds,height,id,index,isDeleted,link,locked,opacity,roughness,roundness,seed,strokeColor,strokeStyle,strokeWidth,type,updated,version,versionNonce,width,x,y",
		"diamond":   kShape,
		"text":      kText,
		"text-bound": kText,
		"arrow":     kArrow,
		"arrow-elbow": kElbow,
		"line":      kLine,
		"stickynote": "angle,backgroundColor,baseHeight,boundElements,created,fillStyle,frameId,groupIds,height,id,index,isDeleted,link,locked,opacity,roughness,roundness,seed,strokeColor,strokeStyle,strokeWidth,type,updated,version,versionNonce,width,x,y",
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
```

- [ ] **Step 3: Run test to verify it fails**

Run: `go test ./internal/excalidraw/ -run 'TestReference|TestSimplifyReference' -v`
Expected: FAIL — undefined: `ParseScene`.

- [ ] **Step 4: Implement `scene.go`**

Decode with `encoding/json` into `map[string]any` (numbers as `float64`) and encode with
`SetEscapeHTML(false)`. Set the constants from the reference: `Source` from its `source`;
`DefaultAppState` from its `appState`; `DefaultFontFamily` and `DefaultFontSize` from its text
elements; the stroke widths from its shapes and text. If the reference disagrees with a constant's
value in this plan, the reference wins: change the constant and say so in the commit.

- [ ] **Step 5: Run test to verify it passes**

Run: `go test ./internal/excalidraw/ -v`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add internal/excalidraw/scene.go internal/excalidraw/scene_test.go internal/excalidraw/testdata/reference.json
git commit -m "excalidraw: the plugin's element structures, taken from a drawing it saved"
```

---

### Task 6: New elements and merges

**Files:**
- Create: `internal/excalidraw/build.go`, `internal/excalidraw/sample_test.go`
- Test: `internal/excalidraw/build_test.go`

**Interfaces:**
- Consumes: `Validate`, `Element`, `ValidationError`, `HexColor`, `IsConnector` (Task 2); `Wrap`,
  `TextSize`, `TextBox`, `LineHeight` (Task 3); `Layout` (Task 4); `Envelope`, `Raw`, `NewEnvelope`,
  `Simplify`, `ReferenceKeySets`, `Role`, the constants (Task 5).
- Produces:
  - `type Options struct{ Direction string; Append bool }`.
  - `func KnownTypes(env Envelope) map[string]string` — every element's id → type, `"bound-text"`
    for text with a `containerId`.
  - `func Build(in []Element, opt Options, stored Envelope, now time.Time) (Envelope, error)`.

- [ ] **Step 1: Write the failing tests**

`sample_test.go` (Task 7 reuses it):

```go
package excalidraw

import "testing"

var buildNow = time.UnixMilli(1_800_000_000_000)

// sample has one element of each kind, none positioned.
func sample() []Element {
	return []Element{
		{ID: "start", Type: "ellipse", Text: "Start", Fill: "green"},
		{ID: "check", Type: "diamond", Text: "Valid?", Group: "flow"},
		{ID: "work", Type: "rectangle", Text: "Do the work", Group: "flow"},
		{Type: "arrow", From: "start", To: "check", Text: "go"},
		{Type: "arrow", From: "check", To: "work", Route: "elbow", Arrows: "both"},
		{Type: "text", Text: "A note"},
	}
}

func mustBuild(t *testing.T, els []Element, opt Options) Envelope {
	t.Helper()
	env, err := Build(els, opt, NewEnvelope(nil), buildNow)
	if err != nil {
		t.Fatal(err)
	}
	return env
}
func byID(env Envelope, id string) Raw {
	for _, r := range env.Elements {
		if r["id"] == id {
			return r
		}
	}
	return nil
}
func textOf(env Envelope, id string) Raw {
	for _, r := range env.Elements {
		if r["containerId"] == id && r["type"] == "text" {
			return r
		}
	}
	return nil
}
func labelOf(env Envelope) Raw { // the text bound to a connector
	for _, r := range env.Elements {
		if c := r["containerId"]; c != nil && byID(env, c.(string))["type"] == "arrow" {
			return r
		}
	}
	return nil
}
func boundArrow(env Envelope) Raw { // the first arrow
	for _, r := range env.Elements {
		if r["type"] == "arrow" {
			return r
		}
	}
	return nil
}
func image(id string) Raw {
	return Raw{"id": id, "type": "image", "x": 0.0, "y": 0.0, "width": 100.0, "height": 100.0, "isDeleted": false}
}
func stroke(id string) Raw {
	return Raw{"id": id, "type": "freedraw", "x": 0.0, "y": 0.0, "width": 10.0, "height": 10.0, "isDeleted": false}
}
func num(raw Raw, key string) float64 {
	f, _ := raw[key].(float64)
	return f
}
func sortedKeys(raw Raw) []string {
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
```

`build_test.go`:

```go
func TestBuildExpandsStructures(t *testing.T) {
	env := mustBuild(t, sample(), Options{Direction: DirRight})
	keys := ReferenceKeySets()
	counts := map[string]int{}
	groups := map[string]bool{}
	for _, raw := range env.Elements {
		role := Role(raw)
		counts[role]++
		// index is left out of new elements (Excalidraw assigns it), so the comparison is minus index.
		if got := strings.Join(without(sortedKeys(raw), "index"), ","); got != strings.Join(without(keys[role], "index"), ",") {
			t.Errorf("%s keys differ from the reference:\n got %s", role, got)
		}
		if raw["isDeleted"] != false || num(raw, "version") != 1 || num(raw, "updated") != 1_800_000_000_000 {
			t.Errorf("defaults wrong in %v", raw)
		}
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
}

func TestBuildMergeKeepsProperties(t *testing.T) {
	stored := mustBuild(t, []Element{{ID: "r1", Type: "rectangle", Text: "old", X: ptr(0.0), Y: ptr(0.0)}}, Options{})
	r := byID(stored, "r1")
	r["angle"], r["opacity"], r["fontFamily"], r["version"], r["strokeColor"] = 0.5, 60.0, float64(2), float64(7), "#1971c2"
	boxW, boxH := num(r, "width"), num(r, "height")
	later := buildNow.Add(time.Second)
	env, err := Build([]Element{{ID: "r1", Type: "rectangle", Text: "new"}}, Options{}, stored, later)
	if err != nil {
		t.Fatal(err)
	}
	r = byID(env, "r1")
	if num(r, "angle") != 0.5 || num(r, "opacity") != 60 || num(r, "fontFamily") != 2 || r["strokeColor"] != "#1971c2" {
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
}

func TestBuildMovesBoundTextAndArrows(t *testing.T) {
	stored := mustBuild(t, []Element{
		{ID: "r1", Type: "rectangle", Text: "Box", X: ptr(0.0), Y: ptr(0.0)},
		{ID: "r2", Type: "rectangle", X: ptr(400.0), Y: ptr(0.0)},
		{Type: "arrow", From: "r1", To: "r2"},
	}, Options{})
	// replace mode would remove the unsent arrow (TestBuildReplaceAndAppend pins that), so this runs appended.
	env, err := Build([]Element{{ID: "r1", Type: "rectangle", X: ptr(500.0), Y: ptr(500.0)}}, Options{Append: true}, stored, buildNow)
	if err != nil {
		t.Fatal(err)
	}
	r1 := byID(env, "r1")
	if num(r1, "x") != 500 || num(r1, "y") != 500 {
		t.Errorf("shape not moved: %v", r1)
	}
	if text := textOf(env, "r1"); num(text, "x") < 500 || num(text, "y") < 500 {
		t.Errorf("bound text left behind: %v", text)
	}
	// r1 now sits below r2, so the arrow leaves r1's top edge: (500 + w/2, 500).
	if a := boundArrow(env); num(a, "x") != 500+num(r1, "width")/2 || num(a, "y") != 500 {
		t.Errorf("arrow start did not follow: %v", a)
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
}
```

(`boundArrow(env) Raw` in `sample_test.go`: the first element of type `arrow`.)

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/excalidraw/ -run 'TestBuild' -v`
Expected: FAIL — undefined: `Build`.

- [ ] **Step 3: Implement `build.go`**

`Build`, in order:

1. `Validate(in, opt.Direction, KnownTypes(stored))`.
2. Size: a new shape or text without `width` or `height` takes `TextBox`.
3. Position: `Layout(in, opt.Direction, Simplify(stored))`.
4. New elements (an `id` that matches no stored element) become raw elements with the reference's
   key set per role (`TestBuildExpandsStructures` pins it): a random 20-character id from
   `[A-Za-z0-9]`, random `seed` and `versionNonce`, `version` 1, `created` and `updated` `now` in
   milliseconds, `isDeleted` false, the constants for font, size and stroke widths, `fillStyle`
   `solid`, `roughness` 1, `roundness` `{type: 3}` for a rectangle and `{type: 2}` for ellipse,
   diamond and a curved connector, `null` for a straight or elbow one, `index` left out
   (Excalidraw assigns it on load). A shape's text is a text element bound through `containerId`
   and `boundElements`, with the reference's text keys (`rawText`, `baseFontSize` null,
   `hasTextLink` false, `labelPosition` null, `autoResize` true, `textAlign` `center` in a shape or
   on a connector and `left` when standalone, `verticalAlign` `middle` or `top`), wrapped with
   `Wrap`, centred in the shape; a connector's label likewise, centred on its middle point.
   Connectors carry `points` `[[0,0],[dx,dy]]` from the ends `Layout` filled (`x`, `y` is the
   start; an elbow: three segments through the midpoint), `startBinding`/`endBinding`
   `{elementId, mode: "orbit", fixedPoint: [fx, fy]}` for bound ends, the facing side's middle as
   fractions of the shape (`[1, 0.5]` right, `[0, 0.5]` left, `[0.5, 1]` bottom, `[0.5, 0]` top),
   and `null` for free ends; arrowheads from `arrows`; `elbowed` on arrows, with `fixedSegments`,
   `startIsSpecial` and `endIsSpecial` null when `elbow`; `polygon` false on lines. Elements
   sharing a `group` share one random group id in `groupIds`.
5. Stored elements matched by `id` are copied and take only the fields sent: colours, stroke,
   font size (with a re-wrap), text (re-wrapped to the stored box, or to the text when standalone),
   ends (an end is re-derived from the fields sent: `from` binds to that element, `from_point`
   frees it at that point, neither keeps it), arrowheads, route, group, size (re-wrap and
   recentre), position (shift the bound text by the same delta and re-route the connectors bound
   to it). `version` +1, a new `versionNonce`, `updated` `now`.
6. Without `Append`, a stored element of the vocabulary's types that was not sent is removed, with
   its bound text and label; a connector bound to it loses that binding (`null`). Elements of
   other types stay in both modes.
7. The result keeps the stored order, then the new elements, in `NewEnvelope`'s envelope with the
   stored `Files`.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/excalidraw/ -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/excalidraw/build.go internal/excalidraw/build_test.go internal/excalidraw/sample_test.go
git commit -m "excalidraw: expand new elements and merge into stored ones without undoing a person's edits"
```

---

### Task 7: The file

**Files:**
- Create: `internal/excalidraw/file.go`
- Test: `internal/excalidraw/file_test.go`

**Interfaces:**
- Consumes: `Envelope`, `Compress`, `SplitCompressed`, `Decompress`, `ParseScene` (Tasks 1, 5);
  `Build`, `Options`, `Simplify`, the `sample` helpers (Task 6); `note.Parse`, `note.Note`
  (`Set`, `Render`, `Author`).
- Produces:
  - `var ErrNoDrawing`, `var ErrBrokenDrawing` ("this file has no Excalidraw drawing section",
    "the drawing in this file could not be read").
  - `type File struct` with `func Parse(raw []byte) (File, error)`, `func (f File) Envelope() Envelope`,
    `func (f File) Note() note.Note`, `func (f *File) Set(env Envelope, now time.Time) error`,
    `func (f File) Render() []byte`.
  - `func New(frontMatter []byte, env Envelope) ([]byte, error)` — compresses first and refuses a scene that does not encode; `frontMatter` is the marshalled YAML
    without its fences.

- [ ] **Step 1: Write the failing tests**

```go
const fm = "author: hermes\ncreated: 2026-12-30T10:00:00Z\nupdated: 2026-12-30T10:00:00Z\nsource: mcp\ntags: [excalidraw]\nexcalidraw-plugin: parsed\n"

func textID(env Envelope) string { // the id of the first text element
	for _, r := range env.Elements {
		if r["type"] == "text" {
			return r["id"].(string)
		}
	}
	return ""
}
func oneBox(t *testing.T) Envelope {
	t.Helper()
	return mustBuild(t, []Element{{Type: "rectangle", Text: "Box", X: ptr(10.0), Y: ptr(20.0)}}, Options{})
}
func block(env Envelope) string { // the plugin's drawing section, as a string
	comp, _ := env.Compressed()
	return "## Drawing\n```compressed-json\n" + strings.Join(SplitCompressed(comp), "\n\n") + "\n```\n%%"
}

func TestNewFileLayout(t *testing.T) {
	env := oneBox(t)
	want := "---\n" + fm + "---\n# Excalidraw Data\n\n## Text Elements\nBox ^" + textID(env) + "\n\n%%\n" + block(env) + "\n"
	if got := string(New([]byte(fm), env)); got != want {
		t.Fatalf("file:\n%q\nwant:\n%q", got, want)
	}
}

func TestParseRoundTrip(t *testing.T) {
	f, err := Parse(New([]byte(fm), oneBox(t)))
	if err != nil || f.Note().Author() != "hermes" || len(f.Envelope().Elements) != 2 {
		t.Fatalf("parse: %v, author %q", err, f.Note().Author())
	}
	later := buildNow.Add(time.Hour)
	env, err := Build([]Element{{Type: "text", Text: "more", X: ptr(0.0), Y: ptr(0.0)}}, Options{Append: true}, f.Envelope(), later)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Set(env, later); err != nil {
		t.Fatal(err)
	}
	out := string(f.Render())
	for _, want := range []string{"updated: " + later.Format(time.RFC3339) + "\n", "author: hermes\n", "more ^"} {
		if !strings.Contains(out, want) {
			t.Errorf("after Set, missing %q:\n%s", want, out)
		}
	}
}

func TestParsePluginFile(t *testing.T) {
	// As the plugin writes it: blank lines in the front matter, a banner, an unknown key, no trailing newline.
	env := oneBox(t)
	raw := "---\n\nexcalidraw-plugin: parsed\ntags: [excalidraw]\nauthor: hermes\nzzz: 1\n\n---\n==⚠  Switch to EXCALIDRAW VIEW ⚠==\n\n\n# Excalidraw Data\n\n## Text Elements\nBox ^" + textID(env) + "\n\n%%\n" + block(env)
	f, err := Parse([]byte(raw))
	if err != nil || len(f.Envelope().Elements) != 2 || f.Note().Author() != "hermes" {
		t.Fatalf("plugin file: %v, author %q", err, f.Note().Author())
	}
	if err := f.Set(env, buildNow); err != nil {
		t.Fatal(err)
	}
	out := string(f.Render())
	for _, want := range []string{"zzz: 1", "Switch to EXCALIDRAW VIEW", "author: hermes", "excalidraw-plugin: parsed", "%%\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("after Set, missing %q:\n%s", want, out)
		}
	}
}

func TestParseErrors(t *testing.T) {
	if _, err := Parse([]byte("---\nauthor: hermes\n---\nhello\n")); !errors.Is(err, ErrNoDrawing) {
		t.Errorf("no section: %v", err)
	}
	if _, err := Parse([]byte("---\nauthor: hermes\n---\n# Excalidraw Data\n## Drawing\n```compressed-json\nnot lz-string!!\n```\n%%")); !errors.Is(err, ErrBrokenDrawing) {
		t.Errorf("broken block: %v", err)
	}
	if _, err := Parse([]byte("---\nauthor: hermes\n---\n## Drawing\n```json\n{\"type\":\"excalidraw\",\"elements\":[]}\n```\n%%")); err != nil {
		t.Errorf("uncompressed block must parse: %v", err)
	}
}

func TestTextElementsEscapeNewlines(t *testing.T) {
	env, err := Build([]Element{
		{ID: "a", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)},
		{ID: "b", Type: "rectangle", X: ptr(400.0), Y: ptr(0.0)},
		{Type: "arrow", From: "a", To: "b", Text: "yes\nno"},
	}, Options{}, NewEnvelope(nil), buildNow)
	if err != nil {
		t.Fatal(err)
	}
	out := string(New([]byte(fm), env))
	if !strings.Contains(out, "\nyes\\nno ^") { // the two characters \ n in the file
		t.Errorf("newline not escaped in the text elements:\n%s", out)
	}
	back, err := Parse([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if label := labelOf(back.Envelope()); label == nil || label["text"] != "yes\nno" || label["originalText"] != "yes\nno" {
		t.Errorf("scene lost the newline: %v", label)
	}
}

func TestWriteSample(t *testing.T) {
	dir := os.Getenv("OBSIGHT_SAMPLE_DIR")
	if dir == "" {
		t.Skip("set OBSIGHT_SAMPLE_DIR to write a drawing to open in Obsidian")
	}
	env := mustBuild(t, sample(), Options{Direction: DirRight})
	if err := os.WriteFile(filepath.Join(dir, "obsight-sample.excalidraw.md"), New([]byte(fm), env), 0o644); err != nil {
		t.Fatal(err)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/excalidraw/ -run 'TestNewFile|TestParse|TestTextElements' -v`
Expected: FAIL — undefined: `New`, `Parse`.

- [ ] **Step 3: Implement `file.go`**

- `Parse`: `note.Parse` for the front matter. The drawing section starts at a line `# Excalidraw
  Data`, or at `## Drawing` when there is none; the body before it is `pre`, kept verbatim. A
  fenced block under `## Drawing` with the language `json` holds the scene; `compressed-json` goes
  through `Decompress`. No such block: `ErrNoDrawing`. The block does not decode: `ErrBrokenDrawing`.
- `New` and `Render` write, in order: `---`, the front matter, `---`, `pre`, `# Excalidraw Data`,
  a blank line, `## Text Elements`, one line per text element in scene order with a blank line
  after each (`text` with newlines as `\n`, a space, `^`, the id — the reference file's form),
  `%%`, `## Drawing`, the `compressed-json` block in `SplitCompressed` lines joined by a blank
  line, `%%`, a newline. Sections of the plugin's other than Text Elements and Drawing
  (`## Element Links`, `## Embedded Files`), when present in a stored file, are kept verbatim
  between them.
- `Set`: `n.Set("updated", now.Truncate(time.Second))`, and `n.Set("excalidraw-plugin", "parsed")`
  when the key is missing; the body is `pre` plus the sections of the new envelope.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/excalidraw/ -v`
Expected: PASS

- [ ] **Step 5: Write a sample and have the owner open it — gate**

Run: `OBSIGHT_SAMPLE_DIR=/tmp/opencode go test ./internal/excalidraw/ -run TestWriteSample -v`
Expected: PASS and `/tmp/opencode/obsight-sample.excalidraw.md`. Give the owner that path and ask
them to copy it into `Excalidraw/` in the vault and open it in the Excalidraw view: `Start` sits
inside its ellipse, `Valid?` and `Do the work` inside their shapes, the arrows join the shapes with
`go` on the first, nothing overflows, and the file reopens after a save. Fix what they report and
repeat before Task 8. Record the result on this checkbox.

- [ ] **Step 6: Commit**

```bash
git add internal/excalidraw/file.go internal/excalidraw/file_test.go
git commit -m "excalidraw: read and write the plugin's .excalidraw.md, compressed as it saves"
```

---

### Task 8: Vault file operations

**Files:**
- Create: `internal/vault/drawing.go`
- Modify: `internal/vault/write.go` (`frontMatter`, `Create`, `Update`, `Move`), `internal/vault/paths.go` (the `ErrNotMarkdown` message), `internal/vault/vault.go` (`Entry`, `List`, `title`)
- Test: `internal/vault/drawing_test.go`

**Interfaces:**
- Consumes: `excalidraw.Element`, `Envelope`, `File`, `New`, `Parse`, `ErrNoDrawing`, `ErrBrokenDrawing` (Tasks 5–7); `owned`, `Resolve`, `clean`, `slug`, `writeNew`, `writeAtomic`, `ErrExists`, `ErrNotOwner`, `ErrStale`, `ErrNoTarget` (existing).
- Produces:
  - `var ErrDrawingName = errors.New("a drawing's path ends in .excalidraw.md and a note's does not")`,
    `var ErrDrawingPath = errors.New("this is a drawing; use create_drawing or update_drawing")`,
    `func IsDrawing(rel string) bool`.
  - `type DrawingInput struct{ Path, Folder, Title, Source string; Tags []string; Hindsight note.Kind; Env excalidraw.Envelope }`.
  - `func (v *Vault) CreateDrawing(author string, in DrawingInput, now time.Time) (rel, hash string, err error)`.
  - `func (v *Vault) ReadDrawing(rel string) (excalidraw.File, string, error)` — the hash of the file's bytes.
  - `func (v *Vault) UpdateDrawing(author, rel, expectedHash string, apply func(excalidraw.File) (excalidraw.Envelope, error), now time.Time) (hash string, error)`.
  - `Entry.Kind` (`note` or `drawing`) and `Entry.Title` without `.excalidraw.md`.

- [ ] **Step 1: Write the failing tests**

```go
package vault

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TonyHeadband/obsight-mcp/internal/excalidraw"
	"github.com/TonyHeadband/obsight-mcp/internal/note"
)

func env(t *testing.T) excalidraw.Envelope {
	t.Helper()
	x, y := 0.0, 0.0
	env, err := excalidraw.Build([]excalidraw.Element{{Type: "rectangle", Text: "Box", X: &x, Y: &y}}, excalidraw.Options{}, excalidraw.NewEnvelope(nil), testNow)
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func TestCreateDrawingWritesPluginForm(t *testing.T) {
	v := testVault(t)
	rel, hash, err := v.CreateDrawing("hermes", DrawingInput{Title: "Flow: Water", Folder: "Excalidraw/", Tags: []string{"garden"}, Env: env(t)}, testNow)
	if err != nil || rel != "Excalidraw/flow-water.excalidraw.md" {
		t.Fatalf("%q %v", rel, err)
	}
	raw := readFile(t, v, rel)
	for _, want := range []string{"author: hermes\n", "source: \"\"\n", "tags: [excalidraw, garden]\n", "excalidraw-plugin: parsed\n---\n# Excalidraw Data\n", "```compressed-json\n"} {
		if !strings.Contains(raw, want) {
			t.Errorf("missing %q in:\n%s", want, raw)
		}
	}
	if hash != note.Hash([]byte(raw)) {
		t.Error("hash does not match file")
	}
}

func TestCreateDrawingPathRules(t *testing.T) {
	v := testVault(t)
	for _, c := range []struct {
		path string
		want error
	}{{"a.md", ErrDrawingName}, {"a.excalidraw", ErrNotMarkdown}} {
		if _, _, err := v.CreateDrawing("hermes", DrawingInput{Path: c.path, Env: env(t)}, testNow); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", c.path, err)
		}
	}
	if _, _, err := v.CreateDrawing("hermes", DrawingInput{Env: env(t)}, testNow); !errors.Is(err, ErrNoTarget) {
		t.Errorf("no folder or path: %v", err)
	}
	v.CreateDrawing("hermes", DrawingInput{Path: "a.excalidraw.md", Env: env(t)}, testNow)
	if _, _, err := v.CreateDrawing("claude-code", DrawingInput{Path: "a.excalidraw.md", Env: env(t)}, testNow); !errors.Is(err, ErrExists) {
		t.Errorf("existing: %v", err)
	}
}

func TestUpdateDrawingOwnershipAndHash(t *testing.T) {
	v := testVault(t)
	raw, _ := excalidraw.New([]byte("author: alice\nexcalidraw-plugin: parsed\ntags: [excalidraw]\n"), env(t))
	if err := os.WriteFile(filepath.Join(v.Root, "mine.excalidraw.md"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	apply := func(f excalidraw.File) (excalidraw.Envelope, error) { return f.Envelope(), nil }
	if _, err := v.UpdateDrawing("hermes", "mine.excalidraw.md", note.Hash(raw), apply, testNow); !errors.Is(err, ErrNotOwner) {
		t.Fatalf("a person's drawing: %v", err)
	}
	if got := readFile(t, v, "mine.excalidraw.md"); got != string(raw) {
		t.Error("a refused update changed the file")
	}
	rel, _, _ := v.CreateDrawing("hermes", DrawingInput{Path: "a.excalidraw.md", Env: env(t)}, testNow)
	if _, err := v.UpdateDrawing("hermes", rel, "stale", apply, testNow); !errors.Is(err, ErrStale) {
		t.Errorf("stale: %v", err)
	}
	later := testNow.Add(time.Hour)
	hash, err := v.UpdateDrawing("hermes", rel, note.Hash([]byte(readFile(t, v, rel))), apply, later)
	if err != nil || hash != note.Hash([]byte(readFile(t, v, rel))) || !strings.Contains(readFile(t, v, rel), "updated: "+later.Format(time.RFC3339)+"\n") {
		t.Errorf("update: %v %s", err, readFile(t, v, rel))
	}
}

func TestNoteToolsRefuseDrawings(t *testing.T) {
	v := testVault(t)
	if _, _, err := v.Create("hermes", CreateInput{Path: "x.excalidraw.md", Body: "junk"}, testNow); !errors.Is(err, ErrDrawingPath) {
		t.Errorf("create_note path: %v", err)
	}
	rel, _, _ := v.CreateDrawing("hermes", DrawingInput{Path: "a.excalidraw.md", Env: env(t)}, testNow)
	if err := v.Update("hermes", rel, note.Hash([]byte(readFile(t, v, rel))), "junk", false, testNow); !errors.Is(err, ErrDrawingPath) {
		t.Errorf("update_note: %v", err)
	}
	if !strings.Contains(readFile(t, v, rel), "excalidraw-plugin: parsed") {
		t.Error("a refused update changed the drawing")
	}
}

func TestMoveDrawingKeepsEnding(t *testing.T) {
	v := testVault(t)
	rel, _, _ := v.CreateDrawing("hermes", DrawingInput{Path: "a.excalidraw.md", Env: env(t)}, testNow)
	hash := note.Hash([]byte(readFile(t, v, rel)))
	if err := v.Move("hermes", rel, "b.md", hash); !errors.Is(err, ErrDrawingName) {
		t.Errorf("to a note: %v", err)
	}
	if err := v.Move("hermes", rel, "b.excalidraw.md", hash); err != nil {
		t.Errorf("to a drawing: %v", err)
	}
}

func TestListKind(t *testing.T) {
	v := testVault(t)
	v.CreateDrawing("hermes", DrawingInput{Path: "a.excalidraw.md", Env: env(t)}, testNow)
	os.WriteFile(filepath.Join(v.Root, "b.md"), []byte("# B\n"), 0o644)
	entries, _ := v.List("")
	if len(entries) != 2 || entries[0].Kind != "drawing" || entries[0].Title != "a" || entries[1].Kind != "note" || entries[1].Title != "B" {
		t.Fatalf("%+v", entries)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/vault/ -run 'Drawing|TestListKind|TestNoteToolsRefuse' -v`
Expected: FAIL — undefined: `DrawingInput`.

- [ ] **Step 3: Implement `drawing.go` and the changes in `write.go`, `paths.go`, `vault.go`**

- `frontMatter` gains `Excalidraw string yaml:"excalidraw-plugin,omitempty"`, last.
- `CreateDrawing`: the path rules of `Create` (`folder` or `path`, `ErrNoTarget`, `clean`,
  `Resolve`), then `ErrDrawingName` unless the path ends in `.excalidraw.md`; `tags` is
  `["excalidraw", …]`; `excalidraw.New` builds the bytes and its error propagates; `writeNew`.
- `ReadDrawing`: `Resolve`, read, `excalidraw.Parse`; `ErrNoDrawing` and `ErrBrokenDrawing` pass
  through.
- `UpdateDrawing`: `owned()` first (ownership, then hash, on the file's bytes), then `apply`,
  `Set`, `writeAtomic` with the file's mode.
- `Create` and `Update` return `ErrDrawingPath` for a `.excalidraw.md` path. `Move` returns
  `ErrDrawingName` when `from` is a drawing and `to` is not.
- `ErrNotMarkdown`: "only Markdown notes and .excalidraw.md drawings are supported; use a path
  ending in .md or .excalidraw.md".
- `Entry.Kind`: `drawing` when the path ends in `.excalidraw.md`, else `note`; `title` strips
  `.excalidraw.md` first.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./...`
Expected: PASS (every package).

- [ ] **Step 5: Commit**

```bash
git add internal/vault/drawing.go internal/vault/drawing_test.go internal/vault/write.go internal/vault/paths.go internal/vault/vault.go
git commit -m "vault: drawings get the notes' file rules, and the notes' tools refuse them"
```

---

### Task 9: The layout check

**Files:**
- Create: `internal/excalidraw/check.go`, `internal/excalidraw/geometry.go`
- Test: `internal/excalidraw/check_test.go`

**Interfaces:**
- Consumes: `Envelope`, `Raw` and its accessors, `Simplify`, `Layout`'s side rule (Tasks 4–6).
- Produces:
  - `type Issue struct{ Severity, Code, Element, Message, Fix string }` with JSON names
    `severity` (`error` | `warning`), `code`, `element` (the Excalidraw id, omitted when the
    issue is the whole diagram's), `message`, `fix` (omitted when the message already says it).
  - `func Check(env Envelope) []Issue` — the issues of a scene, errors first, then warnings,
    each group in scene order. Empty when the scene is clean.

- [ ] **Step 1: Write the failing tests**

```go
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
	env = mustBuild(t, []Element{{ID: "a", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)}, {Type: "line", FromPoint: &Point{100, 50}, ToPoint: &Point{180, 50}}}, Options{})
	if codes := issueCodes(Check(env)); !slices.Contains(codes, "unbound_arrow_end") {
		t.Errorf("a free end on a's edge: %v", codes)
	}
	// Diagram too wide: warning diagram_aspect.
	wide := mustBuild(t, []Element{{ID: "a", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)}, {ID: "b", Type: "rectangle", X: ptr(2000.0), Y: ptr(0.0)}}, Options{})
	if codes := issueCodes(Check(wide)); !slices.Contains(codes, "diagram_aspect") {
		t.Errorf("2000 px wide, 100 tall: %v", codes)
	}
}

func TestCheckSeverityOrder(t *testing.T) {
	// Errors come before warnings, whatever their scene order.
	env := mustBuild(t, []Element{{ID: "a", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)}, {Type: "line", FromPoint: &Point{100, 50}, ToPoint: &Point{180, 50}}}, Options{})
	byID(env, rectID(env))["width"] = 20.0
	issues := Check(env)
	if len(issues) < 2 || issues[0].Severity != "error" || issues[len(issues)-1].Severity != "warning" {
		t.Fatalf("%+v", issues)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/excalidraw/ -run 'TestCheck' -v`
Expected: FAIL — undefined: `Check`, `Issue`.

- [ ] **Step 3: Implement `check.go` and `geometry.go`**

Port from Excalidraw's official layout checker
(`https://raw.githubusercontent.com/excalidraw/cli/master/src/layout/scene-check.ts`): its thresholds,
severities and message wording, for the checks that need no glyph measurement. Fetch the file
once and keep its numbers verbatim in constants with a comment naming the source; where its
wording is quoted below, use it.

| Code | Severity | Rule |
|---|---|---|
| `text_overflow` | error | a bound text's box is not inside its container's box, 4 px tolerance: "The label of <id> does not fit inside it. Enlarge the shape or shorten the label." |
| `word_break` | error | a line of a bound text ends inside a word of `originalText`: "… breaks a word: its box is narrower than the word. Use shorter words, a smaller fontSize, or a wider box." |
| `arrow_inside_bound_shape` | error | a bound arrow runs inside the shape it is bound to instead of stopping at its edge |
| `arrow_through_shape` | error | an arrow's path passes more than `EDGE_TOLERANCE` 6 px inside a shape it is not bound to: "Reroute it around the shape (an elbow with a detour, or move the shape), or connect from another side." |
| `tight_text` | warning | a non-centred label with less than `MIN_TEXT_INSET` 8 px from its box's edge (suggest 12); centred rectangle labels are exempt |
| `arrow_detour` | warning | path length > direct length × 1.6 + 120: "Leave at least 60px between the shapes' facing sides, or bind the sides that face each other." |
| `unbound_arrow_end` | warning | an end within 16 px of a shape at least 32 px wide, not bound to it: "… so it detaches when the shape moves." |
| `arrow_overlap`, `arrow_crossing` | warning | two arrows within 6 px over 40 px; two or more crossings in a diagram |
| `label_overlap`, `text_overlap`, `line_through_text` | warning | two labels closer than `LABEL_GAP` 6 px; a label or text over a shape it is not bound to; an arrow through a text |
| `shape_overlap` | warning | two shapes' boxes overlap when neither is the other's container |
| `diagram_aspect` | warning | wider or taller than 3:1 and at least 1600 px: "too wide to read on one screen. Regenerate it top to bottom." |

`geometry.go` holds the exact geometry for rectangles, diamonds and ellipses (a point inside a
shape, a segment's depth inside a shape, two segments crossing) and a connector's path length;
`isDeleted` elements are skipped.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/excalidraw/ -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/excalidraw/check.go internal/excalidraw/geometry.go internal/excalidraw/check_test.go
git commit -m "excalidraw: a layout check with the official thresholds, so an agent sees what a person would"
```

---

### Task 10: The tools

**Files:**
- Modify: `internal/server/server.go`
- Test: `internal/server/server_test.go`

**Interfaces:**
- Consumes: `vault.CreateDrawing`, `ReadDrawing`, `UpdateDrawing`, `DrawingInput`, `IsDrawing`,
  `ErrDrawingName`, `ErrDrawingPath` (Task 8); `excalidraw.Build`, `Options`, `Element`, `Simplify`,
  `ErrNoDrawing`, `ErrBrokenDrawing`, `ValidationError` (Tasks 2, 5–7); `excalidraw.Check`, `Issue`
  (Task 9).
- Produces: tools `create_drawing`, `update_drawing` and `check_drawing`; the first two return
  `issues` from `Check` on the scene they wrote (an empty list when clean); `read_note` on a
  drawing returns `content` as `{"elements": [...]}` from `Simplify`; `list_notes` entries carry
  `kind`.

- [ ] **Step 1: Write the failing tests**

```go
func drawingArgs() map[string]any {
	return map[string]any{"title": "Flow", "folder": "Excalidraw", "direction": "down", "elements": []any{
		map[string]any{"id": "start", "type": "ellipse", "text": "Start"},
		map[string]any{"id": "work", "type": "rectangle", "text": "Do the work"},
		map[string]any{"type": "arrow", "from": "start", "to": "work", "text": "go"},
	}}
}

func TestCreateDrawing(t *testing.T) {
	e := setup(t)
	m := structured(t, call(t, e.connect(t, "tok-hermes"), "create_drawing", drawingArgs()))
	if m["path"] != "Excalidraw/flow.excalidraw.md" || m["embed"] != "![[flow.excalidraw]]" || m["hash"] == "" {
		t.Fatalf("%v", m)
	}
	if issues, ok := m["issues"].([]any); !ok || len(issues) != 0 {
		t.Fatalf("a clean drawing returns an empty list of issues: %v", m["issues"])
	}
	raw, _ := os.ReadFile(filepath.Join(e.root, "Excalidraw", "flow.excalidraw.md"))
	if !strings.Contains(string(raw), "author: hermes\n") || !strings.Contains(string(raw), "excalidraw-plugin: parsed\n") {
		t.Fatalf("file:\n%s", raw)
	}
}

func TestCheckDrawing(t *testing.T) {
	e := setup(t)
	cs := e.connect(t, "tok-hermes")
	structured(t, call(t, cs, "create_drawing", drawingArgs()))
	m := structured(t, call(t, cs, "check_drawing", map[string]any{"path": "Excalidraw/flow.excalidraw.md"}))
	if issues, ok := m["issues"].([]any); !ok || len(issues) != 0 {
		t.Fatalf("%v", m)
	}
}

func TestDrawingRoundTrip(t *testing.T) {
	e := setup(t)
	cs := e.connect(t, "tok-hermes")
	created := structured(t, call(t, cs, "create_drawing", drawingArgs()))
	path := created["path"].(string)
	r := structured(t, call(t, cs, "read_note", map[string]any{"path": path}))
	var scene struct {
		Elements []map[string]any `json:"elements"`
	}
	if err := json.Unmarshal([]byte(r["content"].(string)), &scene); err != nil || len(scene.Elements) != 3 {
		t.Fatalf("read_note content: %v %q", err, r["content"])
	}
	var start map[string]any
	for _, el := range scene.Elements {
		if el["text"] == "Start" {
			start = el
		}
	}
	if start == nil {
		t.Fatalf("no Start element in %s", r["content"])
	}
	res := call(t, cs, "update_drawing", map[string]any{"path": path, "expected_hash": r["hash"], "elements": []any{
		map[string]any{"id": start["id"], "type": "ellipse", "text": "Begin"}}})
	if res.IsError {
		t.Fatalf("update_drawing: %q", text(res))
	}
	r = structured(t, call(t, cs, "read_note", map[string]any{"path": path}))
	if !strings.Contains(r["content"].(string), `"text":"Begin"`) {
		t.Errorf("after update: %s", r["content"])
	}
	res = call(t, cs, "update_drawing", map[string]any{"path": path, "expected_hash": created["hash"], "elements": []any{}})
	if !res.IsError || !strings.Contains(text(res), "read_note") {
		t.Fatalf("stale hash: %v %q", res.IsError, text(res))
	}
}

func TestReadNoteOnPluginSavedDrawing(t *testing.T) {
	e := setup(t)
	x, y := 0.0, 0.0
	env, err := excalidraw.Build([]excalidraw.Element{{Type: "rectangle", Text: "Box", X: &x, Y: &y}}, excalidraw.Options{}, excalidraw.NewEnvelope(nil), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := excalidraw.New([]byte("author: claude-code\nexcalidraw-plugin: parsed\ntags: [excalidraw]\n"), env)
	if err := os.MkdirAll(filepath.Join(e.root, "Excalidraw"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.root, "Excalidraw", "saved.excalidraw.md"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	r := structured(t, call(t, e.connect(t, "tok-hermes"), "read_note", map[string]any{"path": "Excalidraw/saved.excalidraw.md"}))
	if r["author"] != "claude-code" || !strings.Contains(r["content"].(string), `"type":"rectangle"`) {
		t.Fatalf("%v", r)
	}
}

func TestDrawingRefusals(t *testing.T) {
	e := setup(t)
	cs := e.connect(t, "tok-hermes")
	os.WriteFile(filepath.Join(e.root, "empty.excalidraw.md"), []byte("---\nauthor: hermes\n---\n\n"), 0o644)
	cases := []struct {
		name, tool string
		args       map[string]any
		want       string
	}{
		{"create_note on a drawing", "create_note", map[string]any{"path": "x.excalidraw.md", "body": "junk"}, "this is a drawing; use create_drawing or update_drawing"},
		{"update_note on a drawing", "update_note", map[string]any{"path": "empty.excalidraw.md", "expected_hash": "x", "body": "junk"}, "this is a drawing; use create_drawing or update_drawing"},
		{"path not a drawing", "create_drawing", map[string]any{"path": "x.md", "elements": []any{}}, "a drawing's path ends in .excalidraw.md"},
		{"no folder or path", "create_drawing", map[string]any{"title": "T"}, "choose the folder this drawing belongs to, or an exact path; ask the user when you cannot tell"},
		{"bad type", "create_drawing", map[string]any{"folder": "Excalidraw", "elements": []any{map[string]any{"type": "blob"}}}, `unknown type "blob"`},
		{"no section", "read_note", map[string]any{"path": "empty.excalidraw.md"}, "no Excalidraw drawing section"},
	}
	for _, c := range cases {
		res := call(t, cs, c.tool, c.args)
		if !res.IsError || !strings.Contains(text(res), c.want) || strings.Contains(text(res), "internal error") {
			t.Errorf("%s: got %v %q", c.name, res.IsError, text(res))
		}
	}
	if entries, _ := os.ReadDir(e.root); len(entries) != 1 { // only empty.excalidraw.md
		t.Errorf("files written: %v", entries)
	}
}

func TestListNotesKind(t *testing.T) {
	e := setup(t)
	cs := e.connect(t, "tok-hermes")
	structured(t, call(t, cs, "create_drawing", drawingArgs()))
	m := structured(t, call(t, cs, "list_notes", map[string]any{"folder": "Excalidraw"}))
	if n := m["notes"].([]any)[0].(map[string]any); n["kind"] != "drawing" || n["title"] != "flow" {
		t.Fatalf("%v", n)
	}
}
```

Update `TestToolList`'s `want` to
`[]string{"check_drawing", "create_drawing", "create_note", "list_conflicts", "list_notes", "move_note", "read_note", "search", "update_drawing", "update_note"}`.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/server/ -run 'Drawing|TestListNotesKind|TestToolList' -v`
Expected: FAIL — `create_drawing` is not a tool.

- [ ] **Step 3: Implement the tools in `server.go`**

- Inputs, with `jsonschema` descriptions in the house style:
  - `createDrawingIn{ Folder, Path, Title string; Direction string; Elements []excalidraw.Element; Tags []string; Hindsight, Source string }`.
  - `updateDrawingIn{ Path, ExpectedHash string; Elements []excalidraw.Element; Direction string; Append bool }`.
  - `drawingOut{ Path, Hash, Embed string }`; `updateOut` reused for `update_drawing`.
- `createDrawing`: `hindsight` and `source` as `create`; folder and path as `create`;
  `excalidraw.Build(in.Elements, excalidraw.Options{Direction: in.Direction}, excalidraw.NewEnvelope(nil), a.now())`;
  `v.CreateDrawing`; `embed` is `![[` + the file name without `.excalidraw.md` + `.excalidraw]]`;
  `issues` is `excalidraw.Check` of the scene written, never nil.
- `updateDrawing`: `v.UpdateDrawing` with `apply` calling `Build(in.Elements, Options{Direction, Append}, f.Envelope(), a.now())`;
  `issues` likewise from the scene `apply` returned.
- `checkDrawing`: `v.ReadDrawing`, then `excalidraw.Check(f.Envelope())` — the issues of a stored
  drawing, without writing. Description: "Report the layout issues of a drawing: errors (a label
  outside its shape, an arrow through a shape, a broken word) and warnings (detours, overlaps, a
  diagram too wide). Fix every error before finishing a drawing."
- `read`: `vault.IsDrawing(in.Path)` → `ReadDrawing`; `Content` is the JSON of
  `struct{ Elements []excalidraw.Element }{Simplify(f.Envelope())}`.
- `list`: `Kind` on `entryOut`.
- `fail`: `*excalidraw.ValidationError` as is; `ErrNoDrawing`, `ErrBrokenDrawing` with the path;
  `ErrDrawingName`, `ErrDrawingPath` as they are; `ErrNoTarget` says "drawing" when `op` is a
  drawing tool.
- Descriptions: `create_drawing` says "Create an Excalidraw drawing the user opens in Obsidian.
  Elements: rectangles, ellipses, diamonds with text, text, arrows and lines. Positions are
  optional: elements without x and y follow the arrows. Pass folder or path (ending in
  .excalidraw.md). Never overwrites." with an example; `update_drawing` says "Change a drawing an
  agent wrote. Call read_note first and pass its hash as expected_hash. Send only what changes:
  an element's id keeps everything you do not mention. Without append, elements you do not send
  are removed." with an example; `read_note`'s description adds "For a drawing, content is its
  elements."

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./... && go vet ./...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/server/server.go internal/server/server_test.go
git commit -m "server: create_drawing and update_drawing, and read_note reads a drawing"
```

---

### Task 11: Guidance

**Files:**
- Modify: `internal/server/instructions.go`, `internal/server/server.go` (descriptions, if Task 10 left them short), `skills/obsight/SKILL.md`, `README.md`
- Test: `internal/server/server_test.go` (`TestServerInstructions`, `TestToolDescriptionsCarryRules`)

**Interfaces:**
- Consumes: the tools of Task 10 and the check of Task 9.

- [ ] **Step 1: Write the failing tests**

Add to `TestServerInstructions`'s `wants`: `"create_drawing"`, `"positions are optional"`,
`"send only what changes"`, `"strokes and images the user drew are kept"`, `"issues"`,
`"fix every error"`. Add to `TestToolDescriptionsCarryRules`'s `checks`:
`"create_drawing": {"folder", "never overwrites", "positions"}`,
`"update_drawing": {"read_note", "expected_hash", "send only what changes"}`,
`"check_drawing": {"errors", "warnings"}`, and to `"read_note"`: `"drawing"`.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/server/ -run 'TestServerInstructions$|TestToolDescriptionsCarryRules' -v`
Expected: FAIL — instructions missing "create_drawing".

- [ ] **Step 3: Write the guidance**

- Instructions (`instructions.go`), after the "To change a note" line:

```
- To draw (a diagram, a flowchart, a sketch), call create_drawing with elements: rectangles, ellipses and diamonds with text, text, arrows and lines with from, to and a label. Positions are optional: elements without x and y follow the arrows, left to right or top to bottom (direction). Leave the size of a labelled shape to the server. The user opens the drawing in Obsidian.
- To change a drawing: read_note returns its elements in the same vocabulary; call update_drawing with expected_hash and send only what changes (an element's id keeps everything you do not mention). Elements you do not send are removed unless append is true; strokes and images the user drew are kept for you.
- create_drawing and update_drawing return issues from a layout check, and check_drawing reports a stored drawing's: an error (a label outside its shape, an arrow through a shape, a broken word) means the drawing is wrong — fix every error before you finish; warnings are worth a look.
```

- `skills/obsight/SKILL.md`: a "Draw" section after "Change agent-owned notes", written from
  the research in `.superpowers/sdd/2026-12-30-excalidraw-drawings/research-excalidraw-skills.md`
  (its "Worth adopting" list for the skill text, §b): when to draw and the flowchart example
  (`drawingArgs`'s three elements); **let the server size a labelled shape** (omit width and
  height) and why — an ellipse fits only about 0.65 of its width in text, a diamond half; the
  width rule (Excalifont is about 0.5 × fontSize per character, 0.7 for capitals) and "\n" for
  intentional breaks, labels of at most 20 characters on a line, arrow labels of at most 12; the
  spacing numbers (ranks 72–120 apart, 60 between siblings, 120 when an arrow has a label); arrow
  rules — bind by `from`/`to`, an elbow between two shapes on one row is a straight line by
  design, so `elbow` is for shapes on different rows or columns, straight otherwise, dashed for
  async, dotted for weak; fonts (16 for labels, 20 for titles, never below 14, no emoji); titles
  and annotations as free-standing text, never the label of a zone rectangle; the planning step
  from the most-installed skill (map each concept to a pattern — fan-out, convergence, timeline,
  cycle — and ask whether the structure still communicates without its text); the order of work
  (zones, shapes with text, arrows by id, annotations); and the loop: read `issues`, fix every
  error, re-check, and say what you fixed. Plus read before changing, send only what changes, and
  that a drawing embeds in a note with `![[name.excalidraw]]`.
- `README.md`: the tools table gains the three tools, `issues` on the drawing tools and
  `read_note`'s drawing behaviour and `list_notes`'s `kind`; the front matter table gains
  `excalidraw-plugin`; a "Drawings" section under "Notes and front matter" with the vocabulary
  table from the spec, the layout check and its issue codes, the compressed form, and the
  ownership rule as for notes.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/server/instructions.go internal/server/server.go internal/server/server_test.go skills/obsight/SKILL.md README.md
git commit -m "docs: tell agents, where they read it, how to draw"
```

---

### Task 12: Roll out and check the live vault

**Files:**
- Modify outside this repo: the deployment of obsight-mcp in the `proxima-station-apps` clone under `/mnt/storage/Development` (the only clone); the installed copies of `skills/obsight/SKILL.md` on each machine
- Modify: the front matter of this plan and its spec

- [ ] **Step 1: Confirm the branch**

Run: `go vet ./... && go test ./...`
Expected: PASS.

- [ ] **Step 2: Ask the owner to publish**

Both changes ship together, once, after this branch is built. Say: "main holds the
ownership-and-filing commits; this branch merges on top, and one tag releases both. The release
workflow builds the image from a `v*` tag, and the tag message and the GitHub release name the two
breaking changes of the notes work (no default folder, shared agent ownership) and the drawings."
Push and tag only on their word. Nothing deploys before this step.

- [ ] **Step 3: Wait for the image, point the deployment at it**

As in the ownership-and-filing plan, Task 5: wait for the release run, change the image tag in the
deployment, commit with a message that says why, push on the owner's word; follow the
`proxima-homelab` skill if the sync needs a nudge.

- [ ] **Step 4: Check the live vault through the `obsight` tools**

In a session opened after the rollout:

- `create_drawing` with `path: "Excalidraw/rollout-check.excalidraw.md"` and `drawingArgs`'
  elements succeeds with no issues; the owner opens it in Obsidian: text fits, arrows bind,
  labels sit on arrows. `check_drawing` on it returns no errors.
- The owner edits it (moves a box, draws a stroke) and saves. `read_note` returns the moved box and
  lists the stroke; `update_drawing` with that hash changes a text; the stroke survives.
- Tell the owner they can delete the check drawing.

- [ ] **Step 5: Refresh the installed skill copies**

Run: for each machine, copy `skills/obsight/SKILL.md` from this branch to where that machine's
agents load it (for Claude Code: `~/.claude/skills/obsight/SKILL.md`); `diff` prints nothing.

- [ ] **Step 6: Mark the work done**

With Steps 4 and 5 passing, set `status: done` on the spec and this plan and commit:
`docs: mark the Excalidraw drawings spec and plan done`.

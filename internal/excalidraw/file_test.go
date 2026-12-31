package excalidraw

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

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
func firstOf(env Envelope, typ string) Raw { // the first element of a type
	for _, r := range env.Elements {
		if r["type"] == typ {
			return r
		}
	}
	return nil
}
func mustScene(t *testing.T, env Envelope) string {
	t.Helper()
	s, err := env.Scene()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestNewFileLayout(t *testing.T) {
	env := oneBox(t)
	want := "---\n" + fm + "---\n# Excalidraw Data\n\n## Text Elements\nBox ^" + textID(env) + "\n\n%%\n" + block(env) + "\n"
	got, err := New([]byte(fm), env)
	if err != nil || string(got) != want {
		t.Fatalf("file: %v\n%q\nwant:\n%q", err, got, want)
	}
}

func TestNewRefusesUnencodableScene(t *testing.T) {
	env := oneBox(t)
	env.Elements = append(env.Elements, Raw{"id": "nan", "type": "rectangle", "x": math.NaN()})
	out, err := New([]byte(fm), env)
	if err == nil || out != nil {
		t.Errorf("a scene that does not encode: %q, %v", out, err)
	}
}

func TestNewNoTextElements(t *testing.T) {
	env := mustBuild(t, []Element{{Type: "line", FromPoint: &Point{X: 0, Y: 0}, ToPoint: &Point{X: 10, Y: 10}}}, Options{})
	out, err := New([]byte(fm), env)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "## Text Elements\n%%\n## Drawing\n") {
		t.Errorf("an empty text section or a missing %%%%:\n%s", out)
	}
}

func TestParseRoundTrip(t *testing.T) {
	raw, err := New([]byte(fm), oneBox(t))
	if err != nil {
		t.Fatal(err)
	}
	f, err := Parse(raw)
	if err != nil || f.Note().Author() != "hermes" || len(f.Envelope().Elements) != 2 {
		t.Fatalf("parse: %v, author %q", err, f.Note().Author())
	}
	if got := string(f.Render()); string(raw) != got {
		t.Errorf("Render before Set changed the file:\n%q\n%q", raw, got)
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
	back, err := Parse([]byte(out))
	if err != nil || len(back.Envelope().Elements) != 3 || back.Envelope().Elements[2]["text"] != "more" {
		t.Errorf("re-parse: %v, %d elements", err, len(back.Envelope().Elements))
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
	if got := string(f.Render()); got != raw {
		t.Errorf("Render before Set changed the file:\n%q\n%q", raw, got)
	}
	if err := f.Set(env, buildNow); err != nil {
		t.Fatal(err)
	}
	out := string(f.Render())
	if !strings.HasSuffix(out, "\n```\n%%\n") {
		t.Errorf("the file does not end with the drawing's %%%% and a newline:\n...%s", out[len(out)-40:])
	}
	for _, want := range []string{"zzz: 1", "Switch to EXCALIDRAW VIEW", "author: hermes", "excalidraw-plugin: parsed"} {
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
	env := oneBox(t)
	comp, _ := env.Compressed()
	for name, raw := range map[string]string{
		"empty stream": "---\nauthor: hermes\n---\n## Drawing\n```compressed-json\n" + Compress("") + "\n```\n%%",
		"cut stream":   "---\nauthor: hermes\n---\n## Drawing\n```compressed-json\n" + comp[:len(comp)/2] + "\n```\n%%",
		"not a scene":  "---\nauthor: hermes\n---\n## Drawing\n```json\n[1, 2]\n```\n%%",
		"not json":     "---\nauthor: hermes\n---\n## Drawing\n```json\n{oops}\n```\n%%",
		"no type":      "---\nauthor: hermes\n---\n## Drawing\n```json\n{}\n```\n%%",
		"foreign type": "---\nauthor: hermes\n---\n## Drawing\n```json\n{\"type\":\"canvas\",\"elements\":[]}\n```\n%%",
	} {
		if _, err := Parse([]byte(raw)); !errors.Is(err, ErrBrokenDrawing) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, raw := range map[string]string{
		"heading only":       "---\nauthor: hermes\n---\n## Drawing\n",
		"other language":     "---\nauthor: hermes\n---\n## Drawing\n```python\nprint(1)\n```\n%%",
		"text elements only": "---\nauthor: hermes\n---\n# Excalidraw Data\n\n## Text Elements\nBox ^abcdefgh\n\n%%\n",
		"mid-line":           "---\nauthor: hermes\n---\ntext # Excalidraw Data\n",
	} {
		if _, err := Parse([]byte(raw)); !errors.Is(err, ErrNoDrawing) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The plugin's own fallback reads a block whose closing fence is missing.
	f, err := Parse([]byte("---\nauthor: hermes\n---\n## Drawing\n```json\n{\"type\":\"excalidraw\"}"))
	if err != nil || f.Envelope().Type != "excalidraw" {
		t.Errorf("unclosed fence: %v, %+v", err, f.Envelope())
	}
}

func TestParseCRLFFile(t *testing.T) {
	env := oneBox(t)
	raw := "\xef\xbb\xbf" + strings.ReplaceAll("---\nauthor: hermes\n---\n# Excalidraw Data\n\n## Text Elements\nBox ^"+textID(env)+"\n\n%%\n"+block(env)+"\n", "\n", "\r\n")
	f, err := Parse([]byte(raw))
	if err != nil || len(f.Envelope().Elements) != 2 {
		t.Fatalf("crlf file: %v", err)
	}
	if err := f.Set(env, buildNow); err != nil {
		t.Fatal(err)
	}
	out := string(f.Render())
	if !strings.HasPrefix(out, "\xef\xbb\xbf---\r\nauthor: hermes\r\nupdated: ") || !strings.Contains(out, "Box ^"+textID(env)+"\n\n%%\n## Drawing\n") {
		t.Errorf("the bom and crlf front matter kept, the sections written anew:\n%s", out)
	}
}

func TestParseSectionIsAWholeLine(t *testing.T) {
	env := oneBox(t)
	raw := "---\nauthor: hermes\n---\n# Excalidraw Data follows below.\n\n# Excalidraw Data\n\n## Text Elements\n%%\n" + block(env) + "\n"
	f, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Set(env, buildNow); err != nil {
		t.Fatal(err)
	}
	if out := string(f.Render()); !strings.Contains(out, "---\n# Excalidraw Data follows below.\n\n# Excalidraw Data\n\n## Text Elements\nBox ^") {
		t.Errorf("the text before the heading line is pre, kept:\n%s", out)
	}
}

func TestTextElementsKeepNewlines(t *testing.T) {
	env, err := Build([]Element{
		{ID: "a", Type: "rectangle", X: ptr(0.0), Y: ptr(0.0)},
		{ID: "b", Type: "rectangle", X: ptr(400.0), Y: ptr(0.0)},
		{Type: "arrow", From: "a", To: "b", Text: "yes\nno"},
	}, Options{}, NewEnvelope(nil), buildNow)
	if err != nil {
		t.Fatal(err)
	}
	data, err := New([]byte(fm), env)
	if err != nil {
		t.Fatal(err)
	}
	out := string(data)
	// The plugin reads the section by ^id, so a label's newline is written as it is: a literal \n would show in the drawing.
	if !strings.Contains(out, "\nyes\nno ^") {
		t.Errorf("the label's newline is not kept in the text elements:\n%s", out)
	}
	back, err := Parse([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if label := labelOf(back.Envelope()); label == nil || label["text"] != "yes\nno" || label["originalText"] != "yes\nno" {
		t.Errorf("scene lost the newline: %v", label)
	}
}

func TestTextElementsCarryUnwrappedText(t *testing.T) {
	// A long text wraps inside its box; the section carries it unwrapped, since the plugin re-wraps what it reads there. The box is wide enough for its words: Build refuses one that would break a word.
	env := mustBuild(t, []Element{{Type: "rectangle", Text: "a long text that wraps inside a narrow box", X: ptr(0.0), Y: ptr(0.0), Width: ptr(120.0)}}, Options{})
	text := textOf(env, firstOf(env, "rectangle")["id"].(string))
	if wrapped := text["text"].(string); !strings.Contains(wrapped, "\n") {
		t.Fatalf("the fixture does not wrap: %q", wrapped)
	}
	out, err := New([]byte(fm), env)
	if err != nil {
		t.Fatal(err)
	}
	if want := text["originalText"].(string) + " ^" + text["id"].(string) + "\n"; !strings.Contains(string(out), "\n"+want) {
		t.Errorf("the text elements do not carry the unwrapped text %q:\n%s", want, out)
	}
	if strings.Contains(string(out), "\n"+text["text"].(string)+" ^") {
		t.Errorf("the text elements carry the wrapped text:\n%s", out)
	}
}

func TestSetKeepsPluginSections(t *testing.T) {
	env := oneBox(t)
	sections := "## Element Links\n" + firstOf(env, "rectangle")["id"].(string) + ": [[Some note]]\n\n## Embedded Files\nabc12345: [[image.png]]\nabc12346: $$x^2$$\n\n"
	raw := "---\nauthor: hermes\nexcalidraw-plugin: raw\ntags: [excalidraw]\n---\n# Excalidraw Data\n\n## Text Elements\nOld ^oldid\n\n" + sections + "%%\n## Drawing\n```json\n" + mustScene(t, env) + "\n```\n%%"
	f, err := Parse([]byte(raw))
	if err != nil || len(f.Envelope().Elements) != 2 {
		t.Fatalf("parse: %v", err)
	}
	if err := f.Set(env, buildNow); err != nil {
		t.Fatal(err)
	}
	out := string(f.Render())
	want := "## Text Elements\nBox ^" + textID(env) + "\n\n" + sections + "%%\n## Drawing\n```compressed-json\n"
	if !strings.Contains(out, want) {
		t.Errorf("the plugin's sections are not kept between the text elements and the drawing:\n%s", out)
	}
	if !strings.Contains(out, "excalidraw-plugin: raw\n") || strings.Count(out, "excalidraw-plugin") != 1 {
		t.Errorf("the plugin key stays as it was, once:\n%s", out)
	}
	again, err := Parse([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if err := again.Set(env, buildNow); err != nil {
		t.Fatal(err)
	}
	if second := string(again.Render()); second != out {
		t.Errorf("a second Set changed the file:\n%s\n%s", out, second)
	}
}

func TestSetAddsPluginKey(t *testing.T) {
	env := oneBox(t)
	raw := "---\nauthor: hermes\ntags: [excalidraw]\n---\n# Excalidraw Data\n\n## Text Elements\n%%\n" + block(env)
	f, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Set(env, buildNow.Add(500*time.Millisecond)); err != nil { // to the second, as update_note writes it
		t.Fatal(err)
	}
	out := string(f.Render())
	want := "---\nauthor: hermes\ntags: [excalidraw]\nupdated: " + buildNow.Format(time.RFC3339) + "\nexcalidraw-plugin: parsed\n---\n# Excalidraw Data\n\n## Text Elements\nBox ^" + textID(env) + "\n\n%%\n"
	if !strings.HasPrefix(out, want) {
		t.Errorf("the missing key is appended after the others and nothing else changes:\n%s\nwant prefix:\n%s", out, want)
	}
}

func TestWriteSample(t *testing.T) {
	dir := os.Getenv("OBSIGHT_SAMPLE_DIR")
	if dir == "" {
		t.Skip("set OBSIGHT_SAMPLE_DIR to write a drawing to open in Obsidian")
	}
	env := mustBuild(t, sample(), Options{Direction: DirRight})
	data, err := New([]byte(fm), env)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "obsight-sample.excalidraw.md"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

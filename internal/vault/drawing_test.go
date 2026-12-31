package vault

import (
	"errors"
	"math"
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

func TestCreateDrawingTagsExcalidrawOnce(t *testing.T) {
	// excalidraw leads the tags once, even when the agent names it too.
	v := testVault(t)
	rel, _, err := v.CreateDrawing("hermes", DrawingInput{Path: "a.excalidraw.md", Tags: []string{"excalidraw", "garden", "garden"}, Env: env(t)}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, v, rel); !strings.Contains(got, "\ntags: [excalidraw, garden]\n") {
		t.Errorf("tags:\n%s", got)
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
	if _, err := v.Update("hermes", rel, note.Hash([]byte(readFile(t, v, rel))), "junk", false, nil, testNow); !errors.Is(err, ErrDrawingPath) {
		t.Errorf("update_note: %v", err)
	}
	if !strings.Contains(readFile(t, v, rel), "excalidraw-plugin: parsed") {
		t.Error("a refused update changed the drawing")
	}
}

func TestMoveKeepsKind(t *testing.T) {
	v := testVault(t)
	rel, _, _ := v.CreateDrawing("hermes", DrawingInput{Path: "a.excalidraw.md", Env: env(t)}, testNow)
	hash := note.Hash([]byte(readFile(t, v, rel)))
	if err := v.Move("hermes", rel, "b.md", hash); !errors.Is(err, ErrDrawingName) {
		t.Errorf("a drawing to a note: %v", err)
	}
	if err := v.Move("hermes", rel, "b.excalidraw.md", hash); err != nil {
		t.Errorf("to a drawing: %v", err)
	}
	write(t, v, "n.md", ownNote)
	if err := v.Move("hermes", "n.md", "m.excalidraw.md", note.Hash([]byte(ownNote))); !errors.Is(err, ErrDrawingName) {
		t.Errorf("a note to a drawing: %v", err)
	}
	if readFile(t, v, "n.md") != ownNote {
		t.Error("a refused move changed the note")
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

func TestCreateDrawingFrontMatterOrder(t *testing.T) {
	v := testVault(t)
	rel, _, err := v.CreateDrawing("hermes", DrawingInput{Path: "a.excalidraw.md", Source: "mcp", Hindsight: note.KindMemory, Env: env(t)}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	want := "---\nauthor: hermes\ncreated: 2026-12-08T10:30:00+01:00\nupdated: 2026-12-08T10:30:00+01:00\nsource: mcp\nhindsight: memory\ntags: [excalidraw]\nexcalidraw-plugin: parsed\n---\n"
	if got := readFile(t, v, rel); !strings.HasPrefix(got, want) {
		t.Errorf("front matter:\n%s\nwant the prefix:\n%s", got, want)
	}
	// A tag that needs quoting keeps it inside the flow list, as yaml.Marshal writes it.
	rel, _, err = v.CreateDrawing("hermes", DrawingInput{Path: "q.excalidraw.md", Tags: []string{"2026", "yes"}, Env: env(t)}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, v, rel); !strings.Contains(got, "\ntags: [excalidraw, \"2026\", \"yes\"]\n") {
		t.Errorf("quoted tags:\n%s", got)
	}
}

func TestCreateDrawingRefusesUnencodableScene(t *testing.T) {
	v := testVault(t)
	bad := env(t)
	bad.Elements = append(bad.Elements, excalidraw.Raw{"id": "nan", "type": "rectangle", "x": math.NaN()})
	if _, _, err := v.CreateDrawing("hermes", DrawingInput{Folder: "new", Env: bad}, testNow); err == nil {
		t.Error("a scene that does not encode was written")
	}
	if _, err := os.Stat(filepath.Join(v.Root, "new")); !os.IsNotExist(err) {
		t.Errorf("folder made: %v", err)
	}
}

func TestReadDrawing(t *testing.T) {
	v := testVault(t)
	rel, _, err := v.CreateDrawing("hermes", DrawingInput{Path: "a.excalidraw.md", Env: env(t)}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	f, hash, err := v.ReadDrawing(rel)
	els := excalidraw.Simplify(f.Envelope())
	if err != nil || hash != note.Hash([]byte(readFile(t, v, rel))) || f.Note().Author() != "hermes" || len(els) != 1 || els[0].Text != "Box" {
		t.Fatalf("ReadDrawing: %v, author %q, %+v", err, f.Note().Author(), els)
	}
	write(t, v, "empty.excalidraw.md", "---\nauthor: hermes\n---\n\n")
	if _, _, err := v.ReadDrawing("empty.excalidraw.md"); !errors.Is(err, excalidraw.ErrNoDrawing) {
		t.Errorf("no section: %v", err)
	}
	write(t, v, "broken.excalidraw.md", "---\nauthor: hermes\n---\n## Drawing\n```compressed-json\nnot lz-string!!\n```\n%%")
	if _, _, err := v.ReadDrawing("broken.excalidraw.md"); !errors.Is(err, excalidraw.ErrBrokenDrawing) {
		t.Errorf("broken block: %v", err)
	}
	if _, _, err := v.ReadDrawing("missing.excalidraw.md"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
}

func TestUpdateDrawingRefusalLeavesFile(t *testing.T) {
	v := testVault(t)
	rel, hash, err := v.CreateDrawing("hermes", DrawingInput{Path: "a.excalidraw.md", Env: env(t)}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	write(t, v, "empty.excalidraw.md", "---\nauthor: hermes\n---\n\n")
	empty := note.Hash([]byte(readFile(t, v, "empty.excalidraw.md")))
	before := map[string]string{rel: readFile(t, v, rel), "empty.excalidraw.md": readFile(t, v, "empty.excalidraw.md")}
	calls := 0
	refuse := func(excalidraw.File) (excalidraw.Envelope, error) {
		calls++
		return excalidraw.Envelope{}, errors.New("sent")
	}
	if _, err := v.UpdateDrawing("hermes", rel, hash, refuse, testNow); err == nil || err.Error() != "sent" {
		t.Errorf("apply's error: %v", err)
	}
	bad := env(t)
	bad.Elements = append(bad.Elements, excalidraw.Raw{"id": "nan", "type": "rectangle", "x": math.NaN()})
	unencodable := func(excalidraw.File) (excalidraw.Envelope, error) { return bad, nil }
	if _, err := v.UpdateDrawing("hermes", rel, hash, unencodable, testNow); err == nil {
		t.Error("a scene that does not encode was written")
	}
	if _, err := v.UpdateDrawing("hermes", "empty.excalidraw.md", empty, refuse, testNow); !errors.Is(err, excalidraw.ErrNoDrawing) {
		t.Errorf("no section: %v", err)
	}
	if _, err := v.UpdateDrawing("hermes", "missing.excalidraw.md", "h", refuse, testNow); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
	if calls != 1 {
		t.Errorf("apply called %d times", calls)
	}
	for p, want := range before {
		if got := readFile(t, v, p); got != want {
			t.Errorf("%s changed:\n%s", p, got)
		}
	}
}

func TestUpdateDrawingKeepsFileMode(t *testing.T) {
	v := testVault(t)
	rel, hash, err := v.CreateDrawing("hermes", DrawingInput{Path: "a.excalidraw.md", Env: env(t)}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(v.Root, "a.excalidraw.md")
	if err := os.Chmod(p, 0o640); err != nil {
		t.Fatal(err)
	}
	keep := func(f excalidraw.File) (excalidraw.Envelope, error) { return f.Envelope(), nil }
	if _, err := v.UpdateDrawing("hermes", rel, hash, keep, testNow); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(p)
	if fi.Mode().Perm() != 0o640 {
		t.Fatalf("mode = %v", fi.Mode().Perm())
	}
}

func TestNotMarkdownNamesDrawings(t *testing.T) {
	v := testVault(t)
	_, err := v.Resolve("a.excalidraw")
	if !errors.Is(err, ErrNotMarkdown) || !strings.Contains(err.Error(), ".excalidraw.md") {
		t.Fatalf("%v", err)
	}
}

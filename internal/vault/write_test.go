package vault

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TonyHeadband/obsight-mcp/internal/note"
)

var testNow = time.Date(2026, 12, 8, 10, 30, 0, 0, time.FixedZone("x", 3600))

func testVault(t *testing.T) *Vault {
	t.Helper()
	v, err := New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	v.AgentNames = map[string]bool{"hermes": true, "claude-code": true}
	return v
}

func readFile(t *testing.T, v *Vault, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(v.Root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCreateWritesFrontMatter(t *testing.T) {
	v := testVault(t)
	rel, hash, err := v.Create("hermes", CreateInput{Title: "Idea", Body: "text", Folder: "Inbox"}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if rel != "Inbox/idea.md" {
		t.Fatalf("rel = %q", rel)
	}
	want := "---\nauthor: hermes\ncreated: 2026-12-08T10:30:00+01:00\nupdated: 2026-12-08T10:30:00+01:00\nsource: \"\"\ntags: []\n---\n# Idea\n\ntext\n"
	got := readFile(t, v, rel)
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	if hash != note.Hash([]byte(got)) {
		t.Fatal("hash does not match file")
	}
	n := note.Parse([]byte(got))
	if n.Author() != "hermes" || !n.FrontMatterOK {
		t.Fatal("front matter not parseable")
	}
}

func TestCreateOptionalFields(t *testing.T) {
	v := testVault(t)
	rel, _, err := v.Create("hermes", CreateInput{Path: "a/b.md", Title: "T: x", Source: "chat", Tags: []string{"a", "b"}, Hindsight: note.KindMemory}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	n, _, _ := v.Read(rel)
	if k, ok := n.Kind(); !ok || k != note.KindMemory {
		t.Fatalf("kind = %v %v", k, ok)
	}
	if got := n.Tags(); len(got) != 2 || got[1] != "b" {
		t.Fatalf("tags = %v", got)
	}
	if !strings.Contains(string(n.Body), "# T: x\n") {
		t.Fatalf("body = %q", n.Body)
	}
}

// A note's tags are go-yaml's block list at the indent update_note re-encodes
// with, so a created note is a fixed point of its updates; only a drawing's
// are in flow style, as the Excalidraw plugin writes them.
func TestNoteTagsStayBlockStyle(t *testing.T) {
	v := testVault(t)
	rel, _, err := v.Create("hermes", CreateInput{Path: "n.md", Tags: []string{"a", "b"}}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, v, rel); !strings.Contains(got, "\ntags:\n  - a\n  - b\n") {
		t.Errorf("a note's tags:\n%s", got)
	}
}

func TestCreateSlug(t *testing.T) {
	v := testVault(t)
	rel, _, err := v.Create("a", CreateInput{Title: "  Café: Ünï  -- plan!! ", Folder: "Inbox"}, testNow)
	if err != nil || rel != "Inbox/café-ünï-plan.md" {
		t.Fatalf("rel=%q err=%v", rel, err)
	}
	rel, _, err = v.Create("a", CreateInput{Title: "!!!", Folder: "Inbox"}, testNow)
	if err != nil || rel != "Inbox/note-20261208-103000.md" {
		t.Fatalf("rel=%q err=%v", rel, err)
	}
	rel, _, err = v.Create("a", CreateInput{Title: strings.Repeat("x", 200), Folder: "Inbox"}, testNow)
	if err != nil || len(rel) != len("Inbox/")+80+3 {
		t.Fatalf("rel=%q err=%v", rel, err)
	}
}

func TestCreateRefusesExisting(t *testing.T) {
	v := testVault(t)
	write(t, v, "Inbox/idea.md", "human")
	if _, _, err := v.Create("hermes", CreateInput{Title: "Idea", Folder: "Inbox"}, testNow); !errors.Is(err, ErrExists) {
		t.Fatalf("err = %v", err)
	}
	if readFile(t, v, "Inbox/idea.md") != "human" {
		t.Fatal("existing note changed")
	}
}

func TestCreateRefusesObsidianDir(t *testing.T) {
	v := testVault(t)
	if _, _, err := v.Create("hermes", CreateInput{Path: ".obsidian/x.md", Title: "x"}, testNow); !errors.Is(err, ErrIgnored) {
		t.Fatalf("err = %v", err)
	}
	if _, _, err := v.Create("hermes", CreateInput{Path: "../x.md", Title: "x"}, testNow); !errors.Is(err, ErrOutside) {
		t.Fatalf("err = %v", err)
	}
}

const ownNote = "---\nauthor: hermes\ncreated: x\nupdated: x\ntags: []\n---\nold body\n"

// props builds properties from alternating keys and values.
func props(pairs ...any) note.Properties {
	var out note.Properties
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, note.Property{Key: pairs[i].(string), Value: pairs[i+1]})
	}
	return out
}

func TestUpdateOwnNoteReplace(t *testing.T) {
	v := testVault(t)
	write(t, v, "n.md", ownNote)
	_, h, _ := v.Read("n.md")
	nh, err := v.Update("hermes", "n.md", h, "new body\n", false, nil, testNow)
	if err != nil {
		t.Fatal(err)
	}
	want := "---\nauthor: hermes\ncreated: x\nupdated: 2026-12-08T10:30:00+01:00\ntags: []\n---\nnew body\n"
	got := readFile(t, v, "n.md")
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	if nh != note.Hash([]byte(got)) {
		t.Fatal("returned hash does not match file")
	}
}

func TestUpdateAppend(t *testing.T) {
	v := testVault(t)
	write(t, v, "n.md", ownNote)
	_, h, _ := v.Read("n.md")
	if _, err := v.Update("hermes", "n.md", h, "more", true, nil, testNow); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(ownNote, "updated: x", "updated: 2026-12-08T10:30:00+01:00", 1) + "\nmore"
	if got := readFile(t, v, "n.md"); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}

	crlf := "---\r\nauthor: hermes\r\n---\r\nline\r\n"
	write(t, v, "c.md", crlf)
	_, h, _ = v.Read("c.md")
	if _, err := v.Update("hermes", "c.md", h, "more", true, nil, testNow); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, v, "c.md"); got != strings.Replace(crlf, "author: hermes\r\n", "author: hermes\r\nupdated: 2026-12-08T10:30:00+01:00\r\n", 1)+"\r\nmore" {
		t.Fatalf("got %q", got)
	}
}

func TestUpdateHumanNote(t *testing.T) {
	cases := map[string]string{
		"none":     "plain text\n",
		"noauth":   "---\ntags: []\n---\nbody\n",
		"alice":    "---\nauthor: alice\n---\nbody\n",
		"badyaml":  "---\nauthor: [hermes\n---\nbody\n",
		"unclosed": "---\nauthor: hermes\nbody\n",
		"case":     "---\nauthor: Hermes\n---\nbody\n",
		"retired":  "---\nauthor: retired-agent\n---\nbody\n",
	}
	for name, content := range cases {
		for _, appendOnly := range []bool{false, true} {
			v := testVault(t)
			write(t, v, "h.md", content)
			// A wrong hash must still report ownership first.
			_, err := v.Update("hermes", "h.md", "wrong", "x", appendOnly, nil, testNow)
			if !errors.Is(err, ErrNotOwner) {
				t.Errorf("%s: err = %v", name, err)
			}
			if readFile(t, v, "h.md") != content {
				t.Errorf("%s: file changed", name)
			}
		}
	}
}

func TestAgentNotesAreSharedByAgents(t *testing.T) {
	v := testVault(t)
	write(t, v, "o.md", "---\nauthor: claude-code\ncreated: x\nupdated: x\ntags: []\n---\nbody\n")
	_, h, _ := v.Read("o.md")
	if _, err := v.Update("hermes", "o.md", h, "new\n", false, nil, testNow); err != nil {
		t.Fatalf("update: %v", err)
	}
	n, h, _ := v.Read("o.md")
	if n.Author() != "claude-code" || string(n.Body) != "new\n" {
		t.Fatalf("author %q body %q", n.Author(), n.Body)
	}
	if err := v.Move("hermes", "o.md", "moved.md", h); err != nil {
		t.Fatalf("move: %v", err)
	}
}

func TestCallerMustBeAnAgent(t *testing.T) {
	v := testVault(t)
	write(t, v, "n.md", "---\nauthor: hermes\n---\nbody\n")
	_, h, _ := v.Read("n.md")
	for _, caller := range []string{"alice", ""} {
		if _, err := v.Update(caller, "n.md", h, "x", false, nil, testNow); !errors.Is(err, ErrNotOwner) {
			t.Errorf("update as %q: err = %v", caller, err)
		}
		if err := v.Move(caller, "n.md", "yours.md", h); !errors.Is(err, ErrNotOwner) {
			t.Errorf("move as %q: err = %v", caller, err)
		}
	}
	if readFile(t, v, "n.md") != "---\nauthor: hermes\n---\nbody\n" {
		t.Fatal("file changed")
	}
}

func TestUpdateStaleHash(t *testing.T) {
	v := testVault(t)
	write(t, v, "n.md", ownNote)
	_, h, _ := v.Read("n.md")
	human := ownNote + "human edit\n"
	write(t, v, "n.md", human)
	if _, err := v.Update("hermes", "n.md", h, "x", false, nil, testNow); !errors.Is(err, ErrStale) {
		t.Fatalf("err = %v", err)
	}
	if readFile(t, v, "n.md") != human {
		t.Fatal("human text lost")
	}
}

func TestUpdateMissing(t *testing.T) {
	v := testVault(t)
	if _, err := v.Update("hermes", "nope.md", "h", "x", false, nil, testNow); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestUpdateKeepsFileMode(t *testing.T) {
	v := testVault(t)
	write(t, v, "n.md", ownNote)
	p := filepath.Join(v.Root, "n.md")
	if err := os.Chmod(p, 0o640); err != nil {
		t.Fatal(err)
	}
	_, h, _ := v.Read("n.md")
	if _, err := v.Update("hermes", "n.md", h, "x", false, nil, testNow); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(p)
	if fi.Mode().Perm() != 0o640 {
		t.Fatalf("mode = %v", fi.Mode().Perm())
	}
}

func TestMoveOwnNote(t *testing.T) {
	v := testVault(t)
	write(t, v, "a.md", ownNote)
	_, h, _ := v.Read("a.md")
	if err := v.Move("hermes", "a.md", "new/dir/b.md", h); err != nil {
		t.Fatal(err)
	}
	if readFile(t, v, "new/dir/b.md") != ownNote {
		t.Fatal("content changed")
	}
	if _, err := os.Stat(filepath.Join(v.Root, "a.md")); !os.IsNotExist(err) {
		t.Fatal("source still exists")
	}
}

func TestMoveRefusesExistingTarget(t *testing.T) {
	v := testVault(t)
	write(t, v, "a.md", ownNote)
	write(t, v, "b.md", "human")
	_, h, _ := v.Read("a.md")
	if err := v.Move("hermes", "a.md", "b.md", h); !errors.Is(err, ErrExists) {
		t.Fatalf("err = %v", err)
	}
	if readFile(t, v, "b.md") != "human" || readFile(t, v, "a.md") != ownNote {
		t.Fatal("files changed")
	}
}

func TestMoveHumanNote(t *testing.T) {
	v := testVault(t)
	write(t, v, "a.md", "plain\n")
	_, h, _ := v.Read("a.md")
	if err := v.Move("hermes", "a.md", "b.md", h); !errors.Is(err, ErrNotOwner) {
		t.Fatalf("err = %v", err)
	}
	if readFile(t, v, "a.md") != "plain\n" {
		t.Fatal("changed")
	}
}

func TestMoveRefusals(t *testing.T) {
	v := testVault(t)
	write(t, v, "a.md", ownNote)
	_, h, _ := v.Read("a.md")
	for to, want := range map[string]error{
		".obsidian/b.md": ErrIgnored,
		"../b.md":        ErrOutside,
		"b.txt":          ErrNotMarkdown,
	} {
		if err := v.Move("hermes", "a.md", to, h); !errors.Is(err, want) {
			t.Errorf("to %q: err = %v", to, err)
		}
	}
	if err := v.Move("hermes", "a.md", "b.md", "stale"); !errors.Is(err, ErrStale) {
		t.Errorf("err = %v", err)
	}
	if err := v.Move("hermes", "missing.md", "b.md", h); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v", err)
	}
}

func TestAtomicWrite(t *testing.T) {
	v := testVault(t)
	rel, h, err := v.Create("hermes", CreateInput{Title: "Idea", Folder: "Inbox"}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Update("hermes", rel, h, "x", false, nil, testNow); err != nil {
		t.Fatal(err)
	}
	tmps, _ := filepath.Glob(filepath.Join(v.Root, "Inbox", "*.tmp"))
	if len(tmps) != 0 {
		t.Fatalf("leftover temp files: %v", tmps)
	}
}

func TestConflicts(t *testing.T) {
	v := testVault(t)
	write(t, v, "a.md", "x")
	write(t, v, "sub/a.sync-conflict-20261208-123456-ABCDEFG.md", "y")
	write(t, v, ".obsidian/a.sync-conflict-20261208-123456-ABCDEFG.md", "z")
	write(t, v, "plain.txt", "t")
	got, err := v.Conflicts()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Path != "sub/a.sync-conflict-20261208-123456-ABCDEFG.md" || got[0].NoteFor != "sub/a.md" {
		t.Fatalf("got %+v", got)
	}
}

func TestCreateNoClobberOnRace(t *testing.T) {
	v := testVault(t)
	v.beforeMove = func(abs string) { os.WriteFile(abs, []byte("human"), 0o644) }
	if _, _, err := v.Create("hermes", CreateInput{Title: "Idea", Folder: "Inbox"}, testNow); !errors.Is(err, ErrExists) {
		t.Fatalf("err = %v", err)
	}
	if readFile(t, v, "Inbox/idea.md") != "human" {
		t.Fatal("clobbered")
	}
	if tmps, _ := filepath.Glob(filepath.Join(v.Root, "Inbox", "*.tmp")); len(tmps) != 0 {
		t.Fatalf("leftover: %v", tmps)
	}
}

func TestMoveNoClobberOnRace(t *testing.T) {
	v := testVault(t)
	write(t, v, "a.md", ownNote)
	_, h, _ := v.Read("a.md")
	v.beforeMove = func(abs string) { os.WriteFile(abs, []byte("human"), 0o644) }
	if err := v.Move("hermes", "a.md", "b.md", h); !errors.Is(err, ErrExists) {
		t.Fatalf("err = %v", err)
	}
	if readFile(t, v, "b.md") != "human" || readFile(t, v, "a.md") != ownNote {
		t.Fatal("files changed")
	}
}

func TestTimestampsDropFractionalSeconds(t *testing.T) {
	v := testVault(t)
	frac := testNow.Add(414868885 * time.Nanosecond)
	rel, h, err := v.Create("hermes", CreateInput{Title: "Idea", Folder: "Inbox"}, frac)
	if err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, v, rel); !strings.Contains(got, "\ncreated: 2026-12-08T10:30:00+01:00\nupdated: 2026-12-08T10:30:00+01:00\n") {
		t.Fatalf("got %q", got)
	}
	if _, err := v.Update("hermes", rel, h, "x", false, nil, frac.Add(5*time.Second)); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, v, rel); !strings.Contains(got, "\nupdated: 2026-12-08T10:30:05+01:00\n") {
		t.Fatalf("got %q", got)
	}
}

func TestSymlinkedNoteIsRefused(t *testing.T) {
	v := testVault(t)
	write(t, v, "agent.md", ownNote)
	if err := os.Symlink("agent.md", filepath.Join(v.Root, "alias.md")); err != nil {
		t.Fatal(err)
	}
	_, h, _ := v.Read("alias.md")
	if _, err := v.Update("hermes", "alias.md", h, "x", false, nil, testNow); !errors.Is(err, ErrNotOwner) {
		t.Fatalf("update err = %v", err)
	}
	if err := v.Move("hermes", "alias.md", "moved.md", h); !errors.Is(err, ErrNotOwner) {
		t.Fatalf("move err = %v", err)
	}
	if fi, err := os.Lstat(filepath.Join(v.Root, "alias.md")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symlink was replaced")
	}
	if readFile(t, v, "agent.md") != ownNote {
		t.Fatal("target changed")
	}
	if _, err := os.Lstat(filepath.Join(v.Root, "moved.md")); err == nil {
		t.Fatal("link was moved")
	}
}

func TestUpdateNoteWhoseClosingFenceEndsFile(t *testing.T) {
	v := testVault(t)
	write(t, v, "n.md", "---\nauthor: hermes\n---")
	_, h, _ := v.Read("n.md")
	if _, err := v.Update("hermes", "n.md", h, "hello", false, nil, testNow); err != nil {
		t.Fatal(err)
	}
	n, _, err := v.Read("n.md")
	if err != nil || n.Author() != "hermes" || string(n.Body) != "hello" {
		t.Fatalf("author %q body %q err %v\n%q", n.Author(), n.Body, err, readFile(t, v, "n.md"))
	}
}

func TestCreateInFolder(t *testing.T) {
	v := testVault(t)
	rel, _, err := v.Create("hermes", CreateInput{Title: "Garden Plan", Body: "x", Folder: "Projects/Garden"}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if rel != "Projects/Garden/garden-plan.md" {
		t.Fatalf("rel = %q", rel)
	}
}

func TestCreateFolderOutsideVaultRefused(t *testing.T) {
	v := testVault(t)
	for _, f := range []string{"../escape", ".obsidian", "a/../../b", "/abs", "Inbox/.trash"} {
		if _, _, err := v.Create("hermes", CreateInput{Title: "T", Body: "x", Folder: f}, testNow); !errors.Is(err, ErrOutside) && !errors.Is(err, ErrIgnored) {
			t.Errorf("folder %q: err = %v, want ErrOutside or ErrIgnored", f, err)
		}
	}
}

func TestCreateNeedsFolderOrPath(t *testing.T) {
	v := testVault(t)
	if _, _, err := v.Create("hermes", CreateInput{Title: "Idea"}, testNow); !errors.Is(err, ErrNoTarget) {
		t.Fatalf("err = %v", err)
	}
	if _, _, err := v.Create("hermes", CreateInput{Title: "Idea", Folder: "   "}, testNow); !errors.Is(err, ErrNoTarget) {
		t.Fatalf("whitespace folder: err = %v", err)
	}
}

func TestCreateWithProperties(t *testing.T) {
	v := testVault(t)
	rel, _, err := v.Create("hermes", CreateInput{Path: "n.md", Body: "b", Tags: []string{"t"}, Properties: props("type", "service", "exposure", "public-edge", "urls", []any{"a", "b"}, "port", float64(8080), "tls", true)}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	want := "---\nauthor: hermes\ncreated: 2026-12-08T10:30:00+01:00\nupdated: 2026-12-08T10:30:00+01:00\nsource: \"\"\ntags:\n  - t\ntype: service\nexposure: public-edge\nurls:\n  - a\n  - b\nport: 8080\ntls: true\n---\nb\n"
	if got := readFile(t, v, rel); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

// A note is a fixed point of its updates: sending the properties a note
// already has writes the bytes an update that sent none would.
func TestCreateThenUpdateIsByteStable(t *testing.T) {
	v := testVault(t)
	props := props("type", "service", "urls", []any{"a", "b"}, "version", "1.2", "text", "a\nb", "big", float64(1048576), "since", "2026-01-02")
	rel, _, err := v.Create("hermes", CreateInput{Path: "n.md", Body: "b", Tags: []string{"t"}, Properties: props}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	rel2, _, err := v.Create("hermes", CreateInput{Path: "m.md", Body: "b", Tags: []string{"t"}, Properties: props}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	_, h, _ := v.Read(rel)
	_, h2, _ := v.Read(rel2)
	with, err := v.Update("hermes", rel, h, "b", false, props, testNow.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	without, err := v.Update("hermes", rel2, h2, "b", false, nil, testNow.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if with != without || readFile(t, v, rel) != readFile(t, v, rel2) {
		t.Fatalf("with properties:\n%s\nwithout:\n%s", readFile(t, v, rel), readFile(t, v, rel2))
	}
}

func TestUpdateProperties(t *testing.T) {
	start := "---\nauthor: hermes\ntags: []\ntype: old\nkeep: 1\n---\nbody\n"
	// Omitted: untouched.
	v := testVault(t)
	write(t, v, "n.md", start)
	_, h, _ := v.Read("n.md")
	if _, err := v.Update("hermes", "n.md", h, "new\n", false, nil, testNow); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, v, "n.md"); !strings.Contains(got, "type: old\nkeep: 1\n") {
		t.Fatalf("omitted properties changed:\n%s", got)
	}
	// Replace: unnamed keys go.
	write(t, v, "n.md", start)
	_, h, _ = v.Read("n.md")
	if _, err := v.Update("hermes", "n.md", h, "new\n", false, props("type", "service"), testNow); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, v, "n.md"); !strings.Contains(got, "type: service\n") || strings.Contains(got, "keep") {
		t.Fatalf("replace:\n%s", got)
	}
	// Append: merged, the rest kept. A note without `updated` gains it where
	// Set puts a new key, and a merged new key follows it.
	write(t, v, "n.md", start)
	_, h, _ = v.Read("n.md")
	if _, err := v.Update("hermes", "n.md", h, "more", true, props("type", "service", "tls", true), testNow); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, v, "n.md"); !strings.Contains(got, "type: service\nkeep: 1\nupdated: 2026-12-08T10:30:00+01:00\ntls: true\n---\nbody\n\nmore") {
		t.Fatalf("merge:\n%s", got)
	}
	// Empty: cleared.
	write(t, v, "n.md", start)
	_, h, _ = v.Read("n.md")
	if _, err := v.Update("hermes", "n.md", h, "new\n", false, note.Properties{}, testNow); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, v, "n.md"); strings.Contains(got, "type") || strings.Contains(got, "keep") {
		t.Fatalf("clear:\n%s", got)
	}
}

// A list Obsidian or a person wrote in flow style is written as a block list
// once, and from then on the bytes are stable.
func TestUpdateRewritesAFlowListOnce(t *testing.T) {
	v := testVault(t)
	write(t, v, "n.md", "---\nauthor: hermes\nurls: [a, b]\n---\nb\n")
	_, h, _ := v.Read("n.md")
	if _, err := v.Update("hermes", "n.md", h, "b", false, props("urls", []string{"a", "b"}), testNow); err != nil {
		t.Fatal(err)
	}
	first := readFile(t, v, "n.md")
	if !strings.Contains(first, "urls:\n  - a\n  - b\n") {
		t.Fatalf("first:\n%s", first)
	}
	_, h, _ = v.Read("n.md")
	if _, err := v.Update("hermes", "n.md", h, "b", false, props("urls", []string{"a", "b"}), testNow.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if second := readFile(t, v, "n.md"); second != strings.Replace(first, "10:30:00", "10:30:01", 1) {
		t.Fatalf("second:\n%s", second)
	}
}

func TestPropertyRefusalsWriteNothing(t *testing.T) {
	v := testVault(t)
	var pe *note.PropertyError
	for _, props := range []note.Properties{
		{{Key: "tags", Value: "x"}}, {{Key: "o", Value: map[string]any{}}}, {{Key: "", Value: "x"}},
	} {
		if _, _, err := v.Create("hermes", CreateInput{Path: "Inbox/n.md", Title: "T", Properties: props}, testNow); !errors.As(err, &pe) {
			t.Errorf("create %v: err = %v", props, err)
		}
		if _, err := os.Stat(filepath.Join(v.Root, "Inbox", "n.md")); !os.IsNotExist(err) {
			t.Errorf("create %v wrote a file", props)
		}
		if entries, _ := os.ReadDir(v.Root); len(entries) != 0 {
			t.Errorf("create %v made a folder", props)
		}
	}
	write(t, v, "n.md", ownNote)
	_, h, _ := v.Read("n.md")
	if _, err := v.Update("hermes", "n.md", h, "x", false, props("author", "me"), testNow); !errors.As(err, &pe) || pe.Key != "author" {
		t.Errorf("update: err = %v", err)
	}
	if readFile(t, v, "n.md") != ownNote {
		t.Fatal("update wrote")
	}
}

func TestPropertiesOnHumanNoteRefused(t *testing.T) {
	v := testVault(t)
	write(t, v, "n.md", "---\nauthor: alice\ntype: old\n---\nb\n")
	_, h, _ := v.Read("n.md")
	if _, err := v.Update("hermes", "n.md", h, "x", false, props("tags", "x"), testNow); !errors.Is(err, ErrNotOwner) {
		t.Fatalf("err = %v", err)
	}
	if readFile(t, v, "n.md") != "---\nauthor: alice\ntype: old\n---\nb\n" {
		t.Fatal("changed")
	}
}

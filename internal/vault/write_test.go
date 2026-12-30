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

// A note's tags are go-yaml's block list; only a drawing's are in flow style,
// as the Excalidraw plugin writes them.
func TestNoteTagsStayBlockStyle(t *testing.T) {
	v := testVault(t)
	rel, _, err := v.Create("hermes", CreateInput{Path: "n.md", Tags: []string{"a", "b"}}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, v, rel); !strings.Contains(got, "\ntags:\n    - a\n    - b\n") {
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

func TestUpdateOwnNoteReplace(t *testing.T) {
	v := testVault(t)
	write(t, v, "n.md", ownNote)
	_, h, _ := v.Read("n.md")
	nh, err := v.Update("hermes", "n.md", h, "new body\n", false, testNow)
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
	if _, err := v.Update("hermes", "n.md", h, "more", true, testNow); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(ownNote, "updated: x", "updated: 2026-12-08T10:30:00+01:00", 1) + "\nmore"
	if got := readFile(t, v, "n.md"); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}

	crlf := "---\r\nauthor: hermes\r\n---\r\nline\r\n"
	write(t, v, "c.md", crlf)
	_, h, _ = v.Read("c.md")
	if _, err := v.Update("hermes", "c.md", h, "more", true, testNow); err != nil {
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
			_, err := v.Update("hermes", "h.md", "wrong", "x", appendOnly, testNow)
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
	if _, err := v.Update("hermes", "o.md", h, "new\n", false, testNow); err != nil {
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
		if _, err := v.Update(caller, "n.md", h, "x", false, testNow); !errors.Is(err, ErrNotOwner) {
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
	if _, err := v.Update("hermes", "n.md", h, "x", false, testNow); !errors.Is(err, ErrStale) {
		t.Fatalf("err = %v", err)
	}
	if readFile(t, v, "n.md") != human {
		t.Fatal("human text lost")
	}
}

func TestUpdateMissing(t *testing.T) {
	v := testVault(t)
	if _, err := v.Update("hermes", "nope.md", "h", "x", false, testNow); !errors.Is(err, ErrNotFound) {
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
	if _, err := v.Update("hermes", "n.md", h, "x", false, testNow); err != nil {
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
	if _, err := v.Update("hermes", rel, h, "x", false, testNow); err != nil {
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
	if _, err := v.Update("hermes", rel, h, "x", false, frac.Add(5*time.Second)); err != nil {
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
	if _, err := v.Update("hermes", "alias.md", h, "x", false, testNow); !errors.Is(err, ErrNotOwner) {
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
	if _, err := v.Update("hermes", "n.md", h, "hello", false, testNow); err != nil {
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

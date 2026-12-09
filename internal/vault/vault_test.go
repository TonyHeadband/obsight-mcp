package vault

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func newVault(t *testing.T) *Vault {
	t.Helper()
	v, err := New(t.TempDir(), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func write(t *testing.T, v *Vault, rel, content string) {
	t.Helper()
	p := filepath.Join(v.Root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestNewRequiresExistingRoot(t *testing.T) {
	if _, err := New(filepath.Join(t.TempDir(), "missing"), nil, ""); err == nil {
		t.Fatal("expected error for missing root")
	}
}

func TestResolveRejects(t *testing.T) {
	v := newVault(t)
	cases := []struct {
		rel  string
		want error
	}{
		{"../x.md", ErrOutside},
		{"/etc/passwd.md", ErrOutside},
		{"a/../../x.md", ErrOutside},
		{".obsidian/app.md", ErrIgnored},
		{".obsidian/app.json", ErrIgnored},
		{"x.sync-conflict-20261208-123456-ABC.md", ErrIgnored},
		{".stversions/a.md", ErrIgnored},
		{"deep/.trash/a.md", ErrIgnored},
		{".syncthing.a.md.tmp", ErrIgnored},
		{"~syncthing~a.md.tmp", ErrIgnored},
		{".obsight-abc.tmp", ErrIgnored},
		{"a.txt", ErrNotMarkdown},
	}
	for _, c := range cases {
		if _, err := v.Resolve(c.rel); !errors.Is(err, c.want) {
			t.Errorf("Resolve(%q) = %v, want %v", c.rel, err, c.want)
		}
	}
	abs, err := v.Resolve("Inbox/../notes/a.md")
	if err != nil || abs != filepath.Join(v.Root, "notes", "a.md") {
		t.Errorf("Resolve clean path = %q, %v", abs, err)
	}
}

func TestExtraIgnore(t *testing.T) {
	v, err := New(t.TempDir(), []string{"private/", "*.secret.md"}, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"private/a.md", "x/private/a.md", "k.secret.md"} {
		if _, err := v.Resolve(rel); !errors.Is(err, ErrIgnored) {
			t.Errorf("Resolve(%q) = %v, want ErrIgnored", rel, err)
		}
	}
}

func TestResolveSymlinkOutside(t *testing.T) {
	v := newVault(t)
	outside := filepath.Join(t.TempDir(), "secret.md")
	if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(v.Root, "link.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Resolve("link.md"); !errors.Is(err, ErrOutside) {
		t.Errorf("file symlink: got %v, want ErrOutside", err)
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(v.Root, "dir")); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Resolve("dir/new.md"); !errors.Is(err, ErrOutside) {
		t.Errorf("dir symlink, new file: got %v, want ErrOutside", err)
	}
}

func TestListAndTitles(t *testing.T) {
	v := newVault(t)
	write(t, v, "a.md", "---\nauthor: claude\n---\n\n# Heading A\nbody\n")
	write(t, v, "sub/plain note.md", "no heading here\n")
	write(t, v, ".obsidian/hidden.md", "# Hidden\n")
	entries, err := v.List("")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries: %+v", len(entries), entries)
	}
	if e := entries[0]; e.Path != "a.md" || e.Title != "Heading A" || e.Author != "claude" || e.Updated.IsZero() {
		t.Errorf("entry 0 = %+v", e)
	}
	if e := entries[1]; e.Path != "sub/plain note.md" || e.Title != "plain note" || e.Author != "" {
		t.Errorf("entry 1 = %+v", e)
	}
	sub, err := v.List("sub")
	if err != nil || len(sub) != 1 {
		t.Errorf("List(sub) = %+v, %v", sub, err)
	}
	if _, err := v.List(".obsidian"); !errors.Is(err, ErrIgnored) {
		t.Errorf("List(.obsidian) = %v, want ErrIgnored", err)
	}
}

func TestWalkSkipsTempFiles(t *testing.T) {
	v := newVault(t)
	write(t, v, "a.md", "x")
	write(t, v, "d/b.md", "x")
	write(t, v, ".syncthing.a.md.tmp", "x")
	write(t, v, "~syncthing~a.md.tmp", "x")
	write(t, v, ".obsight-abc.tmp", "x")
	write(t, v, "d/.obsight-def.tmp", "x")
	write(t, v, "c.sync-conflict-20261208-123456-ABC.md", "x")
	write(t, v, ".stversions/old.md", "x")
	write(t, v, "notes.txt", "x")
	var got []string
	if err := v.Walk(func(rel string) error { got = append(got, rel); return nil }); err != nil {
		t.Fatal(err)
	}
	sort.Strings(got)
	if len(got) != 2 || got[0] != "a.md" || got[1] != "d/b.md" {
		t.Errorf("Walk visited %v", got)
	}
}

func TestWalkSkipsOutsideSymlink(t *testing.T) {
	v := newVault(t)
	outside := filepath.Join(t.TempDir(), "o.md")
	os.WriteFile(outside, []byte("x"), 0o644)
	os.Symlink(outside, filepath.Join(v.Root, "link.md"))
	write(t, v, "a.md", "x")
	var got []string
	v.Walk(func(rel string) error { got = append(got, rel); return nil })
	if len(got) != 1 || got[0] != "a.md" {
		t.Errorf("Walk visited %v", got)
	}
}

func TestRead(t *testing.T) {
	v := newVault(t)
	write(t, v, "a.md", "---\nauthor: claude\n---\nhi\n")
	n, hash, err := v.Read("a.md")
	if err != nil || n.Author() != "claude" || len(hash) != 64 {
		t.Fatalf("Read = %v, %q, %v", n.Author(), hash, err)
	}
	if _, _, err := v.Read("missing.md"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
	if _, _, err := v.Read(".obsidian/x.md"); !errors.Is(err, ErrIgnored) {
		t.Errorf("ignored: %v", err)
	}
}

func TestListSkipsFileVanishingMidList(t *testing.T) {
	v := newVault(t)
	write(t, v, "a.md", "# A\n")
	write(t, v, "b.md", "# B\n")
	write(t, v, "c.md", "# C\n")
	v.beforeRead = func(rel string) {
		if rel == "a.md" {
			os.Remove(filepath.Join(v.Root, "b.md"))
		}
	}
	entries, err := v.List("")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(entries) != 2 || entries[0].Path != "a.md" || entries[1].Path != "c.md" {
		t.Errorf("entries = %+v", entries)
	}
}

func TestWalkSkipsDirVanishingMidWalk(t *testing.T) {
	v := newVault(t)
	write(t, v, "a.md", "x")
	write(t, v, "d/b.md", "x")
	write(t, v, "z.md", "x")
	var got []string
	err := v.Walk(func(rel string) error {
		got = append(got, rel)
		if rel == "a.md" {
			os.RemoveAll(filepath.Join(v.Root, "d"))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Walk: %v", err)
	}
	if len(got) != 2 || got[0] != "a.md" || got[1] != "z.md" {
		t.Errorf("visited %v", got)
	}
}

func TestIgnorePatternWithInnerSlashIsPathPrefix(t *testing.T) {
	v, err := New(t.TempDir(), []string{"Private/Journal/"}, "")
	if err != nil {
		t.Fatal(err)
	}
	write(t, v, "Private/Journal/x.md", "# X\n")
	write(t, v, "Private/Journal/deep/y.md", "# Y\n")
	write(t, v, "Private/ok.md", "# Ok\n")
	write(t, v, "Other/Private/Journal/z.md", "# Z\n")
	for _, rel := range []string{"Private/Journal/x.md", "Private/Journal/deep/y.md"} {
		if _, err := v.Resolve(rel); !errors.Is(err, ErrIgnored) {
			t.Errorf("Resolve(%q) = %v, want ErrIgnored", rel, err)
		}
	}
	var walked []string
	if err := v.Walk(func(rel string) error { walked = append(walked, rel); return nil }); err != nil {
		t.Fatal(err)
	}
	if strings.Join(walked, ",") != "Other/Private/Journal/z.md,Private/ok.md" {
		t.Errorf("walked %v", walked)
	}
	entries, err := v.List("")
	if err != nil || len(entries) != 2 {
		t.Errorf("List = %+v, %v", entries, err)
	}
	if _, err := v.List("Private/Journal"); !errors.Is(err, ErrIgnored) {
		t.Errorf("List(Private/Journal) = %v, want ErrIgnored", err)
	}
}

func TestListMissingFolder(t *testing.T) {
	v := newVault(t)
	if _, err := v.List("Nope"); !errors.Is(err, ErrNoFolder) {
		t.Fatalf("err = %v, want ErrNoFolder", err)
	}
}

func TestListSkipsUnreadableAndDirectorySymlinkEntries(t *testing.T) {
	v := newVault(t)
	write(t, v, "ok.md", "# Ok\n")
	write(t, v, "locked.md", "# Locked\n")
	if err := os.Chmod(filepath.Join(v.Root, "locked.md"), 0); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(v.Root, "adir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("adir", filepath.Join(v.Root, "link.md")); err != nil {
		t.Fatal(err)
	}
	entries, err := v.List("")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(entries) != 1 || entries[0].Path != "ok.md" {
		t.Errorf("entries = %+v", entries)
	}
}

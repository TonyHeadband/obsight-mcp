package search

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/TonyHeadband/obsight-mcp/internal/hindsight"
	"github.com/TonyHeadband/obsight-mcp/internal/note"
	"github.com/TonyHeadband/obsight-mcp/internal/vault"
)

type fake struct {
	hindsight.Backend
	know, mem       []hindsight.Hit
	knowErr, memErr error
	gotTags         []string
	gotBanks        map[string]int
}

func (f *fake) SearchKnowledge(_ context.Context, bank, _ string, tags []string, max int) ([]hindsight.Hit, error) {
	f.gotTags = tags
	if max != 2048 {
		return nil, errors.New("unexpected maxTokens")
	}
	return f.know, f.knowErr
}

func (f *fake) Recall(_ context.Context, bank, _ string, tags []string, max int) ([]hindsight.Hit, error) {
	if max != 2048 {
		return nil, errors.New("unexpected maxTokens")
	}
	return f.mem, f.memErr
}

func newVault(t *testing.T, files map[string]string) *vault.Vault {
	t.Helper()
	dir := t.TempDir()
	for rel, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	v, err := vault.New(dir, nil, "Inbox")
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestBothBanksLabelled(t *testing.T) {
	f := &fake{
		know: []hindsight.Hit{{Kind: "knowledge", Path: "a.md", Text: "k1"}, {Kind: "knowledge", Path: "b.md", Text: "k2"}},
		mem: []hindsight.Hit{
			{Kind: "memory", Path: "m.md", Text: "fact"},
			{Kind: "memory", Path: "m.md", Text: "fact"},
			{Kind: "memory", Path: "n.md", Text: "other"},
		},
	}
	s := New(newVault(t, nil), f, "k", "m", nil)
	got, err := s.Search(context.Background(), Query{Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	want := []hindsight.Hit{f.know[0], f.know[1], f.mem[0], f.mem[2]}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}

	got, err = s.Search(context.Background(), Query{Text: "x", Limit: 1})
	if err != nil || len(got) != 2 || got[0].Kind != "knowledge" || got[1].Kind != "memory" {
		t.Fatalf("limit is per kind: %+v %v", got, err)
	}
}

func TestOneBankFailing(t *testing.T) {
	f := &fake{know: []hindsight.Hit{{Kind: "knowledge", Path: "a.md"}}, memErr: errors.New("down")}
	s := New(newVault(t, nil), f, "k", "m", nil)
	got, err := s.Search(context.Background(), Query{Text: "x"})
	if err != nil || len(got) != 1 {
		t.Fatalf("got %+v, %v", got, err)
	}
	f.memErr = errors.New("down")
	if _, err := s.Search(context.Background(), Query{Text: "x", In: "memory"}); err == nil {
		t.Fatal("memory-only search with failing backend must error")
	}
}

func TestAuthorBecomesTag(t *testing.T) {
	f := &fake{}
	s := New(newVault(t, nil), f, "k", "m", nil)
	if _, err := s.Search(context.Background(), Query{Text: "x", In: "knowledge", Tags: []string{"t"}, Author: "claude"}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"t", "author:claude"}; !reflect.DeepEqual(f.gotTags, want) {
		t.Fatalf("tags %v, want %v", f.gotTags, want)
	}
}

func TestTextFallbackNoBackend(t *testing.T) {
	v := newVault(t, map[string]string{
		"one.md":        "# One\nthe quick brown fox\nquick quick\n",
		"two.md":        "---\nauthor: claude\n---\nquick fox here\n",
		"three.md":      "only quick\n",
		"Inbox/fox.md":  "quick\n",
		"secret.md":     "---\nhindsight: none\n---\nquick fox\n",
		"folder/mem.md": "quick fox memory\n",
	})
	s := New(v, nil, "k", "m", map[string]note.Kind{"folder": note.KindMemory})
	got, err := s.Search(context.Background(), Query{Text: "QUICK fox"})
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, h := range got {
		if h.Kind != "text" {
			t.Fatalf("kind %q", h.Kind)
		}
		paths = append(paths, h.Path)
	}
	want := []string{"one.md", "Inbox/fox.md", "folder/mem.md", "two.md"}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("paths %v, want %v (secret.md is kind none, three.md lacks a word)", paths, want)
	}
	if got[0].Text != "the quick brown fox" {
		t.Fatalf("snippet %q", got[0].Text)
	}

	got, err = s.Search(context.Background(), Query{Text: "quick fox", Author: "claude"})
	if err != nil || len(got) != 1 || got[0].Path != "two.md" || !reflect.DeepEqual(got[0].Tags, []string{"author:claude", "folder:/"}) {
		t.Fatalf("author filter: %+v %v", got, err)
	}
	got, _ = s.Search(context.Background(), Query{Text: "quick", Limit: 2})
	if len(got) != 2 {
		t.Fatalf("limit: %d", len(got))
	}
}

func TestFallbackOnBackendError(t *testing.T) {
	v := newVault(t, map[string]string{"a.md": "needle here\n"})
	f := &fake{knowErr: errors.New("down")}
	s := New(v, f, "k", "m", nil)
	got, err := s.Search(context.Background(), Query{Text: "needle", In: "knowledge"})
	if err != nil || len(got) != 1 || got[0].Kind != "text" {
		t.Fatalf("got %+v, %v", got, err)
	}
	f.mem = []hindsight.Hit{{Kind: "memory", Path: "m.md", Text: "needle"}}
	got, err = s.Search(context.Background(), Query{Text: "needle"})
	if err != nil || len(got) != 2 || got[0].Kind != "text" || got[1].Kind != "memory" {
		t.Fatalf("both: %+v, %v", got, err)
	}
}

func TestMemoryWithoutBackendErrors(t *testing.T) {
	s := New(newVault(t, nil), nil, "k", "m", nil)
	_, err := s.Search(context.Background(), Query{Text: "x", In: "memory"})
	if err == nil || err.Error() != "memory search needs Hindsight" {
		t.Fatalf("err %v", err)
	}
	if _, err := s.Search(context.Background(), Query{Text: " "}); err == nil || err.Error() != "query is empty" {
		t.Fatalf("err %v", err)
	}
}

func TestTextSearchSkipsIgnored(t *testing.T) {
	v := newVault(t, map[string]string{
		".obsidian/x.md":          "needle\n",
		".trash/y.md":             "needle\n",
		"z.md.sync-conflict-1.md": "needle\n",
		"ok.md":                   "needle\n",
	})
	s := New(v, nil, "k", "m", nil)
	got, err := s.Search(context.Background(), Query{Text: "needle"})
	if err != nil || len(got) != 1 || got[0].Path != "ok.md" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestSnippetLongLineWithLowercaseGrowth(t *testing.T) {
	for name, filler := range map[string]string{
		"A-with-stroke": strings.Repeat("Ⱥ", 400),
		"latin1":        strings.Repeat("\xe9", 400),
	} {
		t.Run(name, func(t *testing.T) {
			v := newVault(t, map[string]string{"n.md": filler + " needle\n"})
			got, err := New(v, nil, "k", "m", nil).Search(context.Background(), Query{Text: "needle"})
			if err != nil || len(got) != 1 {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}

func TestTextSearchHonoursFolderTag(t *testing.T) {
	v := newVault(t, map[string]string{
		"Inbox/a.md": "---\nauthor: hermes\ntags: [x]\n---\nneedle\n",
		"Notes/b.md": "needle\n",
	})
	s := New(v, nil, "k", "m", nil)
	got, err := s.Search(context.Background(), Query{Text: "needle", Tags: []string{"folder:Inbox"}})
	if err != nil || len(got) != 1 || got[0].Path != "Inbox/a.md" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if want := []string{"author:hermes", "folder:Inbox", "x"}; !reflect.DeepEqual(got[0].Tags, want) {
		t.Errorf("tags = %v, want %v", got[0].Tags, want)
	}
}

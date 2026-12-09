package indexer

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/TonyHeadband/obsight-mcp/internal/note"
)

func TestStateRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "state.json")
	s, err := LoadState(p)
	if err != nil || len(s.Docs) != 0 {
		t.Fatalf("missing file: %v %v", s, err)
	}
	s.Docs["a.md"] = Entry{Hash: "h", Kind: note.KindMemory}
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	got, err := LoadState(p)
	if err != nil || got.Docs["a.md"] != (Entry{"h", note.KindMemory}) {
		t.Fatalf("got %v %v", got, err)
	}
	entries, _ := os.ReadDir(filepath.Dir(p))
	if len(entries) != 1 {
		t.Errorf("temp file left behind: %v", entries)
	}
}

func TestLoadStateCorrupt(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	os.WriteFile(p, []byte("{nope"), 0o600)
	if _, err := LoadState(p); err == nil {
		t.Fatal("want error for corrupt state")
	}
}

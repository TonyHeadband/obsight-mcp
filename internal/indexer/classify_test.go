package indexer

import (
	"testing"

	"github.com/TonyHeadband/obsight-mcp/internal/note"
)

func TestClassify(t *testing.T) {
	defaults := map[string]note.Kind{
		"Private":    note.KindNone,
		"Memory":     note.KindMemory,
		"Memory/Sub": note.KindNone,
	}
	cases := []struct {
		name, rel, src string
		want           note.Kind
	}{
		{"explicit beats folder", "Private/x.md", "---\nhindsight: memory\n---\nhi", note.KindMemory},
		{"folder default", "Private/x.md", "hi", note.KindNone},
		{"nested folder inherits", "Memory/Deep/Er/x.md", "hi", note.KindMemory},
		{"longest prefix wins", "Memory/Sub/x.md", "hi", note.KindNone},
		{"explicit under longest prefix", "Memory/Sub/x.md", "---\nhindsight: memory\n---\n", note.KindMemory},
		{"invalid explicit falls to folder", "Memory/x.md", "---\nhindsight: bogus\n---\n", note.KindMemory},
		{"prefix is by segment", "MemoryX/x.md", "hi", note.KindKnowledge},
		{"elsewhere", "Notes/x.md", "hi", note.KindKnowledge},
		{"root", "x.md", "hi", note.KindKnowledge},
	}
	for _, c := range cases {
		if got := Classify(c.rel, note.Parse([]byte(c.src)), defaults); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

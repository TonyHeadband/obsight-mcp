package note

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseNoFrontMatter(t *testing.T) {
	n := Parse([]byte("hello\n"))
	if n.HasFrontMatter {
		t.Fatal("HasFrontMatter = true")
	}
	if n.Author() != "" {
		t.Fatalf("Author = %q", n.Author())
	}
	if k, ok := n.Kind(); k != KindKnowledge || ok {
		t.Fatalf("Kind = %v, %v", k, ok)
	}
}

func TestParseAuthorKindTags(t *testing.T) {
	n := Parse([]byte("---\nauthor: hermes\nhindsight: memory\ntags: [a, b]\n---\nbody\n"))
	if !n.HasFrontMatter || !n.FrontMatterOK {
		t.Fatal("front matter not recognised")
	}
	if n.Author() != "hermes" {
		t.Fatalf("Author = %q", n.Author())
	}
	if k, ok := n.Kind(); k != KindMemory || !ok {
		t.Fatalf("Kind = %v, %v", k, ok)
	}
	if got := n.Tags(); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("Tags = %v", got)
	}
	if string(n.Body) != "body\n" {
		t.Fatalf("Body = %q", n.Body)
	}
}

func TestParseBadYAML(t *testing.T) {
	n := Parse([]byte("---\nauthor: [oops\n---\nbody"))
	if !n.HasFrontMatter || n.FrontMatterOK {
		t.Fatalf("HasFrontMatter=%v FrontMatterOK=%v", n.HasFrontMatter, n.FrontMatterOK)
	}
	if n.Author() != "" {
		t.Fatalf("Author = %q", n.Author())
	}
}

func TestParseUnclosed(t *testing.T) {
	n := Parse([]byte("---\nauthor: x\nbody"))
	if n.HasFrontMatter || n.Author() != "" {
		t.Fatalf("HasFrontMatter=%v Author=%q", n.HasFrontMatter, n.Author())
	}
}

func TestInvalidKindFallsBack(t *testing.T) {
	n := Parse([]byte("---\nhindsight: bogus\n---\n"))
	if k, ok := n.Kind(); k != KindKnowledge || ok {
		t.Fatalf("Kind = %v, %v", k, ok)
	}
}

func TestRoundTripByteIdentical(t *testing.T) {
	cases := map[string]string{
		"crlf":           "---\r\nauthor: a\r\n---\r\nbody\r\nmore\r\n",
		"bom":            "\xef\xbb\xbf---\nauthor: a\n---\nbody\n",
		"no trailing nl": "---\nauthor: a\n---\nbody",
		"fm only":        "---\nauthor: a\n---\n",
		"fm only no nl":  "---\nauthor: a\n---",
		"comment":        "---\n# a comment\nauthor:   a   # trailing\n---\nbody\n",
		"no fm":          "plain\r\ntext",
		"bad yaml":       "---\nauthor: [oops\n---\nbody",
		"unclosed":       "---\nauthor: x\nbody",
		"empty":          "",
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			if got := string(Parse([]byte(in)).Render()); got != in {
				t.Fatalf("got %q, want %q", got, in)
			}
		})
	}
}

func TestSetKeepsOrder(t *testing.T) {
	n := Parse([]byte("---\ntitle: T\nauthor: a\ncustom: 1\n---\nbody\n"))
	n.Set("updated", "2026-01-02")
	out := string(n.Render())
	want := "---\ntitle: T\nauthor: a\ncustom: 1\nupdated: \"2026-01-02\"\n---\nbody\n"
	if out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
}

func TestSetReplacesInPlace(t *testing.T) {
	n := Parse([]byte("---\nupdated: old\nauthor: a\n---\nbody\n"))
	n.Set("updated", "new")
	out := string(n.Render())
	if !strings.HasPrefix(out, "---\nupdated: new\nauthor: a\n---\nbody\n") {
		t.Fatalf("got %q", out)
	}
}

func TestSetKeepsCRLFBomAndBody(t *testing.T) {
	in := "\xef\xbb\xbf---\r\nauthor: a\r\n---\r\nbody\r\nno newline"
	n := Parse([]byte(in))
	n.Set("updated", "x")
	want := "\xef\xbb\xbf---\r\nauthor: a\r\nupdated: x\r\n---\r\nbody\r\nno newline"
	if got := string(n.Render()); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSetOnFrontMatterOnlyNoTrailingNewline(t *testing.T) {
	n := Parse([]byte("---\nauthor: a\n---"))
	n.Set("updated", "x")
	if got, want := string(n.Render()), "---\nauthor: a\nupdated: x\n---"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSetIgnoredWithoutValidFrontMatter(t *testing.T) {
	for _, in := range []string{"plain\n", "---\nauthor: [oops\n---\nbody"} {
		n := Parse([]byte(in))
		n.Set("author", "x")
		if got := string(n.Render()); got != in {
			t.Fatalf("got %q, want %q", got, in)
		}
	}
}

func TestHash(t *testing.T) {
	if got := Hash([]byte("a")); got != "ca978112ca1bbdcafac231b39a23dc4da786eff8147c4e72b9807785afee48bb" {
		t.Fatalf("Hash = %s", got)
	}
}

func TestAuthorNullIsHuman(t *testing.T) {
	for _, in := range []string{"author: ~", "author: null", "author:", "author: \"\""} {
		n := Parse([]byte("---\n" + in + "\n---\nbody\n"))
		if got := n.Author(); got != "" {
			t.Errorf("%q: Author = %q, want empty", in, got)
		}
	}
}

func TestSetKeepsTopCommentAfterBlankLine(t *testing.T) {
	n := Parse([]byte("---\n# top\n\nauthor: a\n---\nbody\n"))
	n.Set("updated", "z")
	want := "---\n# top\n\nauthor: a\nupdated: z\n---\nbody\n"
	if got := string(n.Render()); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSetKeepsFootCommentAtEnd(t *testing.T) {
	n := Parse([]byte("---\nauthor: a\n# foot\n---\nbody\n"))
	n.Set("updated", "z")
	want := "---\nauthor: a\nupdated: z\n# foot\n---\nbody\n"
	if got := string(n.Render()); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
